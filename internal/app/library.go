package app

import (
	"context"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/library"
)

// wireLibrary builds the library check, which publishes liked songs and
// playlist changes as events. It runs only while events are published.
func wireLibrary(a *App, s *Services) error {
	if a == nil {
		return nil
	}
	c := a.Cfg.Library
	sy := &library.Syncer{Deps: s.Deps, Client: s.Spotify, Log: a.Log,
		Opts: library.Options{Enabled: c.Enabled, Interval: c.Interval, Playlists: c.Playlists}}
	s.Library = sy
	if !sy.Active() {
		return nil
	}
	s.Player.Library = sy
	// A new connection takes the baseline at once instead of at the next interval.
	if prev := s.SpotifyConn.OnChange; prev != nil {
		s.SpotifyConn.OnChange = func() { prev(); sy.Kick() }
	} else {
		s.SpotifyConn.OnChange = sy.Kick
	}
	// One step makes at most one call on the background lane, which admits
	// one call per spotify.background_interval: the job runs at that pace.
	a.RegisterJob(Job{Name: "library.sync", Interval: a.Cfg.Spotify.BackgroundEvery + 100*time.Millisecond, RunAtStart: true,
		Run: func(ctx context.Context) error {
			if !s.SpotifyConn.Connected(ctx) {
				return nil // parked: a new connection kicks the syncer
			}
			_, err := sy.Step(ctx)
			return err
		}})
	return nil
}
