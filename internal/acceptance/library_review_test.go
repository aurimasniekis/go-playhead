package acceptance_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/library"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

// syncLibraryErr is syncLibrary for a check that may fail: it returns the
// first error a step returned (the check is then over).
func syncLibraryErr(t *testing.T, e *apptest.Env) error {
	t.Helper()
	lib := e.App.Svc.Library
	lib.Kick()
	for range 1000 {
		e.Clock.Advance(3 * time.Second)
		busy, err := lib.Step(t.Context())
		if err != nil {
			return err
		}
		if !busy {
			return nil
		}
	}
	t.Fatal("the library check did not finish")
	return nil
}

// count tells how many of the events are of a type and subject, with a
// detected_by ("" for any).
func count(evs []sentEvent, typ, subject, by string) int {
	n := 0
	for _, ev := range evs {
		if ev.Type == "playhead."+typ && (subject == "" || ev.Subject == subject) && (by == "" || ev.Data["detected_by"] == by) {
			n++
		}
	}
	return n
}

func quiet(t *testing.T, e *apptest.Env, sink *memorySink, what string) {
	t.Helper()
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("%s: published %s", what, types(evs))
	}
}

func likedCount(t *testing.T, e *apptest.Env) (n int) {
	t.Helper()
	if err := e.App.DB.R.QueryRow(`SELECT count(*) FROM library_saved_tracks`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func itemsReady(t *testing.T, e *apptest.Env, id string) (ready bool) {
	t.Helper()
	if err := e.App.DB.R.QueryRow(`SELECT items_ready FROM library_playlists WHERE id = ?`, id).Scan(&ready); err != nil {
		t.Fatal(err)
	}
	return ready
}

func TestLibraryF1PollDuringPlaylistAddNeverCountsTwice(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	// A check runs between Spotify accepting the write and PlayHead
	// recording it: it must not commit (it would read X in the playlist and
	// the writer would add it again).
	fired := false
	fake.After("POST /playlists/pl1/items", func() {
		if !fired {
			fired = true
			syncLibrary(t, e)
		}
	})
	e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	fake.After("POST /playlists/pl1/items", nil)
	evs := sink.drain(t, e)
	if types(evs) != "playlist.items_added.v1" || evs[0].Data["detected_by"] != "playhead" || entries(evs[0])["spotify:track:X"] != 1 ||
		evs[0].Data["total"].(float64) != 4 {
		t.Fatalf("add: %s %+v", types(evs), evs)
	}
	quiet(t, e, sink, "the check after the add")
	quiet(t, e, sink, "the check after that")
	// The baseline holds one copy: removing X publishes one copy.
	e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items/remove", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.items_removed.v1" || entries(evs[0])["spotify:track:X"] != 1 || evs[0].Data["total"].(float64) != 3 {
		t.Fatalf("remove: %s %+v", types(evs), evs)
	}
	quiet(t, e, sink, "the check after the removal")
}

func TestLibraryF1PollDuringLikeIsPublishedByPlayHead(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	fired := false
	fake.After("PUT /me/library", func() {
		if !fired {
			fired = true
			syncLibrary(t, e)
		}
	})
	e.Admin.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	fake.After("PUT /me/library", nil)
	evs := sink.drain(t, e)
	if types(evs) != "library.track_saved.v1" || evs[0].Data["detected_by"] != "playhead" {
		t.Fatalf("like: %s %+v", types(evs), evs)
	}
	quiet(t, e, sink, "the check after the like")

	fired = false
	fake.After("DELETE /me/library", func() {
		if !fired {
			fired = true
			syncLibrary(t, e)
		}
	})
	e.Admin.MustDo(http.MethodPost, "/library/remove", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	fake.After("DELETE /me/library", nil)
	evs = sink.drain(t, e)
	if types(evs) != "library.track_removed.v1" || evs[0].Data["detected_by"] != "playhead" {
		t.Fatalf("unlike: %s %+v", types(evs), evs)
	}
	quiet(t, e, sink, "the check after the unlike")
}

func TestLibraryF2EditsToAPlaylistCreatedThroughPlayHead(t *testing.T) {
	e, _, sink := libraryEnv(t)
	syncLibrary(t, e)
	var created struct {
		ID string `json:"id"`
	}
	e.Admin.MustDo(http.MethodPost, "/playlists", map[string]any{"name": "Fresh", "uris": []string{"spotify:track:C"}}, http.StatusCreated, &created)
	if evs := sink.drain(t, e); types(evs) != "playlist.created.v1" {
		t.Fatalf("create: %s", types(evs))
	}
	if !itemsReady(t, e, created.ID) {
		t.Fatal("the items baseline of the created playlist was not taken")
	}
	// Before any check has read it.
	e.Admin.MustDo(http.MethodPost, "/playlists/"+created.ID+"/items", map[string]any{"uris": []string{"spotify:track:X", "spotify:track:Y"}},
		http.StatusNoContent, nil)
	evs := sink.drain(t, e)
	if types(evs) != "playlist.items_added.v1" || evs[0].Data["detected_by"] != "playhead" || len(entries(evs[0])) != 2 ||
		evs[0].Data["total"].(float64) != 3 {
		t.Fatalf("add to the new playlist: %s %+v", types(evs), evs)
	}
	quiet(t, e, sink, "the check after")
	// And an empty playlist.
	e.Admin.MustDo(http.MethodPost, "/playlists", map[string]any{"name": "Empty"}, http.StatusCreated, &created)
	sink.drain(t, e)
	e.Admin.MustDo(http.MethodPost, "/playlists/"+created.ID+"/items", map[string]any{"uris": []string{"spotify:track:E"}}, http.StatusNoContent, nil)
	if evs := sink.drain(t, e); types(evs) != "playlist.items_added.v1" {
		t.Fatalf("add to the empty playlist: %s", types(evs))
	}
	quiet(t, e, sink, "the check after the empty playlist")
}

func TestLibraryF3FullReadsFinishUnderLikesThroughPlayHead(t *testing.T) {
	// The silent baseline.
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	lib.Opts.PageSize = 2
	fake.Like("spotify:track:D", "spotify:track:E", "spotify:track:X", "spotify:track:Y")
	n := 0
	fake.After("GET /me/tracks", func() {
		if n++; n%2 == 0 {
			lib.SavingTracks()()
		}
	})
	syncLibrary(t, e)
	if got := likedCount(t, e); got != 7 {
		t.Fatalf("baseline holds %d liked songs", got)
	}
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("baseline: %s", types(evs))
	}
	// A read for changes.
	fake.Unlike("spotify:track:B")
	n = 0
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if types(evs) != "library.track_removed.v1" || evs[0].Subject != "evt.playhead.library.track_removed.b" {
		t.Fatalf("removal under likes: %s", types(evs))
	}
	fake.After("GET /me/tracks", nil)
	quiet(t, e, sink, "the check after")
}

func TestLibraryF4PlaylistsOffPublishesNothing(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	syncLibrary(t, e)
	// Switched off while the baseline stands: the hooks stay quiet at once.
	lib.Opts.Playlists = library.PlaylistsOff
	e.Admin.MustDo(http.MethodPatch, "/playlists/pl1", map[string]any{"name": "Renamed"}, http.StatusOK, nil)
	e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	e.Admin.MustDo(http.MethodPost, "/playlists", map[string]any{"name": "Fresh"}, http.StatusCreated, nil)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("playlists off: %s", types(evs))
	}
	syncLibrary(t, e)
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:Y") })
	e.Admin.MustDo(http.MethodPost, "/playlists", map[string]any{"name": "Fresh 2"}, http.StatusCreated, nil)
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("playlists off, checked: %s", types(evs))
	}
	// Liked songs go on.
	e.Admin.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	if evs := sink.drain(t, e); types(evs) != "library.track_saved.v1" {
		t.Fatalf("liked while playlists are off: %s", types(evs))
	}
	// Switched on again: what changed meanwhile is the new baseline, silently.
	lib.Opts.Playlists = library.PlaylistsOwned
	quiet(t, e, sink, "playlists on again")
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:E") })
	syncLibrary(t, e)
	if evs := sink.drain(t, e); types(evs) != "playlist.items_added.v1" {
		t.Fatalf("after the baseline: %s", types(evs))
	}
}

