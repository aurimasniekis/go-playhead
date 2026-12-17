package httpapi

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"net/url"
	"sync"

	"github.com/go-chi/chi/v5"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/player"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifyconn"
)

// SpotifySettingsPath is the web page the connect flow returns to.
const SpotifySettingsPath = "/settings/spotify"

// Spotify exposes the Spotify connection.
type Spotify struct {
	Svc *spotifyconn.Service
}

type connectionOut struct {
	ETag string `header:"ETag"`
	Body *spotifyconn.Connection
}

// Register adds the connection operations.
func (h *Spotify) Register(a *api.API) {
	registerSpotifyErrors()
	tags := []string{"Spotify connection"}
	api.Register(a, api.Op{ID: "get-spotify-connection", Method: http.MethodGet, Path: "/spotify", Summary: "Show the Spotify connection",
		Description: "Whether a Spotify account is connected, which scopes it granted and when the authorisation expires. Tokens are never returned.",
		Tags:        tags, Permission: auth.PermSettingsRead, MCP: api.MCPNone},
		func(ctx context.Context, _ *struct{}) (*connectionOut, error) {
			c, err := h.Svc.Get(ctx)
			if err != nil {
				return nil, err
			}
			return &connectionOut{ETag: api.ETag(c.Revision), Body: c}, nil
		})
	api.Register(a, api.Op{ID: "disconnect-spotify", Method: http.MethodDelete, Path: "/spotify", Summary: "Disconnect the Spotify account",
		Description: "Forgets the saved authorisation and stops tracking. Recorded plays and statistics are kept.",
		Tags:        tags, Permission: auth.PermSettingsWrite, Status: http.StatusNoContent, Reauth: true, MCP: api.MCPNone},
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			return nil, h.Svc.Disconnect(ctx)
		})
}

// MountBrowserRoutes adds the OAuth redirects. They are browser navigations,
// so they are plain handlers and not API operations.
func (h *Spotify) MountBrowserRoutes(r chi.Router) {
	r.Get("/spotify/connect", h.connect)
	r.Get("/spotify/callback", h.callback)
}

func (h *Spotify) connect(w http.ResponseWriter, r *http.Request) {
	p, ok := guard(w, r, auth.PermSettingsWrite)
	if !ok {
		return
	}
	if p.Kind != auth.KindUser {
		api.WriteError(w, r, api.Forbidden("connecting Spotify needs a browser session; API tokens cannot do it"))
		return
	}
	dest, err := h.Svc.ConnectURL(r.Context())
	if err != nil {
		api.WriteError(w, r, api.FromError(err))
		return
	}
	// dest is the configured Spotify authorization endpoint, never request input.
	http.Redirect(w, r, dest, http.StatusFound) //nolint:gosec // G710: provider URL from configuration
}

func (h *Spotify) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := auth.FromContext(r.Context())
	if p.Kind == auth.KindUser && !p.Can(auth.PermSettingsWrite) {
		http.Redirect(w, r, SpotifySettingsPath+"?error=forbidden", http.StatusFound)
		return
	}
	if err := h.Svc.Callback(r.Context(), q.Get("state"), q.Get("code"), q.Get("error")); err != nil {
		code := "failed"
		var oe *spotifyconn.OAuthError
		if errors.As(err, &oe) {
			code = oe.Code
		}
		http.Redirect(w, r, SpotifySettingsPath+"?error="+url.QueryEscape(code), http.StatusFound)
		return
	}
	http.Redirect(w, r, SpotifySettingsPath+"?connected=1", http.StatusFound)
}

var spotifyErrorsOnce sync.Once

// registerSpotifyErrors maps Spotify failures to stable API error codes, the
// same for HTTP and MCP callers.
func registerSpotifyErrors() {
	spotifyErrorsOnce.Do(func() { api.RegisterErrorMapper(spotifyError) })
}

