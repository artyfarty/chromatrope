package selection

import (
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"time"

	"chromatrope/brain/internal/immich"
)

// Options are the knobs of the selection model. Defaults live in the config package; the zero
// value here is deliberately inert rather than magic, so a caller that forgets to configure gets
// obvious behaviour instead of subtly wrong behaviour.
type Options struct {
	// BurstGap is how close in time two photos must be to count as the same burst.
	BurstGap time.Duration

	// BurstMaxSpan caps how long a burst may run before it is split. Without it, chaining is
	// unbounded and a continuous shooting session becomes one slot.
	BurstMaxSpan time.Duration

	// BurstMaxPhotos caps how many frames one burst may stand in for. Continuous shooting produces
	// long chains of genuinely different photos that time alone cannot distinguish from a camera
	// burst.
	BurstMaxPhotos int

	// ExemptPattern names albums that bypass burst clustering entirely. It must default to empty:
	// any real pattern describes one person's library and belongs in their config, never in code.
	ExemptPattern *regexp.Regexp

	// SizeExponent compresses bucket size into selection weight. 1 samples proportionally to
	// content (large albums dominate); 0 samples every bucket equally (a five-photo album gets as
	// much airtime as a five-hundred-photo one). The useful range is in between.
	SizeExponent float64

	// EventSpreadDays is the temporal spread below which a bucket reads as a single event rather
	// than a curated collection. In the reference library the distribution is bimodal — days or
	// years, little in between — so this threshold is not delicate.
	EventSpreadDays int

	// EventDamping is how much to additionally reduce an event's weight, from 0 (not at all) to 1
	// (never shown). Clustering already collapses an event's bursts; this is the second, explicit
	// half of the tension described in docs/selection-model.md.
	EventDamping float64

	// PoolWeights scales whole pools against each other. A missing entry means 1.
	PoolWeights map[immich.Pool]float64

	// BucketWeights is a hand multiplier per individual source, keyed by album id or pool name.
	// The arithmetic is a model of what should get airtime; this is where a person overrules it for
	// one album without arguing with the model itself.
	BucketWeights map[string]float64

	// AvoidRepeatWindow is how many recent picks to remember so the same burst does not come back
	// immediately. This is a within-session courtesy; real cross-device history is the brain's
	// persistent store.
	AvoidRepeatWindow int

	// AssetWeight is how likely a candidate is to be kept once drawn, from 0 (never) to 1. It is
	// where per-asset opinions live — who is in the photograph, at the moment — because the buckets
	// above cannot express them: a person appears across every album, and a bucket weight is about
	// the album.
	//
	// Applied as rejection sampling rather than by reweighting, for the same reason the history and
	// similarity vetoes are: the bucket weights are what decide how often a source comes up, and
	// folding a per-asset opinion into them would quietly change that too.
	AssetWeight func(immich.Asset) (weight float64, reason string)

	// Exclude is the veto that may not be overruled: a photograph already in this batch, or one
	// somebody has said never to show. Reject, below, is the one that may.
	Exclude func(immich.Asset) string

	// Reject vetoes a candidate, returning why — an empty string accepts. Used for playback history
	// and visual-diversity scoring, both of which need context the sampler has no business knowing
	// about.
	//
	// The reason is not decoration: a slideshow that shows an unexpected photo is impossible to
	// argue with unless it can say what it turned down first.
	//
	// It is a preference, not a guarantee: retries are bounded, because on a small library every
	// candidate can legitimately be objectionable and the slideshow still has to produce a slot.
	Reject func(immich.Asset) string
}

// A Bucket is something the sampler picks *from* before it picks a photo: usually an album, or one
// of the standalone pools. Sampling a bucket first, and only then a photo inside it, is what stops
// one large album from swamping the mix.
type Bucket struct {
	Key      string // album id, or the pool name for a virtual bucket
	Name     string // display name, used for the on-screen source label
	Kind     immich.Pool
	Clusters []Cluster

	// SpreadDays separates events from collections.
	SpreadDays int
	// Exempt marks a bucket whose timestamps are untrustworthy, so clustering was skipped for it.
	Exempt bool
	// EffectiveMoments is what the weight is actually computed from. It differs from len(Clusters)
	// only for exempt buckets — see the note in NewSampler.
	EffectiveMoments float64
	// Weight is the computed selection weight; exposed because the admin UI needs to explain it.
	Weight float64
}

