package playlist

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/immich/immichtest"
	"chromatrope/brain/internal/store"
)

// A library of two albums: a weekend (an event) and a decade (a collection).
func library() *immichtest.Library {
	start := time.Date(2023, 5, 20, 10, 0, 0, 0, time.UTC)
	return immichtest.New().
		Album("trip", "A weekend away", 24, start, 20*time.Minute).
		Album("years", "Everything else", 40, start.AddDate(-10, 0, 0), 90*24*time.Hour)
}

func planner(t *testing.T, lib *immichtest.Library, tune func(*config.Config)) (*Planner, *store.Store) {
	t.Helper()
	hist, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { hist.Close() })

	cfg := config.Defaults()
	// The pools a test does not care about, off: a plan drawing from "recent" as well as the albums
	// makes every count in every assertion depend on how the fixture was dated.
	cfg.Selection.Sources.Recent = 0
	cfg.Selection.Diversity.Enabled = boolp(false)
	if tune != nil {
		tune(&cfg)
	}

	p, err := New(context.Background(), lib, hist, &cfg)
	if err != nil {
		t.Fatalf("new planner: %v", err)
	}
	return p, hist
}

func boolp(b bool) *bool { return &b }

func draw(t *testing.T, p *Planner, opts Options) ([]Slot, Diagnostics) {
	t.Helper()
	slots, diag, err := p.Plan(context.Background(), opts)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	return slots, diag
}

// The defect this was written after: a plan handed a screen the same photograph twice. Nothing
// downstream can recover from that — the frame shows what it is given.
func TestAPlanNeverRepeatsItself(t *testing.T) {
	p, _ := planner(t, library(), nil)

	for seed := uint64(1); seed <= 12; seed++ {
		slots, _ := draw(t, p, Options{Slots: 30, Seed: seed})
		seen := map[string]int{}
		for _, s := range slots {
			seen[s.Asset.ID]++
			if s.Companion != nil {
				seen[s.Companion.ID]++
			}
		}
		for id, n := range seen {
			if n > 1 {
				t.Fatalf("seed %d: %s appears %d times in one plan", seed, id, n)
			}
		}
	}
}

// A plan asked for more slots than the library holds should run out rather than start again.
func TestAPlanRunsOutRatherThanRepeating(t *testing.T) {
	lib := immichtest.New().Album("small", "Eight photos", 8,
		time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC), 48*time.Hour)
	p, _ := planner(t, lib, nil)

	slots, _ := draw(t, p, Options{Slots: 40, Seed: 7})
	if len(slots) > 8 {
		t.Fatalf("drew %d slots from a library of 8", len(slots))
	}
	if len(slots) == 0 {
		t.Fatal("drew nothing at all from a library of 8")
	}
}

// The same seed has to mean the same plan, or nobody can reproduce a complaint about one.
func TestTheSeedDecidesThePlan(t *testing.T) {
	p, _ := planner(t, library(), nil)

	first, _ := draw(t, p, Options{Slots: 12, Seed: 99})
	second, _ := draw(t, p, Options{Slots: 12, Seed: 99})
	for i := range first {
		if first[i].Asset.ID != second[i].Asset.ID {
			t.Fatalf("slot %d differs between two runs of seed 99: %s then %s",
				i, first[i].Asset.ID, second[i].Asset.ID)
		}
	}
	other, _ := draw(t, p, Options{Slots: 12, Seed: 100})
	same := 0
	for i := range first {
		if first[i].Asset.ID == other[i].Asset.ID {
			same++
		}
	}
	if same == len(first) {
		t.Error("two different seeds produced identical plans: the seed is not reaching the draw")
	}
}

// Thrown out from the sofa means thrown out now, not when the library snapshot next expires.
func TestADislikedPhotographIsNeverDrawn(t *testing.T) {
	lib := library()
	p, hist := planner(t, lib, nil)
	ctx := context.Background()

	// Bin most of the library, so a sampler that ignored verdicts would almost certainly hit one.
	binned := map[string]bool{}
	for i, id := range lib.IDs() {
		if i%2 == 0 {
			continue
		}
		if err := hist.SetVerdict(ctx, id, store.VerdictDislike, "tv", time.Now()); err != nil {
			t.Fatal(err)
		}
		binned[id] = true
	}

	for seed := uint64(1); seed <= 8; seed++ {
		slots, diag := draw(t, p, Options{Slots: 20, Seed: seed})
		for _, s := range slots {
			if binned[s.Asset.ID] {
				t.Fatalf("seed %d drew %s, which was thrown out", seed, s.Asset.ID)
			}
			if s.Companion != nil && binned[s.Companion.ID] {
				t.Fatalf("seed %d paired with %s, which was thrown out", seed, s.Companion.ID)
			}
		}
		if diag.ExcludedDisliked != len(binned) {
			t.Errorf("diagnostics say %d thrown out, expected %d",
				diag.ExcludedDisliked, len(binned))
		}
	}
}

