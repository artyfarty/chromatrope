package selection

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strconv"
	"testing"
	"time"

	"chromatrope/brain/internal/immich"
)

func TestClusterByTimeCollapsesBursts(t *testing.T) {
	base := time.Date(2020, 6, 1, 12, 0, 0, 0, time.UTC)
	assets := []immich.Asset{
		at(base),                       // burst one
		at(base.Add(3 * time.Second)),  //
		at(base.Add(6 * time.Second)),  //
		at(base.Add(30 * time.Minute)), // burst two, far enough away
		at(base.Add(31 * time.Minute)), //
	}

	clusters := ClusterByTime(assets, 2*time.Minute, 0, 0)

	if len(clusters) != 2 {
		t.Fatalf("expected 2 bursts, got %d", len(clusters))
	}
	if clusters[0].Size() != 3 || clusters[1].Size() != 2 {
		t.Fatalf("expected bursts of 3 and 2, got %d and %d", clusters[0].Size(), clusters[1].Size())
	}
}

// A burst is a chain: each photo close to the previous one, even when the first and last are far
// apart. Comparing against the cluster's start instead of its running end would split a long
// continuous sequence into arbitrary pieces.
func TestClusterByTimeFollowsChains(t *testing.T) {
	base := time.Date(2020, 6, 1, 12, 0, 0, 0, time.UTC)
	var assets []immich.Asset
	for i := range 20 {
		assets = append(assets, at(base.Add(time.Duration(i)*time.Minute)))
	}

	clusters := ClusterByTime(assets, 90*time.Second, 0, 0)

	if len(clusters) != 1 {
		t.Fatalf("expected one chained burst, got %d clusters", len(clusters))
	}
	if got := clusters[0].End.Sub(clusters[0].Start); got != 19*time.Minute {
		t.Fatalf("expected the burst to span 19m, got %s", got)
	}
}

// Chaining without a span limit is unbounded: during continuous shooting every frame is within the
// gap of the previous one, so a whole session becomes a single slot. A real library produced a
// cluster of 116 photos standing in for an entire evening.
func TestClusterByTimeCapsBurstSpan(t *testing.T) {
	base := time.Date(2020, 6, 1, 12, 0, 0, 0, time.UTC)
	var assets []immich.Asset
	for i := range 120 { // two hours of shooting, one frame a minute
		assets = append(assets, at(base.Add(time.Duration(i)*time.Minute)))
	}

	unbounded := ClusterByTime(assets, 2*time.Minute, 0, 0)
	if len(unbounded) != 1 {
		t.Fatalf("expected chaining to swallow the whole session, got %d clusters", len(unbounded))
	}

	capped := ClusterByTime(assets, 2*time.Minute, 10*time.Minute, 0)
	if len(capped) < 10 {
		t.Fatalf("expected the session to split into moments, got %d clusters", len(capped))
	}
	for _, c := range capped {
		if span := c.End.Sub(c.Start); span > 10*time.Minute {
			t.Fatalf("a burst ran %s, longer than the cap", span)
		}
	}
}

// A party photographed continuously chains through the gap and stays inside the span, yet its
// frames are different photos rather than near-duplicates. Only a count limit bounds it.
func TestClusterByTimeCapsBurstCount(t *testing.T) {
	base := time.Date(2011, 7, 29, 15, 17, 0, 0, time.UTC)
	var assets []immich.Asset
	for i := range 158 { // the real album: 158 frames in about eight minutes
		assets = append(assets, at(base.Add(time.Duration(i*3)*time.Second)))
	}

	if got := len(ClusterByTime(assets, 2*time.Minute, 10*time.Minute, 0)); got != 1 {
		t.Fatalf("expected time limits alone to leave one cluster, got %d", got)
	}

	capped := ClusterByTime(assets, 2*time.Minute, 10*time.Minute, 8)
	if len(capped) != 20 {
		t.Fatalf("expected 158 frames capped at 8 to give 20 moments, got %d", len(capped))
	}
	for _, c := range capped {
		if c.Size() > 8 {
			t.Fatalf("a burst held %d frames, above the cap", c.Size())
		}
	}
}

func TestClusterByTimeDisabled(t *testing.T) {
	base := time.Date(2020, 6, 1, 12, 0, 0, 0, time.UTC)
	assets := []immich.Asset{at(base), at(base.Add(time.Second)), at(base.Add(2 * time.Second))}

	// A zero gap is how exempt albums behave: unreliable timestamps must not collapse into one slot.
	if got := len(ClusterByTime(assets, 0, 0, 0)); got != 3 {
		t.Fatalf("expected clustering to be disabled, got %d clusters", got)
	}
}

