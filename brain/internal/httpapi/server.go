// Package httpapi is the brain's HTTP surface: the render plan a frame consumes, the settings the
// admin UI edits, and the image bytes both of them display.
package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/hass"
	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/media"
	"chromatrope/brain/internal/playlist"
	"chromatrope/brain/internal/store"
)

// Server wires the brain's parts to HTTP routes.
type Server struct {
	planner *playlist.Planner
	src     immich.Source
	hist    *store.Store
	media   *media.Server
	cfg     *config.Config
	events_ *broker

	hass      *hass.Watcher
	hassMu    sync.Mutex
	hassSet   HASSSettings
	immichURL string

	screensMu sync.Mutex
	screens   map[string]screen
}

// screen is what a player says about itself when it asks for slots.
//
// It exists because a layout that looks wrong on a television is otherwise impossible to argue
// about: "the margin at the top looks smaller than the one at the side" could be the stylesheet, the
// panel cropping its edges, or a viewport that is not the size of the screen, and those have
// different fixes. Having each screen state its own viewport turns the question into arithmetic.
type screen struct {
	Width  int       `json:"width"`  // CSS pixels the page believes it has
	Height int       `json:"height"` // ditto
	DPR    float64   `json:"dpr"`    // device pixel ratio, so physical size is width × dpr
	Agent  string    `json:"agent"`
	Seen   time.Time `json:"seen"`
}

func (s *Server) noteScreen(device string, r *http.Request) {
	q := r.URL.Query()
	width, _ := strconv.Atoi(q.Get("vw"))
	height, _ := strconv.Atoi(q.Get("vh"))
	if width == 0 || height == 0 {
		return
	}
	dpr, _ := strconv.ParseFloat(q.Get("dpr"), 64)

	s.screensMu.Lock()
	defer s.screensMu.Unlock()
	if s.screens == nil {
		s.screens = map[string]screen{}
	}
	was, known := s.screens[device]
	now := screen{Width: width, Height: height, DPR: dpr, Agent: r.UserAgent(), Seen: time.Now()}
	s.screens[device] = now
	if !known || was.Width != width || was.Height != height || was.DPR != dpr {
		slog.Info("screen viewport", "device", device,
			"css", strconv.Itoa(width)+"x"+strconv.Itoa(height), "dpr", dpr,
			"physical", strconv.Itoa(int(float64(width)*dpr))+"x"+strconv.Itoa(int(float64(height)*dpr)))
	}
}

// New builds the server.
func New(planner *playlist.Planner, src immich.Source, hist *store.Store, server *media.Server, cfg *config.Config) *Server {
	return &Server{planner: planner, src: src, hist: hist, media: server, cfg: cfg, events_: newBroker()}
}

// WithHomeAssistant attaches the entity watcher and starts it following whatever the overlay
// currently shows. Separate from New because Home Assistant is optional: without it the entity
// widgets have nothing to display and everything else is unaffected.
func (s *Server) WithHomeAssistant(w *hass.Watcher, saved HASSSettings) *Server {
	s.hass = w
	s.hassSet = saved
	w.Watch(interestIn(s.planner.Frame()))
	return s
}

// interestIn is what the overlay needs watched. The widgets decide it, so it is derived rather than
// configured — there is no second place to keep in step.
func interestIn(f config.Frame) hass.Interest {
	return hass.Interest{Entities: f.Entities(), Scenes: f.SceneLights()}
}

// WithImmichLink sets where a browser can reach Immich, for the links on the verdict tabs.
func (s *Server) WithImmichLink(url string) *Server {
	s.hassMu.Lock()
	s.immichURL = url
	s.hassMu.Unlock()
	return s
}

// PublishWidgets pushes the current entity values to every connected screen. The watcher calls this
// when a value it is following actually changes.
func (s *Server) PublishWidgets() {
	if s.hass != nil {
		s.events_.publishData("widgets", s.hass.Snapshot())
	}
}

