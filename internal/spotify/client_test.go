package spotify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type stubTokens struct{}

func (stubTokens) RefreshToken(context.Context) (string, error)     { return "refresh", nil }
func (stubTokens) SaveRefreshToken(context.Context, string) error   { return nil }
func (stubTokens) MarkReauthRequired(context.Context, string) error { return nil }

// laneEnv is a client on a stub Spotify whose answers a test scripts per
// path, with a clock the test moves.
type laneEnv struct {
	c     *Client
	now   time.Time
	mu    sync.Mutex
	calls map[string]int
	fail  map[string][]func(w http.ResponseWriter) // path -> queued failures
	holds []Hold
	log   bytes.Buffer
}

func newLaneEnv(t *testing.T) *laneEnv {
	t.Helper()
	e := &laneEnv{now: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC), calls: map[string]int{}, fail: map[string][]func(http.ResponseWriter){}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"access","token_type":"Bearer","expires_in":3600}`))
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/v1")
		e.mu.Lock()
		e.calls[p]++
		var f func(http.ResponseWriter)
		if q := e.fail[p]; len(q) > 0 {
			f, e.fail[p] = q[0], q[1:]
		}
		e.mu.Unlock()
		if f != nil {
			f(w)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"u","display_name":"U","uri":"spotify:user:u"}`))
	}))
	t.Cleanup(srv.Close)
	e.c = New(Config{ClientID: "id", ClientSecret: "secret", AccountsBaseURL: srv.URL, APIBaseURL: srv.URL + "/v1", BackgroundEvery: time.Second},
		stubTokens{}, func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }, nil)
	e.c.Log = slog.New(slog.NewJSONHandler(&e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.c.OnHold = func(_ context.Context, lane Lane, h Hold) {
		if lane == LaneBackground {
			e.holds = append(e.holds, h)
		}
	}
	return e
}

func (e *laneEnv) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = e.now.Add(d)
}

func (e *laneEnv) count(path string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls[path]
}

