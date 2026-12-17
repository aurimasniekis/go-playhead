package player

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// DefaultQueueChecks are the waits before the reads of the queue that confirm
// an add: Spotify shows a queued item after a moment, and three reads within
// about 2.5 s are enough without calling it in a loop.
var DefaultQueueChecks = []time.Duration{250 * time.Millisecond, 750 * time.Millisecond, 1500 * time.Millisecond}

// QueueWindow is how many items Spotify's queue endpoint lists: the next 20.
// An item added behind a longer queue cannot be seen.
const QueueWindow = 20

// Status of an add that was not an error.
const (
	StatusQueued             = "queued"
	StatusAcceptedUnverified = "accepted_unverified"
)

// queueAPI is what confirming an add reads from Spotify.
type queueAPI interface {
	Queue(ctx context.Context) (*spotify.Queue, error)
	Player(ctx context.Context, lane spotify.Lane) (*spotify.Playback, error)
	Track(ctx context.Context, id string) (*spotify.Item, error)
}

// maxPlayableLookups bounds the track lookups that explain an unconfirmed add.
const maxPlayableLookups = 10

// Why an item was not confirmed in the queue.
const (
	ReasonNoActiveDevice   = "no_active_device"
	ReasonDeviceRestricted = "device_restricted"
	ReasonOtherDevice      = "other_device"
	ReasonNotPlayable      = "not_playable"
	ReasonNotSeen          = "not_seen"
	ReasonBeyondWindow     = "beyond_window"
	ReasonUnverified       = "unverified"
	ReasonSpotifyError     = "spotify_error"
	ReasonNotSent          = "not_sent"
)

// QueuedItem is the outcome of queueing one URI.
type QueuedItem struct {
	URI       string `json:"uri"`
	Confirmed bool   `json:"confirmed" doc:"True when the item was seen in Spotify's queue after the add."`
	SeenAs    string `json:"seen_as,omitempty" doc:"The URI the queue shows when Spotify relinked the track to the version that plays in the account's market."`
	Reason    string `json:"reason,omitempty" enum:"no_active_device,device_restricted,other_device,not_playable,not_seen,beyond_window,unverified,spotify_error,not_sent" doc:"Why the item is not confirmed. beyond_window: the queue is longer than the 20 items Spotify shows, nothing is wrong with the device or the track, and the item is probably queued but cannot be seen."`
	Message   string `json:"message,omitempty"`
}

// QueueResult is an add that was not shown to be dropped.
type QueueResult struct {
	Status string       `json:"status" enum:"queued,accepted_unverified" doc:"queued: every item was seen in Spotify's queue. accepted_unverified: Spotify accepted the add and nothing is wrong, but the queue is longer than the 20 items it shows, so the items (confirmed: false, reason beyond_window) cannot be seen; do not add them again. An add that is shown to be dropped is an error (queue_not_confirmed)."`
	Items  []QueuedItem `json:"items" doc:"The items you asked to queue, in order."`
	// Set for position next only.
	Restored *[]QueuedItem `json:"restored,omitempty" doc:"position next only: the items that were queued before and were put back behind the new ones, in their original order."`
	Queue    *Queue        `json:"queue,omitempty" doc:"position next only: the queue read back at the end, so the final order is visible: the new items first, then the restored ones. Absent when it could not be read."`
}

// NotQueuedError reports an add that Spotify accepted (or partly accepted)
// but that could not be confirmed in the queue, with the outcome per item.
// Cause is the Spotify error that stopped the adds, when one did.
type NotQueuedError struct {
	Items []QueuedItem
	Cause error
	// Position next only. Removed is how many of the user's queued items it
	// removed to make room. NotRestored are those known not to be queued (the
	// add was refused or not sent, or Spotify drops it); MayBeQueued are those
	// that were accepted but not seen, or lie behind the 20 items Spotify shows.
	Removed     int
	NotRestored []Item
	MayBeQueued []Item
}

func (e *NotQueuedError) Error() string {
	n := 0
	var first *QueuedItem
	for i := range e.Items {
		if !e.Items[i].Confirmed {
			n++
			if first == nil {
				first = &e.Items[i]
			}
		}
	}
	if first == nil {
		return "every item was queued"
	}
	msg := fmt.Sprintf("%d of %d items are not confirmed in the Spotify queue", n, len(e.Items))
	if first.Message != "" {
		msg += ": " + first.Message
	}
	if note := e.RestoreNote(); note != "" {
		msg += ". " + note
	}
	return msg
}