func spotifyError(err error) *api.Error {
	var nq *player.NotQueuedError
	if errors.As(err, &nq) {
		return notQueuedError(nq)
	}
	var nc *player.NotClearedError
	if errors.As(err, &nc) {
		// Always queue_not_cleared, also when a Spotify error stopped it: the
		// player may have been changed part way, and the details say how far.
		removed := nc.Removed
		if removed == nil {
			removed = []player.Item{}
		}
		details := map[string]any{"reason": nc.Reason, "removed": removed, "queue": nc.Queue, "marker_may_remain": nc.MarkerLeft}
		if len(nc.NotQueued) > 0 {
			details["not_queued"] = nc.NotQueued // position next: the new items, none of them queued
		}
		return api.Errorf(http.StatusConflict, "queue_not_cleared", nc.Error()).WithDetails(details)
	}
	switch {
	case errors.Is(err, spotify.ErrNotConfigured):
		return api.Errorf(http.StatusConflict, "spotify_not_connected", "Spotify is not configured on this server")
	case errors.Is(err, spotify.ErrNotConnected):
		return api.Errorf(http.StatusConflict, "spotify_not_connected", "no Spotify account is connected; an administrator connects one in Settings")
	case errors.Is(err, spotify.ErrReauthRequired):
		return api.Errorf(http.StatusConflict, "spotify_reauth_required", spotify.ErrReauthRequired.Error())
	case errors.Is(err, spotify.ErrBusy):
		return api.Errorf(http.StatusServiceUnavailable, "spotify_busy", "Spotify calls are paused for a moment; try again shortly")
	}
	var se *spotify.Error
	if errors.As(err, &se) {
		switch {
		case se.Status == http.StatusTooManyRequests:
			secs := int(math.Ceil(se.RetryAfter.Seconds()))
			return api.Errorf(http.StatusTooManyRequests, "spotify_rate_limited", "Spotify is rate limiting PlayHead; try again later").
				WithDetails(map[string]any{"retry_after_seconds": secs})
		case se.Reason == "PREMIUM_REQUIRED":
			return api.Errorf(http.StatusForbidden, "premium_required", "controlling playback needs a Spotify Premium account")
		case se.Reason == "NO_ACTIVE_DEVICE" || (se.Status == http.StatusNotFound && se.Reason == "" && se.Message == "Player command failed: No active device found"):
			return api.Errorf(http.StatusConflict, "no_active_device", "no Spotify device is active; list the devices and transfer playback to one, or start playing on a device")
		case se.Status == http.StatusForbidden && (se.Reason == "DEVICE_NOT_CONTROLLABLE" || se.Reason == "VOLUME_CONTROL_DISALLOW"):
			return api.Errorf(http.StatusConflict, "device_restricted", "this Spotify device does not accept that command")
		case se.Status == http.StatusForbidden:
			return api.Errorf(http.StatusForbidden, "spotify_forbidden", spotifyMessage(se, "Spotify refused the request"))
		case se.Status == http.StatusNotFound:
			return api.Errorf(http.StatusNotFound, "not_found", spotifyMessage(se, "Spotify did not find it"))
		case se.Status == http.StatusBadRequest:
			return api.Errorf(http.StatusUnprocessableEntity, "spotify_rejected", spotifyMessage(se, "Spotify rejected the request"))
		default:
			return api.Errorf(http.StatusBadGateway, "spotify_unavailable", "Spotify is not answering properly right now; try again shortly")
		}
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return api.Errorf(http.StatusBadGateway, "spotify_unavailable", "Spotify could not be reached; try again shortly")
	}
	return nil
}

// notQueuedError reports an add_to_queue that is not confirmed, with each
// item's outcome. When a Spotify error stopped the adds, its status and code
// are kept (a 429 stays a 429 with retry_after_seconds).
func notQueuedError(nq *player.NotQueuedError) *api.Error {
	details := map[string]any{"items": nq.Items}
	if nq.Removed > 0 || len(nq.NotRestored) > 0 || len(nq.MayBeQueued) > 0 {
		// Position next: what became of the items it removed from the user's queue.
		// Empty lists, not null.
		details["not_restored"] = append([]player.Item{}, nq.NotRestored...)
		details["may_be_queued"] = append([]player.Item{}, nq.MayBeQueued...)
	}
	if nq.Cause != nil {
		if inner := spotifyError(nq.Cause); inner != nil {
			if d, ok := inner.ErrorBody.Error.Details.(map[string]any); ok {
				for k, v := range d {
					details[k] = v
				}
			}
			if note := nq.RestoreNote(); note != "" {
				inner.ErrorBody.Error.Message += ". " + note
			}
			return inner.WithDetails(details)
		}
	}
	return api.Errorf(http.StatusConflict, "queue_not_confirmed", nq.Error()).WithDetails(details)
}

func spotifyMessage(e *spotify.Error, fallback string) string {
	if e.Message == "" {
		return fallback
	}
	return fallback + ": " + e.Message
}
