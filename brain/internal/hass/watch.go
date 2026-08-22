package hass

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"
)

// DefaultPollInterval is how often the watched entities are re-read. Five seconds is well inside
// what anyone glancing at a wall would call live, and a handful of small requests a minute is
// nothing to a Home Assistant instance.
const DefaultPollInterval = 5 * time.Second

// Watcher keeps the entities the console has placed on screen fresh.
//
// It watches only those, and that set is also the allowlist for commands: the brain will not act on
// an entity nobody put on a frame. This matters more than it looks — the brain's HTTP surface has
// no authentication because it serves a television on a home network, so "anything reachable can
// control anything in Home Assistant" would be an unpleasant thing to have built by accident.
type Watcher struct {
	interval time.Duration

	mu     sync.RWMutex
	client *Client
	want   []string
	tiles  map[string]Tile
	err    string
	fresh  time.Time

	// Scene support, kept apart because it is a different question with a different lifetime: which
	// scenes a light belongs to changes when somebody edits a scene, not every five seconds.
	wantScenes []string
	scenes     map[string][]Scene
	sceneCfg   map[string]sceneConfig
	sceneAt    time.Time
	sceneRun   map[string]time.Time

	wake     chan struct{}
	onChange func()
}

// Interest is what the screens currently need watched: the entities on a frame, and the subset of
// those lights whose scenes a widget offers.
type Interest struct {
	Entities []string
	Scenes   []string
}

// NewWatcher builds a watcher. onChange is called whenever a watched entity's rendering changes, so
// the server can push the new snapshot to every screen.
//
// The client can be swapped later, because the instance is something the console can point at:
// a watcher that started with nothing configured has to be able to come alive without a restart.
func NewWatcher(client *Client, interval time.Duration, onChange func()) *Watcher {
	if interval <= 0 {
		interval = DefaultPollInterval
	}
	return &Watcher{
		client:   client,
		interval: interval,
		tiles:    map[string]Tile{},
		wake:     make(chan struct{}, 1),
		onChange: onChange,
	}
}

// Configure points the watcher at a different instance, forgetting everything it read from the old
// one — a value from the previous instance surviving the switch would be a lie with a timestamp.
func (w *Watcher) Configure(cfg Config) {
	w.mu.Lock()
	w.client = New(cfg)
	w.tiles = map[string]Tile{}
	w.err = ""
	w.fresh = time.Time{}
	w.mu.Unlock()

	w.poke()
	if w.onChange != nil {
		w.onChange()
	}
}

// Configured reports whether there is an instance to talk to.
func (w *Watcher) Configured() bool { return w != nil && w.conn().Configured() }

func (w *Watcher) conn() *Client {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.client
}

// Watch replaces the set of entities being polled. Called whenever the frame settings change, since
// the widgets are what decide which entities matter.
func (w *Watcher) Watch(in Interest) {
	want, seen := unique(in.Entities)
	wantScenes, _ := unique(in.Scenes)

	w.mu.Lock()
	same := equal(want, w.want) && equal(wantScenes, w.wantScenes)
	if !equal(wantScenes, w.wantScenes) {
		// A light that nobody offers scenes for any more should not keep them, and one newly asked
		// for needs the index rebuilt now rather than at the next five-minute boundary.
		w.sceneAt = time.Time{}
	}
	w.want = want
	w.wantScenes = wantScenes
	// Drop what nobody is showing any more, so a snapshot describes the current overlay rather than
	// everything ever configured.
	for id := range w.tiles {
		if !seen[id] {
			delete(w.tiles, id)
		}
	}
	w.mu.Unlock()

	if !same {
		w.poke()
	}
}

