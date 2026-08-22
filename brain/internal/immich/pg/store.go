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
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"chromatrope/brain/internal/config"
	"chromatrope/brain/internal/immich"
)

// Store is a read-only view of an Immich database.
type Store struct {
	pool *pgxpool.Pool
}

var _ immich.Source = (*Store)(nil)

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

// params accumulates query arguments and hands back placeholders, which keeps dynamically
// assembled SQL readable and its numbering correct.
type params struct{ args []any }

func (p *params) add(v any) string {
	p.args = append(p.args, v)
	return "$" + strconv.Itoa(len(p.args))
}

// Users lists the accounts on the server.
func (s *Store) Users(ctx context.Context) ([]immich.User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, COALESCE(name, ''), email, "isAdmin"
		FROM "user"
		WHERE "deletedAt" IS NULL
		ORDER BY email`)
	if err != nil {
		return nil, fmt.Errorf("query users: %w", err)
	}
	defer rows.Close()

	var users []immich.User
	for rows.Next() {
		var u immich.User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Admin); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// Authenticate checks an account's own password against Immich's.
//
// Immich stores a bcrypt hash, so this is a read of one column and a comparison — the same
// read-only connection everything else uses, and nothing is written or kept. The hash leaves this
// function on the stack and nowhere else.
//
// OAuth-only accounts have no password at all and cannot sign in here. That is the honest answer:
// this is a password check, and there is nothing to check.
func (s *Store) Authenticate(ctx context.Context, email, password string) (immich.User, error) {
	var u immich.User
	var hash string
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, COALESCE(name, ''), email, "isAdmin", COALESCE(password, '')
		FROM "user"
		WHERE lower(email) = lower($1) AND "deletedAt" IS NULL`,
		strings.TrimSpace(email),
	).Scan(&u.ID, &u.Name, &u.Email, &u.Admin, &hash)

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Still pay for a comparison, so that "no such account" and "wrong password" take the same
		// time. Otherwise this endpoint answers a question nobody asked it: whether an address has
		// an account here.
		bcrypt.CompareHashAndPassword([]byte(decoyHash), []byte(password))
		return immich.User{}, immich.ErrBadCredentials
	case err != nil:
		return immich.User{}, fmt.Errorf("look up account: %w", err)
	}

	if hash == "" {
		bcrypt.CompareHashAndPassword([]byte(decoyHash), []byte(password))
		return immich.User{}, immich.ErrBadCredentials
	}
	if !strings.HasPrefix(hash, "$2") {
		// Immich has always hashed with bcrypt. If that ever changes this is where it will be
		// noticed, and saying so beats reporting a wrong password to somebody typing the right one.
		return immich.User{}, fmt.Errorf(
			"this Immich stores passwords in a format the brain cannot check (not bcrypt)")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return immich.User{}, immich.ErrBadCredentials
	}
	if !u.Admin {
		return immich.User{}, immich.ErrNotAdmin
	}
	return u, nil
}

// A valid bcrypt hash of something nobody will type, so that a failed lookup costs the same as a
// failed password.
const decoyHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"

// ResolveViewers matches configured references against the server's accounts.
//
// A reference may be an id, an email, or a display name, because configuration should name people
// the way a person would. An unmatched reference is an error rather than a silent omission: the
// symptom of quietly dropping one would be a frame that mysteriously never shows someone's photos.
func (s *Store) ResolveViewers(ctx context.Context, refs []string) ([]immich.User, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	users, err := s.Users(ctx)
	if err != nil {
		return nil, err
	}

	var (
		resolved []immich.User
		unknown  []string
	)
	for _, ref := range refs {
		want := strings.ToLower(strings.TrimSpace(ref))
		var match *immich.User
		for i := range users {
			u := users[i]
			if strings.ToLower(u.ID) == want ||
				strings.ToLower(u.Email) == want ||
				strings.ToLower(u.Name) == want {
				match = &users[i]
				break
			}
		}
		if match == nil {
			unknown = append(unknown, ref)
			continue
		}
		resolved = append(resolved, *match)
	}

	if len(unknown) > 0 {
		known := make([]string, 0, len(users))
		for _, u := range users {
			known = append(known, u.Email)
		}
		return nil, fmt.Errorf("unknown immich user(s) %s; the server knows: %s",
			strings.Join(unknown, ", "), strings.Join(known, ", "))
	}
	return resolved, nil
}

