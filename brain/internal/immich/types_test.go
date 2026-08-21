package immich

import (
	"math"
	"testing"
)

// The face-box coordinate frame is the single easiest thing to get wrong in this project, and a
// wrong implementation looks right on roughly a third of a real library — the third where the
// detector happened to run at the asset's own dimensions. So the case that matters is the one
// where the frames differ.
func TestFaceRectUsesDetectorFrameNotAssetDimensions(t *testing.T) {
	// A 4000x6000 original, detected on a 1440x2160 preview, face box in the middle of that
	// preview: x 360..1080 (a quarter to three quarters), y 540..1620.
	f := Face{
		X1: 360, Y1: 540, X2: 1080, Y2: 1620,
		FrameW: 1440, FrameH: 2160,
	}

	x, y, w, h := f.Rect()
	assertClose(t, "x", x, 0.25)
	assertClose(t, "y", y, 0.25)
	assertClose(t, "w", w, 0.5)
	assertClose(t, "h", h, 0.5)

	cx, cy := f.Center()
	assertClose(t, "center x", cx, 0.5)
	assertClose(t, "center y", cy, 0.5)

	assertClose(t, "area", f.Area(), 0.25)

	// Normalising against the original's dimensions instead would place this face at 0.09, 0.09 —
	// shifted toward the upper-left, which is exactly the reported failure mode.
	wrongX := float64(f.X1) / 4000
	if math.Abs(wrongX-x) < 0.01 {
		t.Fatal("test is not exercising the trap: both framings agree")
	}
}

func TestFaceRectHandlesMissingFrame(t *testing.T) {
	// Face rows with a zero frame would otherwise divide by zero and poison a render hint.
	f := Face{X1: 10, Y1: 10, X2: 20, Y2: 20}
	if x, y, w, h := f.Rect(); x != 0 || y != 0 || w != 0 || h != 0 {
		t.Fatalf("expected a zero rect for a frameless face, got %v %v %v %v", x, y, w, h)
	}
}

func TestIsPortraitAndAspect(t *testing.T) {
	tall := Asset{Width: 3000, Height: 4000}
	wide := Asset{Width: 4000, Height: 3000}
	unknown := Asset{} // 50 assets in the reference library carry no dimensions at all

	if !tall.IsPortrait() {
		t.Error("expected a taller-than-wide asset to be a portrait")
	}
	if wide.IsPortrait() {
		t.Error("expected a wider-than-tall asset not to be a portrait")
	}
	if unknown.IsPortrait() {
		t.Error("an asset with unknown dimensions must not claim to be a portrait")
	}
	if got := unknown.AspectRatio(); got != 0 {
		t.Errorf("expected a zero aspect ratio for unknown dimensions, got %v", got)
	}
	assertClose(t, "aspect", wide.AspectRatio(), 4.0/3.0)
}

func TestPoolMembership(t *testing.T) {
	a := Asset{Pools: []Pool{PoolAlbum, PoolRecent}}
	if !a.InPool(PoolRecent) {
		t.Error("expected the asset to report its recent-pool membership")
	}
	if a.InPool(PoolFavorite) {
		t.Error("expected the asset not to claim favourite membership")
	}
}

func assertClose(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}