// The whole point of picking the representative late: the same burst must be able to show a
// different member the next time it comes up.
func TestRepresentativeVaries(t *testing.T) {
	base := time.Date(2020, 6, 1, 12, 0, 0, 0, time.UTC)
	c := ClusterByTime([]immich.Asset{
		id(base, "a"), id(base.Add(time.Second), "b"), id(base.Add(2*time.Second), "c"),
	}, time.Minute, 0, 0)[0]

	rng := rand.New(rand.NewPCG(1, 2))
	seen := map[string]bool{}
	for range 50 {
		seen[c.Representative(rng).ID] = true
	}
	if len(seen) < 2 {
		t.Fatalf("expected the representative to vary between renders, only saw %v", seen)
	}
}

// The failure mode this whole model exists to prevent: one large album swamping the mix.
func TestLargeBucketDoesNotSwampSmallOne(t *testing.T) {
	big := album("big", 400, 3000)
	small := album("small", 8, 3000)

	s := NewSampler(append(big.assets, small.assets...),
		[]immich.Album{big.meta, small.meta},
		Options{BurstGap: time.Minute, SizeExponent: 0.5, EventSpreadDays: 30, EventDamping: 0.3},
		rand.New(rand.NewPCG(7, 11)))

	counts := map[string]int{}
	for range 2000 {
		pick, ok := s.Next()
		if !ok {
			t.Fatal("sampler ran dry")
		}
		counts[pick.Bucket]++
	}

	share := float64(counts["small"]) / 2000
	// Proportional sampling would give the small album 2%. The square-root exponent should lift it
	// to roughly 12%, and it must certainly stay well clear of being starved.
	if share < 0.05 {
		t.Errorf("small album starved: got %.1f%% of slots", share*100)
	}
	if share > 0.5 {
		t.Errorf("small album over-represented: got %.1f%% of slots", share*100)
	}
}

// Events are damped relative to collections of the same size, because their photos are all of one
// occasion while a collection of the same count spans many.
func TestEventsAreDampedRelativeToCollections(t *testing.T) {
	event := album("event", 60, 3)       // one weekend
	collection := album("coll", 60, 900) // years
	opts := Options{
		BurstGap:     time.Nanosecond, // keep every asset its own moment so only spread differs
		SizeExponent: 1, EventSpreadDays: 30, EventDamping: 0.5,
	}

	s := NewSampler(append(event.assets, collection.assets...),
		[]immich.Album{event.meta, collection.meta}, opts, rand.New(rand.NewPCG(3, 5)))

	weights := map[string]float64{}
	for _, b := range s.Buckets() {
		weights[b.Name] = b.Weight
	}
	if weights["event"] >= weights["coll"] {
		t.Fatalf("expected the event to be damped below the collection, got %v vs %v",
			weights["event"], weights["coll"])
	}
	if got := weights["coll"] / weights["event"]; got < 1.9 || got > 2.1 {
		t.Errorf("expected damping of 0.5 to halve the event's weight, ratio was %.2f", got)
	}
}

func TestExemptPatternDisablesClustering(t *testing.T) {
	scans := album("Film scans", 12, 0) // every asset shares one timestamp, as bulk scans do
	opts := Options{
		BurstGap:      time.Hour,
		ExemptPattern: regexp.MustCompile(`(?i)film`),
		SizeExponent:  1,
	}

	s := NewSampler(scans.assets, []immich.Album{scans.meta}, opts, rand.New(rand.NewPCG(1, 1)))

	b := s.Buckets()[0]
	if len(b.Clusters) != 12 {
		t.Fatalf("an exempt album must not collapse: expected 12 moments, got %d", len(b.Clusters))
	}
}

// Exempting an album from clustering means its timestamps cannot be trusted — not that it deserves
// more airtime. Without compensation it would present every frame as a moment and outrank an
// identical clustered album.
func TestExemptAlbumDoesNotBuyAirtime(t *testing.T) {
	// Same content in both: twelve bursts of ten frames, days apart. One album's name matches the
	// exempt pattern, so only its bursts survive uncollapsed.
	normal := burstyAlbum("holiday", 12, 10)
	scans := burstyAlbum("holiday film", 12, 10)

	opts := Options{
		BurstGap:      2 * time.Minute,
		ExemptPattern: regexp.MustCompile(`(?i)film`),
		SizeExponent:  1,
	}
	s := NewSampler(append(normal.assets, scans.assets...),
		[]immich.Album{normal.meta, scans.meta}, opts, rand.New(rand.NewPCG(2, 3)))

	weights := map[string]float64{}
	moments := map[string]int{}
	for _, b := range s.Buckets() {
		weights[b.Name] = b.Weight
		moments[b.Name] = len(b.Clusters)
	}

	if moments["holiday"] != 12 || moments["holiday film"] != 120 {
		t.Fatalf("expected 12 clustered moments and 120 uncollapsed, got %d and %d",
			moments["holiday"], moments["holiday film"])
	}
	// Ten times the moments must not become ten times the airtime.
	if ratio := weights["holiday film"] / weights["holiday"]; ratio > 1.5 {
		t.Errorf("exempt album outweighs the identical clustered one by %.2fx", ratio)
	}
}

