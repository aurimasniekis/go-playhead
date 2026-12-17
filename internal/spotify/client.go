// Package spotify is PlayHead's client for the Spotify Web API: OAuth token
// exchange and refresh, one shared rate-limit gate, and typed calls. It holds
// no database; the refresh token comes from a TokenStore.
package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Lane says who is calling, which decides what happens under rate limiting.
type Lane int

// Lanes.
const (
	// LanePoller is the playback poller: never delayed, fails fast while
	// the gate is closed.
	LanePoller Lane = iota
	// LaneInteractive is a user or agent action: fails fast while the gate
	// is closed, and holds background work back for a moment.
	LaneInteractive
	// LaneBackground is enrichment and reconciliation: spaced out, and
	// refused (ErrBusy) while the gate is closed or users are active.
	LaneBackground
)

func (l Lane) String() string {
	switch l {
	case LanePoller:
		return "poller"
	case LaneInteractive:
		return "interactive"
	}
	return "background"
}

// Errors.
var (
	// ErrNotConfigured: spotify.client_id and client_secret are not set.
	ErrNotConfigured = errors.New("spotify is not configured on this server")
	// ErrNotConnected: no Spotify account is connected.
	ErrNotConnected = errors.New("no Spotify account is connected")
	// ErrReauthRequired: Spotify refused the refresh token (revoked, or
	// older than 180 days); the account must be connected again.
	ErrReauthRequired = errors.New("the Spotify connection has expired or was revoked; connect the account again")
	// ErrBusy: a background call was held back; try again later.
	ErrBusy = errors.New("background Spotify calls are paused")
)

// Error is a failed Spotify call.
type Error struct {
	Status int
	// Reason is Spotify's machine-readable reason when it sends one:
	// PREMIUM_REQUIRED, NO_ACTIVE_DEVICE, QUOTA_EXCEEDED, …
	Reason  string
	Message string
	// RetryAfter is set for 429.
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	s := fmt.Sprintf("spotify: HTTP %d", e.Status)
	if e.Reason != "" {
		s += " " + e.Reason
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// IsStatus reports whether err is a Spotify error with that HTTP status.
func IsStatus(err error, status int) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == status
}

// TokenStore keeps the refresh token.
type TokenStore interface {
	// RefreshToken returns the stored token, ErrNotConnected or ErrReauthRequired.
	RefreshToken(ctx context.Context) (string, error)
	// SaveRefreshToken stores a token Spotify issued in place of the old one.
	SaveRefreshToken(ctx context.Context, token string) error
	// MarkReauthRequired records that Spotify refused the refresh token.
	MarkReauthRequired(ctx context.Context, reason string) error
}

// Config configures a Client.
type Config struct {
	ClientID, ClientSecret string
	AccountsBaseURL        string
	APIBaseURL             string
	RedirectURL            string
	// BackgroundEvery spaces background calls (default 2 s).
	BackgroundEvery time.Duration
}

// Configured reports whether the client credentials are set.
func (c Config) Configured() bool { return c.ClientID != "" && c.ClientSecret != "" }

// Client calls Spotify for the one connected account.
type Client struct {
	cfg   Config
	store TokenStore
	now   func() time.Time
	http  *http.Client
	// OnCall, when set, is told the lane and outcome (ok, error,
	// rate_limited, held) of every call.
	OnCall func(lane, outcome string)
	// Log, when set, gets one line per Web API call: spotify.call with the
	// lane, method, path, Spotify's status and reason, the duration, and the
	// uri and device_id query parameters when the call has them. Never a
	// token. Commands (anything but a GET) and
	// failed calls log at info, successful reads at debug.
	Log *slog.Logger

	tokMu   sync.Mutex
	access  string
	expires time.Time

	mu              sync.Mutex
	gateUntil       time.Time
	lastInteractive time.Time
	lastBackground  time.Time
}

// New returns a client. hc may be nil (a client with a 15 s timeout).
func New(cfg Config, store TokenStore, now func() time.Time, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	if now == nil {
		now = time.Now
	}
	if cfg.BackgroundEvery <= 0 {
		cfg.BackgroundEvery = 2 * time.Second
	}
	cfg.AccountsBaseURL = strings.TrimRight(cfg.AccountsBaseURL, "/")
	cfg.APIBaseURL = strings.TrimRight(cfg.APIBaseURL, "/")
	return &Client{cfg: cfg, store: store, now: now, http: hc}
}

// Configured reports whether client credentials are set.
func (c *Client) Configured() bool { return c.cfg.Configured() }

// RedirectURL is the callback registered with the Spotify app.
func (c *Client) RedirectURL() string { return c.cfg.RedirectURL }

// AuthorizeURL is Spotify's consent page for the given state.
func (c *Client) AuthorizeURL(state string) string {
	q := url.Values{"client_id": {c.cfg.ClientID}, "response_type": {"code"}, "redirect_uri": {c.cfg.RedirectURL},
		"state": {state}, "scope": {strings.Join(Scopes, " ")}}
	return c.cfg.AccountsBaseURL + pathAuthorize + "?" + q.Encode()
}

// Exchange trades an authorization code for tokens.
func (c *Client) Exchange(ctx context.Context, code string) (*Token, error) {
	return c.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.cfg.RedirectURL}})
}

