package player

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Where AddToQueue puts the items.
const (
	PositionEnd  = "end"
	PositionNext = "next"
)

// AddToQueueAt queues tracks or episodes at position end (behind what is
// queued, the default) or next (in front of it, see PlayNext).
func (s *Service) AddToQueueAt(ctx context.Context, uris []string, deviceID, position string) (*QueueResult, error) {
	switch position {
	case "", PositionEnd:
		return s.AddToQueue(ctx, uris, deviceID)
	case PositionNext:
		return s.PlayNext(ctx, uris, deviceID)
	}
	return nil, domain.Invalid("position", "must be end or next")
}

// PlayNext queues the items in front of what the user queued. Spotify only
// appends, so it clears the user's queue (ClearQueue: the removed items are
// the k the user queued), then adds the new items and the removed ones again,
// in their original order, and confirms them all by reading the queue back.
// The playing item keeps its position and the tracker records nothing extra
// (ClearQueue holds it).
//
// Nothing is changed when the new items cannot be queued (a track that does
// not exist or cannot play in the account's market is refused before the
// clear), when the device is not the playing one, or when 20 or more items
// are queued: Spotify shows 20 items, so PlayHead cannot see all of them to
// put them back (that refusal has added the marker clear_queue needs, a copy
// of the playing track, and nothing else).
//
// Once the queue is cleared every add is tried, whatever happens to the
// others, so an add that fails never leaves the rest of the user's items out.
// The error names the removed items that are known not to be back, apart from
// those that may be queued.
func (s *Service) PlayNext(ctx context.Context, uris []string, deviceID string) (*QueueResult, error) {
	list, err := itemURIs("uris", uris, 20)
	if err != nil {
		return nil, err
	}
	if deviceID != "" {
		pb, err := s.Client.Player(ctx, spotify.LaneInteractive)
		if err != nil {
			return nil, err
		}
		if pb != nil && pb.Device != nil && pb.Device.ID != deviceID {
			return nil, domain.Conflict("position next works on the playing device (%s), not on device_id %s; transfer playback to that device first, or leave device_id out. Nothing was changed", pb.Device.ID, deviceID)
		}
	}
	if err := s.queueable(ctx, list); err != nil {
		return nil, err
	}
	cleared, err := s.ClearQueue(ctx)
	if err != nil {
		var nc *NotClearedError
		if errors.As(err, &nc) {
			nc.NotQueued = list
			if nc.Reason == ClearNotVisible {
				nc.Message = "your queue is longer than the 20 items Spotify shows, so PlayHead cannot see all of it to put it back behind the new items. " +
					"PlayHead skipped nothing and added nothing but the marker (a copy of the playing track that may still be queued). Use position end, or clear_queue first"
				nc.markerSaid = true
			}
		}
		return nil, err
	}
	removed := cleared.Removed
	all := append([]string(nil), list...)
	for _, it := range removed {
		all = append(all, it.URI)
	}
	var rest []string // what follows the user's queue, to tell the context's items from ours
	if cleared.Queue != nil {
		for _, it := range cleared.Queue.Next {
			rest = append(rest, it.URI)
		}
	}
	items, cause := s.addAll(ctx, all, deviceID, rest)
	for _, it := range items {
		s.logItem(ctx, it, deviceID)
	}
	nq := &NotQueuedError{Items: items, Cause: cause, Removed: len(removed)}
	status := StatusQueued
	failed := false
	for i, it := range items {
		switch {
		case it.Confirmed:
			continue
		case it.Reason == ReasonBeyondWindow:
			status = StatusAcceptedUnverified
			continue
		}
		failed = true
		if i < len(list) {
			continue
		}
		switch it.Reason {
		case ReasonNotSeen, ReasonUnverified:
			nq.MayBeQueued = append(nq.MayBeQueued, removed[i-len(list)])
		default:
			nq.NotRestored = append(nq.NotRestored, removed[i-len(list)])
		}
	}
	if failed {
		return nil, nq
	}
	restored := items[len(list):]
	out := &QueueResult{Status: status, Items: items[:len(list)], Restored: &restored}
	if q, err := s.Client.Queue(ctx); err == nil {
		out.Queue = toQueue(q)
	}
	return out, nil
}

// queueable refuses, before anything is changed, a new track that does not
// exist or cannot play in the account's market: Spotify would drop its add
// after the user's queue was cleared.
func (s *Service) queueable(ctx context.Context, list []string) error {
	for _, u := range list {
		id, ok := strings.CutPrefix(u, "spotify:track:")
		if !ok {
			continue
		}
		t, err := s.Client.Track(ctx, id)
		switch {
		case spotify.IsStatus(err, http.StatusNotFound) || spotify.IsStatus(err, http.StatusBadRequest):
			return domain.Invalid("uris", "%s was not found on Spotify; nothing was changed", u)
		case err != nil:
			return err
		case t.IsPlayable != nil && !*t.IsPlayable:
			why := "it is not available"
			if t.Restrictions != nil && t.Restrictions.Reason != "" {
				why = "restriction: " + t.Restrictions.Reason
			}
			return domain.ConflictCode("not_playable", "%s cannot be played in the account's market (%s), so Spotify would drop it; nothing was changed", u, why)
		}
	}
	return nil
}

