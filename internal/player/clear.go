package player

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Status of a clear that was not an error.
const (
	StatusCleared      = "cleared"
	StatusAlreadyEmpty = "already_empty"
)

// Why a clear stopped (NotClearedError.Reason).
const (
	ClearNotVisible   = "not_visible"     // the marker lies behind the 20 items Spotify shows
	ClearMarkerUnseen = "marker_not_seen" // the marker did not show up in the queue
	ClearMoved        = "playback_moved"  // the playing item changed before the skips began
	ClearSkipFailed   = "skip_failed"     // Spotify refused a skip, seek or pause
	ClearUnexpected   = "unexpected_item" // a skip landed on an item that was not next
	ClearSkipUnseen   = "skip_not_seen"   // a skip did not show up in the player
	ClearUnconfirmed  = "not_confirmed"   // the queue read back afterwards is not the expected one
	ClearReadFailed   = "read_failed"     // the queue could not be read back afterwards
)

// clearHold bounds how long clear_queue holds the tracker; clearTimeout bounds
// the whole call, so the hold always outlasts it.
const (
	clearTimeout = 60 * time.Second
	clearHold    = clearTimeout + 5*time.Second
)

// ClearResult is a queue that was cleared (or had nothing to clear), read back.
type ClearResult struct {
	Status  string `json:"status" enum:"cleared,already_empty" doc:"cleared: the items you queued were skipped and the queue was read back without them. already_empty: there were no items you queued; the album's or playlist's upcoming items are not yours and stay. A clear that stopped or could not be confirmed is an error (queue_not_cleared)."`
	Removed []Item `json:"removed" doc:"The items you had queued, in order: add them again with add_to_queue to restore them. The album's or playlist's own upcoming items are not among them."`
	Queue   *Queue `json:"queue" doc:"The queue read back after the clear: the item that plays (the same one, at the position it had reached) and, as next, only the album's or playlist's upcoming items."`
	Playing bool   `json:"is_playing" doc:"Whether playback is running after the clear. A paused player is paused again."`
	Note    string `json:"note,omitempty" doc:"Something to know about this clear, for example that copies of the playing track sat where your queue ends."`
}

// NotClearedError reports a clear that stopped part way or could not be
// confirmed. Removed are the queued items skipped before it stopped, Queue
// the last queue read (nil when there is none), MarkerLeft whether a copy of
// the playing item that clear_queue added may still be queued (it is not
// known to be: a read that failed or a skip that was not seen says nothing).
type NotClearedError struct {
	Reason     string
	Message    string
	Removed    []Item
	Queue      *Queue
	MarkerLeft bool // JSON marker_may_remain
	Cause      error
	Stop       string // what plays now and where the item was stopped, when it stopped after Spotify moved the player
	// NotQueued (position next) are the new items: the clear stopped before
	// any of them was added, so none is queued.
	NotQueued []string
	// markerSaid is set when Message already says the marker may be queued.
	markerSaid bool
}

func (e *NotClearedError) Error() string {
	msg := e.Message
	if e.Cause != nil {
		msg += " (" + e.Cause.Error() + ")"
	}
	if e.Stop != "" {
		msg += ". " + e.Stop
	}
	if len(e.NotQueued) > 0 {
		msg += ". The new item(s) were NOT queued: " + strings.Join(e.NotQueued, ", ")
	}
	if e.MarkerLeft && !e.markerSaid {
		msg += ". A copy of the playing track that PlayHead queued to find the end of your queue may still be in the queue"
	}
	return msg + "; check get_queue before trying again"
}

func (e *NotClearedError) Unwrap() error { return e.Cause }