func (c *Client) token(ctx context.Context, form url.Values) (*Token, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.AccountsBaseURL+pathToken, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(c.cfg.ClientID, c.cfg.ClientSecret)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &e)
		return nil, &Error{Status: resp.StatusCode, Reason: e.Error, Message: e.Description, RetryAfter: retryAfter(resp)}
	}
	var t Token
	if err := json.Unmarshal(body, &t); err != nil || t.AccessToken == "" {
		return nil, &Error{Status: resp.StatusCode, Message: "the token response could not be read"}
	}
	return &t, nil
}

// UseToken primes the access token cache (after a code exchange).
func (c *Client) UseToken(t *Token) {
	c.tokMu.Lock()
	defer c.tokMu.Unlock()
	c.access, c.expires = t.AccessToken, c.now().Add(time.Duration(t.ExpiresIn)*time.Second)
}

// Forget drops the cached access token (disconnect, reconnect).
func (c *Client) Forget() {
	c.tokMu.Lock()
	defer c.tokMu.Unlock()
	c.access, c.expires = "", time.Time{}
}

// accessToken returns a valid access token, refreshing it when needed. One
// refresh runs at a time.
func (c *Client) accessToken(ctx context.Context, force bool) (string, error) {
	c.tokMu.Lock()
	defer c.tokMu.Unlock()
	if !force && c.access != "" && c.now().Before(c.expires.Add(-30*time.Second)) {
		return c.access, nil
	}
	if !c.cfg.Configured() {
		return "", ErrNotConfigured
	}
	refresh, err := c.store.RefreshToken(ctx)
	if err != nil {
		return "", err
	}
	t, err := c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
	if err != nil {
		var se *Error
		if errors.As(err, &se) && se.Status == http.StatusBadRequest && se.Reason == "invalid_grant" {
			c.access = ""
			if merr := c.store.MarkReauthRequired(ctx, "Spotify refused the saved authorisation (revoked or older than 180 days)"); merr != nil {
				return "", merr
			}
			return "", ErrReauthRequired
		}
		return "", err
	}
	if t.RefreshToken != "" && t.RefreshToken != refresh {
		// The old token stops working: persist the new one before using
		// the access token.
		if err := c.store.SaveRefreshToken(ctx, t.RefreshToken); err != nil {
			return "", err
		}
	}
	c.access, c.expires = t.AccessToken, c.now().Add(time.Duration(t.ExpiresIn)*time.Second)
	return c.access, nil
}

// admit applies the gate and lane rules before a call.
func (c *Client) admit(lane Lane) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if now.Before(c.gateUntil) {
		if lane == LaneBackground {
			return ErrBusy
		}
		return &Error{Status: http.StatusTooManyRequests, Reason: "RATE_LIMITED", Message: "Spotify asked PlayHead to slow down", RetryAfter: c.gateUntil.Sub(now)}
	}
	switch lane {
	case LaneInteractive:
		c.lastInteractive = now
	case LaneBackground:
		if now.Sub(c.lastInteractive) < 2*time.Second || now.Sub(c.lastBackground) < c.cfg.BackgroundEvery {
			return ErrBusy
		}
		c.lastBackground = now
	}
	return nil
}

// GateUntil is when calls may resume after a 429 (zero when open).
func (c *Client) GateUntil() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now().Before(c.gateUntil) {
		return c.gateUntil
	}
	return time.Time{}
}

func (c *Client) report(lane Lane, outcome string) {
	if c.OnCall != nil {
		c.OnCall(lane.String(), outcome)
	}
}

