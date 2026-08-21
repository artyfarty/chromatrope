package immich

import "context"

// PoolSpec describes which assets should form the playback set. It is deliberately declarative:
// both transports must be able to satisfy it, and the config UI edits exactly these fields.
type PoolSpec struct {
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
	// Albums returns every album with the size and temporal spread the sampler weights on.
	Albums(ctx context.Context) ([]Album, error)

	// Pool assembles the playback set described by spec, with album attribution and pool
	// membership filled in.
	Pool(ctx context.Context, spec PoolSpec) ([]Asset, error)

	// Faces returns detected faces for the given assets, keyed by asset id. Passing no ids means
	// every asset that has faces.
	Faces(ctx context.Context, assetIDs []string) (map[string][]Face, error)

	// Close releases whatever the transport holds open.
	Close()
}
