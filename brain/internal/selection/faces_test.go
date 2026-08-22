package selection

import (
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
	// A photograph with nobody in it is not a person appearing too often.
	if got["d"] != 1 {
		t.Errorf("a photograph with no faces should be untouched: %v", got["d"])
	}
	// Fifty times as many photographs, but nothing like fifty times the damping in practice: the
	// reference is the typical person, not the rarest.
	if got["a"] < 0.01 || got["a"] > 0.1 {
		t.Errorf("damping of the most common looks wrong: %v", got["a"])
	}
}

func TestExponentZeroLeavesTheDrawAlone(t *testing.T) {
	b := NewFaceBalance(people(), map[string][]string{"a": {"often"}}, nil, 0)
	if w, _ := b.Of(asset("a")); w != 1 {
		t.Fatalf("exponent 0 should change nothing, got %v", w)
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
