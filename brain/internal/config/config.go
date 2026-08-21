// Package config loads the brain's configuration from a YAML file.
//
// Everything the brain needs to reach another system lives here — never in code, and never in
// environment variables unless a platform leaves no alternative.
package config

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"

	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/selection"
)

// Config is the whole of the brain's configuration.
type Config struct {
	Immich    Immich    `yaml:"immich"`
	Selection Selection `yaml:"selection"`
}

// Selection holds the knobs of the selection model. What each one does, and the tension between
// them, is documented in docs/selection-model.md — this struct is only their home.
type Selection struct {
	BurstGap           Duration           `yaml:"burst_gap"`
	ExemptAlbumPattern string             `yaml:"exempt_album_pattern"`
	SizeExponent       float64            `yaml:"size_exponent"`
	EventSpreadDays    int                `yaml:"event_spread_days"`
	EventDamping       float64            `yaml:"event_damping"`
	AvoidRepeatWindow  int                `yaml:"avoid_repeat_window"`
	Pools              map[string]float64 `yaml:"pools"`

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
		ExemptPattern:     s.exempt,
		SizeExponent:      s.SizeExponent,
		EventSpreadDays:   s.EventSpreadDays,
		EventDamping:      s.EventDamping,
		PoolWeights:       pools,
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

	// An unparseable pattern must stop the brain now rather than silently disable clustering
	// exemptions on a library that depends on them.
	if p := cfg.Selection.ExemptAlbumPattern; p != "" {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("invalid config %s: selection.exempt_album_pattern: %w", path, err)
		}
		cfg.Selection.exempt = re
	}
	return &cfg, nil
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
		s.BurstGap = Duration(2 * time.Minute)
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
