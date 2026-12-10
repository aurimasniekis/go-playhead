package tracker

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/catalog"
	"github.com/aurimasniekis/go-playhead/internal/events"
	"github.com/aurimasniekis/go-playhead/internal/store"
)

// EventTrack describes a track in an event.
type EventTrack struct {
	ID         string              `json:"id" doc:"PlayHead's track id."`
	URI        string              `json:"uri" doc:"Spotify URI."`
	Kind       string              `json:"kind" enum:"track,episode,local"`
	Name       string              `json:"name"`
	Artists    []catalog.ArtistRef `json:"artists"`
	Album      *catalog.AlbumRef   `json:"album,omitempty"`
	DurationMS int64               `json:"duration_ms"`
}

// EventDevice describes a device in an event.
type EventDevice struct {
	ID   string `json:"id" doc:"PlayHead's device id."`
	Name string `json:"name"`
	Type string `json:"type"`
}

// EventContext describes what playback started from.
type EventContext struct {
	URI  string `json:"uri"`
	Type string `json:"type"`
	Name string `json:"name,omitempty"`
}

// TrackStarted is the payload of playhead.track.started.v1.
type TrackStarted struct {
	PlayID      string        `json:"play_id"`
	Track       EventTrack    `json:"track"`
	StartedAt   time.Time     `json:"started_at"`
	ProgressMS  int64         `json:"progress_ms" doc:"Position in the track when PlayHead first saw it."`
	ReasonStart string        `json:"reason_start" doc:"trackdone, next, repeat, appload or unknown."`
	Device      *EventDevice  `json:"device,omitempty"`
	Context     *EventContext `json:"context,omitempty"`
	Shuffle     bool          `json:"shuffle"`
	Repeat      string        `json:"repeat,omitempty"`
}

// TrackFinished is the payload of playhead.track.finished.v1.
type TrackFinished struct {
	PlayID     string        `json:"play_id"`
	Track      EventTrack    `json:"track"`
	StartedAt  time.Time     `json:"started_at"`
	EndedAt    time.Time     `json:"ended_at"`
	ListenedMS int64         `json:"listened_ms" doc:"Time listened, without pauses."`
	Completed  bool          `json:"completed" doc:"Played to (nearly) the end."`
	Skipped    bool          `json:"skipped" doc:"Cut short by another track."`
	Counted    bool          `json:"counted" doc:"Listened long enough to count as a play in the statistics."`
	Uncertain  bool          `json:"uncertain" doc:"Timing or listened time is an estimate."`
	EndReason  string        `json:"end_reason" doc:"trackdone, next, stopped, paused_timeout, private or gap."`
	Segment    int           `json:"segment" doc:"2 and up when the play was continued after a long pause: the earlier finished event of this play_id is superseded."`
	Device     *EventDevice  `json:"device,omitempty"`
	Context    *EventContext `json:"context,omitempty"`
}

// PlaybackChanged is the payload of the playback paused, resumed and stopped events.
type PlaybackChanged struct {
	PlayID     string       `json:"play_id,omitempty"`
	Track      *EventTrack  `json:"track,omitempty"`
	ProgressMS int64        `json:"progress_ms"`
	PausedMS   int64        `json:"paused_ms,omitempty" doc:"How long playback was paused (resumed only)."`
	Device     *EventDevice `json:"device,omitempty"`
	At         time.Time    `json:"at"`
}

// DeviceChangedEvent is the payload of playhead.device.changed.v1.
type DeviceChangedEvent struct {
	From   *EventDevice `json:"from,omitempty"`
	To     EventDevice  `json:"to"`
	PlayID string       `json:"play_id,omitempty"`
	At     time.Time    `json:"at"`
}

// Event kinds.
var (
	KindTrackStarted = events.Register(events.Kind{Entity: "track", Action: "started", Version: 1, Example: TrackStarted{},
		Trigger: "the tracker sees a track or episode start playing. The key is the play id."})
	KindTrackFinished = events.Register(events.Kind{Entity: "track", Action: "finished", Version: 1, Example: TrackFinished{},
		Trigger: "a play ends: the track ran out, another started, the player stopped, a pause outlasted `tracker.pause_grace`, " +
			"or the tracker lost sight of the player. The key is the play id."})
	KindPlaybackPaused = events.Register(events.Kind{Entity: "playback", Action: "paused", Version: 1, Example: PlaybackChanged{},
		Trigger: "playback is paused. The key is the play id."})
	KindPlaybackResumed = events.Register(events.Kind{Entity: "playback", Action: "resumed", Version: 1, Example: PlaybackChanged{},
		Trigger: "playback continues after a pause, also when the pause was long enough to have finished the play. The key is the play id."})
	KindPlaybackStopped = events.Register(events.Kind{Entity: "playback", Action: "stopped", Version: 1, Example: PlaybackChanged{},
		Trigger: "the player goes idle: nothing is loaded any more. The key is the last play id, when there was one."})
	KindDeviceChanged = events.Register(events.Kind{Entity: "device", Action: "changed", Version: 1, Example: DeviceChangedEvent{},
		Trigger: "playback moves to another Spotify device. The key is the new device's id."})
)

