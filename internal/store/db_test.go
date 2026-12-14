package store

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/aurimasniekis/go-playhead/migrations"
)

func TestOpenAppliesMigrationsAndPragmas(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Options{Path: filepath.Join(t.TempDir(), "playhead.db"), Migrations: migrations.Main()})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v, err := db.SchemaVersion(ctx); err != nil || v == 0 {
		t.Fatalf("schema version %d %v", v, err)
	}
	var mode string
	if err := db.W.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode %q %v", mode, err)
	}
	var fk int
	if err := db.W.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys %d %v", fk, err)
	}
	if _, err := db.R.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES ('a','b',0)`); err == nil {
		t.Fatal("reader accepted a write")
	}
}

func TestMigratorRefusesUnknownAndOutOfOrder(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "x.db")
	one := &fstest.MapFile{Data: []byte(`CREATE TABLE one(a INTEGER) STRICT;`)}
	three := &fstest.MapFile{Data: []byte(`CREATE TABLE three(a INTEGER) STRICT;`)}
	v3 := fstest.MapFS{"10000000000000001_one_up.sql": one, "10000000000000003_three_up.sql": three}
	db, err := Open(ctx, Options{Path: path, Migrations: v3, BackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := Open(ctx, Options{Path: path, Migrations: fstest.MapFS{"10000000000000001_one_up.sql": one}}); err == nil {
		t.Fatal("expected refusal: database newer than binary")
	}
	withGap := fstest.MapFS{"10000000000000001_one_up.sql": one, "10000000000000002_two_up.sql": {Data: []byte(`CREATE TABLE two(a INTEGER) STRICT;`)}, "10000000000000003_three_up.sql": three}
	if _, err := Open(ctx, Options{Path: path, Migrations: withGap}); err == nil {
		t.Fatal("expected refusal: out-of-order migration")
	}
	v4 := fstest.MapFS{"10000000000000001_one_up.sql": one, "10000000000000003_three_up.sql": three,
		"10000000000000004_four_up.sql": {Data: []byte(`CREATE TABLE four(a INTEGER) STRICT;`)}}
	db, err = Open(ctx, Options{Path: path, Migrations: v4, BackupBeforeMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := os.Stat(path + ".pre-10000000000000004.bak"); err != nil {
		t.Fatalf("pre-migration backup missing: %v", err)
	}
}

func TestFailedMigrationRollsBack(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "x.db")
	bad := fstest.MapFS{
		"10000000000000001_one_up.sql": {Data: []byte(`CREATE TABLE one(a INTEGER) STRICT;`)},
		"10000000000000002_bad_up.sql": {Data: []byte(`CREATE TABLE two(a INTEGER) STRICT; INSERT INTO nope VALUES (1);`)},
	}
	if _, err := Open(ctx, Options{Path: path, Migrations: bad}); err == nil {
		t.Fatal("expected failure")
	}
	db, err := Open(ctx, Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.R.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name='two'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("partial migration applied: %d %v", n, err)
	}
}

func TestBackfillPlayDurationsMigration(t *testing.T) {
	ctx := context.Background()
	const name = "20261214000000000_backfill_play_durations_up.sql"
	all := migrations.Main()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(all, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= name {
			continue
		}
		data, err := fs.ReadFile(all, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		before[e.Name()] = &fstest.MapFile{Data: data}
	}
	path := filepath.Join(t.TempDir(), "playhead.db")
	db, err := Open(ctx, Options{Path: path, Migrations: before})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(db *DB, q string, args ...any) {
		t.Helper()
		if _, err := db.W.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, tr := range []struct {
		id  string
		dur int64
	}{{"known", 200000}, {"unknown", 0}} {
		exec(db, `INSERT INTO tracks(id, spotify_uri, name, duration_ms, created_at, updated_at) VALUES (?, ?, ?, ?, 0, 0)`, tr.id, "spotify:track:"+tr.id, tr.id, tr.dur)
	}
	for _, p := range []struct {
		id, track string
		dur       int64
	}{{"p0", "known", 0}, {"p1", "known", 180000}, {"p2", "unknown", 0}} {
		exec(db, `INSERT INTO plays(id, track_id, started_at, ended_at, last_seen_at, duration_ms, source, sources, created_at, updated_at) VALUES (?, ?, 0, 0, 0, ?, 'import', 1, 0, 0)`, p.id, p.track, p.dur)
	}
	db.Close()
	durations := func() string {
		db, err := Open(ctx, Options{Path: path, Migrations: all})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		rows, err := db.R.QueryContext(ctx, `SELECT id || '=' || duration_ms FROM plays ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out string
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			out += s + " "
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// A play with no length gets its track's; the others keep theirs.
	want := "p0=200000 p1=180000 p2=0 "
	if got := durations(); got != want {
		t.Fatalf("after the migration: %q, want %q", got, want)
	}
	if got := durations(); got != want {
		t.Fatalf("after reopening: %q", got)
	}
	up, err := fs.ReadFile(all, name)
	if err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, Options{Path: path, Migrations: all})
	if err != nil {
		t.Fatal(err)
	}
	exec(db, string(up))
	db.Close()
	if got := durations(); got != want {
		t.Fatalf("after running it again: %q", got)
	}
}
