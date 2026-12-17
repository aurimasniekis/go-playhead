package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/app"
	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type queuedJSON struct {
	URI       string `json:"uri"`
	Confirmed bool   `json:"confirmed"`
	SeenAs    string `json:"seen_as"`
	Reason    string `json:"reason"`
	Message   string `json:"message"`
}

type queueErrJSON struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details struct {
			Items             []queuedJSON `json:"items"`
			RetryAfterSeconds int          `json:"retry_after_seconds"`
		} `json:"details"`
	} `json:"error"`
}

// queueEnv is controlEnv with track A playing and quick queue checks, so a
// test of an add that is never confirmed does not wait for real.
func queueEnv(t *testing.T) (*apptest.Env, *spotifytest.Fake) {
	t.Helper()
	e, fake := controlEnv(t)
	e.App.Svc.Player.QueueChecks = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	e.Admin.MustDo(http.MethodPost, "/playback/play", map[string]any{"uris": []string{"spotify:track:A"}}, http.StatusNoContent, nil)
	return e, fake
}

func addToQueue(t *testing.T, e *apptest.Env, uris ...string) *apptest.Response {
	t.Helper()
	return e.Admin.Do(http.MethodPost, "/playback/queue", map[string]any{"uris": uris})
}

func queueError(t *testing.T, r *apptest.Response, status int, code string) queueErrJSON {
	t.Helper()
	if r.Status != status || r.Code != code {
		t.Fatalf("want %d %s, got %d %s", status, code, r.Status, r.Body)
	}
	var out queueErrJSON
	if err := json.Unmarshal(r.Body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestQueueAddIsConfirmed(t *testing.T) {
	e, fake := queueEnv(t)
	// R2 is what Spotify plays for R1 in the account's market (relinking).
	relinked := spotifytest.Track("R2", "Remix (relinked)", 200_000)
	relinked.LinkedFrom = &spotify.Ref{ID: "R1", URI: "spotify:track:R1"}
	fake.AddTracks(relinked)
	// The queue shows new items only on the second read after the adds.
	fake.Lock()
	fake.World().QueueLag = 1
	fake.Unlock()

	var out struct {
		Status string       `json:"status"`
		Items  []queuedJSON `json:"items"`
	}
	e.Admin.MustDo(http.MethodPost, "/playback/queue", map[string]any{"uris": []string{"spotify:track:B", "spotify:track:R1", "spotify:track:B"}},
		http.StatusOK, &out)
	if out.Status != "queued" || len(out.Items) != 3 {
		t.Fatalf("result %+v", out)
	}
	for _, it := range out.Items {
		if !it.Confirmed || it.Reason != "" {
			t.Fatalf("item %+v", it)
		}
	}
	if out.Items[1].SeenAs != "spotify:track:R2" {
		t.Fatalf("relinked item %+v", out.Items[1])
	}
	// One read before, two after: bounded.
	if n := fake.Calls("GET /me/player/queue"); n != 3 {
		t.Fatalf("queue read %d times", n)
	}
}

func TestQueueAddDroppedBySpotify(t *testing.T) {
	t.Run("idle device", func(t *testing.T) {
		e, fake := queueEnv(t)
		fake.Lock()
		fake.World().DropQueueAdds = true
		fake.Unlock()
		out := queueError(t, addToQueue(t, e, "spotify:track:B"), http.StatusConflict, "queue_not_confirmed")
		if it := out.Error.Details.Items; len(it) != 1 || it[0].Confirmed || it[0].Reason != "not_seen" || !strings.Contains(it[0].Message, "get_queue") {
			t.Fatalf("items %+v", it)
		}
		// One read before the add and at most three after it.
		if n := fake.Calls("GET /me/player/queue"); n != 4 {
			t.Fatalf("queue read %d times", n)
		}
	})
	t.Run("no active device", func(t *testing.T) {
		e, fake := queueEnv(t)
		fake.Lock()
		fake.World().DropQueueAdds = true
		fake.Unlock()
		fake.Handle("GET /me/player", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		out := queueError(t, addToQueue(t, e, "spotify:track:B"), http.StatusConflict, "queue_not_confirmed")
		if it := out.Error.Details.Items; len(it) != 1 || it[0].Reason != "no_active_device" {
			t.Fatalf("items %+v", it)
		}
	})
	t.Run("not playable in the market", func(t *testing.T) {
		e, fake := queueEnv(t)
		locked := spotifytest.Track("U", "Remix (other market)", 200_000)
		no := false
		locked.IsPlayable = &no
		fake.AddTracks(locked)
		fake.Handle("GET /tracks/U", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("market") != "from_token" {
				t.Errorf("track lookup without market: %s", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"U","uri":"spotify:track:U","type":"track","name":"Remix (other market)","is_playable":false,"restrictions":{"reason":"market"}}`))
		})
		out := queueError(t, addToQueue(t, e, "spotify:track:B", "spotify:track:U"), http.StatusConflict, "queue_not_confirmed")
		it := out.Error.Details.Items
		if len(it) != 2 || !it[0].Confirmed || it[1].Confirmed || it[1].Reason != "not_playable" || !strings.Contains(it[1].Message, "market") {
			t.Fatalf("items %+v", it)
		}
		if !strings.Contains(out.Error.Message, "1 of 2") {
			t.Fatalf("message %q", out.Error.Message)
		}
	})
}

func TestQueueAddSpotifyErrors(t *testing.T) {
	t.Run("no active device", func(t *testing.T) {
		e, fake := queueEnv(t)
		fake.SetDevices(spotify.Device{ID: "device-2", Name: "Phone", Type: "Smartphone"})
		queueError(t, addToQueue(t, e, "spotify:track:B"), http.StatusConflict, "no_active_device")
	})
	t.Run("restricted device", func(t *testing.T) {
		e, fake := queueEnv(t)
		d := spotifytest.DefaultDevice
		d.IsRestricted = true
		fake.SetDevices(d)
		queueError(t, addToQueue(t, e, "spotify:track:B"), http.StatusConflict, "device_restricted")
	})
	t.Run("rejected", func(t *testing.T) {
		e, fake := queueEnv(t)
		fake.FailNext("POST /me/player/queue", spotifytest.Failure{Status: http.StatusBadRequest, Message: "Invalid track uri"})
		queueError(t, addToQueue(t, e, "spotify:track:B"), http.StatusUnprocessableEntity, "spotify_rejected")
	})
	t.Run("rate limited", func(t *testing.T) {
		e, fake := queueEnv(t)
		fake.FailNext("POST /me/player/queue", spotifytest.Failure{Status: http.StatusTooManyRequests, RetryAfter: 7})
		out := queueError(t, addToQueue(t, e, "spotify:track:B"), http.StatusTooManyRequests, "spotify_rate_limited")
		if out.Error.Details.RetryAfterSeconds != 7 {
			t.Fatalf("details %+v", out.Error.Details)
		}
	})
	t.Run("rate limited part way", func(t *testing.T) {
		e, fake := queueEnv(t)
		n := 0
		fake.Handle("POST /me/player/queue", func(w http.ResponseWriter, r *http.Request) {
			n++
			if n == 1 {
				fake.Lock()
				fake.World().Queue = append(fake.World().Queue, spotifytest.Track("B", "Song B", 180_000))
				fake.Unlock()
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Retry-After", "5")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"status":429,"message":"API rate limit exceeded"}}`))
		})
		out := queueError(t, addToQueue(t, e, "spotify:track:B", "spotify:track:C", "spotify:track:A"), http.StatusTooManyRequests, "spotify_rate_limited")
		it := out.Error.Details.Items
		if out.Error.Details.RetryAfterSeconds != 5 || len(it) != 3 {
			t.Fatalf("details %+v", out.Error.Details)
		}
		// B was queued before the 429. The gate is closed after it, so the
		// queue cannot be read to confirm B: it is unverified, not claimed.
		if it[0].Confirmed || it[0].Reason != "unverified" || it[1].Reason != "spotify_error" || it[2].Reason != "not_sent" {
			t.Fatalf("items %+v", it)
		}
		if n != 2 {
			t.Fatalf("%d adds sent after a 429", n)
		}
	})
}

func TestAgentQueueResultIsHonest(t *testing.T) {
	e, fake := queueEnv(t)
	cs := mcpSession(t, e, e.CreateToken("agent", false, auth.PermPlaybackRead, auth.PermPlaybackControl))
	var ok struct {
		Status string       `json:"status"`
		Items  []queuedJSON `json:"items"`
	}
	callTool(t, cs, "add_to_queue", map[string]any{"body": map[string]any{"uris": []string{"spotify:track:B"}}}, &ok)
	if ok.Status != "queued" || len(ok.Items) != 1 || !ok.Items[0].Confirmed {
		t.Fatalf("result %+v", ok)
	}

	fake.Lock()
	fake.World().DropQueueAdds = true
	fake.Unlock()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "add_to_queue",
		Arguments: map[string]any{"body": map[string]any{"uris": []string{"spotify:track:C"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(toolText(res), "queue_not_confirmed") || !strings.Contains(toolText(res), "not_seen") {
		t.Fatalf("a dropped add was reported as %v: %s", res.IsError, toolText(res))
	}
}

// longQueue fills the fake's queue with n tracks; the fake lists the first 20, as Spotify does.
func longQueue(fake *spotifytest.Fake, n int) {
	fake.Lock()
	defer fake.Unlock()
	for i := 0; i < n; i++ {
		fake.World().Queue = append(fake.World().Queue, spotifytest.Track(fmt.Sprintf("Q%02d", i), "Queued", 180_000))
	}
}

func TestQueueReadIsCappedLikeSpotify(t *testing.T) {
	e, fake := queueEnv(t)
	longQueue(fake, 30)
	var out struct {
		Next []json.RawMessage `json:"next"`
	}
	e.Admin.MustDo(http.MethodGet, "/playback/queue", nil, http.StatusOK, &out)
	if len(out.Next) != 20 {
		t.Fatalf("the queue lists %d items", len(out.Next))
	}
}

// An add behind a queue longer than Spotify's window of 20 cannot be seen.
// With nothing wrong with the device or the track it is not an error and not
// a claim: accepted_unverified, and the agent is told not to add it again.
func TestQueueAddBehindLongQueue(t *testing.T) {
	t.Run("accepted but not verifiable", func(t *testing.T) {
		e, fake := queueEnv(t)
		longQueue(fake, 25)
		cs := mcpSession(t, e, e.CreateToken("agent", false, auth.PermPlaybackRead, auth.PermPlaybackControl))
		var out struct {
			Status string       `json:"status"`
			Items  []queuedJSON `json:"items"`
		}
		callTool(t, cs, "add_to_queue", map[string]any{"body": map[string]any{"uris": []string{"spotify:track:B"}}}, &out)
		if out.Status != "accepted_unverified" || len(out.Items) != 1 || out.Items[0].Confirmed || out.Items[0].Reason != "beyond_window" ||
			!strings.Contains(out.Items[0].Message, "do not add it again") {
			t.Fatalf("result %+v", out)
		}
		if n := fake.Calls("GET /me/player/queue"); n != 4 {
			t.Fatalf("queue read %d times", n)
		}
		tools, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools.Tools {
			if tool.Name == "add_to_queue" && !strings.Contains(tool.Description, "do NOT add an accepted_unverified item again") {
				t.Fatalf("description %q", tool.Description)
			}
		}
	})
	t.Run("a device that is gone is still an error", func(t *testing.T) {
		e, fake := queueEnv(t)
		longQueue(fake, 25)
		fake.Handle("GET /me/player", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		out := queueError(t, addToQueue(t, e, "spotify:track:B"), http.StatusConflict, "queue_not_confirmed")
		if it := out.Error.Details.Items; len(it) != 1 || it[0].Reason != "no_active_device" {
			t.Fatalf("items %+v", it)
		}
	})
	t.Run("a track that cannot play is still an error", func(t *testing.T) {
		e, fake := queueEnv(t)
		longQueue(fake, 25)
		fake.Handle("GET /tracks/U", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"U","uri":"spotify:track:U","type":"track","name":"Remix","is_playable":false,"restrictions":{"reason":"market"}}`))
		})
		out := queueError(t, addToQueue(t, e, "spotify:track:B", "spotify:track:U"), http.StatusConflict, "queue_not_confirmed")
		it := out.Error.Details.Items
		if len(it) != 2 || it[0].Reason != "beyond_window" || it[1].Reason != "not_playable" {
			t.Fatalf("items %+v", it)
		}
	})
}

// The item that was added starts playing before the queue is read (the queue
// was empty), so it has left the queue: the playing item confirms it.
func TestQueueAddedItemStartsPlaying(t *testing.T) {
	e, fake := queueEnv(t)
	fake.Handle("POST /me/player/queue", func(w http.ResponseWriter, _ *http.Request) {
		fake.Lock()
		defer fake.Unlock()
		zero := int64(0)
		fake.Playback.Item, fake.Playback.ProgressMS = spotifytest.Track("B", "Song B", 180_000), &zero
		w.WriteHeader(http.StatusNoContent)
	})
	var out struct {
		Status string       `json:"status"`
		Items  []queuedJSON `json:"items"`
	}
	e.Admin.MustDo(http.MethodPost, "/playback/queue", map[string]any{"uris": []string{"spotify:track:B"}}, http.StatusOK, &out)
	if out.Status != "queued" || len(out.Items) != 1 || !out.Items[0].Confirmed {
		t.Fatalf("result %+v", out)
	}
}

// Spotify relinked the track and the queue entry does not say what it was
// linked from: the track lookup shows which version plays, and it is queued.
func TestQueueRelinkedWithoutLinkedFrom(t *testing.T) {
	e, fake := queueEnv(t)
	fake.Handle("POST /me/player/queue", func(w http.ResponseWriter, _ *http.Request) {
		fake.Lock()
		defer fake.Unlock()
		fake.World().Queue = append(fake.World().Queue, spotifytest.Track("R2", "Remix (relinked)", 200_000))
		w.WriteHeader(http.StatusNoContent)
	})
	fake.Handle("GET /tracks/R1", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"R2","uri":"spotify:track:R2","type":"track","name":"Remix (relinked)","is_playable":true}`))
	})
	var out struct {
		Status string       `json:"status"`
		Items  []queuedJSON `json:"items"`
	}
	e.Admin.MustDo(http.MethodPost, "/playback/queue", map[string]any{"uris": []string{"spotify:track:R1"}}, http.StatusOK, &out)
	if out.Status != "queued" || len(out.Items) != 1 || !out.Items[0].Confirmed || out.Items[0].SeenAs != "spotify:track:R2" || out.Items[0].Reason != "" {
		t.Fatalf("result %+v", out)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestQueueAddIsLogged: the Spotify calls, the queue outcome and the MCP tool
// name are logged, so a failed add can be traced in production; tokens are not.
func TestQueueAddIsLogged(t *testing.T) {
	var logs lockedBuffer
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }),
		apptest.WithOptions(func(o *app.Options) { o.Log = slog.New(slog.NewJSONHandler(&logs, nil)) }))
	connectSpotify(t, e, e.Admin)
	fake.AddTracks(spotifytest.Track("A", "Song A", 200_000), spotifytest.Track("B", "Song B", 180_000))
	fake.SetDevices(spotifytest.DefaultDevice)
	e.App.Svc.Player.QueueChecks = []time.Duration{time.Millisecond}
	e.Admin.MustDo(http.MethodPost, "/playback/play", map[string]any{"uris": []string{"spotify:track:A"}}, http.StatusNoContent, nil)
	cs := mcpSession(t, e, e.CreateToken("agent", false, auth.PermPlaybackRead, auth.PermPlaybackControl))
	callTool(t, cs, "add_to_queue", map[string]any{"body": map[string]any{"uris": []string{"spotify:track:B"}, "device_id": "device-1"}}, nil)

	type line struct {
		Msg       string `json:"msg"`
		Method    string `json:"method"`
		Path      string `json:"path"`
		Status    int    `json:"status"`
		URI       string `json:"uri"`
		DeviceID  string `json:"device_id"`
		Tool      string `json:"tool"`
		Outcome   string `json:"outcome"`
		Confirmed *bool  `json:"confirmed"`
	}
	var sawAdd, sawTool, sawQueue bool
	for _, raw := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var l line
		if json.Unmarshal([]byte(raw), &l) != nil {
			continue
		}
		switch {
		case l.Msg == "spotify.call" && l.Method == http.MethodPost && l.Path == "/me/player/queue":
			sawAdd = l.Status == http.StatusNoContent && l.URI == "spotify:track:B" && l.DeviceID == "device-1"
		case l.Msg == "mcp.tool" && l.Tool == "add_to_queue":
			sawTool = l.Outcome == "ok" && l.Status == http.StatusOK
		case l.Msg == "player.queue":
			sawQueue = l.URI == "spotify:track:B" && l.Confirmed != nil && *l.Confirmed
		}
	}
	if !sawAdd || !sawTool || !sawQueue {
		t.Fatalf("add %v, tool %v, queue %v in logs:\n%s", sawAdd, sawTool, sawQueue, logs.String())
	}
	for _, secret := range []string{"access-", "refresh-", spotifytest.ClientSecret, "Bearer"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("logs contain %q", secret)
		}
	}
}
