package selection

import (
	"testing"

	"chromatrope/brain/internal/immich"
)

func TestLooksLikeScreenshot(t *testing.T) {
	cases := []struct {
		name  string
		asset immich.Asset
		want  bool
	}{
		{
			// The dominant real shape: an iPhone screenshot, backed up as IMG_1234.PNG with no
			// camera metadata. 1 235 assets of exactly this size in the reference library.
			name:  "phone screen resolution without camera metadata",
			asset: immich.Asset{Width: 2778, Height: 1284},
			want:  true,
		},
		{
			name:  "the same resolution the other way up",
			asset: immich.Asset{Width: 1284, Height: 2778},
			want:  true,
		},
		{
			// The trap that makes the camera check necessary on its own terms: a photograph
			// happening to be exported at a screen size.
			name:  "a real photograph at a screen resolution is kept",
			asset: immich.Asset{Width: 1080, Height: 1920, HasCameraMetadata: true},
			want:  false,
		},
		{
			// And the trap in the other direction: 8 005 images in the reference library have no
			// camera metadata, and by filename most are ordinary photos with stripped EXIF.
			name:  "a stripped-EXIF photo at an ordinary size is kept",
			asset: immich.Asset{Width: 3024, Height: 4032},
			want:  false,
		},
		{
			name:  "unknown dimensions decide nothing",
			asset: immich.Asset{},
			want:  false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := LooksLikeScreenshot(c.asset); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestDedupeKeepsTheBestCopy(t *testing.T) {
	assets := []immich.Asset{
		{ID: "a-small", DuplicateID: "grp", FileSize: 100_000, Width: 1000, Height: 800},
		{ID: "a-large", DuplicateID: "grp", FileSize: 900_000, Width: 4000, Height: 3000},
		{ID: "b", DuplicateID: "other", FileSize: 50_000},
		{ID: "ungrouped"},
	}

	kept := Dedupe(assets)

	if len(kept) != 3 {
		t.Fatalf("expected the duplicate pair to collapse to one, got %d assets", len(kept))
	}
	ids := map[string]bool{}
	for _, a := range kept {
		ids[a.ID] = true
	}
	if !ids["a-large"] || ids["a-small"] {
		t.Errorf("expected the largest copy to survive, kept %v", ids)
	}
	if !ids["ungrouped"] || !ids["b"] {
		t.Errorf("expected assets outside a duplicate pair to pass through, kept %v", ids)
	}
}

// Order must not decide the winner: the library is assembled from several pool queries and their
// order is not something anyone should have to think about.
func TestDedupeIsOrderIndependent(t *testing.T) {
	forward := []immich.Asset{
		{ID: "one", DuplicateID: "grp", FileSize: 10},
		{ID: "two", DuplicateID: "grp", FileSize: 20},
	}
	reversed := []immich.Asset{forward[1], forward[0]}

	a, b := Dedupe(forward), Dedupe(reversed)
	if len(a) != 1 || len(b) != 1 || a[0].ID != b[0].ID {
		t.Fatalf("dedupe depends on input order: %v vs %v", a, b)
	}
}

// Equal-sized copies still have to resolve to the same one every time, or the frame would show a
// different member of the pair after each restart.
func TestDedupeIsStableForIdenticalCopies(t *testing.T) {
	assets := []immich.Asset{
		{ID: "zzz", DuplicateID: "grp", FileSize: 10, Width: 100, Height: 100},
		{ID: "aaa", DuplicateID: "grp", FileSize: 10, Width: 100, Height: 100},
	}
	if kept := Dedupe(assets); len(kept) != 1 || kept[0].ID != "aaa" {
		t.Fatalf("expected a stable winner, got %v", kept)
	}
}