// ClearQueue removes the items the user queued and reads the queue back.
//
// Spotify has no endpoint that clears the queue, and its queue read lists the
// user's queued items and the context's (album or playlist) upcoming items as
// one list. So PlayHead queues the playing item once more as a marker:
// Spotify puts an add after the user's items and before the context's, so
// where the marker shows up (k) is how many items the user queued. Then it
// skips k+1 times, onto the marker, checking each skip against the queue it
// read, and seeks the marker to the position the item had reached. The
// context, shuffle and repeat stay as they were, and the marker is used up.
// The skipped items are heard for a moment each, so the tracker is held
// meanwhile and records none of them.
func (s *Service) ClearQueue(ctx context.Context) (*ClearResult, error) {
	defer s.nudge()
	ctx, cancel := context.WithTimeout(ctx, clearTimeout)
	defer cancel()
	pb, err := s.Client.Player(ctx, spotify.LaneInteractive)
	if err != nil {
		return nil, err
	}
	read := time.Now() // when the position was read
	if err := clearable(pb); err != nil {
		return nil, err
	}
	cur := pb.Item
	before, err := s.Client.Queue(ctx)
	if err != nil {
		return nil, err
	}
	if len(before.Queue) == 0 {
		return &ClearResult{Status: StatusAlreadyEmpty, Removed: []Item{}, Queue: toQueue(before), Playing: pb.IsPlaying}, nil
	}
	if before.CurrentlyPlaying == nil || !sameItem(before.CurrentlyPlaying, cur.URI) {
		return nil, &NotClearedError{Reason: ClearMoved, Message: "the item that is playing changed while PlayHead read the queue; nothing was changed", Queue: toQueue(before)}
	}
	if s.Hold != nil {
		release, err := s.Hold(ctx, clearHold)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	dev := pb.Device.ID
	if err := s.Client.AddToQueue(ctx, cur.URI, dev); err != nil {
		return nil, err
	}
	c := &clearRun{s: s, ctx: ctx, dev: dev, marker: cur.URI, before: before}
	k, after, ambiguous, err := c.findMarker()
	if err != nil {
		return nil, err
	}
	removed := items(before.Queue[:k])
	skipped, err := c.skipTo(k, after)
	if err != nil {
		var nc *NotClearedError
		if errors.As(err, &nc) {
			nc.Removed = items(before.Queue[:min(skipped, k)])
			// A refused first skip moved nothing; any other stop came after
			// Spotify accepted a skip, so the player is off the item.
			if nc.Reason != ClearSkipFailed || skipped >= 1 {
				c.stopped(nc, pb, skipped, k, read)
			}
		}
		return nil, err
	}
	// The item was heard until the first skip; a paused one did not move.
	var pos *int64
	if pb.ProgressMS != nil {
		p := resumeAt(*pb.ProgressMS, cur.DurationMS, pb.IsPlaying, c.firstSkip.Sub(read))
		pos = &p
	}
	if !pb.IsPlaying {
		if err := s.Client.Pause(ctx, dev); err != nil {
			return nil, &NotClearedError{Reason: ClearSkipFailed, Removed: removed, Cause: err,
				Message: "your queued items were skipped, but the player could not be paused again, so it is playing"}
		}
	}
	if pos != nil {
		if err := s.Client.Seek(ctx, *pos, dev); err != nil {
			return nil, &NotClearedError{Reason: ClearSkipFailed, Removed: removed, Cause: err,
				Message: "your queued items were skipped, but the track could not be moved back to where it was, so it plays from its start"}
		}
	}
	final, err := c.readBack(k, after)
	if err != nil {
		var nc *NotClearedError
		if errors.As(err, &nc) {
			nc.Removed = removed
		}
		return nil, err
	}
	out := &ClearResult{Status: StatusCleared, Removed: removed, Queue: toQueue(final), Playing: pb.IsPlaying}
	if k == 0 {
		out.Status = StatusAlreadyEmpty
	}
	if ambiguous {
		out.Note = "copies of the playing track sat where your queue ends, and Spotify does not say whose they are: " +
			"PlayHead counted them as yours and removed them, so if one was the album's or playlist's, it was skipped too"
	}
	s.logClear(ctx, out.Status, k)
	return out, nil
}

// clearable refuses a player that clear_queue cannot work on, before it
// changes anything.
func clearable(pb *spotify.Playback) error {
	switch {
	case pb == nil || pb.Device == nil:
		return &spotify.Error{Status: http.StatusNotFound, Reason: "NO_ACTIVE_DEVICE", Message: "Player command failed: No active device found"}
	case pb.Device.IsRestricted:
		return &spotify.Error{Status: http.StatusForbidden, Reason: "DEVICE_NOT_CONTROLLABLE", Message: "Player command failed: Restricted device"}
	case pb.Item == nil || pb.Item.URI == "":
		// A device with nothing loaded: the same answer Spotify gives for a command.
		return &spotify.Error{Status: http.StatusNotFound, Reason: "NO_ACTIVE_DEVICE", Message: "Player command failed: Nothing is playing"}
	case pb.Item.IsLocal || pb.CurrentlyPlayingType == "ad":
		return domain.ConflictCode("not_clearable", "the item that is playing (a local file or an ad) cannot be queued as the marker clear_queue needs; the queue is left as it is")
	}
	return nil
}

// resumeAt is where the playing item goes back to: where it was read, plus
// the time it went on playing until the first skip, short of its end.
func resumeAt(progress, duration int64, playing bool, heard time.Duration) int64 {
	if playing && heard > 0 {
		progress += heard.Milliseconds()
	}
	if duration > 1000 {
		progress = min(progress, duration-1000)
	}
	return max(progress, 0)
}

func (s *Service) logClear(ctx context.Context, status string, k int) {
	if s.Log != nil {
		s.Log.InfoContext(ctx, "player.clear_queue", "status", status, "removed", k)
	}
}

// clearRun is one clear_queue call after the marker was added.
type clearRun struct {
	s         *Service
	ctx       context.Context
	dev       string
	marker    string
	before    *spotify.Queue
	firstSkip time.Time
}

// stopped completes a clear that stopped after skipping: the player may be
// left on a queued item, so it pauses again best-effort if it was paused,
// reads the queue once, and says what plays now and where the item was
// stopped. The item now playing is not among the removed ones.
func (c *clearRun) stopped(nc *NotClearedError, pb *spotify.Playback, skipped, k int, read time.Time) {
	nc.Removed = items(c.before.Queue[:max(min(skipped-1, k), 0)])
	var paused string
	if !pb.IsPlaying {
		if err := c.s.Client.Pause(c.ctx, c.dev); err != nil {
			paused = "; it could not be paused again, so it is playing"
		}
	}
	var now *Item
	if skipped >= 1 && skipped <= k {
		now = toItem(&c.before.Queue[skipped-1])
	}
	if len(c.checks()) > 0 && sleep(c.ctx, c.checks()[0]) == nil {
		if q, err := c.s.Client.Queue(c.ctx); err == nil {
			nc.Queue = toQueue(q)
			if q.CurrentlyPlaying != nil {
				now = toItem(q.CurrentlyPlaying)
			}
		}
	}
	at := time.Duration(0)
	if pb.ProgressMS != nil {
		at = time.Duration(resumeAt(*pb.ProgressMS, pb.Item.DurationMS, pb.IsPlaying, c.firstSkip.Sub(read))) * time.Millisecond
	}
	playing := "another item"
	if now != nil {
		playing = fmt.Sprintf("%s (%s)", now.Name, now.URI)
	}
	state := "is now playing"
	if !pb.IsPlaying && paused == "" {
		state = "is now the current item (paused)"
	}
	nc.Stop = fmt.Sprintf("%s %s; %s (%s) was stopped at %d:%02d%s",
		playing, state, pb.Item.Name, pb.Item.URI, int(at.Minutes()), int(at.Seconds())%60, paused)
}

func (c *clearRun) checks() []time.Duration {
	if c.s.QueueChecks != nil {
		return c.s.QueueChecks
	}
	return DefaultQueueChecks
}

// findMarker reads the queue until the marker shows up and returns its
// position k (the number of items the user queued) and the queue read.
func (c *clearRun) findMarker() (k int, after *spotify.Queue, ambiguous bool, err error) {
	var last *spotify.Queue
	var readErr error
	for _, wait := range c.checks() {
		if err := sleep(c.ctx, wait); err != nil {
			readErr = err
			break
		}
		q, err := c.s.Client.Queue(c.ctx)
		if err != nil {
			readErr = err
			continue
		}
		last, readErr = q, nil
		if q.CurrentlyPlaying == nil || !sameItem(q.CurrentlyPlaying, c.marker) {
			return 0, nil, false, &NotClearedError{Reason: ClearMoved, MarkerLeft: true, Queue: toQueue(q),
				Message: "the item that is playing changed before PlayHead could skip, so nothing was skipped"}
		}
		if ks := markerAt(uris(c.before.Queue), uris(q.Queue), c.marker); len(ks) > 0 {
			return ks[len(ks)-1], q, len(ks) > 1, nil
		}
	}
	switch {
	case last == nil:
		return 0, nil, false, &NotClearedError{Reason: ClearReadFailed, MarkerLeft: true, Cause: readErr,
			Message: "PlayHead queued a copy of the playing track to find the end of your queue, but could not read the queue back, so nothing was skipped"}
	case len(c.before.Queue) >= QueueWindow:
		return 0, nil, false, &NotClearedError{Reason: ClearNotVisible, MarkerLeft: true, Queue: toQueue(last),
			Message: "the queue is longer than the 20 items Spotify shows, so PlayHead cannot see where your queue ends and skipped nothing"}
	}
	return 0, nil, false, &NotClearedError{Reason: ClearMarkerUnseen, MarkerLeft: true, Queue: toQueue(last), Cause: readErr,
		Message: "PlayHead queued a copy of the playing track to find the end of your queue, but it did not show up as expected (the device may be idle, or the queue changed meanwhile), so nothing was skipped"}
}

// skipTo skips k+1 times, onto the marker, and checks each skip in the
// player. It returns how many skips were seen to land.
func (c *clearRun) skipTo(k int, after *spotify.Queue) (int, error) {
	seq := after.Queue
	for i := 1; i <= k+1; i++ {
		if i == 1 {
			c.firstSkip = time.Now()
		}
		if err := c.s.Client.Next(c.ctx, c.dev); err != nil {
			return i - 1, &NotClearedError{Reason: ClearSkipFailed, MarkerLeft: true, Cause: err,
				Message: fmt.Sprintf("Spotify refused skip %d of %d", i, k+1)}
		}
		prevCur := c.marker
		if i > 1 {
			prevCur = seq[i-2].URI
		}
		var last *spotify.Queue
		var readErr error
		landed := false
		for _, wait := range c.checks() {
			if err := sleep(c.ctx, wait); err != nil {
				readErr = err
				break
			}
			q, err := c.s.Client.Queue(c.ctx)
			if err != nil {
				readErr = err
				continue
			}
			last, readErr = q, nil
			if isState(q, seq[i-1].URI, seq[i:], len(seq)) {
				landed = true
				break
			}
			if isState(q, prevCur, seq[i-1:], len(seq)) {
				continue // the skip has not shown yet
			}
			now := "nothing"
			if q.CurrentlyPlaying != nil {
				now = q.CurrentlyPlaying.URI
			}
			return i - 1, &NotClearedError{Reason: ClearUnexpected, MarkerLeft: true, Queue: toQueue(q),
				Message: fmt.Sprintf("skip %d of %d landed on %s instead of %s, so PlayHead stopped skipping", i, k+1, now, seq[i-1].URI)}
		}
		if !landed {
			var q *Queue
			if last != nil {
				q = toQueue(last)
			}
			return i - 1, &NotClearedError{Reason: ClearSkipUnseen, MarkerLeft: true, Queue: q, Cause: readErr,
				Message: fmt.Sprintf("skip %d of %d did not show up in the player, so PlayHead stopped skipping", i, k+1)}
		}
	}
	return k + 1, nil
}

// readBack reads the queue after the clear and checks it: the marker plays
// and only the context's items follow.
func (c *clearRun) readBack(k int, after *spotify.Queue) (*spotify.Queue, error) {
	rest := after.Queue[k+1:]
	var readErr error
	for _, wait := range c.checks() {
		if err := sleep(c.ctx, wait); err != nil {
			readErr = err
			break
		}
		q, err := c.s.Client.Queue(c.ctx)
		if err != nil {
			readErr = err
			continue
		}
		if !isState(q, c.marker, rest, len(after.Queue)) {
			return nil, &NotClearedError{Reason: ClearUnconfirmed, Queue: toQueue(q),
				Message: "your queued items were skipped, but the queue read back afterwards is not the one expected, so the clear is not confirmed"}
		}
		return q, nil
	}
	return nil, &NotClearedError{Reason: ClearReadFailed, Cause: readErr,
		Message: "your queued items were skipped, but PlayHead could not read the queue back, so the clear is not confirmed"}
}

// markerAt returns every position k at which inserting marker into before
// gives after, as Spotify's window of 20 shows it. More than one means
// copies of the marker sat where the user's queue ends.
func markerAt(before, after []string, marker string) []int {
	want := min(len(before)+1, QueueWindow)
	if len(after) != want {
		return nil
	}
	var out []int
	for k := 0; k < want; k++ {
		if after[k] != marker {
			continue
		}
		ok := true
		for i := range after {
			switch {
			case i < k:
				ok = after[i] == before[i]
			case i > k:
				ok = after[i] == before[i-1]
			}
			if !ok {
				break
			}
		}
		if ok {
			out = append(out, k)
		}
	}
	return out
}

// isState tells whether q shows cur playing followed by next. window is the
// length of the read next comes from: when it filled Spotify's window of 20,
// the window has filled again from behind, so only next's length is compared.
func isState(q *spotify.Queue, cur string, next []spotify.Item, window int) bool {
	if q.CurrentlyPlaying == nil || !sameItem(q.CurrentlyPlaying, cur) {
		return false
	}
	if window >= QueueWindow {
		if len(q.Queue) < len(next) {
			return false
		}
	} else if len(q.Queue) != len(next) {
		return false
	}
	for i := range next {
		if q.Queue[i].URI != next[i].URI {
			return false
		}
	}
	return true
}

// sameItem tells whether it is uri, or Spotify's relinked version of it.
func sameItem(it *spotify.Item, uri string) bool {
	return it.URI == uri || (it.LinkedFrom != nil && it.LinkedFrom.URI == uri)
}

func uris(in []spotify.Item) []string {
	out := make([]string, len(in))
	for i := range in {
		out[i] = in[i].URI
	}
	return out
}

func items(in []spotify.Item) []Item {
	out := []Item{}
	for i := range in {
		if it := toItem(&in[i]); it != nil {
			out = append(out, *it)
		}
	}
	return out
}

func toQueue(q *spotify.Queue) *Queue {
	return &Queue{Current: toItem(q.CurrentlyPlaying), Next: items(q.Queue)}
}
