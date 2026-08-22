// Package config loads the brain's configuration from a YAML file.
//
// Everything the brain needs to reach another system lives here — never in code, and never in
// environment variables unless a platform leaves no alternative.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"

	"chromatrope/brain/internal/hass"
	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/selection"
)

// Config is the whole of the brain's configuration.
type Config struct {
	Immich    Immich    `yaml:"immich"`
	Selection Selection `yaml:"selection"`
	Store     Store     `yaml:"store"`
	HASS      HASS      `yaml:"hass"`
}

// HASS is the Home Assistant instance the entity widgets read from and act on. Optional: without
// it, entity widgets simply have nothing to show, and everything else works as before.
type HASS struct {
	BaseURL string `yaml:"base_url"`
	// Token is a long-lived access token. Mint it for an account whose permissions are what a photo
	// frame should have — this is the credential that lets a remote control turn the heating off.
	Token string `yaml:"token"`
	// InsecureTLS accepts a self-signed certificate, which a home instance behind a private CA
	// usually has.
	InsecureTLS bool `yaml:"insecure_tls"`
	// PollInterval is how often the entities currently on a frame are re-read.
	PollInterval Duration `yaml:"poll_interval"`
}

// Configured reports whether there is an instance to talk to.
func (h HASS) Configured() bool { return h.BaseURL != "" && h.Token != "" }

// Client renders the connector's own configuration.
func (h HASS) Client() hass.Config {
	return hass.Config{BaseURL: h.BaseURL, Token: h.Token, InsecureTLS: h.InsecureTLS}
}

// Store is where the brain keeps its own state — playback history, and later per-device settings.
// Immich's database is never written to; this is the only thing the brain owns.
type Store struct {
	Path string `yaml:"path"`
}

// Diversity scores candidates by how visually similar they are to what was shown recently, using
// the library's own semantic embeddings.
//
// This catches what burst clustering structurally cannot: near-duplicates spread across years
// rather than seconds — the same view photographed on five separate trips.
type Diversity struct {
	Enabled *bool `yaml:"enabled" json:"enabled"`
	// ReferenceSlots is how many recently shown assets a candidate is compared against.
	ReferenceSlots int `yaml:"reference_slots" json:"reference_slots"`
	// Neighbours is how many nearest neighbours to pull per reference.
	Neighbours int `yaml:"neighbours" json:"neighbours"`
	// MaxDistance is the cosine distance below which two images count as "the same look". On the
	// reference library, near neighbours sit around 0.05 and the population median is 0.45.
	MaxDistance float64 `yaml:"max_distance" json:"max_distance"`
}

// On reports the effective setting.
func (d Diversity) On() bool { return d.Enabled == nil || *d.Enabled }

// Sources decides which assets are eligible at all — the question the admin console's album picker
// edits. It is part of the live settings rather than the config file because choosing albums is
// something someone does while looking at the result.
type Sources struct {
	// UseAlbums includes album contents. Nil means true.
	UseAlbums *bool `yaml:"use_albums" json:"use_albums"`
	// AlbumIDs restricts which albums. Empty means every album the viewers can see.
	AlbumIDs []string `yaml:"album_ids" json:"album_ids"`

	Favorites bool `yaml:"favorites" json:"favorites"`
	// Rated turns the rating pool on. It is separate from MinRating so that turning the pool off
	// and setting a threshold are different acts: otherwise the only way to stop mixing in rated
	// photos is to drag a threshold to zero, which reads like "any rating" rather than "none".
	Rated bool `yaml:"rated" json:"rated"`
	// MinRating is the star rating that qualifies, when the pool is on.
	MinRating int `yaml:"min_rating" json:"min_rating"`
	// Recent includes the N most recent assets; 0 disables the pool.
	Recent int `yaml:"recent" json:"recent"`
	// RecentBy decides what "recent" measures: "taken" (capture date) or "added" (when Immich
	// learned of it). Added is the right answer for a library that grows by phone sync, and
	// meaningless for one that was bulk-imported — where every asset was added on the same day and
	// the pool becomes a slice of import order.
	RecentBy string `yaml:"recent_by" json:"recent_by"`

	IncludeVideos bool `yaml:"include_videos" json:"include_videos"`

	// ExcludeDuplicates collapses Immich's duplicate groups to one copy each. Nil means true.
	ExcludeDuplicates *bool `yaml:"exclude_duplicates" json:"exclude_duplicates"`
	// ExcludeScreenshots drops pictures of screens. Nil means true.
	ExcludeScreenshots *bool `yaml:"exclude_screenshots" json:"exclude_screenshots"`
}