// Handler returns the routed handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/users", s.users)
	mux.HandleFunc("GET /api/buckets", s.buckets)
	mux.HandleFunc("GET /api/albums", s.albums)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	mux.HandleFunc("GET /api/frame", s.getFrame)
	mux.HandleFunc("PUT /api/frame", s.putFrame)
	mux.HandleFunc("POST /api/refresh", s.refresh)
	mux.HandleFunc("POST /api/history/prune", s.pruneHistory)
	mux.HandleFunc("GET /api/events", s.events)

	mux.HandleFunc("GET /api/widgets", s.widgets)
	mux.HandleFunc("POST /api/widgets/command", s.widgetCommand)
	mux.HandleFunc("GET /api/hass", s.getHASS)
	mux.HandleFunc("PUT /api/hass", s.putHASS)
	mux.HandleFunc("GET /api/hass/entities", s.hassEntities)

	mux.HandleFunc("POST /api/verdict", s.setVerdict)
	mux.HandleFunc("GET /api/verdicts", s.verdicts)
	mux.HandleFunc("GET /api/immich", s.getImmichLink)
	mux.HandleFunc("PUT /api/immich", s.putImmichLink)
	mux.HandleFunc("GET /api/strip", s.strip)

	// /api/plan previews without recording; /api/next is what a frame consumes. Keeping them
	// separate is what stops the admin UI's constant re-planning from poisoning playback history.
	mux.HandleFunc("GET /api/plan", s.plan(false))
	mux.HandleFunc("GET /api/next", s.plan(true))
	mux.HandleFunc("POST /api/shown", s.shown)

	mux.HandleFunc("GET /api/people", s.people)
	mux.HandleFunc("POST /api/people/weight", s.setFaceWeight)

	mux.HandleFunc("GET /media/person/{id}", s.servePersonFace)
	mux.HandleFunc("GET /media/{id}", s.serveMedia)

	// The player, standing alone — its own document, not the console with the console hidden. A
	// television used to load the admin UI and script it away, which put a second of sliders on the
	// wall at every start and left the settings one stray navigation from a remote on the sofa.
	static := assets()
	mux.HandleFunc("GET /frame", func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/frame.html"
		static.ServeHTTP(w, r)
	})
	mux.Handle("GET /", static)

	return logging(mux)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	viewers, err := s.src.ResolveViewers(ctx, s.cfg.Immich.Viewers)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	albums, assets, takenAt, err := s.planner.Library(ctx)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	stats, err := s.hist.Stats(ctx)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	cachedItems, cachedBytes := s.media.Stats()

	names := make([]string, 0, len(viewers))
	for _, u := range viewers {
		names = append(names, u.Label())
	}

	portraits := 0
	for _, a := range assets {
		if a.IsPortrait() {
			portraits++
		}
	}

	ok(w, map[string]any{
		"viewers":          names,
		"all_users":        len(viewers) == 0,
		"albums":           len(albums),
		"pool_assets":      len(assets),
		"portraits":        portraits,
		"library_taken_at": takenAt,
		"media":            s.media.Describe(),
		"history": map[string]any{
			"plays":   stats.Records,
			"assets":  stats.Assets,
			"devices": stats.Devices,
			"latest":  nullableTime(stats.Latest),
		},
		"media_cache": map[string]any{"items": cachedItems, "bytes": cachedBytes},
		"screens":     s.screenList(),
	})
}

func (s *Server) screenList() []map[string]any {
	s.screensMu.Lock()
	defer s.screensMu.Unlock()

	out := make([]map[string]any, 0, len(s.screens))
	for name, sc := range s.screens {
		out = append(out, map[string]any{
			"device": name, "width": sc.Width, "height": sc.Height, "dpr": sc.DPR,
			"physical_width":  int(float64(sc.Width) * sc.DPR),
			"physical_height": int(float64(sc.Height) * sc.DPR),
			"seen":            sc.Seen,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i]["device"].(string) < out[j]["device"].(string)
	})
	return out
}

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	users, err := s.src.Users(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, map[string]any{
			"id": u.ID, "name": u.Name, "email": u.Email, "admin": u.Admin,
		})
	}
	ok(w, out)
}

// buckets explains what the sampler believes about the library: what it will draw from, how often,
// and why. This is the view that makes the weighting arithmetic arguable rather than mysterious.
func (s *Server) buckets(w http.ResponseWriter, r *http.Request) {
	sel := s.planner.Settings()
	buckets, err := s.planner.BucketView(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	ok(w, bucketsDTO(buckets, sel.EventSpreadDays, sel.AlbumWeights))
}

// albums lists every album the viewers can see, marked with whether it is currently selected. This
// is the picker's data, so it deliberately shows albums that are *not* in the pool — the point is
// to choose.
func (s *Server) albums(w http.ResponseWriter, r *http.Request) {
	viewers, err := s.src.ResolveViewers(r.Context(), s.cfg.Immich.Viewers)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	ids := make([]string, 0, len(viewers))
	for _, u := range viewers {
		ids = append(ids, u.ID)
	}

	albums, err := s.src.Albums(r.Context(), ids)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}

	sel := s.planner.Settings()
	selected := map[string]bool{}
	for _, id := range sel.Sources.AlbumIDs {
		selected[id] = true
	}
	all := len(sel.Sources.AlbumIDs) == 0

	out := make([]map[string]any, 0, len(albums))
	for _, al := range albums {
		cover := ""
		if al.CoverAssetID != "" {
			cover = "/media/" + al.CoverAssetID + "?size=thumbnail"
		}
		out = append(out, map[string]any{
			"id":          al.ID,
			"name":        al.Name,
			"assets":      al.Assets,
			"spread_days": al.SpreadDays,
			"latest":      al.LatestAt,
			"cover":       cover,
			"event":       sel.EventSpreadDays > 0 && al.SpreadDays <= sel.EventSpreadDays,
			"selected":    all || selected[al.ID],
		})
	}
	ok(w, out)
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	ok(w, s.planner.Settings())
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	sel := s.planner.Settings()
	if err := json.NewDecoder(r.Body).Decode(&sel); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.planner.UpdateSettings(r.Context(), sel); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	// Which photographs are eligible has changed, so a screen must start a fresh batch rather than
	// finish playing one chosen under the old rules.
	s.events_.publish("selection")
	ok(w, s.planner.Settings())
}

