package app

import (
	"context"
	"net/http"
	"path/filepath"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/catalog"
	"github.com/aurimasniekis/go-playhead/internal/httpapi"
	"github.com/aurimasniekis/go-playhead/internal/importer"
	"github.com/aurimasniekis/go-playhead/internal/player"
	"github.com/aurimasniekis/go-playhead/internal/plays"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/stats"
	"github.com/aurimasniekis/go-playhead/internal/tracker"
)

// wireTracker builds the poller that records plays, and the history.
func wireTracker(a *App, s *Services) error {
	if a == nil {
		s.registrars = append(s.registrars, (&httpapi.Playback{}).Register, (&httpapi.Control{}).Register, (&httpapi.Stats{}).Register, (&httpapi.Imports{}).Register)
		return nil
	}
	c := a.Cfg.Tracker
	st := &tracker.Store{Deps: s.Deps, MinPlay: c.MinPlay}
	p := &tracker.Poller{Store: st, Player: s.Spotify, Clock: a.Clock, Log: a.Log,
		Opts: tracker.Options{Enabled: c.Enabled, PlayingEvery: c.PlayingInterval, PausedEvery: c.PausedInterval, IdleEvery: c.IdleInterval,
			PauseGrace: c.PauseGrace, RecordPrivate: c.RecordPrivate},
		OnPoll: func(outcome string) { a.Metrics.TrackerPolls.WithLabelValues(outcome).Inc() }}
	s.Tracker = &tracker.Service{Store: st, Poller: p, HoldUntil: s.Spotify.GateUntil}
	s.Plays = &plays.Service{Deps: s.Deps, MinPlay: c.MinPlay, MinListenedPercent: a.Cfg.Stats.MinListenedPercent}
	s.SpotifyConn.OnChange = p.Nudge
	s.Player = &player.Service{Deps: s.Deps, Client: s.Spotify, Nudge: p.Nudge, Hold: p.Hold, Log: a.Log}
	h := &httpapi.Playback{Tracker: s.Tracker, Plays: s.Plays}
	s.Stats = &stats.Service{Deps: s.Deps, MinPlay: c.MinPlay, MinListenedPercent: a.Cfg.Stats.MinListenedPercent}
	s.registrars = append(s.registrars, h.Register, (&httpapi.Control{Svc: s.Player}).Register, (&httpapi.Stats{Svc: s.Stats}).Register)
	a.runners = append(a.runners, p.Run)

	rec := &tracker.Reconciler{Store: st, Client: s.Spotify}
	s.Reconciler = rec
	a.RegisterJob(Job{Name: "tracker.reconcile", Interval: c.ReconcileInterval, RunAtStart: true, Run: func(ctx context.Context) error {
		if !c.Enabled {
			return nil
		}
		_, err := rec.Run(ctx)
		return err
	}})
	sc := a.Cfg.Spotify
	enr := &catalog.Enricher{Deps: s.Deps, Log: a.Log, Every: sc.EnrichEvery, PerHour: sc.EnrichPerHour,
		OnBacklog: func(n int) { a.Metrics.EnrichBacklog.Set(float64(n)) },
		Get: func(ctx context.Context, path string, out any) (bool, error) {
			return s.Spotify.Do(ctx, spotify.LaneBackground, http.MethodGet, path, nil, nil, out)
		}}
	// The enricher looks one row up per spotify.enrich_interval (and at most
	// spotify.enrich_per_hour an hour), on the background lane: the job runs
	// at that pace.
	a.RegisterJob(Job{Name: "metadata.enrich", Interval: max(sc.EnrichEvery, sc.BackgroundEvery) + 100*time.Millisecond, Run: func(ctx context.Context) error {
		if !s.SpotifyConn.Connected(ctx) {
			return nil // parked until a connection exists
		}
		_, err := enr.Run(ctx)
		return err
	}})

	s.Imports = &importer.Service{Deps: s.Deps, Dir: filepath.Join(filepath.Dir(a.Cfg.Database.Path), "imports"),
		MaxBytes: a.Cfg.Import.MaxUploadBytes, RecordPrivate: c.RecordPrivate, Log: a.Log}
	ih := &httpapi.Imports{Svc: s.Imports}
	s.registrars = append(s.registrars, ih.Register)
	s.browser = append(s.browser, ih.MountBrowserRoutes)
	if s.bodyLimits == nil {
		s.bodyLimits = map[string]int64{}
	}
	s.bodyLimits[http.MethodPost+" "+httpapi.ImportUploadPath] = a.Cfg.Import.MaxUploadBytes + 1
	a.runners = append(a.runners, s.Imports.Run)
	a.RegisterJob(Job{Name: "tracker.prune", Interval: 6 * time.Hour, RunAtStart: true, Run: func(ctx context.Context) error {
		return st.PruneObservations(ctx, c.ObservationRetention)
	}})
	return nil
}
