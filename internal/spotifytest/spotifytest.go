// Package spotifytest is a scriptable fake of the Spotify accounts service
// and Web API for offline tests and manual runs (cmd/fakespotify). It
// implements only what PlayHead calls.
package spotifytest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Fake credentials every fake server accepts.
const (
	ClientID     = "fake-client-id"
	ClientSecret = "fake-client-secret" //nolint:gosec // G101: the fake's own value
)

// Failure is a scripted error answer.
type Failure struct {
	Status     int
	Reason     string
	Message    string
	RetryAfter int // seconds, for 429
}

// Fake is the fake Spotify. Its fields are guarded by Lock/Unlock; use the
// helper methods from tests.
type Fake struct {
	mu sync.Mutex

	User spotify.User
	// Scope is what the token endpoint reports as granted.
	Scope string
	// DenyConsent makes /authorize answer error=access_denied.
	DenyConsent bool
	// RotateRefresh issues a new refresh token on every refresh.
	RotateRefresh bool
	// Playback is the state GET /me/player returns (nil: 204).
	Playback *spotify.Playback

	codes    map[string]bool
	refresh  string // the one valid refresh token ("" after Revoke)
	access   map[string]bool
	seq      int
	failures map[string][]Failure // "METHOD /path" -> queued failures
	calls    map[string]int
	extra    map[string]http.HandlerFunc
	after    map[string]func()
	w        World
}

// New returns a fake with a connected-looking user and no playback.
func New() *Fake {
	return &Fake{User: spotify.User{ID: "fakeuser", DisplayName: "Fake Listener", URI: "spotify:user:fakeuser"},
		Scope: strings.Join(spotify.Scopes, " "), codes: map[string]bool{}, access: map[string]bool{},
		failures: map[string][]Failure{}, calls: map[string]int{}, extra: map[string]http.HandlerFunc{}, after: map[string]func(){}}
}

// Start serves the fake on a test server. The accounts service is at the
// server URL and the Web API at URL + "/v1".
func Start(t interface{ Cleanup(func()) }) (*Fake, *httptest.Server) {
	f := New()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

// Lock and Unlock guard direct field access.
func (f *Fake) Lock()   { f.mu.Lock() }
func (f *Fake) Unlock() { f.mu.Unlock() }

// SetPlayback replaces the playback state.
func (f *Fake) SetPlayback(p *spotify.Playback) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Playback = p
}

// FailNext queues a failure for the next call of "METHOD /path" (API paths
// without /v1, e.g. "GET /me/player").
func (f *Fake) FailNext(call string, fail Failure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[call] = append(f.failures[call], fail)
}

// Calls returns how often "METHOD /path" was called.
func (f *Fake) Calls(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[call]
}

// Revoke makes the refresh token invalid (the user removed the app, or 180
// days passed).
func (f *Fake) Revoke() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refresh = ""
	f.access = map[string]bool{}
}

// ExpireAccess invalidates issued access tokens; the refresh token stays.
func (f *Fake) ExpireAccess() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.access = map[string]bool{}
}

// RefreshToken returns the currently valid refresh token.
func (f *Fake) RefreshToken() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refresh
}

// Handle adds or replaces an API handler for "METHOD /path" (path without
// /v1). The request is already authenticated.
func (f *Fake) Handle(call string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extra[call] = h
}

// After runs fn after each answer to "METHOD /path" (path without /v1), with
// the fake unlocked and before the caller gets the answer: a test can act in
// the middle of a sequence of calls. nil removes it.
func (f *Fake) After(call string, fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if fn == nil {
		delete(f.after, call)
		return
	}
	f.after[call] = fn
}

func (f *Fake) next(prefix string) string {
	f.seq++
	return prefix + "-" + strconv.Itoa(f.seq)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, fail Failure) {
	if fail.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(fail.RetryAfter))
	}
	e := map[string]any{"status": fail.Status, "message": fail.Message}
	if fail.Reason != "" {
		e["reason"] = fail.Reason
	}
	writeJSON(w, fail.Status, map[string]any{"error": e})
}

// ServeHTTP routes the accounts service and the Web API.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/authorize":
		f.authorize(w, r)
	case r.URL.Path == "/api/token":
		f.token(w, r)
	case strings.HasPrefix(r.URL.Path, "/v1/"):
		f.api(w, r, strings.TrimPrefix(r.URL.Path, "/v1"))
	default:
		http.NotFound(w, r)
	}
}

func (f *Fake) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || q.Get("client_id") != ClientID || q.Get("response_type") != "code" {
		http.Error(w, "INVALID_CLIENT", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	out := url.Values{"state": {q.Get("state")}}
	if f.DenyConsent {
		out.Set("error", "access_denied")
	} else {
		code := f.next("code")
		f.codes[code] = true
		out.Set("code", code)
	}
	f.mu.Unlock()
	redirect.RawQuery = out.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound) //nolint:gosec // G710: a test fake
}

