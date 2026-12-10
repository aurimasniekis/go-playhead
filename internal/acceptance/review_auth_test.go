package acceptance_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
)

// TestGuardRunsBeforeBodyParsing (AUTH-06): anonymous and unauthorised
// callers get 401/403 before the body is read or validated.
func TestGuardRunsBeforeBodyParsing(t *testing.T) {
	e := apptest.Start(t)
	anon := e.NewBrowser()
	if r := anon.Do(http.MethodPost, "/tokens", map[string]any{"name": strings.Repeat("x", 5000), "grants": "nope"}); r.Status != 401 {
		t.Fatalf("anonymous invalid body: %d %s", r.Status, r.Body)
	}
	reader := e.WithToken(e.CreateToken("reader", false, auth.PermPlaybackRead))
	if r := reader.Do(http.MethodPost, "/tokens", map[string]any{"grants": "nope"}); r.Status != 403 {
		t.Fatalf("unauthorised invalid body: %d %s", r.Status, r.Body)
	}
	if !slices.Contains(e.AuditActions(), "api.write:denied") {
		t.Fatalf("denied token write not audited: %v", e.AuditActions())
	}
}

// TestUpdateUserIsAtomic (AUTH-08): an invalid password leaves the user
// exactly as it was.
func TestUpdateUserIsAtomic(t *testing.T) {
	e := apptest.Start(t)
	e.NewMember("bob")
	var bobID string
	if err := e.App.DB.R.QueryRow(`SELECT id FROM users WHERE username = 'bob'`).Scan(&bobID); err != nil {
		t.Fatal(err)
	}
	var before, after struct {
		Role     string `json:"role"`
		Revision int64  `json:"revision"`
	}
	e.Admin.MustDo(http.MethodGet, "/users/"+bobID, nil, 200, &before)
	if r := e.Admin.Do(http.MethodPatch, "/users/"+bobID, map[string]any{"role": "admin", "password": "short"}, "If-Match", "*"); r.Status != 422 {
		t.Fatalf("short password: %d %s", r.Status, r.Body)
	}
	e.Admin.MustDo(http.MethodGet, "/users/"+bobID, nil, 200, &after)
	if after != before || after.Role != "member" {
		t.Fatalf("user changed by a failed update: %+v -> %+v", before, after)
	}
	e.Admin.MustDo(http.MethodPatch, "/users/"+bobID, map[string]any{"role": "admin", "password": "a long enough password"}, 200, &after,
		"If-Match", "*")
	if after.Role != "admin" || after.Revision != before.Revision+1 {
		t.Fatalf("update %+v", after)
	}
}

// TestAuditViaFilter (AUTH-12).
func TestAuditViaFilter(t *testing.T) {
	e := apptest.Start(t)
	for _, via := range []string{"http", "cli", "mcp"} {
		e.Admin.MustDo(http.MethodGet, "/audit?via="+via, nil, 200, nil)
	}
}

// TestWatchEndsWhenSessionRevoked (AUTH-11).
func TestWatchEndsWhenSessionRevoked(t *testing.T) {
	e := apptest.Start(t)
	c := e.SignIn("admin", apptest.AdminPassword)
	s := openWatch(t, c)
	if ev := s.next(); ev.Event != "ready" {
		t.Fatalf("first event %+v", ev)
	}
	c.MustDo(http.MethodPost, "/auth/sign-out", nil, 204, nil)
	select {
	case <-s.done:
	case <-time.After(6 * time.Second):
		t.Fatal("the stream outlived its session")
	}
}
