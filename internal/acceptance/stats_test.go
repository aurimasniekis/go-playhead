package acceptance_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/config"
)

// seedPlay inserts a closed play of track (created on first use, with its
// artists) starting at the UTC instant start.
func seedPlay(t *testing.T, e *apptest.Env, track string, artists []string, start string, listenedMS int64, skipped bool) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, start)
	if err != nil {
		t.Fatal(err)
	}
	ms := at.UnixMilli()
	db := e.App.DB.W
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT OR IGNORE INTO albums(id, spotify_uri, name, created_at, updated_at) VALUES (?, ?, ?, 0, 0)`, "alb_"+track, "spotify:album:"+track, "Album "+track)
	exec(`INSERT OR IGNORE INTO tracks(id, spotify_uri, name, album_id, artist_names, duration_ms, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 200000, 0, 0)`,
		"trk_"+track, "spotify:track:"+track, "Track "+track, "alb_"+track, fmt.Sprint(artists))
	exec(`UPDATE tracks SET first_played_at = ? WHERE id = ? AND (first_played_at IS NULL OR first_played_at > ?)`, ms, "trk_"+track, ms)
	for i, a := range artists {
		exec(`INSERT OR IGNORE INTO artists(id, spotify_uri, name, created_at, updated_at) VALUES (?, ?, ?, 0, 0)`, "art_"+a, "spotify:artist:"+a, "Artist "+a)
		exec(`UPDATE artists SET first_played_at = ? WHERE id = ? AND (first_played_at IS NULL OR first_played_at > ?)`, ms, "art_"+a, ms)
		exec(`INSERT OR IGNORE INTO track_artists(track_id, artist_id, position) VALUES (?, ?, ?)`, "trk_"+track, "art_"+a, i)
	}
	exec(`INSERT INTO plays(id, track_id, started_at, ended_at, last_seen_at, listened_ms, duration_ms, completed, skipped, source, sources, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 200000, ?, ?, 'live', 1, ?, ?)`,
		fmt.Sprintf("ply_%s_%d", track, ms), "trk_"+track, ms, ms+listenedMS, ms+listenedMS, listenedMS, !skipped, skipped, ms, ms)
}

// seedAutumn seeds plays around the end of daylight saving time in Vilnius
// (2026-10-25, 04:00 EEST becomes 03:00 EET). The fake clock is at
// 2026-11-15 09:00 UTC.
func seedAutumn(t *testing.T, e *apptest.Env) {
	t.Helper()
	seedPlay(t, e, "1", []string{"x"}, "2026-10-24T20:30:00Z", 200_000, false) // Sat 23:30 EEST
	seedPlay(t, e, "1", []string{"x"}, "2026-10-25T00:30:00Z", 200_000, false) // Sun 03:30 EEST
	seedPlay(t, e, "1", []string{"x"}, "2026-10-25T01:30:00Z", 200_000, false) // Sun 03:30 EET (the repeated hour)
	seedPlay(t, e, "2", []string{"y"}, "2026-10-25T21:59:00Z", 180_000, false) // Sun 23:59 EET
	seedPlay(t, e, "2", []string{"y"}, "2026-10-25T22:01:00Z", 180_000, false) // Mon 00:01 EET
	seedPlay(t, e, "3", []string{"x", "y"}, "2026-11-14T10:00:00Z", 10_000, true)
	seedPlay(t, e, "2", []string{"y"}, "2026-11-15T08:00:00Z", 180_000, false)
}

func statsEnv(t *testing.T, tz string) *apptest.Env {
	t.Helper()
	e := apptest.Start(t, apptest.WithConfig(func(c *config.Config) {
		c.Locale.Timezone = tz
		c.Stats.MinListenedPercent = 0 // these tests seed a 10 s play of a 200 s track and count it
	}))
	seedAutumn(t, e)
	return e
}

type timelineJSON struct {
	Bucket  string `json:"bucket"`
	Buckets []struct {
		Start      string `json:"start"`
		Plays      int64  `json:"plays"`
		ListenedMS int64  `json:"listened_ms"`
	} `json:"buckets"`
}

func TestStatsCutDaysInTheConfiguredTimezone(t *testing.T) {
	for _, tc := range []struct {
		tz   string
		days map[string]int64 // plays per day, 24 to 26 October
		// sundayHour3 is the number of plays in Sunday's hour 3.
		sundayHour3 int64
		longest     int
	}{
		{"Europe/Vilnius", map[string]int64{"2026-10-24": 1, "2026-10-25": 3, "2026-10-26": 1}, 2, 3},
		{"UTC", map[string]int64{"2026-10-24": 1, "2026-10-25": 4, "2026-10-26": 0}, 0, 2},
	} {
		t.Run(tc.tz, func(t *testing.T) {
			e := statsEnv(t, tc.tz)
			loc, _ := time.LoadLocation(tc.tz)
			from := time.Date(2026, 10, 24, 0, 0, 0, 0, loc).Format(time.RFC3339)
			to := time.Date(2026, 10, 27, 0, 0, 0, 0, loc).Format(time.RFC3339)
			q := "?from=" + urlEscape(from) + "&to=" + urlEscape(to)
			var tl timelineJSON
			e.Admin.MustDo(http.MethodGet, "/stats/timeline"+q, nil, http.StatusOK, &tl)
			if tl.Bucket != "day" || len(tl.Buckets) != 3 {
				t.Fatalf("timeline %+v", tl)
			}
			for _, b := range tl.Buckets {
				if b.Plays != tc.days[b.Start] {
					t.Fatalf("%s: %d plays, want %d (%+v)", b.Start, b.Plays, tc.days[b.Start], tl.Buckets)
				}
			}
			var hm struct {
				Cells []struct {
					Weekday, Hour int
					Plays         int64
				} `json:"cells"`
			}
			e.Admin.MustDo(http.MethodGet, "/stats/heatmap"+q, nil, http.StatusOK, &hm)
			if len(hm.Cells) != 168 || hm.Cells[6*24+3].Plays != tc.sundayHour3 {
				t.Fatalf("Sunday 03:00: %+v", hm.Cells[6*24+3])
			}
			var st struct {
				CurrentDays  int    `json:"current_days"`
				LongestDays  int    `json:"longest_days"`
				LongestStart string `json:"longest_start"`
				BusiestDay   struct {
					Date string `json:"date"`
				} `json:"busiest_day"`
			}
			e.Admin.MustDo(http.MethodGet, "/stats/streaks", nil, http.StatusOK, &st)
			if st.LongestDays != tc.longest || st.LongestStart != "2026-10-24" || st.CurrentDays != 1 || st.BusiestDay.Date != "2026-10-25" {
				t.Fatalf("streaks %+v", st)
			}
		})
	}
}

func urlEscape(s string) string {
	out := ""
	for _, r := range s {
		if r == '+' {
			out += "%2B"
		} else {
			out += string(r)
		}
	}
	return out
}

func TestStatsSummaryTopAndBreakdown(t *testing.T) {
	e := statsEnv(t, "Europe/Vilnius")
	var sum struct {
		Plays, Started, Tracks, Artists, Albums, Skipped, Completed int64
		ListenedMS                                                  int64   `json:"listened_ms"`
		SkipRate                                                    float64 `json:"skip_rate"`
		ActiveDays                                                  int     `json:"active_days"`
		NewTracks                                                   int64   `json:"new_tracks"`
		NewArtists                                                  int64   `json:"new_artists"`
		Range                                                       struct {
			From     *time.Time `json:"from"`
			Timezone string     `json:"timezone"`
		} `json:"range"`
	}
	e.Admin.MustDo(http.MethodGet, "/stats/summary", nil, http.StatusOK, &sum)
	if sum.Plays != 6 || sum.Started != 7 || sum.Tracks != 2 || sum.Artists != 2 || sum.Albums != 2 || sum.Skipped != 1 || sum.Completed != 6 ||
		sum.ListenedMS != 3*200_000+3*180_000+10_000 || sum.ActiveDays != 5 || sum.NewTracks != 3 || sum.NewArtists != 2 ||
		sum.Range.From != nil || sum.Range.Timezone != "Europe/Vilnius" {
		t.Fatalf("summary %+v", sum)
	}
	if sum.SkipRate < 0.14 || sum.SkipRate > 0.15 {
		t.Fatalf("skip rate %v", sum.SkipRate)
	}
	e.Admin.MustDo(http.MethodGet, "/stats/summary?period=7d", nil, http.StatusOK, &sum)
	if sum.Plays != 1 || sum.Started != 2 || sum.NewTracks != 1 || sum.NewArtists != 0 || sum.Range.From == nil ||
		!sum.Range.From.Equal(time.Date(2026, 11, 8, 22, 0, 0, 0, time.UTC)) { // 9 November 00:00 in Vilnius
		t.Fatalf("7d summary %+v", sum)
	}

	var top struct {
		Items []struct {
			Rank       int    `json:"rank"`
			ID         string `json:"id"`
			Name       string `json:"name"`
			Plays      int64  `json:"plays"`
			ListenedMS int64  `json:"listened_ms"`
			Skips      int64  `json:"skips"`
		} `json:"items"`
	}
	e.Admin.MustDo(http.MethodGet, "/stats/top?kind=artists", nil, http.StatusOK, &top)
	if len(top.Items) != 2 || top.Items[0].Name != "Artist x" || top.Items[0].Plays != 3 || top.Items[0].ListenedMS != 610_000 ||
		top.Items[1].Name != "Artist y" || top.Items[1].Rank != 2 {
		t.Fatalf("top artists %+v", top)
	}
	e.Admin.MustDo(http.MethodGet, "/stats/top?kind=tracks&by=time&limit=1", nil, http.StatusOK, &top)
	if len(top.Items) != 1 || top.Items[0].Name != "Track 1" {
		t.Fatalf("top tracks %+v", top)
	}
	e.Admin.MustDo(http.MethodGet, "/stats/top?kind=tracks&by=skips", nil, http.StatusOK, &top)
	if len(top.Items) != 1 || top.Items[0].Name != "Track 3" || top.Items[0].Skips != 1 {
		t.Fatalf("most skipped %+v", top)
	}
	e.Admin.MustDo(http.MethodGet, "/stats/top?kind=albums", nil, http.StatusOK, &top)
	if len(top.Items) != 3 {
		t.Fatalf("top albums %+v", top)
	}

	var bd struct {
		Items []struct {
			Key   string  `json:"key"`
			Plays int64   `json:"plays"`
			Share float64 `json:"share"`
		} `json:"items"`
	}
	e.Admin.MustDo(http.MethodGet, "/stats/breakdown?by=source", nil, http.StatusOK, &bd)
	if len(bd.Items) != 1 || bd.Items[0].Key != "live" || bd.Items[0].Plays != 6 || bd.Items[0].Share != 1 {
		t.Fatalf("breakdown %+v", bd)
	}
	e.Admin.MustDo(http.MethodGet, "/stats/breakdown?by=device", nil, http.StatusOK, &bd)
	if len(bd.Items) != 1 {
		t.Fatalf("device breakdown %+v", bd)
	}

	var disc struct {
		Artists []struct {
			Name string `json:"name"`
		} `json:"artists"`
		Tracks []struct {
			Name  string `json:"name"`
			Plays int64  `json:"plays"`
		} `json:"tracks"`
	}
	e.Admin.MustDo(http.MethodGet, "/stats/discovery?period=30d", nil, http.StatusOK, &disc)
	if len(disc.Artists) != 2 || len(disc.Tracks) != 3 || disc.Tracks[0].Plays != 3 {
		t.Fatalf("discovery %+v", disc)
	}

	// Weeks start on Monday; an explicit bucket is honoured; bad input is refused.
	var tl timelineJSON
	e.Admin.MustDo(http.MethodGet, "/stats/timeline?bucket=week", nil, http.StatusOK, &tl)
	if tl.Buckets[0].Start != "2026-10-19" || tl.Buckets[0].Plays != 4 || tl.Buckets[1].Start != "2026-10-26" || tl.Buckets[1].Plays != 1 ||
		tl.Buckets[len(tl.Buckets)-1].Start != "2026-11-09" {
		t.Fatalf("weeks %+v", tl.Buckets)
	}
	for _, q := range []string{"/stats/top?kind=genres", "/stats/summary?period=fortnight", "/stats/summary?from=2026-11-10T00:00:00Z&to=2026-11-01T00:00:00Z"} {
		if r := e.Admin.Do(http.MethodGet, q, nil); r.Status != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", q, r.Status)
		}
	}
	tok := e.CreateToken("no history", false, "playback.read")
	if r := e.WithToken(tok).Do(http.MethodGet, "/stats/summary", nil); r.Status != http.StatusForbidden {
		t.Fatalf("token without history.read: %d", r.Status)
	}
}