// addAll adds every URI in order, going on after one that is refused (a 429,
// an expired login or a network error stops it: the rest would fail too), and
// confirms the ones sent by their position in the queue read back. context is
// the queue that follows the user's items. It returns one outcome per URI and
// the first error from Spotify.
func (s *Service) addAll(ctx context.Context, all []string, deviceID string, rest []string) ([]QueuedItem, error) {
	defer s.nudge()
	var cause error
	stopped := false
	sent := make([]string, 0, len(all))
	at := make([]int, 0, len(all)) // sent[j] is all[at[j]]
	items := make([]QueuedItem, len(all))
	for i, u := range all {
		items[i].URI = u
		if stopped {
			items[i].Reason, items[i].Message = ReasonNotSent, "not sent: Spotify stopped accepting adds"
			continue
		}
		if err := s.Client.AddToQueue(ctx, u, deviceID); err != nil {
			if cause == nil {
				cause = err
			}
			items[i].Reason, items[i].Message = ReasonSpotifyError, "Spotify refused the add: "+err.Error()
			var se *spotify.Error
			stopped = !errors.As(err, &se) || se.Status == http.StatusTooManyRequests || se.Status == http.StatusUnauthorized
			continue
		}
		sent, at = append(sent, u), append(at, i)
	}
	for j, it := range s.confirmByPosition(ctx, sent, deviceID, rest) {
		items[at[j]] = it
	}
	return items, cause
}

// confirmByPosition reads the queue until every sent item shows up in front of
// the rest of the queue, in order (the sent items are the first of the queue,
// so item j is looked for among the first len(sent) places, skipping the
// ones an item dropped by Spotify leaves out), at most len(QueueChecks)
// times. An item behind Spotify's 20 shown is beyond_window, unless the
// device or the track say it was dropped.
func (s *Service) confirmByPosition(ctx context.Context, sent []string, deviceID string, rest []string) []QueuedItem {
	if len(sent) == 0 {
		return []QueuedItem{}
	}
	checks := s.QueueChecks
	if checks == nil {
		checks = DefaultQueueChecks
	}
	var last *spotify.Queue
	var items []QueuedItem
	var missing, beyond []int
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
		last, readErr = q, nil
		items, missing, beyond = matchPrefix(sent, q)
		if len(missing) == 0 {
			break
		}
	}
	if last == nil {
		items = make([]QueuedItem, len(sent))
		msg := "Spotify accepted the add, but PlayHead could not read the queue to confirm it"
		if readErr != nil {
			msg += " (" + readErr.Error() + ")"
		}
		msg += "; check get_queue before adding it again, so it is not queued twice"
		for i, u := range sent {
			items[i] = QueuedItem{URI: u, Reason: ReasonUnverified, Message: msg}
		}
		return items
	}
	if len(missing)+len(beyond) > 0 {
		base := countItems(rest)
		after := countQueue(last, nil, 0)
		if len(missing) > 0 {
			explain(ctx, s.Client, items, missing, deviceID, base, after, false)
		}
		if len(beyond) > 0 {
			explain(ctx, s.Client, items, beyond, deviceID, base, after, true)
		}
	}
	return items
}

// matchPrefix matches the sent URIs, in order, against the first places of the
// queue. An item not found is beyond when the window of 20 is full and the
// places searched reach its end, and missing otherwise.
func matchPrefix(sent []string, q *spotify.Queue) (items []QueuedItem, missing, beyond []int) {
	items = make([]QueuedItem, len(sent))
	span := min(len(sent), len(q.Queue))
	full := len(q.Queue) >= QueueWindow && len(sent) > len(q.Queue)
	pos := 0
	for i, u := range sent {
		items[i].URI = u
		found := false
		for j := pos; j < span; j++ {
			it := &q.Queue[j]
			if it.URI == u || (it.LinkedFrom != nil && it.LinkedFrom.URI == u) {
				items[i].Confirmed, pos, found = true, j+1, true
				if it.URI != u {
					items[i].SeenAs = it.URI
				}
				break
			}
		}
		switch {
		case found:
		case full:
			beyond = append(beyond, i)
		default:
			missing = append(missing, i)
		}
	}
	// Only an item after the last one found can be behind the window: one before
	// a found item was left out (dropped), so it is missing.
	lastFound := -1
	for i := range items {
		if items[i].Confirmed {
			lastFound = i
		}
	}
	var still []int
	for _, i := range beyond {
		if i < lastFound {
			missing = append(missing, i)
		} else {
			still = append(still, i)
		}
	}
	slices.Sort(missing)
	return items, missing, still
}

func countItems(uris []string) queueCounts {
	c := queueCounts{n: map[string]int{}, seenAs: map[string]string{}}
	for _, u := range uris {
		c.n[u]++
	}
	return c
}
