package player

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

func item(id string) spotify.Item { return spotify.Item{ID: id, URI: "spotify:track:" + id} }

func uri(id string) string { return "spotify:track:" + id }

func relinked(id, from string) spotify.Item {
	it := item(id)
	it.LinkedFrom = &spotify.Ref{ID: from, URI: uri(from)}
	return it
}

func queue(ids ...string) *spotify.Queue {
	q := &spotify.Queue{}
	for _, id := range ids {
		q.Queue = append(q.Queue, item(id))
	}
	return q
}

// filler is n distinct tracks F0..F(n-1), then ids.
func filler(n int, ids ...string) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf("F%d", i))
	}
	return append(out, ids...)
}

// stubAPI answers the reads of confirm: each Queue call gives the next queue.
type stubAPI struct {
	queues  []*spotify.Queue
	reads   int
	player  *spotify.Playback
	playErr error
	tracks  map[string]*spotify.Item
}

func (s *stubAPI) Queue(context.Context) (*spotify.Queue, error) {
	q := s.queues[min(s.reads, len(s.queues)-1)]
	s.reads++
	return q, nil
}

func (s *stubAPI) Player(context.Context, spotify.Lane) (*spotify.Playback, error) {
	return s.player, s.playErr
}

func (s *stubAPI) Track(_ context.Context, id string) (*spotify.Item, error) {
	if t, ok := s.tracks[id]; ok {
		return t, nil
	}
	return nil, errors.New("no such track")
}

func playing() *spotify.Playback { return &spotify.Playback{Device: &spotify.Device{ID: "d1"}} }

// confirmed runs confirm itself on two reads.
func confirmed(before, after *spotify.Queue, sent ...string) (items []QueuedItem, missing []int) {
	api := &stubAPI{queues: []*spotify.Queue{after}, player: playing()}
	items = confirmWith(context.Background(), api, []time.Duration{0}, sent, before, "")
	for i, it := range items {
		if !it.Confirmed {
			missing = append(missing, i)
		}
	}
	return items, missing
}

