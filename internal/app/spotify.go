package app

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/httpapi"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifyconn"
)

// wireSpotify builds the Spotify client and the account connection.
func wireSpotify(a *App, s *Services) error {
	if a == nil {
		s.registrars = append(s.registrars, (&httpapi.Spotify{}).Register)
		return nil
	}
	box, err := a.SecretBox()
	if err != nil {
		return err
	}
	c := a.Cfg.Spotify
	redirect, _ := url.JoinPath(a.Cfg.HTTP.PublicURL, api.Prefix, "spotify/callback")
	conn := &spotifyconn.Service{Deps: s.Deps, Box: box, Log: a.Log}
	client := spotify.New(spotify.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, AccountsBaseURL: c.AccountsBaseURL,
		APIBaseURL: c.APIBaseURL, RedirectURL: redirect, BackgroundEvery: c.BackgroundEvery}, conn, a.Clock.Now, a.SpotifyHTTP)
	client.Log = a.Log
	client.OnCall = func(lane, outcome string) { a.Metrics.SpotifyCalls.WithLabelValues(lane, outcome).Inc() }
	// Holds Spotify asked for outlive a restart: the next process does not
	// call Spotify on a held lane before the hold ends.
	kept, err := conn.Holds(context.Background())
	if err != nil {
		return fmt.Errorf("read the Spotify rate-limit holds: %w", err)
	}
	for lane, h := range kept {
		client.Restore(lane, h)
	}
	client.OnHold = func(ctx context.Context, lane spotify.Lane, h spotify.Hold) {
		if err := conn.SaveHold(ctx, lane, h); err != nil {
			a.Log.WarnContext(ctx, "spotify.hold_save_failed", "lane", lane.String(), "err", err.Error())
		}
	}
	lanes := make([]string, len(spotify.Lanes))
	for i, l := range spotify.Lanes {
		lanes[i] = l.String()
	}
	a.Metrics.SetSpotifyHolds(lanes, func(name string) time.Time {
		for _, l := range spotify.Lanes {
			if l.String() == name {
				return client.GateUntil(l)
			}
		}
		return time.Time{}
	})
	conn.Client = client
	s.Spotify, s.SpotifyConn = client, conn
	h := &httpapi.Spotify{Svc: conn}
	s.registrars = append(s.registrars, h.Register)
	s.browser = append(s.browser, h.MountBrowserRoutes)
	// A connection saved while Spotify refused the profile read gets its
	// profile later; with nothing to fill in, a run is one database read.
	a.RegisterJob(Job{Name: "spotify.profile", Interval: time.Minute, RunAtStart: true, Run: conn.FillProfile})
	a.RegisterJob(Job{Name: "spotify.prune", Interval: time.Hour, RunAtStart: true, Run: conn.PruneStates})
	return nil
}