// RestoreNote says what became of the user's queued items that position next
// removed ("" for any other add): which are known not to be queued, which may
// be, or that all were put back.
func (e *NotQueuedError) RestoreNote() string {
	list := func(in []Item) string {
		names := make([]string, len(in))
		for i, it := range in {
			names[i] = fmt.Sprintf("%s (%s)", it.Name, it.URI)
		}
		return strings.Join(names, ", ")
	}
	var parts []string
	if len(e.NotRestored) > 0 {
		parts = append(parts, fmt.Sprintf("Play next removed your queued items to put the new ones first; these %d were not put back and are no longer in your queue: %s. Add them again with add_to_queue",
			len(e.NotRestored), list(e.NotRestored)))
	}
	if len(e.MayBeQueued) > 0 {
		parts = append(parts, fmt.Sprintf("these %d of your queued items were added again but not confirmed, so they may be queued: %s. Check get_queue before adding them again, so they are not queued twice",
			len(e.MayBeQueued), list(e.MayBeQueued)))
	}
	if len(parts) == 0 && e.Removed > 0 {
		return "Your previously queued items were put back in their original order"
	}
	return strings.Join(parts, ". ")
}

func (e *NotQueuedError) Unwrap() error { return e.Cause }

// AddToQueue queues tracks or episodes, in order, and confirms each one by
// reading the queue back. Spotify answers a queue add with success once it
// has accepted the request, not once the device has queued the item: adds to
// an idle device and tracks that cannot play in the account's market are
// dropped without an error. An item that does not show up is reported with
// the likely reason as a *NotQueuedError.
func (s *Service) AddToQueue(ctx context.Context, uris []string, deviceID string) (*QueueResult, error) {
	list, err := itemURIs("uris", uris, 20)
	if err != nil {
		return nil, err
	}
	return s.addList(ctx, list, deviceID)
}

// addList queues the URIs, in order, and confirms them.
func (s *Service) addList(ctx context.Context, list []string, deviceID string) (*QueueResult, error) {
	defer s.nudge()
	before, err := s.Client.Queue(ctx)
	if err != nil {
		var se *spotify.Error
		if !errors.As(err, &se) || se.Status == http.StatusTooManyRequests || se.Status == http.StatusUnauthorized {
			return nil, err
		}
		before = &spotify.Queue{} // no queue to read (no device yet): the add tells
	}
	sent := len(list)
	var cause error
	for i, u := range list {
		if err := s.Client.AddToQueue(ctx, u, deviceID); err != nil {
			if i == 0 {
				return nil, err
			}
			sent, cause = i, err
			break
		}
	}
	items := s.confirm(ctx, list[:sent], before, deviceID)
	for i := sent; i < len(list); i++ {
		it := QueuedItem{URI: list[i], Reason: ReasonNotSent, Message: "not sent: an earlier add failed"}
		if i == sent {
			it.Reason, it.Message = ReasonSpotifyError, "Spotify refused the add: "+cause.Error()
		}
		items = append(items, it)
	}
	for _, it := range items {
		s.logItem(ctx, it, deviceID)
	}
	status := StatusQueued
	for _, it := range items {
		switch {
		case it.Confirmed:
		case it.Reason == ReasonBeyondWindow:
			status = StatusAcceptedUnverified
		default:
			return nil, &NotQueuedError{Items: items, Cause: cause}
		}
	}
	return &QueueResult{Status: status, Items: items}, nil
}

func (s *Service) logItem(ctx context.Context, it QueuedItem, deviceID string) {
	if s.Log == nil {
		return
	}
	attrs := []any{"uri", it.URI, "confirmed", it.Confirmed}
	if it.SeenAs != "" {
		attrs = append(attrs, "seen_as", it.SeenAs)
	}
	if deviceID != "" {
		attrs = append(attrs, "device_id", deviceID)
	}
	lvl := slog.LevelInfo
	if !it.Confirmed {
		if it.Reason != ReasonBeyondWindow {
			lvl = slog.LevelWarn
		}
		attrs = append(attrs, "reason", it.Reason)
	}
	s.Log.Log(ctx, lvl, "player.queue", attrs...)
}

