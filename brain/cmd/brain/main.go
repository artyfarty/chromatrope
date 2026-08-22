// Command brain is the chromatrope selection service.
//
// Its subcommands exist to make the selection model inspectable: `users` shows whose library can
// be shown, `probe` exercises the whole read path, and `plan` draws slots the way the slideshow
// would and explains each one. The debugging surface comes before the HTTP surface on purpose —
// this model is tuned by looking at what it picks, and the browser admin UI grows out of the same
// numbers.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/hass"
	"chromatrope/brain/internal/httpapi"
	"chromatrope/brain/internal/immich"
	"chromatrope/brain/internal/immich/pg"
	"chromatrope/brain/internal/media"
	"chromatrope/brain/internal/playlist"
	"chromatrope/brain/internal/selection"
	"chromatrope/brain/internal/store"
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
	device := flag.String("device", "cli", "device name recorded in playback history (plan)")
	record := flag.Bool("record", false, "write the drawn slots into playback history (plan)")
	addr := flag.String("addr", ":8477", "address the HTTP server listens on (serve)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	switch flag.Arg(0) {
	case "users":
		return listUsers(ctx, cfg)
	case "probe":
		return probe(ctx, cfg)
	case "plan":
		return plan(ctx, cfg, *slots, *seed, *device, *record)
	case "serve":
		return serve(ctx, cfg, *addr)
	default:
		return fmt.Errorf("usage: brain [-config path] " +
			"{serve [-addr :port] | users | probe | plan [-n slots] [-seed n] [-device name] [-record]}")
	}
}

// session is a connected store plus the viewer perspective the commands work in.
type session struct {
	store   *pg.Store
	viewers []immich.User
	ids     []string
	spec    immich.PoolSpec
}

func open(ctx context.Context, cfg *config.Config) (*session, error) {
	store, err := pg.Open(ctx, cfg.Immich.DB)
	if err != nil {
		return nil, err
	}

	viewers, err := store.ResolveViewers(ctx, cfg.Immich.Viewers)
	if err != nil {
		store.Close()
		return nil, err
	}
	ids := make([]string, 0, len(viewers))
	for _, u := range viewers {
		ids = append(ids, u.ID)
	}

	return &session{
		store:   store,
		viewers: viewers,
		ids:     ids,
		spec: immich.PoolSpec{
			Viewers:         ids,
			IncludePartners: cfg.Immich.PartnersIncluded(),
			Favorites:       true,
			MinRating:       4,
			Recent:          500,
		},
	}, nil
}

func (s *session) describe() string {
	if len(s.viewers) == 0 {
		return "every account on the server"
	}
	names := make([]string, 0, len(s.viewers))
	for _, u := range s.viewers {
		names = append(names, u.Label())
	}
	return strings.Join(names, ", ")
}

