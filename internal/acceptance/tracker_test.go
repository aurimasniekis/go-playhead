package acceptance_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
	"github.com/aurimasniekis/go-playhead/internal/tracker"
)

type playJSON struct {
	ID    string `json:"id"`
	Track struct {
		ID          string `json:"id"`
		URI         string `json:"uri"`
		Name        string `json:"name"`
		ArtistNames string `json:"artist_names"`
		Artists     []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"artists"`
		Album *struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			ImageURL string `json:"image_url"`
		} `json:"album"`
	} `json:"track"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at"`
	Open       bool       `json:"open"`
	ListenedMS int64      `json:"listened_ms"`
	Completed  bool       `json:"completed"`
	Skipped    bool       `json:"skipped"`
	EndReason  string     `json:"end_reason"`
	Source     string     `json:"source"`
	Sources    []string   `json:"sources"`
	Device     *struct {
		Name string `json:"name"`
	} `json:"device"`
	Context *struct {
		URI  string `json:"uri"`
		Type string `json:"type"`
	} `json:"context"`
	Revision int64 `json:"revision"`
}

type nowJSON struct {
	Status     string `json:"status"`
	ProgressMS int64  `json:"progress_ms"`
	Track      *struct {
		Name string `json:"name"`
	} `json:"track"`
	Device *struct {
		Name          string `json:"name"`
		VolumePercent *int   `json:"volume_percent"`
	} `json:"device"`
	Play *struct {
		ID string `json:"id"`
	} `json:"play"`
}

// tick advances the fake clock and polls once.
func tick(e *apptest.Env, d time.Duration) time.Duration {
	e.Clock.Advance(d)
	return e.App.Svc.Tracker.Poller.Tick(context.Background())
}

func listPlays(t *testing.T, e *apptest.Env, query string) []playJSON {
	t.Helper()
	var page struct {
		Items      []playJSON `json:"items"`
		NextCursor string     `json:"next_cursor"`
	}
	e.Admin.MustDo(http.MethodGet, "/plays"+query, nil, http.StatusOK, &page)
	return page.Items
}

func TestTrackerRecordsPlays(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	a, b := spotifytest.Track("A", "Song A", 200_000), spotifytest.Track("B", "Song B", 180_000)

	// Nothing playing: idle, no plays.
	if wait := tick(e, 0); wait != 30*time.Second {
		t.Fatalf("idle wait %s", wait)
	}
	var now nowJSON
	e.Admin.MustDo(http.MethodGet, "/playback", nil, http.StatusOK, &now)
	if now.Status != "idle" || now.Track != nil {
		t.Fatalf("now %+v", now)
	}

	// A plays to its end, then B is skipped after 40 s.
	for p := int64(2000); p <= 197_000; p += 5000 {
		fake.Play(a, p, true)
		if wait := tick(e, 5*time.Second); p < 190_000 && wait != 5*time.Second {
			t.Fatalf("playing wait %s at %d", wait, p)
		}
	}
	e.Admin.MustDo(http.MethodGet, "/playback", nil, http.StatusOK, &now)
	if now.Status != "playing" || now.Track == nil || now.Track.Name != "Song A" || now.ProgressMS != 197_000 || now.Play == nil ||
		now.Device == nil || now.Device.Name != "Living room" || now.Device.VolumePercent == nil || *now.Device.VolumePercent != 40 {
		t.Fatalf("now %+v", now)
	}
	for p := int64(2000); p <= 37_000; p += 5000 {
		fake.Play(b, p, true)
		tick(e, 5*time.Second)
	}
	fake.Play(a, 1000, true)
	tick(e, 5*time.Second)

	// Song B was listened to for 22% of its length: short, so only include_all lists it.
	if def := listPlays(t, e, ""); len(def) != 2 || def[1].Track.Name != "Song A" {
		t.Fatalf("default history lists %d plays, want 2 (the short one hidden)", len(def))
	}
	plays := listPlays(t, e, "?include_all=true")
	if len(plays) != 3 {
		t.Fatalf("%d plays, want 3", len(plays))
	}
	third, second, first := plays[0], plays[1], plays[2]
	if first.Track.Name != "Song A" || !first.Completed || first.Skipped || first.EndReason != "trackdone" || first.Open ||
		first.ListenedMS < 198_000 || first.ListenedMS > 201_000 || first.Source != "live" || len(first.Sources) != 1 {
		t.Fatalf("first %+v", first)
	}
	if first.Track.ArtistNames != "Artist of Song A, Guest" || first.Track.Album == nil || first.Track.Album.ImageURL != "https://i.scdn.co/image/A-640" ||
		first.Device == nil || first.Device.Name != "Living room" || first.Context == nil || first.Context.Type != "playlist" {
		t.Fatalf("first metadata %+v", first)
	}
	if second.Track.Name != "Song B" || !second.Skipped || second.Completed || second.EndReason != "next" ||
		second.ListenedMS < 39_000 || second.ListenedMS > 43_000 || !second.StartedAt.Equal(*first.EndedAt) {
		t.Fatalf("second %+v (first ended %s)", second, first.EndedAt)
	}
	if !third.Open || third.Track.ID != first.Track.ID || third.EndedAt != nil {
		t.Fatalf("third %+v", third)
	}

	// Filters and detail pages.
	if got := listPlays(t, e, "?track_id="+first.Track.ID); len(got) != 2 {
		t.Fatalf("by track: %d", len(got))
	}
	if got := listPlays(t, e, "?q=song+b&include_all=true"); len(got) != 1 || got[0].ID != second.ID {
		t.Fatalf("by text: %+v", got)
	}
	if got := listPlays(t, e, "?min_listened_ms=100000"); len(got) != 1 {
		t.Fatalf("by listened: %d", len(got))
	}
	var one playJSON
	e.Admin.MustDo(http.MethodGet, "/plays/"+first.ID, nil, http.StatusOK, &one)
	if len(one.Track.Artists) != 2 || one.Track.Artists[1].Name != "Guest" {
		t.Fatalf("artists %+v", one.Track.Artists)
	}
	var track struct {
		Totals struct {
			Plays      int64 `json:"plays"`
			ListenedMS int64 `json:"listened_ms"`
		} `json:"totals"`
	}
	e.Admin.MustDo(http.MethodGet, "/tracks/"+first.Track.ID, nil, http.StatusOK, &track)
	if track.Totals.Plays != 1 || track.Totals.ListenedMS < 198_000 { // the open play is under 30 s
		t.Fatalf("track totals %+v", track.Totals)
	}
	var artist struct {
		Name   string `json:"name"`
		Totals struct {
			Plays int64 `json:"plays"`
		} `json:"totals"`
		Tracks []struct {
			Name  string `json:"name"`
			Plays int64  `json:"plays"`
		} `json:"tracks"`
	}
	e.Admin.MustDo(http.MethodGet, "/artists/"+one.Track.Artists[1].ID+"?include_all=true", nil, http.StatusOK, &artist)
	if artist.Name != "Guest" || artist.Totals.Plays != 2 || len(artist.Tracks) != 2 {
		t.Fatalf("artist %+v", artist)
	}
	e.Admin.MustDo(http.MethodGet, "/albums/"+first.Track.Album.ID, nil, http.StatusOK, nil)

	// Deleting: not the open play; a closed one with its revision.
	if r := e.Admin.Do(http.MethodDelete, "/plays/"+third.ID, nil); r.Status != http.StatusConflict {
		t.Fatalf("deleting the open play: %d", r.Status)
	}
	if r := e.Admin.Do(http.MethodDelete, "/plays/"+second.ID, nil, "If-Match", `"r999"`); r.Status != http.StatusPreconditionFailed {
		t.Fatalf("stale delete: %d", r.Status)
	}
	e.Admin.MustDo(http.MethodDelete, "/plays/"+second.ID, nil, http.StatusNoContent, nil)
	if got := listPlays(t, e, ""); len(got) != 2 {
		t.Fatalf("after delete: %d", len(got))
	}
	member := e.NewMember("mia")
	if r := member.Do(http.MethodDelete, "/plays/"+first.ID, nil); r.Status != http.StatusForbidden {
		t.Fatalf("member delete: %d", r.Status)
	}
	member.MustDo(http.MethodGet, "/plays", nil, http.StatusOK, nil)
}

func TestTrackerSurvivesARestartMidTrack(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	a := spotifytest.Track("A", "Song A", 200_000)
	for p := int64(0); p <= 60_000; p += 5000 {
		fake.Play(a, p, true)
		tick(e, 5*time.Second)
	}
	// A new poller, as after a restart, 10 s later.
	old := e.App.Svc.Tracker.Poller
	e.App.Svc.Tracker.Poller = &tracker.Poller{Store: &tracker.Store{Deps: old.Store.Deps}, Player: old.Player, Clock: old.Clock, Log: old.Log, Opts: old.Opts}
	for p := int64(70_000); p <= 100_000; p += 5000 {
		fake.Play(a, p, true)
		d := 5 * time.Second
		if p == 70_000 {
			d = 10 * time.Second
		}
		tick(e, d)
	}
	plays := listPlays(t, e, "")
	if len(plays) != 1 || !plays[0].Open || plays[0].ListenedMS < 99_000 || plays[0].ListenedMS > 101_000 {
		t.Fatalf("plays %+v", plays)
	}
}

func TestTrackerBacksOffAndParks(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	a := spotifytest.Track("A", "Song A", 200_000)
	fake.Play(a, 0, true)
	tick(e, time.Second)
	e.App.Svc.Tracker.Poller.Jitter = func() float64 { return 1 }

	// Server errors: back off, keep the play open.
	fake.FailNext("GET /me/player", spotifytest.Failure{Status: 502})
	fake.FailNext("GET /me/player", spotifytest.Failure{Status: 502})
	if wait := tick(e, 5*time.Second); wait != 2*time.Second {
		t.Fatalf("first failure wait %s", wait)
	}
	if wait := tick(e, 2*time.Second); wait != 4*time.Second {
		t.Fatalf("second failure wait %s", wait)
	}
	var st struct {
		Polling           bool   `json:"polling"`
		Problem           string `json:"problem"`
		LastError         string `json:"last_error"`
		ConsecutiveErrors int    `json:"consecutive_errors"`
		Paused            bool   `json:"paused"`
	}
	e.Admin.MustDo(http.MethodGet, "/tracker", nil, http.StatusOK, &st)
	if !st.Polling || st.ConsecutiveErrors != 2 || st.LastError == "" {
		t.Fatalf("status %+v", st)
	}
	fake.Play(a, 11_000, true)
	tick(e, 4*time.Second)
	if plays := listPlays(t, e, ""); len(plays) != 1 || !plays[0].Open || plays[0].ListenedMS != 11_000 {
		t.Fatalf("plays %+v", plays)
	}

	// Rate limited: wait as long as Spotify says.
	fake.FailNext("GET /me/player", spotifytest.Failure{Status: 429, RetryAfter: 30})
	if wait := tick(e, 5*time.Second); wait != 31*time.Second {
		t.Fatalf("rate limit wait %s", wait)
	}
	fake.Play(a, 47_000, true)
	tick(e, 31*time.Second)

	// Paused by an administrator: the play closes and nothing is asked.
	e.Admin.MustDo(http.MethodPost, "/tracker/pause", nil, http.StatusOK, &st)
	if st.Polling || !st.Paused || st.Problem == "" {
		t.Fatalf("paused status %+v", st)
	}
	calls := fake.Calls("GET /me/player")
	tick(e, time.Minute)
	if fake.Calls("GET /me/player") != calls {
		t.Fatal("a paused tracker asked Spotify")
	}
	plays := listPlays(t, e, "")
	if len(plays) != 1 || plays[0].Open || plays[0].EndReason != "gap" {
		t.Fatalf("plays after pause %+v", plays)
	}
	var now nowJSON
	e.Admin.MustDo(http.MethodGet, "/playback", nil, http.StatusOK, &now)
	if now.Status != "disconnected" {
		t.Fatalf("now %+v", now)
	}
	member := e.NewMember("mia")
	if r := member.Do(http.MethodPost, "/tracker/resume", nil); r.Status != http.StatusForbidden {
		t.Fatalf("member resume: %d", r.Status)
	}
	e.Admin.MustDo(http.MethodPost, "/tracker/resume", nil, http.StatusOK, &st)
	if !st.Polling {
		t.Fatalf("resumed status %+v", st)
	}

	// The authorisation is revoked: the tracker parks and says why.
	fake.Revoke()
	fake.ExpireAccess()
	if wait := tick(e, 5*time.Second); wait != time.Minute {
		t.Fatalf("parked wait %s", wait)
	}
	e.Admin.MustDo(http.MethodGet, "/tracker", nil, http.StatusOK, &st)
	if st.Polling || st.Problem == "" {
		t.Fatalf("revoked status %+v", st)
	}
}

func TestTrackerIgnoresPrivateSessionsAndAdverts(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	a := spotifytest.Track("A", "Song A", 200_000)
	fake.Play(a, 0, true)
	fake.Lock()
	fake.Playback.Device.IsPrivateSession = true
	fake.Unlock()
	tick(e, time.Second)
	tick(e, 5*time.Second)
	var now nowJSON
	e.Admin.MustDo(http.MethodGet, "/playback", nil, http.StatusOK, &now)
	if now.Status != "private" || now.Track != nil || len(listPlays(t, e, "")) != 0 {
		t.Fatalf("private session leaked: %+v", now)
	}
	fake.Play(a, 0, true)
	fake.Lock()
	fake.Playback.CurrentlyPlayingType, fake.Playback.Item = "ad", nil
	fake.Unlock()
	tick(e, 5*time.Second)
	if len(listPlays(t, e, "")) != 0 {
		t.Fatal("an advert was recorded")
	}
}