// queueCounts counts the URIs in a queue read. An entry counts for its own URI
// and, when Spotify relinked it, for the URI that was asked for.
type queueCounts struct {
	n      map[string]int
	seenAs map[string]string
}

// windowTrim is how many positions at the end of both reads to ignore when
// the adds are checked: when the queue fills Spotify's window of 20 in both,
// the items added push the last len(sent) items out of the window, so the tail
// of the two reads is not comparable (an item of the same URI that left the
// window would read as "not added", one that came into it as "added").
func windowTrim(before, after *spotify.Queue, sent int) int {
	if len(before.Queue) >= QueueWindow && len(after.Queue) >= QueueWindow {
		return sent
	}
	return 0
}

// beyondWindow tells whether an item that is missing from the queue may
// simply lie behind the 20 items Spotify shows: the window is full and the
// queue before the add plus the items added no longer fits in it.
func beyondWindow(before, after *spotify.Queue, sent int) bool {
	return len(after.Queue) >= QueueWindow && len(before.Queue)+sent > QueueWindow
}

// countQueue counts a queue read without its last trim entries. An item that
// started playing since the read named by before has left the queue: it is
// counted too (before nil: not).
func countQueue(q *spotify.Queue, before *spotify.Queue, trim int) queueCounts {
	c := queueCounts{n: map[string]int{}, seenAs: map[string]string{}}
	add := func(it *spotify.Item) {
		if it == nil || it.URI == "" {
			return
		}
		c.n[it.URI]++
		if it.LinkedFrom != nil && it.LinkedFrom.URI != "" && it.LinkedFrom.URI != it.URI {
			c.n[it.LinkedFrom.URI]++
			c.seenAs[it.LinkedFrom.URI] = it.URI
		}
	}
	for i := range q.Queue[:max(0, len(q.Queue)-trim)] {
		add(&q.Queue[i])
	}
	if before != nil && q.CurrentlyPlaying != nil && (before.CurrentlyPlaying == nil || before.CurrentlyPlaying.URI != q.CurrentlyPlaying.URI) {
		add(q.CurrentlyPlaying)
	}
	return c
}

// satisfied tells whether every sent URI gained as many entries as were sent.
func satisfied(want map[string]int, base, after queueCounts) bool {
	for u, n := range want {
		if after.n[u]-base.n[u] < n {
			return false
		}
	}
	return true
}

// match marks the sent items that the queue gained, in order, and returns the
// positions of those it did not.
func match(sent []string, base, after queueCounts) (items []QueuedItem, missing []int) {
	items = make([]QueuedItem, len(sent))
	left := map[string]int{}
	for _, u := range sent {
		left[u] = after.n[u] - base.n[u]
	}
	for i, u := range sent {
		items[i].URI = u
		if left[u] > 0 {
			left[u]--
			items[i].Confirmed = true
			items[i].SeenAs = after.seenAs[u]
			continue
		}
		missing = append(missing, i)
	}
	return items, missing
}

// confirm reads the queue until every sent item shows up (at most
// len(QueueChecks) reads), then explains the items that did not.
func (s *Service) confirm(ctx context.Context, sent []string, before *spotify.Queue, deviceID string) []QueuedItem {
	checks := s.QueueChecks
	if checks == nil {
		checks = DefaultQueueChecks
	}
	return confirmWith(ctx, s.Client, checks, sent, before, deviceID)
}

func confirmWith(ctx context.Context, c queueAPI, checks []time.Duration, sent []string, before *spotify.Queue, deviceID string) []QueuedItem {
	if len(sent) == 0 {
		return []QueuedItem{}
	}
	want := map[string]int{}
	for _, u := range sent {
		want[u]++
	}
	var base, after queueCounts
	var last *spotify.Queue
	var readErr error
	for _, wait := range checks {
		if err := sleep(ctx, wait); err != nil {
			readErr = err
			break
		}
		q, err := c.Queue(ctx)
		if err != nil {
			readErr = err
			if spotify.IsStatus(err, http.StatusTooManyRequests) {
				break
			}
			continue
		}
		trim := windowTrim(before, q, len(sent))
		base, after, last, readErr = countQueue(before, nil, trim), countQueue(q, before, trim), q, nil
		if satisfied(want, base, after) {
			break
		}
	}
	if last == nil {
		items, _ := match(sent, queueCounts{n: map[string]int{}}, queueCounts{n: map[string]int{}})
		msg := "Spotify accepted the add, but PlayHead could not read the queue to confirm it"
		if readErr != nil {
			msg += " (" + readErr.Error() + ")"
		}
		msg += "; check get_queue before adding it again, so it is not queued twice"
		for i := range items {
			items[i].Reason, items[i].Message = ReasonUnverified, msg
		}
		return items
	}
	items, missing := match(sent, base, after)
	if len(missing) > 0 {
		explain(ctx, c, items, missing, deviceID, base, after, beyondWindow(before, last, len(sent)))
	}
	return items
}

