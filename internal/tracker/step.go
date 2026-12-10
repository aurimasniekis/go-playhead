// Package tracker turns polls of Spotify's playback state into plays. The
// decision logic is the pure function Step; Store persists what it decides
// and Poller drives it.
package tracker

import "time"

// Playback statuses.
const (
	StatusPlaying      = "playing"
	StatusPaused       = "paused"
	StatusIdle         = "idle"
	StatusPrivate      = "private"
	StatusDisconnected = "disconnected"
)

// Reasons a play started.
const (
	StartTrackDone = "trackdone" // the previous track played to its end
	StartNext      = "next"      // the previous track was cut short
	StartRepeat    = "repeat"    // the same track started over
	StartAppLoad   = "appload"   // playback began from silence
	StartUnknown   = "unknown"
)

// Reasons a play ended.
const (
	EndTrackDone     = "trackdone"
	EndNext          = "next"           // something else started before the end
	EndStopped       = "stopped"        // the player went idle
	EndPausedTimeout = "paused_timeout" // paused longer than the grace period
	EndPrivate       = "private"        // a private session began
	EndGap           = "gap"            // the tracker lost sight of the player (downtime, errors)
)

// ObsKind classifies one poll result.
type ObsKind int

// Observation kinds.
const (
	ObsNone    ObsKind = iota // nothing active, an advert, or an item Spotify does not describe
	ObsItem                   // a track, episode or local file
	ObsPrivate                // a private session (not recorded unless configured)
)

// Obs is what one poll saw.
type Obs struct {
	Kind       ObsKind
	URI        string
	DurationMS int64
	Playing    bool
	ProgressMS int64
	// DeviceKey identifies the active device ("" when unknown).
	DeviceKey  string
	ContextURI string
	Shuffle    bool
	Repeat     string
}

// Play is a play as the tracker follows it.
type Play struct {
	ID              string
	URI             string
	StartedAt       time.Time
	EndedAt         time.Time // zero while open
	LastSeenAt      time.Time
	ListenedMS      int64
	DurationMS      int64
	StartProgressMS int64
	LastProgressMS  int64
	MaxProgressMS   int64
	Paused          bool
	PausedAt        time.Time
	Pauses          int
	Seeks           int
	Segment         int
	DeviceKey       string
	ContextURI      string
	Shuffle         bool
	Repeat          string
	ReasonStart     string
	EndReason       string
	Completed       bool
	Skipped         bool
	Uncertain       bool
}

// State is everything Step needs to remember between polls.
type State struct {
	Status string
	// Play is the open play, Last the most recently closed one (a resume
	// after a long pause reopens it).
	Play *Play
	Last *Play
	// DeviceKey is the last known active device.
	DeviceKey string
	IdlePolls int
	IdleSince time.Time
	// Seq counts status, track and device transitions.
	Seq        int64
	ObservedAt time.Time
}

// EffectKind names what happened.
type EffectKind int

// Effects.
const (
	PlayOpened EffectKind = iota
	PlayClosed
	PlayReopened
	PlaybackPaused
	PlaybackResumed
	PlaybackStopped
	DeviceChanged
)

// Effect is one thing Step decided. Play is a copy at that moment.
type Effect struct {
	Kind EffectKind
	Play Play
	At   time.Time
	// Seq is the state sequence number of the transition.
	Seq int64
	// PausedMS is how long playback was paused (PlaybackResumed).
	PausedMS int64
	// FromDevice and ToDevice are device keys (DeviceChanged).
	FromDevice, ToDevice string
}

// Config tunes Step.
type Config struct {
	// Interval is the polling interval while playing.
	Interval time.Duration
	// PauseGrace is how long a pause may last before the play is closed.
	PauseGrace time.Duration
	// RecordPrivate records private sessions like any other.
	RecordPrivate bool
	// NewID names a new play.
	NewID func(at time.Time) string
}

const (
	completeSlackMS = 10_000 // a play within 10 s of the end counts as played to the end
	seekSlackMS     = 2_000
	reopenWindow    = 12 * time.Hour
	uncertainGap    = 2 * time.Minute
)

