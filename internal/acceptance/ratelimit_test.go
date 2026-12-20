package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/app"
	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

// importStubs imports one play each of n tracks T0…T(n-1), which become
// name-only tracks waiting for metadata.
func importStubs(t *testing.T, e *apptest.Env, n int) {
	t.Helper()
	rows := make([]map[string]any, n)
	for i := range n {
		rows[i] = historyRow(fmt.Sprintf("2024-05-01T10:%02d:00Z", i), fmt.Sprintf("T%d", i), fmt.Sprintf("Song %d", i), 200_000, nil)
	}
	data, _ := json.Marshal(rows)
	upload(t, e.Admin, "Streaming_History_Audio_2024_0.json", data)
	if err := e.App.Svc.Imports.ProcessAll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func serveTrack(fake *spotifytest.Fake, id string) {
	fake.Handle("GET /tracks/"+id, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(spotifytest.Track(id, "Song "+id, 200_000))
	})
}

func scrape(t *testing.T, e *apptest.Env) string {
	t.Helper()
	resp, err := http.Get(e.Server.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// A quota 429 on a background lookup (as after a large history import) holds
// background work only: the tracker keeps recording and user actions keep
// working, and the hold outlives a restart.
func TestBackgroundQuotaDoesNotStopTracking(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	importStubs(t, e, 2)
	fake.Handle("GET /tracks/T0", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "84600")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"status":429,"reason":"QUOTA_EXCEEDED","message":"quota exceeded"}}`))
	})
	serveTrack(fake, "T1")

	e.Clock.Advance(time.Minute)
	if err := e.App.RunJob(context.Background(), "metadata.enrich"); err != nil {
		t.Fatal(err)
	}
	if n := fake.Calls("GET /tracks/T0"); n != 1 {
		t.Fatalf("%d lookups of T0", n)
	}
	client := e.App.Svc.Spotify
	start := e.Clock.Now()
	heldUntil := client.GateUntil(spotify.LaneBackground)
	if want := start.Add(84600*time.Second + spotify.QuotaBackoff); !heldUntil.Equal(want) {
		t.Fatalf("background held until %s, want %s", heldUntil, want)
	}

	// The tracker records a play, and a user action reaches Spotify.
	a := spotifytest.Track("A", "Song A", 200_000)
	for p := int64(0); p <= 40_000; p += 5000 {
		fake.Play(a, p, true)
		if wait := tick(e, 5*time.Second); wait > 10*time.Second {
			t.Fatalf("poller waits %s after a background 429", wait)
		}
	}
	if plays := listPlays(t, e, "?q=song%20a"); len(plays) != 1 || plays[0].ListenedMS < 35_000 {
		t.Fatalf("plays %+v", plays)
	}
	if _, err := client.Devices(context.Background()); err != nil {
		t.Fatalf("user action during a background hold: %v", err)
	}
	var st struct {
		Polling             bool       `json:"polling"`
		RateLimitedUntil    *time.Time `json:"rate_limited_until"`
		BackgroundHeldUntil *time.Time `json:"background_held_until"`
	}
	e.Admin.MustDo(http.MethodGet, "/tracker", nil, http.StatusOK, &st)
	if !st.Polling || st.RateLimitedUntil != nil || st.BackgroundHeldUntil == nil || !st.BackgroundHeldUntil.Equal(heldUntil) {
		t.Fatalf("tracker status %+v", st)
	}

	// Enrichment stays held; nothing reaches Spotify.
	for range 5 {
		e.Clock.Advance(time.Hour)
		if err := e.App.RunJob(context.Background(), "metadata.enrich"); err != nil {
			t.Fatal(err)
		}
	}
	if n := fake.Calls("GET /tracks/T0") + fake.Calls("GET /tracks/T1"); n != 1 {
		t.Fatalf("%d lookups during the hold", n)
	}
	m := scrape(t, e)
	var bg float64
	if _, err := fmt.Sscan(strings.TrimPrefix(grepLine(m, `playhead_spotify_hold_until_seconds{lane="background"}`), `playhead_spotify_hold_until_seconds{lane="background"}`), &bg); err != nil || int64(bg) != heldUntil.Unix() {
		t.Errorf("background hold gauge %v (%v), want %d", bg, err, heldUntil.Unix())
	}
	for _, want := range []string{
		"playhead_spotify_hold_until_seconds{lane=\"poller\"} 0",
		"playhead_spotify_hold_until_seconds{lane=\"interactive\"} 0",
		"playhead_metadata_enrich_backlog 2",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("metrics lack %q", want)
		}
	}

	// A restart: the new process keeps the hold and does not call Spotify.
	o := app.Options{Version: "test", Clock: e.Clock}
	b, err := app.New(context.Background(), e.Cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	if got := b.Svc.Spotify.GateUntil(spotify.LaneBackground); !got.Equal(heldUntil) {
		t.Fatalf("after a restart the background is held until %s, want %s", got, heldUntil)
	}
	if got := b.Svc.Spotify.GateUntil(spotify.LanePoller); !got.IsZero() {
		t.Fatalf("after a restart the poller is held until %s", got)
	}
	e.Clock.Advance(5 * time.Second)
	if err := b.RunJob(context.Background(), "metadata.enrich"); err != nil {
		t.Fatal(err)
	}
	if n := fake.Calls("GET /tracks/T0") + fake.Calls("GET /tracks/T1"); n != 1 {
		t.Fatalf("the restarted process looked %d tracks up during the hold", n-1)
	}

	// Once the hold ends, enrichment resumes at its own pace.
	e.Clock.Advance(heldUntil.Sub(e.Clock.Now()) + time.Second)
	if err := b.RunJob(context.Background(), "metadata.enrich"); err != nil {
		t.Fatal(err)
	}
	if n := fake.Calls("GET /tracks/T0") + fake.Calls("GET /tracks/T1"); n != 2 {
		t.Fatalf("%d lookups after the hold, want 2", n)
	}
}

// Enrichment keeps to spotify.enrich_interval and spotify.enrich_per_hour,
// however often the job runs.
func TestEnrichmentIsPaced(t *testing.T) {
	e, fake := spotifyEnv(t)
	connectSpotify(t, e, e.Admin)
	const n = 25
	importStubs(t, e, n)
	for i := range n {
		serveTrack(fake, fmt.Sprintf("T%d", i))
	}
	lookups := func() int {
		total := 0
		for i := range n {
			total += fake.Calls(fmt.Sprintf("GET /tracks/T%d", i))
		}
		return total
	}
	run := func() {
		t.Helper()
		if err := e.App.RunJob(context.Background(), "metadata.enrich"); err != nil {
			t.Fatal(err)
		}
	}
	cfg := e.Cfg.Spotify
	if cfg.EnrichEvery != 30*time.Second || cfg.EnrichPerHour != 20 {
		t.Fatalf("defaults %s, %d", cfg.EnrichEvery, cfg.EnrichPerHour)
	}
	e.Clock.Advance(time.Minute)
	run()
	run()
	e.Clock.Advance(10 * time.Second)
	run()
	if got := lookups(); got != 1 {
		t.Fatalf("%d lookups within enrich_interval, want 1", got)
	}
	// Every 5 s for an hour from the first lookup: one lookup per 30 s until
	// 20 are spent, then none until the first leaves the hour.
	for e.Clock.Now().Before(time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC).Add(time.Minute + time.Hour - 5*time.Second)) {
		e.Clock.Advance(5 * time.Second)
		run()
	}
	if got := lookups(); got != 20 {
		t.Fatalf("%d lookups in the first hour, want enrich_per_hour (20)", got)
	}
	e.Clock.Advance(10 * time.Second)
	run()
	if got := lookups(); got != 21 {
		t.Fatalf("%d lookups once the first left the hour, want 21", got)
	}
	m := scrape(t, e)
	if !strings.Contains(m, "playhead_metadata_enrich_backlog 5") {
		t.Errorf("backlog gauge: %s", grepLine(m, "playhead_metadata_enrich_backlog"))
	}
	// A lookup the client held back (a user action just now) is not spent.
	e.Clock.Advance(time.Minute)
	if _, err := e.App.Svc.Spotify.Devices(context.Background()); err != nil {
		t.Fatal(err)
	}
	run()
	if got := lookups(); got != 21 {
		t.Fatalf("a lookup was sent right after a user action")
	}
	e.Clock.Advance(3 * time.Second)
	run()
	if got := lookups(); got != 22 {
		t.Fatalf("%d lookups: a lookup the client held back was counted", got)
	}
}

func grepLine(s, prefix string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	return ""
}

// A 429 on the playback poller holds every lane: background work does not
// add to calls Spotify is refusing.
func TestPollerRateLimitHoldsBackgroundToo(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	importStubs(t, e, 1)
	serveTrack(fake, "T0")
	fake.FailNext("GET /me/player", spotifytest.Failure{Status: 429, RetryAfter: 30})
	if wait := tick(e, 5*time.Second); wait != 31*time.Second {
		t.Fatalf("poller wait %s", wait)
	}
	e.Clock.Advance(5 * time.Second)
	if err := e.App.RunJob(context.Background(), "metadata.enrich"); err != nil {
		t.Fatal(err)
	}
	if fake.Calls("GET /tracks/T0") != 0 {
		t.Fatal("a background lookup was sent while the poller was rate limited")
	}
	if _, err := e.App.Svc.Spotify.Devices(context.Background()); !spotify.IsStatus(err, 429) {
		t.Fatalf("interactive during a poller hold: %v", err)
	}
	var st struct {
		RateLimitedUntil *time.Time `json:"rate_limited_until"`
	}
	e.Admin.MustDo(http.MethodGet, "/tracker", nil, http.StatusOK, &st)
	if st.RateLimitedUntil == nil {
		t.Fatalf("status %+v", st)
	}
	e.Clock.Advance(30 * time.Second)
	if err := e.App.RunJob(context.Background(), "metadata.enrich"); err != nil {
		t.Fatal(err)
	}
	if fake.Calls("GET /tracks/T0") != 1 {
		t.Fatal("enrichment did not resume after the hold")
	}
}
