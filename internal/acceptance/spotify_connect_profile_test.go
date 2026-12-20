package acceptance_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

// A refused profile read must not lose a connect that the token exchange
// completed: the account is saved and the profile filled in later.
func TestSpotifyConnectSurvivesRateLimitedProfile(t *testing.T) {
	e, fake := spotifyEnv(t)
	fake.FailNext("GET /me", spotifytest.Failure{Status: http.StatusTooManyRequests, RetryAfter: 30})
	admin := e.SignIn("admin", apptest.AdminPassword)
	if dest := connectSpotify(t, e, admin); dest != "/settings/spotify?connected=1" {
		t.Fatalf("connect redirected to %q", dest)
	}
	c := getConnection(t, admin)
	if c.Status != "connected" || c.SpotifyUserID != "" {
		t.Fatalf("after connect: %+v", c)
	}
	// The saved token works for the next call.
	var enc string
	_ = e.App.DB.R.QueryRow(`SELECT refresh_token_enc FROM spotify_account`).Scan(&enc)
	if enc == "" {
		t.Fatal("the refresh token was not saved")
	}
	// While Spotify's hold lasts the job calls nothing and changes nothing.
	if err := e.App.RunJob(context.Background(), "spotify.profile"); err != nil {
		t.Fatal(err)
	}
	if c := getConnection(t, admin); c.SpotifyUserID != "" {
		t.Fatalf("profile filled in during the hold: %+v", c)
	}
	// Once the hold ends the job fills the profile in.
	e.Clock.Advance(time.Minute)
	if err := e.App.RunJob(context.Background(), "spotify.profile"); err != nil {
		t.Fatal(err)
	}
	c = getConnection(t, admin)
	if c.Status != "connected" || c.SpotifyUserID == "" || c.DisplayName == "" {
		t.Fatalf("profile not filled in: %+v", c)
	}
	calls := fake.Calls("GET /me")
	if err := e.App.RunJob(context.Background(), "spotify.profile"); err != nil {
		t.Fatal(err)
	}
	if fake.Calls("GET /me") != calls {
		t.Fatal("the profile was read again although it is known")
	}
}

// A real authorisation failure fails the connect and leaves the connection
// that worked before as it was.
func TestSpotifyFailedReconnectKeepsTheOldConnection(t *testing.T) {
	e, fake := spotifyEnv(t)
	admin := e.SignIn("admin", apptest.AdminPassword)
	connectSpotify(t, e, admin)
	before := getConnection(t, admin)
	var encBefore string
	_ = e.App.DB.R.QueryRow(`SELECT refresh_token_enc FROM spotify_account`).Scan(&encBefore)

	meCalls := fake.Calls("GET /me")
	fake.FailNext("GET /me", spotifytest.Failure{Status: http.StatusUnauthorized, Message: "Invalid access token"})
	if dest := connectSpotify(t, e, admin); dest == "/settings/spotify?connected=1" {
		t.Fatalf("a 401 on the profile read connected: %q", dest)
	}
	after := getConnection(t, admin)
	if after.Status != "connected" || after.SpotifyUserID != before.SpotifyUserID || after.DisplayName != before.DisplayName {
		t.Fatalf("connection changed: %+v -> %+v", before, after)
	}
	var enc string
	_ = e.App.DB.R.QueryRow(`SELECT refresh_token_enc FROM spotify_account`).Scan(&enc)
	if enc != encBefore {
		t.Fatal("the saved refresh token changed")
	}
	if fake.Calls("GET /me") != meCalls+1 {
		t.Fatalf("the 401 was retried through a refresh: %d calls", fake.Calls("GET /me")-meCalls)
	}
	// The old connection still works.
	if _, err := e.App.Svc.Spotify.Me(context.Background(), spotify.LaneInteractive); err != nil {
		t.Fatalf("old connection: %v", err)
	}
}

// With no account connected the background jobs do no work and call nothing.
func TestBackgroundJobsParkWhileDisconnected(t *testing.T) {
	e, fake := spotifyEnv(t)
	ctx := context.Background()
	for range 3 {
		for _, job := range []string{"metadata.enrich", "spotify.profile"} {
			if err := e.App.RunJob(ctx, job); err != nil {
				t.Fatalf("%s: %v", job, err)
			}
		}
		e.Clock.Advance(time.Minute)
	}
	if n := fake.Calls("GET /me") + fake.Calls("POST /api/token"); n != 0 {
		t.Fatalf("%d calls to Spotify while disconnected", n)
	}
}
