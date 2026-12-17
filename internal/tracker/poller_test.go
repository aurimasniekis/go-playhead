package tracker

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

type countingPlayer struct{ n atomic.Int32 }

func (c *countingPlayer) Player(context.Context, spotify.Lane) (*spotify.Playback, error) {
	c.n.Add(1)
	return nil, nil
}

// A held poller does not ask Spotify; every way a hold ends releases it once.
func TestPollerHold(t *testing.T) {
	newPoller := func() (*Poller, *countingPlayer) {
		pl := &countingPlayer{}
		return &Poller{Player: pl}, pl
	}
	nudged := func(p *Poller) bool {
		select {
		case <-p.nudge:
			return true
		case <-time.After(2 * time.Second):
			return false
		}
	}

	t.Run("release", func(t *testing.T) {
		p, pl := newPoller()
		release, err := p.Hold(context.Background(), time.Minute)
		if err != nil || !p.Held() {
			t.Fatal(err)
		}
		if d := p.Tick(context.Background()); d != time.Second || pl.n.Load() != 0 {
			t.Fatalf("a held Tick polled (%v, %d calls)", d, pl.n.Load())
		}
		release()
		release() // twice is harmless
		if p.Held() || !nudged(p) {
			t.Fatal("not released, or no poll nudged")
		}
	})

	t.Run("max time", func(t *testing.T) {
		p, _ := newPoller()
		release, err := p.Hold(context.Background(), 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if !nudged(p) || p.Held() {
			t.Fatal("the hold outlived its max")
		}
	})

	t.Run("ctx ends", func(t *testing.T) {
		p, _ := newPoller()
		ctx, cancel := context.WithCancel(context.Background())
		release, err := p.Hold(ctx, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		cancel()
		if !nudged(p) || p.Held() {
			t.Fatal("the hold outlived its ctx")
		}
	})

	t.Run("waits for a poll in progress, and gives up with its ctx", func(t *testing.T) {
		p, _ := newPoller()
		p.init()
		p.mu.Lock() // a Tick in progress
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		if _, err := p.Hold(ctx, time.Minute); err == nil {
			t.Fatal("held during a poll")
		}
		p.mu.Unlock()
		if !nudged(p) || p.Held() {
			t.Fatal("a hold given up stayed")
		}
	})

	t.Run("concurrent holds", func(t *testing.T) {
		p, _ := newPoller()
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				release, err := p.Hold(context.Background(), time.Minute)
				if err != nil {
					t.Error(err)
					return
				}
				p.Tick(context.Background())
				release()
			}()
		}
		wg.Wait()
		if p.Held() {
			t.Fatal("still held")
		}
	})
}
