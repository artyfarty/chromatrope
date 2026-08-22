package selection

import (
	"math/rand/v2"

	"chromatrope/brain/internal/immich"
)

// Companion picks a second portrait to stand beside this one.
//
// A portrait on a sixteen-by-nine screen is either cropped to a third of itself or shown as a
// column between two blurred margins. Two of them side by side is the arrangement the shape was
// asking for: each gets a half-screen frame that is very nearly its own aspect, so almost nothing is
// cut and nothing is padded.
//
// Which second one depends on what the album is, because "another photograph from here" means
// different things in different albums:
//
//   - **The same moment**, when the burst clustering found one. Two frames of the same instant
//     belong together more than anything else could.
//   - **The one next to it in time**, in a collection. A collection spans years, so its photographs
//     are only related by being near each other; the neighbour is the relation.
//   - **Anything else from the album**, in an event. An event is one afternoon — every photograph in
//     it is already about the same thing, so picking the temporal neighbour would only ever produce
//     the frame taken four seconds later, which is the burst case again.
//
// Returns false when nothing suitable is left, and the slot is shown alone. That is not a failure:
// an album with one portrait in it has no pair to make.
func (s *Sampler) Companion(subject immich.Asset, bucketKey string, how Pairing,
	rng *rand.Rand, taken func(immich.Asset) bool) (immich.Asset, bool) {

	var bucket *Bucket
	for i := range s.buckets {
		if s.buckets[i].Key == bucketKey {
			bucket = &s.buckets[i]
			break
		}
	}
	if bucket == nil {
		return immich.Asset{}, false
	}

	// Where in the album this photograph sits.
	at := -1
	for i, c := range bucket.Clusters {
		for _, a := range c.Members {
			if a.ID == subject.ID {
				at = i
				break
			}
		}
		if at >= 0 {
			break
		}
	}
	if at < 0 {
		return immich.Asset{}, false
	}

	usable := func(a immich.Asset) bool {
		return a.ID != subject.ID && (taken == nil || !taken(a)) &&
			(how.Suits == nil || how.Suits(a))
	}

	// A moment some other slot has already drawn from is off limits, however well it would fit.
	// Burst clustering splits a long session into chunks, so the frame four minutes later is a
	// different cluster and an entirely legitimate candidate — and putting it beside a slot while
	// another slot is showing its neighbour is the same photograph twice as far as anyone watching
	// is concerned. The subject's own moment is exempt: that is the burst pairing, on purpose.
	free := func(i int) bool {
		return i == at || !s.MomentDrawn(bucketKey, bucket.Clusters[i])
	}

	everything := func() []immich.Asset {
		pool := make([]immich.Asset, 0, 64)
		for i, c := range bucket.Clusters {
			if free(i) {
				pool = append(pool, c.Members...)
			}
		}
		return pool
	}

	// The same moment, if the clustering found one and it is wanted. It often is not: a burst is
	// frequently the same frame twice, and two near-identical portraits side by side look like a
	// rendering fault rather than a diptych. Whether the caller lets this through, and how different
	// the two have to be, are both its decision — see Pairing.
	if how.FromBurst {
		if partner, ok := choose(bucket.Clusters[at].Members, usable, rng); ok {
			return partner, true
		}
	}

	event := s.opts.EventSpreadDays > 0 && bucket.SpreadDays <= s.opts.EventSpreadDays
	if event || how.Reach == ReachAnywhere {
		// One afternoon — or a collection whose owner would rather have the surprise. Everything in
		// it is as related as everything else in it.
		return choose(everything(), usable, rng)
	}

	// A collection, kept close: walk outwards from where this photograph sits, so the pair is the
	// nearest photograph in time rather than one from the other end of a decade.
	for step := 1; step < len(bucket.Clusters); step++ {
		for _, i := range [2]int{at - step, at + step} {
			if i < 0 || i >= len(bucket.Clusters) || !free(i) {
				continue
			}
			if partner, ok := choose(bucket.Clusters[i].Members, usable, rng); ok {
				return partner, true
			}
		}
	}
	return immich.Asset{}, false
}

// How far a partner may be looked for in a collection.
const (
	// ReachNear takes the photograph next to it in time.
	ReachNear = "near"
	// ReachAnywhere takes any portrait from the album. A collection spans years, so this is a
	// deliberate collision of two unrelated moments — which is either the charm of it or the
	// problem with it, depending on the album.
	ReachAnywhere = "anywhere"
)

// Pairing is how a partner may be found. It is the caller's policy rather than the sampler's,
// because the answers depend on what a particular library looks like.
type Pairing struct {
	// FromBurst allows the partner to be another frame of the same moment.
	FromBurst bool
	// Reach is ReachNear or ReachAnywhere, for collections. Events ignore it: everything in an
	// event is one afternoon, so "near" and "anywhere" are the same question.
	Reach string
	// Suits decides which photographs can stand beside this one. The sampler has no opinion: what
	// makes a good half of a diptych is a question about shapes and screens, and both live above it.
	Suits func(immich.Asset) bool
}

// choose picks one asset at random from those that qualify. Random rather than first, so a pairing
// that comes up twice is not the same pairing twice.
func choose(from []immich.Asset, ok func(immich.Asset) bool, rng *rand.Rand) (immich.Asset, bool) {
	eligible := make([]immich.Asset, 0, len(from))
	for _, a := range from {
		if ok(a) {
			eligible = append(eligible, a)
		}
	}
	if len(eligible) == 0 {
		return immich.Asset{}, false
	}
	return eligible[rng.IntN(len(eligible))], true
}