// fail429 queues a 429 for path.
func (e *laneEnv) fail429(path, retryAfter, reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fail[path] = append(e.fail[path], func(w http.ResponseWriter) {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"status":429,"reason":"` + reason + `","message":"slow down"}}`))
	})
}

func (e *laneEnv) get(lane Lane, path string) error {
	_, err := e.c.Do(context.Background(), lane, http.MethodGet, path, nil, nil, &User{})
	return err
}

func TestBackgroundHoldLeavesPollerAndInteractive(t *testing.T) {
	e := newLaneEnv(t)
	e.fail429("/tracks/x", "84600", "QUOTA_EXCEEDED")
	if err := e.get(LaneBackground, "/tracks/x"); !IsStatus(err, http.StatusTooManyRequests) {
		t.Fatalf("background 429: %v", err)
	}
	want := e.now.Add(84600*time.Second + QuotaBackoff)
	if got := e.c.GateUntil(LaneBackground); !got.Equal(want) {
		t.Fatalf("background held until %s, want %s (Retry-After plus the first back-off)", got, want)
	}
	for _, l := range []Lane{LanePoller, LaneInteractive} {
		if got := e.c.GateUntil(l); !got.IsZero() {
			t.Fatalf("%s lane held until %s by a background 429", l, got)
		}
	}
	e.advance(5 * time.Second)
	if err := e.get(LanePoller, "/me/player"); err != nil {
		t.Fatalf("poller after a background 429: %v", err)
	}
	if err := e.get(LaneInteractive, "/me"); err != nil {
		t.Fatalf("interactive after a background 429: %v", err)
	}
	e.advance(time.Hour)
	if err := e.get(LaneBackground, "/tracks/y"); !errors.Is(err, ErrBusy) {
		t.Fatalf("background during its hold: %v", err)
	}
	if n := e.count("/tracks/y"); n != 0 {
		t.Fatalf("%d background calls reached Spotify during the hold", n)
	}
	e.advance(84600*time.Second + QuotaBackoff)
	if err := e.get(LaneBackground, "/tracks/y"); err != nil {
		t.Fatalf("background after the hold: %v", err)
	}
}

func TestInteractiveHoldLeavesPoller(t *testing.T) {
	e := newLaneEnv(t)
	e.fail429("/me", "30", "")
	if err := e.get(LaneInteractive, "/me"); !IsStatus(err, http.StatusTooManyRequests) {
		t.Fatalf("429: %v", err)
	}
	want := e.now.Add(30 * time.Second)
	for _, l := range []Lane{LaneInteractive, LaneBackground} {
		if got := e.c.GateUntil(l); !got.Equal(want) {
			t.Fatalf("%s held until %s, want %s", l, got, want)
		}
	}
	if got := e.c.GateUntil(LanePoller); !got.IsZero() {
		t.Fatalf("poller held until %s by an interactive 429", got)
	}
	if err := e.get(LanePoller, "/me/player"); err != nil {
		t.Fatalf("poller after an interactive 429: %v", err)
	}
	if err := e.get(LaneInteractive, "/me"); !IsStatus(err, http.StatusTooManyRequests) {
		t.Fatalf("interactive during its hold: %v", err)
	}
}

// TestHoldSavesLandInOrder: concurrent changes must leave the latest state as
// the last one saved.
func TestHoldSavesLandInOrder(t *testing.T) {
	e := newLaneEnv(t)
	var mu sync.Mutex
	var saved []Hold
	e.c.OnHold = func(_ context.Context, lane Lane, h Hold) {
		if lane != LaneBackground {
			return
		}
		time.Sleep(time.Millisecond) // widen the window between a change and its save
		mu.Lock()
		saved = append(saved, h)
		mu.Unlock()
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.c.hold(context.Background(), LaneBackground, &Error{Status: 429, Reason: "QUOTA_EXCEEDED", RetryAfter: time.Duration(i+1) * time.Second})
		}()
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(saved) != 20 {
		t.Fatalf("%d saves", len(saved))
	}
	last := saved[len(saved)-1]
	e.c.mu.Lock()
	cur := e.c.holds[LaneBackground]
	e.c.mu.Unlock()
	if last != cur {
		t.Fatalf("last save %+v, current %+v", last, cur)
	}
	for i := 1; i < len(saved); i++ {
		if saved[i].Strikes < saved[i-1].Strikes || saved[i].Until.Before(saved[i-1].Until) {
			t.Fatalf("save %d went back: %+v after %+v", i, saved[i], saved[i-1])
		}
	}
}

func TestPollerHoldHoldsEveryLane(t *testing.T) {
	for _, lane := range []Lane{LanePoller} {
		t.Run(lane.String(), func(t *testing.T) {
			e := newLaneEnv(t)
			e.fail429("/me", "30", "")
			if err := e.get(lane, "/me"); !IsStatus(err, http.StatusTooManyRequests) {
				t.Fatalf("429: %v", err)
			}
			for _, l := range Lanes {
				if got, want := e.c.GateUntil(l), e.now.Add(30*time.Second); !got.Equal(want) {
					t.Fatalf("%s held until %s, want %s (no back-off for a short limit)", l, got, want)
				}
			}
			before := e.count("/me")
			if err := e.get(LanePoller, "/me"); !IsStatus(err, http.StatusTooManyRequests) {
				t.Fatalf("poller during the hold: %v", err)
			}
			if err := e.get(LaneBackground, "/me"); !errors.Is(err, ErrBusy) {
				t.Fatalf("background during the hold: %v", err)
			}
			if e.count("/me") != before {
				t.Fatal("calls reached Spotify during the hold")
			}
			e.advance(31 * time.Second)
			if err := e.get(LanePoller, "/me"); err != nil {
				t.Fatalf("after the hold: %v", err)
			}
		})
	}
}

func TestQuotaBackoffGrowsAndResets(t *testing.T) {
	e := newLaneEnv(t)
	for i, want := range []time.Duration{15 * time.Minute, 30 * time.Minute, time.Hour} {
		e.fail429("/tracks/x", "60", "QUOTA_EXCEEDED")
		start := e.now
		if err := e.get(LaneBackground, "/tracks/x"); !IsStatus(err, http.StatusTooManyRequests) {
			t.Fatalf("strike %d: %v", i+1, err)
		}
		if got := e.c.GateUntil(LaneBackground).Sub(start); got != time.Minute+want {
			t.Fatalf("strike %d: held %s, want %s", i+1, got, time.Minute+want)
		}
		e.advance(time.Minute + want)
	}
	// A short burst limit (no quota reason, short Retry-After) adds no back-off.
	e.fail429("/tracks/x", "5", "")
	start := e.now
	_ = e.get(LaneBackground, "/tracks/x")
	if got := e.c.GateUntil(LaneBackground).Sub(start); got != 5*time.Second {
		t.Fatalf("short limit held %s", got)
	}
	e.advance(5 * time.Second)
	// A background call that works clears the strikes.
	if err := e.get(LaneBackground, "/tracks/x"); err != nil {
		t.Fatal(err)
	}
	if last := e.holds[len(e.holds)-1]; last.Strikes != 0 {
		t.Fatalf("strikes after a good call: %+v", last)
	}
	e.advance(5 * time.Second)
	e.fail429("/tracks/x", "", "QUOTA_EXCEEDED")
	start = e.now
	_ = e.get(LaneBackground, "/tracks/x")
	if got := e.c.GateUntil(LaneBackground).Sub(start); got != 5*time.Second+QuotaBackoff {
		t.Fatalf("after reset held %s", got)
	}
	if quotaBackoff(30) != QuotaBackoffMax {
		t.Fatalf("back-off cap %s", quotaBackoff(30))
	}
	if len(e.holds) == 0 || e.holds[0].Strikes != 1 {
		t.Fatalf("OnHold calls %+v", e.holds)
	}
}

// TestRestoreNeverShortensALiveHold: a hold the client already has wins over a
// shorter or milder one kept from before.
func TestRestoreNeverShortensALiveHold(t *testing.T) {
	e := newLaneEnv(t)
	e.fail429("/tracks/x", "60", "QUOTA_EXCEEDED")
	_ = e.get(LaneBackground, "/tracks/x")
	live := e.c.GateUntil(LaneBackground)
	e.c.Restore(LaneBackground, Hold{Until: e.now.Add(time.Second)})
	e.c.Restore(LaneBackground, Hold{})
	if got := e.c.GateUntil(LaneBackground); !got.Equal(live) {
		t.Fatalf("hold went from %s to %s", live, got)
	}
	e.c.mu.Lock()
	strikes := e.c.holds[LaneBackground].Strikes
	e.c.mu.Unlock()
	if strikes != 1 {
		t.Fatalf("strikes %d, want 1", strikes)
	}
	// A longer kept hold does extend it.
	e.c.Restore(LaneBackground, Hold{Until: live.Add(time.Hour), Strikes: 3})
	if got := e.c.GateUntil(LaneBackground); !got.Equal(live.Add(time.Hour)) {
		t.Fatalf("longer hold not restored: %s", got)
	}
}

func TestRestoredHoldIsHonoured(t *testing.T) {
	e := newLaneEnv(t)
	e.c.Restore(LaneBackground, Hold{Until: e.now.Add(time.Hour), Strikes: 2})
	e.c.Restore(LaneBackground, Hold{Until: e.now.Add(time.Minute)}) // never shortens
	if err := e.get(LaneBackground, "/tracks/x"); !errors.Is(err, ErrBusy) {
		t.Fatalf("background under a restored hold: %v", err)
	}
	if e.count("/tracks/x") != 0 {
		t.Fatal("a call reached Spotify under a restored hold")
	}
	if err := e.get(LanePoller, "/me/player"); err != nil {
		t.Fatalf("poller: %v", err)
	}
	e.advance(time.Hour)
	e.fail429("/tracks/x", "60", "QUOTA_EXCEEDED")
	start := e.now
	_ = e.get(LaneBackground, "/tracks/x")
	if got := e.c.GateUntil(LaneBackground).Sub(start); got != time.Minute+quotaBackoff(3) {
		t.Fatalf("the restored strikes were not kept: held %s", got)
	}
}

func TestRetryAfterIsParsedAndLogged(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		in   string
		want time.Duration
	}{
		{"120", 2 * time.Minute},
		{" 84600 ", 84600 * time.Second},
		{"", 5 * time.Second},
		{"0", 5 * time.Second},
		{"-3", 5 * time.Second},
		{"soon", 5 * time.Second},
		{now.Add(90 * time.Second).Format(http.TimeFormat), 90 * time.Second},
		{now.Add(-time.Minute).Format(http.TimeFormat), 5 * time.Second},
	} {
		if got := parseRetryAfter(tc.in, now); got != tc.want {
			t.Errorf("parseRetryAfter(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}

	e := newLaneEnv(t)
	e.fail429("/tracks/x", "120", "QUOTA_EXCEEDED")
	err := e.get(LaneBackground, "/tracks/x")
	var se *Error
	if !errors.As(err, &se) || se.RetryAfter != 2*time.Minute {
		t.Fatalf("error %v", err)
	}
	log := e.log.String()
	for _, want := range []string{
		`"msg":"spotify.call","lane":"background","method":"GET","path":"/tracks/x","status":429`,
		`"reason":"QUOTA_EXCEEDED","message":"slow down","retry_after_s":120`,
		`"msg":"spotify.hold","lane":"background","cause_lane":"background","reason":"QUOTA_EXCEEDED","retry_after_s":120,"backoff_s":900,"strikes":1`,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %s:\n%s", want, log)
		}
	}
}