func retryAfter(resp *http.Response) time.Duration {
	if resp.StatusCode != http.StatusTooManyRequests {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
	if err != nil || n < 1 {
		n = 5
	}
	return time.Duration(n) * time.Second
}

// Do calls the Web API. body is JSON-encoded when not nil; out is decoded
// from a JSON answer when not nil. A 2xx answer without a usable body (204,
// or the empty and non-JSON bodies the player endpoints send) leaves out
// untouched and reports found=false.
func (c *Client) Do(ctx context.Context, lane Lane, method, path string, q url.Values, body, out any) (found bool, err error) {
	start := time.Now()
	status := 0
	defer func() { c.logCall(ctx, lane, method, path, q, status, time.Since(start), err) }()
	if err := c.admit(lane); err != nil {
		if errors.Is(err, ErrBusy) {
			c.report(lane, "held")
		} else {
			c.report(lane, "rate_limited")
		}
		return false, err
	}
	for attempt := 0; ; attempt++ {
		tok, err := c.accessToken(ctx, attempt > 0)
		if err != nil {
			c.report(lane, "error")
			return false, err
		}
		found, status, err = c.do(ctx, tok, method, path, q, body, out)
		if attempt == 0 && IsStatus(err, http.StatusUnauthorized) {
			continue // the access token was revoked early: refresh once
		}
		switch {
		case err == nil:
			c.report(lane, "ok")
		case IsStatus(err, http.StatusTooManyRequests):
			c.report(lane, "rate_limited")
		default:
			c.report(lane, "error")
		}
		return found, err
	}
}

func (c *Client) do(ctx context.Context, tok, method, path string, q url.Values, body, out any) (bool, int, error) {
	found, err := c.send(ctx, tok, method, path, q, body, out)
	var se *Error
	switch {
	case err == nil && found:
		return true, http.StatusOK, nil
	case err == nil:
		return false, http.StatusNoContent, nil // or another 2xx without a usable body
	case errors.As(err, &se):
		return false, se.Status, err
	}
	return false, 0, err
}

// logCall writes the spotify.call line.
func (c *Client) logCall(ctx context.Context, lane Lane, method, path string, q url.Values, status int, d time.Duration, err error) {
	if c.Log == nil {
		return
	}
	// Reads that work are routine (the tracker polls, the web UI reads):
	// debug. Commands, and every failure, are info.
	lvl := slog.LevelDebug
	if method != http.MethodGet {
		lvl = slog.LevelInfo
	}
	attrs := []any{"lane", lane.String(), "method", method, "path", path, "status", status, "duration_ms", d.Milliseconds()}
	for _, k := range []string{"uri", "device_id", "market"} {
		if v := q.Get(k); v != "" {
			attrs = append(attrs, k, v)
		}
	}
	if err != nil {
		var se *Error
		if errors.As(err, &se) {
			attrs = append(attrs, "reason", se.Reason, "message", se.Message)
		} else {
			attrs = append(attrs, "err", errText(err))
		}
		if lvl < slog.LevelInfo && !errors.Is(err, ErrBusy) {
			lvl = slog.LevelInfo
		}
	}
	c.Log.Log(ctx, lvl, "spotify.call", attrs...)
}

// errText is err's text without the query of a failed request's URL: the
// query of a search is what the user typed.
func errText(err error) string {
	var ue *url.Error
	if !errors.As(err, &ue) || ue.URL == "" {
		return err.Error()
	}
	clean := "(unparsable url)"
	if u, perr := url.Parse(ue.URL); perr == nil {
		u.RawQuery, u.User = "", nil
		clean = u.String()
	}
	// Replace the URL where it stands, so the context that wraps it stays.
	return strings.ReplaceAll(err.Error(), ue.URL, clean)
}

func (c *Client) send(ctx context.Context, tok, method, path string, q url.Values, body, out any) (bool, error) {
	u := c.cfg.APIBaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return false, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil || resp.StatusCode == http.StatusNoContent || len(bytes.TrimSpace(raw)) == 0 {
			return false, nil
		}
		if err := json.Unmarshal(raw, out); err != nil {
			if method == http.MethodGet {
				return false, &Error{Status: resp.StatusCode, Message: "the response could not be read"}
			}
			return false, nil // player commands sometimes answer with non-JSON text
		}
		return true, nil
	}
	e := &Error{Status: resp.StatusCode, RetryAfter: retryAfter(resp)}
	var wire struct {
		Error struct {
			Message string `json:"message"`
			Reason  string `json:"reason"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &wire) == nil {
		e.Message, e.Reason = wire.Error.Message, wire.Error.Reason
	}
	if e.Status == http.StatusTooManyRequests {
		c.mu.Lock()
		if until := c.now().Add(e.RetryAfter); until.After(c.gateUntil) {
			c.gateUntil = until
		}
		c.mu.Unlock()
	}
	return false, e
}

// Me returns the connected user's profile.
func (c *Client) Me(ctx context.Context, lane Lane) (*User, error) {
	var u User
	if _, err := c.Do(ctx, lane, http.MethodGet, pathMe, nil, nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// Player returns the playback state, or nil when nothing is active.
func (c *Client) Player(ctx context.Context, lane Lane) (*Playback, error) {
	var p Playback
	found, err := c.Do(ctx, lane, http.MethodGet, pathPlayer, url.Values{"additional_types": {"episode"}}, nil, &p)
	if err != nil || !found {
		return nil, err
	}
	return &p, nil
}
