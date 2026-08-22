package hass

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A Home Assistant that records what it was asked to do.
type instance struct {
	mu    sync.Mutex
	calls []serviceCall
	// states is what /api/states/<id> reports, keyed by entity.
	states map[string]State
}

type serviceCall struct {
	Domain  string
	Service string
	Data    map[string]any
}

func (h *instance) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/services/{domain}/{service}", func(w http.ResponseWriter, r *http.Request) {
		var data map[string]any
		json.NewDecoder(r.Body).Decode(&data)
		h.mu.Lock()
		h.calls = append(h.calls, serviceCall{
			Domain: r.PathValue("domain"), Service: r.PathValue("service"), Data: data,
		})
		h.mu.Unlock()
		w.Write([]byte("[]"))
	})
	mux.HandleFunc("GET /api/states/{id}", func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		st, ok := h.states[r.PathValue("id")]
		h.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(st)
	})
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"message":"API running."}`))
	})
	return mux
}

func (h *instance) made() []serviceCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]serviceCall(nil), h.calls...)
}

func watcher(t *testing.T, states map[string]State) (*Watcher, *instance) {
	t.Helper()
	inst := &instance{states: states}
	srv := httptest.NewServer(inst.handler())
	t.Cleanup(srv.Close)

	w := NewWatcher(New(Config{BaseURL: srv.URL, Token: "test-token"}), time.Hour, func() {})
	return w, inst
}

// The allowlist is the whole of the authorisation model. This surface is unauthenticated because it
// serves a television on a home network, so what it can be made to do has to be bounded by something
// a person can see: a widget somebody deliberately put on a frame.
func TestOnlyEntitiesOnAFrameCanBeCommanded(t *testing.T) {
	w, inst := watcher(t, map[string]State{
		"climate.shown": {EntityID: "climate.shown", State: "heat",
			Attributes: map[string]any{"temperature": 21.0, "current_temperature": 19.5}},
	})
	w.Watch(Interest{Entities: []string{"climate.shown"}})

	err := w.Apply(context.Background(), Command{
		Entity: "lock.front_door", Action: "toggle",
	})
	if err == nil {
		t.Fatal("commanded an entity that is on no frame")
	}
	if !strings.Contains(err.Error(), "not on any frame") {
		t.Errorf("refusal did not say why: %v", err)
	}
	if calls := inst.made(); len(calls) != 0 {
		t.Fatalf("an entity on no frame produced %d service calls: %+v", len(calls), calls)
	}

	// And the one that is on a frame goes through.
	if err := w.Apply(context.Background(), Command{
		Entity: "climate.shown", Action: "set_temperature", Value: 22,
	}); err != nil {
		t.Fatalf("commanding a watched entity failed: %v", err)
	}
	if len(inst.made()) != 1 {
		t.Errorf("a watched entity produced %d service calls", len(inst.made()))
	}
}

// Removing a widget takes the permission away with it.
func TestRemovingAWidgetRevokesItsPermission(t *testing.T) {
	w, _ := watcher(t, map[string]State{
		"light.lamp": {EntityID: "light.lamp", State: "on"},
	})
	w.Watch(Interest{Entities: []string{"light.lamp"}})
	if err := w.Apply(context.Background(), Command{Entity: "light.lamp", Action: "toggle"}); err != nil {
		t.Fatalf("commanding a watched light failed: %v", err)
	}

	w.Watch(Interest{Entities: []string{}})
	if err := w.Apply(context.Background(), Command{Entity: "light.lamp", Action: "toggle"}); err == nil {
		t.Error("a light nobody shows any more is still commandable")
	}
}

// A scene widget must not become a way to run any scene in the house.
func TestOnlyASceneThisLightBelongsToCanBeActivated(t *testing.T) {
	tile := Tile{
		Entity: "light.lamp", Domain: "light",
		Scenes: []Scene{{Entity: "scene.evening", Name: "Evening"}},
	}

	if _, err := plan(tile, Command{
		Entity: "light.lamp", Action: "activate_scene", Mode: "scene.evening",
	}); err != nil {
		t.Errorf("activating a scene this light is part of failed: %v", err)
	}

	_, err := plan(tile, Command{
		Entity: "light.lamp", Action: "activate_scene", Mode: "scene.away_mode",
	})
	if err == nil {
		t.Fatal("a light's scene widget activated a scene it has nothing to do with")
	}
	if !strings.Contains(err.Error(), "not a scene of") {
		t.Errorf("refusal did not say why: %v", err)
	}
}

// A mode the entity does not have is a mistake, not something to forward and hope.
func TestModesAndPresetsAreCheckedAgainstTheEntity(t *testing.T) {
	tile := Tile{
		Entity: "climate.radiator", Domain: "climate",
		HvacModes: []string{"heat", "off"}, PresetModes: []string{"comfort", "eco"},
	}

	for _, c := range []struct {
		name string
		cmd  Command
		ok   bool
	}{
		{"a mode it has", Command{Entity: "climate.radiator", Action: "set_hvac_mode", Mode: "heat"}, true},
		{"a mode it has not", Command{Entity: "climate.radiator", Action: "set_hvac_mode", Mode: "cool"}, false},
		{"a preset it has", Command{Entity: "climate.radiator", Action: "set_preset_mode", Mode: "eco"}, true},
		{"a preset it has not", Command{Entity: "climate.radiator", Action: "set_preset_mode", Mode: "party"}, false},
	} {
		_, err := plan(tile, c.cmd)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, expected ok = %v", c.name, err, c.ok)
		}
	}
}

// Temperatures are snapped to the entity's own step before the call, which also keeps
// 25.700000000000003 off the wall.
func TestTemperaturesAreQuantisedToTheEntitysStep(t *testing.T) {
	tile := Tile{Entity: "climate.radiator", Domain: "climate", Step: 0.5, MinTemp: 5, MaxTemp: 30}

	got, err := plan(tile, Command{Entity: "climate.radiator", Action: "set_temperature", Value: 21.3})
	if err != nil {
		t.Fatal(err)
	}
	if v := got.Data["temperature"]; v != 21.5 {
		t.Errorf("21.3 on a half-degree entity became %v", v)
	}

	// And the entity's own range is a bound, not a suggestion.
	got, _ = plan(tile, Command{Entity: "climate.radiator", Action: "set_temperature", Value: 99})
	if v := got.Data["temperature"].(float64); v > tile.MaxTemp {
		t.Errorf("99 degrees passed through as %v against a maximum of %v", v, tile.MaxTemp)
	}
}

// Dimming to nothing means off. Some integrations accept a brightness of zero and then sit there,
// lit, at their minimum.
func TestZeroBrightnessTurnsTheLightOff(t *testing.T) {
	tile := Tile{Entity: "light.lamp", Domain: "light"}

	off, err := plan(tile, Command{Entity: "light.lamp", Action: "set_brightness", Value: 0})
	if err != nil {
		t.Fatal(err)
	}
	if off.Service != "turn_off" {
		t.Errorf("a brightness of zero became %s.%s", off.Domain, off.Service)
	}

	on, _ := plan(tile, Command{Entity: "light.lamp", Action: "set_brightness", Value: 140})
	if pct := on.Data["brightness_pct"]; pct != 100 {
		t.Errorf("140%% brightness passed through as %v", pct)
	}
}

// An action the domain has no meaning for is refused rather than guessed at.
func TestAnImpossibleCommandIsRefused(t *testing.T) {
	if _, err := plan(Tile{Entity: "light.lamp", Domain: "light"},
		Command{Entity: "light.lamp", Action: "set_temperature", Value: 21}); err == nil {
		t.Error("setting the temperature of a light was accepted")
	}
	if _, err := plan(Tile{Entity: "sensor.humidity", Domain: "sensor"},
		Command{Entity: "sensor.humidity", Action: "toggle"}); err == nil {
		t.Error("toggling a read-only sensor was accepted")
	}
}

// Without an instance to talk to, a command is an error rather than a silent no-op: a remote that
// appears to work and does nothing is worse than one that says so.
func TestCommandsFailLoudlyWithNoInstance(t *testing.T) {
	w := NewWatcher(New(Config{}), time.Hour, func() {})
	w.Watch(Interest{Entities: []string{"light.lamp"}})

	if err := w.Apply(context.Background(), Command{Entity: "light.lamp", Action: "toggle"}); err == nil {
		t.Error("a command against no configured instance reported success")
	}
}

// A token must never reach a log or an error message, which is why the client does not put response
// bodies in errors: Home Assistant echoes the request in some of them.
func TestErrorsCarryNoToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// An instance that unhelpfully repeats what it was sent, headers and all.
		http.Error(w, "bad request: "+r.Header.Get("Authorization"), http.StatusBadRequest)
	}))
	defer srv.Close()

	c := New(Config{BaseURL: srv.URL, Token: "super-secret-token"})
	err := c.CallService(context.Background(), "light", "turn_on", map[string]any{"entity_id": "light.lamp"})
	if err == nil {
		t.Fatal("a 400 was reported as success")
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("the token reached an error message: %v", err)
	}
}
