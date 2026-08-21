// Command brain is the chromatrope selection service.
//
// For now it offers a single subcommand, `probe`, which exercises the whole read path against a
// real library and reports what it found. That is deliberate: the selection model is tuned by
// looking at what it picks, so the debugging surface comes before the HTTP surface, and the
// browser admin UI will grow out of the same numbers.
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"text/tabwriter"
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/immich/pg"
	"chromatrope/brain/internal/selection"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	cfgPath := flag.String("config", "config.local.yaml", "path to the configuration file")
	slots := flag.Int("n", 20, "how many slots to draw (plan)")
	seed := flag.Uint64("seed", 0, "random seed; 0 picks one, any other value makes the run reproducible")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	switch flag.Arg(0) {
	case "probe":
		return probe(ctx, cfg)
	case "plan":
		return plan(ctx, cfg, *slots, *seed)
	default:
		return fmt.Errorf("usage: brain [-config path] {probe | plan [-n slots] [-seed n]}")
	}
}

// plan draws slots the way the slideshow would, and shows why each one was chosen.
//
// Looking at this output is how the selection model gets tuned — the numbers that matter are not
// "did it run" but whether the mix feels right, so the command prints the bucket weights next to
// the picks they produced.
func plan(ctx context.Context, cfg *config.Config, slots int, seed uint64) error {
	store, err := pg.Open(ctx, cfg.Immich.DB)
	if err != nil {
		return err
	}
	defer store.Close()

	albums, err := store.Albums(ctx)
	if err != nil {
		return err
	}
	assets, err := store.Pool(ctx, immich.PoolSpec{Favorites: true, MinRating: 4, Recent: 500})
	if err != nil {
		return err
	}

	if seed == 0 {
		seed = rand.Uint64()
	}
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	sampler := selection.NewSampler(assets, albums, cfg.Selection.Options(), rng)

	reportBuckets(sampler)

	fmt.Printf("  drawing %d slots (seed %d)\n\n", slots, seed)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "  #\tSOURCE\tPOOL\tBURST\tTAKEN\tSHAPE")
	drawn := map[string]int{}
	for i := 1; i <= slots; i++ {
		pick, ok := sampler.Next()
		if !ok {
			return fmt.Errorf("nothing to show: the pool is empty")
		}
		drawn[pick.Bucket]++
		shape := "landscape"
		if pick.Asset.IsPortrait() {
			shape = "portrait"
		} else if pick.Asset.Width == 0 {
			shape = "unknown"
		}
		burst := "-"
		if pick.ClusterSize > 1 {
			burst = fmt.Sprintf("1 of %d", pick.ClusterSize)
		}
		fmt.Fprintf(w, "  %d\t%s\t%s\t%s\t%s\t%s\n",
			i, truncate(pick.Bucket, 32), pick.Kind, burst,
			pick.Asset.TakenAt.Format("2006-01-02"), shape)
	}
	w.Flush()

	fmt.Printf("\n  %d distinct sources across %d slots\n", len(drawn), slots)
	return nil
}

func reportBuckets(s *selection.Sampler) {
	buckets := s.Buckets()
	total := 0.0
	assets, moments := 0, 0
	for _, b := range buckets {
		total += b.Weight
		assets += b.Assets()
		moments += len(b.Clusters)
	}

	fmt.Printf("  %d buckets, %d assets collapsed into %d distinct moments by burst clustering\n\n",
		len(buckets), assets, moments)

	sorted := append([]selection.Bucket(nil), buckets...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Weight > sorted[j].Weight })

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "  SOURCE\tASSETS\tMOMENTS\tSPREAD\tSHARE")
	for i, b := range sorted {
		if i >= 12 {
			break
		}
		fmt.Fprintf(w, "  %s\t%d\t%d\t%d d\t%.1f%%\n",
			truncate(b.Name, 32), b.Assets(), len(b.Clusters), b.SpreadDays, b.Weight/total*100)
	}
	w.Flush()
	fmt.Println()
}