func TestAvoidsImmediateRepeats(t *testing.T) {
	a := album("a", 40, 400)
	s := NewSampler(a.assets, []immich.Album{a.meta},
		Options{BurstGap: time.Nanosecond, SizeExponent: 1, AvoidRepeatWindow: 20},
		rand.New(rand.NewPCG(9, 4)))

	var last string
	repeats := 0
	for range 200 {
		pick, _ := s.Next()
		if pick.Asset.ID == last {
			repeats++
		}
		last = pick.Asset.ID
	}
	if repeats > 0 {
		t.Errorf("expected no back-to-back repeats within the window, got %d", repeats)
	}
}

// helpers

func at(t time.Time) immich.Asset { return immich.Asset{ID: t.String(), TakenAt: t} }

func id(t time.Time, name string) immich.Asset { return immich.Asset{ID: name, TakenAt: t} }

type testAlbum struct {
	meta   immich.Album
	assets []immich.Asset
}

// burstyAlbum builds an album of bursts: each burst is frames seconds apart, bursts are days apart.
// This is the shape clustering exists for, and the shape the even spread of album() lacks.
func burstyAlbum(name string, bursts, frames int) testAlbum {
	base := time.Date(2018, 3, 1, 10, 0, 0, 0, time.UTC)
	var assets []immich.Asset
	for b := range bursts {
		start := base.Add(time.Duration(b) * 72 * time.Hour)
		for f := range frames {
			assets = append(assets, immich.Asset{
				ID:       name + "-" + strconv.Itoa(b) + "-" + strconv.Itoa(f),
				TakenAt:  start.Add(time.Duration(f*5) * time.Second),
				AlbumIDs: []string{name},
				Pools:    []immich.Pool{immich.PoolAlbum},
			})
		}
	}
	return testAlbum{
		meta:   immich.Album{ID: name, Name: name, Assets: len(assets), SpreadDays: bursts * 3},
		assets: assets,
	}
}

// album builds a synthetic album of n assets spread evenly over the given number of days.
func album(name string, n, spreadDays int) testAlbum {
	base := time.Date(2015, 1, 1, 9, 0, 0, 0, time.UTC)
	step := time.Duration(0)
	if n > 1 && spreadDays > 0 {
		step = time.Duration(spreadDays) * 24 * time.Hour / time.Duration(n-1)
	}

	assets := make([]immich.Asset, 0, n)
	for i := range n {
		assets = append(assets, immich.Asset{
			ID:       name + "-" + time.Duration(i).String(),
			TakenAt:  base.Add(time.Duration(i) * step),
			AlbumIDs: []string{name},
			Pools:    []immich.Pool{immich.PoolAlbum},
		})
	}
	return testAlbum{
		meta:   immich.Album{ID: name, Name: name, Assets: n, SpreadDays: spreadDays},
		assets: assets,
	}
}

// A veto that may not be overruled must not be overruled, however hard the sampler is finding it.
//
// Forcing a soft veto shows a photograph somebody saw last week, which nobody notices. Forcing a
// hard one shows the same photograph twice in one sitting, or one somebody has thrown out — which
// is not a compromise, it is the bug.
func TestHardVetoesAreNeverForced(t *testing.T) {
	assets := make([]immich.Asset, 0, 60)
	base := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	for i := range 60 {
		assets = append(assets, immich.Asset{
			ID:      fmt.Sprintf("a%02d", i),
			TakenAt: base.Add(time.Duration(i) * 48 * time.Hour),
			Width:   4000, Height: 3000,
			AlbumIDs: []string{"album"},
			Pools:    []immich.Pool{immich.PoolAlbum},
		})
	}
	albums := []immich.Album{{ID: "album", Name: "Album", Assets: len(assets)}}

	banned := map[string]bool{"a07": true}
	drawn := map[string]bool{}

	opts := Options{BurstGap: time.Hour, SizeExponent: 0.5}
	opts.Exclude = func(a immich.Asset) string {
		switch {
		case drawn[a.ID]:
			return "already in this plan"
		case banned[a.ID]:
			return "thrown out"
		}
		return ""
	}
	// Everything is discouraged, which is the state a library gets into once its history is nearly
	// as long as itself — and the state in which forcing used to start repeating.
	opts.Reject = func(immich.Asset) string { return "shown recently" }

	s := NewSampler(assets, albums, opts, rand.New(rand.NewPCG(4, 5)))
	seen := map[string]int{}
	forced := 0
	for range 40 {
		pick, ok := s.Next()
		if !ok {
			break
		}
		if pick.Forced {
			forced++
		}
		seen[pick.Asset.ID]++
		drawn[pick.Asset.ID] = true
	}

	if forced == 0 {
		t.Fatal("this pool is meant to be entirely discouraged; nothing was forced, so the test is not testing anything")
	}
	for id, n := range seen {
		if n > 1 {
			t.Errorf("%s was drawn %d times in one batch", id, n)
		}
	}
	if seen["a07"] > 0 {
		t.Error("a photograph thrown out was shown anyway")
	}
}