// phantomTracks makes the fake list a null entry after the liked songs:
// Spotify's total counts it, the list does not name it.
func phantomTracks(fake *spotifytest.Fake) {
	fake.Handle("GET /me/tracks", func(w http.ResponseWriter, r *http.Request) {
		fake.Lock()
		saved := slices.Clone(fake.World().Saved)
		at := map[string]string{}
		for k, v := range fake.World().SavedAt {
			at[k] = v
		}
		fake.Unlock()
		all := []spotify.SavedTrack{}
		for _, u := range saved {
			id := strings.TrimPrefix(u, "spotify:track:")
			all = append(all, spotify.SavedTrack{AddedAt: at[u], Track: spotifytest.Track(id, "Song "+id, 200_000)})
		}
		all = append(all, spotify.SavedTrack{AddedAt: "2026-10-01T00:00:00Z"})
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		offset = min(offset, len(all))
		page := spotify.Paging[spotify.SavedTrack]{Items: all[offset:min(offset+limit, len(all))], Total: len(all), Limit: limit, Offset: offset}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(page)
	})
}

func TestLibraryS1AdditionsAreFoundByTheTotalOfTheLastRead(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	e.App.Svc.Library.Opts.PageSize = 2
	fake.Like("spotify:track:D", "spotify:track:E")
	phantomTracks(fake)
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("baseline: %s", types(evs))
	}
	if n := likedCount(t, e); n != 5 {
		t.Fatalf("baseline holds %d", n)
	}
	// The null entry makes Spotify's total one more than the rows: an
	// addition is still found from the top, without reading the whole list.
	reads := fake.Calls("GET /me/tracks")
	fake.Like("spotify:track:X")
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if types(evs) != "library.track_saved.v1" || evs[0].Data["detected_by"] != "poll" {
		t.Fatalf("addition: %s", types(evs))
	}
	if n := fake.Calls("GET /me/tracks") - reads; n != 1 {
		t.Fatalf("the addition took %d reads", n)
	}
	// And a PlayHead like keeps the total in step.
	e.Admin.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:Y"}}, http.StatusNoContent, nil)
	sink.drain(t, e)
	reads = fake.Calls("GET /me/tracks")
	fake.Like("spotify:track:C2")
	syncLibrary(t, e)
	if evs := sink.drain(t, e); types(evs) != "library.track_saved.v1" || fake.Calls("GET /me/tracks")-reads != 1 {
		t.Fatalf("addition after a like through PlayHead: %s, %d reads", types(evs), fake.Calls("GET /me/tracks")-reads)
	}
}

