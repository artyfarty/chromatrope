// Package httpapi is the brain's HTTP surface: the render plan a frame consumes, the settings the
// admin UI edits, and the image bytes both of them display.
package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"chromatrope/brain/internal/config"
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
}

// New builds the server.
func New(planner *playlist.Planner, src immich.Source, hist *store.Store, server *media.Server, cfg *config.Config) *Server {
	return &Server{planner: planner, src: src, hist: hist, media: server, cfg: cfg, events_: newBroker()}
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
	mux.HandleFunc("GET /api/events", s.events)

	// /api/plan previews without recording; /api/next is what a frame consumes. Keeping them
	// separate is what stops the admin UI's constant re-planning from poisoning playback history.
	mux.HandleFunc("GET /api/plan", s.plan(false))
	mux.HandleFunc("GET /api/next", s.plan(true))
	mux.HandleFunc("POST /api/shown", s.shown)

	mux.HandleFunc("GET /media/{id}", s.serveMedia)

	// The player, standing alone: no console around it, straight into full screen. This is what a
	// television loads, and it is also a display for any other screen in the house.
	mux.HandleFunc("GET /frame", func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/"
		assets().ServeHTTP(w, r)
	})
	mux.Handle("GET /", assets())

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
	})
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

func (s *Server) plan(record bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n := intParam(r, "n", 12)
		if n > 200 {
			n = 200
		}
		seed, _ := strconv.ParseUint(r.URL.Query().Get("seed"), 10, 64)

		device := r.URL.Query().Get("device")
		if device == "" && record {
			fail(w, http.StatusBadRequest, errors.New("device is required when requesting slots to play"))
			return
		}

		slots, diag, err := s.planner.Plan(r.Context(), playlist.Options{
			Device: device,
			Slots:  n,
			Seed:   seed,
			Record: record,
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
