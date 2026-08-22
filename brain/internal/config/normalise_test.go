package config

import (
	"slices"
	"testing"
	"time"
)

// An engine nobody has heard of has to become the one every client can run. A screen that cannot
// make sense of this setting is a screen showing a black rectangle, and the fallback that always
// works is the web player.
func TestAnUnknownEngineFallsBackToTheOneEverybodyHas(t *testing.T) {
	if Engines[0] != "web" {
		t.Fatalf("the fallback engine is %q, which not every client can run", Engines[0])
	}
	for _, given := range []string{"", "native ", "NATIVE", "flash"} {
		f := FrameDefaults()
		f.Engine = given
		f.Normalise()
		if f.Engine != "web" {
			t.Errorf("engine %q normalised to %q rather than to the fallback", given, f.Engine)
		}
	}

	f := FrameDefaults()
	f.Engine = "native"
	f.Normalise()
	if f.Engine != "native" {
		t.Error("a real engine was normalised away")
	}
}

// What an engine cannot draw is stated by the brain, so the console can say so where somebody is
// placing a widget rather than leaving them to find out by looking at the wall.
func TestTheBrainSaysWhatTheNativeEngineWillNotDraw(t *testing.T) {
	if len(EngineOmits("web")) != 0 {
		t.Errorf("the web engine claims to omit %v", EngineOmits("web"))
	}

	omitted := EngineOmits("native")
	if len(omitted) == 0 {
		t.Fatal("the native engine omits nothing, which it certainly does")
	}
	// Every name has to be a widget type, or the console is greying out something that does not
	// exist and the real tile goes on being silently dropped.
	for _, name := range omitted {
		if !widgetTypes[name] {
			t.Errorf("the native engine omits %q, which is not a widget type", name)
		}
	}
	// And the ones a photo frame is mostly made of have to survive, or "native" is not a renderer.
	for _, kept := range []string{"caption", "clock", "date"} {
		if slices.Contains(omitted, kept) {
			t.Errorf("the native engine drops %s, which leaves it with nothing to say", kept)
		}
	}
}

// Every knob is clamped on write, because the alternative is a value that breaks the next plan on a
// screen nobody is standing in front of. Nonsense in, something showable out.
func TestNormaliseClampsNonsense(t *testing.T) {
	f := Frame{
		Dwell:            Duration(-1),
		TransitionTime:   Duration(-5 * time.Second),
		MotionAmount:     99,
		Transition:       "dissolve-with-sparkles",
		Motion:           "wobble",
		Backdrop:         "tartan",
		Fit:              "squash",
		FillMaxScale:     -3,
		PanMaxUpscale:    -1,
		PanMinWidth:      5,
		PairMode:         "sometimes",
		PairPortraits:    -2,
		PairMinDistance:  9,
		PairReach:        "everywhere",
		WidgetBackground: 4,
		EdgeMargin:       -100,
		DriftAmplitude:   1e6,
		DriftPeriod:      Duration(time.Millisecond),
		FaceBias:         "sideways",
		FaceBiasWindow:   7,
		Engine:           "interpretive-dance",
	}
	f.Normalise()

	for _, c := range []struct {
		what string
		ok   bool
		got  any
	}{
		{"dwell", f.Dwell >= Duration(3*time.Second), f.Dwell},
		{"transition time", f.TransitionTime >= 0 && f.TransitionTime <= f.Dwell, f.TransitionTime},
		{"motion amount", f.MotionAmount >= 0 && f.MotionAmount <= 0.4, f.MotionAmount},
		{"transition", f.Transition == "fade" || f.Transition == "cut", f.Transition},
		{"motion", f.Motion == "kenburns" || f.Motion == "none", f.Motion},
		{"backdrop", f.Backdrop == "blur" || f.Backdrop == "black", f.Backdrop},
		{"fit", f.Fit == "auto" || f.Fit == "fill" || f.Fit == "fit", f.Fit},
		{"fill max scale", f.FillMaxScale >= 1, f.FillMaxScale},
		{"pan max upscale", f.PanMaxUpscale >= 0, f.PanMaxUpscale},
		{"pan min width", f.PanMinWidth >= 0 && f.PanMinWidth <= 1, f.PanMinWidth},
		{"pair mode", f.PairMode == "never" || f.PairMode == "needed" || f.PairMode == "chance", f.PairMode},
		{"pair portraits", f.PairPortraits >= 0 && f.PairPortraits <= 1, f.PairPortraits},
		{"pair distance", f.PairMinDistance >= 0 && f.PairMinDistance <= 1, f.PairMinDistance},
		{"pair reach", f.PairReach == "near" || f.PairReach == "anywhere", f.PairReach},
		{"widget background", f.WidgetBackground >= 0 && f.WidgetBackground <= 1, f.WidgetBackground},
		{"edge margin", f.EdgeMargin >= 0 && f.EdgeMargin <= 12, f.EdgeMargin},
		{"drift amplitude", f.DriftAmplitude >= 0 && f.DriftAmplitude <= 200, f.DriftAmplitude},
		{"drift period", f.DriftPeriod >= Duration(30*time.Second), f.DriftPeriod},
		{"face bias", f.FaceBias == FaceBiasOff || f.FaceBias == FaceBiasStart ||
			f.FaceBias == FaceBiasEnd, f.FaceBias},
		{"face bias window", f.FaceBiasWindow >= 0 && f.FaceBiasWindow <= 1, f.FaceBiasWindow},
		{"engine", slices.Contains(Engines, f.Engine), f.Engine},
	} {
		if !c.ok {
			t.Errorf("%s came out of Normalise as %v", c.what, c.got)
		}
	}
}

