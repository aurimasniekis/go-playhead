package acceptance_test

import (
	"context"
	"net/http"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/config"
)

// seedShare inserts one play of its own track, with its own artist and album.
// open leaves the play without an end; uncertain marks its listened time as an
// estimate. The track is 200 s long unless duration says otherwise.
func seedShare(t *testing.T, e *apptest.Env, name, start string, listened, duration int64, uncertain, open bool) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, start)
	if err != nil {
		t.Fatal(err)
	}
	ms := at.UnixMilli()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := e.App.DB.W.ExecContext(context.Background(), q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO albums(id, spotify_uri, name, created_at, updated_at) VALUES (?, ?, ?, 0, 0)`, "alb_"+name, "spotify:album:"+name, "Album "+name)
	exec(`INSERT INTO tracks(id, spotify_uri, name, album_id, artist_names, duration_ms, first_played_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 200000, ?, 0, 0)`,
		"trk_"+name, "spotify:track:"+name, "Track "+name, "alb_"+name, "Artist "+name, ms)
	exec(`INSERT INTO artists(id, spotify_uri, name, first_played_at, created_at, updated_at) VALUES (?, ?, ?, ?, 0, 0)`, "art_"+name, "spotify:artist:"+name, "Artist "+name, ms)
	exec(`INSERT INTO track_artists(track_id, artist_id, position) VALUES (?, ?, 0)`, "trk_"+name, "art_"+name)
	var ended any = ms + listened
	if open {
		ended = nil
	}
	exec(`INSERT INTO plays(id, track_id, started_at, ended_at, last_seen_at, listened_ms, duration_ms, completed, skipped, uncertain, source, sources, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, ?, 'live', 1, ?, ?)`, "ply_"+name, "trk_"+name, ms, ended, ms+listened, listened, duration, uncertain, ms, ms)
}

// seedShares seeds one play a day, 1 to 6 November 2026 (the fake clock is at
// 15 November), around a 35% threshold of a 200 s track (70 s):
//
//	exact    70 000 ms of 200 000: counts (exactly the threshold)
//	below    69 999 ms of 200 000: short
//	nodur    1 000 ms, duration 0: counts (nothing to take a share of)
//	est      1 000 ms of 200 000, an estimate (uncertain): counts
//	zero     0 ms of 200 000: short
//	open     1 000 ms of 200 000, still playing: counts
func seedShares(t *testing.T, e *apptest.Env) {
	t.Helper()
	seedShare(t, e, "exact", "2026-11-01T12:00:00Z", 70_000, 200_000, false, false)
	seedShare(t, e, "below", "2026-11-02T12:00:00Z", 69_999, 200_000, false, false)
	seedShare(t, e, "nodur", "2026-11-03T12:00:00Z", 1_000, 0, false, false)
	seedShare(t, e, "est", "2026-11-04T12:00:00Z", 1_000, 200_000, true, false)
	seedShare(t, e, "zero", "2026-11-05T12:00:00Z", 0, 200_000, false, false)
	seedShare(t, e, "open", "2026-11-06T12:00:00Z", 1_000, 200_000, false, true)
}

func shareEnv(t *testing.T, percent int) *apptest.Env {
	t.Helper()
	e := apptest.Start(t, apptest.WithConfig(func(c *config.Config) {
		c.Locale.Timezone = "UTC"
		c.Stats.MinListenedPercent = percent
	}))
	seedShares(t, e)
	return e
}

var (
	countedNames = []string{"exact", "nodur", "est", "open"}
	allNames     = []string{"exact", "below", "nodur", "est", "zero", "open"}
)

func getMap(t *testing.T, e *apptest.Env, path string) map[string]any {
	t.Helper()
	var m map[string]any
	e.Admin.MustDo(http.MethodGet, path, nil, http.StatusOK, &m)
	return m
}

// names returns the sorted "Track x" suffixes of the items' name or track name.
func itemNames(m map[string]any, key string) []string {
	var out []string
	for _, it := range m[key].([]any) {
		it := it.(map[string]any)
		n, _ := it["name"].(string)
		if tr, ok := it["track"].(map[string]any); ok {
			n, _ = tr["name"].(string)
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func withPrefix(prefix string, names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = prefix + n
	}
	sort.Strings(out)
	return out
}

func num(m map[string]any, key string) int64 { return int64(m[key].(float64)) }

func TestMinListenedHistory(t *testing.T) {
	e := shareEnv(t, 35)
	def := getMap(t, e, "/plays")
	if got, want := itemNames(def, "items"), withPrefix("Track ", countedNames); !reflect.DeepEqual(got, want) {
		t.Fatalf("default history %v, want %v", got, want)
	}
	all := getMap(t, e, "/plays?include_all=true")
	if got, want := itemNames(all, "items"), withPrefix("Track ", allNames); !reflect.DeepEqual(got, want) {
		t.Fatalf("include_all history %v, want %v", got, want)
	}
	for _, it := range all["items"].([]any) {
		it := it.(map[string]any)
		name := it["track"].(map[string]any)["name"].(string)
		short := name == "Track below" || name == "Track zero"
		if it["short"].(bool) != short {
			t.Errorf("%s: short = %v", name, it["short"])
		}
	}
	// A play that is hidden by default can still be fetched by its id and says it is short.
	one := getMap(t, e, "/plays/ply_below")
	if one["short"] != true {
		t.Fatalf("play below: %v", one)
	}
	// A narrower filter combines with the threshold.
	if n := len(getMap(t, e, "/plays?track_id=trk_below")["items"].([]any)); n != 0 {
		t.Fatalf("hidden track's history has %d plays", n)
	}
	if n := len(getMap(t, e, "/plays?track_id=trk_below&include_all=true")["items"].([]any)); n != 1 {
		t.Fatalf("include_all track history has %d plays", n)
	}
}

func TestMinListenedOffShowsEverything(t *testing.T) {
	e := shareEnv(t, 0)
	if got, want := itemNames(getMap(t, e, "/plays"), "items"), withPrefix("Track ", allNames); !reflect.DeepEqual(got, want) {
		t.Fatalf("history with the threshold off %v, want %v", got, want)
	}
	if s := getMap(t, e, "/stats/summary"); num(s, "started") != 6 {
		t.Fatalf("summary with the threshold off %v", s)
	}
}

func TestMinListenedStats(t *testing.T) {
	e := shareEnv(t, 35)
	for _, tc := range []struct {
		name  string
		query string
		// counted and all are the expected values of check.
		check func(t *testing.T, m map[string]any, all bool)
	}{
		{"summary", "/stats/summary", func(t *testing.T, m map[string]any, all bool) {
			// plays: listened for at least the 30 s tracker.min_play
			wantStarted, wantListened, wantPlays, wantTracks := int64(4), int64(73_000), int64(1), int64(1)
			wantNew, wantDays := int64(4), 4
			if all {
				wantStarted, wantListened, wantPlays, wantTracks, wantNew, wantDays = 6, 142_999, 2, 2, 6, 5
			}
			if num(m, "started") != wantStarted || num(m, "listened_ms") != wantListened || num(m, "plays") != wantPlays || num(m, "tracks") != wantTracks ||
				num(m, "artists") != wantTracks || num(m, "albums") != wantTracks || num(m, "new_tracks") != wantNew || num(m, "new_artists") != wantNew ||
				int(m["active_days"].(float64)) != wantDays {
				t.Fatalf("summary %v", m)
			}
		}},
		{"top tracks", "/stats/top?kind=tracks&by=time", func(t *testing.T, m map[string]any, all bool) {
			want := withPrefix("Track ", countedNames)
			if all {
				want = withPrefix("Track ", []string{"exact", "below", "nodur", "est", "open"}) // zero listened and no time: not ranked
			}
			if got := itemNames(m, "items"); !reflect.DeepEqual(got, want) {
				t.Fatalf("top tracks %v, want %v", got, want)
			}
		}},
		{"top artists", "/stats/top?kind=artists", func(t *testing.T, m map[string]any, all bool) {
			want := 4
			if all {
				want = 5
			}
			if got := len(m["items"].([]any)); got != want {
				t.Fatalf("top artists: %d, want %d", got, want)
			}
		}},
		{"top albums", "/stats/top?kind=albums", func(t *testing.T, m map[string]any, all bool) {
			for _, n := range itemNames(m, "items") {
				if n == "Album below" && !all {
					t.Fatalf("short listen ranked by default: %s", n)
				}
			}
		}},
		{"top contexts", "/stats/top?kind=contexts", func(t *testing.T, m map[string]any, all bool) {}},
		{"timeline", "/stats/timeline?from=2026-11-01T00:00:00Z&to=2026-11-08T00:00:00Z", func(t *testing.T, m map[string]any, all bool) {
			var listened, plays int64
			for _, b := range m["buckets"].([]any) {
				b := b.(map[string]any)
				listened += num(b, "listened_ms")
				plays += num(b, "plays")
			}
			want, wantPlays := int64(73_000), int64(1)
			if all {
				want, wantPlays = 142_999, 2
			}
			if listened != want || plays != wantPlays {
				t.Fatalf("timeline listened %d plays %d, want %d and %d", listened, plays, want, wantPlays)
			}
		}},
		{"heatmap", "/stats/heatmap", func(t *testing.T, m map[string]any, all bool) {
			var listened int64
			for _, c := range m["cells"].([]any) {
				listened += num(c.(map[string]any), "listened_ms")
			}
			want := int64(73_000)
			if all {
				want = 142_999
			}
			if listened != want {
				t.Fatalf("heatmap listened %d, want %d", listened, want)
			}
		}},
		{"streaks", "/stats/streaks", func(t *testing.T, m map[string]any, all bool) {
			// Only plays of 30 s or more count towards a streak: exact (1 Nov), and below (2 Nov) with include_all.
			want := 1
			if all {
				want = 2
			}
			if int(m["longest_days"].(float64)) != want {
				t.Fatalf("streaks %v", m)
			}
		}},
		{"breakdown", "/stats/breakdown?by=source", func(t *testing.T, m map[string]any, all bool) {
			items := m["items"].([]any)
			want := int64(73_000)
			if all {
				want = 142_999
			}
			if len(items) != 1 || num(items[0].(map[string]any), "listened_ms") != want {
				t.Fatalf("breakdown %v", items)
			}
		}},
		{"discovery", "/stats/discovery", func(t *testing.T, m map[string]any, all bool) {
			want := withPrefix("Track ", countedNames)
			if all {
				want = withPrefix("Track ", allNames)
			}
			if got := itemNames(m, "tracks"); !reflect.DeepEqual(got, want) {
				t.Fatalf("discovered tracks %v, want %v", got, want)
			}
			if got := len(m["artists"].([]any)); got != len(want) {
				t.Fatalf("discovered artists %d, want %d", got, len(want))
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sep := "?"
			if len(tc.query) > 0 && contains(tc.query, "?") {
				sep = "&"
			}
			tc.check(t, getMap(t, e, tc.query), false)
			tc.check(t, getMap(t, e, tc.query+sep+"include_all=true"), true)
		})
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestMinListenedDetails(t *testing.T) {
	e := shareEnv(t, 35)
	totals := func(path string) (int64, int64) {
		m := getMap(t, e, path)["totals"].(map[string]any)
		return num(m, "plays"), num(m, "listened_ms")
	}
	if p, ms := totals("/tracks/trk_below"); p != 0 || ms != 0 {
		t.Fatalf("short track totals %d %d", p, ms)
	}
	if p, ms := totals("/tracks/trk_below?include_all=true"); p != 1 || ms != 69_999 {
		t.Fatalf("short track totals with include_all %d %d", p, ms)
	}
	if p, ms := totals("/artists/art_below"); p != 0 || ms != 0 {
		t.Fatalf("short artist totals %d %d", p, ms)
	}
	if p, _ := totals("/albums/alb_below?include_all=true"); p != 1 {
		t.Fatalf("short album totals with include_all %d", p)
	}
	if p, ms := totals("/tracks/trk_exact"); p != 1 || ms != 70_000 {
		t.Fatalf("exact track totals %d %d", p, ms)
	}
}

func TestMinListenedPercentBounds(t *testing.T) {
	// 100: only a play that ran its whole length counts; an estimate still does.
	e := shareEnv(t, 100)
	if got, want := itemNames(getMap(t, e, "/plays"), "items"), withPrefix("Track ", []string{"nodur", "est", "open"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("history at 100%% %v, want %v", got, want)
	}
	c := config.Defaults()
	if c.Stats.MinListenedPercent != 35 {
		t.Fatalf("default %d, want 35", c.Stats.MinListenedPercent)
	}
	for _, bad := range []int{-1, 101} {
		c.Stats.MinListenedPercent = bad
		if err := c.Validate(); err == nil {
			t.Errorf("%d accepted", bad)
		}
	}
}

func TestMinListenedMCP(t *testing.T) {
	e := shareEnv(t, 35)
	cs := mcpSession(t, e, e.CreateToken("assistant", false, auth.PermHistoryRead))
	count := func(tool string, args map[string]any) int {
		var out struct {
			Items []any `json:"items"`
		}
		callTool(t, cs, tool, args, &out)
		return len(out.Items)
	}
	if n := count("list_plays", nil); n != len(countedNames) {
		t.Fatalf("list_plays by default: %d", n)
	}
	if n := count("list_plays", map[string]any{"include_all": true}); n != len(allNames) {
		t.Fatalf("list_plays with include_all: %d", n)
	}
	var sum map[string]any
	callTool(t, cs, "stats_summary", map[string]any{"include_all": true}, &sum)
	if num(sum, "started") != 6 {
		t.Fatalf("stats_summary with include_all: %v", sum)
	}
	callTool(t, cs, "stats_summary", nil, &sum)
	if num(sum, "started") != 4 {
		t.Fatalf("stats_summary by default: %v", sum)
	}
}

// What is new in a range is judged by counted plays: a short listen before the
// range does not make a track old, a short listen in the range does not make
// it new.
func TestMinListenedNewInRange(t *testing.T) {
	e := apptest.Start(t, apptest.WithConfig(func(c *config.Config) {
		c.Locale.Timezone = "UTC"
		c.Stats.MinListenedPercent = 35
	}))
	seedShare(t, e, "a", "2026-11-10T12:00:00Z", 100_000, 200_000, false, false) // counts
	seedShare(t, e, "b", "2026-11-10T12:00:00Z", 100_000, 200_000, false, false) // counts
	seedShare(t, e, "c", "2026-11-10T12:00:00Z", 10_000, 200_000, false, false)  // short
	early := func(track string, listened int64) {
		t.Helper()
		at, _ := time.Parse(time.RFC3339, "2026-10-01T12:00:00Z")
		ms := at.UnixMilli()
		if _, err := e.App.DB.W.ExecContext(context.Background(), `INSERT INTO plays(id, track_id, started_at, ended_at, last_seen_at, listened_ms, duration_ms, source, sources, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 200000, 'live', 1, ?, ?)`, "early_"+track, "trk_"+track, ms, ms+listened, ms+listened, listened, ms, ms); err != nil {
			t.Fatal(err)
		}
	}
	early("a", 10_000)  // a short listen: a is still new in November
	early("b", 150_000) // a counted one: b is old
	for _, q := range []string{"UPDATE tracks SET first_played_at = (SELECT min(started_at) FROM plays WHERE track_id = tracks.id)",
		"UPDATE artists SET first_played_at = (SELECT min(p.started_at) FROM plays p JOIN track_artists ta ON ta.track_id = p.track_id WHERE ta.artist_id = artists.id)"} {
		if _, err := e.App.DB.W.ExecContext(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	const rng = "from=2026-11-05T00:00:00Z&to=2026-11-15T00:00:00Z"
	for _, tc := range []struct {
		all  bool
		want string
	}{{false, "Track a"}, {true, "Track c"}} {
		suffix := ""
		if tc.all {
			suffix = "&include_all=true"
		}
		s := getMap(t, e, "/stats/summary?"+rng+suffix)
		if num(s, "new_tracks") != 1 || num(s, "new_artists") != 1 {
			t.Errorf("all=%v: summary %v", tc.all, s)
		}
		d := getMap(t, e, "/stats/discovery?"+rng+suffix)
		if got := itemNames(d, "tracks"); !reflect.DeepEqual(got, []string{tc.want}) {
			t.Errorf("all=%v: new tracks %v, want %s", tc.all, got, tc.want)
		}
		if got := itemNames(d, "artists"); !reflect.DeepEqual(got, []string{"Artist " + tc.want[len("Track "):]}) {
			t.Errorf("all=%v: new artists %v", tc.all, got)
		}
	}
}
