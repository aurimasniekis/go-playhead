package acceptance_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

// spotifyEnv starts PlayHead against a fake Spotify.
func spotifyEnv(t *testing.T, opts ...apptest.Option) (*apptest.Env, *spotifytest.Fake) {
	t.Helper()
	fake, srv := spotifytest.Start(t)
	opts = append([]apptest.Option{apptest.WithConfig(func(c *config.Config) {
		c.Spotify.ClientID, c.Spotify.ClientSecret = spotifytest.ClientID, spotifytest.ClientSecret
		c.Spotify.AccountsBaseURL, c.Spotify.APIBaseURL = srv.URL, srv.URL+"/v1"
		c.Tracker.Enabled = false
	})}, opts...)
	return apptest.Start(t, opts...), fake
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// connectSpotify walks the browser through connect -> Spotify consent ->
// callback and returns the final redirect target.
func connectSpotify(t *testing.T, e *apptest.Env, c *apptest.Client) string {
	t.Helper()
	resp := c.Raw(http.MethodGet, "/spotify/connect", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("connect: %d", resp.StatusCode)
	}
	consent := resp.Header.Get("Location")
	resp, err := noRedirect.Get(consent)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	back, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(back.Path, "/api/v1/spotify/callback") {
		t.Fatalf("consent redirect %q: %v", resp.Header.Get("Location"), err)
	}
	resp = c.Raw(http.MethodGet, "/spotify/callback?"+back.RawQuery, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("callback: %d", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

type connection struct {
	Status        string     `json:"status"`
	SpotifyUserID string     `json:"spotify_user_id"`
	DisplayName   string     `json:"display_name"`
	Scopes        []string   `json:"scopes"`
	MissingScopes []string   `json:"missing_scopes"`
	ConnectedBy   string     `json:"connected_by"`
	ExpiresAt     *time.Time `json:"expires_at"`
	LastError     string     `json:"last_error"`
	RedirectURI   string     `json:"redirect_uri"`
}

func getConnection(t *testing.T, c *apptest.Client) connection {
	t.Helper()
	var out connection
	c.MustDo(http.MethodGet, "/spotify", nil, 200, &out)
	return out
}

func TestSpotifyConnectStoresSealedTokenAndReportsStatus(t *testing.T) {
	e, fake := spotifyEnv(t)
	before := getConnection(t, e.Admin)
	if before.Status != "disconnected" || !strings.HasSuffix(before.RedirectURI, "/api/v1/spotify/callback") {
		t.Fatalf("before %+v", before)
	}
	if dest := connectSpotify(t, e, e.Admin); dest != "/settings/spotify?connected=1" {
		t.Fatalf("callback redirect %q", dest)
	}
	got := getConnection(t, e.Admin)
	wantExpiry := e.Clock.Now().AddDate(0, 0, 180)
	if got.Status != "connected" || got.SpotifyUserID != "fakeuser" || got.DisplayName != "Fake Listener" || got.ConnectedBy != "admin" ||
		len(got.MissingScopes) != 0 || got.ExpiresAt == nil || !got.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("connected %+v (want expiry %s)", got, wantExpiry)
	}
	var enc string
	if err := e.App.DB.R.QueryRow(`SELECT refresh_token_enc FROM spotify_account`).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if enc == "" || strings.Contains(enc, fake.RefreshToken()) {
		t.Fatalf("refresh token stored unsealed: %q", enc)
	}
	// The saved authorisation works for API calls.
	if _, err := e.App.Svc.Spotify.Me(context.Background(), spotify.LaneInteractive); err != nil {
		t.Fatal(err)
	}
	if !slicesHas(e.AuditActions(), "spotify.connect:success") {
		t.Fatalf("audit %v", e.AuditActions())
	}

	// Disconnect forgets the token.
	e.Admin.MustDo(http.MethodDelete, "/spotify", nil, 204, nil)
	if c := getConnection(t, e.Admin); c.Status != "disconnected" || len(c.Scopes) != 0 {
		t.Fatalf("after disconnect %+v", c)
	}
	if _, err := e.App.Svc.Spotify.Me(context.Background(), spotify.LaneInteractive); !errors.Is(err, spotify.ErrNotConnected) {
		t.Fatalf("call after disconnect: %v", err)
	}
	if r := e.Admin.Do(http.MethodDelete, "/spotify", nil); r.Status != 409 {
		t.Fatalf("second disconnect: %d %s", r.Status, r.Body)
	}
}

func slicesHas(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestSpotifyConnectIsForAdminBrowserSessions(t *testing.T) {
	e, _ := spotifyEnv(t)
	for name, c := range map[string]*apptest.Client{
		"member":     e.NewMember("bob"),
		"root token": e.WithToken(e.CreateToken("root", true)),
	} {
		resp := c.Raw(http.MethodGet, "/spotify/connect", nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s connect: %d", name, resp.StatusCode)
		}
	}
	resp := e.NewBrowser().Raw(http.MethodGet, "/spotify/connect", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous connect: %d", resp.StatusCode)
	}
	if r := e.WithToken(e.CreateToken("reader", false, auth.PermSettingsRead)).Do(http.MethodDelete, "/spotify", nil); r.Status != 403 {
		t.Errorf("read token disconnect: %d", r.Status)
	}
}

func TestSpotifyCallbackRejectsForeignExpiredAndDeniedStates(t *testing.T) {
	e, fake := spotifyEnv(t)
	start := func(c *apptest.Client) url.Values {
		t.Helper()
		resp := c.Raw(http.MethodGet, "/spotify/connect", nil)
		resp.Body.Close()
		resp, err := noRedirect.Get(resp.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		back, _ := url.Parse(resp.Header.Get("Location"))
		return back.Query()
	}
	finish := func(c *apptest.Client, q url.Values) string {
		t.Helper()
		resp := c.Raw(http.MethodGet, "/spotify/callback?"+q.Encode(), nil)
		resp.Body.Close()
		return resp.Header.Get("Location")
	}
	other := e.SignIn("admin", apptest.AdminPassword)

	t.Run("another session", func(t *testing.T) {
		q := start(e.Admin)
		if dest := finish(other, q); dest != "/settings/spotify?error=state" {
			t.Fatalf("got %q", dest)
		}
		// The state was single use: the right session cannot replay it.
		if dest := finish(e.Admin, q); dest != "/settings/spotify?error=state" {
			t.Fatalf("replay got %q", dest)
		}
	})
	t.Run("expired", func(t *testing.T) {
		q := start(e.Admin)
		e.Clock.Advance(11 * time.Minute)
		c := e.SignIn("admin", apptest.AdminPassword) // the old session may have idled out; the state stays bound to it
		if dest := finish(c, q); dest != "/settings/spotify?error=state" && dest != "/settings/spotify?error=sign_in" {
			t.Fatalf("got %q", dest)
		}
	})
	t.Run("denied", func(t *testing.T) {
		fake.Lock()
		fake.DenyConsent = true
		fake.Unlock()
		c := e.SignIn("admin", apptest.AdminPassword)
		if dest := finish(c, start(c)); dest != "/settings/spotify?error=denied" {
			t.Fatalf("got %q", dest)
		}
	})
	t.Run("signed out", func(t *testing.T) {
		if dest := finish(e.NewBrowser(), url.Values{"state": {"x"}, "code": {"y"}}); dest != "/settings/spotify?error=sign_in" {
			t.Fatalf("got %q", dest)
		}
	})
	if c := getConnection(t, e.SignIn("admin", apptest.AdminPassword)); c.Status != "disconnected" {
		t.Fatalf("a failed flow connected the account: %+v", c)
	}
}

func TestSpotifyRefreshRotationAndRevocation(t *testing.T) {
	e, fake := spotifyEnv(t)
	connectSpotify(t, e, e.Admin)
	ctx := context.Background()
	client := e.App.Svc.Spotify
	fake.Lock()
	fake.RotateRefresh = true
	fake.Unlock()

	// After the access token expires, the refresh rotates the refresh token
	// and the new one is what the next refresh uses.
	for i := range 3 {
		e.Clock.Advance(61 * time.Minute)
		fake.ExpireAccess()
		if _, err := client.Me(ctx, spotify.LaneInteractive); err != nil {
			t.Fatalf("refresh %d: %v", i, err)
		}
	}
	if n := fake.Calls("POST /api/token"); n != 4 { // one exchange, three refreshes
		t.Fatalf("token calls %d", n)
	}

	// An access token revoked early is refreshed once, transparently.
	fake.ExpireAccess()
	if _, err := client.Me(ctx, spotify.LaneInteractive); err != nil {
		t.Fatalf("early expiry: %v", err)
	}

	// A refused refresh token parks the connection until someone reconnects.
	fake.Revoke()
	e.Clock.Advance(61 * time.Minute)
	if _, err := client.Me(ctx, spotify.LaneInteractive); !errors.Is(err, spotify.ErrReauthRequired) {
		t.Fatalf("revoked: %v", err)
	}
	calls := fake.Calls("POST /api/token")
	if _, err := client.Me(ctx, spotify.LaneInteractive); !errors.Is(err, spotify.ErrReauthRequired) {
		t.Fatalf("revoked, second call: %v", err)
	}
	if fake.Calls("POST /api/token") != calls {
		t.Fatal("PlayHead kept retrying a refused refresh token")
	}
	admin := e.SignIn("admin", apptest.AdminPassword)
	if c := getConnection(t, admin); c.Status != "reauth_required" || c.LastError == "" {
		t.Fatalf("status %+v", c)
	}
	var enc string
	_ = e.App.DB.R.QueryRow(`SELECT refresh_token_enc FROM spotify_account`).Scan(&enc)
	if enc != "" {
		t.Fatal("the refused token is still stored")
	}
	// Connecting again recovers.
	if dest := connectSpotify(t, e, admin); dest != "/settings/spotify?connected=1" {
		t.Fatalf("reconnect %q", dest)
	}
	if _, err := client.Me(ctx, spotify.LaneInteractive); err != nil {
		t.Fatalf("after reconnect: %v", err)
	}
}

func TestSpotifyRateLimitGate(t *testing.T) {
	e, fake := spotifyEnv(t)
	connectSpotify(t, e, e.Admin)
	ctx := context.Background()
	client := e.App.Svc.Spotify
	fake.FailNext("GET /me", spotifytest.Failure{Status: 429, Message: "slow down", RetryAfter: 30})
	_, err := client.Me(ctx, spotify.LaneInteractive)
	var se *spotify.Error
	if !errors.As(err, &se) || se.Status != 429 || se.RetryAfter != 30*time.Second {
		t.Fatalf("first: %v", err)
	}
	calls := fake.Calls("GET /me")
	// While the interactive gate is closed nothing reaches Spotify on the
	// interactive and background lanes; the poller keeps tracking.
	if _, err := client.Me(ctx, spotify.LaneInteractive); !spotify.IsStatus(err, 429) {
		t.Fatalf("interactive during gate: %v", err)
	}
	if _, err := client.Me(ctx, spotify.LaneBackground); !errors.Is(err, spotify.ErrBusy) {
		t.Fatalf("background during gate: %v", err)
	}
	if fake.Calls("GET /me") != calls {
		t.Fatal("calls were sent while rate limited")
	}
	if _, err := client.Me(ctx, spotify.LanePoller); err != nil {
		t.Fatalf("poller during an interactive gate: %v", err)
	}
	e.Clock.Advance(31 * time.Second)
	if _, err := client.Me(ctx, spotify.LaneInteractive); err != nil {
		t.Fatalf("after the gate: %v", err)
	}
	// Background calls are spaced and yield to interactive ones.
	if _, err := client.Me(ctx, spotify.LaneInteractive); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Me(ctx, spotify.LaneBackground); !errors.Is(err, spotify.ErrBusy) {
		t.Fatalf("background right after interactive: %v", err)
	}
	e.Clock.Advance(3 * time.Second)
	if _, err := client.Me(ctx, spotify.LaneBackground); err != nil {
		t.Fatalf("background later: %v", err)
	}
	if _, err := client.Me(ctx, spotify.LaneBackground); !errors.Is(err, spotify.ErrBusy) {
		t.Fatalf("background spacing: %v", err)
	}
}

func TestSpotifyNotConfigured(t *testing.T) {
	e := apptest.Start(t)
	if c := getConnection(t, e.Admin); c.Status != "not_configured" {
		t.Fatalf("status %+v", c)
	}
	resp := e.Admin.Raw(http.MethodGet, "/spotify/connect", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("connect without an app: %d", resp.StatusCode)
	}
}
