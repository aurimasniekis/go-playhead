package tracker

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/catalog"
	"github.com/aurimasniekis/go-playhead/internal/platform/clock"
	"github.com/aurimasniekis/go-playhead/internal/platform/ids"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Options configure a Poller.
type Options struct {
	Enabled                              bool
	PlayingEvery, PausedEvery, IdleEvery time.Duration
	PauseGrace                           time.Duration
	RecordPrivate                        bool
}

// Player is the part of the Spotify client the poller uses.
type Player interface {
	Player(ctx context.Context, lane spotify.Lane) (*spotify.Playback, error)
}

// Poller polls Spotify's playback state and feeds it through Step.
type Poller struct {
	Store  *Store
	Player Player
	Clock  clock.Clock
	Log    *slog.Logger
	Opts   Options
	// OnPoll is told the outcome of each poll (ok, error, rate_limited, parked).
	OnPoll func(outcome string)
	// Jitter returns a factor around 1 for error backoff (tests fix it).
	Jitter func() float64

	mu      sync.Mutex
	st      State
	loaded  bool
	fails   int
	problem string // why the poller is not polling ("" when it is)
	holds   int    // Hold calls not released yet: Tick does not poll
	nudge   chan struct{}
	once    sync.Once
}

func (p *Poller) init() {
	p.once.Do(func() { p.nudge = make(chan struct{}, 1) })
}

// Nudge asks for a poll soon (after a playback command, or when the
// connection changed).
func (p *Poller) Nudge() {
	p.init()
	select {
	case p.nudge <- struct{}{}:
	default:
	}
}

// Hold stops polling until release is called, ctx ends or max has passed,
// whichever comes first; then a poll is nudged. A command that goes through
// states nobody listens to (clear_queue skips through the queue) holds the
// poller, so they are not recorded as plays.
//
// Hold waits for a poll in progress to finish, so none starts or ends during
// the hold. It fails only when ctx ends first. release may be called more
// than once.
func (p *Poller) Hold(ctx context.Context, maxHold time.Duration) (release func(), err error) {
	p.init()
	held := make(chan struct{})
	go func() {
		p.mu.Lock() // a Tick in progress holds mu until it is done
		p.holds++
		p.mu.Unlock()
		close(held)
	}()
	var once sync.Once
	end := func() {
		once.Do(func() {
			p.mu.Lock()
			p.holds--
			p.mu.Unlock()
			p.Nudge()
		})
	}
	select {
	case <-held:
	case <-ctx.Done():
		go func() { <-held; end() }()
		return func() {}, ctx.Err()
	}
	timer := time.AfterFunc(maxHold, end)
	stop := context.AfterFunc(ctx, end)
	return func() {
		timer.Stop()
		stop()
		end()
	}, nil
}

// Held tells whether polling is held.
func (p *Poller) Held() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.holds > 0
}

// Problem says why the poller is parked ("" when it polls).
func (p *Poller) Problem() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.problem
}

// Run polls until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	p.init()
	for {
		wait := p.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-p.Clock.After(wait):
		case <-p.nudge:
			// Spotify needs a moment to reflect a command.
			select {
			case <-ctx.Done():
				return
			case <-p.Clock.After(400 * time.Millisecond):
			}
		}
	}
}

func (p *Poller) config() Config {
	return Config{Interval: p.Opts.PlayingEvery, PauseGrace: p.Opts.PauseGrace, RecordPrivate: p.Opts.RecordPrivate,
		NewID: func(at time.Time) string { return ids.NewAt(ids.Play, at) }}
}

// observe turns Spotify's answer into an observation.
func observe(pb *spotify.Playback) Obs {
	if pb == nil || pb.Item == nil || pb.Item.URI == "" || pb.CurrentlyPlayingType == "ad" {
		return Obs{}
	}
	o := Obs{Kind: ObsItem, URI: pb.Item.URI, DurationMS: pb.Item.DurationMS, Playing: pb.IsPlaying, DeviceKey: catalog.DeviceKey(pb.Device),
		Shuffle: pb.ShuffleState, Repeat: pb.RepeatState}
	if pb.ProgressMS != nil {
		o.ProgressMS = *pb.ProgressMS
	}
	if pb.Context != nil {
		o.ContextURI = pb.Context.URI
	}
	if pb.Device != nil && pb.Device.IsPrivateSession {
		o.Kind = ObsPrivate
	}
	return o
}

