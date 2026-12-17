package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

type nextJSON struct {
	Status   string        `json:"status"`
	Items    []queuedJSON  `json:"items"`
	Restored []queuedJSON  `json:"restored"`
	Queue    queueReadJSON `json:"queue"`
}

func playNextCall(e *apptest.Env, uris ...string) *apptest.Response {
	return e.Admin.Do(http.MethodPost, "/playback/queue", map[string]any{"uris": uris, "position": "next"})
}

func mustPlayNext(t *testing.T, e *apptest.Env, uris ...string) nextJSON {
	t.Helper()
	r := playNextCall(e, uris...)
	if r.Status != http.StatusOK {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	var out nextJSON
	if err := json.Unmarshal(r.Body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func queuedList(in []queuedJSON) string {
	var s []string
	for _, u := range in {
		s = append(s, strings.TrimPrefix(u.URI, "spotify:track:"))
	}
	return strings.Join(s, ",")
}

func currentQueue(t *testing.T, e *apptest.Env) string {
	t.Helper()
	var q queueReadJSON
	e.Admin.MustDo(http.MethodGet, "/playback/queue", nil, http.StatusOK, &q)
	return uriList(q.Next)
}

func TestPlayNext(t *testing.T) {
	t.Run("an empty queue is a plain add", func(t *testing.T) {
		e, fake := queueEnv(t)
		out := mustPlayNext(t, e, "spotify:track:B")
		if out.Status != "queued" || queuedList(out.Items) != "B" || len(out.Restored) != 0 || uriList(out.Queue.Next) != "B" {
			t.Fatalf("%+v", out)
		}
		if n := fake.Calls("POST /me/player/next"); n != 0 {
			t.Fatalf("skipped %d times", n)
		}
		if n := fake.Calls("POST /me/player/queue"); n != 1 {
			t.Fatalf("%d adds", n)
		}
	})

	t.Run("the new items come first, then the old ones in order", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		out := mustPlayNext(t, e, "spotify:track:D")
		if out.Status != "queued" || queuedList(out.Items) != "D" || queuedList(out.Restored) != "B,C" {
			t.Fatalf("%+v", out)
		}
		if uriList(out.Queue.Next) != "D,B,C,P1,P2,P3" || out.Queue.Current == nil || out.Queue.Current.URI != "spotify:track:A" {
			t.Fatalf("queue %+v", out.Queue)
		}
		if got := currentQueue(t, e); got != "D,B,C,P1,P2,P3" {
			t.Fatalf("get_queue %s", got)
		}
		// A keeps playing at its position and the playlist is still its context.
		if uri, ms, playing := progress(t, fake); uri != "spotify:track:A" || !playing || ms < 61_000 || ms > 66_000 {
			t.Fatalf("playback %s %d %v", uri, ms, playing)
		}
		fake.Lock()
		ctxURI := ""
		if p := fake.Playback; p.Context != nil {
			ctxURI = p.Context.URI
		}
		fake.Unlock()
		if ctxURI != "spotify:playlist:mix" {
			t.Fatalf("context %q", ctxURI)
		}
	})

	t.Run("several new items keep their order", func(t *testing.T) {
		e, _ := queueEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		out := mustPlayNext(t, e, "spotify:track:D", "spotify:track:E", "spotify:track:F")
		if queuedList(out.Items) != "D,E,F" || queuedList(out.Restored) != "B,C" || uriList(out.Queue.Next) != "D,E,F,B,C" {
			t.Fatalf("%+v", out)
		}
	})

	t.Run("a playlist's items only: the new item goes before them", func(t *testing.T) {
		e, _ := playlistEnv(t)
		out := mustPlayNext(t, e, "spotify:track:D")
		if uriList(out.Queue.Next) != "D,P1,P2,P3" || len(out.Restored) != 0 {
			t.Fatalf("%+v", out)
		}
	})

	t.Run("a queue of 20 is refused and nothing is skipped or added", func(t *testing.T) {
		e, fake := playlistEnv(t)
		fake.Lock()
		for i := range 20 {
			fake.World().Queue = append(fake.World().Queue, spotifytest.Track(fmt.Sprintf("Q%02d", i), "Queued", 180_000))
		}
		fake.Unlock()
		out := notCleared(t, playNextCall(e, "spotify:track:D"), "not_visible")
		if !strings.Contains(out.Error.Message, "position end") || len(out.Error.Details.Removed) != 0 {
			t.Fatalf("%+v", out)
		}
		if n := fake.Calls("POST /me/player/next"); n != 0 {
			t.Fatalf("skipped %d times", n)
		}
	})

	t.Run("a queue of 19 is accepted", func(t *testing.T) {
		e, fake := playlistEnv(t)
		fake.Lock()
		for i := range 19 {
			fake.World().Queue = append(fake.World().Queue, spotifytest.Track(fmt.Sprintf("Q%02d", i), "Queued", 180_000))
		}
		fake.Unlock()
		out := mustPlayNext(t, e, "spotify:track:D")
		if len(out.Restored) != 19 || out.Queue.Next[0].URI != "spotify:track:D" || out.Queue.Next[1].URI != "spotify:track:Q00" {
			t.Fatalf("%+v", out)
		}
	})

	t.Run("a failed re-add names the items that were not put back", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C", "spotify:track:D")
		// Adds: the marker, E, then B, C, D. The add of C (the fourth) is refused.
		base := fake.Calls("POST /me/player/queue")
		fake.After("POST /me/player/queue", func() {
			if fake.Calls("POST /me/player/queue") == base+3 {
				fake.FailNext("POST /me/player/queue", spotifytest.Failure{Status: http.StatusBadRequest, Message: "no"})
			}
		})
		r := playNextCall(e, "spotify:track:E")
		out := queueError(t, r, http.StatusUnprocessableEntity, "spotify_rejected")
		var raw struct {
			Error struct {
				Message string `json:"message"`
				Details struct {
					NotRestored []uriJSON `json:"not_restored"`
				} `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal(r.Body, &raw); err != nil {
			t.Fatal(err)
		}
		if got := uriList(raw.Error.Details.NotRestored); got != "C,D" {
			t.Fatalf("not restored %q: %s", got, r.Body)
		}
		if !strings.Contains(raw.Error.Message, "not put back") || len(out.Error.Details.Items) != 4 {
			t.Fatalf("%s", r.Body)
		}
		// What is queued now is what was confirmed: E and B.
		fake.After("POST /me/player/queue", nil)
		if got := currentQueue(t, e); got != "E,B,P1,P2,P3" {
			t.Fatalf("queue %s", got)
		}
	})

	t.Run("a paused player stays paused", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B")
		e.Admin.MustDo(http.MethodPost, "/playback/pause", map[string]any{}, http.StatusNoContent, nil)
		out := mustPlayNext(t, e, "spotify:track:D")
		if uriList(out.Queue.Next) != "D,B,P1,P2,P3" {
			t.Fatalf("%+v", out)
		}
		if uri, ms, playing := progress(t, fake); uri != "spotify:track:A" || playing || ms != 61_000 {
			t.Fatalf("playback %s %d playing=%v", uri, ms, playing)
		}
	})

	t.Run("the tracker keeps one play", func(t *testing.T) {
		e, _ := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		var now nowJSON
		e.Admin.MustDo(http.MethodPost, "/playback/poll", nil, http.StatusOK, &now)
		if now.Play == nil {
			t.Fatalf("before %+v", now)
		}
		playID := now.Play.ID
		mustPlayNext(t, e, "spotify:track:D")
		e.Admin.MustDo(http.MethodPost, "/playback/poll", nil, http.StatusOK, &now)
		if now.Play == nil || now.Play.ID != playID || now.Track.Name != "Song A" {
			t.Fatalf("after %+v (play %s)", now, playID)
		}
		if e.App.Svc.Tracker.Poller.Held() {
			t.Fatal("still held")
		}
	})

	t.Run("end is the default and a bad position is refused", func(t *testing.T) {
		e, _ := queueEnv(t)
		addToQueue(t, e, "spotify:track:B")
		if r := e.Admin.Do(http.MethodPost, "/playback/queue", map[string]any{"uris": []string{"spotify:track:C"}, "position": "end"}); r.Status != http.StatusOK {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		if got := currentQueue(t, e); got != "B,C" {
			t.Fatalf("queue %s", got)
		}
		if r := e.Admin.Do(http.MethodPost, "/playback/queue", map[string]any{"uris": []string{"spotify:track:C"}, "position": "middle"}); r.Status < 400 || r.Status >= 500 {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
	})
}

func TestPlayNextOverMCP(t *testing.T) {
	e, _ := playlistEnv(t)
	addToQueue(t, e, "spotify:track:B")
	cs := mcpSession(t, e, e.CreateToken("agent", false, auth.PermPlaybackRead, auth.PermPlaybackControl))
	var out nextJSON
	callTool(t, cs, "add_to_queue", map[string]any{"body": map[string]any{"uris": []string{"spotify:track:D"}, "position": "next"}}, &out)
	if uriList(out.Queue.Next) != "D,B,P1,P2,P3" {
		t.Fatalf("%+v", out)
	}
}
