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
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

// restoreDetails reads what a failed play next says about the items it removed.
type restoreJSON struct {
	Error struct {
		Message string `json:"message"`
		Details struct {
			NotRestored []uriJSON `json:"not_restored"`
			MayBeQueued []uriJSON `json:"may_be_queued"`
		} `json:"details"`
	} `json:"error"`
}

func restoreDetails(t *testing.T, r *apptest.Response) restoreJSON {
	t.Helper()
	var out restoreJSON
	if err := json.Unmarshal(r.Body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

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
		r := playNextCall(e, "spotify:track:B")
		var out nextJSON
		if r.Status != http.StatusOK || json.Unmarshal(r.Body, &out) != nil {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		if out.Status != "queued" || queuedList(out.Items) != "B" || len(out.Restored) != 0 || uriList(out.Queue.Next) != "B" {
			t.Fatalf("%+v", out)
		}
		// restored is an empty list for position next, not null and not absent.
		if !strings.Contains(string(r.Body), `"restored":[]`) {
			t.Fatalf("%s", r.Body)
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

	t.Run("a queue of 20 is refused: nothing is skipped and only the marker is added", func(t *testing.T) {
		e, fake := playlistEnv(t)
		fake.Lock()
		for i := range 20 {
			fake.World().Queue = append(fake.World().Queue, spotifytest.Track(fmt.Sprintf("Q%02d", i), "Queued", 180_000))
		}
		fake.Unlock()
		adds := fake.Calls("POST /me/player/queue")
		r := playNextCall(e, "spotify:track:D")
		out := notCleared(t, r, "not_visible")
		if !strings.Contains(out.Error.Message, "skipped nothing and added nothing but the marker (a copy of the playing track that may still be queued)") ||
			!strings.Contains(out.Error.Message, "position end") || len(out.Error.Details.Removed) != 0 || !out.Error.Details.MarkerMayRemain {
			t.Fatalf("%+v", out)
		}
		var raw struct {
			Error struct {
				Details struct {
					NotQueued []string `json:"not_queued"`
				} `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal(r.Body, &raw); err != nil || len(raw.Error.Details.NotQueued) != 1 || raw.Error.Details.NotQueued[0] != "spotify:track:D" {
			t.Fatalf("%v %s", err, r.Body)
		}
		if n := fake.Calls("POST /me/player/next"); n != 0 {
			t.Fatalf("skipped %d times", n)
		}
		if n := fake.Calls("POST /me/player/queue") - adds; n != 1 {
			t.Fatalf("%d adds, want only the marker", n)
		}
	})

	t.Run("a long playlist behind 12 queued items: every item is confirmed by position", func(t *testing.T) {
		e, fake := controlEnv(t)
		e.App.Svc.Player.QueueChecks = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
		uris := []string{"spotify:track:A"}
		for i := 1; i <= 30; i++ {
			uris = append(uris, fmt.Sprintf("spotify:track:P%02d", i))
		}
		fake.AddPlaylist("long", "Long", "", uris...)
		e.Admin.MustDo(http.MethodPost, "/playback/play", map[string]any{"context_uri": "spotify:playlist:long"}, http.StatusNoContent, nil)
		var old []string
		for i := range 12 {
			old = append(old, fmt.Sprintf("spotify:track:Q%02d", i))
		}
		addToQueue(t, e, old...)
		out := mustPlayNext(t, e, "spotify:track:D", "spotify:track:E")
		if out.Status != "queued" || len(out.Items) != 2 || len(out.Restored) != 12 {
			t.Fatalf("%+v", out)
		}
		for _, it := range append(out.Items, out.Restored...) {
			if !it.Confirmed {
				t.Fatalf("not confirmed: %+v", it)
			}
		}
		want := "D,E,Q00,Q01,Q02,Q03,Q04,Q05,Q06,Q07,Q08,Q09,Q10,Q11,P01,P02,P03,P04,P05,P06"
		if got := uriList(out.Queue.Next); got != want {
			t.Fatalf("queue %s", got)
		}
	})

	t.Run("items behind the 20 Spotify shows are accepted_unverified, not failed", func(t *testing.T) {
		e, fake := playlistEnv(t)
		var old []string
		for i := range 15 {
			old = append(old, fmt.Sprintf("spotify:track:Q%02d", i))
		}
		addToQueue(t, e, old...)
		var news []string
		for i := range 8 {
			news = append(news, fmt.Sprintf("spotify:track:N%d", i))
		}
		out := mustPlayNext(t, e, news...)
		if out.Status != "accepted_unverified" || len(out.Queue.Next) != 20 || out.Queue.Next[0].URI != "spotify:track:N0" || out.Queue.Next[8].URI != "spotify:track:Q00" {
			t.Fatalf("%+v", out)
		}
		last := out.Restored[len(out.Restored)-1]
		if last.Confirmed || last.Reason != "beyond_window" || !out.Restored[0].Confirmed {
			t.Fatalf("%+v", out.Restored)
		}
		_ = fake
	})

	t.Run("an item dropped before a found one is missing, not beyond the window", func(t *testing.T) {
		e, fake := playlistEnv(t)
		var old []string
		for i := range 15 {
			old = append(old, fmt.Sprintf("spotify:track:Q%02d", i))
		}
		addToQueue(t, e, old...)
		n3 := spotifytest.Track("N3", "Dropped", 200_000)
		no := false
		n3.IsPlayable = &no
		fake.AddTracks(n3)
		// The check before the clear sees it as playable; Spotify then drops it.
		fake.Handle("GET /tracks/N3", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"N3","uri":"spotify:track:N3","type":"track","name":"N3","is_playable":true}`))
		})
		var news []string
		for i := range 8 {
			news = append(news, fmt.Sprintf("spotify:track:N%d", i))
		}
		r := playNextCall(e, news...)
		out := queueError(t, r, http.StatusConflict, "queue_not_confirmed")
		for _, it := range out.Error.Details.Items {
			if it.URI == "spotify:track:N3" && (it.Reason == "accepted_unverified" || it.Reason == "beyond_window" || it.Confirmed) {
				t.Fatalf("N3 %+v: %s", it, r.Body)
			}
		}
		if len(out.Error.Details.Items) < 4 || out.Error.Details.Items[3].Reason == "" {
			t.Fatalf("%s", r.Body)
		}
	})

	t.Run("a 429 on an add stops the remaining adds and names the queue as not restored", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		base := fake.Calls("POST /me/player/queue")
		fake.After("POST /me/player/queue", func() {
			if fake.Calls("POST /me/player/queue") == base+1 {
				fake.FailNext("POST /me/player/queue", spotifytest.Failure{Status: http.StatusTooManyRequests, Message: "slow down"})
			}
		})
		r := playNextCall(e, "spotify:track:D")
		if r.Status != http.StatusTooManyRequests {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		fake.After("POST /me/player/queue", nil)
		// Only the marker and the refused add were sent.
		if n := fake.Calls("POST /me/player/queue") - base; n != 2 {
			t.Fatalf("%d adds, want 2", n)
		}
		raw := restoreDetails(t, r)
		if got := uriList(raw.Error.Details.NotRestored); got != "B,C" {
			t.Fatalf("not restored %q: %s", got, r.Body)
		}
		if !strings.Contains(string(r.Body), `"may_be_queued":[]`) {
			t.Fatalf("may_be_queued is not []: %s", r.Body)
		}
	})

	t.Run("a new track Spotify cannot find is refused before anything is changed", func(t *testing.T) {
		for _, status := range []int{http.StatusNotFound, http.StatusBadRequest} {
			e, fake := playlistEnv(t)
			addToQueue(t, e, "spotify:track:B")
			fake.Handle("GET /tracks/GONE", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"error":{"status":0,"message":"Non existing id"}}`))
			})
			adds := fake.Calls("POST /me/player/queue")
			r := playNextCall(e, "spotify:track:GONE")
			if r.Status != http.StatusUnprocessableEntity || !strings.Contains(string(r.Body), "was not found on Spotify") {
				t.Fatalf("%d: %d %s", status, r.Status, r.Body)
			}
			if fake.Calls("POST /me/player/next") != 0 || fake.Calls("POST /me/player/queue") != adds {
				t.Fatalf("%d: something was changed", status)
			}
		}
	})

	t.Run("device_id of another device is refused before anything is changed", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B")
		adds := fake.Calls("POST /me/player/queue")
		r := e.Admin.Do(http.MethodPost, "/playback/queue", map[string]any{"uris": []string{"spotify:track:D"}, "position": "next", "device_id": "some-other-device"})
		if r.Status != http.StatusConflict || !strings.Contains(string(r.Body), "playing device") {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		if fake.Calls("POST /me/player/next") != 0 || fake.Calls("POST /me/player/queue") != adds {
			t.Fatal("something was changed")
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

	t.Run("a failed re-add still puts back the rest and names only the one that is missing", func(t *testing.T) {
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
		raw := restoreDetails(t, r)
		if got := uriList(raw.Error.Details.NotRestored); got != "C" || len(raw.Error.Details.MayBeQueued) != 0 {
			t.Fatalf("not restored %q: %s", got, r.Body)
		}
		if !strings.Contains(raw.Error.Message, "not put back") || len(out.Error.Details.Items) != 4 {
			t.Fatalf("%s", r.Body)
		}
		// D was still added after C failed.
		fake.After("POST /me/player/queue", nil)
		if got := currentQueue(t, e); got != "E,B,D,P1,P2,P3" {
			t.Fatalf("queue %s", got)
		}
	})

	t.Run("a refused new item still puts the whole queue back", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		// Adds: the marker, then the new item D (the second), which is refused.
		base := fake.Calls("POST /me/player/queue")
		fake.After("POST /me/player/queue", func() {
			if fake.Calls("POST /me/player/queue") == base+1 {
				fake.FailNext("POST /me/player/queue", spotifytest.Failure{Status: http.StatusBadRequest, Message: "no"})
			}
		})
		r := playNextCall(e, "spotify:track:D")
		refused := queueError(t, r, http.StatusUnprocessableEntity, "spotify_rejected")
		if len(refused.Error.Details.Items) != 3 || refused.Error.Details.Items[0].Reason != "spotify_error" || !strings.Contains(refused.Error.Details.Items[0].Message, "Spotify refused the add") {
			t.Fatalf("%s", r.Body)
		}
		raw := restoreDetails(t, r)
		if len(raw.Error.Details.NotRestored) != 0 || len(raw.Error.Details.MayBeQueued) != 0 || !strings.Contains(raw.Error.Message, "put back") {
			t.Fatalf("%s", r.Body)
		}
		fake.After("POST /me/player/queue", nil)
		if got := currentQueue(t, e); got != "B,C,P1,P2,P3" {
			t.Fatalf("queue %s", got)
		}
	})

	t.Run("a new track that cannot play is refused before the queue is touched", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		locked := spotifytest.Track("U", "Locked", 200_000)
		no := false
		locked.IsPlayable = &no
		fake.AddTracks(locked)
		adds := fake.Calls("POST /me/player/queue")
		r := playNextCall(e, "spotify:track:D", "spotify:track:U")
		if r.Status != http.StatusConflict || r.Code != "not_playable" || !strings.Contains(string(r.Body), "nothing was changed") {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		if n := fake.Calls("POST /me/player/next"); n != 0 || fake.Calls("POST /me/player/queue") != adds {
			t.Fatalf("changed: %d skips, %d adds", n, fake.Calls("POST /me/player/queue")-adds)
		}
		if got := currentQueue(t, e); got != "B,C,P1,P2,P3" {
			t.Fatalf("queue %s", got)
		}
	})

	t.Run("a restored item that is dropped is named, one that is not seen is only possibly queued", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		// Once the new item D is in, B can no longer play and Spotify drops C silently.
		base := fake.Calls("POST /me/player/queue")
		fake.Handle("GET /tracks/B", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"B","uri":"spotify:track:B","type":"track","name":"Song B","is_playable":false,"restrictions":{"reason":"market"}}`))
		})
		fake.After("POST /me/player/queue", func() {
			if fake.Calls("POST /me/player/queue") == base+1 {
				no := false
				fake.Lock()
				for _, it := range fake.World().Catalog {
					if it.URI == "spotify:track:B" {
						it.IsPlayable = &no
					}
				}
				fake.Unlock()
			}
		})
		r := playNextCall(e, "spotify:track:D")
		queueError(t, r, http.StatusConflict, "queue_not_confirmed")
		raw := restoreDetails(t, r)
		if got := uriList(raw.Error.Details.NotRestored); got != "B" || len(raw.Error.Details.MayBeQueued) != 0 {
			t.Fatalf("%s", r.Body)
		}
		// Now C is accepted but dropped by an idle-looking device: not seen, so only possibly queued.
		e2, fake2 := playlistEnv(t)
		addToQueue(t, e2, "spotify:track:B", "spotify:track:C")
		base = fake2.Calls("POST /me/player/queue")
		fake2.After("POST /me/player/queue", func() {
			if fake2.Calls("POST /me/player/queue") == base+1 {
				fake2.Lock()
				fake2.World().DropQueueAdds = true
				fake2.Unlock()
			}
		})
		r = playNextCall(e2, "spotify:track:D")
		queueError(t, r, http.StatusConflict, "queue_not_confirmed")
		raw = restoreDetails(t, r)
		if len(raw.Error.Details.NotRestored) != 0 || uriList(raw.Error.Details.MayBeQueued) != "B,C" || !strings.Contains(raw.Error.Message, "may be queued") || strings.Contains(raw.Error.Message, "not put back") {
			t.Fatalf("%s", r.Body)
		}
	})

	t.Run("a stop during the clear says the new item was not queued", func(t *testing.T) {
		e, fake := playlistEnv(t)
		addToQueue(t, e, "spotify:track:B", "spotify:track:C")
		fake.FailNext("POST /me/player/next", spotifytest.Failure{Status: http.StatusBadGateway, Message: "boom"})
		adds := fake.Calls("POST /me/player/queue")
		r := playNextCall(e, "spotify:track:D")
		notCleared(t, r, "skip_failed")
		var raw struct {
			Error struct {
				Message string `json:"message"`
				Details struct {
					NotQueued []string `json:"not_queued"`
				} `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal(r.Body, &raw); err != nil || len(raw.Error.Details.NotQueued) != 1 || !strings.Contains(raw.Error.Message, "NOT queued") {
			t.Fatalf("%v %s", err, r.Body)
		}
		if n := fake.Calls("POST /me/player/queue") - adds; n != 1 {
			t.Fatalf("%d adds, want only the marker", n)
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
