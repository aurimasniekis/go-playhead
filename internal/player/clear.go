package player

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Status of a clear that was not an error.
const (
	StatusCleared      = "cleared"
	StatusAlreadyEmpty = "already_empty"
)

// ClearResult is a queue that was cleared (or was empty), read back.
type ClearResult struct {
	Status  string `json:"status" enum:"cleared,already_empty" doc:"cleared: the queue was read back and is empty. already_empty: there was nothing to clear and playback was not touched. A queue that is still not empty is an error (queue_not_cleared)."`
	Removed []Item `json:"removed" doc:"The items the queue held before, in order (Spotify shows at most 20). Add them again with add_to_queue to restore them."`
	Queue   *Queue `json:"queue" doc:"The queue read back after the clear: what plays now, and no next items."`
	Playing bool   `json:"is_playing" doc:"Whether playback is running after the clear. A paused player stays paused."`
}

// NotClearedError reports a clear after which the queue was not read back
// empty: Remaining are the items still in it (none when it could not be read).
type NotClearedError struct {
	Remaining []Item
	Cause     error
}

func (e *NotClearedError) Error() string {
	if e.Cause != nil && len(e.Remaining) == 0 {
		return "the queue was cleared on Spotify's side, but PlayHead could not read it back to confirm (" + e.Cause.Error() + "); check get_queue"
	}
	return fmt.Sprintf("%d items are still in the queue after the clear: this Spotify client keeps its queue when playback is restarted; check get_queue", len(e.Remaining))
}

func (e *NotClearedError) Unwrap() error { return e.Cause }

// ClearQueue empties the queue and reads it back to confirm.
//
// Spotify has no endpoint that clears the queue. Skipping through it would
// play (and record) every queued item, so PlayHead starts the item that is
// playing again as a single-item playback, at the position it had reached:
// a new playback has only that item, so the queue is gone. The track keeps
// playing (a short gap of about a second is possible while the device
// restarts it), a paused player stays paused, and the context (album or
// playlist) the item came from is dropped, which Spotify's queue lists as
// upcoming items too, so they go with it. Playback stops after this item.
//
// The cleared items are returned, so a caller can put some back.
func (s *Service) ClearQueue(ctx context.Context) (*ClearResult, error) {
	defer s.nudge()
	pb, err := s.Client.Player(ctx, spotify.LaneInteractive)
	if err != nil {
		return nil, err
	}
	if pb == nil || pb.Device == nil {
		return nil, &spotify.Error{Status: http.StatusNotFound, Reason: "NO_ACTIVE_DEVICE", Message: "Player command failed: No active device found"}
	}
	if pb.Device.IsRestricted {
		return nil, &spotify.Error{Status: http.StatusForbidden, Reason: "DEVICE_NOT_CONTROLLABLE", Message: "Player command failed: Restricted device"}
	}
	read := time.Now()
	before, err := s.Client.Queue(ctx)
	if err != nil {
		return nil, err
	}
	removed := items(before.Queue)
	if len(before.Queue) == 0 {
		return &ClearResult{Status: StatusAlreadyEmpty, Removed: removed, Queue: toQueue(before), Playing: pb.IsPlaying}, nil
	}
	cur := pb.Item
	switch {
	case cur == nil || cur.URI == "":
		return nil, domain.Conflict("nothing is playing, so there is no item to keep playing; the queue is left as it is")
	case cur.IsLocal || pb.CurrentlyPlayingType == "ad":
		return nil, domain.Conflict("the item that is playing (a local file or an ad) cannot be restarted on its own; the queue is left as it is")
	}
	var pos *int64
	if pb.ProgressMS != nil {
		p := *pb.ProgressMS
		if pb.IsPlaying {
			p += time.Since(read).Milliseconds()
		}
		if cur.DurationMS > 1000 {
			p = min(p, cur.DurationMS-1000)
		}
		pos = &p
	}
	if err := s.Client.Play(ctx, spotify.PlayRequest{DeviceID: pb.Device.ID, URIs: []string{cur.URI}, PositionMS: pos}); err != nil {
		return nil, err
	}
	if !pb.IsPlaying {
		if err := s.Client.Pause(ctx, pb.Device.ID); err != nil {
			return nil, fmt.Errorf("the queue was cleared but the player could not be paused again, so it is playing: %w", err)
		}
	}
	checks := s.QueueChecks
	if checks == nil {
		checks = DefaultQueueChecks
	}
	var after *spotify.Queue
	var readErr error
	for _, wait := range checks {
		if err := sleep(ctx, wait); err != nil {
			readErr = err
			break
		}
		q, err := s.Client.Queue(ctx)
		if err != nil {
			readErr = err
			continue
		}
		after, readErr = q, nil
		if len(q.Queue) == 0 {
			break
		}
	}
	switch {
	case after == nil:
		return nil, &NotClearedError{Cause: readErr}
	case len(after.Queue) > 0:
		return nil, &NotClearedError{Remaining: items(after.Queue)}
	}
	return &ClearResult{Status: StatusCleared, Removed: removed, Queue: toQueue(after), Playing: pb.IsPlaying}, nil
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
