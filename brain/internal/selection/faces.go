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
	// "No one" is a participant in the balancing like anybody else, with its own count and its own
	// multiplier. Landscapes are usually the largest group in a library, and a rule that evens out
	// the people while leaving the largest group of all untouched is not evening anything out.
	//
	// (The first attempt pinned this to the average of the people, to hold the ratio of people to
	// everything else exactly where it was. That is a different, defensible policy — but it is not
	// what "even out the faces" means, and it made the setting unable to answer the question it was
	// built for.)
	Nobody float64
	// Names is for explaining a rejection in words somebody can act on.
	Names map[string]string
}

// NoOne is the id under which photographs with nobody in them are counted and weighted. It is a
// participant, not an exception: see FaceBalance.Nobody.
const NoOne = "no-one"

// NewFaceBalance resolves the weights once, for a library snapshot.
//
// faceless is how many photographs in the pool have nobody recognised in them.
func NewFaceBalance(people []immich.Person, inAsset map[string][]string,
	manual map[string]float64, exponent float64, faceless int) *FaceBalance {

	b := &FaceBalance{
		People: inAsset,
		Weight: map[string]float64{},
		Banned: map[string]bool{},
		Names:  map[string]string{},
	}
	// "No one" joins the list rather than sitting outside it.
	if faceless > 0 {
		people = append(append([]immich.Person(nil), people...),
			immich.Person{ID: NoOne, Name: "no one", Assets: faceless})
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
		raw[p.ID] = multiplier * balanced
	}

	// Normalised against the typical participant, then clamped: anybody at or below the median
	// count is certain, and only those above it are damped.
	//
	// Not against the most-favoured, which is what this did first. One participant with a handful of
	// photographs then sets the scale for everybody, and a single rare face — or a library with two
	// landscapes in it — compresses the entire cast into near-invisibility. The median is stable
	// against exactly that, and rejection sampling cannot express "more often than always" anyway,
	// so the top of the scale has to be a clamp rather than a maximum.
	scale := 1.0
	if len(counts) > 0 {
		mid := float64(counts[len(counts)/2])
		if exponent > 0 && mid > 0 {
			scale = math.Pow(median/mid, exponent)
		}
	}
	if scale <= 0 {
		scale = 1
	}
	for id, w := range raw {
		b.Weight[id] = math.Min(1, w/scale)
	}

	b.Nobody = 1
	if w, known := b.Weight[NoOne]; known {
		b.Nobody = w
	}
	if b.Banned[NoOne] {
		b.Nobody = 0
	}
	return b
}

// Of returns how likely this photograph is to be kept, and why if it is not certain.
//
// A photograph with nobody in it is weighed like anybody else's photographs: "no one" is a
// participant with a count and a multiplier of its own.
//
// Where several people are in one photograph the *least* damped decides. The alternative — the most
// damped, or the product — punishes a group photograph for containing somebody common, when a group
// photograph is exactly how a rare face gets its airtime.
func (b *FaceBalance) Of(a immich.Asset) (float64, string) {
	who := b.People[a.ID]
	if len(who) == 0 {
		return b.Nobody, "photographs of no one come up often"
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
		return b.Nobody, "photographs of no one come up often"
	}
	if bestName == "" {
		bestName = "somebody"
	}
	return best, bestName + " comes up often"
}
