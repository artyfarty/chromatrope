package selection

import (
	"fmt"
	"math"
	"testing"

	"chromatrope/brain/internal/immich"
)

func people() []immich.Person {
	return []immich.Person{
		{ID: "often", Name: "Arty", Assets: 2000},
		{ID: "median", Name: "Wolf", Assets: 400},
		{ID: "rare", Name: "Martha", Assets: 40},
	}
}

func asset(id string) immich.Asset { return immich.Asset{ID: id} }

// The point of balancing: somebody photographed fifty times as often should not be fifty times as
// likely to be on the wall.
func TestBalanceDampsTheCommon(t *testing.T) {
	in := map[string][]string{
		"a": {"often"}, "b": {"median"}, "c": {"rare"}, "d": nil,
	}
	b := NewFaceBalance(people(), in, nil, 1)

	got := map[string]float64{}
	for _, id := range []string{"a", "b", "c", "d"} {
		w, _ := b.Of(asset(id))
		got[id] = w
	}

	if !(got["a"] < got["b"] && got["b"] < got["c"]) {
		t.Fatalf("weights should rise as a person gets rarer: %v", got)
	}
	if got["c"] != 1 {
		t.Errorf("the rarest person should be certain: %v", got["c"])
	}
	// A photograph of nobody sits at the average, so balancing changes the mix of people without
	// changing how much of the wall is people at all. Anything else — 1 in particular — turns
	// "even out the faces" into "show fewer faces", which is not what it says.
	if got["d"] <= got["a"] || got["d"] >= got["c"] {
		t.Errorf("a faceless photograph should sit between the common and the rare: %v", got)
	}
	// Fifty times as many photographs, but nothing like fifty times the damping in practice: the
	// reference is the typical person, not the rarest.
	if got["a"] < 0.01 || got["a"] > 0.1 {
		t.Errorf("damping of the most common looks wrong: %v", got["a"])
	}
}

func TestExponentZeroLeavesTheDrawAlone(t *testing.T) {
	b := NewFaceBalance(people(), map[string][]string{"a": {"often"}, "b": nil}, nil, 0)
	for _, id := range []string{"a", "b"} {
		if w, _ := b.Of(asset(id)); w != 1 {
			t.Fatalf("exponent 0 should change nothing, got %v for %s", w, id)
		}
	}
}

// The setting is named after evening out faces, and that is all it should do: the share of the wall
// given to photographs of people must not move when it is turned up.
func TestBalancingDoesNotEmptyTheWallOfPeople(t *testing.T) {
	// A pool shaped like a real one: the common person is most of the photographs of people.
	in := map[string][]string{}
	for _, who := range people() {
		for i := 0; i < who.Assets; i++ {
			in[fmt.Sprintf("%s-%d", who.ID, i)] = []string{who.ID}
		}
	}

	b := NewFaceBalance(people(), in, nil, 1)

	// The average photograph of somebody, and the photograph of nobody, should be worth the same:
	// that equality is what keeps the ratio between them where it was.
	withPeople, n := 0.0, 0
	for id := range in {
		w, _ := b.Of(asset(id))
		withPeople += w
		n++
	}
	average := withPeople / float64(n)
	nobody, _ := b.Of(asset("landscape"))

	if math.Abs(average-nobody) > 0.02 {
		t.Fatalf("a photograph of nobody (%v) should be worth the average of the rest (%v)",
			nobody, average)
	}
}

// Zero is a ban, and a ban is the bottom of the same scale rather than a separate list.
func TestZeroIsNever(t *testing.T) {
	in := map[string][]string{"a": {"rare"}, "group": {"often", "rare"}}
	b := NewFaceBalance(people(), in, map[string]float64{"rare": 0}, 1)

	if w, why := b.Of(asset("a")); w != 0 || why == "" {
		t.Fatalf("a banned face should never be shown, and should say who: %v %q", w, why)
	}
	// Also when they are only one of several: the point is not to see them.
	if w, _ := b.Of(asset("group")); w != 0 {
		t.Fatalf("a banned face bans the photograph it is in, got %v", w)
	}
}

// A group photograph is how a rare face gets its airtime; punishing it for also containing a common
// one would take that away.
func TestTheLeastDampedPersonDecides(t *testing.T) {
	in := map[string][]string{"alone": {"often"}, "group": {"often", "rare"}}
	b := NewFaceBalance(people(), in, nil, 1)

	alone, _ := b.Of(asset("alone"))
	group, _ := b.Of(asset("group"))
	if group <= alone {
		t.Fatalf("a photograph of both should ride on the rarer: alone %v, group %v", alone, group)
	}
	if group != 1 {
		t.Errorf("with the rarest person in it, the group photo should be certain: %v", group)
	}
}

// The manual multiplier overrules the arithmetic, which is what it is for.
func TestManualOverrulesTheArithmetic(t *testing.T) {
	in := map[string][]string{"a": {"often"}}
	plain := NewFaceBalance(people(), in, nil, 1)
	boosted := NewFaceBalance(people(), in, map[string]float64{"often": 8}, 1)

	before, _ := plain.Of(asset("a"))
	after, _ := boosted.Of(asset("a"))
	if after <= before {
		t.Fatalf("asking for more of somebody should produce more: %v then %v", before, after)
	}
}