// Zero disables the pan cap rather than forbidding all motion: somebody who does not want the cap
// should be able to turn it off, and clamping to a minimum would take that away.
func TestZeroPanCapMeansNoCapRatherThanNoMotion(t *testing.T) {
	f := FrameDefaults()
	f.PanMaxUpscale = 0
	f.Normalise()
	if f.PanMaxUpscale != 0 {
		t.Fatalf("turning the cap off gave %v", f.PanMaxUpscale)
	}
	// With no cap, every shape fills every screen — which is what "no cap" has to mean.
	if !f.FillsAlone(640, 480, 3840, 2160, 1) {
		t.Error("with the cap off, a small photograph still counts as unable to fill a screen")
	}
}

// A widget nothing can draw is dropped rather than passed to a renderer that would show nothing and
// give no reason.
func TestUnknownWidgetsAreDropped(t *testing.T) {
	f := FrameDefaults()
	f.Widgets = []Widget{
		{Type: "clock", Slot: "top-right"},
		{Type: "lava-lamp", Slot: "top-left"},
		{Type: "climate", Slot: "nowhere", Entity: "climate.hall"},
	}
	f.Normalise()

	if len(f.Widgets) != 2 {
		t.Fatalf("three widgets, one of them imaginary, normalised to %d", len(f.Widgets))
	}
	for _, w := range f.Widgets {
		if w.Type == "lava-lamp" {
			t.Error("a widget type nothing can draw survived")
		}
		if w.Slot != "top-left" && w.Slot != "top-right" &&
			w.Slot != "bottom-left" && w.Slot != "bottom-right" {
			t.Errorf("%s ended up in corner %q", w.Type, w.Slot)
		}
		if w.Scale <= 0 {
			t.Errorf("%s has scale %v", w.Type, w.Scale)
		}
	}
}

// Two widgets answering to the same name is how a remote adjusts the wrong radiator.
func TestWidgetIdsAreMadeUnique(t *testing.T) {
	f := FrameDefaults()
	f.Widgets = []Widget{
		{Type: "climate", ID: "same", Slot: "top-left", Entity: "climate.hall"},
		{Type: "climate", ID: "same", Slot: "top-left", Entity: "climate.bedroom"},
		{Type: "light", ID: "", Slot: "top-left", Entity: "light.lamp"},
	}
	f.Normalise()

	seen := map[string]bool{}
	for _, w := range f.Widgets {
		if w.ID == "" {
			t.Error("a widget came out with no id at all")
		}
		if seen[w.ID] {
			t.Errorf("two widgets share the id %q", w.ID)
		}
		seen[w.ID] = true
	}
}

