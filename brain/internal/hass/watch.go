package hass

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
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

	wake     chan struct{}
	onChange func()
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
func (w *Watcher) Watch(entities []string) {
	seen := map[string]bool{}
	want := make([]string, 0, len(entities))
	for _, e := range entities {
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		want = append(want, e)
	}
	sort.Strings(want)

	w.mu.Lock()
	same := len(want) == len(w.want)
	if same {
		for i := range want {
			if want[i] != w.want[i] {
				same = false
				break
			}
		}
	}
	w.want = want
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

	// Concurrently, because one unreachable entity must not hold up the rest: a sequential pass
	// through six entities behind a ten-second timeout can outlive several poll intervals.
	type result struct {
		tile Tile
		err  error
	}
	results := make([]result, len(want))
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
	wg.Wait()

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
	// Action is toggle | set_temperature | set_brightness | set_hvac_mode.
	Action string  `json:"action"`
	Value  float64 `json:"value,omitempty"`
	Mode   string  `json:"mode,omitempty"`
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

	domain, service, data, err := plan(tile, cmd)
	if err != nil {
		return err
	}
	data["entity_id"] = cmd.Entity

	if err := client.CallService(ctx, domain, service, data); err != nil {
		return err
	}
	slog.Debug("home assistant command", "entity", cmd.Entity, "service", domain+"."+service)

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
func plan(tile Tile, cmd Command) (domain, service string, data map[string]any, err error) {
	data = map[string]any{}
	switch Domain(cmd.Entity) {
	case "climate":
		switch cmd.Action {
		case "set_temperature":
			return "climate", "set_temperature",
				map[string]any{"temperature": tile.Quantise(cmd.Value)}, nil
		case "set_hvac_mode":
			return "climate", "set_hvac_mode", map[string]any{"hvac_mode": cmd.Mode}, nil
		case "toggle":
			mode := tile.PreferredMode()
			if tile.Mode != "off" && tile.Mode != "" {
				mode = "off"
			}
			return "climate", "set_hvac_mode", map[string]any{"hvac_mode": mode}, nil
		}
	case "light":
		switch cmd.Action {
		case "toggle":
			return "light", "toggle", data, nil
		case "set_brightness":
			pct := int(cmd.Value)
			if pct <= 0 {
				return "light", "turn_off", data, nil
			}
			if pct > 100 {
				pct = 100
			}
			return "light", "turn_on", map[string]any{"brightness_pct": pct}, nil
		}
	case "switch":
		if cmd.Action == "toggle" {
			return "switch", "toggle", data, nil
		}
	}
	return "", "", nil, fmt.Errorf("cannot %s a %s entity", cmd.Action, Domain(cmd.Entity))
}
