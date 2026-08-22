package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/immich/immichtest"
	"chromatrope/brain/internal/media"
	"chromatrope/brain/internal/playlist"
	"chromatrope/brain/internal/store"
)

// A brain with a small library behind it, wired exactly as the binary wires it.
//
// The handler it returns carries a signed-in administrator, because that is what most of these
// tests are about and repeating the login in every one of them would say nothing. Where the
// question *is* who is asking, [harness.anon] and [harness.screen] answer it.
func brain(t *testing.T) (*harness, *immichtest.Library, *store.Store) {
	t.Helper()

	start := time.Date(2024, 2, 1, 10, 0, 0, 0, time.UTC)
	lib := immichtest.New().
		Album("trip", "A weekend away", 12, start, 30*time.Minute).
		Album("years", "Everything else", 20, start.AddDate(-8, 0, 0), 60*24*time.Hour)
	lib.Face("trip-1", "alice", "Alice")
	lib.Face("trip-2", "alice", "Alice")
	lib.Face("years-3", "wolf", "Wolf")
	lib.Users_ = []immich.User{
		{ID: "u-admin", Name: "The Admin", Email: "admin@example.invalid", Admin: true},
		{ID: "u-plain", Name: "Somebody", Email: "somebody@example.invalid"},
	}
	lib.Passwords["admin@example.invalid"] = "correct horse"
	lib.Passwords["somebody@example.invalid"] = "also correct"

	hist, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { hist.Close() })

	cfg := config.Defaults()
	cfg.Selection.Sources.Recent = 0
	off := false
	cfg.Selection.Diversity.Enabled = &off

	planner, err := playlist.New(context.Background(), lib, hist, &cfg)
	if err != nil {
		t.Fatalf("new planner: %v", err)
	}
	srv := New(planner, lib, hist, media.New(lib, cfg.Immich), &cfg)
	h := &harness{t: t, raw: srv.Handler(), hist: hist}
	h.cookie = &http.Cookie{Name: sessionCookie, Value: h.adminToken()}
	return h, lib, hist
}

// harness serves requests as somebody. Itself, that somebody is an administrator.
type harness struct {
	t      *testing.T
	raw    http.Handler
	hist   *store.Store
	cookie *http.Cookie
}

func (h *harness) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.cookie != nil {
		r.AddCookie(h.cookie)
	}
	h.raw.ServeHTTP(w, r)
}

// anon is the brain as somebody who has not signed in and holds no screen's token.
func (h *harness) anon() http.Handler { return h.raw }

// screen is the brain as a paired television, which is a different and much smaller thing.
func (h *harness) screen(name string) *harness {
	h.t.Helper()
	code, deviceCode, err := h.hist.StartPairing(context.Background(), name, "test", time.Now())
	if err != nil {
		h.t.Fatalf("start pairing: %v", err)
	}
	if _, err := h.hist.ApprovePairing(
		context.Background(), code, name, "admin@example.invalid", time.Now()); err != nil {
		h.t.Fatalf("approve pairing: %v", err)
	}
	token, _, err := h.hist.CollectPairing(context.Background(), deviceCode, time.Now())
	if err != nil {
		h.t.Fatalf("collect pairing: %v", err)
	}
	return &harness{t: h.t, raw: h.raw, hist: h.hist,
		cookie: &http.Cookie{Name: deviceCookie, Value: token}}
}

func (h *harness) adminToken() string {
	h.t.Helper()
	token, err := h.hist.StartSession(context.Background(), store.Session{
		UserID: "u-admin", Email: "admin@example.invalid", Name: "The Admin",
	}, time.Now())
	if err != nil {
		h.t.Fatalf("start session: %v", err)
	}
	return token
}

func do(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return out
}