func probe(ctx context.Context, cfg *config.Config) error {
	started := time.Now()
	store, err := pg.Open(ctx, cfg.Immich.DB)
	if err != nil {
		return err
	}
	defer store.Close()
	fmt.Printf("connected and schema verified in %s\n\n", took(started))

	albums, err := timed("albums", func() ([]immich.Album, error) { return store.Albums(ctx) })
	if err != nil {
		return err
	}
	reportAlbums(albums)

	spec := immich.PoolSpec{Favorites: true, MinRating: 4, Recent: 500}
	assets, err := timed("pool", func() ([]immich.Asset, error) { return store.Pool(ctx, spec) })
	if err != nil {
		return err
	}
	reportPool(assets)

	faces, err := timed("faces", func() (map[string][]immich.Face, error) {
		return store.Faces(ctx, nil)
	})
	if err != nil {
		return err
	}
	reportFaces(assets, faces)

	return nil
}

func timed[T any](label string, fn func() (T, error)) (T, error) {
	start := time.Now()
	v, err := fn()
	if err == nil {
		fmt.Printf("%s: %s\n", label, took(start))
	}
	return v, err
}

func took(since time.Time) string {
	return time.Since(since).Round(time.Millisecond).String()
}

func reportAlbums(albums []immich.Album) {
	total := 0
	events, collections := 0, 0
	for _, al := range albums {
		total += al.Assets
		// The split the sampler weights on: an album whose photos span days is an event, one
		// spanning many months is a curated collection.
		if al.SpreadDays <= 30 {
			events++
		} else {
			collections++
		}
	}
	fmt.Printf("  %d albums, %d album memberships, %d look like events, %d like collections\n\n",
		len(albums), total, events, collections)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "  ALBUM\tASSETS\tSPREAD\tSHAPE")
	for i, al := range albums {
		if i >= 10 {
			break
		}
		shape := "collection"
		if al.SpreadDays <= 30 {
			shape = "event"
		}
		fmt.Fprintf(w, "  %s\t%d\t%d d\t%s\n", truncate(al.Name, 40), al.Assets, al.SpreadDays, shape)
	}
	w.Flush()
	fmt.Println()
}

func reportPool(assets []immich.Asset) {
	byPool := map[immich.Pool]int{}
	portraits, withThumb, noDimensions := 0, 0, 0
	for _, a := range assets {
		for _, p := range a.Pools {
			byPool[p]++
		}
		if a.IsPortrait() {
			portraits++
		}
		if len(a.ThumbHash) > 0 {
			withThumb++
		}
		if a.Width == 0 || a.Height == 0 {
			noDimensions++
		}
	}

	fmt.Printf("  %d assets in the pool: %d from albums, %d favourites, %d rated, %d recent\n",
		len(assets), byPool[immich.PoolAlbum], byPool[immich.PoolFavorite],
		byPool[immich.PoolRated], byPool[immich.PoolRecent])
	fmt.Printf("  %d portraits (%.0f%%), %d with a thumbhash placeholder, %d missing dimensions\n\n",
		portraits, pct(portraits, len(assets)), withThumb, noDimensions)
}

func reportFaces(assets []immich.Asset, faces map[string][]immich.Face) {
	inPool, portraitsWithFaces, portraits := 0, 0, 0
	frameDiffers, frameSame := 0, 0

	byID := make(map[string]immich.Asset, len(assets))
	for _, a := range assets {
		byID[a.ID] = a
		if a.IsPortrait() {
			portraits++
		}
	}

	for id, fs := range faces {
		a, ok := byID[id]
		if !ok {
			continue
		}
		inPool++
		if a.IsPortrait() {
			portraitsWithFaces++
		}
		for _, f := range fs {
			// The coordinate-frame trap: a face box is in the detector's frame, which only
			// sometimes matches the asset. If this ever reads 100% same, the normalisation is
			// untested rather than unnecessary.
			if f.FrameW == a.Width && f.FrameH == a.Height {
				frameSame++
			} else {
				frameDiffers++
			}
		}
	}

	fmt.Printf("  faces on %d assets in the pool; %d of %d portraits have one (%.0f%%)\n",
		inPool, portraitsWithFaces, portraits, pct(portraitsWithFaces, portraits))
	fmt.Printf("  face frames: %d differ from the asset's dimensions, %d happen to match\n",
		frameDiffers, frameSame)
}

func pct(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole) * 100
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
