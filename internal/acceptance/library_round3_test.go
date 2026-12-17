package acceptance_test

import (
	"context"
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// stepOnce advances the clock past the background lane's spacing and does
// one library step.
func stepOnce(t *testing.T, e interface {
	Advance(time.Duration)
}, step func(context.Context) (bool, error)) {
	t.Helper()
	e.Advance(3 * time.Second)
	if _, err := step(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLibraryR1LikeAndUnlikeInsideAnAdoptedReadIsNotPublishedByThePoll(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	lib.Opts.PageSize = 1
	syncLibrary(t, e)
	sink.drain(t, e)
	// Three reads of the list are made stale by changes through PlayHead:
	// the next one is carried on over the next change.
	n := 0
	fake.After("GET /me/tracks", func() {
		if n++; n <= 3 {
			lib.SavingTracks()()
		}
	})
	lib.Kick()
	for n < 3 {
		stepOnce(t, e.Clock, lib.Step)
	}
	fake.After("GET /me/tracks", nil)
	// A like goes through PlayHead, and a step reads the list inside it
	// (it sees X); then it is unliked, before the read is done.
	fired := false
	fake.After("PUT /me/library", func() {
		if !fired {
			fired = true
			stepOnce(t, e.Clock, lib.Step)
		}
	})
	e.Admin.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	fake.After("PUT /me/library", nil)
	e.Admin.MustDo(http.MethodPost, "/library/remove", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	quiet(t, e, sink, "the next check")
	quiet(t, e, sink, "and the one after")
	if len(evs) != 2 || count(evs, "library.track_saved.v1", "", "playhead") != 1 || count(evs, "library.track_removed.v1", "", "playhead") != 1 {
		t.Fatalf("like and unlike: %s %+v", types(evs), evs)
	}
	if got := likedCount(t, e); got != 3 {
		t.Fatalf("baseline holds %d liked songs", got)
	}
}

func TestLibraryM20AddReadBackRefusesWhenOtherItemsSitAtTheSpot(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	fake.After("POST /playlists/pl1/items", func() {
		fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:D") })
	})
	e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	fake.After("POST /playlists/pl1/items", nil)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("published at once: %s %+v", types(evs), evs)
	}
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if len(evs) != 1 || types(evs) != "playlist.items_added.v1" || evs[0].Data["detected_by"] != "poll" || len(entries(evs[0])) != 2 ||
		entries(evs[0])["spotify:track:X"] != 1 || entries(evs[0])["spotify:track:D"] != 1 {
		t.Fatalf("the check: %s %+v", types(evs), evs)
	}
}

func TestLibraryM22RenamingToTheSameNamePublishesNothing(t *testing.T) {
	e, _, sink := libraryEnv(t)
	syncLibrary(t, e)
	e.Admin.MustDo(http.MethodPatch, "/playlists/pl1", map[string]any{"name": "Mine"}, http.StatusOK, nil)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("published %s", types(evs))
	}
	e.Admin.MustDo(http.MethodPatch, "/playlists/pl1", map[string]any{"name": "Other"}, http.StatusOK, nil)
	if evs := sink.drain(t, e); types(evs) != "playlist.updated.v1" {
		t.Fatalf("rename: %s", types(evs))
	}
}

func TestLibraryM25NoSecondCreatedWhenTheBaselineHasThePlaylist(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	syncLibrary(t, e)
	fake.AddPlaylist("pl7", "Fresh", "", "spotify:track:D")
	syncLibrary(t, e)
	if evs := sink.drain(t, e); types(evs) != "playlist.created.v1" || evs[0].Data["detected_by"] != "poll" {
		t.Fatalf("found by the check: %s", types(evs))
	}
	// PlayHead's own record of the same playlist arrives late.
	w := lib.PlaylistCreated(t.Context(), &spotify.Playlist{ID: "pl7", Name: "Fresh"}, nil, true)
	if w == nil {
		t.Fatal("no writer")
	}
	if err := lib.Tx(t.Context(), func(tx *sql.Tx, now time.Time) error { return w(t.Context(), tx, now) }); err != nil {
		t.Fatal(err)
	}
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("a second created: %s", types(evs))
	}
}

func TestLibraryN3AReadThatRanDuringAHoldRestartsAfterIt(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	lib.Opts.PageSize = 1
	syncLibrary(t, e)
	fake.Like("spotify:track:X") // the write a held change makes
	reads := fake.Calls("GET /me/tracks")
	end := lib.SavingTracks()
	lib.Kick()
	stepOnce(t, e.Clock, lib.Step) // page 0, read during the hold
	end()
	syncLibrary(t, e)
	// Page 0 and page 1 were read before the hold ended and again after.
	if n := fake.Calls("GET /me/tracks") - reads; n != 4 {
		t.Fatalf("the list was read %d times", n)
	}
	evs := sink.drain(t, e)
	if types(evs) != "library.track_saved.v1" || evs[0].Data["detected_by"] != "poll" {
		t.Fatalf("found: %s", types(evs))
	}
}

func TestLibraryN13RestartsAreCappedAtCommitTime(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	syncLibrary(t, e)
	fake.Unlike("spotify:track:B")
	// A change through PlayHead lands during the first confirmations of the removal.
	n := 0
	fake.After("GET /me/library/contains", func() {
		if n++; n <= 4 {
			lib.SavingTracks()()
		}
	})
	syncLibrary(t, e) // it finishes
	fake.After("GET /me/library/contains", nil)
	if n := fake.Calls("GET /me/library/contains"); n != 5 {
		t.Fatalf("the removal was confirmed %d times", n)
	}
	evs := sink.drain(t, e)
	if types(evs) != "library.track_removed.v1" || evs[0].Data["detected_by"] != "poll" {
		t.Fatalf("removal: %s %+v", types(evs), evs)
	}
	quiet(t, e, sink, "after")
}
