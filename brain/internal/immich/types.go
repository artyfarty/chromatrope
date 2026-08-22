// Package immich holds the brain's own view of a photo library: domain types plus the interface
// that both transports (database, HTTP API) implement.
//
// Nothing in this package knows about SQL or HTTP. That separation is what keeps the fallback
// transport honest — see docs/immich-integration.md.
package immich

import "time"

// MediaType distinguishes stills from video.
type MediaType string

const (
	TypeImage MediaType = "IMAGE"
	TypeVideo MediaType = "VIDEO"
)

// Pool names the reason an asset is in the playback set. An asset can belong to several.
type Pool string

const (
	PoolAlbum    Pool = "album"
	PoolFavorite Pool = "favorite"
	PoolRated    Pool = "rated"
	PoolRecent   Pool = "recent"
	PoolRandom   Pool = "random"
)

// Asset is one photo (or video) as the selection model sees it.
type Asset struct {
	ID   string
	Type MediaType

	// TakenAt is the local capture time — the axis burst clustering works on.
	TakenAt time.Time
	// AddedAt is when Immich learned about the asset, which is what "recent" means.
	AddedAt time.Time

	// Width and Height are post-orientation display dimensions: Immich stores the shape the image
	// should appear as, which is what makes the orientation defect detectable rather than a guess
	// (see docs/portrait-rendering.md).
	Width, Height int

	Favorite bool
	Rating   int

	// DuplicateID groups assets Immich's own duplicate detection considers the same picture.
	DuplicateID string
	// FileSize picks between copies: the largest is the least re-compressed.
	FileSize int64
	// HasCameraMetadata distinguishes photographs from pictures of screens — weakly on its own,
	// usefully in combination (see selection.LooksLikeScreenshot).
	HasCameraMetadata bool

	// Orientation is the raw EXIF value as Immich recorded it. It is deliberately a string: real
	// libraries contain empty values and an invalid "0" alongside the valid 1..8.
	Orientation string

	City, Country string

	// ThumbHash decodes to a blurred preview in a few dozen bytes — enough for an instant
	// placeholder on the client with no round-trip.
	ThumbHash []byte

	// AlbumIDs is the attribution the sampler and the on-screen source label both need.
	AlbumIDs []string
	// Pools records why this asset is in the playback set.
	Pools []Pool
}

// IsPortrait reports whether the asset should be displayed taller than wide.
func (a Asset) IsPortrait() bool { return a.Height > a.Width }

// AspectRatio is width over height of the intended display shape.
func (a Asset) AspectRatio() float64 {
	if a.Height == 0 {
		return 0
	}
	return float64(a.Width) / float64(a.Height)
}

// InPool reports whether the asset arrived via the given pool.
func (a Asset) InPool(p Pool) bool {
	for _, got := range a.Pools {
		if got == p {
			return true
		}
	}
	return false
}

// User is an Immich account. The brain shows a library "as seen by" one or more of them, which is
// what makes a shared household frame possible: a partner's photos appear only if that partner is
// among the chosen viewers, or shares with one of them.
type User struct {
	ID    string
	Name  string
	Email string
	Admin bool
}

// Label is the friendliest name available for display.
func (u User) Label() string {
	if u.Name != "" {
		return u.Name
	}
	return u.Email
}

// Album is a container plus the two numbers the spread-weighted sampler runs on.
type Album struct {
	ID   string
	Name string

	// Assets is how many playable stills the album holds.
	Assets int
	// SpreadDays is the distance between its earliest and latest capture date. It separates events
	// (days) from collections (years) — the distinction the sampler weights on.
	SpreadDays int

	// LatestAt is the capture time of its newest photo. Immich orders albums by this, and a picker
	// that orders them differently makes people hunt for an album they just saw in Immich.
	LatestAt time.Time
	// CoverAssetID is the album's chosen thumbnail, falling back to its newest photo when nobody
	// picked one.
	CoverAssetID string
}

// Person is somebody Immich's face clustering has grouped and, usually, somebody has named.
//
// The brain uses them for two things: weighting the draw so that one person does not end up owning
// the wall, and letting somebody say "not this face, ever" from the sofa.
type Person struct {
	ID   string
	Name string
	// Assets is how many photographs in the current pool contain them — the number the automatic
	// balancing works from, and the number that makes the console's list worth reading.
	Assets int
	// Thumbnail is the crop Immich generated of their face, as a path in Immich's own filesystem
	// namespace. Empty when the clustering has not produced one yet.
	Thumbnail string
	Hidden    bool
}

// Face is one detected face.
//
// The bounding box is NOT in the asset's coordinate system: it is in the frame of whatever image
// the detector ran on, which is usually a downscaled preview but sometimes the full-resolution
// original. Always normalise against FrameW/FrameH. Roughly a third of a real library's faces
// happen to share the asset's dimensions, which is precisely why a wrong implementation looks
// correct in casual testing (see docs/portrait-rendering.md).
type Face struct {
	AssetID        string
	X1, Y1, X2, Y2 int
	FrameW, FrameH int
	// PersonID is who Immich thinks this is, empty when the face has not been clustered to anybody.
	// It is what makes a face box actionable rather than merely decorative.
	PersonID   string
	PersonName string
}

// Rect returns the face box as fractions of the image, in the range 0..1, ready to be projected
// onto whatever the client actually displays.
func (f Face) Rect() (x, y, w, h float64) {
	if f.FrameW == 0 || f.FrameH == 0 {
		return 0, 0, 0, 0
	}
	fw, fh := float64(f.FrameW), float64(f.FrameH)
	x = float64(f.X1) / fw
	y = float64(f.Y1) / fh
	w = float64(f.X2-f.X1) / fw
	h = float64(f.Y2-f.Y1) / fh
	return x, y, w, h
}

// Area is the fraction of the frame the face covers, used to pick the dominant subject when an
// image contains several faces.
func (f Face) Area() float64 {
	_, _, w, h := f.Rect()
	return w * h
}

// Center returns the face's midpoint as fractions of the image.
func (f Face) Center() (x, y float64) {
	rx, ry, rw, rh := f.Rect()
	return rx + rw/2, ry + rh/2
}