// Assets is how many assets the bucket holds before clustering.
func (b Bucket) Assets() int {
	n := 0
	for _, c := range b.Clusters {
		n += c.Size()
	}
	return n
}

// A Pick is one slot's worth of decision, carrying enough context for the client to label it and
// for a human to understand why it happened.
type Pick struct {
	Asset  immich.Asset
	Bucket string
	// BucketKey identifies the bucket rather than naming it: an album id, or the pool name. Two
	// albums can share a display name, and the frame's filmstrip has to ask for the right one.
	BucketKey   string
	Kind        immich.Pool
	ClusterSize int
	Weight      float64
	// Share is this bucket's fraction of the draw — the number that explains how often it comes up.
	Share float64
	// Passed lists what was drawn and turned down before this one, in order.
	Passed []Rejection
	// Forced is set when the retry budget ran out and the slot was filled anyway.
	Forced bool
}

// A Rejection is a candidate the sampler drew and put back.
type Rejection struct {
	Bucket string
	Reason string
}

// Sampler draws slots from a set of buckets.
type Sampler struct {
	buckets []Bucket
	total   float64
	rng     *rand.Rand
	opts    Options

	recent    []string // cluster keys, most recent last
	recentSet map[string]bool
}

// NewSampler builds the bucket set from a pool of assets and the album metadata behind them.
func NewSampler(assets []immich.Asset, albums []immich.Album, opts Options, rng *rand.Rand) *Sampler {
	byAlbum := map[string][]immich.Asset{}
	byPool := map[immich.Pool][]immich.Asset{}

	for _, a := range assets {
		for _, id := range a.AlbumIDs {
			byAlbum[id] = append(byAlbum[id], a)
		}
		for _, p := range a.Pools {
			if p == immich.PoolAlbum {
				continue // albums are bucketed individually, not as one lump
			}
			byPool[p] = append(byPool[p], a)
		}
	}

	albumByID := make(map[string]immich.Album, len(albums))
	for _, al := range albums {
		albumByID[al.ID] = al
	}

	s := &Sampler{rng: rng, opts: opts, recentSet: map[string]bool{}}

	for id, members := range byAlbum {
		al := albumByID[id]
		gap := opts.BurstGap
		exempt := opts.ExemptPattern != nil && al.Name != "" && opts.ExemptPattern.MatchString(al.Name)
		if exempt {
			gap = 0 // exempt: unreliable timestamps, so never collapse this album
		}
		name := al.Name
		if name == "" {
			name = "album"
		}
		s.buckets = append(s.buckets, Bucket{
			Key:        id,
			Name:       name,
			Kind:       immich.PoolAlbum,
			Clusters:   ClusterByTime(members, gap, opts.BurstMaxSpan, opts.BurstMaxPhotos),
			SpreadDays: al.SpreadDays,
			Exempt:     exempt,
		})
	}

	for pool, members := range byPool {
		s.buckets = append(s.buckets, Bucket{
			Key:        string(pool),
			Name:       string(pool),
			Kind:       pool,
			Clusters:   ClusterByTime(members, opts.BurstGap, opts.BurstMaxSpan, opts.BurstMaxPhotos),
			SpreadDays: spreadDays(members),
		})
	}

	// Deterministic order so a seeded run is reproducible — map iteration is not.
	sort.Slice(s.buckets, func(i, j int) bool { return s.buckets[i].Key < s.buckets[j].Key })

	// Exempting an album from clustering must not buy it airtime. Weight counts moments, so an
	// album whose bursts were never collapsed presents every frame as a separate moment and
	// outranks a clustered album of the same size — the opposite of what the exemption is for,
	// which is only that its timestamps cannot be trusted. Scale those buckets down by how densely
	// the rest of the library clusters, so an exempt album competes as if it had been clustered
	// at the library's own rate.
	density := clusteredDensity(s.buckets)
	for i := range s.buckets {
		b := &s.buckets[i]
		b.EffectiveMoments = float64(len(b.Clusters))
		if b.Exempt && density > 1 {
			b.EffectiveMoments = math.Max(1, b.EffectiveMoments/density)
		}
		b.Weight = opts.weigh(*b)
		s.total += b.Weight
	}
	return s
}

