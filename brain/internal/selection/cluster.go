// Package selection decides what appears in the next slot.
//
// This is the part of the project that carries over from the predecessor AerialViews fork, where
// it was developed against a real library. The specification, including why each mechanism exists,
// is docs/selection-model.md — read it before changing the arithmetic here.
package selection

import (
	"math/rand/v2"
	"sort"
	"time"

	"chromatrope/brain/internal/immich"
)

// A Cluster is a burst: photos taken close enough together in time that they show essentially the
// same scene. A cluster occupies one slideshow slot, so six frames of the same moment cost one
// slot rather than six.
type Cluster struct {
	Members    []immich.Asset // sorted by capture time
	Start, End time.Time
}

// Size is how many assets the cluster collapsed.
func (c Cluster) Size() int { return len(c.Members) }

// Representative picks which member stands in for the cluster.
//
// This is called at slot-render time rather than when the pool is built, and that is the whole
// point: choosing once at fetch time freezes one photo as the face of that burst forever, which
// makes a large library feel much smaller than it is.
func (c Cluster) Representative(rng *rand.Rand) immich.Asset {
	if len(c.Members) == 1 {
		return c.Members[0]
	}
	return c.Members[rng.IntN(len(c.Members))]
}

// ClusterByTime groups assets into bursts: each photo within gap of the previous one continues the
// current burst, which is closed once it has spanned maxSpan or collected maxPhotos frames.
//
// The span limit is not a detail. Chaining alone is unbounded — during continuous shooting every
// frame sits within a couple of minutes of the last, so an entire two-hour session collapses into a
// single slot. Observed on a real library: one cluster of 116 photos standing in for a whole
// evening. A burst is meant to be "the same moment"; past some duration it is an event, and an
// event deserves more than one slot.
//
// The count limit matters as much as the span. Measured on a real album: 158 photos inside 8
// minutes, every one with its own timestamp — a party shot continuously, not a camera burst. Time
// alone cannot tell those apart, so an unbounded burst hands a whole evening one slot. Capping the
// count bounds that predictably.
//
// (The criterion that would actually distinguish them is visual similarity, and the library's
// embeddings could supply it — see docs/selection-model.md. This is the cheap approximation.)
//
// A zero or negative gap disables clustering — every asset becomes its own cluster. That is also
// the behaviour for albums matching the exempt pattern (see docs/selection-model.md): bulk-digitised
// material carries identical or meaningless capture timestamps, and clustering would collapse a
// whole album into a single slot. Zero maxSpan or maxPhotos leaves that limit off.
func ClusterByTime(assets []immich.Asset, gap, maxSpan time.Duration, maxPhotos int) []Cluster {
	if len(assets) == 0 {
		return nil
	}

	sorted := make([]immich.Asset, len(assets))
	copy(sorted, assets)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].TakenAt.Before(sorted[j].TakenAt) })

	if gap <= 0 {
		clusters := make([]Cluster, 0, len(sorted))
		for _, a := range sorted {
			clusters = append(clusters, Cluster{
				Members: []immich.Asset{a},
				Start:   a.TakenAt,
				End:     a.TakenAt,
			})
		}
		return clusters
	}

	var (
		clusters []Cluster
		current  = Cluster{Members: []immich.Asset{sorted[0]}, Start: sorted[0].TakenAt, End: sorted[0].TakenAt}
	)
	for _, a := range sorted[1:] {
		withinGap := a.TakenAt.Sub(current.End) <= gap
		withinSpan := maxSpan <= 0 || a.TakenAt.Sub(current.Start) <= maxSpan
		withinCount := maxPhotos <= 0 || len(current.Members) < maxPhotos
		if withinGap && withinSpan && withinCount {
			current.Members = append(current.Members, a)
			current.End = a.TakenAt
			continue
		}
		clusters = append(clusters, current)
		current = Cluster{Members: []immich.Asset{a}, Start: a.TakenAt, End: a.TakenAt}
	}
	return append(clusters, current)
}