// DuplicatesExcluded resolves the tri-state pointer.
func (s Sources) DuplicatesExcluded() bool { return s.ExcludeDuplicates == nil || *s.ExcludeDuplicates }

// ScreenshotsExcluded resolves the tri-state pointer.
func (s Sources) ScreenshotsExcluded() bool {
	return s.ExcludeScreenshots == nil || *s.ExcludeScreenshots
}

// AlbumsUsed resolves the tri-state pointer.
func (s Sources) AlbumsUsed() bool { return s.UseAlbums == nil || *s.UseAlbums }

// Selection holds the knobs of the selection model. What each one does, and the tension between
// them, is documented in docs/selection-model.md — this struct is only their home.
type Selection struct {
	BurstGap           Duration           `yaml:"burst_gap" json:"burst_gap"`
	BurstMaxSpan       Duration           `yaml:"burst_max_span" json:"burst_max_span"`
	BurstMaxPhotos     int                `yaml:"burst_max_photos" json:"burst_max_photos"`
	ExemptAlbumPattern string             `yaml:"exempt_album_pattern" json:"exempt_album_pattern"`
	SizeExponent       float64            `yaml:"size_exponent" json:"size_exponent"`
	EventSpreadDays    int                `yaml:"event_spread_days" json:"event_spread_days"`
	EventDamping       float64            `yaml:"event_damping" json:"event_damping"`
	AvoidRepeatWindow  int                `yaml:"avoid_repeat_window" json:"avoid_repeat_window"`
	Pools              map[string]float64 `yaml:"pools" json:"pools"`
	// AlbumWeights is a manual multiplier per source, keyed by album id or pool name. 1 leaves the
	// computed weight alone; anything else is somebody overruling the model for one album.
	AlbumWeights map[string]float64 `yaml:"album_weights" json:"album_weights"`

	// FaceWeights is the same idea for people: a multiplier keyed by Immich person id, where 0 is
	// "never show a photograph with them in it". A ban being the bottom of a scale rather than a
	// separate list means there is one mechanism to understand and one place to look.
	FaceWeights map[string]float64 `yaml:"face_weights" json:"face_weights"`
	// FaceBalance evens out who appears on the wall, from 0 (leave the draw alone) to 1 (fully
	// inverse to how often each person appears in the pool). The relationship to FaceWeights is the
	// one SizeExponent has to AlbumWeights: arithmetic underneath, a human overruling it on top.
	FaceBalance float64 `yaml:"face_balance" json:"face_balance"`

	Sources Sources `yaml:"sources" json:"sources"`

	// HistoryWindow is how long an asset stays "recently seen" and is passed over.
	HistoryWindow Duration  `yaml:"history_window" json:"history_window"`
	Diversity     Diversity `yaml:"diversity" json:"diversity"`

	exempt *regexp.Regexp // compiled at load so a bad pattern fails at startup, not mid-slideshow
}

// Options renders the configuration into the selection model's own option type.
func (s Selection) Options() selection.Options {
	pools := map[immich.Pool]float64{}
	for name, w := range s.Pools {
		pools[immich.Pool(name)] = w
	}
	return selection.Options{
		BurstGap:          time.Duration(s.BurstGap),
		BurstMaxSpan:      time.Duration(s.BurstMaxSpan),
		BurstMaxPhotos:    s.BurstMaxPhotos,
		ExemptPattern:     s.exempt,
		SizeExponent:      s.SizeExponent,
		EventSpreadDays:   s.EventSpreadDays,
		EventDamping:      s.EventDamping,
		PoolWeights:       pools,
		BucketWeights:     s.AlbumWeights,
		AvoidRepeatWindow: s.AvoidRepeatWindow,
	}
}

// Duration is a time.Duration that reads as "90s" or "2m" in YAML.
type Duration time.Duration

// UnmarshalYAML parses a Go duration string.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return fmt.Errorf("duration must be a string like \"90s\": %w", err)
	}
	return d.parse(s)
}

// MarshalJSON renders the duration the way it is written in config, so the admin UI round-trips
// "2m" rather than a count of nanoseconds nobody can read.
func (d Duration) MarshalJSON() ([]byte, error) {
	return []byte(`"` + time.Duration(d).String() + `"`), nil
}

// UnmarshalJSON accepts the same duration strings as the config file.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string like \"90s\": %w", err)
	}
	return d.parse(s)
}

