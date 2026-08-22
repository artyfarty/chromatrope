package pg

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Immich's schema is internal and unversioned, and it was reshaped substantially between v2 and
// v3 (plural table names became singular, faces moved, and album assets stopped being inlined).
// Reading it directly means a library upgrade can pull the ground out from under us — silently,
// because the symptom of the v2->v3 change was "no assets found" rather than an error.
//
// So the brain refuses to start on a schema it does not recognise, and says exactly what moved.
// requiredSchema is the whole of that contract: if it is not listed here, the queries must not
// depend on it.
var requiredSchema = map[string][]string{
	"asset": {
		"id", "type", "localDateTime", "createdAt", "width", "height",
		"isFavorite", "originalPath", "deletedAt", "visibility", "isOffline", "thumbhash",
	},
	"album":       {"id", "albumName", "deletedAt"},
	"album_asset": {"albumId", "assetId"},
	"asset_exif": {
		"assetId", "orientation", "rating", "city", "country", "dateTimeOriginal",
	},
	"asset_face": {
		"assetId", "boundingBoxX1", "boundingBoxY1", "boundingBoxX2", "boundingBoxY2",
		"imageWidth", "imageHeight", "isVisible", "deletedAt", "personId",
	},
	"person":       {"id", "name", "thumbnailPath", "isHidden"},
	"smart_search": {"assetId", "embedding"},
	// Accounts. Not only for pointing the frame at somebody's library — this is also who may
	// administer the brain, since the server whose photographs these are already knows.
	//
	// `password` is deliberately absent from this list. A missing column here stops the brain from
	// starting at all, and a photo frame that will not play because a login feature cannot check a
	// password would be the tail wagging the dog; that one is reported at the point somebody tries
	// to sign in, where it is a sentence rather than a mystery.
	"user": {"id", "name", "email", "isAdmin", "deletedAt"},
}

// SchemaMismatch reports every difference between what the brain needs and what the database has.
type SchemaMismatch struct {
	MissingTables  []string
	MissingColumns []string // "table.column"
	ServerVersion  string
}

func (m *SchemaMismatch) Error() string {
	var b strings.Builder
	b.WriteString("immich schema does not match what the brain expects")
	if len(m.MissingTables) > 0 {
		fmt.Fprintf(&b, "; missing tables: %s", strings.Join(m.MissingTables, ", "))
	}
	if len(m.MissingColumns) > 0 {
		fmt.Fprintf(&b, "; missing columns: %s", strings.Join(m.MissingColumns, ", "))
	}
	b.WriteString(" (this usually means Immich was upgraded — see docs/immich-integration.md)")
	return b.String()
}

// CheckSchema verifies the database still looks like the one the queries were written against.
//
// It returns a *SchemaMismatch on disagreement so callers can distinguish "Immich moved" — where
// the right response is to fall back to the HTTP API transport and shout — from an ordinary
// connection failure.
func CheckSchema(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `
		SELECT table_name, column_name
		FROM information_schema.columns
		WHERE table_schema = 'public'`)
	if err != nil {
		return fmt.Errorf("read schema: %w", err)
	}
	defer rows.Close()

	have := map[string]map[string]bool{}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return fmt.Errorf("scan schema row: %w", err)
		}
		if have[table] == nil {
			have[table] = map[string]bool{}
		}
		have[table][column] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read schema: %w", err)
	}

	mismatch := &SchemaMismatch{}
	for table, columns := range requiredSchema {
		cols, ok := have[table]
		if !ok {
			mismatch.MissingTables = append(mismatch.MissingTables, table)
			continue
		}
		for _, c := range columns {
			if !cols[c] {
				mismatch.MissingColumns = append(mismatch.MissingColumns, table+"."+c)
			}
		}
	}

	if len(mismatch.MissingTables) == 0 && len(mismatch.MissingColumns) == 0 {
		return nil
	}
	sort.Strings(mismatch.MissingTables)
	sort.Strings(mismatch.MissingColumns)
	return mismatch
}
