package immich

import (
	"context"
	"errors"
)

// Rendition names one of the derivative images Immich generates for an asset.
type Rendition string

const (
	// RenditionPreview is the display-sized rendition — the right size for a 1080p frame, and the
	// one a slideshow should normally show.
	RenditionPreview Rendition = "preview"
	// RenditionThumbnail is the small one, for grids.
	RenditionThumbnail Rendition = "thumbnail"
	// RenditionFullsize exists only for some assets.
	RenditionFullsize Rendition = "fullsize"
)

// ErrNoRendition means Immich has no such rendition for the asset yet.
var ErrNoRendition = errors.New("no such rendition")

// ErrBadCredentials means the email and password together do not name anybody. One error for
// several causes on purpose — see Source.Authenticate.
var ErrBadCredentials = errors.New("that email and password do not match an account")

// ErrNotAdmin means the account is real but does not administer the server.
var ErrNotAdmin = errors.New("that account is not an administrator of this Immich server")

// RenditionInfo is a generated image plus the shape it should display as.
type RenditionInfo struct {
	Path string

	// Width and Height are the asset's post-orientation display dimensions, straight from Immich's
	// own metadata. They are authoritative: when the file on disk decodes to their transpose, the
	// pixels are rotated and the orientation tag was lost somewhere upstream.
	Width, Height int

	// Orientation is the raw EXIF value Immich recorded — 1..8 when known, and in real libraries
	// frequently empty or an invalid "0". It answers *which way* to rotate; the dimensions answer
	// *whether* to.
	Orientation string
}

// PoolSpec describes which assets should form the playback set. It is deliberately declarative:
// both transports must be able to satisfy it, and the config UI edits exactly these fields.
type PoolSpec struct {
	// Viewers is whose library this is. Empty means every user on the server — the right default
	// for a single-account instance, and the wrong one the moment a household shares a server.
	//
	// A viewer sees: assets they own, albums shared with them at any role, and — when
	// IncludePartners is set — assets owned by anyone who has partnered with them.
	Viewers []string
	// IncludePartners follows Immich's partner sharing into the playback set.
	IncludePartners bool

	// AlbumIDs restricts the album pool. Empty means every album.
	AlbumIDs []string
	// NoAlbums excludes the album pool entirely (useful when playing only favourites or ratings).
	NoAlbums bool

	// Favorites includes favourited assets.
	Favorites bool
	// MinRating includes assets at or above this star rating. Zero disables the pool.
	MinRating int
	// Recent includes the N most recent assets. Zero disables the pool.
	Recent int
	// RecentByAdded measures recency by when Immich learned of an asset rather than by when it was
	// taken.
	RecentByAdded bool

	// IncludeVideos keeps videos in the set. The product is stills-first, so this defaults off.
	IncludeVideos bool
}

// Source is the library as the selection model sees it. Both the database and the HTTP API
// implement it; the selection model must never learn which one it is talking to.
type Source interface {
	// Users lists the accounts on the server, so a frame can be pointed at one or several.
	Users(ctx context.Context) ([]User, error)

	// ResolveViewers turns human-written references — an id, an email, or a display name — into
	// users, and fails on anything it cannot match. Configuration should name people the way a
	// person would.
	ResolveViewers(ctx context.Context, refs []string) ([]User, error)

	// Authenticate checks an account's own password, so the brain's console can be entered by the
	// people who already administer the library it reads.
	//
	// Deliberately not a user database of our own. A photo frame that grows its own accounts is a
	// second set of passwords to forget, a second place to revoke somebody from, and a second
	// thing to get wrong; the server whose photographs these are already knows who is allowed.
	//
	// Returns ErrBadCredentials for a wrong password, an unknown account, or an account that has
	// no password at all — one error, because distinguishing them tells whoever is guessing which
	// half of the guess was right. Returns ErrNotAdmin for a real account that is not an
	// administrator: that one is worth saying, because it is not a typo and no amount of retrying
	// will help.
	Authenticate(ctx context.Context, email, password string) (User, error)

	// Albums returns the albums visible to the given viewers, with the size and temporal spread
	// the sampler weights on. No viewers means every album on the server.
	Albums(ctx context.Context, viewers []string) ([]Album, error)

	// Pool assembles the playback set described by spec, with album attribution and pool
	// membership filled in.
	Pool(ctx context.Context, spec PoolSpec) ([]Asset, error)

	// Faces returns detected faces for the given assets, keyed by asset id. Passing no ids means
	// every asset that has faces.
	Faces(ctx context.Context, assetIDs []string) (map[string][]Face, error)

	// People lists everybody Immich's face clustering knows about, with how many of the given
	// assets contain them. Passing no ids counts across the whole library.
	People(ctx context.Context, assetIDs []string) ([]Person, error)

	// PersonThumbnail returns the path of the face crop Immich generated for a person.
	PersonThumbnail(ctx context.Context, personID string) (string, error)

	// RenditionInfo returns where a generated rendition lives, plus what shape it is supposed to
	// be. The shape is what makes the orientation defect detectable rather than a guess.
	//
	// The path is in Immich's own filesystem namespace (it stores absolute container paths), so a
	// caller has to map it onto wherever it mounted the same volume.
	//
	// Returns ErrNoRendition when Immich has not generated that rendition yet — a new upload whose
	// thumbnails are still queued is normal, not an error worth failing a slot over.
	RenditionInfo(ctx context.Context, assetID string, kind Rendition) (RenditionInfo, error)

	// SimilarTo returns assets that look like the given references, using the library's own
	// semantic embeddings: for each reference its nearest neighbours, keeping those closer than
	// maxDistance.
	//
	// This is the axis temporal clustering cannot see. Visual near-duplicates in a real library
	// are spread across years — the same view of the same place, photographed on five separate
	// trips — so nothing time-based will ever group them.
	SimilarTo(ctx context.Context, refIDs []string, perRef int, maxDistance float64) (map[string]bool, error)

	// Close releases whatever the transport holds open.
	Close()
}