func (d *Duration) parse(s string) error {
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("parse duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// Immich describes both transports to the photo library: the database we read metadata from and
// the HTTP API we fetch bytes from (and fall back to when the database is unavailable).
type Immich struct {
	DB  DB  `yaml:"db"`
	API API `yaml:"api"`

	// Viewers is whose library this frame shows: Immich accounts named by email, display name or
	// id. Empty means every account on the server, which is right for a single-account instance
	// and wrong the moment a household shares one.
	Viewers []string `yaml:"viewers"`

	// IncludePartners follows Immich's partner sharing, so a partner's photos appear alongside the
	// viewers' own. Defaults to true: if two people have deliberately partnered in Immich, a shared
	// frame showing both is the expected reading.
	IncludePartners *bool `yaml:"include_partners"`

	// MediaRoot is where Immich's media volume is mounted for the brain. Set it when running as a
	// sidecar and image bytes are read straight off disk — no credential, no network hop, and a
	// frame keeps playing while immich_server restarts. Empty falls back to the HTTP API.
	MediaRoot string `yaml:"media_root"`
	// MediaPathPrefix is what Immich's stored paths begin with inside its own container. Mounting
	// the volume at the same path makes the rewrite a no-op, which is the arrangement to aim for.
	MediaPathPrefix string `yaml:"media_path_prefix"`

	// FixOrientation repairs renditions whose pixels are sideways because preview generation
	// dropped the EXIF orientation tag without rotating first. Defaults to true: the check costs a
	// header read, and only the affected images pay for a decode.
	FixOrientation *bool `yaml:"fix_orientation"`
	// UnknownRotation is the direction to turn images whose EXIF orientation was never recorded —
	// "cw" (the common camera case), "ccw", or "none" to leave that cohort alone.
	UnknownRotation string `yaml:"unknown_rotation"`

	// RefreshInterval is how often the library snapshot is rebuilt. Assembling the pool costs a
	// fraction of a second next to the database, but doing it per request would be silly.
	RefreshInterval Duration `yaml:"refresh_interval"`
}

// OrientationFixed resolves the tri-state pointer into the effective setting.
func (i Immich) OrientationFixed() bool {
	return i.FixOrientation == nil || *i.FixOrientation
}

// PartnersIncluded resolves the tri-state pointer into the effective setting.
func (i Immich) PartnersIncluded() bool {
	return i.IncludePartners == nil || *i.IncludePartners
}

// DB is the read-only connection to Immich's PostgreSQL.
type DB struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Database string `yaml:"database"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
}

// API is Immich's HTTP interface.
type API struct {
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key"`
}

// DSN renders the database connection string. The session is pinned read-only here as well as on
// the role, so a misconfigured deployment that points at a privileged user still cannot write.
func (d DB) DSN() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(d.User, d.Password),
		Host:   d.Host + ":" + strconv.Itoa(d.Port),
		Path:   "/" + d.Database,
	}
	q := url.Values{}
	q.Set("default_transaction_read_only", "on")
	q.Set("application_name", "chromatrope-brain")
	u.RawQuery = q.Encode()
	return u.String()
}

// Defaults is the configuration a fresh install starts from: everything somebody should not have to
// decide on day one, and nothing that describes one particular library. Load applies these under
// whatever the file says, so this is also the answer to "what happens if I leave that out".
//
// It carries no credentials, so it will not pass validate — that is the point of the split. The
// things a deployment must state are exactly the things with no sensible default.
//
// How a slot is *shown* is not here: that lives in the brain's own store, not the file, because it
// is what somebody turns while watching a screen. See FrameDefaults.
func Defaults() Config {
	var c Config
	c.applyDefaults()
	return c
}

// Load reads and validates a configuration file.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // a typo in a key should fail loudly, not be silently ignored
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	cfg.applyDefaults()

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}

	if err := cfg.Selection.Compile(); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return &cfg, nil
}

// Compile prepares the derived state of the selection settings.
//
// An unparseable pattern must fail here rather than silently disabling clustering exemptions on a
// library that depends on them — and because these settings are also edited live from the admin
// UI, the same validation has to be callable at runtime, not only at startup.
func (s *Selection) Compile() error {
	s.exempt = nil
	if s.ExemptAlbumPattern == "" {
		return nil
	}
	re, err := regexp.Compile(s.ExemptAlbumPattern)
	if err != nil {
		return fmt.Errorf("selection.exempt_album_pattern: %w", err)
	}
	s.exempt = re
	return nil
}