func listUsers(ctx context.Context, cfg *config.Config) error {
	store, err := pg.Open(ctx, cfg.Immich.DB)
	if err != nil {
		return err
	}
	defer store.Close()

	users, err := store.Users(ctx)
	if err != nil {
		return err
	}

	selected := map[string]bool{}
	if resolved, err := store.ResolveViewers(ctx, cfg.Immich.Viewers); err == nil {
		for _, u := range resolved {
			selected[u.ID] = true
		}
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "  \tNAME\tEMAIL\tROLE")
	for _, u := range users {
		marker := " "
		if selected[u.ID] || len(cfg.Immich.Viewers) == 0 {
			marker = "*"
		}
		role := "user"
		if u.Admin {
			role = "admin"
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", marker, u.Name, u.Email, role)
	}
	w.Flush()
	fmt.Println("\n  * = whose library the frame shows (configure with immich.viewers)")
	return nil
}

func probe(ctx context.Context, cfg *config.Config) error {
	started := time.Now()
	s, err := open(ctx, cfg)
	if err != nil {
		return err
	}
	defer s.store.Close()
	fmt.Printf("connected and schema verified in %s\n", took(started))
	fmt.Printf("showing the library of: %s\n\n", s.describe())

	albums, err := timed("albums", func() ([]immich.Album, error) { return s.store.Albums(ctx, s.ids) })
	if err != nil {
		return err
	}
	reportAlbums(albums)

	assets, err := timed("pool", func() ([]immich.Asset, error) { return s.store.Pool(ctx, s.spec) })
	if err != nil {
		return err
	}
	reportPool(assets)

	faces, err := timed("faces", func() (map[string][]immich.Face, error) {
		return s.store.Faces(ctx, nil)
	})
	if err != nil {
		return err
	}
	reportFaces(assets, faces)

	return nil
}

// serve runs the HTTP surface: the render plan a frame consumes, and the admin UI that tunes it.
func serve(ctx context.Context, cfg *config.Config, addr string) error {
	s, err := open(ctx, cfg)
	if err != nil {
		return err
	}
	defer s.store.Close()

	hist, err := store.Open(cfg.Store.Path)
	if err != nil {
		return err
	}
	defer hist.Close()

	planner, err := playlist.New(ctx, s.store, hist, cfg)
	if err != nil {
		return err
	}
	mediaSrv := media.New(s.store, cfg.Immich)

	api := httpapi.New(planner, s.store, hist, mediaSrv, cfg)

	// Home Assistant is optional, and the watcher runs whether or not it is configured yet: the
	// instance can be pointed at from the console at any time, and a connector that had to be
	// restarted to notice would make that a two-step operation for no reason.
	hassSet, err := httpapi.LoadHASSSettings(ctx, hist, cfg.HASS)
	if err != nil {
		return err
	}
	watcher := hass.NewWatcher(hass.New(hassSet.Client()),
		time.Duration(cfg.HASS.PollInterval), api.PublishWidgets)
	api.WithHomeAssistant(watcher, hassSet)

	if link, err := httpapi.LoadImmichLink(ctx, hist); err != nil {
		return err
	} else if link != "" {
		api.WithImmichLink(link)
	}
	go watcher.Run(ctx)
	if hassSet.Configured() {
		slog.Info("home assistant configured", "url", hassSet.BaseURL,
			"poll", time.Duration(cfg.HASS.PollInterval))
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	transports := mediaSrv.Describe()
	slog.Info("brain listening", "addr", addr, "viewers", s.describe(),
		"media_from_disk", transports["disk"], "media_via_api", transports["api"])
	if transports["disk"] == false && transports["api"] == false {
		slog.Warn("no media transport configured: set immich.media_root (sidecar) or immich.api.*")
	}

	// Warm the library snapshot before the first request, so opening the admin UI does not stall
	// on a cold pool assembly.
	go func() {
		if _, _, _, err := planner.Library(ctx); err != nil {
			slog.Error("initial library load failed", "error", err)
		}
	}()

	errs := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errs <- err
		}
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}

// plan draws slots the way the slideshow would, and shows why each one was chosen.
func plan(ctx context.Context, cfg *config.Config, slots int, seed uint64, device string, record bool) error {
	s, err := open(ctx, cfg)
	if err != nil {
		return err
	}
	defer s.store.Close()

	hist, err := store.Open(cfg.Store.Path)
	if err != nil {
		return err
	}
	defer hist.Close()

	planner, err := playlist.New(ctx, s.store, hist, cfg)
	if err != nil {
		return err
	}
	fmt.Printf("  showing the library of: %s\n\n", s.describe())

	drawn, diag, err := planner.Plan(ctx, playlist.Options{
		Device: device,
		Slots:  slots,
		Seed:   seed,
		Record: record,
	})
	if err != nil {
		return err
	}

	fmt.Printf("  %d assets in %d buckets, %d distinct moments after burst clustering\n",
		diag.PoolAssets, diag.Buckets, diag.Moments)
	fmt.Printf("  vetoed: %d seen within the history window, %d too similar to what was shown last\n",
		diag.ExcludedRecent, diag.ExcludedSimilar)
	fmt.Printf("  timings: library %s, history %s, similarity %s, draw %s, faces %s (total %s)\n",
		ms(diag.LibraryTime), ms(diag.HistoryTime), ms(diag.SimilarTime),
		ms(diag.DrawTime), ms(diag.FacesTime), ms(diag.Elapsed))
	fmt.Printf("  drawing %d slots (seed %d)\n\n", slots, diag.Seed)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "  #\tSOURCE\tPOOL\tBURST\tTAKEN\tSHAPE\tFACES")
	for i, slot := range drawn {
		shape := "landscape"
		if slot.Asset.IsPortrait() {
			shape = "portrait"
		} else if slot.Asset.Width == 0 {
			shape = "unknown"
		}
		burst := "-"
		if slot.Burst > 1 {
			burst = fmt.Sprintf("1 of %d", slot.Burst)
		}
		faces := "-"
		if n := len(slot.Faces); n > 0 {
			faces = fmt.Sprintf("%d", n)
		}
		fmt.Fprintf(w, "  %d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			i+1, truncate(slot.Source, 32), slot.Pool, burst,
			slot.Asset.TakenAt.Format("2006-01-02"), shape, faces)
	}
	w.Flush()

	fmt.Printf("\n  %d distinct sources across %d slots", diag.DistinctSources, len(drawn))
	if record {
		fmt.Print(" (recorded in history)")
	}
	fmt.Println()

	if st, err := hist.Stats(ctx); err == nil && st.Records > 0 {
		fmt.Printf("  history holds %d plays of %d assets across %d devices\n",
			st.Records, st.Assets, st.Devices)
	}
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

func timed[T any](label string, fn func() (T, error)) (T, error) {
	start := time.Now()
	v, err := fn()
	if err == nil {
		fmt.Printf("%s: %s\n", label, took(start))
	}
	return v, err
}

func ms(d time.Duration) string { return d.Round(time.Millisecond).String() }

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
