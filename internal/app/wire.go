package app

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/authapi"
	"github.com/aurimasniekis/go-playhead/internal/changes"
	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/events"
	"github.com/aurimasniekis/go-playhead/internal/importer"
	"github.com/aurimasniekis/go-playhead/internal/library"
	"github.com/aurimasniekis/go-playhead/internal/oauthsrv"
	"github.com/aurimasniekis/go-playhead/internal/player"
	"github.com/aurimasniekis/go-playhead/internal/plays"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifyconn"
	"github.com/aurimasniekis/go-playhead/internal/stats"
	"github.com/aurimasniekis/go-playhead/internal/tracker"
)

// Services holds feature handlers. Fields may be nil when only the OpenAPI
// document is being generated.
type Services struct {
	AuthAPI *authapi.Handlers
	Events  *events.Recorder
	Deps    domain.Deps
	Loc     *time.Location

	// Spotify is the Web API client; SpotifyConn owns the account connection.
	Spotify     *spotify.Client
	SpotifyConn *spotifyconn.Service
	// Tracker records plays; Plays reads the history.
	Tracker *tracker.Service
	Plays   *plays.Service
	// Player controls Spotify and reads the library.
	Player *player.Service
	Stats  *stats.Service
	// Reconciler backfills from Spotify's recently played list; Imports loads
	// history exports.
	Reconciler *tracker.Reconciler
	Imports    *importer.Service
	// Library publishes liked songs and playlist changes as events.
	Library *library.Syncer
	// OAuth is the authorization server MCP clients sign in through.
	OAuth *oauthsrv.Service

	// bodyLimits raise the request body limit for "METHOD /path" (relative
	// to the API prefix), e.g. uploads.
	bodyLimits map[string]int64
	// registrars are feature slices' operation registrations, in order.
	registrars []func(*api.API)
	// browser are feature slices' non-API routes (redirects, uploads, streams).
	browser []func(chi.Router)
}

// feature is one feature slice. Its wire function adds services and handlers
// to Services; with a nil App only handler shells are created (OpenAPI
// generation). needs names the slices whose services it uses while wiring;
// they must come earlier in features.
type feature struct {
	name  string
	needs []string
	wire  func(a *App, s *Services) error
}

// features lists the feature slices in wiring order. This list is the only
// place the order is decided (no init() registration): a slice may use the
// services of the slices before it.
var features = []feature{
	{name: "core", wire: wireCore},
	{name: "spotify", needs: []string{"core"}, wire: wireSpotify},
	{name: "tracker", needs: []string{"core", "spotify"}, wire: wireTracker},
	{name: "library", needs: []string{"core", "spotify", "tracker"}, wire: wireLibrary},
	{name: "oauth", needs: []string{"core"}, wire: wireOAuth},
}

// checkFeatureOrder reports a slice listed before one it needs, an unknown
// dependency or a duplicate name.
func checkFeatureOrder(fs []feature) error {
	seen := map[string]bool{}
	all := map[string]bool{}
	for _, f := range fs {
		all[f.name] = true
	}
	for _, f := range fs {
		if seen[f.name] {
			return fmt.Errorf("feature %q is listed twice", f.name)
		}
		for _, n := range f.needs {
			if !all[n] {
				return fmt.Errorf("feature %q needs unknown feature %q", f.name, n)
			}
			if !seen[n] {
				return fmt.Errorf("feature %q needs %q, which is wired after it", f.name, n)
			}
		}
		seen[f.name] = true
	}
	return nil
}

func emptyServices() *Services {
	s := &Services{AuthAPI: &authapi.Handlers{}}
	if err := checkFeatureOrder(features); err != nil {
		panic(err)
	}
	for _, f := range features {
		if err := f.wire(nil, s); err != nil {
			panic(err)
		}
	}
	return s
}

// RegisterOperations registers every API operation. It is shared by the
// running server and `playhead openapi`, so the published document always
// matches the served API.
func RegisterOperations(a *api.API, s *Services) {
	s.AuthAPI.Register(a)
	for _, r := range s.registrars {
		r(a)
	}
}

func (a *App) mountBrowserRoutes(r chi.Router) {
	a.Svc.AuthAPI.MountBrowserRoutes(r)
	for _, b := range a.Svc.browser {
		b(r)
	}
}