func (f *Fake) token(w http.ResponseWriter, r *http.Request) {
	id, secret, ok := r.BasicAuth()
	if !ok || id != ClientID || secret != ClientSecret {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client", "error_description": "Invalid client"})
		return
	}
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls["POST /api/token"]++
	if q := f.failures["POST /api/token"]; len(q) > 0 {
		f.failures["POST /api/token"] = q[1:]
		writeJSON(w, q[0].Status, map[string]string{"error": q[0].Reason, "error_description": q[0].Message})
		return
	}
	resp := map[string]any{"token_type": "Bearer", "expires_in": 3600, "scope": f.Scope}
	switch r.Form.Get("grant_type") {
	case "authorization_code":
		if !f.codes[r.Form.Get("code")] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant", "error_description": "Invalid authorization code"})
			return
		}
		delete(f.codes, r.Form.Get("code"))
		f.refresh = f.next("refresh")
		resp["refresh_token"] = f.refresh
	case "refresh_token":
		if f.refresh == "" || r.Form.Get("refresh_token") != f.refresh {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant", "error_description": "Refresh token revoked"})
			return
		}
		if f.RotateRefresh {
			f.refresh = f.next("refresh")
			resp["refresh_token"] = f.refresh
		}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	access := f.next("access")
	f.access[access] = true
	resp["access_token"] = access
	writeJSON(w, http.StatusOK, resp)
}

func (f *Fake) api(w http.ResponseWriter, r *http.Request, path string) {
	call := r.Method + " " + path
	f.mu.Lock()
	if fn := f.after[call]; fn != nil {
		defer fn() // deferred first, so it runs after the unlock
	}
	f.calls[call]++
	f.settleLocked(call == "GET /me/player" || call == "GET /me/player/queue")
	if !f.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] {
		f.mu.Unlock()
		apiError(w, Failure{Status: http.StatusUnauthorized, Message: "The access token expired"})
		return
	}
	if q := f.failures[call]; len(q) > 0 {
		f.failures[call] = q[1:]
		f.mu.Unlock()
		apiError(w, q[0])
		return
	}
	if h := f.extra[call]; h != nil {
		f.mu.Unlock()
		h(w, r)
		return
	}
	defer f.mu.Unlock()
	switch call {
	case "GET /me":
		writeJSON(w, http.StatusOK, f.User)
	case "GET /me/player":
		if f.Playback == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, f.Playback)
	default:
		if f.serveWorld(w, r, path) {
			return
		}
		apiError(w, Failure{Status: http.StatusNotFound, Message: fmt.Sprintf("the fake does not implement %s", call)})
	}
}

// Track builds a track item for tests: Track("A", "Song A", 200_000).
func Track(id, name string, durationMS int64) *spotify.Item {
	return &spotify.Item{ID: id, URI: "spotify:track:" + id, Type: "track", Name: name, DurationMS: durationMS, TrackNumber: 1, DiscNumber: 1,
		Album: &spotify.Album{ID: "al" + id, URI: "spotify:album:al" + id, Name: "Album of " + name, AlbumType: "album", ReleaseDate: "2024-03-01",
			TotalTracks: 10, Images: []spotify.Image{{URL: "https://i.scdn.co/image/" + id + "-640", Width: 640, Height: 640},
				{URL: "https://i.scdn.co/image/" + id + "-64", Width: 64, Height: 64}},
			Artists: []spotify.Artist{{ID: "ar" + id, URI: "spotify:artist:ar" + id, Name: "Artist of " + name}}},
		Artists:     []spotify.Artist{{ID: "ar" + id, URI: "spotify:artist:ar" + id, Name: "Artist of " + name}, {ID: "feat", URI: "spotify:artist:feat", Name: "Guest"}},
		ExternalIDs: map[string]string{"isrc": "ISRC" + id}}
}

// DefaultDevice is the device Play reports.
var DefaultDevice = spotify.Device{ID: "device-1", Name: "Living room", Type: "Speaker", IsActive: true, SupportsVolume: true}

// Play makes the player report item at progressMS, playing or paused, on
// DefaultDevice from a playlist context.
func (f *Fake) Play(item *spotify.Item, progressMS int64, playing bool) {
	vol := 40
	dev := DefaultDevice
	dev.VolumePercent = &vol
	f.SetPlayback(&spotify.Playback{Device: &dev, RepeatState: "off", Context: &spotify.Context{Type: "playlist", URI: "spotify:playlist:pl1"},
		ProgressMS: &progressMS, IsPlaying: playing, Item: item, CurrentlyPlayingType: item.Type})
}
