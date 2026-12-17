package player

import (
	"context"
	"errors"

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
// A queue of 20 or more of the user's items is refused before anything is
// skipped: Spotify shows 20 items, so PlayHead cannot see all of them to put
// them back. If a removed item cannot be put back, the error names it.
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
	cleared, err := s.ClearQueue(ctx)
	if err != nil {
		var nc *NotClearedError
		if errors.As(err, &nc) && nc.Reason == ClearNotVisible {
			nc.Message = "your queue is longer than the 20 items Spotify shows, so PlayHead cannot see all of it to put it back behind the new items, " +
				"and skipped and added nothing; use position end, or clear_queue first"
		}
		return nil, err
	}
	removed := cleared.Removed
	all := append([]string(nil), list...)
	for _, it := range removed {
		all = append(all, it.URI)
	}
	res, err := s.addList(ctx, all, deviceID)
	if err != nil {
		return nil, s.notRestored(err, all, list, removed)
	}
	out := &QueueResult{Status: res.Status, Items: res.Items[:len(list)], Restored: res.Items[len(list):]}
	if out.Restored == nil {
		out.Restored = []QueuedItem{}
	}
	if q, err := s.Client.Queue(ctx); err == nil {
		out.Queue = toQueue(q)
	}
	return out, nil
}

// notRestored turns an add that failed after the user's queue was cleared
// into a NotQueuedError that lists the removed items that are not back.
func (s *Service) notRestored(err error, all, list []string, removed []Item) error {
	var nq *NotQueuedError
	if !errors.As(err, &nq) {
		// The first add failed: nothing was queued.
		items := make([]QueuedItem, len(all))
		for i, u := range all {
			items[i] = QueuedItem{URI: u, Reason: ReasonNotSent, Message: "not sent: an earlier add failed"}
		}
		items[0].Reason, items[0].Message = ReasonSpotifyError, "Spotify refused the add: "+err.Error()
		nq = &NotQueuedError{Items: items, Cause: err}
	}
	var lost []Item
	for i, it := range removed {
		if i+len(list) < len(nq.Items) {
			if q := nq.Items[i+len(list)]; q.Confirmed || q.Reason == ReasonBeyondWindow {
				continue
			}
		}
		lost = append(lost, it)
	}
	nq.NotRestored = lost
	return nq
}
