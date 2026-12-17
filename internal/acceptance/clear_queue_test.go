package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

type uriJSON struct {
	URI string `json:"uri"`
}

type queueReadJSON struct {
	Current *uriJSON  `json:"current"`
	Next    []uriJSON `json:"next"`
}

type clearJSON struct {
	Status  string        `json:"status"`
	Removed []uriJSON     `json:"removed"`
	Queue   queueReadJSON `json:"queue"`
	Playing bool          `json:"is_playing"`
	Note    string        `json:"note"`
}

type clearErrJSON struct {
	Error struct {
		Message string `json:"message"`
		Details struct {
			Reason          string         `json:"reason"`
			Removed         []uriJSON      `json:"removed"`
			Queue           *queueReadJSON `json:"queue"`
			MarkerMayRemain bool           `json:"marker_may_remain"`
		} `json:"details"`
	} `json:"error"`
}

func clearQueueCall(e *apptest.Env) *apptest.Response {
	return e.Admin.Do(http.MethodDelete, "/playback/queue", nil)
}

func mustClear(t *testing.T, e *apptest.Env) clearJSON {
	t.Helper()
	r := clearQueueCall(e)
	if r.Status != http.StatusOK {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	var out clearJSON
	if err := json.Unmarshal(r.Body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func notCleared(t *testing.T, r *apptest.Response, reason string) clearErrJSON {
	t.Helper()
	if r.Status != http.StatusConflict || r.Code != "queue_not_cleared" {
		t.Fatalf("want 409 queue_not_cleared, got %d %s", r.Status, r.Body)
	}
	var out clearErrJSON
	if err := json.Unmarshal(r.Body, &out); err != nil {
		t.Fatal(err)
	}
	if out.Error.Details.Reason != reason {
		t.Fatalf("want reason %s: %s", reason, r.Body)
	}
	return out
}

func uriList(in []uriJSON) string {
	var s []string
	for _, u := range in {
		s = append(s, strings.TrimPrefix(u.URI, "spotify:track:"))
	}
	return strings.Join(s, ",")
}

// playlistEnv plays A from a playlist A, P1, P2, P3 and seeks to 61 s.
func playlistEnv(t *testing.T) (*apptest.Env, *spotifytest.Fake) {
	t.Helper()
	e, fake := controlEnv(t)
	e.App.Svc.Player.QueueChecks = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	fake.AddPlaylist("mix", "Mix", "", "spotify:track:A", "spotify:track:P1", "spotify:track:P2", "spotify:track:P3")
	e.Admin.MustDo(http.MethodPost, "/playback/play", map[string]any{"context_uri": "spotify:playlist:mix"}, http.StatusNoContent, nil)
	e.Admin.MustDo(http.MethodPost, "/playback/seek", map[string]any{"position_ms": 61_000}, http.StatusNoContent, nil)
	return e, fake
}

// progress is where the fake's player is.
func progress(t *testing.T, fake *spotifytest.Fake) (uri string, ms int64, playing bool) {
	t.Helper()
	fake.Lock()
	defer fake.Unlock()
	p := fake.Playback
	if p == nil || p.Item == nil || p.ProgressMS == nil {
		t.Fatalf("no playback: %+v", p)
	}
	return p.Item.URI, *p.ProgressMS, p.IsPlaying
}

// sentSince returns the commands sent after the first n.
func sentSince(fake *spotifytest.Fake, n int) []string { return fake.Commands()[n:] }

func TestClearQueue(t *testing.T) {
	t.Run("the queued items are skipped and the track goes on where it was", func(t *testing.T) {
		e, fake := queueEnv(t)
		e.Admin.MustDo(http.MethodPost, "/playback/seek", map[string]any{"position_ms": 61_000}, http.StatusNoContent, nil)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		out := mustClear(t, e)
		if out.Status != "cleared" || uriList(out.Removed) != "B,C" || out.Note != "" {
			t.Fatalf("result %+v", out)
		}
		if out.Queue.Current == nil || out.Queue.Current.URI != "spotify:track:A" || len(out.Queue.Next) != 0 || !out.Playing {
			t.Fatalf("queue %+v", out)
		}
		var q queueReadJSON
		e.Admin.MustDo(http.MethodGet, "/playback/queue", nil, http.StatusOK, &q)
		if len(q.Next) != 0 {
			t.Fatalf("get_queue %+v", q)
		}
		// The position was kept: a little later (the time it played until the first skip), never earlier.
		if uri, ms, playing := progress(t, fake); uri != "spotify:track:A" || !playing || ms < 61_000 || ms > 66_000 {
			t.Fatalf("playback %s %d %v", uri, ms, playing)
		}
		if n := fake.Calls("POST /me/player/next"); n != 3 {
			t.Fatalf("skipped %d times, want 3 (two items and the marker)", n)
		}
	})

	t.Run("an empty queue leaves playback alone", func(t *testing.T) {
		e, fake := queueEnv(t)
		n := len(fake.Commands())
		out := mustClear(t, e)
		if out.Status != "already_empty" || len(out.Removed) != 0 || len(out.Queue.Next) != 0 || !out.Playing {
			t.Fatalf("result %+v", out)
		}
		if got := sentSince(fake, n); len(got) != 0 {
			t.Fatalf("commands sent: %v", got)
		}
	})

	t.Run("a playlist keeps playing and its upcoming items stay", func(t *testing.T) {
		e, fake := playlistEnv(t)
		e.Admin.MustDo(http.MethodPost, "/playback/options", map[string]any{"shuffle": true, "repeat": "context"}, http.StatusNoContent, nil)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		var q queueReadJSON
		e.Admin.MustDo(http.MethodGet, "/playback/queue", nil, http.StatusOK, &q)
		if uriList(q.Next) != "B,C,P1,P2,P3" {
			t.Fatalf("the fake should list the playlist after the queue: %+v", q)
		}
		out := mustClear(t, e)
		if out.Status != "cleared" || uriList(out.Removed) != "B,C" || uriList(out.Queue.Next) != "P1,P2,P3" {
			t.Fatalf("result %+v", out)
		}
		fake.Lock()
		p := fake.Playback
		ctxURI, shuffle, repeat := "", p.ShuffleState, p.RepeatState
		if p.Context != nil {
			ctxURI = p.Context.URI
		}
		fake.Unlock()
		if ctxURI != "spotify:playlist:mix" || !shuffle || repeat != "context" {
			t.Fatalf("context %q shuffle %v repeat %q", ctxURI, shuffle, repeat)
		}
		if uri, ms, _ := progress(t, fake); uri != "spotify:track:A" || ms < 61_000 || ms > 66_000 {
			t.Fatalf("playback %s %d", uri, ms)
		}
		// The playlist goes on after A.
		e.Admin.MustDo(http.MethodPost, "/playback/skip", map[string]any{}, http.StatusNoContent, nil)
		if uri, _, _ := progress(t, fake); uri != "spotify:track:P1" {
			t.Fatalf("after A: %s", uri)
		}
	})

	t.Run("only the playlist's items: nothing is removed and the marker is used up", func(t *testing.T) {
		e, fake := playlistEnv(t)
		out := mustClear(t, e)
		if out.Status != "already_empty" || len(out.Removed) != 0 || uriList(out.Queue.Next) != "P1,P2,P3" {
			t.Fatalf("result %+v", out)
		}
		if uri, ms, _ := progress(t, fake); uri != "spotify:track:A" || ms < 61_000 {
			t.Fatalf("playback %s %d", uri, ms)
		}
		if n := fake.Calls("POST /me/player/next"); n != 1 {
			t.Fatalf("skipped %d times", n)
		}
	})

	t.Run("a queue longer than Spotify shows is refused before any skip", func(t *testing.T) {
		e, fake := playlistEnv(t)
		fake.Lock()
		for i := range 20 {
			fake.World().Queue = append(fake.World().Queue, spotifytest.Track(fmt.Sprintf("Q%02d", i), "Queued", 180_000))
		}
		fake.Unlock()
		out := notCleared(t, clearQueueCall(e), "not_visible")
		if !out.Error.Details.MarkerMayRemain || len(out.Error.Details.Removed) != 0 || !strings.Contains(out.Error.Message, "20 items") {
			t.Fatalf("%+v", out)
		}
		if n := fake.Calls("POST /me/player/next"); n != 0 {
			t.Fatalf("skipped %d times", n)
		}
	})

	t.Run("a queue of exactly 19 is cleared", func(t *testing.T) {
		e, fake := playlistEnv(t)
		fake.Lock()
		for i := range 19 {
			fake.World().Queue = append(fake.World().Queue, spotifytest.Track(fmt.Sprintf("Q%02d", i), "Queued", 180_000))
		}
		fake.Unlock()
		out := mustClear(t, e)
		if out.Status != "cleared" || len(out.Removed) != 19 || uriList(out.Queue.Next) != "P1,P2,P3" {
			t.Fatalf("result %+v", out)
		}
	})

	t.Run("a copy of the playing track already queued is removed like any item", func(t *testing.T) {
		e, _ := playlistEnv(t)
		addToQueue(t, e, "spotify:track:A", "spotify:track:B")
		out := mustClear(t, e)
		if out.Status != "cleared" || uriList(out.Removed) != "A,B" || uriList(out.Queue.Next) != "P1,P2,P3" || out.Note != "" {
			t.Fatalf("result %+v", out)
		}
	})

	t.Run("copies of the playing track where the queue ends are counted as queued, with a note", func(t *testing.T) {
		e, _ := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:A")
		out := mustClear(t, e)
		if out.Status != "cleared" || uriList(out.Removed) != "B,A" || uriList(out.Queue.Next) != "P1,P2,P3" || out.Note == "" {
			t.Fatalf("result %+v", out)
		}
	})

	t.Run("a paused player is paused again at the same position", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B")
		e.Admin.MustDo(http.MethodPost, "/playback/pause", map[string]any{}, http.StatusNoContent, nil)
		out := mustClear(t, e)
		if out.Status != "cleared" || out.Playing || uriList(out.Removed) != "B" {
			t.Fatalf("result %+v", out)
		}
		if uri, ms, playing := progress(t, fake); uri != "spotify:track:A" || playing || ms != 61_000 {
			t.Fatalf("playback %s %d playing=%v", uri, ms, playing)
		}
	})

	t.Run("skips that show late are waited for", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		fake.Lock()
		fake.World().NextLag = 1
		fake.Unlock()
		out := mustClear(t, e)
		if out.Status != "cleared" || uriList(out.Removed) != "B,C" || uriList(out.Queue.Next) != "P1,P2,P3" {
			t.Fatalf("result %+v", out)
		}
	})

	t.Run("no active device", func(t *testing.T) {
		e, fake := controlEnv(t)
		fake.SetDevices()
		fake.SetPlayback(nil)
		r := clearQueueCall(e)
		if r.Status != http.StatusConflict || r.Code != "no_active_device" {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
	})

	t.Run("nothing playing", func(t *testing.T) {
		e, fake := queueEnv(t)
		addToQueue(t, e, "spotify:track:B")
		fake.Lock()
		fake.Playback.Item = nil
		fake.Unlock()
		n := len(fake.Commands())
		r := clearQueueCall(e)
		if r.Status != http.StatusConflict || r.Code != "no_active_device" {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		if got := sentSince(fake, n); len(got) != 0 {
			t.Fatalf("commands sent: %v", got)
		}
	})

	for _, c := range []struct {
		name string
		set  func(p *spotify.Playback)
	}{
		{"a local file", func(p *spotify.Playback) { p.Item.IsLocal = true }},
		{"an ad", func(p *spotify.Playback) { p.CurrentlyPlayingType = "ad" }},
	} {
		t.Run(c.name+" cannot be the marker", func(t *testing.T) {
			e, fake := queueEnv(t)
			addToQueue(t, e, "spotify:track:B")
			fake.Lock()
			it := *fake.Playback.Item
			fake.Playback.Item = &it
			c.set(fake.Playback)
			fake.Unlock()
			n := len(fake.Commands())
			r := clearQueueCall(e)
			if r.Status != http.StatusConflict || r.Code == "queue_not_cleared" || !strings.Contains(string(r.Body), "local file or an ad") {
				t.Fatalf("%d %s", r.Status, r.Body)
			}
			if got := sentSince(fake, n); len(got) != 0 {
				t.Fatalf("commands sent: %v", got)
			}
		})
	}

	t.Run("a device that does not accept commands is refused before anything is sent", func(t *testing.T) {
		e, fake := queueEnv(t)
		addToQueue(t, e, "spotify:track:B")
		fake.Lock()
		dev := *fake.Playback.Device
		dev.IsRestricted = true
		fake.Playback.Device = &dev
		fake.Unlock()
		n := len(fake.Commands())
		if r := clearQueueCall(e); r.Status != http.StatusConflict || r.Code != "device_restricted" {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		if got := sentSince(fake, n); len(got) != 0 {
			t.Fatalf("commands sent: %v", got)
		}
	})

	t.Run("a skip that lands on something else stops the skipping", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		fake.After("POST /me/player/next", func() {
			fake.Lock()
			fake.Playback.Item = spotifytest.Track("X", "Someone else's pick", 150_000)
			fake.Unlock()
		})
		out := notCleared(t, clearQueueCall(e), "unexpected_item")
		if !out.Error.Details.MarkerMayRemain || len(out.Error.Details.Removed) != 0 || !strings.Contains(out.Error.Message, "spotify:track:X") {
			t.Fatalf("%+v", out)
		}
		if n := fake.Calls("POST /me/player/next"); n != 1 {
			t.Fatalf("skipped %d times", n)
		}
	})

	t.Run("a failed read afterwards is not reported as success", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B")
		fake.After("PUT /me/player/seek", func() {
			for range 3 {
				fake.FailNext("GET /me/player/queue", spotifytest.Failure{Status: http.StatusServiceUnavailable, Message: "down"})
			}
		})
		out := notCleared(t, clearQueueCall(e), "read_failed")
		if uriList(out.Error.Details.Removed) != "B" || out.Error.Details.MarkerMayRemain || !strings.Contains(out.Error.Message, "not confirmed") {
			t.Fatalf("%+v", out)
		}
	})

	t.Run("a skip Spotify refuses stops with what was done", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		fake.After("POST /me/player/next", func() {
			fake.After("POST /me/player/next", nil)
			fake.FailNext("POST /me/player/next", spotifytest.Failure{Status: http.StatusTooManyRequests, RetryAfter: 1, Message: "slow down"})
		})
		out := notCleared(t, clearQueueCall(e), "skip_failed")
		if uriList(out.Error.Details.Removed) != "" || !out.Error.Details.MarkerMayRemain || !strings.Contains(out.Error.Message, "Song B") {
			t.Fatalf("%+v", out)
		}
	})

	t.Run("the tracker records no play for the skipped items", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		var now nowJSON
		e.Admin.MustDo(http.MethodPost, "/playback/poll", nil, http.StatusOK, &now)
		if now.Play == nil || now.Track == nil || now.Track.Name != "Song A" {
			t.Fatalf("before %+v", now)
		}
		playID := now.Play.ID
		// A poll between the skips sees nothing new: the tracker is held.
		polls := 0
		fake.After("POST /me/player/next", func() {
			polls++
			var mid nowJSON
			e.Admin.MustDo(http.MethodPost, "/playback/poll", nil, http.StatusOK, &mid)
			if mid.Track == nil || mid.Track.Name != "Song A" {
				t.Errorf("a poll during the clear saw %+v", mid.Track)
			}
		})
		mustClear(t, e)
		fake.After("POST /me/player/next", nil)
		if polls != 3 {
			t.Fatalf("%d polls", polls)
		}
		e.Clock.Advance(time.Second)
		e.Admin.MustDo(http.MethodPost, "/playback/poll", nil, http.StatusOK, &now)
		if now.Play == nil || now.Play.ID != playID || now.Track.Name != "Song A" {
			t.Fatalf("after %+v (play %s)", now, playID)
		}
		if e.App.Svc.Tracker.Poller.Held() {
			t.Fatal("still held")
		}
	})
}

