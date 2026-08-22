package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// FaceBias is how the pan relates to a detected subject.
type FaceBias string

const (
	FaceBiasOff   FaceBias = "off"
	FaceBiasStart FaceBias = "start"
	FaceBiasEnd   FaceBias = "end"
)

// UnmarshalJSON accepts the boolean this setting used to be, so settings saved by an earlier build
// keep working instead of being discarded wholesale at startup.
func (f *FaceBias) UnmarshalJSON(b []byte) error {
	trimmed := bytes.TrimSpace(b)
	switch string(trimmed) {
	case "true":
		*f = FaceBiasEnd
		return nil
	case "false":
		*f = FaceBiasOff
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return err
	}
	*f = FaceBias(s)
	return nil
}

// Frame is the presentation half of the settings: how a slot is shown, rather than which photo it
// holds. It is the contract a renderer implements — the console's preview mode today, a native TV
// client later — so it describes intent (dwell, motion, what to label) and never pixels.
type Frame struct {
	// Engine names which implementation draws the frame, for clients that have a choice:
	//
	//	"web"    — the player embedded in this binary, in a WebView. The default and the whole of
	//	           the product: complete, and deployed by deploying this binary.
	//	"native" — the television client's own renderer. A reduced fallback for hardware that
	//	           cannot carry a WebView doing this, with no Home Assistant or Grafana widgets and
	//	           no filmstrip. See docs/tv-client.md for exactly what it leaves out.
	//
	// It lives here rather than on the device because the device is a television: turning it in a
	// browser and watching the wall change is the only comfortable way to find out whether a
	// particular screen needs the fallback. A browser ignores it — a browser cannot be anything but
	// the web engine — and a device may pin itself, which is what a house with a Shield and a
	// Chromecast in it needs.
	Engine string `yaml:"engine" json:"engine"`

	// Dwell is how long one slot stays on screen.
	Dwell Duration `yaml:"dwell" json:"dwell"`
	// Transition is how one slot gives way to the next.
	Transition string `yaml:"transition" json:"transition"` // "fade" | "cut"
	// TransitionTime is how long that takes.
	TransitionTime Duration `yaml:"transition_time" json:"transition_time"`

	// Motion is the slow drift over a still: "kenburns" pans, "none" holds it steady. Portraits
	// pan vertically regardless, because a tall image on a wide screen has nowhere else to go.
	Motion string `yaml:"motion" json:"motion"`
	// MotionAmount is how far it travels, as a fraction of the image.
	MotionAmount float64 `yaml:"motion_amount" json:"motion_amount"`

	// Fit decides between filling the screen and showing the whole photo at once:
	//
	//   "fill" — scale until the screen is covered and pan across what does not fit. A portrait on
	//            a landscape screen is revealed top to bottom, which is the only way it can be seen
	//            large; a 4:3 on a 16:9 screen drifts sideways.
	//   "fit"  — show the whole photo inside a backdrop, never cropping.
	//   "auto" — fill, unless doing so would demand an extreme scale (see FillMaxScale).
	Fit string `yaml:"fit" json:"fit"`
	// FillMaxScale caps how far "auto" will zoom to cover. A 3:4 portrait needs about 2.4× on a
	// 16:9 screen, which is exactly the case worth panning; a panorama can need far more, and past
	// some point the audience is looking at a moving detail rather than a photograph.
	FillMaxScale float64 `yaml:"fill_max_scale" json:"fill_max_scale"`

	// FaceBias aims the pan at the subject. Portraits without a detected face simply pan their full
	// range — the majority of them, so this refines the pan rather than gating it.
	//
	//   "off"   — travel the whole overflow, edge to edge
	//   "end"   — arrive on the face, having started away from it
	//   "start" — open on the face and drift away, revealing its surroundings
	FaceBias FaceBias `yaml:"face_bias" json:"face_bias"`
	// FaceBiasWindow is how much of the full travel is used when biasing, from 0 (hold still on the
	// face) to 1 (the whole range). Narrowing keeps the subject in view for the entire slot, which
	// is the point of biasing at all — a full-range pan spends most of its time elsewhere.
	FaceBiasWindow float64 `yaml:"face_bias_window" json:"face_bias_window"`

	// PanMaxUpscale is how far a photograph may be enlarged before the pan stops using the whole
	// screen. Filling a 1080p television with a portrait taken on an old telephone means showing 960
	// pixels across 1920, and panning through that magnifies the softness rather than the picture.
	//
	// Above this, the photograph is shown in a narrower column — still panned, still moving, but at
	// a scale its own pixels can support, with the backdrop either side.
	PanMaxUpscale float64 `yaml:"pan_max_upscale" json:"pan_max_upscale"`
	// PanMinWidth is the narrowest column, as a fraction of the intended size, still worth panning
	// through. Below it the photograph is simply shown whole and held still: a pan across a strip
	// down the middle of the screen is fidgeting, not motion.
	PanMinWidth float64 `yaml:"pan_min_width" json:"pan_min_width"`

	// PairPortraits is how often a portrait is shown beside another one instead of alone, from 0 to
	// 1. A portrait on a sixteen-by-nine screen is either cropped to a third of itself or shown as a
	// column between two margins; two of them side by side is the arrangement the shape was asking
	// for. Not always, because a wall of diptychs is its own kind of monotony.
	// PairMode is when to pair at all:
	//
	//	"never"  — always one photograph at a time
	//	"needed" — only where one photograph cannot fill the screen, so the pair replaces the
	//	           narrowed column rather than replacing an ordinary slot
	//	"chance" — that, plus PairPortraits of the rest
	//
	// Kept separate from PairPortraits rather than folded into it so that settings saved by an
	// earlier build still parse: a number where a string is expected fails the whole blob, and the
	// blob holds everything else somebody has tuned.
	PairMode string `yaml:"pair_mode" json:"pair_mode"`
	// PairPortraits is how often a portrait that *could* fill the screen is paired anyway, from 0 to
	// 1. Only consulted in "chance" mode.
	PairPortraits float64 `yaml:"pair_portraits" json:"pair_portraits"`
	// PairFromBurst allows the partner to be another frame of the same moment. Often it should not
	// be: a burst is frequently the same frame twice, and two near-identical portraits side by side
	// look like a rendering fault rather than a diptych.
	PairFromBurst *bool `yaml:"pair_from_burst" json:"pair_from_burst"`
	// PairMinDistance is how visually different the two have to be, as a cosine distance over the
	// library's own embeddings. 0 turns the check off, which also saves a vector query per pair.
	//
	// The number was measured rather than reasoned about, and the reasoning was wrong: exact
	// near-duplicates sit around 0.05, so 0.05 looked like the obvious threshold and did nothing at
	// all. A burst of a *portrait session* has real pose variation and lands nearer 0.15 — which is
	// where the same-minute pairs actually start disappearing.
	PairMinDistance float64 `yaml:"pair_min_distance" json:"pair_min_distance"`
	// PairReach is "near" or "anywhere", for collections: the photograph next to it in time, or any
	// portrait from the album. Events ignore it — everything in an event is one afternoon.
	PairReach string `yaml:"pair_reach" json:"pair_reach"`

	// Backdrop fills the space a photo does not cover: "blur" enlarges and blurs the photo itself,
	// "black" leaves it empty.
	Backdrop string `yaml:"backdrop" json:"backdrop"`

	ShowSource bool `yaml:"show_source" json:"show_source"`
	ShowDate   bool `yaml:"show_date" json:"show_date"`
	ShowPlace  bool `yaml:"show_place" json:"show_place"`

	// OverlayDrift slowly moves the caption and the widgets around a small closed path, so a static
	// element never spends hours on the same pixels. The photograph does not need this — it moves
	// and it changes — but text in a corner is exactly what burns into a panel.
	OverlayDrift bool `yaml:"overlay_drift" json:"overlay_drift"`
	// DriftAmplitude is how far, in pixels, an overlay wanders inward from where it was placed. It
	// only ever moves inward: see EdgeMargin.
	DriftAmplitude float64 `yaml:"drift_amplitude" json:"drift_amplitude"`
	// DriftPeriod is how long one circuit of that path takes. Minutes, not seconds: the motion has
	// to be slow enough that nobody sees it happening.
	DriftPeriod Duration `yaml:"drift_period" json:"drift_period"`

	// EdgeMargin is the **closest** the overlays ever come to the edge of the screen, as a
	// percentage of its width — one number for all four sides, so the gap at the top matches the gap
	// at the side. The burn-in drift only ever moves them further in, never nearer: a margin that is
	// sometimes half of what it says is not a margin, it is an average.
	//
	// It is also the overscan allowance. A television crops two or three per cent off every edge
	// unless it has been told not to, which a browser never does: the same page that looks right on
	// a desktop has its top margin all but eaten on a Shield. Rather than guess at the crop, this is
	// the number somebody turns until the clock sits where they want it.
	EdgeMargin float64 `yaml:"edge_margin" json:"edge_margin"`

	// WidgetBackground is how opaque the panel behind **every** widget is, from 0 to 1. Text alone
	// reads beautifully over a dark sky and disappears over a bright one; a panel is legible
	// everywhere and is one more thing between the viewer and the picture. There is no correct
	// answer, so it is a number somebody turns while watching the wall — and it defaults to nothing
	// at all, because a photo frame's job is the photograph.
	WidgetBackground float64 `yaml:"widget_background" json:"widget_background"`

	// Widgets are the panels drawn over the photo, in the order they stack within their corner.
	// Their values are aggregated by the brain, so no screen ever holds a Home Assistant token.
	Widgets []Widget `yaml:"widgets" json:"widgets"`
}

