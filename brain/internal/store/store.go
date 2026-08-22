// Package store is the brain's own state: what has been shown, when, and on which device.
//
// It is deliberately separate from Immich's database, which the brain only ever reads. Playback
// history is ours, and it is shared across every frame in the house — two screens in one home
// should not show the same photo minutes apart.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver: no cgo, so the brain stays a static binary
)

func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create state directory %s: %w", dir, err)
	}
	return nil
}

// Store holds playback history.
type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS shown (
	asset_id TEXT    NOT NULL,
	device   TEXT    NOT NULL,
	bucket   TEXT    NOT NULL,
	shown_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS shown_at_idx    ON shown(shown_at);
CREATE INDEX IF NOT EXISTS shown_asset_idx ON shown(asset_id, shown_at);

CREATE TABLE IF NOT EXISTS setting (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`

// Settings the admin UI edits live here rather than in the YAML file.
//
// The split is deliberate: the config file carries what an operator sets up once — credentials,
// hosts, paths — while these are the knobs someone turns while watching a screen. Writing tuning
// changes back into YAML would mean rewriting a hand-maintained file, comments and all, every time
// a slider moves.
// Settings are keyed so that what to show and how to show it stay separate blobs — the same seam
// that runs between the brain and the screen.
const (
	KeySelection = "selection"
	KeyFrame     = "frame"
	// KeyHASS holds the Home Assistant instance the entity widgets read from. It is a credential and
	// so belongs with the operator's config file by the usual rule — but the person choosing which
	// thermostat appears in which corner is the same person who has to point the brain at Home
	// Assistant, and sending them to a shell on the NAS to paste a token is a worse answer than
	// keeping it beside the widgets it powers. The file still works, and still wins on a fresh
	// install; this overrides it once somebody has typed one in.
	KeyHASS = "hass"
)

// SaveSettings stores a settings blob as JSON.
func (s *Store) SaveSettings(ctx context.Context, key string, raw []byte) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO setting (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, string(raw))
	if err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return nil
}

// LoadSettings returns a stored blob, or nil when it has never been saved.
func (s *Store) LoadSettings(ctx context.Context, key string) ([]byte, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM setting WHERE key = ?`, key).Scan(&value)
	switch {
	case err == sql.ErrNoRows:
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("load settings: %w", err)
	}
	return []byte(value), nil
}

// Open prepares the state database, creating it if necessary.
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := ensureDir(dir); err != nil {
			return nil, err
		}
	}

	// WAL keeps a long-running slideshow's writes from blocking the admin UI's reads.
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open state database: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("prepare state database: %w", err)
	}
	return &Store{db: db}, nil
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

// Record notes that an asset was actually displayed.
//
// The client reports what it showed rather than the brain assuming its plan was followed: a slot
// can be skipped by a viewer pressing next, and history that records intent instead of reality
// drifts away from what anyone actually saw.
func (s *Store) Record(ctx context.Context, device, assetID, bucket string, when time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO shown (asset_id, device, bucket, shown_at) VALUES (?, ?, ?, ?)`,
		assetID, device, bucket, when.Unix())
	if err != nil {
		return fmt.Errorf("record shown asset: %w", err)
	}
	return nil
}

// ShownSince returns every asset displayed since the given time, on any device.
func (s *Store) ShownSince(ctx context.Context, since time.Time) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT asset_id FROM shown WHERE shown_at >= ?`, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("query recent history: %w", err)
	}
	defer rows.Close()

	shown := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan history row: %w", err)
		}
		shown[id] = true
	}
	return shown, rows.Err()
}

// LastShown returns the most recently displayed assets, newest first. These are the reference
// points visual-diversity scoring compares candidates against.
func (s *Store) LastShown(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT asset_id FROM shown ORDER BY shown_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query last shown: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan history row: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Stats summarises what the history holds, for the admin UI.
type Stats struct {
	Records  int
	Assets   int
	Devices  int
	Earliest time.Time
	Latest   time.Time
}

// Stats reports a summary of recorded playback.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var (
		st               Stats
		earliest, latest sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT count(*), count(DISTINCT asset_id), count(DISTINCT device),
		       min(shown_at), max(shown_at)
		FROM shown`).Scan(&st.Records, &st.Assets, &st.Devices, &earliest, &latest)
	if err != nil {
		return Stats{}, fmt.Errorf("history stats: %w", err)
	}
	if earliest.Valid {
		st.Earliest = time.Unix(earliest.Int64, 0)
	}
	if latest.Valid {
		st.Latest = time.Unix(latest.Int64, 0)
	}
	return st, nil
}

// Prune drops history older than the given cutoff. Nothing depends on ancient rows, and an
// unbounded table on a device that runs for years is a slow leak.
func (s *Store) Prune(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM shown WHERE shown_at < ?`, before.Unix())
	if err != nil {
		return 0, fmt.Errorf("prune history: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
