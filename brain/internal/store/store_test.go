package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestHistoryWindowIsSharedAcrossDevices(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Now()

	// Two frames in one house. The whole point of persistent history is that they do not show the
	// same photo minutes apart.
	must(t, s.Record(ctx, "living-room", "asset-1", "Album A", now.Add(-time.Minute)))
	must(t, s.Record(ctx, "kitchen", "asset-2", "Album B", now.Add(-2*time.Hour)))
	must(t, s.Record(ctx, "living-room", "asset-3", "Album A", now.Add(-72*time.Hour)))

	shown, err := s.ShownSince(ctx, now.Add(-3*time.Hour))
	if err != nil {
		t.Fatalf("shown since: %v", err)
	}
	if !shown["asset-1"] || !shown["asset-2"] {
		t.Errorf("expected both recent assets regardless of device, got %v", shown)
	}
	if shown["asset-3"] {
		t.Error("expected an asset outside the window to be forgotten")
	}
}

func TestLastShownIsNewestFirst(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Now()

	must(t, s.Record(ctx, "tv", "oldest", "A", now.Add(-3*time.Minute)))
	must(t, s.Record(ctx, "tv", "middle", "A", now.Add(-2*time.Minute)))
	must(t, s.Record(ctx, "tv", "newest", "A", now.Add(-time.Minute)))

	// Diversity scoring compares candidates against what was *just* shown, so the order matters:
	// reversed, the reference set would drift into the past and stop reflecting the screen.
	ids, err := s.LastShown(ctx, 2)
	if err != nil {
		t.Fatalf("last shown: %v", err)
	}
	if len(ids) != 2 || ids[0] != "newest" || ids[1] != "middle" {
		t.Fatalf("expected the two newest, newest first, got %v", ids)
	}
}

func TestStatsAndPrune(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Now()

	must(t, s.Record(ctx, "tv", "a", "A", now.Add(-48*time.Hour)))
	must(t, s.Record(ctx, "tv", "a", "A", now)) // same asset twice: two plays, one asset
	must(t, s.Record(ctx, "phone", "b", "B", now))

	st, err := s.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if st.Records != 3 || st.Assets != 2 || st.Devices != 2 {
		t.Errorf("expected 3 plays of 2 assets on 2 devices, got %+v", st)
	}

	n, err := s.Prune(ctx, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if n != 1 {
		t.Errorf("expected to prune the one ancient row, pruned %d", n)
	}
}

func TestEmptyHistoryIsNotAnError(t *testing.T) {
	ctx := context.Background()
	s := open(t)

	// A fresh install must plan slots happily, so every read has to cope with no rows at all.
	if shown, err := s.ShownSince(ctx, time.Now().Add(-time.Hour)); err != nil || len(shown) != 0 {
		t.Fatalf("expected an empty history, got %v (%v)", shown, err)
	}
	if ids, err := s.LastShown(ctx, 10); err != nil || len(ids) != 0 {
		t.Fatalf("expected no references, got %v (%v)", ids, err)
	}
	st, err := s.Stats(ctx)
	if err != nil {
		t.Fatalf("stats on empty history: %v", err)
	}
	if st.Records != 0 || !st.Latest.IsZero() {
		t.Errorf("expected zeroed stats, got %+v", st)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