// Widget is one panel in a corner of the frame.
//
// A corner holds a column of these rather than a single one: three radiators are three tiles, and
// making somebody choose which one corner may show is not a layout decision, it is a shortage. They
// stack away from their corner — downward from the top ones, upward from the bottom — so the corner
// itself stays where it was put.
type Widget struct {
	// ID is stable across edits and is what a command names. Generated when absent.
	ID string `yaml:"id" json:"id"`
	// Type is caption | clock | date | climate | light | entity | panel. The caption — where the
	// photograph came from, when and where it was taken — is a widget like any other, so it can be
	// moved to whichever corner suits the room rather than being nailed to one.
	Type string `yaml:"type" json:"type"`
	Slot string `yaml:"slot" json:"slot"` // top-left | top-right | bottom-left | bottom-right

	Label string `yaml:"label" json:"label"`
	// Entity names a Home Assistant entity, for the climate, light and entity types.
	Entity string `yaml:"entity" json:"entity"`
	// Panel names a configured Grafana panel for type=panel.
	Panel string `yaml:"panel" json:"panel"`
	// Format is type-specific: a clock layout, a date layout.
	Format string `yaml:"format" json:"format"`

	// Arrows is what left and right do to this widget while the remote is driving the overlay. It
	// is per widget because the useful answer differs per device: a radiator wants its setpoint, a
	// colour lamp wants its scenes, and an air conditioner somebody controls by preset wants
	// neither. One global choice would be wrong on at least one tile in any real room.
	//
	//	climate — temperature (default) | hvac_mode | preset | none
	//	light   — brightness (default) | scene | none
	Arrows string `yaml:"arrows" json:"arrows"`

	// Scale multiplies the widget's size. Sitting across a room from a television is not the same
	// as sitting at a desk, and no single default is right for both.
	Scale float64 `yaml:"scale" json:"scale"`
}

