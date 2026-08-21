package immich

import "context"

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
	// Recent includes the N most recently added assets. Zero disables the pool.
	Recent int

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

	// Albums returns the albums visible to the given viewers, with the size and temporal spread
	// the sampler weights on. No viewers means every album on the server.
	Albums(ctx context.Context, viewers []string) ([]Album, error)

	// Pool assembles the playback set described by spec, with album attribution and pool
	// membership filled in.
	Pool(ctx context.Context, spec PoolSpec) ([]Asset, error)

	// Faces returns detected faces for the given assets, keyed by asset id. Passing no ids means
	// every asset that has faces.
	Faces(ctx context.Context, assetIDs []string) (map[string][]Face, error)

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