func TestClearQueueOverMCP(t *testing.T) {
	e, _ := playlistEnv(t)
	addToQueue(t, e, "spotify:track:B")
	cs := mcpSession(t, e, e.CreateToken("agent", false, auth.PermPlaybackRead, auth.PermPlaybackControl))
	var out clearJSON
	callTool(t, cs, "clear_queue", map[string]any{}, &out)
	if out.Status != "cleared" || uriList(out.Removed) != "B" || uriList(out.Queue.Next) != "P1,P2,P3" {
		t.Fatalf("%+v", out)
	}
	var q queueReadJSON
	callTool(t, cs, "get_queue", map[string]any{}, &q)
	if uriList(q.Next) != "P1,P2,P3" {
		t.Fatalf("get_queue %+v", q)
	}
}

func setItem(fake *spotifytest.Fake, id string) func() {
	return func() {
		fake.Lock()
		fake.Playback.Item = spotifytest.Track(id, "Someone else's pick", 150_000)
		fake.Unlock()
	}
}

func TestClearQueueStops(t *testing.T) {
	t.Run("the position takes the time the item played until the first skip", func(t *testing.T) {
		e, fake := playlistEnv(t)
		e.App.Svc.Player.QueueChecks = []time.Duration{250 * time.Millisecond, 250 * time.Millisecond, 250 * time.Millisecond}
		addToQueue(t, e, "spotify:track:B")
		mustClear(t, e)
		if _, ms, _ := progress(t, fake); ms < 61_250 {
			t.Fatalf("the heard time was not added: %d", ms)
		}
	})

	t.Run("the item changing while the queue is read changes nothing", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B")
		fake.After("GET /me/player", setItem(fake, "X"))
		n := len(fake.Commands())
		out := notCleared(t, clearQueueCall(e), "playback_moved")
		if out.Error.Details.MarkerMayRemain || len(out.Error.Details.Removed) != 0 {
			t.Fatalf("%+v", out)
		}
		if got := sentSince(fake, n); len(got) != 0 {
			t.Fatalf("commands sent: %v", got)
		}
	})

	t.Run("the item changing after the marker was queued stops before any skip", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B")
		fake.After("POST /me/player/queue", setItem(fake, "X"))
		out := notCleared(t, clearQueueCall(e), "playback_moved")
		if !out.Error.Details.MarkerMayRemain || fake.Calls("POST /me/player/next") != 0 {
			t.Fatalf("%+v", out)
		}
		if !strings.Contains(out.Error.Message, "may still be in the queue") || strings.Contains(out.Error.Message, "is still in the queue") {
			t.Fatal(out.Error.Message)
		}
	})

	t.Run("a queue that is not the expected one afterwards is not confirmed", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B")
		fake.After("PUT /me/player/seek", setItem(fake, "X"))
		out := notCleared(t, clearQueueCall(e), "not_confirmed")
		if uriList(out.Error.Details.Removed) != "B" || out.Error.Details.MarkerMayRemain || out.Error.Details.Queue == nil {
			t.Fatalf("%+v", out)
		}
	})

	t.Run("a seek Spotify refuses is reported with what was done", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B")
		fake.FailNext("PUT /me/player/seek", spotifytest.Failure{Status: http.StatusBadRequest, Message: "no"})
		out := notCleared(t, clearQueueCall(e), "skip_failed")
		if uriList(out.Error.Details.Removed) != "B" || !strings.Contains(out.Error.Message, "plays from its start") {
			t.Fatalf("%+v", out)
		}
	})

	t.Run("a pause Spotify refuses is reported with what was done", func(t *testing.T) {
		e, fake := playlistEnv(t)
		e.Admin.MustDo(http.MethodPost, "/playback/pause", map[string]any{}, http.StatusNoContent, nil)
		addToQueue(t, e, "spotify:track:B")
		fake.FailNext("PUT /me/player/pause", spotifytest.Failure{Status: http.StatusBadRequest, Message: "no"})
		out := notCleared(t, clearQueueCall(e), "skip_failed")
		if uriList(out.Error.Details.Removed) != "B" || !strings.Contains(out.Error.Message, "could not be paused") {
			t.Fatalf("%+v", out)
		}
	})

	t.Run("a first skip that lands elsewhere is stopped and paused again", func(t *testing.T) {
		e, fake := playlistEnv(t)
		e.Admin.MustDo(http.MethodPost, "/playback/pause", map[string]any{}, http.StatusNoContent, nil)
		addToQueue(t, e, "spotify:track:B")
		fake.After("POST /me/player/next", setItem(fake, "X"))
		pauses := fake.Calls("PUT /me/player/pause")
		out := notCleared(t, clearQueueCall(e), "unexpected_item")
		d := out.Error.Details
		if len(d.Removed) != 0 || !d.MarkerMayRemain || d.Queue == nil {
			t.Fatalf("%+v", out)
		}
		m := out.Error.Message
		if !strings.Contains(m, "spotify:track:X") || !strings.Contains(m, "spotify:track:A") || !strings.Contains(m, "was stopped at 1:01") || !strings.Contains(m, "is now the current item (paused)") {
			t.Fatal(m)
		}
		if fake.Calls("PUT /me/player/pause") != pauses+1 {
			t.Fatal("not paused again")
		}
	})

	t.Run("a refused first skip moves nothing: no extra pause, no stop message", func(t *testing.T) {
		e, fake := playlistEnv(t)
		e.Admin.MustDo(http.MethodPost, "/playback/pause", map[string]any{}, http.StatusNoContent, nil)
		addToQueue(t, e, "spotify:track:B")
		fake.FailNext("POST /me/player/next", spotifytest.Failure{Status: http.StatusBadRequest, Message: "no"})
		pauses := fake.Calls("PUT /me/player/pause")
		out := notCleared(t, clearQueueCall(e), "skip_failed")
		if len(out.Error.Details.Removed) != 0 || !out.Error.Details.MarkerMayRemain || strings.Contains(out.Error.Message, "was stopped") {
			t.Fatalf("%+v", out)
		}
		if fake.Calls("PUT /me/player/pause") != pauses {
			t.Fatal("paused again although nothing moved")
		}
		if uri, _, playing := progress(t, fake); uri != "spotify:track:A" || playing {
			t.Fatalf("playback %s playing=%v", uri, playing)
		}
	})

	t.Run("a stop after a skip says what plays now and pauses a paused player again", func(t *testing.T) {
		e, fake := playlistEnv(t)
		e.Admin.MustDo(http.MethodPost, "/playback/pause", map[string]any{}, http.StatusNoContent, nil)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		fake.After("POST /me/player/next", func() {
			fake.After("POST /me/player/next", nil)
			fake.FailNext("POST /me/player/next", spotifytest.Failure{Status: http.StatusBadRequest, Message: "no"})
		})
		pauses := fake.Calls("PUT /me/player/pause")
		out := notCleared(t, clearQueueCall(e), "skip_failed")
		d := out.Error.Details
		if uriList(d.Removed) != "" || !d.MarkerMayRemain || d.Queue == nil || d.Queue.Current == nil || d.Queue.Current.URI != "spotify:track:B" {
			t.Fatalf("%+v", out)
		}
		if !strings.Contains(out.Error.Message, "spotify:track:B") || !strings.Contains(out.Error.Message, "spotify:track:A") || !strings.Contains(out.Error.Message, "was stopped at 1:01") {
			t.Fatal(out.Error.Message)
		}
		if fake.Calls("PUT /me/player/pause") != pauses+1 {
			t.Fatal("not paused again")
		}
		if _, _, playing := progress(t, fake); playing {
			t.Fatal("still playing")
		}
	})
}