// A liked photograph comes back marked, so the frame can offer to take it back rather than only to
// say it again.
func TestALikedPhotographArrivesMarked(t *testing.T) {
	lib := library()
	p, hist := planner(t, lib, nil)
	liked := lib.IDs()[0]
	if err := hist.SetVerdict(context.Background(), liked, store.VerdictLike, "tv", time.Now()); err != nil {
		t.Fatal(err)
	}

	// Draw the whole library so the liked one is certainly in it.
	slots, _ := draw(t, p, Options{Slots: 64, Seed: 3})
	found := false
	for _, s := range slots {
		if s.Asset.ID == liked {
			found = true
			if s.Verdict != store.VerdictLike {
				t.Errorf("a liked photograph arrived with verdict %q", s.Verdict)
			}
		} else if s.Verdict != "" {
			t.Errorf("%s arrived with verdict %q and nobody said anything about it",
				s.Asset.ID, s.Verdict)
		}
	}
	if !found {
		t.Skip("the draw did not reach the liked photograph; nothing to assert")
	}
}

// The history window is a soft veto: it should push a photograph aside, and give way rather than
// leave the wall blank when everything has been seen.
func TestRecentlyShownGivesWayRatherThanEmptyingTheWall(t *testing.T) {
	lib := immichtest.New().Album("small", "Six photos", 6,
		time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC), 48*time.Hour)
	p, hist := planner(t, lib, nil)
	ctx := context.Background()

	for _, id := range lib.IDs() {
		if err := hist.Record(ctx, "tv", id, "small", time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	slots, diag := draw(t, p, Options{Slots: 4, Seed: 5})
	if len(slots) != 4 {
		t.Fatalf("everything was recently shown and the plan gave up: %d slots", len(slots))
	}
	if diag.ExcludedRecent != 6 {
		t.Errorf("diagnostics say %d recently shown, expected 6", diag.ExcludedRecent)
	}
	for _, s := range slots {
		if !s.Forced {
			t.Errorf("%s was drawn without being marked forced, though everything was vetoed",
				s.Asset.ID)
		}
	}
}

// Planning must not write history. This is the whole of the fix that stopped a restart burning an
// evening's worth of library in a second.
func TestPlanningWritesNoHistory(t *testing.T) {
	p, hist := planner(t, library(), nil)
	ctx := context.Background()

	draw(t, p, Options{Slots: 40, Seed: 1, Device: "living-room"})

	st, err := hist.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Records != 0 {
		t.Fatalf("a plan wrote %d plays into history; only the client saying what it showed may",
			st.Records)
	}
}

// The library is read once and cached: a slideshow asks for slots constantly, and the library
// changes slowly.
func TestTheLibraryIsReadOncePerSnapshot(t *testing.T) {
	lib := library()
	p, _ := planner(t, lib, nil)

	for range 5 {
		draw(t, p, Options{Slots: 4, Seed: 1})
	}
	if lib.Calls["Pool"] != 1 {
		t.Errorf("the pool was assembled %d times for five plans", lib.Calls["Pool"])
	}

	p.Invalidate()
	draw(t, p, Options{Slots: 4, Seed: 1})
	if lib.Calls["Pool"] != 2 {
		t.Errorf("invalidating did not force a re-read: %d reads", lib.Calls["Pool"])
	}
}

// An unreachable library has to surface as an error rather than an empty plan: a frame that is told
// "here are no slots" has no way to tell that apart from an empty album.
func TestAnUnreachableLibraryIsAnError(t *testing.T) {
	lib := library()
	lib.Fail["Pool"] = errors.New("connection refused")
	p, _ := planner(t, lib, nil)

	if _, _, err := p.Plan(context.Background(), Options{Slots: 4}); err == nil {
		t.Fatal("planning against an unreachable library returned no error")
	}
}

// Pairing in the mode it was built for.
//
// "Cannot fill the screen" is a question about resolution, not shape: a 3000×4000 portrait covers a
// 1080p television easily — it is cropped hard, but it is not enlarged. What cannot fill one is an
// old phone's 1200×1600, which would have to be blown up past the cap and so is shown as a narrow
// column between two margins. Two of those side by side is better than that, whatever shape they
// are, and that is what "needed" means.
func TestPairsWhatCannotFillTheScreenAlone(t *testing.T) {
	start := time.Date(2024, 3, 1, 9, 0, 0, 0, time.UTC)
	build := func() *immichtest.Library {
		lib := immichtest.New().Album("old", "An old phone", 12, start, 6*time.Hour)
		for _, id := range lib.IDs() {
			lib.Shape(id, 1200, 1600)
		}
		return lib
	}

	// Nothing is paired when nobody asked for pairs.
	never, _ := planner(t, build(), nil)
	f := never.Frame()
	f.PairMode = "never"
	if err := never.UpdateFrame(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	slots, diag := draw(t, never, Options{Slots: 6, Seed: 2, ScreenW: 1920, ScreenH: 1080})
	if diag.Paired != 0 {
		t.Errorf(`pair mode "never" produced %d pairs`, diag.Paired)
	}
	for _, s := range slots {
		if s.Companion != nil {
			t.Fatalf(`pair mode "never" gave %s a companion`, s.Asset.ID)
		}
	}

	needed, _ := planner(t, build(), nil)
	f = needed.Frame()
	f.PairMode = "needed"
	f.PairMinDistance = 0 // this fixture has no embeddings; distance is tested on its own below
	if err := needed.UpdateFrame(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	slots, diag = draw(t, needed, Options{Slots: 6, Seed: 2, ScreenW: 1920, ScreenH: 1080})
	if diag.Paired == 0 {
		t.Fatal("an album of photographs too small to fill the screen produced no pairs at all")
	}
	if diag.PairedForFit != diag.Paired {
		t.Errorf("%d pairs but only %d attributed to not filling the screen, in a mode that has "+
			"no other reason to pair", diag.Paired, diag.PairedForFit)
	}
	for _, s := range slots {
		if s.Companion != nil && s.Companion.ID == s.Asset.ID {
			t.Fatalf("%s was paired with itself", s.Asset.ID)
		}
	}
}

// A photograph that fills the screen perfectly well is paired only as a taste, and there it does
// mean portraits: two landscapes side by side is not a composition anybody asked for.
func TestPhotographsThatFillTheScreenArePairedOnlyByChance(t *testing.T) {
	start := time.Date(2024, 3, 1, 9, 0, 0, 0, time.UTC)
	build := func() *immichtest.Library {
		lib := immichtest.New().Album("session", "Portrait session", 16, start, 6*time.Hour)
		return lib.Portraits(lib.IDs()...) // 3000×4000: plenty to fill a television
	}

	// "needed" alone leaves them be — nothing here needs help.
	p, _ := planner(t, build(), nil)
	f := p.Frame()
	f.PairMode, f.PairMinDistance = "needed", 0
	if err := p.UpdateFrame(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	if _, diag := draw(t, p, Options{Slots: 8, Seed: 2, ScreenW: 1920, ScreenH: 1080}); diag.Paired != 0 {
		t.Errorf(`"needed" paired %d slots that had no need of it`, diag.Paired)
	}

	// With a certainty of one, every portrait gets a partner.
	q, _ := planner(t, build(), nil)
	f = q.Frame()
	f.PairMode, f.PairPortraits, f.PairMinDistance = "chance", 1, 0
	if err := q.UpdateFrame(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	_, diag := draw(t, q, Options{Slots: 6, Seed: 2, ScreenW: 1920, ScreenH: 1080})
	if diag.Paired == 0 {
		t.Error(`"chance" at certainty 1 paired nothing`)
	}
	if diag.PairedForFit != 0 {
		t.Errorf("%d pairs blamed on filling the screen, but everything here fills it", diag.PairedForFit)
	}
}

// A partner that looks like the subject reads as a rendering fault rather than a diptych, so the
// embeddings get a veto over pairing.
func TestNearDuplicatesAreNotPaired(t *testing.T) {
	start := time.Date(2024, 3, 1, 9, 0, 0, 0, time.UTC)
	lib := immichtest.New().Album("session", "Portrait session", 4, start, time.Minute)
	lib.Portraits(lib.IDs()...)
	// Everything in this album is a near-duplicate of everything else: a burst of the same pose.
	ids := lib.IDs()
	for i := range ids {
		for j := i + 1; j < len(ids); j++ {
			lib.Alike(ids[i], ids[j], 0.01)
		}
	}

	p, _ := planner(t, lib, nil)
	f := p.Frame()
	f.PairMode = "needed"
	f.PairMinDistance = 0.15
	if err := p.UpdateFrame(context.Background(), f); err != nil {
		t.Fatal(err)
	}

	_, diag := draw(t, p, Options{Slots: 4, Seed: 4, ScreenW: 1920, ScreenH: 1080})
	if diag.Paired != 0 {
		t.Errorf("paired %d slots from an album where every candidate is a near-duplicate", diag.Paired)
	}
}

// The filmstrip walks the album, not the plan — including the burst frames clustering collapsed.
func TestNeighboursWalkTheAlbumInOrder(t *testing.T) {
	lib := library()
	p, _ := planner(t, lib, nil)
	ctx := context.Background()

	strip, err := p.Neighbours(ctx, "trip", "trip-12", 5)
	if err != nil {
		t.Fatalf("neighbours: %v", err)
	}
	if strip.Name != "A weekend away" {
		t.Errorf("strip is labelled %q", strip.Name)
	}
	if len(strip.Assets) == 0 {
		t.Fatal("no neighbours at all")
	}
	if strip.Assets[strip.At].ID != "trip-12" {
		t.Errorf("the strip is centred on %s rather than the asset asked for",
			strip.Assets[strip.At].ID)
	}
	for i := 1; i < len(strip.Assets); i++ {
		if strip.Assets[i].TakenAt.Before(strip.Assets[i-1].TakenAt) {
			t.Fatalf("the strip is not in capture order at %d", i)
		}
	}

	// At the start of an album the window clamps rather than wrapping: an album has a first picture.
	first, err := p.Neighbours(ctx, "trip", "trip-0", 5)
	if err != nil {
		t.Fatal(err)
	}
	if first.At != 0 {
		t.Errorf("the first photograph of an album sits at index %d in its own strip", first.At)
	}
}

// Diagnostics are what the console shows to explain a plan; numbers that do not add up are worse
// than no numbers.
func TestDiagnosticsDescribeTheDraw(t *testing.T) {
	lib := library()
	p, _ := planner(t, lib, nil)

	slots, diag := draw(t, p, Options{Slots: 10, Seed: 11})
	if diag.PoolAssets != len(lib.Assets) {
		t.Errorf("pool of %d reported as %d", len(lib.Assets), diag.PoolAssets)
	}
	if diag.Buckets != 2 {
		t.Errorf("two albums reported as %d buckets", diag.Buckets)
	}
	if diag.Moments == 0 || diag.Moments > diag.PoolAssets {
		t.Errorf("%d moments from %d photos is not possible", diag.Moments, diag.PoolAssets)
	}
	if diag.DistinctSources == 0 || diag.DistinctSources > len(slots) {
		t.Errorf("%d distinct sources across %d slots", diag.DistinctSources, len(slots))
	}
	if diag.Seed == 0 {
		t.Error("the seed that produced this plan was not reported")
	}
	if diag.Elapsed == 0 {
		t.Error("the plan claims to have taken no time at all")
	}
}

// Every slot has to carry what a frame needs to draw it and what the console needs to explain it.
func TestSlotsCarryTheirProvenance(t *testing.T) {
	lib := library()
	lib.Face("trip-3", "alice", "Alice")
	p, _ := planner(t, lib, nil)

	slots, _ := draw(t, p, Options{Slots: 20, Seed: 6})
	for _, s := range slots {
		if s.Source == "" || s.SourceKey == "" {
			t.Errorf("%s has no source attribution (%q / %q)", s.Asset.ID, s.Source, s.SourceKey)
		}
		if s.Pool == "" {
			t.Errorf("%s does not say why it is in the library", s.Asset.ID)
		}
		if s.Burst < 1 {
			t.Errorf("%s stands in for %d frames", s.Asset.ID, s.Burst)
		}
		if s.Share <= 0 || s.Share > 1 {
			t.Errorf("%s claims %.3f of the draw", s.Asset.ID, s.Share)
		}
		if s.Asset.ID == "trip-3" && len(s.Faces) != 1 {
			t.Errorf("the one photograph with a face in it arrived with %d", len(s.Faces))
		}
	}
}

// An empty pool is a configuration mistake somebody has to be told about, not an empty slideshow.
func TestAnEmptyPoolSaysSo(t *testing.T) {
	p, _ := planner(t, immichtest.New(), nil)
	_, _, err := p.Plan(context.Background(), Options{Slots: 4})
	if err == nil {
		t.Fatal("planning an empty library produced no error")
	}
}

// Settings saved from the console outlive a restart, and take precedence over the file: the file is
// what an operator set up once, the stored settings are what somebody tuned while watching a screen.
func TestSavedSettingsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	cfg := config.Defaults()

	hist, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(ctx, library(), hist, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	sel := p.Settings()
	sel.EventDamping = 0.77
	if err := p.UpdateSettings(ctx, sel); err != nil {
		t.Fatal(err)
	}
	hist.Close()

	hist2, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer hist2.Close()
	p2, err := New(ctx, library(), hist2, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := p2.Settings().EventDamping; got != 0.77 {
		t.Errorf("event damping came back as %v after a restart, not 0.77", got)
	}
}

var _ immich.Source = (*immichtest.Library)(nil)