// FillsAlone reports whether one photograph of this shape can cover a screen of that shape without
// being enlarged past PanMaxUpscale — the same arithmetic the renderer uses to decide between a
// full-width pan and a narrow column, so the two cannot disagree about what "cannot fill" means.
//
// panes is how many photographs would share the screen: a portrait that cannot fill a television
// may fill half of one comfortably, which is the entire reason pairing helps.
func (f Frame) FillsAlone(w, h, screenW, screenH, panes int) bool {
	if w <= 0 || h <= 0 || screenW <= 0 || screenH <= 0 || f.PanMaxUpscale <= 0 {
		return true
	}
	paneW := float64(screenW) / float64(panes)
	imgAspect := float64(w) / float64(h)
	frameAspect := paneW / float64(screenH)

	cover := frameAspect / imgAspect
	fitted := float64(screenH) / float64(h)
	if imgAspect > frameAspect {
		cover = imgAspect / frameAspect
		fitted = paneW / float64(w)
	}
	return f.PanMaxUpscale/fitted >= cover+f.MotionAmount
}

// PairsFromBursts resolves the tri-state pointer. Defaults to true, because the similarity check
// below it is what makes bursts usable rather than the burst itself being the problem.
func (f Frame) PairsFromBursts() bool { return f.PairFromBurst == nil || *f.PairFromBurst }

// Slots are the four corners a widget can occupy.
var Slots = []string{"top-left", "top-right", "bottom-left", "bottom-right"}

// Engines are the renderers a client may be asked to use. Web is first because it is the default
// and the only complete one: a browser has nothing else, and a television falling back to it
// always works.
var Engines = []string{"web", "native"}

