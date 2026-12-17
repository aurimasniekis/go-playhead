package app

import (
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
	conn.Client = client
	s.Spotify, s.SpotifyConn = client, conn
	h := &httpapi.Spotify{Svc: conn}
	s.registrars = append(s.registrars, h.Register)
	s.browser = append(s.browser, h.MountBrowserRoutes)
	a.RegisterJob(Job{Name: "spotify.prune", Interval: time.Hour, RunAtStart: true, Run: conn.PruneStates})
	return nil
}