// Buckets exposes the computed bucket set, so the admin UI can show what the sampler believes
// about the library.
func (s *Sampler) Buckets() []Bucket { return s.buckets }

// Next draws one slot. It reports false only when there is nothing to show at all.
func (s *Sampler) Next() (Pick, bool) {
	if s.total <= 0 {
		return Pick{}, false
	}

	// Rejection sampling: draw, and redraw when the candidate is objectionable. Bounded, because on
	// a small library — or one whose history is nearly as long as itself — every candidate may
	// legitimately be objectionable and the show must go on.
	//
	// Which is why the vetoes are of two kinds. A *soft* one says "not now": shown yesterday, looks
	// like something shown yesterday, damped because that face comes up often. Those can be
	// overruled when nothing better turns up, and overruling them shows a photograph somebody saw
	// last week, which is the mildest possible failure.
	//
	// A *hard* one says "not this". Already in this batch, thrown out from the sofa, a face
	// somebody banned. Overruling those is not a compromise, it is the bug: the same photograph
	// twice in one sitting is far more visible than a repeat from yesterday, and a banned face
	// appearing because the sampler was having a hard time is simply wrong.
	const attempts = 12
	var (
		passed   []Rejection
		fallback *Pick
		fallKey  string
	)
	for range attempts {
		b, ci, ok := s.draw()
		if !ok {
			return Pick{}, false
		}
		cluster := b.Clusters[ci]
		key := clusterKey(b.Key, cluster)

		share := 0.0
		if s.total > 0 {
			share = b.Weight / s.total
		}
		pick := Pick{
			Asset:       cluster.Representative(s.rng),
			Bucket:      b.Name,
			BucketKey:   b.Key,
			Kind:        b.Kind,
			ClusterSize: cluster.Size(),
			Weight:      b.Weight,
			Share:       share,
		}

		if reason := s.forbidden(pick.Asset, key); reason != "" {
			passed = append(passed, Rejection{Bucket: b.Name, Reason: reason})
			continue
		}
		if reason := s.discouraged(pick.Asset); reason != "" {
			passed = append(passed, Rejection{Bucket: b.Name, Reason: reason})
			// The first thing merely discouraged is what gets shown if nothing better appears.
			if fallback == nil {
				held := pick
				held.Forced = true
				fallback, fallKey = &held, key
			}
			continue
		}

		pick.Passed = passed
		s.remember(key)
		return pick, true
	}

	if fallback != nil {
		fallback.Passed = passed
		s.remember(fallKey)
		return *fallback, true
	}
	// Twelve draws and every one of them forbidden. Better a shorter batch than a photograph
	// somebody has told us never to show.
	return Pick{}, false
}

// forbidden is the veto that may not be overruled.
func (s *Sampler) forbidden(a immich.Asset, clusterKey string) string {
	if s.recentSet[clusterKey] {
		return "this moment came up a moment ago"
	}
	if s.opts.Exclude != nil {
		if reason := s.opts.Exclude(a); reason != "" {
			return reason
		}
	}
	// A weight of zero is somebody saying never, which is a different statement from "less often".
	if s.opts.AssetWeight != nil {
		if weight, why := s.opts.AssetWeight(a); weight <= 0 {
			return why
		}
	}
	return ""
}