// engineOmits is what each engine does not draw.
//
// The native renderer is a smaller thing on purpose and permanently — it is the fallback for
// hardware the WebView is too heavy for, and the widgets that read Home Assistant and Grafana are
// most of the weight and all of the difficulty. Rather than let a screen silently show four fewer
// tiles than the console arranged, the brain says which types are going to be dropped, and the
// console says so where somebody is placing them.
var engineOmits = map[string][]string{
	"native": {"climate", "light", "entity", "panel"},
}

// EngineOmits lists the widget types this engine leaves undrawn, in the order widgetTypes declares
// them. Empty for an engine that draws everything.
func EngineOmits(engine string) []string {
	omitted := map[string]bool{}
	for _, t := range engineOmits[engine] {
		omitted[t] = true
	}
	out := []string{}
	for _, t := range widgetTypeOrder {
		if omitted[t] {
			out = append(out, t)
		}
	}
	return out
}

// widgetTypeOrder is every type a widget may be. A list rather than a set because other things are
// reported in this order and "whatever the map iterated" is not an order.
var widgetTypeOrder = []string{"caption", "clock", "date", "climate", "light", "entity", "panel"}

// widgetTypes is the same, for the lookup. Unknown types are dropped on save rather than passed
// through to a renderer that would draw nothing and give no reason.
var widgetTypes = func() map[string]bool {
	m := make(map[string]bool, len(widgetTypeOrder))
	for _, t := range widgetTypeOrder {
		m[t] = true
	}
	return m
}()

// NeedsEntity reports whether this widget reads a Home Assistant entity.
func (w Widget) NeedsEntity() bool {
	switch w.Type {
	case "climate", "light", "entity":
		return true
	}
	return false
}

// arrowActions is what left and right may be set to, per widget type. The empty string means the
// type's default, which is the first entry.
var arrowActions = map[string][]string{
	"climate": {"temperature", "hvac_mode", "preset", "none"},
	"light":   {"brightness", "scene", "none"},
}

// ArrowAction resolves the effective setting, so a renderer never has to know the defaults.
func (w Widget) ArrowAction() string {
	allowed, ok := arrowActions[w.Type]
	if !ok {
		return "none"
	}
	for _, a := range allowed {
		if a == w.Arrows {
			return a
		}
	}
	return allowed[0]
}

// Entities lists the Home Assistant entities the current overlay depends on. This is what the
// brain polls, and it is also the allowlist for commands: nothing on a screen, nothing to act on.
func (f Frame) Entities() []string {
	out := make([]string, 0, len(f.Widgets))
	for _, w := range f.Widgets {
		if w.NeedsEntity() && w.Entity != "" {
			out = append(out, w.Entity)
		}
	}
	return out
}

// SceneLights lists the lights whose scenes some widget offers. Working these out costs a second
// data source and a round trip per scene, so it is done only where somebody asked for it.
func (f Frame) SceneLights() []string {
	out := []string{}
	for _, w := range f.Widgets {
		if w.Type == "light" && w.Entity != "" && w.ArrowAction() == "scene" {
			out = append(out, w.Entity)
		}
	}
	return out
}

// FrameDefaults returns a presentation that looks like a photo frame rather than a slideshow: a
// long dwell, a slow cross-fade, gentle motion, and only the caption a person actually reads.
func FrameDefaults() Frame {
	return Frame{
		// The renderer that has been on a wall the longest, and the only one a browser can run.
		Engine:         "web",
		Dwell:          Duration(45 * time.Second),
		Transition:     "fade",
		TransitionTime: Duration(1500 * time.Millisecond),
		Motion:         "kenburns",
		MotionAmount:   0.08,
		Fit:            "auto",
		FillMaxScale:   3,
		// A little over half again is about where enlargement stops being invisible on a television.
		// It leaves modern photographs untouched — a 24-megapixel frame is being *reduced* — and
		// catches the 960x1280 telephone era, which is what this is for.
		PanMaxUpscale: 1.5,
		PanMinWidth:   0.55,
		// Pairing where it earns its place: a portrait that cannot fill the screen alone is shown
		// as a narrow column between two margins, and two of them is simply better than that.
		// Pairing ones that were fine on their own is a taste, and tastes start off.
		PairMode:      "needed",
		PairPortraits: 0.5,
		// Bursts are allowed, but only through the similarity check — which is what makes them
		// usable at all, since the frame next to a portrait is so often the same portrait.
		PairMinDistance: 0.15,
		PairReach:       "near",
		FaceBias:        FaceBiasEnd,
		FaceBiasWindow:  0.55,
		Backdrop:        "blur",
		OverlayDrift:    true,
		DriftAmplitude:  24,
		DriftPeriod:     Duration(4 * time.Minute),
		EdgeMargin:      2.5,
		// Nothing behind the widgets by default. The photograph is the product; a panel over it is
		// a thing to reach for when a particular wall needs it, not the starting point.
		WidgetBackground: 0,
		ShowSource:       true,
		ShowDate:         true,
		ShowPlace:        true,
		Widgets: []Widget{
			{ID: "caption", Type: "caption", Slot: "bottom-left", Scale: 1},
			{ID: "clock", Type: "clock", Slot: "top-right", Scale: 1},
		},
	}
}