func unique(in []string) ([]string, map[string]bool) {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out, seen
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Snapshot is what the screens receive: every watched entity, plus how the instance is doing.
type Snapshot struct {
	Tiles map[string]Tile `json:"tiles"`
	// Error is the last failure to reach Home Assistant, empty when the last poll succeeded. The
	// frame shows it as a quiet marker on the affected tiles rather than as an error screen.
	Error string `json:"error,omitempty"`
	// UpdatedAt is when the values were last confirmed, so a client can decide for itself whether a
	// number has gone stale enough to stop trusting.
	UpdatedAt time.Time `json:"updated_at,omitempty"`
	// Configured is false when no instance is set up at all, which the console needs to distinguish
	// from one that is simply unreachable.
	Configured bool `json:"configured"`
}

// Snapshot returns the current values.
func (w *Watcher) Snapshot() Snapshot {
	if w == nil {
		return Snapshot{Tiles: map[string]Tile{}}
	}
	w.mu.RLock()
	defer w.mu.RUnlock()

	tiles := make(map[string]Tile, len(w.tiles))
	for id, t := range w.tiles {
		tiles[id] = t
	}
	return Snapshot{
		Tiles:      tiles,
		Error:      w.err,
		UpdatedAt:  w.fresh,
		Configured: w.client.Configured(),
	}
}

// All lists every entity on the instance, for the console's picker. Not cached: it is asked for by
// a person opening a dropdown, not by a screen.
func (w *Watcher) All(ctx context.Context) ([]State, error) {
	return w.conn().States(ctx)
}

// Run polls until the context is cancelled. It keeps running while nothing is configured, because
// an instance can be pointed at from the console at any time and a loop that exited at startup
// would need a restart to notice.
func (w *Watcher) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		w.refreshScenes(ctx)
		w.poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.wake:
		}
	}
}

// poke asks the loop to poll now rather than at the next tick — after a command, or when the
// watched set changes. Non-blocking: a wake already queued is a wake.
func (w *Watcher) poke() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Watcher) poll(ctx context.Context) {
	w.mu.RLock()
	want := append([]string(nil), w.want...)
	client := w.client
	w.mu.RUnlock()
	if len(want) == 0 || !client.Configured() {
		return
	}

	// The scenes belonging to the watched lights are read too, for their activation timestamps. They
	// are not shown anywhere; they are how the frame knows which scene a lamp is currently wearing
	// when two of them make it look the same.
	scenes := w.sceneEntities()

	// Concurrently, because one unreachable entity must not hold up the rest: a sequential pass
	// through six entities behind a ten-second timeout can outlive several poll intervals.
	type result struct {
		tile Tile
		err  error
	}
	results := make([]result, len(want))
	runs := make([]time.Time, len(scenes))
	var wg sync.WaitGroup
	for i, id := range want {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state, err := client.State(ctx, id)
			if err != nil {
				results[i] = result{tile: Unavailable(id), err: err}
				return
			}
			results[i] = result{tile: Read(state)}
		}()
	}
	for i, id := range scenes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state, err := client.State(ctx, id)
			if err != nil {
				return
			}
			// A scene's state is the moment it was last run, or "unknown" if it never has been.
			if at, err := time.Parse(time.RFC3339, state.State); err == nil {
				runs[i] = at
			}
		}()
	}
	wg.Wait()

	found := map[string]time.Time{}
	for i, at := range runs {
		if !at.IsZero() {
			found[scenes[i]] = at
		}
	}
	if len(found) > 0 {
		w.noteSceneRuns(found)
	}
	// Attached after the scene timestamps are in, so a tile never carries a stamp from last poll.
	for i := range results {
		if results[i].tile.Domain == "light" {
			results[i].tile.Scenes = w.sceneList(results[i].tile.Entity)
		}
	}

	if ctx.Err() != nil {
		return
	}

	changed := false
	var lastErr error
	w.mu.Lock()
	for _, r := range results {
		if r.err != nil {
			lastErr = r.err
		}
		if !sameTile(w.tiles[r.tile.Entity], r.tile) {
			changed = true
		}
		w.tiles[r.tile.Entity] = r.tile
	}
	if lastErr == nil {
		w.err = ""
		w.fresh = time.Now()
	} else {
		w.err = lastErr.Error()
	}
	w.mu.Unlock()

	if changed && w.onChange != nil {
		w.onChange()
	}
}

// sameTile compares two renderings. Comparing the encoded form rather than the fields is not
// laziness: the snapshot is what goes to the screens, so "did anything change" is exactly "would
// the screens receive different bytes".
func sameTile(a, b Tile) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return string(x) == string(y)
}

// Command is one act on one entity, as asked for by a remote control.
type Command struct {
	Entity string `json:"entity"`
	// Action is toggle | set_temperature | set_brightness | set_hvac_mode | set_preset_mode |
	// activate_scene.
	Action string  `json:"action"`
	Value  float64 `json:"value,omitempty"`
	// Mode carries whatever the action names rather than measures: an HVAC mode, a preset, a scene.
	Mode string `json:"mode,omitempty"`
}

// call is the service invocation a command turns into. Target exists because one command does not
// act on its own entity: activating a scene targets the scene, not the light that offered it.
type call struct {
	Domain  string
	Service string
	Data    map[string]any
	Target  string
}