// discouraged is the veto that gives way when nothing better turns up.
func (s *Sampler) discouraged(a immich.Asset) string {
	if s.opts.Reject != nil {
		if reason := s.opts.Reject(a); reason != "" {
			return reason
		}
	}
	if s.opts.AssetWeight != nil {
		// Weighing happens here rather than above because it is a matter of degree: a weight of 0.3
		// means three times in ten, and being turned down is not the same as being forbidden.
		if weight, why := s.opts.AssetWeight(a); weight < 1 && s.rng.Float64() > weight {
			return why
		}
	}
	return ""
}

func (s *Sampler) draw() (Bucket, int, bool) {
	r := s.rng.Float64() * s.total
	for _, b := range s.buckets {
		r -= b.Weight
		if r > 0 || len(b.Clusters) == 0 {
			continue
		}
		return b, s.rng.IntN(len(b.Clusters)), true
	}
	// Floating-point drift can leave r marginally positive after the last bucket; fall back to the
	// last bucket that actually holds something.
	for i := len(s.buckets) - 1; i >= 0; i-- {
		if len(s.buckets[i].Clusters) > 0 {
			return s.buckets[i], s.rng.IntN(len(s.buckets[i].Clusters)), true
		}
	}
	return Bucket{}, 0, false
}

// clusterKey identifies one moment inside one bucket — the unit "do not show this twice" is really
// about, since a burst is one thing photographed several times.
func clusterKey(bucketKey string, c Cluster) string {
	return bucketKey + "#" + c.Start.String()
}

// MomentDrawn reports whether this batch has already taken a photograph from that moment. The
// pairing pass needs it: it runs after the draw and would otherwise happily put the frame taken four
// minutes later beside a different slot, which reads as the same photograph twice.
func (s *Sampler) MomentDrawn(bucketKey string, c Cluster) bool {
	return s.recentSet[clusterKey(bucketKey, c)]
}

func (s *Sampler) remember(key string) {
	if s.opts.AvoidRepeatWindow <= 0 {
		return
	}
	s.recent = append(s.recent, key)
	s.recentSet[key] = true
	if len(s.recent) > s.opts.AvoidRepeatWindow {
		drop := s.recent[0]
		s.recent = s.recent[1:]
		delete(s.recentSet, drop)
	}
}

// weigh turns a bucket into a selection weight.
//
// Two effects compose. Clustering has already shrunk bursts, so a bucket's weight starts from how
// many *distinct moments* it holds rather than how many frames. The exponent then compresses that,
// and events are damped again explicitly.
func (o Options) weigh(b Bucket) float64 {
	moments := b.EffectiveMoments
	if moments <= 0 {
		return 0
	}

	exp := o.SizeExponent
	if exp <= 0 {
		exp = 1
	}
	w := math.Pow(moments, exp)

	if o.EventSpreadDays > 0 && b.SpreadDays <= o.EventSpreadDays {
		w *= 1 - clamp(o.EventDamping, 0, 1)
	}
	if scale, ok := o.PoolWeights[b.Kind]; ok {
		w *= scale
	}
	if scale, ok := o.BucketWeights[b.Key]; ok {
		w *= scale
	}
	return w
}

// clusteredDensity is the average number of photos a moment stands for, across the buckets that
// were actually clustered.
func clusteredDensity(buckets []Bucket) float64 {
	photos, moments := 0, 0
	for _, b := range buckets {
		if b.Exempt {
			continue
		}
		photos += b.Assets()
		moments += len(b.Clusters)
	}
	if moments == 0 {
		return 1
	}
	return float64(photos) / float64(moments)
}

func spreadDays(assets []immich.Asset) int {
	if len(assets) == 0 {
		return 0
	}
	min, max := assets[0].TakenAt, assets[0].TakenAt
	for _, a := range assets[1:] {
		if a.TakenAt.Before(min) {
			min = a.TakenAt
		}
		if a.TakenAt.After(max) {
			max = a.TakenAt
		}
	}
	return int(max.Sub(min).Hours() / 24)
}

func clamp(v, lo, hi float64) float64 {
	return math.Min(math.Max(v, lo), hi)
}