// eventLoader reads what events describe, inside the store's transaction.
type eventLoader struct {
	ctx context.Context
	q   store.Execer
}

func (l eventLoader) track(uri string) (*EventTrack, error) {
	var id string
	err := l.q.QueryRowContext(l.ctx, `SELECT id FROM tracks WHERE spotify_uri = ?`, uri).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := catalog.GetTrack(l.ctx, l.q, id)
	if err != nil {
		return nil, err
	}
	return &EventTrack{ID: t.ID, URI: t.URI, Kind: t.Kind, Name: t.Name, Artists: t.Artists, Album: t.Album, DurationMS: t.DurationMS}, nil
}

func (l eventLoader) device(key string) (*EventDevice, error) {
	if key == "" {
		return nil, nil
	}
	d := &EventDevice{}
	var err error
	if rest, ok := strings.CutPrefix(key, "name:"); ok {
		name, typ, _ := strings.Cut(rest, "|")
		err = l.q.QueryRowContext(l.ctx, `SELECT id, name, type FROM devices WHERE spotify_device_id IS NULL AND name = ? AND type = ?`, name, typ).
			Scan(&d.ID, &d.Name, &d.Type)
	} else {
		err = l.q.QueryRowContext(l.ctx, `SELECT id, name, type FROM devices WHERE spotify_device_id = ?`, key).Scan(&d.ID, &d.Name, &d.Type)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return d, err
}

func (l eventLoader) context(uri string) (*EventContext, error) {
	if uri == "" {
		return nil, nil
	}
	c := &EventContext{URI: uri}
	err := l.q.QueryRowContext(l.ctx, `SELECT type, name FROM contexts WHERE uri = ?`, uri).Scan(&c.Type, &c.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return c, err
}

// emit writes the events of one step to the outbox. It runs in the same
// transaction as the step, so an effect is recorded exactly once: a failed
// save rolls the events back with the state, and the step is taken again.
func (s *Store) emit(ctx context.Context, tx *sql.Tx, now time.Time, fx []Effect) error {
	if s.Events == nil || !s.Events.Enabled {
		return nil
	}
	l := eventLoader{ctx: ctx, q: tx}
	for _, e := range fx {
		p := e.Play
		var track *EventTrack
		var dev *EventDevice
		var err error
		if p.ID != "" {
			if track, err = l.track(p.URI); err != nil {
				return err
			}
			if dev, err = l.device(p.DeviceKey); err != nil {
				return err
			}
		}
		switch e.Kind {
		case PlayOpened, PlayClosed:
			if track == nil {
				continue
			}
			pc, err := l.context(p.ContextURI)
			if err != nil {
				return err
			}
			if e.Kind == PlayOpened {
				err = s.Events.Append(ctx, tx, now, KindTrackStarted, p.ID, TrackStarted{PlayID: p.ID, Track: *track, StartedAt: p.StartedAt.UTC(),
					ProgressMS: p.StartProgressMS, ReasonStart: p.ReasonStart, Device: dev, Context: pc, Shuffle: p.Shuffle, Repeat: p.Repeat})
			} else {
				err = s.Events.Append(ctx, tx, now, KindTrackFinished, p.ID, TrackFinished{PlayID: p.ID, Track: *track, StartedAt: p.StartedAt.UTC(),
					EndedAt: p.EndedAt.UTC(), ListenedMS: p.ListenedMS, Completed: p.Completed, Skipped: p.Skipped,
					Counted: p.ListenedMS >= s.MinPlay.Milliseconds(), Uncertain: p.Uncertain, EndReason: p.EndReason, Segment: p.Segment,
					Device: dev, Context: pc})
			}
			if err != nil {
				return err
			}
		case PlaybackPaused, PlaybackResumed, PlayReopened, PlaybackStopped:
			kind := KindPlaybackPaused
			switch e.Kind {
			case PlaybackResumed, PlayReopened:
				kind = KindPlaybackResumed
			case PlaybackStopped:
				kind = KindPlaybackStopped
			}
			body := PlaybackChanged{PlayID: p.ID, Track: track, ProgressMS: p.LastProgressMS, PausedMS: e.PausedMS, Device: dev, At: e.At.UTC()}
			if e.Kind == PlayReopened && !p.PausedAt.IsZero() {
				body.PausedMS = e.At.Sub(p.PausedAt).Milliseconds()
			}
			if err := s.Events.Append(ctx, tx, now, kind, p.ID, body); err != nil {
				return err
			}
		case DeviceChanged:
			to, err := l.device(e.ToDevice)
			if err != nil {
				return err
			}
			if to == nil {
				continue
			}
			from, err := l.device(e.FromDevice)
			if err != nil {
				return err
			}
			if err := s.Events.Append(ctx, tx, now, KindDeviceChanged, to.ID, DeviceChangedEvent{From: from, To: *to, PlayID: p.ID, At: e.At.UTC()}); err != nil {
				return err
			}
		}
	}
	return nil
}