// Apply carries out a command and re-reads the entity, so the change is confirmed by Home Assistant
// rather than merely assumed. The client shows its own optimistic value in the meantime; this is
// what eventually overrules it.
func (w *Watcher) Apply(ctx context.Context, cmd Command) error {
	w.mu.RLock()
	client := w.client
	watched := false
	for _, id := range w.want {
		if id == cmd.Entity {
			watched = true
			break
		}
	}
	tile := w.tiles[cmd.Entity]
	w.mu.RUnlock()

	if !client.Configured() {
		return fmt.Errorf("home assistant is not configured")
	}
	if !watched {
		// The allowlist, and the reason it exists: the brain acts on what somebody deliberately put
		// on a screen, not on whatever an unauthenticated caller names.
		return fmt.Errorf("%s is not on any frame", cmd.Entity)
	}

	call, err := plan(tile, cmd)
	if err != nil {
		return err
	}
	if call.Data == nil {
		call.Data = map[string]any{}
	}
	target := call.Target
	if target == "" {
		target = cmd.Entity
	}
	call.Data["entity_id"] = target

	if err := client.CallService(ctx, call.Domain, call.Service, call.Data); err != nil {
		return err
	}
	slog.Debug("home assistant command", "entity", target, "service", call.Domain+"."+call.Service)

	// Some integrations take a moment to report the new state, and polling immediately would fetch
	// the old one and make the frame flicker back. One short beat, then a poll.
	go func() {
		timer := time.NewTimer(700 * time.Millisecond)
		defer timer.Stop()
		<-timer.C
		w.poke()
	}()
	return nil
}

// plan turns a command into the service call it means for that entity's domain.
func plan(tile Tile, cmd Command) (call, error) {
	// Activating a scene is the one command whose target is not the widget's own entity. It is
	// still bounded: only a scene this light is actually part of, so offering scenes on a widget
	// does not become a way to run any scene in the house.
	if cmd.Action == "activate_scene" {
		for _, s := range tile.Scenes {
			if s.Entity == cmd.Mode {
				return call{Domain: "scene", Service: "turn_on", Target: cmd.Mode}, nil
			}
		}
		return call{}, fmt.Errorf("%s is not a scene of %s", cmd.Mode, cmd.Entity)
	}

	switch Domain(cmd.Entity) {
	case "climate":
		switch cmd.Action {
		case "set_temperature":
			return call{Domain: "climate", Service: "set_temperature",
				Data: map[string]any{"temperature": tile.Quantise(cmd.Value)}}, nil
		case "set_hvac_mode":
			if !slices.Contains(tile.HvacModes, cmd.Mode) && len(tile.HvacModes) > 0 {
				return call{}, fmt.Errorf("%s has no mode %q", cmd.Entity, cmd.Mode)
			}
			return call{Domain: "climate", Service: "set_hvac_mode",
				Data: map[string]any{"hvac_mode": cmd.Mode}}, nil
		case "set_preset_mode":
			if !slices.Contains(tile.PresetModes, cmd.Mode) {
				return call{}, fmt.Errorf("%s has no preset %q", cmd.Entity, cmd.Mode)
			}
			return call{Domain: "climate", Service: "set_preset_mode",
				Data: map[string]any{"preset_mode": cmd.Mode}}, nil
		case "toggle":
			mode := tile.PreferredMode()
			if tile.Mode != "off" && tile.Mode != "" {
				mode = "off"
			}
			return call{Domain: "climate", Service: "set_hvac_mode",
				Data: map[string]any{"hvac_mode": mode}}, nil
		}
	case "light":
		switch cmd.Action {
		case "toggle":
			return call{Domain: "light", Service: "toggle"}, nil
		case "set_brightness":
			pct := int(cmd.Value)
			if pct <= 0 {
				// Dimming to nothing means turning it off. Some integrations accept a brightness of
				// zero and then sit there, lit, at their minimum.
				return call{Domain: "light", Service: "turn_off"}, nil
			}
			if pct > 100 {
				pct = 100
			}
			return call{Domain: "light", Service: "turn_on",
				Data: map[string]any{"brightness_pct": pct}}, nil
		}
	case "switch":
		if cmd.Action == "toggle" {
			return call{Domain: "switch", Service: "toggle"}, nil
		}
	}
	return call{}, fmt.Errorf("cannot %s a %s entity", cmd.Action, Domain(cmd.Entity))
}