// Normalise clamps settings arriving from the admin UI into sane ranges, so a slider dragged to an
// extreme cannot wedge the sampler.
func (s *Selection) Normalise() {
	if s.BurstGap < 0 {
		s.BurstGap = 0
	}
	if s.BurstMaxSpan < 0 {
		s.BurstMaxSpan = 0
	}
	if s.BurstMaxPhotos < 0 {
		s.BurstMaxPhotos = 0
	}
	s.SizeExponent = clamp(s.SizeExponent, 0, 1)
	s.EventDamping = clamp(s.EventDamping, 0, 0.95)
	if s.EventSpreadDays < 0 {
		s.EventSpreadDays = 0
	}
	if s.AvoidRepeatWindow < 0 {
		s.AvoidRepeatWindow = 0
	}
	if s.HistoryWindow < 0 {
		s.HistoryWindow = 0
	}
	if s.Diversity.ReferenceSlots < 0 {
		s.Diversity.ReferenceSlots = 0
	}
	if s.Diversity.Neighbours < 0 {
		s.Diversity.Neighbours = 0
	}
	s.Diversity.MaxDistance = clamp(s.Diversity.MaxDistance, 0, 1)
	s.FaceBalance = clamp(s.FaceBalance, 0, 1)
	for id, w := range s.FaceWeights {
		s.FaceWeights[id] = clamp(w, 0, 10)
	}
	for id, w := range s.AlbumWeights {
		// A zero multiplier is a legitimate "never show this", but a negative one would make the
		// weighted draw walk off the end of its own total.
		s.AlbumWeights[id] = clamp(w, 0, 10)
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// applyDefaults fills in the settings a user should not have to think about on day one. The
// defaults are deliberately neutral: nothing here encodes one particular library's shape.
func (c *Config) applyDefaults() {
	if c.Immich.DB.Port == 0 {
		c.Immich.DB.Port = 5432
	}
	if c.Immich.DB.Database == "" {
		c.Immich.DB.Database = "immich"
	}

	s := &c.Selection
	if s.BurstGap == 0 {
		s.BurstGap = Duration(30 * time.Minute)
	}
	// BurstMaxSpan defaults to off. A span limit fights the gap rather than complementing it: set a
	// generous gap because half an hour of silence is what separates two events, and a tighter span
	// silently overrides that intent. The count limit is what actually bounds a burst, and it does
	// so without contradicting the gap.

	if s.BurstMaxPhotos == 0 {
		// A camera burst is a handful of frames; more than this and the photos are different
		// enough that collapsing them into one slot loses content rather than duplicates.
		s.BurstMaxPhotos = 8
	}
	if s.SizeExponent == 0 {
		// Square root: a bucket ten times larger gets about three times the airtime rather than
		// ten. Proportional sampling is what lets one album swamp the mix.
		s.SizeExponent = 0.5
	}
	if s.EventSpreadDays == 0 {
		s.EventSpreadDays = 30
	}
	if s.EventDamping == 0 {
		s.EventDamping = 0.3
	}
	if s.AvoidRepeatWindow == 0 {
		s.AvoidRepeatWindow = 50
	}
	if s.Sources.Recent == 0 && s.Sources.MinRating == 0 && !s.Sources.Favorites &&
		len(s.Sources.AlbumIDs) == 0 && s.Sources.UseAlbums == nil {
		// A fresh install with nothing chosen yet: every album, plus a modest tail of recent
		// uploads so a new photo appears without anyone curating anything.
		s.Sources.Recent = 500
	}
	if s.Sources.RecentBy != "added" {
		s.Sources.RecentBy = "taken"
	}
	if s.Sources.MinRating == 0 {
		s.Sources.MinRating = 5
	}
	if s.HistoryWindow == 0 {
		s.HistoryWindow = Duration(72 * time.Hour)
	}
	if s.Diversity.ReferenceSlots == 0 {
		s.Diversity.ReferenceSlots = 8
	}
	if s.Diversity.Neighbours == 0 {
		s.Diversity.Neighbours = 40
	}
	if s.Diversity.MaxDistance == 0 {
		// Near neighbours on the reference library sit around 0.05 while the population median is
		// 0.45, so this threshold is comfortably inside the "same look" cluster.
		s.Diversity.MaxDistance = 0.15
	}

	if c.Store.Path == "" {
		c.Store.Path = "chromatrope.db"
	}
	if c.Immich.MediaPathPrefix == "" {
		c.Immich.MediaPathPrefix = "/data"
	}
	if c.Immich.RefreshInterval == 0 {
		c.Immich.RefreshInterval = Duration(15 * time.Minute)
	}
	if c.HASS.PollInterval == 0 {
		c.HASS.PollInterval = Duration(hass.DefaultPollInterval)
	}
	// ExemptAlbumPattern stays empty by default, always: any real pattern describes one person's
	// library and belongs only in their own config file.
}

func (c *Config) validate() error {
	switch {
	case c.Immich.DB.Host == "":
		return fmt.Errorf("immich.db.host is required")
	case c.Immich.DB.User == "":
		return fmt.Errorf("immich.db.user is required")
	}
	return nil
}