// Normalise clamps values the console can drag out of range.
func (f *Frame) Normalise() {
	// An unknown engine falls back to the one every client can run rather than to nothing: a screen
	// that cannot read this setting is a screen showing a black rectangle.
	if !slices.Contains(Engines, f.Engine) {
		f.Engine = Engines[0]
	}
	if f.Dwell < Duration(3*time.Second) {
		f.Dwell = Duration(3 * time.Second)
	}
	if f.TransitionTime < 0 {
		f.TransitionTime = 0
	}
	if f.TransitionTime > f.Dwell {
		f.TransitionTime = f.Dwell
	}
	f.MotionAmount = clamp(f.MotionAmount, 0, 0.4)
	if f.Transition != "cut" {
		f.Transition = "fade"
	}
	if f.Motion != "none" {
		f.Motion = "kenburns"
	}
	if f.Backdrop != "black" {
		f.Backdrop = "blur"
	}
	switch f.Fit {
	case "fill", "fit", "auto":
	default:
		f.Fit = "auto"
	}
	if f.FillMaxScale < 1 {
		f.FillMaxScale = 3
	}
	// Zero disables the cap rather than forbidding all motion, which is what clamping to a minimum
	// would mean: somebody who does not want this should be able to turn it off.
	if f.PanMaxUpscale < 0 {
		f.PanMaxUpscale = 0
	}
	f.PanMinWidth = clamp(f.PanMinWidth, 0, 1)
	f.PairPortraits = clamp(f.PairPortraits, 0, 1)
	switch f.PairMode {
	case "never", "needed", "chance":
	default:
		f.PairMode = "needed"
	}
	f.PairMinDistance = clamp(f.PairMinDistance, 0, 1)
	if f.PairReach != "anywhere" {
		f.PairReach = "near"
	}
	f.WidgetBackground = clamp(f.WidgetBackground, 0, 1)
	f.EdgeMargin = clamp(f.EdgeMargin, 0, 12)

	slots := map[string]bool{}
	for _, s := range Slots {
		slots[s] = true
	}
	ids := map[string]bool{}
	kept := f.Widgets[:0]
	for i := range f.Widgets {
		w := f.Widgets[i]
		if w.Scale == 0 {
			w.Scale = 1
		}
		w.Scale = clamp(w.Scale, 0.4, 3)
		if !widgetTypes[w.Type] {
			continue
		}
		// Store the resolved action rather than the blank, so what is saved is what happens.
		if _, tunable := arrowActions[w.Type]; tunable {
			w.Arrows = w.ArrowAction()
		} else {
			w.Arrows = ""
		}
		if !slots[w.Slot] {
			w.Slot = Slots[0]
		}
		// Ids have to be unique because a command names one, and two widgets answering to the same
		// name is how a remote ends up adjusting the wrong radiator.
		if w.ID == "" || ids[w.ID] {
			w.ID = fmt.Sprintf("%s-%d", w.Type, i+1)
		}
		ids[w.ID] = true
		kept = append(kept, w)
	}
	f.Widgets = kept

	f.DriftAmplitude = clamp(f.DriftAmplitude, 0, 200)
	if f.DriftPeriod < Duration(30*time.Second) {
		// Faster than this and the drift stops being invisible, which defeats the point: it is
		// protection, not an effect.
		f.DriftPeriod = Duration(30 * time.Second)
	}
	switch f.FaceBias {
	case FaceBiasOff, FaceBiasStart, FaceBiasEnd:
	default:
		f.FaceBias = FaceBiasEnd
	}
	f.FaceBiasWindow = clamp(f.FaceBiasWindow, 0, 1)
	if f.FaceBiasWindow == 0 && f.FaceBias != FaceBiasOff {
		f.FaceBiasWindow = 0.55
	}
}
