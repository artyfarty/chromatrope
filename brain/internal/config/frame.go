package config

import "time"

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

	// Backdrop fills the space a photo does not cover: "blur" enlarges and blurs the photo itself,
	// "black" leaves it empty.
	Backdrop string `yaml:"backdrop" json:"backdrop"`

	ShowSource bool `yaml:"show_source" json:"show_source"`
	ShowDate   bool `yaml:"show_date" json:"show_date"`
	ShowPlace  bool `yaml:"show_place" json:"show_place"`

	// Widgets are the panels drawn over the photo. Their values are aggregated by the brain, so no
	// screen ever holds a Home Assistant token.
	Widgets []Widget `yaml:"widgets" json:"widgets"`
}

// Widget is one panel in a corner of the frame.
type Widget struct {
	ID   string `yaml:"id" json:"id"`
	Type string `yaml:"type" json:"type"` // clock | date | photo_meta | entity | panel | html
	Slot string `yaml:"slot" json:"slot"` // top-left | top-right | bottom-left | bottom-right

	Label string `yaml:"label" json:"label"`
	// Entity names a Home Assistant entity for type=entity.
	Entity string `yaml:"entity" json:"entity"`
	// Panel names a configured Grafana panel for type=panel.
	Panel string `yaml:"panel" json:"panel"`
	// Format is type-specific: a clock layout, a number format.
	Format string `yaml:"format" json:"format"`
}

// FrameDefaults returns a presentation that looks like a photo frame rather than a slideshow: a
// long dwell, a slow cross-fade, gentle motion, and only the caption a person actually reads.
func FrameDefaults() Frame {
	return Frame{
		Dwell:          Duration(45 * time.Second),
		Transition:     "fade",
		TransitionTime: Duration(1500 * time.Millisecond),
		Motion:         "kenburns",
		MotionAmount:   0.08,
		Backdrop:       "blur",
		ShowSource:     true,
		ShowDate:       true,
		ShowPlace:      true,
		Widgets: []Widget{
			{ID: "clock", Type: "clock", Slot: "top-right", Format: "15:04"},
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
}
