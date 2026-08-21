// Package pg reads a photo library straight out of Immich's PostgreSQL.
//
// This is the only package in the brain that knows Immich's table and column names. Everything it
// returns is in the brain's own domain types, so the HTTP API transport can be swapped in without
// the selection model noticing (see docs/immich-integration.md).
//
// It never writes. The role it connects as cannot write either — that belt-and-braces is
// deliberate.
package pg

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/immich"
)

// Store is a read-only view of an Immich database.
type Store struct {
	pool *pgxpool.Pool
}

// playable is the filter that decides whether an asset can appear on screen at all: not deleted,
// not archived or hidden (Immich's "timeline" visibility), and actually present.
const playable = `a."deletedAt" IS NULL AND a.visibility = 'timeline' AND a."isOffline" = false`

// Open connects, verifies the schema, and returns a ready store.
func Open(ctx context.Context, cfg config.DB) (*Store, error) {
	pool, err := pgxpool.New(ctx, cfg.DSN())
	if err != nil {
		return nil, fmt.Errorf("connect to immich database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping immich database: %w", err)
	}
	if err := CheckSchema(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool}, nil
}

// Close releases the connection pool.
func (s *Store) Close() { s.pool.Close() }

// Albums returns every album with the two numbers the spread-weighted sampler runs on: how many
// playable stills it holds, and how many days separate its earliest and latest capture.
func (s *Store) Albums(ctx context.Context) ([]immich.Album, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT al.id::text,
		       al."albumName",
		       count(*)::int,
		       COALESCE((max(a."localDateTime")::date - min(a."localDateTime")::date), 0)::int
		FROM album al
		JOIN album_asset aa ON aa."albumId" = al.id
		JOIN asset a ON a.id = aa."assetId"
		WHERE al."deletedAt" IS NULL AND `+playable+` AND a.type = 'IMAGE'
		GROUP BY al.id, al."albumName"
		ORDER BY count(*) DESC`)
	if err != nil {
		return nil, fmt.Errorf("query albums: %w", err)
	}
	defer rows.Close()

	var albums []immich.Album
	for rows.Next() {
		var al immich.Album
		if err := rows.Scan(&al.ID, &al.Name, &al.Assets, &al.SpreadDays); err != nil {
			return nil, fmt.Errorf("scan album: %w", err)
		}
		albums = append(albums, al)
	}
	return albums, rows.Err()
}

// Pool assembles the playback set.
//
// It runs in two steps on purpose: cheap per-pool queries collect candidate ids and record why
// each asset qualified, then a single hydrate query fetches the rows with EXIF and album
// attribution. Attribution has to be a join rather than a per-asset lookup — it feeds both the
// on-screen source label and the sampler — and doing it once for the union costs one query
// regardless of how many pools are enabled.
func (s *Store) Pool(ctx context.Context, spec immich.PoolSpec) ([]immich.Asset, error) {
	typeFilter := ` AND a.type = 'IMAGE'`
	if spec.IncludeVideos {
		typeFilter = ``
	}

	pools := map[string][]immich.Pool{}
	add := func(id string, p immich.Pool) {
		for _, got := range pools[id] {
			if got == p {
				return
			}
		}
		pools[id] = append(pools[id], p)
	}

	collect := func(pool immich.Pool, sql string, args ...any) error {
		rows, err := s.pool.Query(ctx, sql, args...)
		if err != nil {
			return fmt.Errorf("query %s pool: %w", pool, err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return fmt.Errorf("scan %s pool: %w", pool, err)
			}
			add(id, pool)
		}
		return rows.Err()
	}

	if !spec.NoAlbums {
		sql := `SELECT DISTINCT a.id::text
		        FROM asset a
		        JOIN album_asset aa ON aa."assetId" = a.id
		        WHERE ` + playable + typeFilter
		var args []any
		if len(spec.AlbumIDs) > 0 {
			sql += ` AND aa."albumId" = ANY($1::uuid[])`
			args = append(args, spec.AlbumIDs)
		}
		if err := collect(immich.PoolAlbum, sql, args...); err != nil {
			return nil, err
		}
	}

	if spec.Favorites {
		sql := `SELECT a.id::text FROM asset a
		        WHERE ` + playable + typeFilter + ` AND a."isFavorite"`
		if err := collect(immich.PoolFavorite, sql); err != nil {
			return nil, err
		}
	}

	if spec.MinRating > 0 {
		sql := `SELECT a.id::text FROM asset a
		        JOIN asset_exif e ON e."assetId" = a.id
		        WHERE ` + playable + typeFilter + ` AND e.rating >= $1`
		if err := collect(immich.PoolRated, sql, spec.MinRating); err != nil {
			return nil, err
		}
	}

	if spec.Recent > 0 {
		sql := `SELECT a.id::text FROM asset a
		        WHERE ` + playable + typeFilter + `
		        ORDER BY a."createdAt" DESC
		        LIMIT $1`
		if err := collect(immich.PoolRecent, sql, spec.Recent); err != nil {
			return nil, err
		}
	}

	if len(pools) == 0 {
		return nil, nil
	}

	ids := make([]string, 0, len(pools))
	for id := range pools {
		ids = append(ids, id)
	}

	assets, err := s.hydrate(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range assets {
		assets[i].Pools = pools[assets[i].ID]
	}
	return assets, nil
}

// hydrate fetches full rows, EXIF and album attribution for a set of asset ids.
func (s *Store) hydrate(ctx context.Context, ids []string) ([]immich.Asset, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id::text,
		       a.type,
		       a."localDateTime",
		       a."createdAt",
		       COALESCE(a.width, 0),
		       COALESCE(a.height, 0),
		       a."isFavorite",
		       a.thumbhash,
		       COALESCE(e.orientation, ''),
		       COALESCE(e.rating, 0),
		       COALESCE(e.city, ''),
		       COALESCE(e.country, ''),
		       COALESCE(
		           array_agg(aa."albumId"::text) FILTER (WHERE aa."albumId" IS NOT NULL),
		           '{}'
		       )
		FROM asset a
		LEFT JOIN asset_exif e ON e."assetId" = a.id
		LEFT JOIN album_asset aa ON aa."assetId" = a.id
		WHERE a.id = ANY($1::uuid[])
		GROUP BY a.id, e."assetId"`, ids)
	if err != nil {
		return nil, fmt.Errorf("hydrate assets: %w", err)
	}
	defer rows.Close()

	assets := make([]immich.Asset, 0, len(ids))
	for rows.Next() {
		var (
			a       immich.Asset
			kind    string
			taken   time.Time
			added   time.Time
			albumID []string
		)
		if err := rows.Scan(
			&a.ID, &kind, &taken, &added,
			&a.Width, &a.Height, &a.Favorite, &a.ThumbHash,
			&a.Orientation, &a.Rating, &a.City, &a.Country,
			&albumID,
		); err != nil {
			return nil, fmt.Errorf("scan asset: %w", err)
		}
		a.Type = immich.MediaType(kind)
		a.TakenAt = taken
		a.AddedAt = added
		a.AlbumIDs = albumID
		assets = append(assets, a)
	}
	return assets, rows.Err()
}

// Faces returns detected faces keyed by asset id. Passing no ids returns faces for every asset
// that has them — which is one query for the whole library, rather than the API's one request per
// portrait.
func (s *Store) Faces(ctx context.Context, assetIDs []string) (map[string][]immich.Face, error) {
	sql := `
		SELECT f."assetId"::text,
		       f."boundingBoxX1", f."boundingBoxY1", f."boundingBoxX2", f."boundingBoxY2",
		       f."imageWidth", f."imageHeight"
		FROM asset_face f
		WHERE f."deletedAt" IS NULL AND f."isVisible"`
	var args []any
	if len(assetIDs) > 0 {
		sql += ` AND f."assetId" = ANY($1::uuid[])`
		args = append(args, assetIDs)
	}

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query faces: %w", err)
	}
	defer rows.Close()

	faces := map[string][]immich.Face{}
	for rows.Next() {
		var f immich.Face
		if err := rows.Scan(
			&f.AssetID, &f.X1, &f.Y1, &f.X2, &f.Y2, &f.FrameW, &f.FrameH,
		); err != nil {
			return nil, fmt.Errorf("scan face: %w", err)
		}
		faces[f.AssetID] = append(faces[f.AssetID], f)
	}
	return faces, rows.Err()
}