// The frame settings are how a slot is shown rather than which photo it holds. They are a separate
// blob on purpose: the same seam that runs between the brain and the screen.
func (s *Server) getFrame(w http.ResponseWriter, r *http.Request) {
	ok(w, s.planner.Frame())
}

func (s *Server) putFrame(w http.ResponseWriter, r *http.Request) {
	frame := s.planner.Frame()
	if err := json.NewDecoder(r.Body).Decode(&frame); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := s.planner.UpdateFrame(r.Context(), frame); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	// Which entities matter is decided by which widgets exist, so the watcher follows the overlay
	// rather than being configured twice.
	if s.hass != nil {
		s.hass.Watch(interestIn(s.planner.Frame()))
	}
	// Presentation changes apply to the photograph already on screen, so screens take these without
	// interrupting what they are showing.
	s.events_.publish("frame")
	ok(w, s.planner.Frame())
}

// refresh drops the library snapshot, for when photos were added and the operator is impatient.
func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	s.planner.Invalidate()
	if _, _, _, err := s.planner.Library(r.Context()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.events_.publish("selection")
	ok(w, map[string]any{"refreshed": true})
}

// pruneHistory forgets what was shown before a point.
//
// It exists because history is a veto, and a veto over most of the library leaves the sampler
// nothing to draw: with 3610 of 5402 assets shown inside the window, nine draws in ten come back
// vetoed and the batch fills with whatever was least objectionable. That is a state a long day of
// testing produces, and it is also a state a small library reaches on its own.
func (s *Server) pruneHistory(w http.ResponseWriter, r *http.Request) {
	hours := intParam(r, "hours", 0)
	before := time.Now()
	if hours > 0 {
		before = before.Add(-time.Duration(hours) * time.Hour)
	}

	removed, err := s.hist.Prune(r.Context(), before)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// What is eligible has changed, and generously so.
	s.events_.publish("selection")
	ok(w, map[string]any{"forgotten": removed})
}

// plan serves both the console's preview and a screen's next batch. The two differ in what they
// are for rather than in what they do: a batch a television is about to play must say which
// television, so the plan can be made against the viewport that screen reports — and a console
// re-planning on every settings change should not look like a room settling in for the evening.
//
// Neither writes history. Only the client saying what it actually put on the wall does; see shown.
func (s *Server) plan(playing bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n := intParam(r, "n", 12)
		if n > 200 {
			n = 200
		}
		seed, _ := strconv.ParseUint(r.URL.Query().Get("seed"), 10, 64)

		device := r.URL.Query().Get("device")
		if device == "" && playing {
			fail(w, http.StatusBadRequest, errors.New("device is required when requesting slots to play"))
			return
		}
		if playing {
			s.noteScreen(device, r)
		}

		// Whether one photograph can fill the screen is a question about a particular screen, and
		// the screens say so with every batch they ask for.
		s.screensMu.Lock()
		known := s.screens[device]
		s.screensMu.Unlock()

		slots, diag, err := s.planner.Plan(r.Context(), playlist.Options{
			Device:  device,
			Slots:   n,
			Seed:    seed,
			ScreenW: int(float64(known.Width) * known.DPR),
			ScreenH: int(float64(known.Height) * known.DPR),
		})
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		ok(w, planDTO(slots, diag, s.planner.Frame()))
	}
}

// shown records what a frame actually displayed, which may differ from what it was given: a viewer
// can skip a slot, and history that records intent drifts away from what anyone saw.
func (s *Server) shown(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Device  string `json:"device"`
		AssetID string `json:"asset_id"`
		Source  string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if body.Device == "" || body.AssetID == "" {
		fail(w, http.StatusBadRequest, errors.New("device and asset_id are required"))
		return
	}
	if err := s.hist.Record(r.Context(), body.Device, body.AssetID, body.Source, time.Now()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	kind := immich.RenditionPreview
	switch r.URL.Query().Get("size") {
	case string(immich.RenditionThumbnail):
		kind = immich.RenditionThumbnail
	case string(immich.RenditionFullsize):
		kind = immich.RenditionFullsize
	}
	s.media.Serve(w, r, r.PathValue("id"), kind)
}

// helpers

func ok(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write response", "error", err)
	}
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func intParam(r *http.Request, name string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func nullableTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func encodeThumbHash(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		if r.URL.Path != "/" {
			slog.Debug("request", "method", r.Method, "path", r.URL.Path,
				"took", time.Since(started).Round(time.Millisecond))
		}
	})
}
