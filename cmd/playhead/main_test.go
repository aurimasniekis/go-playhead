package main

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func runCLI(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return out.String(), errb.String(), code
}

// TestBootstrapAndTokenWithoutUI covers the first-token bootstrap path: create
// the first administrator and print a root token once, without the web UI.
func TestBootstrapAndTokenWithoutUI(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PLAYHEAD_DATABASE_PATH", filepath.Join(dir, "playhead.db"))
	t.Setenv("PLAYHEAD_ADMIN_PASSWORD", "bootstrap password 1")
	if out, errs, code := runCLI(t, "admin", "bootstrap", "--username", "owner"); code != 0 || !strings.Contains(out, "created administrator owner") {
		t.Fatalf("bootstrap: %d %s %s", code, out, errs)
	}
	if _, errs, code := runCLI(t, "admin", "bootstrap", "--username", "again"); code == 0 || !strings.Contains(errs, "users already exist") {
		t.Fatalf("second bootstrap allowed: %d %s", code, errs)
	}
	out, errs, code := runCLI(t, "admin", "token", "create", "--username", "owner", "--name", "terraform", "--root")
	if code != 0 || !strings.HasPrefix(out, "ph_") || !strings.Contains(errs, "shown only once") || strings.Contains(errs, strings.TrimSpace(out)) {
		t.Fatalf("token create: %d out=%q err=%q", code, out, errs)
	}
	if _, errs, code := runCLI(t, "admin", "token", "create", "--username", "owner", "--name", "x", "--grants", "nope.perm"); code == 0 {
		t.Fatalf("invalid grant accepted: %s", errs)
	}
}

func TestAdminSpotifyClearHold(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	db := filepath.Join(dir, "playhead.db")
	t.Setenv("PLAYHEAD_DATABASE_PATH", db)
	if out, errs, code := runCLI(t, "admin", "spotify", "clear-hold"); code != 0 || !strings.Contains(out, "cleared 0 ") {
		t.Fatalf("empty: %d %s %s", code, out, errs)
	}
	conn, err := sql.Open("sqlite", "file:"+db)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	until := time.Now().Add(time.Hour).UnixMilli()
	if _, err := conn.Exec(`INSERT INTO spotify_holds(lane, until_at, strikes, updated_at) VALUES ('poller', ?, 0, 1), ('background', ?, 2, 1)`, until, until); err != nil {
		t.Fatal(err)
	}
	if out, errs, code := runCLI(t, "admin", "spotify", "clear-hold"); code != 0 || !strings.Contains(out, "cleared 2 ") {
		t.Fatalf("clear: %d %s %s", code, out, errs)
	}
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM spotify_holds`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("holds left: %d %v", n, err)
	}
	if _, errs, code := runCLI(t, "admin", "spotify", "nope"); code == 0 {
		t.Fatalf("unknown subcommand accepted: %s", errs)
	}
}

func TestConfigCheckReportsAllProblems(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PLAYHEAD_LOG_LEVEL", "loud")
	t.Setenv("PLAYHEAD_HTTP_READ_TIMEOUT", "soon")
	_, errs, code := runCLI(t, "config", "check")
	if code != 78 || !strings.Contains(errs, "log.level") || !strings.Contains(errs, "PLAYHEAD_HTTP_READ_TIMEOUT") {
		t.Fatalf("%d %s", code, errs)
	}
}