func (c Config) gap() time.Duration {
	if g := 3 * c.Interval; g > 20*time.Second {
		return g
	}
	return 20 * time.Second
}

func ms(d time.Duration) int64 { return d.Milliseconds() }

// Step applies one observation made at now and returns the new state and
// what happened. It never fails and does no I/O.
func Step(c Config, st State, o Obs, now time.Time) (State, []Effect) {
	var fx []Effect
	emit := func(k EffectKind, p *Play, e Effect) {
		e.Kind, e.At, e.Seq = k, now, st.Seq
		if p != nil {
			e.Play = *p
		}
		fx = append(fx, e)
	}
	closePlay := func(reason string, ended time.Time) {
		p := st.Play
		if ended.Before(p.StartedAt) {
			ended = p.StartedAt
		}
		p.EndedAt, p.EndReason, p.Paused = ended, reason, false
		p.Completed = p.DurationMS > 0 && (p.MaxProgressMS >= p.DurationMS-completeSlackMS || p.ListenedMS*10 >= p.DurationMS*9)
		p.Skipped = reason == EndNext && !p.Completed
		if reason == EndGap {
			p.Uncertain = true
		}
		st.Last, st.Play = p, nil
		emit(PlayClosed, p, Effect{})
	}
	// lastActive is when the open play was last known to be progressing.
	lastActive := func() time.Time {
		if st.Play.Paused && !st.Play.PausedAt.IsZero() {
			return st.Play.PausedAt
		}
		return st.Play.LastSeenAt
	}
	setStatus := func(s string) bool {
		if st.Status == s {
			return false
		}
		st.Status = s
		st.Seq++
		return true
	}
	// Copy the plays so the caller's state is not modified.
	if st.Play != nil {
		p := *st.Play
		st.Play = &p
	}
	st.ObservedAt = now

	if o.Kind == ObsPrivate && !c.RecordPrivate {
		if st.Play != nil {
			closePlay(EndPrivate, lastActive())
		}
		st.IdlePolls, st.IdleSince = 0, time.Time{}
		setStatus(StatusPrivate)
		return st, fx
	}
	if o.Kind == ObsNone || o.URI == "" {
		st.IdlePolls++
		if st.IdleSince.IsZero() {
			st.IdleSince = now
		}
		// One empty answer can be a glitch between two tracks: wait for a
		// second one before closing.
		if st.Play != nil && st.IdlePolls >= 2 {
			closePlay(EndStopped, lastActive())
		}
		if st.Play == nil && st.Status != StatusIdle {
			wasActive := st.Status == StatusPlaying || st.Status == StatusPaused
			setStatus(StatusIdle)
			if wasActive {
				e := Effect{}
				if st.Last != nil {
					emit(PlaybackStopped, st.Last, e)
				} else {
					emit(PlaybackStopped, nil, e)
				}
			}
		}
		return st, fx
	}

	st.IdlePolls, st.IdleSince = 0, time.Time{}
	gap := c.gap()
	reasonStart := StartUnknown
	// reopen is cleared when the open play was closed because the listen
	// that follows is known to be a different one.
	reopen := true
	if st.Status == StatusIdle || st.Status == StatusDisconnected || st.Status == "" || st.Status == StatusPrivate {
		reasonStart = StartAppLoad
	}

	if p := st.Play; p != nil {
		dw := now.Sub(p.LastSeenAt)
		dp := o.ProgressMS - p.LastProgressMS
		switch {
		case p.URI != o.URI:
			if dw > gap {
				// Too long unobserved to say when the old track ended.
				closePlay(EndGap, lastActive())
				break
			}
			// The new track started min(progress, 10 s) ago; the old one
			// ended then.
			ended := now.Add(-time.Duration(min(o.ProgressMS, 10_000)) * time.Millisecond)
			if ended.Before(p.LastSeenAt) {
				ended = p.LastSeenAt
			}
			if p.DurationMS > 0 && p.LastProgressMS+ms(dw) >= p.DurationMS-completeSlackMS && !p.Paused {
				// It was close enough to its end to have played out.
				p.ListenedMS += max(0, min(p.DurationMS-p.LastProgressMS, ms(ended.Sub(p.LastSeenAt))))
				p.MaxProgressMS = p.DurationMS
				closePlay(EndTrackDone, ended)
				reasonStart = StartTrackDone
			} else {
				if !p.Paused {
					p.ListenedMS += max(0, ms(ended.Sub(p.LastSeenAt)))
				}
				closePlay(EndNext, ended)
				reasonStart = StartNext
			}
		case dw > gap && (dp < -seekSlackMS || (!p.Paused && p.DurationMS > 0 && ms(dw) > p.DurationMS+ms(gap))):
			// Same track after a blind spot, but not the same listen.
			closePlay(EndGap, lastActive())
			reopen = false
		case !p.Paused && dp < 0 && o.ProgressMS < 15_000 && p.DurationMS > 0 &&
			(p.LastProgressMS+ms(dw) >= p.DurationMS-3_000 || p.ListenedMS*10 >= p.DurationMS*8):
			// The same track started over (repeat one, or played again).
			p.ListenedMS += max(0, min(p.DurationMS-p.LastProgressMS, ms(dw)-o.ProgressMS))
			p.MaxProgressMS = p.DurationMS
			ended := now.Add(-time.Duration(o.ProgressMS) * time.Millisecond)
			if ended.Before(p.LastSeenAt) {
				ended = p.LastSeenAt
			}
			closePlay(EndTrackDone, ended)
			reasonStart, reopen = StartRepeat, false
		}
	}

	noteDevice := func() {
		if o.DeviceKey == "" {
			return
		}
		if st.DeviceKey != "" && st.DeviceKey != o.DeviceKey {
			st.Seq++
			emit(DeviceChanged, st.Play, Effect{FromDevice: st.DeviceKey, ToDevice: o.DeviceKey})
		}
		st.DeviceKey = o.DeviceKey
	}
	if st.Play == nil && !o.Playing {
		// A paused item with no open play (Spotify just opened, or a pause
		// that outlasted the grace period): nothing is being listened to.
		setStatus(StatusPaused)
		noteDevice()
		return st, fx
	}

	if st.Play == nil {
		l := st.Last
		if reopen && l != nil && l.URI == o.URI && (l.EndReason == EndPausedTimeout || l.EndReason == EndStopped || l.EndReason == EndGap) &&
			o.ProgressMS >= l.LastProgressMS-seekSlackMS && now.Sub(l.EndedAt) < reopenWindow {
			// The same listen continues after a long pause: reopen it
			// instead of counting a second play.
			p := *l
			p.PausedAt = p.EndedAt
			p.EndedAt, p.EndReason, p.Completed, p.Skipped = time.Time{}, "", false, false
			p.Paused = true
			p.Segment++
			p.LastSeenAt = now
			st.Play, st.Last = &p, nil
			st.Seq++
			emit(PlayReopened, &p, Effect{})
		} else {
			back := time.Duration(min(o.ProgressMS, 10_000)) * time.Millisecond
			started := now.Add(-back)
			if l != nil && started.Before(l.EndedAt) {
				started = l.EndedAt
			}
			p := &Play{ID: c.NewID(now), URI: o.URI, StartedAt: started, LastSeenAt: now, DurationMS: o.DurationMS,
				StartProgressMS: o.ProgressMS, LastProgressMS: o.ProgressMS, MaxProgressMS: o.ProgressMS, Segment: 1,
				DeviceKey: o.DeviceKey, ContextURI: o.ContextURI, Shuffle: o.Shuffle, Repeat: o.Repeat, ReasonStart: reasonStart}
			p.ListenedMS = ms(now.Sub(started))
			st.Play = p
			st.Seq++
			emit(PlayOpened, p, Effect{})
		}
	}

	p := st.Play
	if !p.LastSeenAt.Equal(now) {
		dw := now.Sub(p.LastSeenAt)
		dp := o.ProgressMS - p.LastProgressMS
		if !p.Paused {
			switch {
			case dp >= 0 && dp <= ms(dw)+seekSlackMS:
				p.ListenedMS += dp
				if dw > gap && dw > uncertainGap {
					p.Uncertain = true
				}
			case dw <= gap:
				// A seek: the time between the polls was still listened to.
				p.Seeks++
				p.ListenedMS += min(ms(dw), ms(c.Interval))
			default:
				p.Seeks++
				p.Uncertain = true
			}
		} else if o.Playing && dp > 0 && dp <= ms(dw)+seekSlackMS && p.EndedAt.IsZero() && st.Status == StatusPaused {
			// Resumed between two polls: the progress made since is listening.
			p.ListenedMS += dp
		} else if dp > seekSlackMS || dp < -seekSlackMS {
			p.Seeks++
		}
	}
	if o.DurationMS > 0 {
		p.DurationMS = o.DurationMS
	}
	switch {
	case !p.Paused && !o.Playing:
		p.Paused, p.PausedAt = true, now
		p.Pauses++
		st.Status = StatusPaused
		st.Seq++
		emit(PlaybackPaused, p, Effect{})
	case p.Paused && o.Playing:
		pausedMS := int64(0)
		if !p.PausedAt.IsZero() {
			pausedMS = ms(now.Sub(p.PausedAt))
		}
		wasPaused := st.Status == StatusPaused
		p.Paused, p.PausedAt = false, time.Time{}
		st.Status = StatusPlaying
		if wasPaused {
			st.Seq++
			emit(PlaybackResumed, p, Effect{PausedMS: pausedMS})
		}
	}
	p.LastProgressMS = o.ProgressMS
	p.MaxProgressMS = max(p.MaxProgressMS, o.ProgressMS)
	p.LastSeenAt = now
	if o.Playing {
		setStatus(StatusPlaying)
	} else {
		setStatus(StatusPaused)
	}

	noteDevice()

	if p.Paused && c.PauseGrace > 0 && now.Sub(p.PausedAt) > c.PauseGrace {
		closePlay(EndPausedTimeout, p.PausedAt)
	}
	return st, fx
}

