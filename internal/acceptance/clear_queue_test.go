package acceptance_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
)

type clearJSON struct {
	Status  string `json:"status"`
	Removed []struct {
		URI string `json:"uri"`
	} `json:"removed"`
	Queue struct {
		Current *struct {
			URI string `json:"uri"`
		} `json:"current"`
		Next []struct {
			URI string `json:"uri"`
		} `json:"next"`
	} `json:"queue"`
	Playing bool `json:"is_playing"`
}

func clearQueueCall(e *apptest.Env) *apptest.Response {
	return e.Admin.Do(http.MethodDelete, "/playback/queue", nil)
}

func TestClearQueue(t *testing.T) {
	t.Run("a queue with items is cleared and the track keeps playing", func(t *testing.T) {
		e, fake := queueEnv(t)
		e.Admin.MustDo(http.MethodPost, "/playback/seek", map[string]any{"position_ms": 61_000}, http.StatusNoContent, nil)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		var out clearJSON
		e.Admin.MustDo(http.MethodDelete, "/playback/queue", nil, http.StatusOK, &out)
		if out.Status != "cleared" || len(out.Removed) != 2 || out.Removed[0].URI != "spotify:track:B" || out.Removed[1].URI != "spotify:track:C" {
			t.Fatalf("result %+v", out)
		}
		if out.Queue.Current == nil || out.Queue.Current.URI != "spotify:track:A" || len(out.Queue.Next) != 0 || !out.Playing {
			t.Fatalf("queue %+v", out)
		}
		// get_queue agrees, and the position was kept (a little later, never earlier).
		var q struct {
			Next []any `json:"next"`
		}
		e.Admin.MustDo(http.MethodGet, "/playback/queue", nil, http.StatusOK, &q)
		if len(q.Next) != 0 {
			t.Fatalf("get_queue %+v", q)
		}
		fake.Lock()
		defer fake.Unlock()
		if p := fake.Playback; p == nil || !p.IsPlaying || p.Item.URI != "spotify:track:A" || p.ProgressMS == nil || *p.ProgressMS < 61_000 || *p.ProgressMS > 70_000 {
			t.Fatalf("playback %+v", p)
		}
		if len(fake.World().Queue) != 0 {
			t.Fatal("fake queue not empty")
		}
	})

	t.Run("an empty queue leaves playback alone", func(t *testing.T) {
		e, fake := queueEnv(t)
		var out clearJSON
		e.Admin.MustDo(http.MethodDelete, "/playback/queue", nil, http.StatusOK, &out)
		if out.Status != "already_empty" || len(out.Removed) != 0 || len(out.Queue.Next) != 0 || !out.Playing {
			t.Fatalf("result %+v", out)
		}
		if n := fake.Calls("PUT /me/player/play"); n != 1 { // the one that started track A
			t.Fatalf("play called %d times", n)
		}
	})

	t.Run("a paused player stays paused", func(t *testing.T) {
		e, fake := queueEnv(t)
		addToQueue(t, e, "spotify:track:B")
		e.Admin.MustDo(http.MethodPost, "/playback/pause", map[string]any{}, http.StatusNoContent, nil)
		var out clearJSON
		e.Admin.MustDo(http.MethodDelete, "/playback/queue", nil, http.StatusOK, &out)
		if out.Status != "cleared" || out.Playing {
			t.Fatalf("result %+v", out)
		}
		fake.Lock()
		defer fake.Unlock()
		if fake.Playback.IsPlaying {
			t.Fatal("playing again")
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
		r := clearQueueCall(e)
		if r.Status != http.StatusConflict {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		if n := fake.Calls("PUT /me/player/play"); n != 1 {
			t.Fatalf("play called again: %d", n)
		}
	})

	t.Run("a client that keeps its queue is reported, not claimed cleared", func(t *testing.T) {
		e, fake := queueEnv(t)
		fake.Lock()
		fake.World().KeepQueueOnPlay = true
		fake.Unlock()
		addToQueue(t, e, "spotify:track:B")
		r := clearQueueCall(e)
		if r.Status != http.StatusConflict || r.Code != "queue_not_cleared" {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		var out struct {
			Error struct {
				Details struct {
					Remaining []struct {
						URI string `json:"uri"`
					} `json:"remaining"`
				} `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal(r.Body, &out); err != nil || len(out.Error.Details.Remaining) != 1 || out.Error.Details.Remaining[0].URI != "spotify:track:B" {
			t.Fatalf("%v %s", err, r.Body)
		}
	})

	t.Run("a device that does not accept commands", func(t *testing.T) {
		e, fake := queueEnv(t)
		addToQueue(t, e, "spotify:track:B")
		fake.Lock()
		fake.Playback.Device.IsRestricted = true
		fake.Unlock()
		if r := clearQueueCall(e); r.Status != http.StatusConflict || r.Code != "device_restricted" {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
	})
}

func TestClearQueueOverMCP(t *testing.T) {
	e, _ := queueEnv(t)
	addToQueue(t, e, "spotify:track:B")
	cs := mcpSession(t, e, e.CreateToken("agent", false, auth.PermPlaybackRead, auth.PermPlaybackControl))
	var out clearJSON
	callTool(t, cs, "clear_queue", map[string]any{}, &out)
	if out.Status != "cleared" || len(out.Removed) != 1 || len(out.Queue.Next) != 0 {
		t.Fatalf("%+v", out)
	}
	var q struct {
		Next []any `json:"next"`
	}
	callTool(t, cs, "get_queue", map[string]any{}, &q)
	if len(q.Next) != 0 {
		t.Fatalf("get_queue %+v", q)
	}
}