// What the overlay shows is what the brain watches, and what it will act on. Derived rather than
// configured, so there is no second list to keep in step.
func TestTheOverlayDecidesWhatIsWatched(t *testing.T) {
	f := FrameDefaults()
	f.Widgets = []Widget{
		{Type: "climate", Slot: "top-left", Entity: "climate.hall"},
		{Type: "light", Slot: "top-left", Entity: "light.kitchen", Arrows: "scene"},
		{Type: "light", Slot: "top-left", Entity: "light.hall", Arrows: "brightness"},
		{Type: "clock", Slot: "top-right"},
	}
	f.Normalise()

	entities := f.Entities()
	want := map[string]bool{"climate.hall": true, "light.kitchen": true, "light.hall": true}
	if len(entities) != len(want) {
		t.Errorf("three entities on the frame, %d watched: %v", len(entities), entities)
	}
	for _, e := range entities {
		if !want[e] {
			t.Errorf("watching %s, which is on no widget", e)
		}
	}

	// Only the light that actually offers scenes needs its scenes indexed.
	scenes := f.SceneLights()
	if len(scenes) != 1 || scenes[0] != "light.kitchen" {
		t.Errorf("scene lights came back as %v", scenes)
	}
}

// FillsAlone is the arithmetic pairing and the renderer both use, so the two cannot disagree about
// what "cannot fill the screen" means. It is a question about resolution, not shape.
func TestFillingAScreenIsAboutResolutionNotShape(t *testing.T) {
	f := FrameDefaults()
	const w, h = 1920, 1080

	// A modern portrait has pixels to spare: it is cropped hard, not enlarged.
	if !f.FillsAlone(3000, 4000, w, h, 1) {
		t.Error("a 3000×4000 portrait cannot fill a 1080p screen?")
	}
	// An old phone's cannot, without being blown up past the cap.
	if f.FillsAlone(1200, 1600, w, h, 1) {
		t.Error("a 1200×1600 photograph fills a 1080p screen without enlargement?")
	}
	// But it fills half of one, which is the entire reason pairing helps.
	if !f.FillsAlone(1200, 1600, w, h, 2) {
		t.Error("a 1200×1600 photograph cannot fill half a 1080p screen either")
	}
	// Nonsense dimensions must not make the decision: unknown shape means show it and move on.
	if !f.FillsAlone(0, 0, w, h, 1) {
		t.Error("an asset with no dimensions was judged unable to fill the screen")
	}
}

// The defaults have to be a working configuration on their own, since that is what a fresh install
// runs on until somebody touches a slider.
func TestDefaultsAreCoherent(t *testing.T) {
	c := Defaults()

	if c.Selection.HistoryWindow <= 0 {
		t.Error("the default history window vetoes nothing")
	}
	if c.Selection.SizeExponent <= 0 || c.Selection.SizeExponent > 1 {
		t.Errorf("default size exponent is %v", c.Selection.SizeExponent)
	}
	if c.Selection.Sources.RecentBy != "taken" && c.Selection.Sources.RecentBy != "added" {
		t.Errorf("default recency is measured by %q", c.Selection.Sources.RecentBy)
	}
	if c.Immich.DB.Port == 0 || c.Immich.DB.Database == "" {
		t.Error("the defaults do not describe where Immich's database usually is")
	}
	if c.Store.Path == "" {
		t.Error("the defaults do not say where the brain keeps its own state")
	}
	// Credentials are exactly the things with no sensible default, so the defaults must not pass
	// validation on their own.
	if err := c.validate(); err == nil {
		t.Error("a configuration with no credentials in it passed validation")
	}

	// And a frame built from defaults survives its own normalisation unchanged.
	f := FrameDefaults()
	before := f
	f.Normalise()
	if f.Dwell != before.Dwell || f.Fit != before.Fit || f.PairMode != before.PairMode {
		t.Error("the default frame is not a normalised frame")
	}
}