// NextPoll says how long to wait before the next poll.
func NextPoll(st State, playing, paused, idle time.Duration, now time.Time) time.Duration {
	switch st.Status {
	case StatusPlaying:
		d := playing
		if p := st.Play; p != nil && p.DurationMS > 0 {
			// Look again just after the track should have ended.
			if left := time.Duration(p.DurationMS-p.LastProgressMS)*time.Millisecond + 1500*time.Millisecond; left < d {
				d = left
			}
		}
		return max(d, time.Second)
	case StatusPaused:
		if st.Play == nil {
			return idle
		}
		return paused
	}
	if !st.IdleSince.IsZero() && now.Sub(st.IdleSince) > 10*time.Minute {
		return 2 * idle
	}
	return idle
}

// Disconnect closes the open play when Spotify can no longer be asked (the
// account was disconnected or tracking was paused).
func Disconnect(st State, now time.Time) (State, []Effect) {
	var fx []Effect
	st.ObservedAt = now
	if st.Play != nil {
		p := *st.Play
		ended := p.LastSeenAt
		if p.Paused && !p.PausedAt.IsZero() {
			ended = p.PausedAt
		}
		p.EndedAt, p.EndReason, p.Paused, p.Uncertain = ended, EndGap, false, true
		p.Completed = p.DurationMS > 0 && (p.MaxProgressMS >= p.DurationMS-completeSlackMS || p.ListenedMS*10 >= p.DurationMS*9)
		st.Last, st.Play = &p, nil
		fx = append(fx, Effect{Kind: PlayClosed, Play: p, At: now, Seq: st.Seq})
	}
	if st.Status != StatusDisconnected {
		st.Status = StatusDisconnected
		st.Seq++
	}
	st.IdlePolls, st.IdleSince = 0, time.Time{}
	return st, fx
}
