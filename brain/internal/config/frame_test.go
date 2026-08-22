package config

import "testing"

// The same arithmetic the renderer uses to choose between a full-width pan and a narrow column, so
// "cannot fill the screen" means one thing rather than two that drift apart.
func TestFillsAlone(t *testing.T) {
	f := FrameDefaults() // pan_max_upscale 1.5, motion_amount 0.08

	cases := []struct {
		name          string
		w, h          int
		alone, paired bool
	}{
		{"a modern portrait fills a television on its own", 3024, 4032, true, true},
		{"the 960x1280 telephone era cannot, but fills half", 960, 1280, false, true},
		{"a 152px square fills neither", 152, 152, false, false},
		{"a landscape is not the question but is answered anyway", 4032, 3024, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := f.FillsAlone(c.w, c.h, 1920, 1080, 1); got != c.alone {
				t.Errorf("alone: got %v, want %v", got, c.alone)
			}
			if got := f.FillsAlone(c.w, c.h, 1920, 1080, 2); got != c.paired {
				t.Errorf("paired: got %v, want %v", got, c.paired)
			}
		})
	}

	// Zero disables the cap, so everything fills everything.
	off := f
	off.PanMaxUpscale = 0
	if !off.FillsAlone(152, 152, 1920, 1080, 1) {
		t.Error("with the cap off, nothing is too small")
	}
}
