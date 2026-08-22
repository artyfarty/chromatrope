// Package playlist turns a library into slots.
//
// It is the seam between "what to show" and "how to show it": everything above it (HTTP, the admin
// UI, the TV client) deals in Slots, and everything below it deals in assets and arithmetic.
package playlist

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sort"
	"sync"
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/selection"
	"chromatrope/brain/internal/store"
)

// A Slot is one turn on screen: the asset, why it was chosen, and the hints a renderer needs.
type Slot struct {
	Asset  immich.Asset
	Source string // display name of the bucket it came from
	// SourceKey identifies that bucket — an album id, or the pool name. The frame's filmstrip asks
	// for neighbours by it, and two albums can share a display name.
	SourceKey string
	Pool      immich.Pool // why it is in the library at all
	Burst     int         // how many frames this moment collapsed
	Faces     []immich.Face

	// Share is how much of the draw this slot's source commands.
	Share float64
	// Passed is what the sampler turned down before settling here, and why.
	Passed []selection.Rejection
	// Forced marks a slot filled despite a veto, because the retry budget ran out.
	Forced bool
	// Verdict is what somebody has already said about this photograph, so a frame can offer to take
	// it back rather than only to say it again.
	Verdict string

	// Companion is a second portrait shown beside the first, when the frame asked for pairs and the
	// album had one to offer. Nil is the ordinary case.
	Companion      *immich.Asset
	CompanionFaces []immich.Face
}

// Diagnostics is what the admin UI shows to explain a plan. Every number here answers a question
// somebody will ask while tuning: why so few sources, why that photo again, why so slow.
type Diagnostics struct {
	PoolAssets      int
	Buckets         int
	Moments         int
	ExcludedRecent  int
	ExcludedSimilar int
	// ExcludedDisliked is how much of the pool somebody has thrown out. Unlike the vetoes above it
	// never expires, so it is worth being able to see it growing.
	ExcludedDisliked int
	// Paired is how many slots ended up as two portraits rather than one, and how many of those were
	// paired because one photograph could not have filled the screen.
	Paired       int
	PairedForFit int
	PairTime     time.Duration
	// DroppedDuplicates and DroppedScreenshots are removed from the library outright, unlike the
	// vetoes above, which only push a candidate aside for now.
	DroppedDuplicates  int
	DroppedScreenshots int
	DistinctSources    int
	LibraryAge         time.Duration
	Seed               uint64

	// Stage timings, because "the plan felt slow" is not a diagnosis. These are what caught a
	// vector query that had quietly stopped using its index.
	LibraryTime time.Duration
	HistoryTime time.Duration
	SimilarTime time.Duration
	DrawTime    time.Duration
	FacesTime   time.Duration
	Elapsed     time.Duration
}

// Planner produces plans from a library snapshot.
type Planner struct {
	src  immich.Source
	hist *store.Store
	cfg  *config.Config

	mu       sync.Mutex
	snapshot *snapshot

	droppedScreenshots int
	droppedDuplicates  int
	sel                config.Selection // live tuning, editable from the admin UI
	frame              config.Frame     // live tuning of how to show it
}

// snapshot is the library as last read. Assembling it costs a fraction of a second next to the
// database, but a slideshow asks for slots constantly and the library changes slowly.
type snapshot struct {
	albums  []immich.Album
	assets  []immich.Asset
	takenAt time.Time

	// Who is in what. Read with the library rather than per plan: it is one query over the pool, and
	// it changes when the pool does.
	people  []immich.Person
	inAsset map[string][]string
}