type wirePlan struct {
	Version  int    `json:"version"`
	Renderer string `json:"renderer"`
	Slots    []struct {
		AssetID   string `json:"asset_id"`
		Source    string `json:"source"`
		SourceKey string `json:"source_key"`
		Pool      string `json:"pool"`
		TakenAt   string `json:"taken_at"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		ThumbHash string `json:"thumbhash"`
		Faces     []struct {
			X, Y, W, H float64
			Person     string `json:"person"`
			Name       string `json:"name"`
		} `json:"faces"`
		Media struct {
			Preview   string `json:"preview"`
			Thumbnail string `json:"thumbnail"`
		} `json:"media"`
	} `json:"slots"`
	Frame json.RawMessage `json:"frame"`
}

// The contract a client is written against. Adding to it is free; changing what a field means is
// what `version` exists to stop happening silently.
func TestThePlanKeepsItsShape(t *testing.T) {
	h, _, _ := brain(t)

	plan := decode[wirePlan](t, do(t, h, "GET", "/api/plan?n=6&seed=3", nil))
	if plan.Version != 1 {
		t.Errorf("plan version is %d", plan.Version)
	}
	if plan.Renderer == "" {
		t.Error("the plan does not say which player it is for")
	}
	if len(plan.Slots) != 6 {
		t.Fatalf("asked for 6 slots, got %d", len(plan.Slots))
	}
	if len(plan.Frame) == 0 {
		t.Error("the plan carries no presentation, so a client would need a second request")
	}
	for _, s := range plan.Slots {
		switch {
		case s.AssetID == "":
			t.Error("a slot with no asset")
		case s.Source == "" || s.SourceKey == "":
			t.Errorf("%s has no source attribution", s.AssetID)
		case s.Width == 0 || s.Height == 0:
			t.Errorf("%s has no dimensions, so nothing can decide how to fit it", s.AssetID)
		case s.Media.Preview == "" || s.Media.Thumbnail == "":
			t.Errorf("%s has no media URLs", s.AssetID)
		case s.TakenAt == "":
			t.Errorf("%s has no capture time", s.AssetID)
		}
		if strings.Contains(s.Media.Preview, "http") {
			t.Errorf("%s points a client somewhere other than the brain: %q", s.AssetID, s.Media.Preview)
		}
	}
}

// Faces arrive as fractions of the displayed image, already normalised. A client must never have to
// know that Immich's boxes live in a different coordinate system than the asset.
func TestFacesArriveAsFractions(t *testing.T) {
	h, _, _ := brain(t)

	plan := decode[wirePlan](t, do(t, h, "GET", "/api/plan?n=32&seed=1", nil))
	found := 0
	for _, s := range plan.Slots {
		for _, f := range s.Faces {
			found++
			if f.X < 0 || f.Y < 0 || f.X+f.W > 1.0001 || f.Y+f.H > 1.0001 {
				t.Errorf("%s: face box outside the image: %+v", s.AssetID, f)
			}
			if f.W <= 0 || f.H <= 0 {
				t.Errorf("%s: face box with no area: %+v", s.AssetID, f)
			}
			if f.Person == "" || f.Name == "" {
				t.Errorf("%s: a face nothing can act on: %+v", s.AssetID, f)
			}
		}
	}
	if found == 0 {
		t.Fatal("no faces in a plan drawn from a library with three of them")
	}
}

// A batch a television intends to play must say which television, and it says so by holding that
// television's token — not by naming one. An administrator in a browser is not a screen, however
// much of everything else they may do.
func TestOnlyAPairedScreenCanAskForSlotsToPlay(t *testing.T) {
	h, _, _ := brain(t)

	if rec := do(t, h.anon(), "GET", "/api/next?n=2", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("/api/next unpaired returned %d", rec.Code)
	}
	// Naming a screen is not being one, which is the entire reason the name comes from the token.
	if rec := do(t, h, "GET", "/api/next?n=2&device=tv", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("/api/next as an administrator claiming to be a screen returned %d", rec.Code)
	}
	if rec := do(t, h.screen("tv"), "GET", "/api/next?n=2", nil); rec.Code != http.StatusOK {
		t.Errorf("/api/next as a paired screen returned %d: %s", rec.Code, rec.Body.String())
	}
	// The console previews instead, which is what keeps browsing out of playback history.
	if rec := do(t, h, "GET", "/api/plan?n=2", nil); rec.Code != http.StatusOK {
		t.Errorf("/api/plan as an administrator returned %d", rec.Code)
	}
}

// Neither endpoint writes history. Only the client saying what it actually put on the wall does.
func TestOnlyShownWritesHistory(t *testing.T) {
	h, _, hist := brain(t)
	ctx := context.Background()

	tv := h.screen("tv")
	do(t, h, "GET", "/api/plan?n=20", nil)
	do(t, tv, "GET", "/api/next?n=20", nil)

	st, err := hist.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Records != 0 {
		t.Fatalf("handing over two batches wrote %d plays", st.Records)
	}

	rec := do(t, tv, "POST", "/api/shown", map[string]string{
		"asset_id": "trip-4", "source": "A weekend away",
	})
	if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("reporting a photograph returned %d: %s", rec.Code, rec.Body.String())
	}
	if st, _ = hist.Stats(ctx); st.Records != 1 {
		t.Errorf("one photograph shown recorded as %d plays", st.Records)
	}
}

// A screen reports its viewport with every batch, and the status page has to be able to say what
// each screen believes it has to draw on.
func TestAScreenReportsItsViewport(t *testing.T) {
	h, _, _ := brain(t)

	do(t, h.screen("living-room"), "GET", "/api/next?n=1&vw=960&vh=540&dpr=2", nil)

	status := decode[struct {
		Screens []struct {
			Device         string  `json:"device"`
			Width          int     `json:"width"`
			Height         int     `json:"height"`
			DPR            float64 `json:"dpr"`
			PhysicalWidth  int     `json:"physical_width"`
			PhysicalHeight int     `json:"physical_height"`
		} `json:"screens"`
	}](t, do(t, h, "GET", "/api/status", nil))

	if len(status.Screens) != 1 {
		t.Fatalf("%d screens reported after one batch", len(status.Screens))
	}
	got := status.Screens[0]
	if got.Device != "living-room" || got.Width != 960 || got.DPR != 2 {
		t.Errorf("screen came back as %+v", got)
	}
	if got.PhysicalWidth != 1920 || got.PhysicalHeight != 1080 {
		t.Errorf("960×540 at dpr 2 reported as %d×%d physical",
			got.PhysicalWidth, got.PhysicalHeight)
	}
}

// A dislike takes effect on the next slot, not when the library snapshot next expires.
func TestADislikeTakesEffectImmediately(t *testing.T) {
	h, _, _ := brain(t)

	rec := do(t, h, "POST", "/api/verdict", map[string]string{
		"asset_id": "trip-5", "verdict": "dislike", "device": "tv",
	})
	if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("verdict returned %d: %s", rec.Code, rec.Body.String())
	}

	for seed := 1; seed <= 6; seed++ {
		plan := decode[wirePlan](t, do(t, h,
			"GET", "/api/plan?n=32&seed="+strconv.Itoa(seed), nil))
		for _, s := range plan.Slots {
			if s.AssetID == "trip-5" {
				t.Fatalf("seed %d drew a photograph that was thrown out", seed)
			}
		}
	}

	// And it can be taken back.
	do(t, h, "POST", "/api/verdict", map[string]string{"asset_id": "trip-5", "verdict": "none"})
	seen := false
	for seed := 1; seed <= 6 && !seen; seed++ {
		plan := decode[wirePlan](t, do(t, h, "GET", "/api/plan?n=32&seed="+strconv.Itoa(seed), nil))
		for _, s := range plan.Slots {
			seen = seen || s.AssetID == "trip-5"
		}
	}
	if !seen {
		t.Error("clearing a verdict did not bring the photograph back")
	}
}

// The verdict tabs list what has been said, newest first, with enough to recognise each photograph.
func TestVerdictsComeBackNewestFirst(t *testing.T) {
	h, _, _ := brain(t)

	for _, id := range []string{"trip-1", "trip-2", "trip-3"} {
		do(t, h, "POST", "/api/verdict", map[string]string{"asset_id": id, "verdict": "like"})
		time.Sleep(2 * time.Millisecond)
	}

	list := decode[[]struct {
		AssetID string `json:"asset_id"`
		Verdict string `json:"verdict"`
		InPool  bool   `json:"in_pool"`
	}](t, do(t, h, "GET", "/api/verdicts?verdict=like", nil))

	if len(list) != 3 {
		t.Fatalf("three likes came back as %d", len(list))
	}
	if list[0].AssetID != "trip-3" {
		t.Errorf("newest first would put trip-3 first, got %s", list[0].AssetID)
	}
	for _, v := range list {
		if v.Verdict != "like" {
			t.Errorf("asked for likes, got a %q", v.Verdict)
		}
		if !v.InPool {
			t.Errorf("%s is in the pool but is listed as gone from it", v.AssetID)
		}
	}
}

// Settings are clamped on write, so a bad value is refused rather than breaking the next plan.
func TestSettingsAreClampedOnWrite(t *testing.T) {
	h, _, _ := brain(t)

	current := decode[map[string]any](t, do(t, h, "GET", "/api/settings", nil))
	current["size_exponent"] = 99.0
	current["event_damping"] = -5.0

	rec := do(t, h, "PUT", "/api/settings", current)
	if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("saving settings returned %d: %s", rec.Code, rec.Body.String())
	}

	after := decode[map[string]any](t, do(t, h, "GET", "/api/settings", nil))
	if v := after["size_exponent"].(float64); v > 2 {
		t.Errorf("size exponent stored as %v", v)
	}
	if v := after["event_damping"].(float64); v < 0 {
		t.Errorf("event damping stored as %v", v)
	}

	// And the plan still works afterwards, which is the thing clamping is for.
	if rec := do(t, h, "GET", "/api/plan?n=4", nil); rec.Code != http.StatusOK {
		t.Errorf("planning after a bad settings write returned %d: %s", rec.Code, rec.Body.String())
	}
}

// An unparseable body is the client's mistake, not the server's.
func TestBadInputIsRefusedNotCrashed(t *testing.T) {
	h, _, _ := brain(t)

	for _, c := range []struct{ method, path, body string }{
		{"PUT", "/api/settings", "{not json"},
		{"PUT", "/api/frame", "[]"},
		{"POST", "/api/verdict", "{"},
		{"POST", "/api/shown", "nope"},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code < 400 || rec.Code >= 500 {
			t.Errorf("%s %s with %q returned %d, expected a 4xx",
				c.method, c.path, c.body, rec.Code)
		}
	}
}

// One entry in the console's list of faces.
type person struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Assets     int    `json:"assets"`
	InPool     bool   `json:"in_pool"`
	PoolAssets int    `json:"pool_assets"`
}

// The people list is counted over the pool by default and over the library on request, because
// those answer different questions: who would come up on the wall, and who is there to ban.
func TestPeopleCanBeCountedOverThePoolOrTheLibrary(t *testing.T) {
	h, lib, _ := brain(t)
	// Somebody who exists in the library but in no album the pool draws from.
	lib.People_ = append(lib.People_, immich.Person{ID: "stranger", Name: "A Stranger", Assets: 900})

	pool := decode[[]person](t, do(t, h, "GET", "/api/people", nil))
	for _, p := range pool {
		if p.ID == "stranger" {
			t.Error("somebody in no selected album is listed as being in the pool")
		}
	}

	all := decode[[]person](t, do(t, h, "GET", "/api/people?scope=library", nil))

	var stranger, alice bool
	for _, p := range all {
		switch p.ID {
		case "stranger":
			stranger = true
			if p.InPool {
				t.Error("a person the pool never draws is marked as in it")
			}
		case "alice":
			alice = true
			if !p.InPool {
				t.Error("somebody in a selected album is marked as outside the pool")
			}
		}
	}
	if !stranger {
		t.Error("library scope did not list somebody outside the pool — the point of the toggle")
	}
	if !alice {
		t.Error("library scope dropped somebody who is in the pool")
	}
}

// Banning a face from the sofa has to reach the draw.
func TestBanningAFaceRemovesTheirPhotographs(t *testing.T) {
	h, _, _ := brain(t)

	rec := do(t, h, "POST", "/api/people/weight", map[string]any{"person": "alice", "weight": 0})
	if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("banning returned %d: %s", rec.Code, rec.Body.String())
	}

	for seed := 1; seed <= 6; seed++ {
		plan := decode[wirePlan](t, do(t, h, "GET", "/api/plan?n=32&seed="+strconv.Itoa(seed), nil))
		for _, s := range plan.Slots {
			if s.AssetID == "trip-1" || s.AssetID == "trip-2" {
				t.Fatalf("seed %d drew %s, which has a banned face in it", seed, s.AssetID)
			}
		}
	}
}

// The filmstrip walks the source the photograph came from, not the plan.
func TestTheStripWalksTheAlbum(t *testing.T) {
	h, _, _ := brain(t)

	strip := decode[struct {
		Source string `json:"source"`
		Name   string `json:"name"`
		At     int    `json:"at"`
		Frames []struct {
			AssetID string `json:"asset_id"`
		} `json:"frames"`
	}](t, do(t, h, "GET", "/api/strip?source=trip&asset_id=trip-6&n=5", nil))

	if len(strip.Frames) == 0 {
		t.Fatal("the strip came back empty")
	}
	if strip.Frames[strip.At].AssetID != "trip-6" {
		t.Errorf("the strip is centred on %s", strip.Frames[strip.At].AssetID)
	}
	if strip.Name != "A weekend away" {
		t.Errorf("the strip is labelled %q", strip.Name)
	}
}

// Without an API key there are no image bytes to serve, and the console has to be able to tell that
// apart from a broken image.
func TestMediaSaysWhenItHasNoTransport(t *testing.T) {
	h, _, _ := brain(t)

	rec := do(t, h, "GET", "/media/trip-1?size=thumbnail", nil)
	if rec.Code != http.StatusServiceUnavailable && rec.Code != http.StatusNotFound {
		t.Errorf("media with no transport configured returned %d", rec.Code)
	}
}

// The event stream opens by saying which player this brain serves, so a screen that has been running
// since before a deploy finds out without anybody power-cycling it.
func TestTheEventStreamOpensWithHello(t *testing.T) {
	h, _, _ := brain(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req := httptest.NewRequest("GET", "/api/events", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() { h.ServeHTTP(rec, req); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the event stream never returned")
	}

	body := rec.Body.String()
	if !strings.Contains(body, "event: hello") {
		t.Errorf("the stream did not open with hello:\n%s", body)
	}
	if !strings.Contains(body, rendererVersion()) {
		t.Errorf("hello did not carry the renderer version:\n%s", body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "event-stream") {
		t.Errorf("content type is %q", ct)
	}
}
