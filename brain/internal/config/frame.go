package config

import (
	"bytes"
	"encoding/json"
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
	// DriftAmplitude is how far, in pixels, an overlay wanders from where it was placed.
	DriftAmplitude float64 `yaml:"drift_amplitude" json:"drift_amplitude"`
	// DriftPeriod is how long one circuit of that path takes. Minutes, not seconds: the motion has
	// to be slow enough that nobody sees it happening.
	DriftPeriod Duration `yaml:"drift_period" json:"drift_period"`

	// Widgets are the panels drawn over the photo. Their values are aggregated by the brain, so no
	// screen ever holds a Home Assistant token.
	Widgets []Widget `yaml:"widgets" json:"widgets"`
}

// Widget is one panel in a corner of the frame. A corner holds at most one.
type Widget struct {
	ID string `yaml:"id" json:"id"`
	// Type is caption | clock | date | entity | panel. The caption — where the photograph came
	// from, when and where it was taken — is a widget like any other, so it can be moved to
	// whichever corner suits the room rather than being nailed to one.
	Type string `yaml:"type" json:"type"`
	Slot string `yaml:"slot" json:"slot"` // top-left | top-right | bottom-left | bottom-right

	Label string `yaml:"label" json:"label"`
	// Entity names a Home Assistant entity for type=entity.
	Entity string `yaml:"entity" json:"entity"`
	// Panel names a configured Grafana panel for type=panel.
	Panel string `yaml:"panel" json:"panel"`
	// Format is type-specific: a clock layout, a date layout.
	Format string `yaml:"format" json:"format"`

	// Scale multiplies the widget's size. Sitting across a room from a television is not the same
	// as sitting at a desk, and no single default is right for both.
	Scale float64 `yaml:"scale" json:"scale"`
}

// Slots are the four corners a widget can occupy.
var Slots = []string{"top-left", "top-right", "bottom-left", "bottom-right"}

// FrameDefaults returns a presentation that looks like a photo frame rather than a slideshow: a
// long dwell, a slow cross-fade, gentle motion, and only the caption a person actually reads.
func FrameDefaults() Frame {
	return Frame{
		Dwell:          Duration(45 * time.Second),
		Transition:     "fade",
		TransitionTime: Duration(1500 * time.Millisecond),
		Motion:         "kenburns",
		MotionAmount:   0.08,
		Fit:            "auto",
		FillMaxScale:   3,
		FaceBias:       FaceBiasEnd,
		FaceBiasWindow: 0.55,
		Backdrop:       "blur",
		OverlayDrift:   true,
		DriftAmplitude: 24,
		DriftPeriod:    Duration(4 * time.Minute),
		ShowSource:     true,
		ShowDate:       true,
		ShowPlace:      true,
		Widgets: []Widget{
			{ID: "caption", Type: "caption", Slot: "bottom-left", Scale: 1},
			{ID: "clock", Type: "clock", Slot: "top-right", Scale: 1},
		},
	}
}

// Normalise clamps values the console can drag out of range.
func (f *Frame) Normalise() {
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
	seen := map[string]bool{}
	kept := f.Widgets[:0]
	for i := range f.Widgets {
		w := f.Widgets[i]
		if w.Scale == 0 {
			w.Scale = 1
		}
		w.Scale = clamp(w.Scale, 0.4, 3)
		// One widget per corner: two things in the same corner would simply overlap, and a layout
		// nobody can see the result of is not a layout.
		if w.Type == "" || w.Type == "none" || seen[w.Slot] {
			continue
		}
		seen[w.Slot] = true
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
