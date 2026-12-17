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

// maxPlayableLookups bounds the track lookups that explain an unconfirmed add.
const maxPlayableLookups = 10

// Why an item was not confirmed in the queue.
const (
	ReasonNoActiveDevice   = "no_active_device"
	ReasonDeviceRestricted = "device_restricted"
	ReasonOtherDevice      = "other_device"
	ReasonNotPlayable      = "not_playable"
	ReasonNotSeen          = "not_seen"
	ReasonUnverified       = "unverified"
	ReasonSpotifyError     = "spotify_error"
	ReasonNotSent          = "not_sent"
)

// QueuedItem is the outcome of queueing one URI.
type QueuedItem struct {
	URI       string `json:"uri"`
	Confirmed bool   `json:"confirmed" doc:"True when the item was seen in Spotify's queue after the add."`
	SeenAs    string `json:"seen_as,omitempty" doc:"The URI the queue shows when Spotify relinked the track to the version that plays in the account's market."`
	Reason    string `json:"reason,omitempty" enum:"no_active_device,device_restricted,other_device,not_playable,not_seen,unverified,spotify_error,not_sent" doc:"Why the item is not confirmed."`
	Message   string `json:"message,omitempty"`
}

// QueueResult is a successful add: every item was seen in the queue.
type QueueResult struct {
	Status string       `json:"status" enum:"queued" doc:"Always queued: every item was seen in Spotify's queue. Anything less is an error (queue_not_confirmed)."`
	Items  []QueuedItem `json:"items"`
}

// NotQueuedError reports an add that Spotify accepted (or partly accepted)
// but that could not be confirmed in the queue, with the outcome per item.
// Cause is the Spotify error that stopped the adds, when one did.
type NotQueuedError struct {
	Items []QueuedItem
	Cause error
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
	return msg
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
	for _, it := range items {
		if !it.Confirmed {
			return nil, &NotQueuedError{Items: items, Cause: cause}
		}
	}
	return &QueueResult{Status: "queued", Items: items}, nil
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
		lvl = slog.LevelWarn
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

func countQueue(q *spotify.Queue, before *spotify.Queue) queueCounts {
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
	for i := range q.Queue {
		add(&q.Queue[i])
	}
	// An item that started playing since the first read has left the queue.
	if before != nil && q.CurrentlyPlaying != nil && (before.CurrentlyPlaying == nil || before.CurrentlyPlaying.URI != q.CurrentlyPlaying.URI) {
		add(q.CurrentlyPlaying)
	}
	return c
}

// confirm reads the queue until every sent item shows up (at most
// len(QueueChecks) reads), then explains the items that did not.
func (s *Service) confirm(ctx context.Context, sent []string, before *spotify.Queue, deviceID string) []QueuedItem {
	items := make([]QueuedItem, len(sent))
	if len(sent) == 0 {
		return items
	}
	base := countQueue(before, nil)
	want := map[string]int{}
	for _, u := range sent {
		want[u]++
	}
	checks := s.QueueChecks
	if checks == nil {
		checks = DefaultQueueChecks
	}
	var after *queueCounts
	var readErr error
	for _, wait := range checks {
		if err := sleep(ctx, wait); err != nil {
			readErr = err
			break
		}
		q, err := s.Client.Queue(ctx)
		if err != nil {
			readErr = err
			if spotify.IsStatus(err, http.StatusTooManyRequests) {
				break
			}
			continue
		}
		c := countQueue(q, before)
		after, readErr = &c, nil
		done := true
		for u, n := range want {
			done = done && c.n[u]-base.n[u] >= n
		}
		if done {
			break
		}
	}
	// Mark the occurrences seen, in order.
	left := map[string]int{}
	if after != nil {
		for u := range want {
			left[u] = after.n[u] - base.n[u]
		}
	}
	var missing []int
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
	if len(missing) == 0 {
		return items
	}
	if after == nil {
		msg := "Spotify accepted the add, but PlayHead could not read the queue to confirm it"
		if readErr != nil {
			msg += " (" + readErr.Error() + ")"
		}
		msg += "; check get_queue before adding it again, so it is not queued twice"
		for _, i := range missing {
			items[i].Reason, items[i].Message = ReasonUnverified, msg
		}
		return items
	}
	s.explain(ctx, items, missing, deviceID)
	return items
}

// explain sets the reason for the items that did not show up in the queue:
// the track cannot play in the account's market, or the device is the
// problem, or Spotify dropped it without saying why.
func (s *Service) explain(ctx context.Context, items []QueuedItem, missing []int, deviceID string) {
	reason, msg := ReasonNotSeen, "Spotify accepted the add, but the item did not appear in the queue within a few seconds. "+
		"Spotify drops adds to a device that is idle or asleep without an error; it can also show an item late, and its queue lists only the next 20 items. "+
		"Check get_queue (and list_devices) before adding it again, so it is not queued twice"
	if pb, err := s.Client.Player(ctx, spotify.LaneInteractive); err == nil {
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
		t, err := s.Client.Track(ctx, id)
		if err != nil || t.IsPlayable == nil || *t.IsPlayable {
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