// New wires a planner. Settings saved by the admin UI take precedence over the config file: the
// file is what an operator sets up once, the stored settings are what somebody tuned while
// watching a screen.
func New(ctx context.Context, src immich.Source, hist *store.Store, cfg *config.Config) (*Planner, error) {
	p := &Planner{src: src, hist: hist, cfg: cfg, sel: cfg.Selection, frame: config.FrameDefaults()}

	saved, err := hist.LoadSettings(ctx, store.KeySelection)
	if err != nil {
		return nil, err
	}
	if saved != nil {
		sel := cfg.Selection
		if err := json.Unmarshal(saved, &sel); err != nil {
			// Stored settings that no longer parse must not stop the slideshow: fall back to the
			// file and say so, rather than refusing to start on a screen nobody is looking at.
			slog.Warn("ignoring unreadable saved settings, using the config file", "error", err)
		} else if err := sel.Compile(); err != nil {
			slog.Warn("ignoring invalid saved settings, using the config file", "error", err)
		} else {
			p.sel = sel
		}
	}
	if savedFrame, err := hist.LoadSettings(ctx, store.KeyFrame); err != nil {
		return nil, err
	} else if savedFrame != nil {
		frame := config.FrameDefaults()
		if err := json.Unmarshal(savedFrame, &frame); err != nil {
			slog.Warn("ignoring unreadable saved frame settings, using defaults", "error", err)
		} else {
			frame.Normalise()
			p.frame = frame
		}
	}
	return p, nil
}

// Frame returns the live presentation settings.
func (p *Planner) Frame() config.Frame {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.frame
}

// UpdateFrame validates, applies and persists presentation settings. Unlike selection settings,
// these change nothing about which photos are eligible, so the library snapshot survives.
func (p *Planner) UpdateFrame(ctx context.Context, frame config.Frame) error {
	frame.Normalise()
	raw, err := json.Marshal(frame)
	if err != nil {
		return fmt.Errorf("encode frame settings: %w", err)
	}
	if err := p.hist.SaveSettings(ctx, store.KeyFrame, raw); err != nil {
		return err
	}
	p.mu.Lock()
	p.frame = frame
	p.mu.Unlock()
	return nil
}

// Settings returns the live tuning parameters.
func (p *Planner) Settings() config.Selection {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sel
}

// UpdateSettings validates, applies and persists new tuning parameters.
func (p *Planner) UpdateSettings(ctx context.Context, sel config.Selection) error {
	sel.Normalise()
	if err := sel.Compile(); err != nil {
		return err
	}
	raw, err := json.Marshal(sel)
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if err := p.hist.SaveSettings(ctx, store.KeySelection, raw); err != nil {
		return err
	}

	p.mu.Lock()
	p.sel = sel
	// Which albums are eligible is part of these settings, so the cached library no longer
	// describes what was asked for.
	p.snapshot = nil
	p.mu.Unlock()
	return nil
}

// Library returns the current snapshot, refreshing it when stale.
func (p *Planner) Library(ctx context.Context) ([]immich.Album, []immich.Asset, time.Time, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	ttl := time.Duration(p.cfg.Immich.RefreshInterval)
	if p.snapshot != nil && time.Since(p.snapshot.takenAt) < ttl {
		s := p.snapshot
		return s.albums, s.assets, s.takenAt, nil
	}

	viewers, err := p.viewerIDs(ctx)
	if err != nil {
		return nil, nil, time.Time{}, err
	}

	albums, err := p.src.Albums(ctx, viewers)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	// Read the field directly: this method already holds the mutex, and Settings() takes it too.
	src := p.sel.Sources
	assets, err := p.src.Pool(ctx, immich.PoolSpec{
		Viewers:         viewers,
		IncludePartners: p.cfg.Immich.PartnersIncluded(),
		NoAlbums:        !src.AlbumsUsed(),
		AlbumIDs:        src.AlbumIDs,
		Favorites:       src.Favorites,
		MinRating:       ratingThreshold(src),
		Recent:          src.Recent,
		RecentByAdded:   src.RecentBy == "added",
		IncludeVideos:   src.IncludeVideos,
	})
	if err != nil {
		return nil, nil, time.Time{}, err
	}

	// Filtering here rather than in SQL keeps the rules in one readable, testable place — and the
	// counts are what the console shows, because a filter nobody can see is a filter nobody trusts.
	before := len(assets)
	if src.ScreenshotsExcluded() {
		kept := assets[:0:0]
		for _, a := range assets {
			if !selection.LooksLikeScreenshot(a) {
				kept = append(kept, a)
			}
		}
		p.droppedScreenshots = before - len(kept)
		assets = kept
	} else {
		p.droppedScreenshots = 0
	}
	if src.DuplicatesExcluded() {
		n := len(assets)
		assets = selection.Dedupe(assets)
		p.droppedDuplicates = n - len(assets)
	} else {
		p.droppedDuplicates = 0
	}

	// Who appears in what, counted over the pool rather than the whole library: the number that
	// matters for balancing is "how often would this person come up on the wall", and somebody who
	// fills an album nobody selected does not come up at all.
	ids := make([]string, 0, len(assets))
	for _, a := range assets {
		ids = append(ids, a.ID)
	}
	people, err := p.src.People(ctx, ids)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	faces, err := p.src.Faces(ctx, ids)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	inAsset := make(map[string][]string, len(faces))
	for id, fs := range faces {
		for _, f := range fs {
			if f.PersonID != "" {
				inAsset[id] = append(inAsset[id], f.PersonID)
			}
		}
	}

	p.snapshot = &snapshot{
		albums: albums, assets: assets, takenAt: time.Now(),
		people: people, inAsset: inAsset,
	}
	return albums, assets, p.snapshot.takenAt, nil
}

