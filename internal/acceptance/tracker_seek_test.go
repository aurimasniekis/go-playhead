package acceptance_test

import (
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

// A seek on the open play must reach the change feed (the mini player extrapolates progress from the last
// playback change); an ordinary progress tick must not.
func TestSeekEmitsOnePlaybackChange(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	a := spotifytest.Track("A", "Song A", 200_000)
	count := func() (n int) {
		if err := e.App.DB.R.QueryRow(`SELECT count(*) FROM changes WHERE kind = 'playback'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	fake.Play(a, 2000, true)
	tick(e, 5*time.Second)
	fake.Play(a, 7000, true)
	tick(e, 5*time.Second)
	base := count()

	for _, p := range []int64{12_000, 17_000, 22_000} {
		fake.Play(a, p, true)
		tick(e, 5*time.Second)
	}
	if got := count(); got != base {
		t.Fatalf("progress ticks emitted %d playback changes, want 0", got-base)
	}

	fake.Play(a, 120_000, true) // a seek forward on another device
	tick(e, 5*time.Second)
	if got := count(); got != base+1 {
		t.Fatalf("a seek emitted %d playback changes, want 1", got-base)
	}
	fake.Play(a, 125_000, true)
	tick(e, 5*time.Second)
	if got := count(); got != base+1 {
		t.Fatalf("the tick after the seek emitted %d more", got-base-1)
	}
}