func TestLibraryS2AShortContainsAnswerIsNotARemoval(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	short := true
	fake.Handle("GET /me/library/contains", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if short {
			_, _ = w.Write([]byte("[]"))
			return
		}
		fake.Lock()
		defer fake.Unlock()
		out := []bool{}
		for _, u := range strings.Split(r.URL.Query().Get("uris"), ",") {
			out = append(out, slices.Contains(fake.World().Saved, u))
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	fake.Unlike("spotify:track:B")
	if err := syncLibraryErr(t, e); err == nil {
		t.Fatal("a short answer was taken for an answer")
	}
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("short answer: %s", types(evs))
	}
	short = false
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if types(evs) != "library.track_removed.v1" || evs[0].Subject != "evt.playhead.library.track_removed.b" {
		t.Fatalf("after the retry: %s", types(evs))
	}
}

func forbidden(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"error":{"status":403,"message":"Forbidden"}}`))
}

func TestLibraryS3UnreadablePlaylistsAreNotAskedForEveryCheck(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	e.App.Svc.Library.Opts.Playlists = library.PlaylistsAll
	fake.Handle("GET /playlists/pl2/items", forbidden)
	syncLibrary(t, e)
	if n := fake.Calls("GET /playlists/pl2/items"); n != 1 {
		t.Fatalf("first check: %d calls", n)
	}
	quiet(t, e, sink, "second check")
	quiet(t, e, sink, "third check")
	if n := fake.Calls("GET /playlists/pl2/items"); n != 1 {
		t.Fatalf("an unreadable playlist was asked for %d times", n)
	}
	// Its snapshot changes: asked again.
	fake.EditPlaylist("pl2", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:D") })
	syncLibrary(t, e)
	if n := fake.Calls("GET /playlists/pl2/items"); n != 2 {
		t.Fatalf("after a change: %d calls", n)
	}
	syncLibrary(t, e)
	// A day passes: asked again.
	e.Clock.Advance(25 * time.Hour)
	syncLibrary(t, e)
	if n := fake.Calls("GET /playlists/pl2/items"); n != 3 {
		t.Fatalf("after a day: %d calls", n)
	}
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("published %s", types(evs))
	}
}

func TestLibraryS4PlaylistsNoLongerWatchedLoseTheirBaseline(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	lib.Opts.Playlists = library.PlaylistsAll
	syncLibrary(t, e)
	if !itemsReady(t, e, "pl2") {
		t.Fatal("pl2 is not watched")
	}
	lib.Opts.Playlists = library.PlaylistsOwned
	syncLibrary(t, e)
	if itemsReady(t, e, "pl2") {
		t.Fatal("pl2's baseline stayed")
	}
	fake.EditPlaylist("pl2", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:D") })
	lib.Opts.Playlists = library.PlaylistsAll
	quiet(t, e, sink, "watched again")
	fake.EditPlaylist("pl2", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:E") })
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if types(evs) != "playlist.items_added.v1" || evs[0].Subject != "evt.playhead.playlist.items_added.pl2" {
		t.Fatalf("after the new baseline: %s", types(evs))
	}
}

// ---------- the surviving mutants ----------

func TestLibraryChangesThroughPlayHeadMidReadAreNotLost(t *testing.T) {
	// M1: the liked songs are read while a like goes through PlayHead.
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	fake.Unlike("spotify:track:C")
	fired := false
	fake.After("GET /me/tracks", func() {
		if !fired {
			fired = true
			e.Admin.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
		}
	})
	syncLibrary(t, e)
	fake.After("GET /me/tracks", nil)
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if len(evs) != 2 || count(evs, "library.track_saved.v1", "evt.playhead.library.track_saved.x", "playhead") != 1 ||
		count(evs, "library.track_removed.v1", "evt.playhead.library.track_removed.c", "poll") != 1 {
		t.Fatalf("liked: %s %+v", types(evs), evs)
	}

	// M2: a playlist's items are read while an add goes through PlayHead.
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:Y") })
	fired = false
	fake.After("GET /playlists/pl1/items", func() {
		if !fired {
			fired = true
			e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
		}
	})
	syncLibrary(t, e)
	fake.After("GET /playlists/pl1/items", nil)
	syncLibrary(t, e)
	evs = sink.drain(t, e)
	if len(evs) != 2 || count(evs, "playlist.items_added.v1", "", "playhead") != 1 || count(evs, "playlist.items_added.v1", "", "poll") != 1 {
		t.Fatalf("playlist: %s %+v", types(evs), evs)
	}
	got := map[string]float64{}
	for _, ev := range evs {
		for u, n := range entries(ev) {
			got[u] += n
		}
	}
	if len(got) != 2 || got["spotify:track:X"] != 1 || got["spotify:track:Y"] != 1 {
		t.Fatalf("playlist items %v", got)
	}
	quiet(t, e, sink, "after")
}

func TestLibraryAStillLikedTrackIsNotReportedRemoved(t *testing.T) {
	// M3, M5, M6: a track unliked between two pages moves the rest of the
	// list up, and the read skips one: the skipped track is only a candidate,
	// and "contains" says it is liked.
	e, fake, sink := libraryEnv(t)
	e.App.Svc.Library.Opts.PageSize = 2
	fake.Like("spotify:track:D", "spotify:track:E", "spotify:track:X", "spotify:track:Y") // Y E ... newest first
	syncLibrary(t, e)
	sink.drain(t, e)
	// Liked: Y X E D A B C.
	fake.Unlike("spotify:track:C")
	fired := false
	fake.After("GET /me/tracks", func() {
		if !fired {
			fired = true
			fake.Unlike("spotify:track:Y") // after the first page [Y X]: X E D A B -> E is skipped
		}
	})
	contains := fake.Calls("GET /me/library/contains")
	syncLibrary(t, e)
	fake.After("GET /me/tracks", nil)
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if len(evs) != 2 || count(evs, "library.track_removed.v1", "evt.playhead.library.track_removed.c", "poll") != 1 ||
		count(evs, "library.track_removed.v1", "evt.playhead.library.track_removed.y", "poll") != 1 {
		t.Fatalf("removals: %s %+v", types(evs), evs)
	}
	if fake.Calls("GET /me/library/contains") == contains {
		t.Fatal("no removal was confirmed")
	}
	if got := likedCount(t, e); got != 5 {
		t.Fatalf("baseline holds %d", got)
	}

	// The silent baseline of a list that moves is read again: the baseline
	// ends up as the list is.
	e2, fake2, sink2 := libraryEnv(t)
	e2.App.Svc.Library.Opts.PageSize = 2
	fake2.Like("spotify:track:D", "spotify:track:E")
	fired = false
	fake2.After("GET /me/tracks", func() {
		if !fired {
			fired = true
			fake2.Unlike("spotify:track:E")
		}
	})
	syncLibrary(t, e2)
	fake2.After("GET /me/tracks", nil)
	if got := likedCount(t, e2); got != 4 {
		t.Fatalf("a baseline read while the list moved holds %d", got)
	}
	quiet(t, e2, sink2, "after the moving baseline")
}

func TestLibraryPlaylistThatMovesWhileReadIsReadAgain(t *testing.T) {
	// M11, M12: items read over several pages while the playlist is edited.
	e, fake, sink := libraryEnv(t)
	e.App.Svc.Library.Opts.PageSize = 2
	fake.AddPlaylist("pl9", "Long", "", "spotify:track:A", "spotify:track:B", "spotify:track:C", "spotify:track:D", "spotify:track:E")
	syncLibrary(t, e)
	sink.drain(t, e)
	fake.EditPlaylist("pl9", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:X") })
	fired := false
	fake.After("GET /playlists/pl9/items", func() {
		if !fired {
			fired = true
			// The first item goes between two pages: the rest moves up.
			fake.EditPlaylist("pl9", func(_ *spotify.Playlist, u []string) []string { return u[1:] })
		}
	})
	syncLibrary(t, e)
	fake.After("GET /playlists/pl9/items", nil)
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	got := map[string]float64{}
	var removed []string
	for _, ev := range evs {
		for u, n := range entries(ev) {
			if ev.Type == "playhead.playlist.items_added.v1" {
				got[u] += n
			} else {
				removed = append(removed, u)
			}
		}
	}
	if len(got) != 1 || got["spotify:track:X"] != 1 || len(removed) != 1 || removed[0] != "spotify:track:A" {
		t.Fatalf("a playlist that moved: %s %+v", types(evs), evs)
	}
}

func TestLibraryThirdCopyOfAnItem(t *testing.T) {
	// M13: pl1 holds A twice; a third copy is one added, and one gone is one removed.
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:A") })
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if types(evs) != "playlist.items_added.v1" || len(entries(evs[0])) != 1 || entries(evs[0])["spotify:track:A"] != 1 || evs[0].Data["total"].(float64) != 4 {
		t.Fatalf("2 -> 3: %s %+v", types(evs), evs)
	}
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return u[1:] })
	syncLibrary(t, e)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.items_removed.v1" || entries(evs[0])["spotify:track:A"] != 1 || evs[0].Data["total"].(float64) != 3 {
		t.Fatalf("3 -> 2: %s %+v", types(evs), evs)
	}
}

func TestLibraryRateLimitedMidRead(t *testing.T) {
	// M16: a 429 between two pages: the check goes on from where it was.
	e, fake, sink := libraryEnv(t)
	e.App.Svc.Library.Opts.PageSize = 2
	syncLibrary(t, e)
	fake.Unlike("spotify:track:B")
	fake.Like("spotify:track:X")
	fired := false
	fake.After("GET /me/tracks", func() {
		if !fired {
			fired = true
			fake.FailNext("GET /me/tracks", spotifytest.Failure{Status: http.StatusTooManyRequests, RetryAfter: 1})
		}
	})
	syncLibrary(t, e)
	fake.After("GET /me/tracks", nil)
	evs := sink.drain(t, e)
	if types(evs) != "library.track_saved.v1 library.track_removed.v1" {
		t.Fatalf("liked: %s", types(evs))
	}
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:Y") })
	fired = false
	fake.After("GET /playlists/pl1/items", func() {
		if !fired {
			fired = true
			fake.FailNext("GET /playlists/pl1/items", spotifytest.Failure{Status: http.StatusTooManyRequests, RetryAfter: 1})
		}
	})
	syncLibrary(t, e)
	fake.After("GET /playlists/pl1/items", nil)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.items_added.v1" || entries(evs[0])["spotify:track:Y"] != 1 {
		t.Fatalf("playlist: %s", types(evs))
	}
	quiet(t, e, sink, "after")
}

func TestLibraryPlaylistThatCannotBeRead(t *testing.T) {
	// M17: 404 and 403 for a playlist's items publish nothing and do not
	// stop the check; the change is found when they can be read.
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string {
			return append(u, "spotify:track:"+string(rune('C'+status%7)))
		})
		fake.FailNext("GET /playlists/pl1/items", spotifytest.Failure{Status: status})
		syncLibrary(t, e)
		if evs := sink.drain(t, e); len(evs) != 0 {
			t.Fatalf("%d: published %s", status, types(evs))
		}
		syncLibrary(t, e)
		if evs := sink.drain(t, e); types(evs) != "playlist.items_added.v1" {
			t.Fatalf("%d, readable again: %s", status, types(evs))
		}
	}
}

func TestLibraryPublicToggleIsAChange(t *testing.T) {
	// M18.
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	for _, v := range []bool{true, false} {
		fake.EditPlaylist("pl1", func(p *spotify.Playlist, u []string) []string { p.Public = &v; return u })
		syncLibrary(t, e)
		evs := sink.drain(t, e)
		if types(evs) != "playlist.updated.v1" || len(evs[0].Data["changed"].([]any)) != 1 || evs[0].Data["changed"].([]any)[0] != "public" ||
			evs[0].Data["playlist"].(map[string]any)["public"] != v {
			t.Fatalf("public %v: %s %+v", v, types(evs), evs)
		}
	}
}

func TestLibraryLikingWhatIsLikedPublishesNothing(t *testing.T) {
	// M19: saved again through PlayHead, A is not news; neither is removing
	// what is not liked, or from a playlist what it does not hold.
	e, _, sink := libraryEnv(t)
	syncLibrary(t, e)
	e.Admin.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:A"}}, http.StatusNoContent, nil)
	e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items/remove", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("published %s", types(evs))
	}
	quiet(t, e, sink, "after")
}

func TestLibraryAddAtAPositionAndDeletedPlaylists(t *testing.T) {
	// Added at the top of a playlist through PlayHead; deleted elsewhere
	// right after; a playlist deleted between the list and its items.
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items", map[string]any{"uris": []string{"spotify:track:X"}, "position": 0}, http.StatusNoContent, nil)
	evs := sink.drain(t, e)
	if types(evs) != "playlist.items_added.v1" || evs[0].Data["detected_by"] != "playhead" || entries(evs[0])["spotify:track:X"] != 1 {
		t.Fatalf("add at 0: %s %+v", types(evs), evs)
	}
	quiet(t, e, sink, "after the add at 0")
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:Y") })
	fake.After("GET /me/playlists", func() { fake.DeletePlaylist("pl1") })
	syncLibrary(t, e)
	fake.After("GET /me/playlists", nil)
	syncLibrary(t, e)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.deleted.v1" {
		t.Fatalf("deleted: %s", types(evs))
	}
}
