package media

import (
	"testing"

	"chromatrope/brain/internal/immich"
)

// Immich's recorded dimensions are post-orientation, so they decide *whether* a rendition is
// sideways; the EXIF tag only decides which way to turn it. Getting that division wrong is how the
// predecessor project ended up unable to fix this at all.
func TestNeedsRotation(t *testing.T) {
	cases := []struct {
		name     string
		asset    immich.RenditionInfo
		decodedW int
		decodedH int
		unknown  rotation
		want     rotation
	}{
		{
			name:     "portrait stored upright is left alone",
			asset:    immich.RenditionInfo{Width: 3000, Height: 4000, Orientation: "1"},
			decodedW: 1080, decodedH: 1440,
			unknown: rotateCW, want: rotateNone,
		},
		{
			name:     "portrait stored sideways with orientation 6 turns clockwise",
			asset:    immich.RenditionInfo{Width: 3000, Height: 4000, Orientation: "6"},
			decodedW: 1440, decodedH: 1080,
			unknown: rotateCW, want: rotateCW,
		},
		{
			name:     "orientation 8 turns the other way",
			asset:    immich.RenditionInfo{Width: 3000, Height: 4000, Orientation: "8"},
			decodedW: 1440, decodedH: 1080,
			unknown: rotateCW, want: rotateCCW,
		},
		{
			// The large real-world cohort: no orientation was ever recorded, or it was recorded as
			// an invalid "0". The shape still proves the pixels are sideways.
			name:     "missing orientation falls back to the configured direction",
			asset:    immich.RenditionInfo{Width: 3000, Height: 4000, Orientation: ""},
			decodedW: 1440, decodedH: 1080,
			unknown: rotateCCW, want: rotateCCW,
		},
		{
			name:     "invalid zero orientation is treated as missing",
			asset:    immich.RenditionInfo{Width: 3000, Height: 4000, Orientation: "0"},
			decodedW: 1440, decodedH: 1080,
			unknown: rotateCW, want: rotateCW,
		},
		{
			name:     "a landscape asset in a landscape file is fine",
			asset:    immich.RenditionInfo{Width: 4000, Height: 3000, Orientation: "1"},
			decodedW: 1440, decodedH: 1080,
			unknown: rotateCW, want: rotateNone,
		},
		{
			// 180° rotation leaves dimensions alone, so this check cannot see it — and must not
			// invent a quarter turn out of a tag it has no evidence for.
			name:     "a 180 degree tag on matching dimensions changes nothing",
			asset:    immich.RenditionInfo{Width: 4000, Height: 3000, Orientation: "3"},
			decodedW: 1440, decodedH: 1080,
			unknown: rotateCW, want: rotateNone,
		},
		{
			name:     "square assets carry no signal",
			asset:    immich.RenditionInfo{Width: 2000, Height: 2000, Orientation: ""},
			decodedW: 1000, decodedH: 1200,
			unknown: rotateCW, want: rotateNone,
		},
		{
			name:     "unknown asset dimensions mean no opinion",
			asset:    immich.RenditionInfo{Orientation: "6"},
			decodedW: 1440, decodedH: 1080,
			unknown: rotateCW, want: rotateNone,
		},
		{
			name:     "the fallback can be switched off entirely",
			asset:    immich.RenditionInfo{Width: 3000, Height: 4000, Orientation: ""},
			decodedW: 1440, decodedH: 1080,
			unknown: rotateNone, want: rotateNone,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := needsRotation(c.asset, c.decodedW, c.decodedH, c.unknown); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestParseRotation(t *testing.T) {
	for input, want := range map[string]rotation{
		"":     rotateCW, // the default: the common camera case
		"cw":   rotateCW,
		"CCW":  rotateCCW,
		"left": rotateCCW,
		"none": rotateNone,
		"off":  rotateNone,
	} {
		if got := parseRotation(input); got != want {
			t.Errorf("parseRotation(%q) = %v, want %v", input, got, want)
		}
	}
}