func TestCountQueue(t *testing.T) {
	cur := item("P")
	tests := []struct {
		name   string
		q      *spotify.Queue
		before *spotify.Queue
		trim   int
		want   map[string]int
	}{
		{"plain", queue("A", "B"), nil, 0, map[string]int{uri("A"): 1, uri("B"): 1}},
		{"same uri twice", queue("A", "A"), nil, 0, map[string]int{uri("A"): 2}},
		{"relinked counts for both uris", &spotify.Queue{Queue: []spotify.Item{relinked("R2", "R1")}}, nil, 0,
			map[string]int{uri("R2"): 1, uri("R1"): 1}},
		{"trim drops the tail", queue("A", "B", "C"), nil, 2, map[string]int{uri("A"): 1}},
		{"trim larger than the queue", queue("A"), nil, 5, map[string]int{}},
		{"item that started playing", &spotify.Queue{CurrentlyPlaying: &cur, Queue: []spotify.Item{item("B")}},
			&spotify.Queue{CurrentlyPlaying: &spotify.Item{URI: uri("A")}}, 0, map[string]int{uri("P"): 1, uri("B"): 1}},
		{"same item still playing", &spotify.Queue{CurrentlyPlaying: &cur}, &spotify.Queue{CurrentlyPlaying: &cur}, 0, map[string]int{}},
		{"nothing playing before", &spotify.Queue{CurrentlyPlaying: &cur}, &spotify.Queue{}, 0, map[string]int{uri("P"): 1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := countQueue(tc.q, tc.before, tc.trim).n
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestConfirmMatching(t *testing.T) {
	tests := []struct {
		name          string
		before, after *spotify.Queue
		sent          []string
		missing       []int
		seenAs        map[int]string
	}{
		{"added", queue("X"), queue("X", "A"), []string{uri("A")}, nil, nil},
		{"duplicate already queued: one more is needed", queue("A"), queue("A"), []string{uri("A")}, []int{0}, nil},
		{"duplicate already queued: one more arrived", queue("A"), queue("A", "A"), []string{uri("A")}, nil, nil},
		{"same uri twice, one arrived", queue(), queue("A"), []string{uri("A"), uri("A")}, []int{1}, nil},
		{"same uri twice, both arrived", queue(), queue("A", "A"), []string{uri("A"), uri("A")}, nil, nil},
		{"relinked", queue(), &spotify.Queue{Queue: []spotify.Item{relinked("R2", "R1")}}, []string{uri("R1")}, nil, map[int]string{0: uri("R2")}},
		{"one of two dropped", queue(), queue("A"), []string{uri("A"), uri("B")}, []int{1}, nil},
		{"started playing before the read", &spotify.Queue{CurrentlyPlaying: &spotify.Item{URI: uri("X")}},
			&spotify.Queue{CurrentlyPlaying: &spotify.Item{URI: uri("B")}}, []string{uri("B")}, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			items, missing := confirmed(tc.before, tc.after, tc.sent...)
			want := map[int]bool{}
			for _, i := range tc.missing {
				want[i] = true
			}
			for i, it := range items {
				if it.Confirmed == want[i] {
					t.Fatalf("item %d (%s): confirmed %v, items %+v", i, it.URI, it.Confirmed, items)
				}
				if s, ok := tc.seenAs[i]; ok && it.SeenAs != s {
					t.Fatalf("item %d seen as %q, want %q", i, it.SeenAs, s)
				}
			}
			if len(missing) != len(want) {
				t.Fatalf("missing %v, want %v", missing, want)
			}
		})
	}
}

func TestFullWindowShifts(t *testing.T) {
	t.Run("a tail item with the same uri does not hide the add", func(t *testing.T) {
		// Before: 19 fillers and A last. A is added, and goes ahead of the
		// last items: A shows up near the head and the old A leaves the window.
		before := queue(filler(19, "A")...)
		after := queue(append([]string{"F0", "A"}, filler(19)[1:]...)...)
		if len(before.Queue) != QueueWindow || len(after.Queue) != QueueWindow {
			t.Fatal("not a full window")
		}
		if items, missing := confirmed(before, after, uri("A")); len(missing) != 0 || !items[0].Confirmed {
			t.Fatalf("a real add read as not seen: %+v", items)
		}
		// Compared whole, the old A leaving would cancel the new one.
		if countQueue(after, before, 0).n[uri("A")]-countQueue(before, nil, 0).n[uri("A")] != 0 {
			t.Fatal("the premise of the case changed")
		}
	})
	t.Run("an item that shifted into the window is not the add", func(t *testing.T) {
		// A was never queued (dropped). A song ended, and A, which was
		// behind the window, moved up into the last position.
		before := queue(filler(20)...)
		after := queue(filler(20)[1:]...)
		after.Queue = append(after.Queue, item("A"))
		if items, missing := confirmed(before, after, uri("A")); len(missing) != 1 || items[0].Confirmed {
			t.Fatalf("a shifted item was taken as the add: %+v", items)
		}
	})
	t.Run("a window that is not full is compared whole", func(t *testing.T) {
		before, after := queue(filler(5)...), queue(filler(5, "A")...)
		if windowTrim(before, after, 1) != 0 {
			t.Fatal("trimmed a window that is not full")
		}
		if _, missing := confirmed(before, after, uri("A")); len(missing) != 0 {
			t.Fatal("not seen")
		}
	})
}

func TestBeyondWindow(t *testing.T) {
	full := queue(filler(20)...)
	tests := []struct {
		name          string
		before, after *spotify.Queue
		sent          int
		want          bool
	}{
		{"long queue", full, full, 1, true},
		{"short queue: a drop is a drop", queue(filler(5)...), queue(filler(5)...), 1, false},
		{"fits exactly", queue(filler(19)...), queue(filler(20)...), 1, false},
		{"does not fit", queue(filler(19)...), queue(filler(20)...), 2, true},
		{"after not full", full, queue(filler(10)...), 1, false},
	}
	for _, tc := range tests {
		if got := beyondWindow(tc.before, tc.after, tc.sent); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

// Two sent items that Spotify relinked to the same version, with one copy of it
// in the queue: only one of them is confirmed.
func TestRelinkFallbackCountsEachEntryOnce(t *testing.T) {
	r2 := item("R2")
	api := &stubAPI{queues: []*spotify.Queue{queue("R2")}, player: playing(),
		tracks: map[string]*spotify.Item{"R1": &r2, "R3": &r2}}
	items := confirmWith(context.Background(), api, []time.Duration{0}, []string{uri("R1"), uri("R3")}, queue(), "")
	n := 0
	for _, it := range items {
		if it.Confirmed {
			n++
			if it.SeenAs != uri("R2") {
				t.Fatalf("seen as %q", it.SeenAs)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d of 2 confirmed by one queue entry: %+v", n, items)
	}
	// With two entries in the queue, both are.
	api = &stubAPI{queues: []*spotify.Queue{queue("R2", "R2")}, player: playing(),
		tracks: map[string]*spotify.Item{"R1": &r2, "R3": &r2}}
	items = confirmWith(context.Background(), api, []time.Duration{0}, []string{uri("R1"), uri("R3")}, queue(), "")
	if !items[0].Confirmed || !items[1].Confirmed {
		t.Fatalf("%+v", items)
	}
}

// A full window before and after is compared without its last items, in confirm itself.
func TestConfirmTrimsBothReadsAlike(t *testing.T) {
	before := queue(filler(19, "A")...)
	after := queue(append([]string{"F0", "A"}, filler(19)[1:]...)...)
	api := &stubAPI{queues: []*spotify.Queue{after}, player: playing()}
	items := confirmWith(context.Background(), api, []time.Duration{0}, []string{uri("A")}, before, "")
	if !items[0].Confirmed {
		t.Fatalf("a real add read as not seen: %+v", items)
	}
}

// When the device cannot be read, a hidden item is not declared fine.
func TestExplainPlayerReadFails(t *testing.T) {
	full := queue(filler(20)...)
	api := &stubAPI{queues: []*spotify.Queue{full}, playErr: errors.New("boom")}
	items := confirmWith(context.Background(), api, []time.Duration{0}, []string{uri("A")}, full, "")
	if items[0].Confirmed || items[0].Reason != ReasonUnverified {
		t.Fatalf("%+v", items[0])
	}
	if strings.Contains(items[0].Message, "nothing is wrong") {
		t.Fatalf("claims the device is fine: %s", items[0].Message)
	}
}

func TestMatchPrefixKeepsOrder(t *testing.T) {
	sent := []string{uri("A"), uri("B")}
	q := &spotify.Queue{Queue: []spotify.Item{item("B"), item("A")}}
	items, missing, beyond := matchPrefix(sent, q)
	if !items[0].Confirmed || items[1].Confirmed || len(missing) != 1 || missing[0] != 1 || len(beyond) != 0 {
		t.Fatalf("%+v %v %v", items, missing, beyond)
	}
}

func TestMatchPrefixOnlyTheTailCanBeBeyondTheWindow(t *testing.T) {
	var sent []string
	var q spotify.Queue
	for i := range 23 {
		sent = append(sent, uri(fmt.Sprintf("S%02d", i)))
		if i != 3 && len(q.Queue) < QueueWindow {
			q.Queue = append(q.Queue, item(fmt.Sprintf("S%02d", i)))
		}
	}
	_, missing, beyond := matchPrefix(sent, &q)
	if len(missing) != 1 || missing[0] != 3 || len(beyond) != 2 || beyond[0] != 21 {
		t.Fatalf("missing %v beyond %v", missing, beyond)
	}
}