// Invalidate drops the cached snapshot, so the next plan re-reads the library. The admin UI calls
// this after a settings change that alters what is eligible.
func (p *Planner) Invalidate() {
	p.mu.Lock()
	p.snapshot = nil
	p.mu.Unlock()
}

func (p *Planner) viewerIDs(ctx context.Context) ([]string, error) {
	users, err := p.src.ResolveViewers(ctx, p.cfg.Immich.Viewers)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(users))
	for _, u := range users {
		ids = append(ids, u.ID)
	}
	return ids, nil
}

// BucketView returns what the sampler currently believes about the library: every bucket it would
// draw from, with the weight that decides how often. The admin UI renders this to make the
// weighting arguable instead of mysterious.
func (p *Planner) BucketView(ctx context.Context) ([]selection.Bucket, error) {
	albums, assets, _, err := p.Library(ctx)
	if err != nil {
		return nil, err
	}
	// Weights do not depend on the stream of random numbers, so a fixed seed keeps this view
	// stable between refreshes rather than jittering for no reason.
	rng := rand.New(rand.NewPCG(1, 2))
	return selection.NewSampler(assets, albums, p.Settings().Options(), rng).Buckets(), nil
}

// Neighbours returns the photographs either side of one, within the source it came from.
//
// This is the filmstrip's data, and it is deliberately not the plan: the plan is a curated sequence
// drawn from everywhere, while this is "what else was there at the time". A viewer who stops on a
// photograph and wants the rest of that afternoon is asking about the album, not about the
// slideshow — and every burst frame the clustering collapsed lives here too, which is the only
// place they can be seen at all.
//
// Ordered by capture time, because that is the order the photographs happened in.
func (p *Planner) Neighbours(ctx context.Context, bucketKey, assetID string, span int) (Strip, error) {
	if span <= 0 {
		span = 40
	}
	albums, assets, _, err := p.Library(ctx)
	if err != nil {
		return Strip{}, err
	}

	inSource := make([]immich.Asset, 0, 256)
	for _, a := range assets {
		if belongsTo(a, bucketKey) {
			inSource = append(inSource, a)
		}
	}
	if len(inSource) == 0 {
		return Strip{}, fmt.Errorf("no photographs in %q", bucketKey)
	}
	sort.Slice(inSource, func(i, j int) bool { return inSource[i].TakenAt.Before(inSource[j].TakenAt) })

	at := 0
	for i, a := range inSource {
		if a.ID == assetID {
			at = i
			break
		}
	}

	// A window centred on the photograph, clamped to the ends rather than wrapped: an album has a
	// first and a last picture, and pretending it is a ring would hide that.
	half := span / 2
	from := at - half
	if from < 0 {
		from = 0
	}
	to := from + span
	if to > len(inSource) {
		to = len(inSource)
		from = max(0, to-span)
	}
	window := inSource[from:to]

	// Faces come along, because a frame stepped onto from the strip is shown exactly as the
	// slideshow would show it — filled, panned and biased at the subject. Without them the pan would
	// behave differently here than anywhere else, for no reason a viewer could work out.
	ids := make([]string, 0, len(window))
	for _, a := range window {
		ids = append(ids, a.ID)
	}
	faces, err := p.src.Faces(ctx, ids)
	if err != nil {
		return Strip{}, err
	}

	name := bucketKey
	for _, al := range albums {
		if al.ID == bucketKey {
			name = al.Name
			break
		}
	}

	return Strip{
		Source: bucketKey,
		Name:   name,
		Assets: window,
		Faces:  faces,
		At:     at - from,
	}, nil
}