// wire builds services from configuration.
func (a *App) wire(o Options) error {
	c := a.Cfg
	ao := auth.Options{
		PublicURL: c.HTTP.PublicURL, SecureCookies: c.Auth.CookieSecure, PasswordMinBytes: c.Auth.PasswordMinBytes,
		PasswordLogin: c.Auth.PasswordLogin, RequireTOTP: c.Auth.RequireTOTP, IdleTimeout: c.Auth.SessionIdleTimeout,
		AbsoluteTimeout: c.Auth.SessionAbsoluteTimeout, ReauthWindow: c.Auth.ReauthWindow, RateLimit: c.Auth.SignInRateLimit,
		RateWindow: c.Auth.SignInRateWindow, BreakGlassUser: o.BreakGlassAdmin,
	}
	if c.Auth.OIDC.Enabled {
		redirect, _ := url.JoinPath(c.HTTP.PublicURL, api.Prefix, "auth/oidc/callback")
		ao.OIDC = &auth.OIDCOptions{Issuer: c.Auth.OIDC.Issuer, ClientID: c.Auth.OIDC.ClientID, ClientSecret: c.Auth.OIDC.ClientSecret,
			Scopes: c.Auth.OIDC.Scopes, RedirectURL: redirect, DisplayName: c.Auth.OIDC.DisplayName, AllowProvisioning: c.Auth.OIDC.AllowProvisioning}
	}
	a.Auth = auth.New(a.DB, a.Clock, ao, a.Log, a.Metrics)
	authapi.SetAuditDB(a.DB)
	loc, err := time.LoadLocation(c.Locale.Timezone)
	if err != nil {
		return err
	}
	rec := &events.Recorder{Enabled: c.Events.Pulse.Enabled, Source: c.Events.Pulse.Source}
	s := &Services{AuthAPI: &authapi.Handlers{Auth: a.Auth, Now: a.Clock.Now}, Events: rec, Loc: loc,
		Deps: domain.Deps{DB: a.DB, Clock: a.Clock, Events: rec, Changes: changes.NewHub(), Loc: loc}}
	a.Svc = s
	if err := checkFeatureOrder(features); err != nil {
		return err
	}
	for _, f := range features {
		if err := f.wire(a, s); err != nil {
			return fmt.Errorf("wire %s: %w", f.name, err)
		}
	}
	a.wireEvents(s)
	a.RegisterJob(Job{Name: "auth.purge", Interval: time.Hour, RunAtStart: true, Run: a.Auth.PurgeSessions})
	return nil
}

// OpenAPI returns the API document without opening a database.
func OpenAPI(version string) ([]byte, error) {
	return DescribeAPI(version).Huma.OpenAPI().YAML()
}

// DescribeAPI builds the operation registry without services (OpenAPI
// generation and the stdio MCP bridge).
func DescribeAPI(version string) *api.API {
	r := chi.NewRouter()
	a := api.New(r, version)
	RegisterOperations(a, emptyServices())
	return a
}

// wireEvents starts the outbox publisher when Pulse is enabled. A Pulse
// outage never blocks startup or requests: events wait in the outbox.
func (a *App) wireEvents(s *Services) {
	p := a.Cfg.Events.Pulse
	if !p.Enabled {
		return
	}
	conn := &events.Conn{Opts: events.PulseOptions{URL: p.URL, CredsFile: p.CredsFile, CAFile: p.CAFile, Source: p.Source}, Now: a.Clock.Now}
	a.onShutdown = append(a.onShutdown, conn.Close)
	var lastErr atomicError
	a.Publisher = &events.Publisher{DB: a.DB, Now: a.Clock.Now, MaxAttempts: p.MaxAttempts, Retention: p.Retention, Log: a.Log, Metrics: a.Metrics,
		Connect: func() (events.Sink, error) {
			if a.PulseSink != nil {
				return a.PulseSink, nil
			}
			c, err := conn.Client()
			if err != nil {
				return nil, err
			}
			return events.PulseSink{C: c}, nil
		}}
	a.RegisterJob(Job{Name: "events.publish", Interval: p.PollInterval, RunAtStart: true, Run: func(ctx context.Context) error {
		_, err := a.Publisher.Drain(ctx)
		lastErr.Store(err)
		conn.Report(err)
		return err
	}})
	a.AddReadiness(ReadinessCheck{Name: "pulse", Check: func(context.Context) error { return lastErr.Load() }})
}

type atomicError struct {
	mu  sync.Mutex
	err error
}

func (e *atomicError) Store(err error) { e.mu.Lock(); e.err = err; e.mu.Unlock() }
func (e *atomicError) Load() error     { e.mu.Lock(); defer e.mu.Unlock(); return e.err }
