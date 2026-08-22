package hass

import (
	"math"
	"strings"
)

// Tile is one entity reduced to what a photo frame can usefully show from across a room: a name, a
// number, and whether the thing is doing something right now.
//
// One struct covers both domains rather than a per-domain type, because the client renders them the
// same way and a union in JSON is easier to consume than a discriminated pair. Fields not relevant
// to a domain are simply absent.
type Tile struct {
	Entity string `json:"entity"`
	Domain string `json:"domain"`
	Name   string `json:"name"`
	// Available is false when Home Assistant reports the entity as unavailable, or when the brain
	// could not reach the instance at all. The frame says so quietly rather than showing a stale
	// number as though it were current.
	Available bool `json:"available"`

	// Active is the marker the request was really about: is this thing working right now, or is it
	// sitting there. A radiator that has reached its setpoint and a radiator that is off look
	// identical on a wall; they should not look identical on the frame.
	Active bool `json:"active"`
	// Status is the one-word reason for that marker: heating, cooling, idle, off, on.
	Status string `json:"status"`

	// Climate.
	Mode        string   `json:"mode,omitempty"`
	Current     *float64 `json:"current,omitempty"`
	Target      *float64 `json:"target,omitempty"`
	MinTemp     float64  `json:"min_temp,omitempty"`
	MaxTemp     float64  `json:"max_temp,omitempty"`
	Step        float64  `json:"step,omitempty"`
	HvacModes   []string `json:"hvac_modes,omitempty"`
	Preset      string   `json:"preset,omitempty"`
	PresetModes []string `json:"preset_modes,omitempty"`

	// Light.
	On         *bool `json:"on,omitempty"`
	Brightness *int  `json:"brightness,omitempty"` // percent
	// Colour is a hex tint for the state dot, derived from rgb_color or from the colour temperature.
	Colour string `json:"colour,omitempty"`
	// Scenes this light belongs to, present only when a widget asked for them. Filled by the
	// watcher rather than by Read: it takes a second data source and a round trip per scene.
	Scenes []Scene `json:"scenes,omitempty"`

	// Anything else: the state as a string, plus its unit.
	Value string `json:"value,omitempty"`
	Unit  string `json:"unit,omitempty"`
}

// Domain returns the part of an entity id before the dot.
func Domain(entityID string) string {
	if i := strings.IndexByte(entityID, '.'); i > 0 {
		return entityID[:i]
	}
	return ""
}

// Controllable reports whether a domain is one the remote can act on. The frame only offers
// interaction where there is something to do; a temperature sensor is a number to look at.
func Controllable(domain string) bool {
	return domain == "climate" || domain == "light" || domain == "switch"
}

// Unavailable describes an entity the brain could not read, so the frame has something to draw.
func Unavailable(entityID string) Tile {
	return Tile{
		Entity: entityID,
		Domain: Domain(entityID),
		Name:   prettyName(entityID),
		Status: "unavailable",
	}
}

// Read reduces a raw state to a tile.
func Read(s State) Tile {
	t := Tile{
		Entity:    s.EntityID,
		Domain:    Domain(s.EntityID),
		Name:      attrString(s.Attributes, "friendly_name", prettyName(s.EntityID)),
		Available: s.State != "" && s.State != "unavailable" && s.State != "unknown",
		Value:     s.State,
		Unit:      attrString(s.Attributes, "unit_of_measurement", ""),
	}
	if !t.Available {
		t.Status = "unavailable"
		return t
	}

	switch t.Domain {
	case "climate":
		readClimate(&t, s)
	case "light", "switch":
		readLight(&t, s)
	default:
		t.Status = s.State
		t.Active = s.State == "on"
	}
	return t
}

func readClimate(t *Tile, s State) {
	t.Mode = s.State
	t.Current = attrFloat(s.Attributes, "current_temperature")
	t.Target = attrFloat(s.Attributes, "temperature")
	t.MinTemp = floatOr(attrFloat(s.Attributes, "min_temp"), 5)
	t.MaxTemp = floatOr(attrFloat(s.Attributes, "max_temp"), 35)
	t.Step = floatOr(attrFloat(s.Attributes, "target_temp_step"), 0.5)
	t.HvacModes = attrStrings(s.Attributes, "hvac_modes")
	t.Preset = attrString(s.Attributes, "preset_mode", "")
	t.PresetModes = attrStrings(s.Attributes, "preset_modes")
	t.Status = hvacAction(s.Attributes, s.State)
	// "idle" is a thermostat that is on and has nothing to do — the distinction the marker exists
	// for. Off is off.
	t.Active = t.Status != "off" && t.Status != "idle"
}