// explain sets the reason for the items that did not show up in the queue:
// the track cannot play in the account's market, or the device is the
// problem, or Spotify dropped it without saying why.
//
// When the queue is longer than the 20 items Spotify shows and nothing is
// wrong with the device or the track, the item is not "not seen" but
// beyond_window: probably queued, behind the window.
func explain(ctx context.Context, c queueAPI, items []QueuedItem, missing []int, deviceID string, base, after queueCounts, beyond bool) {
	reason, msg := ReasonNotSeen, "Spotify accepted the add, but the item did not appear in the queue within a few seconds. "+
		"Spotify drops adds to a device that is idle or asleep without an error; it can also show an item late. "+
		"Check get_queue (and list_devices) before adding it again, so it is not queued twice"
	if beyond {
		reason, msg = ReasonBeyondWindow, "Spotify accepted the add and nothing is wrong with the device or the track, but its queue shows only the next "+
			"20 items and this one lies behind them, so it cannot be seen. It is probably queued: do not add it again"
	}
	// used counts the entries of the queue that confirmed items account for.
	used := map[string]int{}
	for _, it := range items {
		if it.Confirmed {
			used[it.URI]++
		}
	}
	pb, perr := c.Player(ctx, spotify.LaneInteractive)
	if perr != nil && beyond {
		// The device cannot be checked, so "nothing is wrong with it" is not known.
		reason, msg = ReasonUnverified, "Spotify accepted the add and its queue shows only the next 20 items, so this one may lie behind them, "+
			"but PlayHead could not check the device ("+perr.Error()+"); check get_queue and list_devices before adding it again, so it is not queued twice"
	}
	if perr == nil {
		switch {
		case pb == nil || pb.Device == nil:
			reason, msg = ReasonNoActiveDevice, "Spotify accepted the add, but no device is playing, so nothing was queued; "+
				"start playback on a device (or transfer playback to one from list_devices) and add it again"
		case pb.Device.IsRestricted:
			reason, msg = ReasonDeviceRestricted, "Spotify accepted the add, but the active device does not accept commands from apps"
		case deviceID != "" && pb.Device.ID != deviceID:
			reason, msg = ReasonOtherDevice, "Spotify accepted the add for device_id "+deviceID+
				", but playback is on another device; transfer playback to that device first, or add it without device_id"
		}
	}
	looked := 0
	for _, i := range missing {
		items[i].Reason, items[i].Message = reason, msg
		id, ok := strings.CutPrefix(items[i].URI, "spotify:track:")
		if !ok || looked >= maxPlayableLookups {
			continue
		}
		looked++
		t, err := c.Track(ctx, id)
		if err != nil {
			continue
		}
		// Spotify relinked the track and the queue does not say so
		// (no linked_from): the version that plays is in the queue.
		if t.URI != "" && t.URI != items[i].URI && after.n[t.URI]-base.n[t.URI]-used[t.URI] > 0 {
			used[t.URI]++
			items[i].Confirmed, items[i].SeenAs, items[i].Reason, items[i].Message = true, t.URI, "", ""
			continue
		}
		if t.IsPlayable == nil || *t.IsPlayable {
			continue
		}
		why := "it is not available"
		if t.Restrictions != nil && t.Restrictions.Reason != "" {
			why = "restriction: " + t.Restrictions.Reason
		}
		items[i].Reason = ReasonNotPlayable
		items[i].Message = "Spotify accepted the add, but the track cannot be played in the account's market (" + why +
			") and Spotify drops it from the queue; search again (results now say playable) and pick a version that is not playable: false"
	}
}

// sleep waits d or until ctx ends. It uses real time, not the service clock:
// the wait is for Spotify, which runs on real time even in tests.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
