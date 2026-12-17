package acceptance_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/app"
	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

type sentEvent struct {
	Subject, Type, ID string
	Data              map[string]any
}

// memorySink collects what the publisher sends.
type memorySink struct {
	mu   sync.Mutex
	sent []sentEvent
}

func (m *memorySink) Publish(_ context.Context, subject, typ string, data json.RawMessage, id string, _ time.Time) (bool, error) {
	var d map[string]any
	if err := json.Unmarshal(data, &d); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentEvent{Subject: subject, Type: typ, ID: id, Data: d})
	return false, nil
}

// drain publishes the outbox and returns the event types sent since the last call.
func (m *memorySink) drain(t *testing.T, e *apptest.Env) []sentEvent {
	t.Helper()
	if _, err := e.App.Publisher.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.sent
	m.sent = nil
	return out
}

func types(evs []sentEvent) string {
	var out []string
	for _, e := range evs {
		out = append(out, strings.TrimPrefix(e.Type, "playhead."))
	}
	return strings.Join(out, " ")
}

func TestTrackerPublishesPlaybackEvents(t *testing.T) {
	sink := &memorySink{}
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) {
		c.Tracker.Enabled = true
		c.Events.Pulse.Enabled, c.Events.Pulse.URL, c.Events.Pulse.CredsFile = true, "tls://pulse.invalid:4222", "/nonexistent.creds"
	}), apptest.WithOptions(func(o *app.Options) { o.PulseSink = sink }))
	connectSpotify(t, e, e.Admin)
	sink.drain(t, e)
	a, b := spotifytest.Track("A", "Song A", 200_000), spotifytest.Track("B", "Song B", 180_000)

	fake.Play(a, 1000, true)
	tick(e, time.Second)
	evs := sink.drain(t, e)
	if types(evs) != "track.started.v1" {
		t.Fatalf("on start: %s", types(evs))
	}
	start := evs[0]
	playID, _ := start.Data["play_id"].(string)
	track, _ := start.Data["track"].(map[string]any)
	device, _ := start.Data["device"].(map[string]any)
	ctxt, _ := start.Data["context"].(map[string]any)
	if !strings.HasPrefix(playID, "ply_") || start.Subject != "evt.playhead.track.started."+playID || track["name"] != "Song A" ||
		track["uri"] != "spotify:track:A" || len(track["artists"].([]any)) != 2 || device["name"] != "Living room" ||
		ctxt["uri"] != "spotify:playlist:pl1" || start.Data["reason_start"] != "appload" {
		t.Fatalf("started %+v", start)
	}

	// Polls that change nothing publish nothing.
	for p := int64(6000); p <= 31_000; p += 5000 {
		fake.Play(a, p, true)
		tick(e, 5*time.Second)
	}
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("quiet polls published %s", types(evs))
	}

	// Pause, resume.
	fake.Play(a, 33_000, false)
	tick(e, 5*time.Second)
	fake.Play(a, 33_000, false)
	tick(e, 15*time.Second)
	fake.Play(a, 34_000, true)
	tick(e, 15*time.Second)
	evs = sink.drain(t, e)
	if types(evs) != "playback.paused.v1 playback.resumed.v1" || evs[1].Data["paused_ms"].(float64) != 30_000 || evs[0].Data["play_id"] != playID {
		t.Fatalf("pause and resume: %s %+v", types(evs), evs)
	}

	// Another device, then the next track: A is finished as skipped.
	phone := spotifytest.DefaultDevice
	phone.ID, phone.Name, phone.Type = "device-2", "Phone", "Smartphone"
	fake.Play(a, 39_000, true)
	fake.Lock()
	fake.Playback.Device = &phone
	fake.Unlock()
	tick(e, 5*time.Second)
	fake.Play(b, 2000, true)
	fake.Lock()
	fake.Playback.Device = &phone
	fake.Unlock()
	tick(e, 5*time.Second)
	evs = sink.drain(t, e)
	if types(evs) != "device.changed.v1 track.finished.v1 track.started.v1" {
		t.Fatalf("device and next: %s", types(evs))
	}
	if to := evs[0].Data["to"].(map[string]any); to["name"] != "Phone" || evs[0].Data["from"].(map[string]any)["name"] != "Living room" ||
		evs[0].Subject != "evt.playhead.device.changed."+to["id"].(string) {
		t.Fatalf("device changed %+v", evs[0])
	}
	fin := evs[1].Data
	if fin["play_id"] != playID || fin["skipped"] != true || fin["completed"] != false || fin["counted"] != true || fin["end_reason"] != "next" ||
		fin["listened_ms"].(float64) < 40_000 || fin["segment"].(float64) != 1 {
		t.Fatalf("finished %+v", fin)
	}
	if evs[2].Data["reason_start"] != "next" {
		t.Fatalf("B started %+v", evs[2].Data)
	}

	// The player goes idle.
	fake.SetPlayback(nil)
	tick(e, 5*time.Second)
	tick(e, 5*time.Second)
	evs = sink.drain(t, e)
	if types(evs) != "track.finished.v1 playback.stopped.v1" || evs[0].Data["end_reason"] != "stopped" || evs[0].Data["counted"] != false {
		t.Fatalf("stop: %s %+v", types(evs), evs)
	}

	// Event ids are unique, and nothing secret is in a payload.
	seen := map[string]bool{}
	var rows int
	_ = e.App.DB.R.QueryRow(`SELECT count(*) FROM event_outbox`).Scan(&rows)
	if rows != 8 {
		t.Fatalf("%d events in the outbox, want 8", rows)
	}
	r, err := e.App.DB.R.Query(`SELECT id, payload FROM event_outbox`)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for r.Next() {
		var id, payload string
		_ = r.Scan(&id, &payload)
		if seen[id] {
			t.Fatalf("duplicate event id %s", id)
		}
		seen[id] = true
		if strings.Contains(payload, fake.RefreshToken()) || strings.Contains(payload, spotifytest.ClientSecret) {
			t.Fatal("a secret is in an event payload")
		}
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestNoEventsWhenPulseIsOff(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	fake.Play(spotifytest.Track("A", "Song A", 200_000), 0, true)
	tick(e, time.Second)
	var rows int
	_ = e.App.DB.R.QueryRow(`SELECT count(*) FROM event_outbox`).Scan(&rows)
	if rows != 0 || e.App.Publisher != nil {
		t.Fatalf("%d outbox rows with Pulse off", rows)
	}
}