// owners expands a set of viewers into the set of accounts whose assets they may see: themselves,
// plus anyone who shares with them through Immich's partner feature.
func (s *Store) owners(ctx context.Context, viewers []string, includePartners bool) ([]string, error) {
	if len(viewers) == 0 {
		return nil, nil
	}
	owners := append([]string(nil), viewers...)
	if !includePartners {
		return owners, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT p."sharedById"::text
		FROM partner p
		WHERE p."sharedWithId" = ANY($1::uuid[]) AND p."inTimeline"`, viewers)
	if err != nil {
		return nil, fmt.Errorf("query partners: %w", err)
	}
	defer rows.Close()

	seen := map[string]bool{}
	for _, v := range owners {
		seen[v] = true
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan partner: %w", err)
		}
		if !seen[id] {
			seen[id] = true
			owners = append(owners, id)
		}
	}
	return owners, rows.Err()
}

// visibleAlbum renders the predicate for "this album is visible to the viewers".
//
// Album ownership in Immich v3 is not a column: it lives in album_user, where the owner is one row
// among the shares. Membership is therefore an EXISTS rather than a join — joining would multiply
// an album's rows once per matching viewer and silently inflate every count built on top of it.
func visibleAlbum(p *params, albumExpr string, viewers []string) string {
	if len(viewers) == 0 {
		return ""
	}
	return ` AND EXISTS (SELECT 1 FROM album_user au
	                      WHERE au."albumId" = ` + albumExpr + `
	                        AND au."userId" = ANY(` + p.add(viewers) + `::uuid[]))`
}

// Albums returns the albums visible to the given viewers, with the two numbers the
// spread-weighted sampler runs on: how many playable stills the album holds, and how many days
// separate its earliest and latest capture.
func (s *Store) Albums(ctx context.Context, viewers []string) ([]immich.Album, error) {
	p := &params{}
	sql := `
		SELECT al.id::text,
		       al."albumName",
		       count(*)::int,
		       COALESCE((max(a."localDateTime")::date - min(a."localDateTime")::date), 0)::int,
		       max(a."localDateTime"),
		       COALESCE(
		           NULLIF(al."albumThumbnailAssetId"::text, ''),
		           (array_agg(a.id::text ORDER BY a."localDateTime" DESC))[1]
		       )
		FROM album al
		JOIN album_asset aa ON aa."albumId" = al.id
		JOIN asset a ON a.id = aa."assetId"
		WHERE al."deletedAt" IS NULL AND ` + playable + ` AND a.type = 'IMAGE'` +
		visibleAlbum(p, `al.id`, viewers) + `
		GROUP BY al.id, al."albumName"
		-- Newest photo first, the order Immich itself presents albums in.
		ORDER BY max(a."localDateTime") DESC`

	rows, err := s.pool.Query(ctx, sql, p.args...)
	if err != nil {
		return nil, fmt.Errorf("query albums: %w", err)
	}
	defer rows.Close()

	var albums []immich.Album
	for rows.Next() {
		var al immich.Album
		if err := rows.Scan(&al.ID, &al.Name, &al.Assets, &al.SpreadDays,
			&al.LatestAt, &al.CoverAssetID); err != nil {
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
// attribution. Attribution has to be a join — it feeds both the on-screen source label and the
// sampler — and doing it once for the union costs one query regardless of how many pools are on.
func (s *Store) Pool(ctx context.Context, spec immich.PoolSpec) ([]immich.Asset, error) {
	owners, err := s.owners(ctx, spec.Viewers, spec.IncludePartners)
	if err != nil {
		return nil, err
	}

	typeFilter := ` AND a.type = 'IMAGE'`
	if spec.IncludeVideos {
		typeFilter = ``
	}
	ownedBy := func(p *params) string {
		if len(owners) == 0 {
			return ""
		}
		return ` AND a."ownerId" = ANY(` + p.add(owners) + `::uuid[])`
	}

	pools := map[string][]immich.Pool{}
	add := func(id string, pool immich.Pool) {
		for _, got := range pools[id] {
			if got == pool {
				return
			}
		}
		pools[id] = append(pools[id], pool)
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
		// Album membership, not ownership: an album shared with a viewer is theirs to see even
		// though every asset in it belongs to someone else.
		p := &params{}
		sql := `SELECT DISTINCT a.id::text
		        FROM asset a
		        JOIN album_asset aa ON aa."assetId" = a.id
		        WHERE ` + playable + typeFilter
		if len(spec.AlbumIDs) > 0 {
			sql += ` AND aa."albumId" = ANY(` + p.add(spec.AlbumIDs) + `::uuid[])`
		}
		sql += visibleAlbum(p, `aa."albumId"`, spec.Viewers)
		if err := collect(immich.PoolAlbum, sql, p.args...); err != nil {
			return nil, err
		}
	}

	if spec.Favorites {
		p := &params{}
		sql := `SELECT a.id::text FROM asset a
		        WHERE ` + playable + typeFilter + ` AND a."isFavorite"` + ownedBy(p)
		if err := collect(immich.PoolFavorite, sql, p.args...); err != nil {
			return nil, err
		}
	}

	if spec.MinRating > 0 {
		p := &params{}
		sql := `SELECT a.id::text FROM asset a
		        JOIN asset_exif e ON e."assetId" = a.id
		        WHERE ` + playable + typeFilter +
			` AND e.rating >= ` + p.add(spec.MinRating) + ownedBy(p)
		if err := collect(immich.PoolRated, sql, p.args...); err != nil {
			return nil, err
		}
	}

	if spec.Recent > 0 {
		p := &params{}
		// Capture date by default. On a bulk-imported library every asset shares an import date, so
		// ordering by it returns a slice of import order rather than anything anybody would call
		// recent — which is how a photograph from 2016 turns up in "the 200 newest".
		order := `a."localDateTime"`
		if spec.RecentByAdded {
			order = `a."createdAt"`
		}
		sql := `SELECT a.id::text FROM asset a
		        WHERE ` + playable + typeFilter + ownedBy(p) + `
		        ORDER BY ` + order + ` DESC
		        LIMIT ` + p.add(spec.Recent)
		if err := collect(immich.PoolRecent, sql, p.args...); err != nil {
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

	assets, err := s.hydrate(ctx, ids, spec.Viewers, spec.AlbumIDs)
	if err != nil {
		return nil, err
	}
	for i := range assets {
		assets[i].Pools = pools[assets[i].ID]
	}
	return assets, nil
}

// hydrate fetches full rows, EXIF and album attribution for a set of asset ids.
//
// Attribution is restricted twice over: to albums the viewers can see, so a source label can never
// name an album that is not theirs; and to the albums actually chosen, so choosing 65 albums does
// not produce a hundred sources because some of those photos also live in albums nobody picked.
func (s *Store) hydrate(ctx context.Context, ids, viewers, albumIDs []string) ([]immich.Asset, error) {
	p := &params{}
	idParam := p.add(ids)

	chosenAlbums := ""
	if len(albumIDs) > 0 {
		chosenAlbums = ` AND aa."albumId" = ANY(` + p.add(albumIDs) + `::uuid[])`
	}
	sql := `
		SELECT a.id::text,
		       a.type,
		       a."localDateTime",
		       a."createdAt",
		       COALESCE(a.width, 0),
		       COALESCE(a.height, 0),
		       a."isFavorite",
		       a.thumbhash,
		       COALESCE(a."duplicateId"::text, ''),
		       COALESCE(e."fileSizeInByte", 0),
		       (e.make IS NOT NULL OR e.model IS NOT NULL),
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
		-- The visibility predicate rides on the LEFT JOIN rather than the WHERE clause: in WHERE
		-- it would drop assets that have no viewer-visible album instead of leaving them
		-- unattributed, which is how a favourite outside any album would vanish from the pool.
		LEFT JOIN album_asset aa ON aa."assetId" = a.id` + chosenAlbums +
		visibleAlbum(p, `aa."albumId"`, viewers) + `
		WHERE a.id = ANY(` + idParam + `::uuid[])
		GROUP BY a.id, e."assetId"`

	rows, err := s.pool.Query(ctx, sql, p.args...)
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
			&a.DuplicateID, &a.FileSize, &a.HasCameraMetadata,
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

// RenditionInfo returns where Immich put a generated rendition of an asset, and the shape that
// rendition is supposed to display as.
//
// Paths are stored as absolute paths inside Immich's own container (`/data/thumbs/...`), so the
// caller maps them onto wherever it mounted the same volume. Following the pointer the database
// gives us is not an extra coupling to Immich's internals — guessing the directory layout would be.
func (s *Store) RenditionInfo(ctx context.Context, assetID string, kind immich.Rendition) (immich.RenditionInfo, error) {
	var info immich.RenditionInfo
	err := s.pool.QueryRow(ctx, `
		SELECT f.path,
		       COALESCE(a.width, 0), COALESCE(a.height, 0),
		       COALESCE(e.orientation, '')
		FROM asset_file f
		JOIN asset a ON a.id = f."assetId"
		LEFT JOIN asset_exif e ON e."assetId" = f."assetId"
		WHERE f."assetId" = $1::uuid AND f.type = $2
		LIMIT 1`, assetID, string(kind)).
		Scan(&info.Path, &info.Width, &info.Height, &info.Orientation)
	switch {
	case err == pgx.ErrNoRows:
		return immich.RenditionInfo{}, immich.ErrNoRendition
	case err != nil:
		return immich.RenditionInfo{}, fmt.Errorf("look up %s rendition: %w", kind, err)
	}
	return info, nil
}

// SimilarTo finds assets that look like the given references.
//
// One indexed nearest-neighbour query per reference, rather than one range query over the whole
// table: vchord's index answers "nearest to this" quickly but has nothing to offer a "everything
// within distance X" scan, which would fall back to reading every embedding in the library.
//
// Cost on the reference library is a few milliseconds per reference once warm, so a batch of slots
// pays this once rather than per candidate.
func (s *Store) SimilarTo(ctx context.Context, refIDs []string, perRef int, maxDistance float64) (map[string]bool, error) {
	similar := map[string]bool{}
	if len(refIDs) == 0 || perRef <= 0 || maxDistance <= 0 {
		return similar, nil
	}

	for _, ref := range refIDs {
		// The probe vector must reach the planner as a scalar subquery, not as a joined CTE.
		// Written as a join, the ORDER BY expression references another relation's column, the
		// vector index becomes unusable, and the query degrades to a sequential scan plus sort over
		// every embedding in the library — measured at ~1 s per reference against 7 ms with the
		// index. Both plans return identical rows, so this is invisible until someone profiles it.
		// The row limit is interpolated rather than bound. As a parameter it is invisible to the
		// planner when it builds a generic plan, which then cannot tell that only a handful of rows
		// are wanted and falls back to scanning and sorting the whole table. perRef is an int the
		// brain controls, so there is nothing to inject.
		rows, err := s.pool.Query(ctx, fmt.Sprintf(`
			SELECT s."assetId"::text,
			       (s.embedding <=> (SELECT embedding FROM smart_search WHERE "assetId" = $1::uuid))::float8
			FROM smart_search s
			ORDER BY s.embedding <=> (SELECT embedding FROM smart_search WHERE "assetId" = $1::uuid)
			LIMIT %d`, perRef), ref)
		if err != nil {
			return nil, fmt.Errorf("query similar assets: %w", err)
		}

		for rows.Next() {
			var (
				id       string
				distance float64
			)
			if err := rows.Scan(&id, &distance); err != nil {
				rows.Close()
				return nil, fmt.Errorf("scan similar asset: %w", err)
			}
			if distance <= maxDistance {
				similar[id] = true
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("query similar assets: %w", err)
		}
	}
	return similar, nil
}

// Faces returns detected faces keyed by asset id. Passing no ids returns faces for every asset
// that has them — which is one query for the whole library, rather than the API's one request per
// portrait.
func (s *Store) Faces(ctx context.Context, assetIDs []string) (map[string][]immich.Face, error) {
	p := &params{}
	sql := `
		SELECT f."assetId"::text,
		       f."boundingBoxX1", f."boundingBoxY1", f."boundingBoxX2", f."boundingBoxY2",
		       f."imageWidth", f."imageHeight",
		       COALESCE(f."personId"::text, ''), COALESCE(p.name, '')
		FROM asset_face f
		LEFT JOIN person p ON p.id = f."personId"
		WHERE f."deletedAt" IS NULL AND f."isVisible"`
	if len(assetIDs) > 0 {
		sql += ` AND f."assetId" = ANY(` + p.add(assetIDs) + `::uuid[])`
	}

	rows, err := s.pool.Query(ctx, sql, p.args...)
	if err != nil {
		return nil, fmt.Errorf("query faces: %w", err)
	}
	defer rows.Close()

	faces := map[string][]immich.Face{}
	for rows.Next() {
		var f immich.Face
		if err := rows.Scan(
			&f.AssetID, &f.X1, &f.Y1, &f.X2, &f.Y2, &f.FrameW, &f.FrameH,
			&f.PersonID, &f.PersonName,
		); err != nil {
			return nil, fmt.Errorf("scan face: %w", err)
		}
		faces[f.AssetID] = append(faces[f.AssetID], f)
	}
	return faces, rows.Err()
}

// People lists everybody the face clustering knows, with how many of the given assets contain them.
//
// Counted over the pool rather than the whole library on purpose: the number that matters for
// balancing the draw is "how often would this person come up on the wall", and somebody who fills an
// album nobody has selected does not come up at all.
func (s *Store) People(ctx context.Context, assetIDs []string) ([]immich.Person, error) {
	p := &params{}
	sql := `
		SELECT pe.id::text, COALESCE(pe.name, ''), COALESCE(pe."thumbnailPath", ''),
		       pe."isHidden", count(DISTINCT f."assetId")
		FROM person pe
		JOIN asset_face f ON f."personId" = pe.id
		WHERE f."deletedAt" IS NULL AND f."isVisible"`
	if len(assetIDs) > 0 {
		sql += ` AND f."assetId" = ANY(` + p.add(assetIDs) + `::uuid[])`
	}
	sql += `
		GROUP BY pe.id, pe.name, pe."thumbnailPath", pe."isHidden"
		ORDER BY count(DISTINCT f."assetId") DESC`

	rows, err := s.pool.Query(ctx, sql, p.args...)
	if err != nil {
		return nil, fmt.Errorf("query people: %w", err)
	}
	defer rows.Close()

	people := []immich.Person{}
	for rows.Next() {
		var person immich.Person
		if err := rows.Scan(&person.ID, &person.Name, &person.Thumbnail,
			&person.Hidden, &person.Assets); err != nil {
			return nil, fmt.Errorf("scan person: %w", err)
		}
		people = append(people, person)
	}
	return people, rows.Err()
}

// PersonThumbnail returns where Immich put the face crop it generated for somebody.
func (s *Store) PersonThumbnail(ctx context.Context, personID string) (string, error) {
	var path string
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE("thumbnailPath", '') FROM person WHERE id = $1::uuid`, personID).Scan(&path)
	switch {
	case err == pgx.ErrNoRows:
		return "", immich.ErrNoRendition
	case err != nil:
		return "", fmt.Errorf("look up person thumbnail: %w", err)
	case path == "":
		return "", immich.ErrNoRendition
	}
	return path, nil
}
