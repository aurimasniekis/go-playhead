package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/catalog"
	"github.com/aurimasniekis/go-playhead/internal/changes"
	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Bits of plays.sources.
const (
	SourceLive   = 1
	SourceRecent = 2
	SourceImport = 4
)

// Store persists the tracker's state and plays.
type Store struct {
	domain.Deps
	// MinPlay is how long a play must be listened to to count in statistics.
	MinPlay time.Duration

	// The catalogue ids of what was playing at the last save, so a poll
	// that sees the same item does not rewrite the catalogue.
	cacheURI, cacheTrack string
	cacheAt              time.Time
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

const playCols = `p.id, t.spotify_uri, p.started_at, p.ended_at, p.last_seen_at, p.listened_ms, p.duration_ms, p.start_progress_ms,
	p.last_progress_ms, p.max_progress_ms, p.paused, p.paused_at, p.pauses, p.seeks, p.segment,
	coalesce(d.spotify_device_id, CASE WHEN d.id IS NULL THEN '' ELSE 'name:' || d.name || '|' || d.type END),
	coalesce(c.uri, ''), coalesce(p.shuffle, 0), p.repeat_mode, p.reason_start, p.end_reason, p.completed, p.skipped, p.uncertain`

const playFrom = ` FROM plays p JOIN tracks t ON t.id = p.track_id LEFT JOIN devices d ON d.id = p.device_id LEFT JOIN contexts c ON c.id = p.context_id`

func scanPlay(sc interface{ Scan(...any) error }) (*Play, error) {
	var p Play
	var started, lastSeen int64
	var ended, pausedAt sql.NullInt64
	if err := sc.Scan(&p.ID, &p.URI, &started, &ended, &lastSeen, &p.ListenedMS, &p.DurationMS, &p.StartProgressMS, &p.LastProgressMS,
		&p.MaxProgressMS, &p.Paused, &pausedAt, &p.Pauses, &p.Seeks, &p.Segment, &p.DeviceKey, &p.ContextURI, &p.Shuffle, &p.Repeat,
		&p.ReasonStart, &p.EndReason, &p.Completed, &p.Skipped, &p.Uncertain); err != nil {
		return nil, err
	}
	p.StartedAt, p.LastSeenAt = domain.FromMS(started), domain.FromMS(lastSeen)
	if ended.Valid {
		p.EndedAt = domain.FromMS(ended.Int64)
	}
	if pausedAt.Valid {
		p.PausedAt = domain.FromMS(pausedAt.Int64)
	}
	return &p, nil
}

// Load rebuilds the state after a restart from the saved playback state, the
// open play and the last closed one.
func (s *Store) Load(ctx context.Context) (State, error) {
	var st State
	var observed int64
	var idleSince sql.NullInt64
	err := s.DB.R.QueryRowContext(ctx, `SELECT ps.status, ps.observed_at, ps.idle_polls, ps.idle_since, ps.seq,
			coalesce(d.spotify_device_id, CASE WHEN d.id IS NULL THEN '' ELSE 'name:' || d.name || '|' || d.type END)
		FROM playback_state ps LEFT JOIN devices d ON d.id = ps.device_id WHERE ps.id = 1`).
		Scan(&st.Status, &observed, &st.IdlePolls, &idleSince, &st.Seq, &st.DeviceKey)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return st, err
	default:
		st.ObservedAt = domain.FromMS(observed)
		if idleSince.Valid {
			st.IdleSince = domain.FromMS(idleSince.Int64)
		}
	}
	st.Play, err = scanPlay(s.DB.R.QueryRowContext(ctx, `SELECT `+playCols+playFrom+` WHERE p.ended_at IS NULL`))
	if errors.Is(err, sql.ErrNoRows) {
		st.Play, err = nil, nil
	}
	if err != nil {
		return st, err
	}
	st.Last, err = scanPlay(s.DB.R.QueryRowContext(ctx, `SELECT `+playCols+playFrom+` WHERE p.ended_at IS NOT NULL AND p.sources & 1 = 1
		ORDER BY p.ended_at DESC, p.id DESC LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		st.Last, err = nil, nil
	}
	return st, err
}

func (s *Store) updatePlay(ctx context.Context, tx *sql.Tx, now time.Time, p *Play) error {
	_, err := tx.ExecContext(ctx, `UPDATE plays SET started_at = ?, ended_at = ?, last_seen_at = ?, listened_ms = ?, duration_ms = ?, last_progress_ms = ?,
		max_progress_ms = ?, paused = ?, paused_at = ?, pauses = ?, seeks = ?, segment = ?, end_reason = ?, completed = ?, skipped = ?, uncertain = ?,
		updated_at = ?, revision = revision + 1 WHERE id = ?`,
		p.StartedAt.UnixMilli(), nullTime(p.EndedAt), p.LastSeenAt.UnixMilli(), p.ListenedMS, p.DurationMS, p.LastProgressMS, p.MaxProgressMS,
		p.Paused, nullTime(p.PausedAt), p.Pauses, p.Seeks, p.Segment, p.EndReason, p.Completed, p.Skipped, p.Uncertain, now.UnixMilli(), p.ID)
	return err
}

// Save persists one step in a single transaction: the catalogue rows of what
// is playing, opened, closed and reopened plays, the open play's progress,
// the playback state, the change feed and the events. pb is what Spotify
// answered (nil when nothing is active or Spotify was not asked).
func (s *Store) Save(ctx context.Context, prev, next State, fx []Effect, pb *spotify.Playback, o Obs, now time.Time) error {
	var cachedURI, cachedTrack string
	err := s.Tx(ctx, func(tx *sql.Tx, _ time.Time) error {
		var trackID, deviceID, contextID string
		var err error
		record := pb != nil && pb.Item != nil && o.Kind != ObsNone && next.Status != StatusPrivate
		if record {
			if s.cacheURI == pb.Item.URI && now.Sub(s.cacheAt) < 10*time.Minute && now.Sub(s.cacheAt) >= 0 {
				trackID = s.cacheTrack
			} else {
				if trackID, err = catalog.UpsertItem(ctx, tx, now, pb.Item); err != nil {
					return err
				}
				cachedURI, cachedTrack = pb.Item.URI, trackID
			}
			if contextID, err = catalog.UpsertContext(ctx, tx, now, pb.Context); err != nil {
				return err
			}
		}
		if pb != nil && next.Status != StatusPrivate {
			if deviceID, err = catalog.UpsertDevice(ctx, tx, now, pb.Device); err != nil {
				return err
			}
		}
		ms := now.UnixMilli()
		for _, e := range fx {
			p := e.Play
			switch e.Kind {
			case PlayOpened:
				if trackID == "" {
					return errors.New("tracker: a play was opened without an item")
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO plays(id, track_id, started_at, last_seen_at, listened_ms, duration_ms, start_progress_ms,
						last_progress_ms, max_progress_ms, segment, device_id, context_id, shuffle, repeat_mode, reason_start, source, sources,
						created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'live', ?, ?, ?)`,
					p.ID, trackID, p.StartedAt.UnixMilli(), p.LastSeenAt.UnixMilli(), p.ListenedMS, p.DurationMS, p.StartProgressMS, p.LastProgressMS,
					p.MaxProgressMS, p.Segment, nullStr(deviceID), nullStr(contextID), p.Shuffle, p.Repeat, p.ReasonStart, SourceLive, ms, ms); err != nil {
					return err
				}
				if err := catalog.MarkFirstPlayed(ctx, tx, trackID, p.StartedAt); err != nil {
					return err
				}
				if err := changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindPlay, ID: p.ID, Action: changes.Created}); err != nil {
					return err
				}
			case PlayClosed, PlayReopened:
				if err := s.updatePlay(ctx, tx, now, &p); err != nil {
					return err
				}
				if err := changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindPlay, ID: p.ID, Action: changes.Updated}); err != nil {
					return err
				}
			}
			if err := s.observe(ctx, tx, e); err != nil {
				return err
			}
		}
		playID := ""
		if p := next.Play; p != nil {
			playID = p.ID
			if err := s.updatePlay(ctx, tx, now, p); err != nil {
				return err
			}
		}
		var volume any
		disallows := "[]"
		shuffle, repeat := false, "off"
		if pb != nil && next.Status != StatusPrivate {
			if pb.Device != nil && pb.Device.VolumePercent != nil {
				volume = *pb.Device.VolumePercent
			}
			var list []string
			for k, v := range pb.Actions.Disallows {
				if v {
					list = append(list, k)
				}
			}
			sort.Strings(list)
			if b, err := json.Marshal(list); err == nil && len(list) > 0 {
				disallows = string(b)
			}
			shuffle = pb.ShuffleState
			if pb.RepeatState != "" {
				repeat = pb.RepeatState
			}
		}
		progress := int64(0)
		if record {
			progress = o.ProgressMS
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO playback_state(id, observed_at, status, track_id, play_id, progress_ms, device_id, context_id, shuffle,
				repeat_mode, volume_percent, disallows, idle_polls, idle_since, seq) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET observed_at = excluded.observed_at, status = excluded.status, track_id = excluded.track_id,
				play_id = excluded.play_id, progress_ms = excluded.progress_ms, device_id = excluded.device_id, context_id = excluded.context_id,
				shuffle = excluded.shuffle, repeat_mode = excluded.repeat_mode, volume_percent = excluded.volume_percent,
				disallows = excluded.disallows, idle_polls = excluded.idle_polls, idle_since = excluded.idle_since, seq = excluded.seq,
				revision = revision + 1`,
			ms, next.Status, nullStr(trackID), nullStr(playID), progress, nullStr(deviceID), nullStr(contextID), shuffle, repeat, volume, disallows,
			next.IdlePolls, nullTime(next.IdleSince), next.Seq); err != nil {
			return err
		}
		// A seek bumps Seeks, not Seq; clients extrapolating progress need to hear of it.
		seeked := prev.Play != nil && next.Play != nil && prev.Play.ID == next.Play.ID && next.Play.Seeks != prev.Play.Seeks
		if next.Seq != prev.Seq || len(fx) > 0 || seeked {
			if err := changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindPlayback, ID: "state", Action: changes.Updated}); err != nil {
				return err
			}
		}
		return s.emit(ctx, tx, now, fx)
	})
	if err == nil && cachedURI != "" {
		s.cacheURI, s.cacheTrack, s.cacheAt = cachedURI, cachedTrack, now
	}
	return err
}

var effectNames = map[EffectKind]string{PlayOpened: "play_opened", PlayClosed: "play_closed", PlayReopened: "play_reopened",
	PlaybackPaused: "paused", PlaybackResumed: "resumed", PlaybackStopped: "stopped", DeviceChanged: "device_changed"}

// observe logs a transition for diagnosis (pruned after tracker.observation_retention).
func (s *Store) observe(ctx context.Context, tx *sql.Tx, e Effect) error {
	sum := map[string]any{"seq": e.Seq}
	if e.Play.ID != "" {
		sum["play_id"], sum["uri"], sum["progress_ms"], sum["listened_ms"] = e.Play.ID, e.Play.URI, e.Play.LastProgressMS, e.Play.ListenedMS
		if e.Play.EndReason != "" {
			sum["end_reason"] = e.Play.EndReason
		}
	}
	if e.Kind == DeviceChanged {
		sum["from"], sum["to"] = e.FromDevice, e.ToDevice
	}
	b, _ := json.Marshal(sum)
	_, err := tx.ExecContext(ctx, `INSERT INTO playback_observations(at, kind, summary) VALUES (?, ?, ?)`, e.At.UnixMilli(), effectNames[e.Kind], string(b))
	return err
}

// PruneObservations deletes transition log rows older than keep.
func (s *Store) PruneObservations(ctx context.Context, keep time.Duration) error {
	_, err := s.DB.W.ExecContext(ctx, `DELETE FROM playback_observations WHERE at < ?`, s.Clock.Now().Add(-keep).UnixMilli())
	return err
}

// Health is the poller's persisted health.
type Health struct {
	Paused            bool
	LastPollAt        *time.Time
	LastOKAt          *time.Time
	LastError         string
	LastErrorAt       *time.Time
	ConsecutiveErrors int
}

// Health reads the poller state.
func (s *Store) Health(ctx context.Context) (Health, error) {
	var h Health
	var poll, ok, errAt sql.NullInt64
	err := s.DB.R.QueryRowContext(ctx, `SELECT paused, last_poll_at, last_ok_at, last_error, last_error_at, consecutive_errors FROM poller_state WHERE id = 1`).
		Scan(&h.Paused, &poll, &ok, &h.LastError, &errAt, &h.ConsecutiveErrors)
	if errors.Is(err, sql.ErrNoRows) {
		return h, nil
	}
	h.LastPollAt, h.LastOKAt, h.LastErrorAt = domain.FromNullMS(poll), domain.FromNullMS(ok), domain.FromNullMS(errAt)
	return h, err
}

// RecordPoll stores the outcome of a poll ("" for success).
func (s *Store) RecordPoll(ctx context.Context, now time.Time, problem string) error {
	ms := now.UnixMilli()
	if problem == "" {
		_, err := s.DB.W.ExecContext(ctx, `INSERT INTO poller_state(id, last_poll_at, last_ok_at, updated_at) VALUES (1, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET last_poll_at = excluded.last_poll_at, last_ok_at = excluded.last_ok_at, consecutive_errors = 0,
				updated_at = excluded.updated_at`, ms, ms, ms)
		return err
	}
	_, err := s.DB.W.ExecContext(ctx, `INSERT INTO poller_state(id, last_poll_at, last_error, last_error_at, consecutive_errors, updated_at)
			VALUES (1, ?, ?, ?, 1, ?)
		ON CONFLICT(id) DO UPDATE SET last_poll_at = excluded.last_poll_at, last_error = excluded.last_error, last_error_at = excluded.last_error_at,
			consecutive_errors = consecutive_errors + 1, updated_at = excluded.updated_at`, ms, problem, ms, ms)
	return err
}

// SetPaused pauses or resumes tracking (an administrator's switch).
func (s *Store) SetPaused(ctx context.Context, paused bool) error {
	return s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO poller_state(id, paused, updated_at) VALUES (1, ?, ?)
			ON CONFLICT(id) DO UPDATE SET paused = excluded.paused, updated_at = excluded.updated_at`, paused, now.UnixMilli()); err != nil {
			return err
		}
		action := "tracker.resume"
		if paused {
			action = "tracker.pause"
		}
		if err := domain.Audit(ctx, tx, now, action, "tracker", "tracker", nil); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindTracker, ID: "tracker", Action: changes.Updated})
	})
}