func (p *Poller) report(outcome string) {
	if p.OnPoll != nil {
		p.OnPoll(outcome)
	}
}

// park closes the open play and waits: Spotify cannot be asked.
func (p *Poller) park(ctx context.Context, now time.Time, problem string) time.Duration {
	if p.st.Status != StatusDisconnected || p.st.Play != nil {
		next, fx := Disconnect(p.st, now)
		if err := p.Store.Save(ctx, p.st, next, fx, nil, Obs{}, now); err != nil {
			p.Log.WarnContext(ctx, "tracker.save_failed", "err", err.Error())
		} else {
			p.st = next
		}
	}
	p.problem = problem
	p.report("parked")
	return time.Minute
}

// Tick polls once and returns how long to wait before the next poll.
func (p *Poller) Tick(ctx context.Context) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.holds > 0 {
		return time.Second // released with a nudge
	}
	now := p.Clock.Now()
	if !p.loaded {
		st, err := p.Store.Load(ctx)
		if err != nil {
			p.Log.WarnContext(ctx, "tracker.load_failed", "err", err.Error())
			return 5 * time.Second
		}
		p.st, p.loaded = st, true
	}
	if !p.Opts.Enabled {
		return p.park(ctx, now, "tracking is switched off in the configuration (tracker.enabled)")
	}
	h, err := p.Store.Health(ctx)
	if err != nil {
		p.Log.WarnContext(ctx, "tracker.health_failed", "err", err.Error())
		return 5 * time.Second
	}
	if h.Paused {
		return p.park(ctx, now, "tracking is paused")
	}
	pb, err := p.Player.Player(ctx, spotify.LanePoller)
	if err != nil {
		var se *spotify.Error
		switch {
		case errors.Is(err, spotify.ErrNotConfigured):
			return p.park(ctx, now, "Spotify is not configured on this server")
		case errors.Is(err, spotify.ErrNotConnected):
			return p.park(ctx, now, "no Spotify account is connected")
		case errors.Is(err, spotify.ErrReauthRequired):
			return p.park(ctx, now, "the Spotify connection expired; connect the account again")
		case ctx.Err() != nil:
			return time.Second
		case errors.As(err, &se) && se.Status == 429:
			p.problem = ""
			p.report("rate_limited")
			_ = p.Store.RecordPoll(ctx, now, "Spotify is rate limiting PlayHead")
			return se.RetryAfter + time.Second
		}
		// Anything else is temporary: keep the open play and back off.
		p.fails++
		p.problem = ""
		p.report("error")
		p.Log.WarnContext(ctx, "tracker.poll_failed", "err", err.Error(), "failures", p.fails)
		_ = p.Store.RecordPoll(ctx, now, "Spotify could not be reached or answered with an error")
		d := 2 * time.Second << min(p.fails-1, 5)
		if d > time.Minute {
			d = time.Minute
		}
		j := 0.8 + 0.4*rand.Float64() //nolint:gosec // jitter
		if p.Jitter != nil {
			j = p.Jitter()
		}
		return time.Duration(float64(d) * j)
	}
	p.fails, p.problem = 0, ""
	o := observe(pb)
	next, fx := Step(p.config(), p.st, o, now)
	if err := p.Store.Save(ctx, p.st, next, fx, pb, o, now); err != nil {
		p.report("error")
		p.Log.WarnContext(ctx, "tracker.save_failed", "err", err.Error())
		return 5 * time.Second
	}
	p.st = next
	_ = p.Store.RecordPoll(ctx, now, "")
	p.report("ok")
	return NextPoll(next, p.Opts.PlayingEvery, p.Opts.PausedEvery, p.Opts.IdleEvery, now)
}
