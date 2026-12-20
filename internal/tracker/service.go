package tracker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/catalog"
	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Service answers questions about the tracker and playback for the API.
type Service struct {
	Store  *Store
	Poller *Poller
	// HoldUntil, when set, says until when a Spotify lane is held after a
	// 429 (zero when open); the status reports it.
	HoldUntil func(lane spotify.Lane) time.Time
}

// DeviceInfo is a Spotify Connect device.
type DeviceInfo struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type" doc:"Spotify's device type, for example Computer, Smartphone or Speaker."`
	VolumePercent  *int64 `json:"volume_percent,omitempty"`
	SupportsVolume bool   `json:"supports_volume"`
}

// PlayInfo is the open play of the current track.
type PlayInfo struct {
	ID         string    `json:"id"`
	StartedAt  time.Time `json:"started_at"`
	ListenedMS int64     `json:"listened_ms"`
}

// NowPlaying is the playback state as the tracker last saw it.
type NowPlaying struct {
	Status     string           `json:"status" enum:"playing,paused,idle,private,disconnected,unknown" doc:"playing or paused: a track is loaded. idle: nothing is active. private: a private session, which is not recorded. disconnected: the tracker cannot ask Spotify (see tracker status). unknown: the tracker has not polled yet."`
	ObservedAt *time.Time       `json:"observed_at,omitempty" doc:"When the tracker last asked Spotify."`
	ProgressMS int64            `json:"progress_ms" doc:"Position in the track at observed_at. While playing, the position now is progress_ms plus the time since observed_at."`
	Track      *catalog.Track   `json:"track,omitempty"`
	Device     *DeviceInfo      `json:"device,omitempty"`
	Context    *catalog.Context `json:"context,omitempty"`
	Shuffle    bool             `json:"shuffle"`
	Repeat     string           `json:"repeat" enum:"off,track,context"`
	Disallows  []string         `json:"disallows" doc:"Player actions Spotify refuses right now, for example skipping_prev or toggling_shuffle."`
	Play       *PlayInfo        `json:"play,omitempty"`
	Seq        int64            `json:"seq" doc:"Increases on every status, track or device transition."`
	ServerTime time.Time        `json:"server_time" doc:"The server's clock when this answer was made; compare with observed_at instead of using the client's clock."`
}

// Now returns the last observed playback state.
func (s *Service) Now(ctx context.Context) (*NowPlaying, error) {
	db := s.Store.DB.R
	out := &NowPlaying{Status: "unknown", Repeat: "off", Disallows: []string{}, ServerTime: s.Store.Clock.Now().UTC()}
	var observed int64
	var trackID, playID, deviceID, contextID sql.NullString
	var volume sql.NullInt64
	var disallows string
	err := db.QueryRowContext(ctx, `SELECT status, observed_at, track_id, play_id, progress_ms, device_id, context_id, shuffle, repeat_mode,
		volume_percent, disallows, seq FROM playback_state WHERE id = 1`).
		Scan(&out.Status, &observed, &trackID, &playID, &out.ProgressMS, &deviceID, &contextID, &out.Shuffle, &out.Repeat, &volume, &disallows, &out.Seq)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	at := domain.FromMS(observed)
	out.ObservedAt = &at
	_ = json.Unmarshal([]byte(disallows), &out.Disallows)
	if out.Disallows == nil {
		out.Disallows = []string{}
	}
	if trackID.Valid {
		if out.Track, err = catalog.GetTrack(ctx, db, trackID.String); err != nil && !errors.As(err, new(domain.NotFoundError)) {
			return nil, err
		}
	}
	if deviceID.Valid {
		d := &DeviceInfo{}
		err := db.QueryRowContext(ctx, `SELECT id, name, type, supports_volume FROM devices WHERE id = ?`, deviceID.String).
			Scan(&d.ID, &d.Name, &d.Type, &d.SupportsVolume)
		if err == nil {
			if volume.Valid {
				d.VolumePercent = &volume.Int64
			}
			out.Device = d
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if contextID.Valid {
		if out.Context, err = catalog.GetContext(ctx, db, contextID.String); err != nil && !errors.As(err, new(domain.NotFoundError)) {
			return nil, err
		}
	}
	if playID.Valid {
		p := &PlayInfo{}
		var started int64
		err := db.QueryRowContext(ctx, `SELECT id, started_at, listened_ms FROM plays WHERE id = ?`, playID.String).Scan(&p.ID, &started, &p.ListenedMS)
		if err == nil {
			p.StartedAt = domain.FromMS(started)
			out.Play = p
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	return out, nil
}

// Status is the tracker's health.
type Status struct {
	Enabled           bool       `json:"enabled" doc:"False when tracking is switched off in the configuration."`
	Paused            bool       `json:"paused" doc:"True when an administrator paused tracking."`
	Polling           bool       `json:"polling" doc:"True when the tracker is asking Spotify."`
	Problem           string     `json:"problem,omitempty" doc:"Why the tracker is not polling."`
	LastPollAt        *time.Time `json:"last_poll_at,omitempty"`
	LastOKAt          *time.Time `json:"last_ok_at,omitempty"`
	LastError         string     `json:"last_error,omitempty"`
	LastErrorAt       *time.Time `json:"last_error_at,omitempty"`
	ConsecutiveErrors int        `json:"consecutive_errors"`
	PlaysRecorded     int64      `json:"plays_recorded"`
	RateLimitedUntil  *time.Time `json:"rate_limited_until,omitempty" doc:"While Spotify rate limits the playback poller: when polling resumes."`
	// BackgroundHeldUntil is the background lane's hold.
	BackgroundHeldUntil *time.Time `json:"background_held_until,omitempty" doc:"While background Spotify calls (metadata enrichment, the library check) are held after Spotify answered 429: when they resume. Tracking and user actions are not held by it."`
}

// Status reports the tracker's health.
func (s *Service) Status(ctx context.Context) (*Status, error) {
	h, err := s.Store.Health(ctx)
	if err != nil {
		return nil, err
	}
	out := &Status{Enabled: s.Poller.Opts.Enabled, Paused: h.Paused, Problem: s.Poller.Problem(), LastPollAt: h.LastPollAt, LastOKAt: h.LastOKAt,
		LastErrorAt: h.LastErrorAt, ConsecutiveErrors: h.ConsecutiveErrors}
	if h.ConsecutiveErrors > 0 {
		out.LastError = h.LastError
	}
	switch {
	case !out.Enabled:
		out.Problem = "tracking is switched off in the configuration (tracker.enabled)"
	case h.Paused:
		out.Problem = "tracking is paused"
	}
	out.Polling = out.Problem == ""
	if s.HoldUntil != nil {
		if t := s.HoldUntil(spotify.LanePoller); !t.IsZero() {
			out.RateLimitedUntil = &t
		}
		if t := s.HoldUntil(spotify.LaneBackground); !t.IsZero() {
			out.BackgroundHeldUntil = &t
		}
	}
	err = s.Store.DB.R.QueryRowContext(ctx, `SELECT count(*) FROM plays`).Scan(&out.PlaysRecorded)
	return out, err
}

// SetPaused pauses or resumes tracking and applies it at once.
func (s *Service) SetPaused(ctx context.Context, paused bool) (*Status, error) {
	if err := s.Store.SetPaused(ctx, paused); err != nil {
		return nil, err
	}
	s.Poller.Tick(ctx)
	return s.Status(ctx)
}

// PollNow asks Spotify once, outside the schedule, and returns the state.
func (s *Service) PollNow(ctx context.Context) (*NowPlaying, error) {
	s.Poller.Tick(ctx)
	return s.Now(ctx)
}