// hvacAction is what the unit is doing. Plenty of integrations never report `hvac_action`, so it is
// derived from the mode instead: an `off` unit must not look like it is heating, and a `heat` unit
// that simply does not report actions must not look dead. The derivation is a lie in the "right
// now" sense and a useful one.
func hvacAction(attrs map[string]any, mode string) string {
	switch a := attrString(attrs, "hvac_action", ""); a {
	case "off", "idle", "heating", "cooling", "drying", "fan", "preheating", "defrosting":
		return a
	}
	switch mode {
	case "off":
		return "off"
	case "heat":
		return "heating"
	case "cool":
		return "cooling"
	case "dry":
		return "drying"
	case "fan_only":
		return "fan"
	default:
		return "idle"
	}
}

func readLight(t *Tile, s State) {
	on := s.State == "on"
	t.On = &on
	t.Active = on
	t.Status = s.State

	if b := attrFloat(s.Attributes, "brightness"); b != nil {
		pct := int(math.Round(*b / 255 * 100))
		t.Brightness = &pct
	}
	t.Colour = tint(s.Attributes)
}

// tint is a best-effort current colour for the state dot: the light's own RGB when it has one, the
// colour temperature rendered as a black body otherwise, and nothing at all for a plain switch.
func tint(attrs map[string]any) string {
	if rgb, ok := attrs["rgb_color"].([]any); ok && len(rgb) >= 3 {
		r, g, b := toByte(rgb[0]), toByte(rgb[1]), toByte(rgb[2])
		return hex(r, g, b)
	}
	if k := attrFloat(attrs, "color_temp_kelvin"); k != nil {
		return hex(kelvinToRGB(*k))
	}
	return ""
}

// kelvinToRGB is Tanner Helland's black-body approximation. Good enough for a dot; nobody is
// grading a photo frame on colour science.
func kelvinToRGB(kelvin float64) (int, int, int) {
	t := math.Min(40000, math.Max(1000, kelvin)) / 100
	var r, g, b float64

	if t <= 66 {
		r = 255
		g = 99.4708025861*math.Log(t) - 161.1195681661
	} else {
		r = 329.698727446 * math.Pow(t-60, -0.1332047592)
		g = 288.1221695283 * math.Pow(t-60, -0.0755148492)
	}
	switch {
	case t >= 66:
		b = 255
	case t <= 19:
		b = 0
	default:
		b = 138.5177312231*math.Log(t-10) - 305.0447927307
	}
	return clampByte(r), clampByte(g), clampByte(b)
}

// Quantise clamps a temperature into the entity's range and snaps it to the entity's own step,
// which also kills float noise like 25.700000000000003.
func (t Tile) Quantise(value float64) float64 {
	step := t.Step
	if step <= 0 {
		step = 0.5
	}
	min, max := t.MinTemp, t.MaxTemp
	if max <= min {
		min, max = 5, 35
	}
	v := math.Min(max, math.Max(min, value))
	return math.Round(v/step) * step
}

// PreferredMode is what a climate entity should be turned back on into, having been turned off from
// the remote. Heating first because that is what a thermostat in a home mostly is; then whatever
// the entity actually offers.
func (t Tile) PreferredMode() string {
	for _, want := range []string{"heat", "auto", "heat_cool", "cool", "dry", "fan_only"} {
		for _, m := range t.HvacModes {
			if m == want {
				return m
			}
		}
	}
	for _, m := range t.HvacModes {
		if m != "off" {
			return m
		}
	}
	return "heat"
}

// helpers

func attrString(attrs map[string]any, key, fallback string) string {
	if v, ok := attrs[key].(string); ok && v != "" {
		return v
	}
	return fallback
}

func attrFloat(attrs map[string]any, key string) *float64 {
	switch v := attrs[key].(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil
		}
		return &v
	case int:
		f := float64(v)
		return &f
	}
	return nil
}

func attrStrings(attrs map[string]any, key string) []string {
	// A scene controlling exactly one entity reports it as a bare string rather than a list of one,
	// so a list-only reading quietly loses those scenes.
	if s, ok := attrs[key].(string); ok {
		return []string{s}
	}
	raw, ok := attrs[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func floatOr(v *float64, fallback float64) float64 {
	if v == nil {
		return fallback
	}
	return *v
}

// prettyName turns light.living_room_lamp into "Living room lamp", for the case where an entity has
// no friendly name — usually because the brain is describing one it has never successfully read.
func prettyName(entityID string) string {
	name := entityID
	if i := strings.IndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	name = strings.ReplaceAll(name, "_", " ")
	if name == "" {
		return entityID
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func toByte(v any) int {
	f, ok := v.(float64)
	if !ok {
		return 0
	}
	return clampByte(f)
}

func clampByte(f float64) int {
	n := int(math.Round(f))
	if n < 0 {
		return 0
	}
	if n > 255 {
		return 255
	}
	return n
}

func hex(r, g, b int) string {
	const digits = "0123456789abcdef"
	out := []byte("#000000")
	for i, v := range []int{r, g, b} {
		out[1+i*2] = digits[v>>4]
		out[2+i*2] = digits[v&0xf]
	}
	return string(out)
}
