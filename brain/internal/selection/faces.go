package selection

import (
	"math"
	"sort"

	"chromatrope/brain/internal/immich"
)

// FaceBalance turns "who is in this photograph" into how likely it is to be shown.
//
// Two things at once, the same pair the albums already have: arithmetic underneath and a person
// overruling it on top.
//
// The arithmetic is inverse frequency. Somebody photographed two thousand times and somebody
// photographed forty are not equally likely to come up, and left alone the wall becomes a portrait
// of whoever holds the camera least. The exponent is how far to go: 0 leaves the draw alone, 1 makes
// appearances fully inverse to how common somebody is, and the sensible settings are in between —
// evening it out completely would make the rare faces feel over-represented, because they are.
//
// The override is a multiplier per person, where 0 means never. A ban being the bottom of a scale
// rather than a separate list means there is one mechanism to understand.
type FaceBalance struct {
	// People is who is in each asset, keyed by asset id.
	People map[string][]string
	// Weight is the resolved probability for each person, in (0, 1].
	Weight map[string]float64
	// Banned is who is never to be shown.
	Banned map[string]bool
	// Nobody is what a photograph with no recognised face is worth.
	//
	// It has to be the average of everybody else rather than 1, or balancing does something nobody
	// asked for: rejection sampling can only ever *reduce* a candidate's chances, so damping the
	// common faces while leaving landscapes untouched does not rebalance the people — it quietly
	// empties the wall of people altogether. Measured on the reference library, turning balancing on
	// took face appearances across three hundred slots from 85 to 31 while barely moving who was in
	// them, which is the wrong result twice over.
	//
	// Damping the faceless photographs by the same average keeps the ratio of people to everything
	// else exactly where it was, and leaves the setting doing only the thing it is named after.
	Nobody float64
	// Names is for explaining a rejection in words somebody can act on.
	Names map[string]string
}

// NewFaceBalance resolves the weights once, for a library snapshot.
func NewFaceBalance(people []immich.Person, inAsset map[string][]string,
	manual map[string]float64, exponent float64) *FaceBalance {

	b := &FaceBalance{
		People: inAsset,
		Weight: map[string]float64{},
		Banned: map[string]bool{},
		Names:  map[string]string{},
	}
	if len(people) == 0 {
		return b
	}

	// The typical person is the reference, not the rarest one. Against the rarest, everybody else
	// looks like they should almost never appear, and the wall fills with whoever happens to have
	// been photographed once.
	counts := make([]int, 0, len(people))
	for _, p := range people {
		if p.Assets > 0 {
			counts = append(counts, p.Assets)
		}
	}
	if len(counts) == 0 {
		return b
	}
	sort.Ints(counts)
	median := float64(counts[len(counts)/2])

	raw := make(map[string]float64, len(people))
	highest := 0.0
	for _, p := range people {
		b.Names[p.ID] = p.Name

		multiplier := 1.0
		if m, set := manual[p.ID]; set {
			multiplier = m
		}
		if multiplier <= 0 {
			b.Banned[p.ID] = true
			continue
		}

		balanced := 1.0
		if exponent > 0 && p.Assets > 0 {
			balanced = math.Pow(median/float64(p.Assets), exponent)
		}
		w := multiplier * balanced
		raw[p.ID] = w
		if w > highest {
			highest = w
		}
	}

	// Normalised so the most-favoured person is certain and everybody else is relative to them.
	// Rejection sampling cannot express "more often than always", so the scale has to end at 1 —
	// which makes every weight a statement about who is *damped*, and damping is the whole idea.
	for id, w := range raw {
		b.Weight[id] = w / highest
	}

	// What a photograph of nobody is worth: whatever a photograph of somebody is worth on average,
	// weighted by how often each person actually turns up. See the field's comment.
	seen, total := 0, 0.0
	for _, p := range people {
		if w, known := b.Weight[p.ID]; known {
			total += w * float64(p.Assets)
			seen += p.Assets
		}
	}
	b.Nobody = 1
	if seen > 0 {
		b.Nobody = total / float64(seen)
	}
	return b
}

// Of returns how likely this photograph is to be kept, and why if it is not certain.
//
// A photograph with nobody in it is worth the average of the ones with somebody, so that balancing
// changes the mix of people without changing how much of the wall is people at all.
//
// Where several people are in one photograph the *least* damped decides. The alternative — the most
// damped, or the product — punishes a group photograph for containing somebody common, when a group
// photograph is exactly how a rare face gets its airtime.
func (b *FaceBalance) Of(a immich.Asset) (float64, string) {
	who := b.People[a.ID]
	if len(who) == 0 {
		return b.Nobody, "keeping the balance of people to everything else"
	}

	best := 0.0
	bestName := ""
	for _, id := range who {
		if b.Banned[id] {
			name := b.Names[id]
			if name == "" {
				name = "somebody"
			}
			return 0, name + " is never shown"
		}
		if w, known := b.Weight[id]; known && w > best {
			best = w
			bestName = b.Names[id]
		}
	}
	if best == 0 {
		// Faces Immich has not clustered to anybody: nothing is known about who they are, so this
		// photograph is treated like one with nobody in it.
		return b.Nobody, "keeping the balance of people to everything else"
	}
	if bestName == "" {
		bestName = "somebody"
	}
	return best, bestName + " comes up often"
}
