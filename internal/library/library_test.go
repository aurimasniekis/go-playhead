package library

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/store"
	"github.com/aurimasniekis/go-playhead/migrations"
)

func TestLibraryHoldBlocksCommitsUntilDone(t *testing.T) {
	s := &Syncer{}
	gen := s.gen(keyLiked)
	if err := s.check(keyLiked, gen); err != nil {
		t.Fatal(err)
	}
	done := s.hold(keyLiked, keyPlaylists)
	if err := s.check(keyLiked, s.gen(keyLiked)); !errors.Is(err, errBusy) {
		t.Fatalf("in flight: %v", err)
	}
	if err := s.check("playlist:other", s.gen("playlist:other")); err != nil {
		t.Fatalf("another key: %v", err)
	}
	done()
	done() // a second call changes nothing
	if s.busy[keyLiked] != 0 || s.busy[keyPlaylists] != 0 {
		t.Fatalf("busy %v", s.busy)
	}
	// A read that started before, or during, the change is read again.
	if err := s.check(keyLiked, gen); !errors.Is(err, errRestart) {
		t.Fatalf("read before: %v", err)
	}
	if err := s.check(keyLiked, s.gen(keyLiked)); err != nil {
		t.Fatalf("read after: %v", err)
	}
}

func TestLibraryHoldsNest(t *testing.T) {
	s := &Syncer{}
	a, b := s.hold(keyLiked), s.hold(keyLiked)
	a()
	if err := s.check(keyLiked, s.gen(keyLiked)); !errors.Is(err, errBusy) {
		t.Fatalf("one still in flight: %v", err)
	}
	b()
	if err := s.check(keyLiked, s.gen(keyLiked)); err != nil {
		t.Fatal(err)
	}
}

func TestLibraryLikedScanStoredTotal(t *testing.T) {
	for name, tc := range map[string]struct {
		l    likedScan
		want int
	}{
		"steady":  {likedScan{total: 7}, 7},
		"shifted": {likedScan{total: 7, shifted: true}, -1},
		"adopted": {likedScan{total: 7, adopted: true}, -1},
	} {
		if got := tc.l.storedTotal(); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

func TestLibraryBaselineStore(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "p.db"), Migrations: migrations.Main()})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tx, err := db.W.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck
	a := account{userID: "me", authorizedAt: 1}
	if err := resetBaseline(ctx, tx, now, a); err != nil {
		t.Fatal(err)
	}
	if err := setLikedReady(ctx, tx, now, 10); err != nil {
		t.Fatal(err)
	}
	if err := adjustLikedTotal(ctx, tx, 2); err != nil {
		t.Fatal(err)
	}
	st, err := loadState(ctx, tx)
	if err != nil || st.likedTotal != 12 || !st.likedReady {
		t.Fatalf("state %+v %v", st, err)
	}
	if err := setLikedReady(ctx, tx, now, -1); err != nil {
		t.Fatal(err)
	}
	if err := adjustLikedTotal(ctx, tx, 1); err != nil {
		t.Fatal(err)
	}
	if st, _ = loadState(ctx, tx); st.likedTotal != -1 {
		t.Fatalf("no total stays none: %d", st.likedTotal)
	}

	p := Playlist{ID: "p1", URI: "spotify:playlist:p1", Name: "P", OwnerID: "me"}
	if err := savePlaylist(ctx, tx, now, p); err != nil {
		t.Fatal(err)
	}
	it := Item{URI: "spotify:track:a", Kind: "track", Name: "A"}
	if err := replaceItems(ctx, tx, now, "p1", "s1", []string{it.URI}, map[string]int{it.URI: 2}, map[string]Item{it.URI: it}); err != nil {
		t.Fatal(err)
	}
	if err := addCopies(ctx, tx, "p1", it.URI, 1, it); err != nil {
		t.Fatal(err)
	}
	if n, err := itemTotal(ctx, tx, now, "p1"); err != nil || n != 3 {
		t.Fatalf("total %d %v", n, err)
	}
	r, err := removeItem(ctx, tx, "p1", it.URI)
	if err != nil || r == nil || r.copies != 3 {
		t.Fatalf("remove %+v %v", r, err)
	}
	if r, _ = removeItem(ctx, tx, "p1", it.URI); r != nil {
		t.Fatal("removed twice")
	}
	if err := replaceItems(ctx, tx, now, "p1", "s2", []string{it.URI}, map[string]int{it.URI: 1}, map[string]Item{it.URI: it}); err != nil {
		t.Fatal(err)
	}
	if row, _ := loadPlaylist(ctx, tx, "p1", "me"); row == nil || !row.itemsReady || row.snapshotID != "s2" {
		t.Fatalf("row %+v", row)
	}
	if err := clearItems(ctx, tx, "p1"); err != nil {
		t.Fatal(err)
	}
	row, _ := loadPlaylist(ctx, tx, "p1", "me")
	if items, _ := loadItems(ctx, tx, "p1"); row.itemsReady || row.snapshotID != "" || len(items) != 0 {
		t.Fatalf("cleared: %+v %v", row, items)
	}
	if err := setPlaylistsReady(ctx, tx, now); err != nil {
		t.Fatal(err)
	}
	if err := resetPlaylists(ctx, tx, now); err != nil {
		t.Fatal(err)
	}
	st, _ = loadState(ctx, tx)
	if rows, _, _ := loadPlaylists(ctx, tx, "me"); st.playlistsReady || len(rows) != 0 {
		t.Fatalf("reset: %+v %v", st, rows)
	}
}

func TestLibraryLikedScanUnconfirmed(t *testing.T) {
	order := []string{"a", "b", "c"}
	known := map[string]bool{"b": true}
	// A baseline read confirms everything it would write; a read for changes
	// only what is not in the baseline.
	for name, tc := range map[string]struct {
		ready bool
		want  []string
	}{
		"baseline": {false, []string{"a", "b", "c"}},
		"changes":  {true, []string{"a", "c"}},
	} {
		l := likedScan{ready: tc.ready, order: order, known: known}
		if got := l.unconfirmed(); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
