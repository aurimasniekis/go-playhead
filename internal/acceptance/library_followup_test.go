package acceptance_test

import "testing"

func TestLibraryProbeRemovalIsConfirmedAgainOverAChangeThroughPlayHead(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	lib.Opts.PageSize = 1
	syncLibrary(t, e)
	sink.drain(t, e)
	fake.Unlike("spotify:track:B") // unliked in another app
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
	// B is liked again through PlayHead while the removal is confirmed.
	fired := false
	fake.After("GET /me/library/contains", func() {
		if !fired {
			fired = true
			fake.Like("spotify:track:B")
			lib.SavingTracks()()
		}
	})
	syncLibrary(t, e)
	fake.After("GET /me/library/contains", nil)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("published %s %+v", types(evs), evs)
	}
	quiet(t, e, sink, "the next check")
	if got := likedCount(t, e); got != 3 {
		t.Fatalf("baseline holds %d liked songs", got)
	}
}

func TestLibraryBaselineDropsATrackUnlikedBeforeItWasConfirmed(t *testing.T) {
	// X2: a silent baseline carried on over a change through PlayHead does not
	// write a track that is not liked any more.
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	fake.Like("spotify:track:X")
	reads := 0
	fake.After("GET /me/tracks", func() {
		if reads++; reads == 1 {
			lib.SavingTracks()()
			fake.Unlike("spotify:track:X") // the page just read still has it
		}
	})
	syncLibrary(t, e)
	fake.After("GET /me/tracks", nil)
	if got := likedCount(t, e); got != 3 {
		t.Fatalf("baseline holds %d liked songs", got)
	}
	quiet(t, e, sink, "the next check")
}

func TestLibraryBaselineIsCarriedOnAtOnce(t *testing.T) {
	// N13: the silent baseline is not read again when a change through
	// PlayHead lands in the read.
	e, fake, _ := libraryEnv(t)
	lib := e.App.Svc.Library
	reads := 0
	fake.After("GET /me/tracks", func() {
		if reads++; reads == 1 {
			lib.SavingTracks()()
		}
	})
	before := fake.Calls("GET /me/tracks")
	syncLibrary(t, e)
	fake.After("GET /me/tracks", nil)
	if n := fake.Calls("GET /me/tracks") - before; n != 1 {
		t.Fatalf("the baseline was read %d times", n)
	}
}

func TestLibraryRemovalConfirmationGivesUpWhenTheListNeverSettles(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	lib := e.App.Svc.Library
	syncLibrary(t, e)
	fake.Unlike("spotify:track:B")
	fake.After("GET /me/library/contains", func() { lib.SavingTracks()() })
	reads, contains := fake.Calls("GET /me/tracks"), fake.Calls("GET /me/library/contains")
	syncLibrary(t, e) // it ends, publishing nothing
	// Three reads restarted, then the removal is confirmed again and again
	// until the attempts run out (2*maxAttempts).
	if r, c := fake.Calls("GET /me/tracks")-reads, fake.Calls("GET /me/library/contains")-contains; r != 4 || c != 8 {
		t.Fatalf("%d reads, %d confirmations", r, c)
	}
	fake.After("GET /me/library/contains", nil)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("published %s", types(evs))
	}
	syncLibrary(t, e) // the next check settles it
	if evs := sink.drain(t, e); types(evs) != "library.track_removed.v1" || evs[0].Data["detected_by"] != "poll" {
		t.Fatalf("removal: %s", types(evs))
	}
}
