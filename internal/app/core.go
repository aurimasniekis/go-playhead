package app

import (
	"context"
	"net/http"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/changes"
	"github.com/aurimasniekis/go-playhead/internal/httpapi"
)

// changeRetention is how long the change feed keeps rows for resuming streams.
const changeRetention = 7 * 24 * time.Hour

// wireCore builds the change stream shared by every slice.
func wireCore(a *App, s *Services) error {
	if a == nil {
		return nil
	}
	d := s.Deps
	watch := &httpapi.Watch{DB: a.DB, Hub: d.Changes, Active: a.Auth.SessionActive}
	s.browser = append(s.browser, watch.MountBrowserRoutes)
	a.onShutdown = append(a.onShutdown, d.Changes.Close)
	a.RegisterJob(Job{Name: "changes.prune", Interval: 6 * time.Hour, RunAtStart: true, Run: func(ctx context.Context) error {
		return changes.Prune(ctx, a.DB.W, a.Clock.Now().Add(-changeRetention))
	}})
	return nil
}

// bodyLimit returns the request body limit for r (path relative to the API prefix).
func (s *Services) bodyLimit(r *http.Request, def int64) int64 {
	if n, ok := s.bodyLimits[r.Method+" "+r.URL.Path[min(len(api.Prefix), len(r.URL.Path)):]]; ok && n > def {
		return n
	}
	return def
}