// Strip is a window of one source, with everything a frame needs to show any of it.
type Strip struct {
	Source string
	Name   string
	Assets []immich.Asset
	Faces  map[string][]immich.Face
	// At is where the photograph asked about sits within the window.
	At int
}

// belongsTo reports whether an asset is in a bucket, which is an album for a real one and a pool for
// a virtual one — the same two cases the sampler builds buckets from.
func belongsTo(a immich.Asset, key string) bool {
	for _, id := range a.AlbumIDs {
		if id == key {
			return true
		}
	}
	for _, pool := range a.Pools {
		if string(pool) == key {
			return true
		}
	}
	return false
}

// Options tune a single plan.
type Options struct {
	Device string
	Slots  int
	Seed   uint64
	// Record writes the plan into playback history. The TV reports what it actually displayed, so
	// only that path should record; previews in the admin UI must not pollute history.
	Record bool

	// ScreenW and ScreenH are what the asking screen says it has, in device pixels. Whether one
	// photograph can fill a screen is a question about a particular screen, and the screens tell us
	// — see the viewport a player reports with every batch. Zero falls back to 1080p, which is what
	// a television is until it says otherwise.
	ScreenW, ScreenH int
}

// Plan draws the next slots.
func (p *Planner) Plan(ctx context.Context, opts Options) ([]Slot, Diagnostics, error) {
	started := time.Now()
	if opts.Slots <= 0 {
		opts.Slots = 1
	}
	if opts.Device == "" {
		opts.Device = "unknown"
	}

	stage := time.Now()
	albums, assets, takenAt, err := p.Library(ctx)
	if err != nil {
		return nil, Diagnostics{}, err
	}
	if len(assets) == 0 {
		return nil, Diagnostics{}, fmt.Errorf("nothing to show: the pool is empty")
	}
	libraryTime := time.Since(stage)

	sel := p.Settings()

	stage = time.Now()
	recent, err := p.hist.ShownSince(ctx, time.Now().Add(-time.Duration(sel.HistoryWindow)))
	if err != nil {
		return nil, Diagnostics{}, err
	}
	refs, err := p.hist.LastShown(ctx, sel.Diversity.ReferenceSlots)
	if err != nil {
		return nil, Diagnostics{}, err
	}
	historyTime := time.Since(stage)

	// A photograph somebody has thrown out from the sofa. Read per plan rather than filtered into
	// the library snapshot, because the snapshot lives for fifteen minutes and "never show me that
	// again" has to mean the next slot, not the next quarter of an hour.
	disliked, err := p.hist.VerdictSet(ctx, store.VerdictDislike)
	if err != nil {
		return nil, Diagnostics{}, err
	}
	liked, err := p.hist.VerdictSet(ctx, store.VerdictLike)
	if err != nil {
		return nil, Diagnostics{}, err
	}

	stage = time.Now()
	similar := map[string]bool{}
	if sel.Diversity.On() {
		similar, err = p.src.SimilarTo(ctx, refs, sel.Diversity.Neighbours, sel.Diversity.MaxDistance)
		if err != nil {
			return nil, Diagnostics{}, err
		}
	}
	similarTime := time.Since(stage)

	diag := Diagnostics{
		PoolAssets:         len(assets),
		ExcludedDisliked:   countIn(assets, disliked),
		ExcludedRecent:     countIn(assets, recent),
		ExcludedSimilar:    countIn(assets, similar),
		LibraryAge:         time.Since(takenAt),
		DroppedDuplicates:  p.droppedDuplicates,
		DroppedScreenshots: p.droppedScreenshots,
		LibraryTime:        libraryTime,
		HistoryTime:        historyTime,
		SimilarTime:        similarTime,
	}

	// Assets drawn during this batch join the veto set as we go, so a plan does not repeat itself
	// before its history rows even exist.
	drawnNow := map[string]bool{}

	sopts := sel.Options()

	// Who is in the photograph, as an opinion about the photograph rather than about its album.
	p.mu.Lock()
	snap := p.snapshot
	p.mu.Unlock()
	if snap != nil && (len(sel.FaceWeights) > 0 || sel.FaceBalance > 0) {
		faceless := 0
		for _, a := range assets {
			if len(snap.inAsset[a.ID]) == 0 {
				faceless++
			}
		}
		balance := selection.NewFaceBalance(snap.people, snap.inAsset,
			sel.FaceWeights, sel.FaceBalance, faceless)
		sopts.AssetWeight = balance.Of
	}
	// Two kinds of veto. These are the ones that may not be overruled however hard the sampler is
	// finding it: the same photograph twice in one sitting is far more visible than a repeat from
	// yesterday, and a photograph somebody threw out should stay thrown out.
	sopts.Exclude = func(a immich.Asset) string {
		switch {
		case drawnNow[a.ID]:
			return "already in this plan"
		case disliked[a.ID]:
			return "thrown out from the frame"
		default:
			return ""
		}
	}
	// And these are the ones that give way when nothing better turns up. Showing something from
	// last week is the mildest possible failure.
	sopts.Reject = func(a immich.Asset) string {
		switch {
		case recent[a.ID]:
			return "shown within the history window"
		case similar[a.ID]:
			return "looks like something shown recently"
		default:
			return ""
		}
	}

	seed := opts.Seed
	if seed == 0 {
		seed = rand.Uint64()
	}
	diag.Seed = seed
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))

	stage = time.Now()
	sampler := selection.NewSampler(assets, albums, sopts, rng)
	for _, b := range sampler.Buckets() {
		diag.Buckets++
		diag.Moments += len(b.Clusters)
	}

	slots := make([]Slot, 0, opts.Slots)
	sources := map[string]bool{}
	ids := make([]string, 0, opts.Slots)

	for range opts.Slots {
		pick, ok := sampler.Next()
		if !ok {
			break
		}
		drawnNow[pick.Asset.ID] = true
		sources[pick.Bucket] = true
		ids = append(ids, pick.Asset.ID)
		slot := Slot{
			Asset:     pick.Asset,
			Source:    pick.Bucket,
			SourceKey: pick.BucketKey,
			Pool:      pick.Kind,
			Burst:     pick.ClusterSize,
			Share:     pick.Share,
			Passed:    pick.Passed,
			Forced:    pick.Forced,
		}

		slots = append(slots, slot)
	}

	diag.DrawTime = time.Since(stage)

	// Partners, once the slots are settled.
	//
	// A second pass rather than inside the loop, because the interesting check needs a query: a
	// burst's neighbour is frequently the same photograph twice, and two near-identical portraits
	// side by side look like a rendering fault rather than a diptych. Asking the embeddings which
	// candidates are near-duplicates of the subject is the only way to tell, and it is one vector
	// query per pair — worth doing deliberately rather than by accident in the middle of drawing.
	stage = time.Now()
	frame := p.Frame()
	how := selection.Pairing{FromBurst: frame.PairsFromBursts(), Reach: frame.PairReach}
	screenW, screenH := opts.ScreenW, opts.ScreenH
	if screenW <= 0 || screenH <= 0 {
		screenW, screenH = 1920, 1080
	}

	// What makes a photograph a good half of a diptych: one that a half-screen pane suits better
	// than a whole screen does. Portraits are the obvious case and not the only one — an old
	// small-sensor landscape is in exactly the same position, and being told it must be a portrait
	// would leave it as a narrow column for no reason anybody could name.
	fitsHalf := func(a immich.Asset) bool {
		return !frame.FillsAlone(a.Width, a.Height, screenW, screenH, 1) &&
			frame.FillsAlone(a.Width, a.Height, screenW, screenH, 2)
	}

	for i := range slots {
		if frame.PairMode == "never" {
			continue
		}
		a := slots[i].Asset

		// The case pairing was built for: one photograph that cannot fill this screen is shown as a
		// narrow column between two margins, and two of them is simply better than that — whatever
		// shape it happens to be. Pairing one that was fine on its own is a taste, which is what the
		// probability is for, and there it does mean portraits: two landscapes side by side is not
		// a composition anybody asked for.
		needed := fitsHalf(a)
		if !needed {
			if frame.PairMode != "chance" || !a.IsPortrait() ||
				rng.Float64() >= frame.PairPortraits {
				continue
			}
			how.Suits = func(c immich.Asset) bool { return c.IsPortrait() }
		} else {
			how.Suits = fitsHalf
			diag.PairedForFit++
		}

		tooAlike := map[string]bool{}
		if frame.PairMinDistance > 0 {
			near, err := p.src.SimilarTo(ctx, []string{slots[i].Asset.ID}, 24, frame.PairMinDistance)
			if err != nil {
				return nil, Diagnostics{}, err
			}
			tooAlike = near
		}

		partner, found := sampler.Companion(slots[i].Asset, slots[i].SourceKey, how, rng,
			func(a immich.Asset) bool {
				// Already in this batch, thrown out, or so like the subject that showing both would
				// read as a mistake.
				return drawnNow[a.ID] || disliked[a.ID] || tooAlike[a.ID]
			})
		if !found {
			continue
		}
		drawnNow[partner.ID] = true
		ids = append(ids, partner.ID)
		slots[i].Companion = &partner
		diag.Paired++
	}
	diag.PairTime = time.Since(stage)

	// Faces come back for the whole batch in one query — the cost that made face bias impractical
	// over the HTTP API is simply gone here.
	stage = time.Now()
	faces, err := p.src.Faces(ctx, ids)
	if err != nil {
		return nil, Diagnostics{}, err
	}
	for i := range slots {
		slots[i].Faces = faces[slots[i].Asset.ID]
		if slots[i].Companion != nil {
			slots[i].CompanionFaces = faces[slots[i].Companion.ID]
		}
		if liked[slots[i].Asset.ID] {
			slots[i].Verdict = store.VerdictLike
		}
	}
	diag.FacesTime = time.Since(stage)

	if opts.Record {
		now := time.Now()
		for _, s := range slots {
			if err := p.hist.Record(ctx, opts.Device, s.Asset.ID, s.Source, now); err != nil {
				return nil, Diagnostics{}, err
			}
		}
	}

	diag.DistinctSources = len(sources)
	diag.Elapsed = time.Since(started)
	return slots, diag, nil
}

// ratingThreshold turns the pool's on/off switch and its threshold into the single number the
// transport understands.
func ratingThreshold(src config.Sources) int {
	if !src.Rated {
		return 0
	}
	return src.MinRating
}

func countIn(assets []immich.Asset, set map[string]bool) int {
	n := 0
	for _, a := range assets {
		if set[a.ID] {
			n++
		}
	}
	return n
}
