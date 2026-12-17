package player

import (
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

func ids(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func TestMarkerAt(t *testing.T) {
	full := strings.Join(filler(20), ",")
	for _, c := range []struct {
		before, after string
		want          []int
	}{
		{"B,C,P1,P2", "B,C,A,P1,P2", []int{2}}, // two queued, then the playlist
		{"P1,P2", "A,P1,P2", []int{0}},         // nothing queued
		{"B", "B,A", []int{1}},                 // no context
		{"A,B,P1", "A,B,A,P1", []int{2}},       // a copy of A queued first
		{"B,A,P1", "B,A,A,P1", []int{1, 2}},    // a copy of A where the queue ends: ambiguous
		{"B,C,P1", "B,C,P1", nil},              // the marker did not show up
		{"B,C,P1", "B,A,C,P1", []int{1}},       // where it showed up is k
		{"B,C,P1", "C,A,P1", nil},              // the queue changed meanwhile
		{"B,C,P1", "B,C,A,P1,X", nil},          // one item too many
		{full, full, nil},                      // a full window: behind it
		{full, "A," + strings.Join(filler(19), ","), []int{0}},
	} {
		got := markerAt(ids(c.before), ids(c.after), "A")
		if len(got) != len(c.want) {
			t.Fatalf("%s -> %s: %v, want %v", c.before, c.after, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%s -> %s: %v, want %v", c.before, c.after, got, c.want)
			}
		}
	}
}

func TestResumeAt(t *testing.T) {
	for _, c := range []struct {
		progress, duration int64
		playing            bool
		heard              time.Duration
		want               int64
	}{
		{61_000, 200_000, true, 1500 * time.Millisecond, 62_500},  // it played on until the first skip
		{61_000, 200_000, false, 1500 * time.Millisecond, 61_000}, // a paused one did not move
		{199_500, 200_000, true, time.Second, 199_000},            // not past its end
		{199_500, 200_000, false, 0, 199_000},
		{500, 800, true, time.Second, 1500}, // too short to clamp
		{-5, 200_000, false, 0, 0},
		{61_000, 200_000, true, -time.Second, 61_000}, // a clock that went back adds nothing
	} {
		if got := resumeAt(c.progress, c.duration, c.playing, c.heard); got != c.want {
			t.Fatalf("%+v: %d", c, got)
		}
	}
}

func TestIsState(t *testing.T) {
	q := func(cur string, next ...string) *spotify.Queue {
		out := queue(next...)
		it := item(cur)
		out.CurrentlyPlaying = &it
		return out
	}
	next := queue("B", "P1").Queue
	switch {
	case !isState(q("A", "B", "P1"), uri("A"), next, 3):
		t.Fatal("the same state")
	case isState(q("A", "B", "P1", "P2"), uri("A"), next, 3):
		t.Fatal("an extra item in a short queue")
	case !isState(q("A", "B", "P1", "P2"), uri("A"), next, 20):
		t.Fatal("a full window fills again from behind")
	case isState(q("A", "B"), uri("A"), next, 20):
		t.Fatal("too short")
	case isState(q("X", "B", "P1"), uri("A"), next, 3):
		t.Fatal("another item playing")
	case isState(q("A", "P1", "B"), uri("A"), next, 3):
		t.Fatal("another order")
	}
	relinked := q("R2", "B", "P1")
	relinked.CurrentlyPlaying.LinkedFrom = &spotify.Ref{URI: uri("A")}
	if !isState(relinked, uri("A"), next, 3) {
		t.Fatal("a relinked version of the marker")
	}
}
