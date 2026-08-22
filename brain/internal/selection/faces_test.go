package selection

import (
	"fmt"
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
	b := NewFaceBalance(people(), in, nil, 1, 1)

	got := map[string]float64{}
	for _, id := range []string{"a", "b", "c", "d"} {
		w, _ := b.Of(asset(id))
		got[id] = w
	}

	if !(got["a"] < got["b"] && got["b"] <= got["c"]) {
		t.Fatalf("weights should rise as a person gets rarer: %v", got)
	}
	// Anybody at or below the typical count is certain; only those above it are damped. Rejection
	// sampling has no way to say "more often than always", so the top of the scale is a clamp.
	if got["c"] != 1 || got["b"] != 1 {
		t.Errorf("nobody at or below the median should be damped: %v", got)
	}
	// One faceless photograph makes "no one" the rarest participant of all — the same rule as
	// anybody else, which is the point.
	if got["d"] != 1 {
		t.Errorf("with one faceless photo, no one is the rarest participant: %v", got)
	}
	// And the common one is damped without being annihilated by whoever happens to be rarest.
	if got["a"] < 0.1 || got["a"] > 0.35 {
		t.Errorf("damping of the most common looks wrong: %v", got["a"])
	}
}

func TestExponentZeroLeavesTheDrawAlone(t *testing.T) {
	b := NewFaceBalance(people(), map[string][]string{"a": {"often"}, "b": nil}, nil, 0, 1)
	for _, id := range []string{"a", "b"} {
		if w, _ := b.Of(asset(id)); w != 1 {
			t.Fatalf("exponent 0 should change nothing, got %v for %s", w, id)
		}
	}
}

// "No one" is a participant, not an exception. Landscapes are usually the largest group in a
// library, and a rule that evens out the people while leaving the largest group of all untouched is
// not evening anything out.
func TestNoOneIsAParticipant(t *testing.T) {
	// A pool shaped like a real one: the common person is most of the photographs of people.
	in := map[string][]string{}
	for _, who := range people() {
		for i := 0; i < who.Assets; i++ {
			in[fmt.Sprintf("%s-%d", who.ID, i)] = []string{who.ID}
		}
	}

	// Five thousand landscapes against two thousand photographs of the most common person: no one
	// is now the biggest group, so it should be damped harder than any of them.
	b := NewFaceBalance(people(), in, nil, 1, 5000)

	nobody, why := b.Of(asset("landscape"))
	common, _ := b.Of(asset("often-1"))
	rare, _ := b.Of(asset("rare-1"))

	// The biggest group is damped hardest. The others are at or below the typical count and so are
	// certain — which is the clamp, not an accident.
	if !(nobody < common && common <= rare) {
		t.Fatalf("the biggest group should be damped hardest: nobody %v, common %v, rare %v",
			nobody, common, rare)
	}
	if why == "" {
		t.Error("a damped photograph should say why, even when the reason is that it has nobody in it")
	}

	// And it can be overruled by hand like anybody else, including all the way to never.
	banned := NewFaceBalance(people(), in, map[string]float64{NoOne: 0}, 1, 5000)
	if w, _ := banned.Of(asset("landscape")); w != 0 {
		t.Fatalf("no one should be bannable like anybody else, got %v", w)
	}
}

// Zero is a ban, and a ban is the bottom of the same scale rather than a separate list.
func TestZeroIsNever(t *testing.T) {
	in := map[string][]string{"a": {"rare"}, "group": {"often", "rare"}}
	b := NewFaceBalance(people(), in, map[string]float64{"rare": 0}, 1, 0)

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
	b := NewFaceBalance(people(), in, nil, 1, 0)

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
	plain := NewFaceBalance(people(), in, nil, 1, 0)
	boosted := NewFaceBalance(people(), in, map[string]float64{"often": 8}, 1, 0)

	before, _ := plain.Of(asset("a"))
	after, _ := boosted.Of(asset("a"))
	if after <= before {
		t.Fatalf("asking for more of somebody should produce more: %v then %v", before, after)
	}
}
