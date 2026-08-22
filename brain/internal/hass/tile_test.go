package hass

import "testing"

func climate(state string, attrs map[string]any) State {
	return State{EntityID: "climate.study", State: state, Attributes: attrs}
}

// The marker is the whole point of the tile: a radiator that has reached its setpoint and one that
// is switched off must not look the same.
func TestClimateActivity(t *testing.T) {
	cases := []struct {
		name   string
		state  State
		status string
		active bool
	}{
		{
			name:   "reported action wins over the mode",
			state:  climate("heat", map[string]any{"hvac_action": "idle"}),
			status: "idle", active: false,
		},
		{
			name:   "a heating unit that reports actions is active",
			state:  climate("heat", map[string]any{"hvac_action": "heating"}),
			status: "heating", active: true,
		},
		{
			name:   "no reported action: derive from the mode rather than look dead",
			state:  climate("heat", map[string]any{}),
			status: "heating", active: true,
		},
		{
			name:   "off is off however it is reported",
			state:  climate("off", map[string]any{}),
			status: "off", active: false,
		},
		{
			name:   "an unknown mode is idle, not active",
			state:  climate("auto", map[string]any{}),
			status: "idle", active: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tile := Read(c.state)
			if tile.Status != c.status || tile.Active != c.active {
				t.Fatalf("got status=%q active=%v, want status=%q active=%v",
					tile.Status, tile.Active, c.status, c.active)
			}
		})
	}
}

func TestClimateReadsTemperatures(t *testing.T) {
	tile := Read(climate("heat", map[string]any{
		"friendly_name":       "Study",
		"current_temperature": 21.4,
		"temperature":         23.0,
		"min_temp":            7.0,
		"max_temp":            30.0,
		"target_temp_step":    0.5,
		"hvac_modes":          []any{"off", "heat", "auto"},
	}))

	if tile.Name != "Study" {
		t.Errorf("name: got %q", tile.Name)
	}
	if tile.Current == nil || *tile.Current != 21.4 {
		t.Errorf("current: got %v", tile.Current)
	}
	if tile.Target == nil || *tile.Target != 23 {
		t.Errorf("target: got %v", tile.Target)
	}
	if got := tile.PreferredMode(); got != "heat" {
		t.Errorf("preferred mode: got %q, want heat", got)
	}
}

// Snapping to the entity's own step is what keeps a dialled setpoint from arriving as
// 25.700000000000003, and clamping is what keeps a held button from asking for 90 degrees.
func TestQuantise(t *testing.T) {
	tile := Tile{MinTemp: 7, MaxTemp: 30, Step: 0.5}
	for _, c := range []struct{ in, want float64 }{
		{22.3, 22.5},
		{22.24, 22},
		{200, 30},
		{-40, 7},
	} {
		if got := tile.Quantise(c.in); got != c.want {
			t.Errorf("Quantise(%v) = %v, want %v", c.in, got, c.want)
		}
	}

	// An entity that reports nothing useful still has to produce a sane number.
	bare := Tile{}
	if got := bare.Quantise(21.3); got != 21.5 {
		t.Errorf("Quantise on a bare tile = %v, want 21.5", got)
	}
}

func TestLightBrightnessAndColour(t *testing.T) {
	tile := Read(State{
		EntityID: "light.lamp",
		State:    "on",
		Attributes: map[string]any{
			"brightness": float64(128),
			"rgb_color":  []any{float64(255), float64(160), float64(16)},
		},
	})

	if tile.On == nil || !*tile.On || !tile.Active {
		t.Fatalf("a lit lamp should read as on and active: %+v", tile)
	}
	if tile.Brightness == nil || *tile.Brightness != 50 {
		t.Errorf("brightness: got %v, want 50", tile.Brightness)
	}
	if tile.Colour != "#ffa010" {
		t.Errorf("colour: got %q, want #ffa010", tile.Colour)
	}
}

func TestUnavailableEntitiesSaySo(t *testing.T) {
	tile := Read(State{EntityID: "light.lamp", State: "unavailable"})
	if tile.Available || tile.Status != "unavailable" {
		t.Fatalf("got %+v", tile)
	}
	// Still nameable, so the frame can draw the widget rather than a gap.
	if tile.Name != "Lamp" {
		t.Errorf("name: got %q, want Lamp", tile.Name)
	}
}

// The service call a command becomes is where a wrong guess turns into a cold house.
func TestPlanCommands(t *testing.T) {
	heating := Tile{Mode: "heat", MinTemp: 7, MaxTemp: 30, Step: 0.5,
		HvacModes: []string{"off", "heat"}, PresetModes: []string{"eco", "comfort"}}

	c, err := plan(heating, Command{Entity: "climate.study", Action: "toggle"})
	if err != nil || c.Domain != "climate" || c.Service != "set_hvac_mode" || c.Data["hvac_mode"] != "off" {
		t.Fatalf("toggling a running thermostat should switch it off: %+v %v", c, err)
	}

	off := Tile{Mode: "off", HvacModes: []string{"off", "cool"}}
	c, err = plan(off, Command{Entity: "climate.study", Action: "toggle"})
	if err != nil || c.Data["hvac_mode"] != "cool" {
		t.Fatalf("a thermostat that cannot heat should come back on in a mode it has: %+v %v", c, err)
	}

	c, err = plan(heating, Command{Entity: "climate.study", Action: "set_temperature", Value: 22.3})
	if err != nil || c.Service != "set_temperature" || c.Data["temperature"] != 22.5 {
		t.Fatalf("set_temperature should arrive quantised: %+v %v", c, err)
	}

	c, err = plan(heating, Command{Entity: "climate.study", Action: "set_preset_mode", Mode: "eco"})
	if err != nil || c.Service != "set_preset_mode" || c.Data["preset_mode"] != "eco" {
		t.Fatalf("set_preset_mode: %+v %v", c, err)
	}
	// A mode the entity does not have is a bug on the way in, not a service call on the way out.
	if _, err := plan(heating, Command{
		Entity: "climate.study", Action: "set_hvac_mode", Mode: "cool",
	}); err == nil {
		t.Error("a thermostat that cannot cool should refuse to be set to cool")
	}

	// Dimming to nothing is turning the light off, not asking for a brightness of zero — which some
	// integrations accept and then sit there, lit, at their minimum.
	c, err = plan(Tile{}, Command{Entity: "light.lamp", Action: "set_brightness", Value: 0})
	if err != nil || c.Service != "turn_off" {
		t.Fatalf("zero brightness should turn the light off: %+v %v", c, err)
	}

	if _, err := plan(Tile{}, Command{Entity: "sensor.outside", Action: "toggle"}); err == nil {
		t.Error("a sensor is not something a remote can toggle")
	}
}

// Offering a light's scenes must not become a way to run any scene in the house: the command names
// a scene, and only a scene that light is actually part of may be activated through it.
func TestPlanSceneStaysWithinTheLight(t *testing.T) {
	lamp := Tile{Domain: "light", Scenes: []Scene{{Entity: "scene.evening"}, {Entity: "scene.red"}}}

	c, err := plan(lamp, Command{Entity: "light.lamp", Action: "activate_scene", Mode: "scene.red"})
	if err != nil || c.Domain != "scene" || c.Service != "turn_on" || c.Target != "scene.red" {
		t.Fatalf("activating one of the light's own scenes: %+v %v", c, err)
	}

	if _, err := plan(lamp, Command{
		Entity: "light.lamp", Action: "activate_scene", Mode: "scene.away_mode",
	}); err == nil {
		t.Error("a scene the light is not part of must be refused")
	}
}
