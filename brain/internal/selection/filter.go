package selection

import "chromatrope/brain/internal/immich"

// Two kinds of thing in a photo library that nobody wants on a wall: the same picture twice, and
// pictures that are not photographs.

// screenSizes lists device screen resolutions, normalised to short×long so orientation does not
// matter. A screenshot is exactly the size of the screen it was taken on, which is a far more
// reliable signal than a filename — iOS backups rename screenshots to IMG_1234.PNG, and only 11
// files in the reference library are actually called "screenshot" anything.
var screenSizes = map[[2]int]bool{
	// iPhone
	{640, 960}: true, {640, 1136}: true, {750, 1334}: true, {828, 1792}: true,
	{1080, 1920}: true, {1125, 2436}: true, {1170, 2532}: true, {1179, 2556}: true,
	{1242, 2208}: true, {1242, 2688}: true, {1284, 2778}: true, {1290, 2796}: true,
	{1320, 2868}: true,
	// iPad
	{1536, 2048}: true, {1620, 2160}: true, {1668, 2224}: true, {1668, 2388}: true,
	{1640, 2360}: true, {2048, 2732}: true,
	// Android phones
	{1080, 2160}: true, {1080, 2280}: true, {1080, 2340}: true, {1080, 2400}: true,
	{1440, 2560}: true, {1440, 2960}: true, {1440, 3040}: true, {1440, 3120}: true,
	// Desktops and laptops
	{768, 1366}: true, {800, 1280}: true, {900, 1440}: true, {1050, 1680}: true,
	{1080, 2560}: true, {1200, 1920}: true, {1600, 2560}: true,
	{1800, 2880}: true, {2160, 3840}: true,
}

// LooksLikeScreenshot reports whether an asset is a picture of a screen rather than a photograph.
//
// Two conditions together, because either alone is wrong. Missing camera metadata is far too broad
// on its own — 8 005 images in the reference library have none, and by filename most of them are
// ordinary photos whose EXIF was stripped in transit. An exact screen resolution alone would catch
// real photos that happen to have been cropped or exported to a common size. Requiring both leaves
// the population that is actually screenshots.
func LooksLikeScreenshot(a immich.Asset) bool {
	if a.HasCameraMetadata {
		return false
	}
	w, h := a.Width, a.Height
	if w == 0 || h == 0 {
		return false
	}
	if w > h {
		w, h = h, w
	}
	return screenSizes[[2]int{w, h}]
}

// Dedupe collapses Immich's duplicate groups, keeping the best copy of each.
//
// Immich has already done the hard part: its duplicate detection populates duplicateId, so this is
// a grouping rather than a comparison. "Best" is the largest file, which is the least re-compressed
// copy — the one worth putting on a screen.
//
// Assets outside any group pass through untouched.
func Dedupe(assets []immich.Asset) []immich.Asset {
	best := map[string]int{} // duplicate group -> index of the winner so far
	keep := make([]bool, len(assets))

	for i, a := range assets {
		if a.DuplicateID == "" {
			keep[i] = true
			continue
		}
		prev, seen := best[a.DuplicateID]
		if !seen {
			best[a.DuplicateID] = i
			continue
		}
		if betterCopy(a, assets[prev]) {
			best[a.DuplicateID] = i
		}
	}
	for _, i := range best {
		keep[i] = true
	}

	out := make([]immich.Asset, 0, len(assets))
	for i, a := range assets {
		if keep[i] {
			out = append(out, a)
		}
	}
	return out
}

// betterCopy prefers the largest file, then the larger pixel area, then the lower id so the choice
// is stable across restarts rather than depending on map iteration.
func betterCopy(a, b immich.Asset) bool {
	switch {
	case a.FileSize != b.FileSize:
		return a.FileSize > b.FileSize
	case a.Width*a.Height != b.Width*b.Height:
		return a.Width*a.Height > b.Width*b.Height
	default:
		return a.ID < b.ID
	}
}
