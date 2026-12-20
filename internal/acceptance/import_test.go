package acceptance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

type batchJSON struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	RowsTotal     int64  `json:"rows_total"`
	RowsDone      int64  `json:"rows_done"`
	RowsInserted  int64  `json:"rows_inserted"`
	RowsMerged    int64  `json:"rows_merged"`
	RowsDuplicate int64  `json:"rows_duplicate"`
	RowsSkipped   int64  `json:"rows_skipped"`
	Error         string `json:"error"`
}

func historyRow(ts, id, name string, ms int64, extra map[string]any) map[string]any {
	r := map[string]any{"ts": ts, "ms_played": ms, "spotify_track_uri": "spotify:track:" + id, "master_metadata_track_name": name,
		"master_metadata_album_artist_name": "Artist of " + name, "master_metadata_album_album_name": "Album of " + name,
		"reason_start": "trackdone", "reason_end": "trackdone", "shuffle": false, "skipped": false, "offline": false, "incognito_mode": false,
		"platform": "ios", "conn_country": "LT", "ip_addr": "203.0.113.7", "username": "secretuser"}
	for k, v := range extra {
		r[k] = v
	}
	return r
}

func exportZip(t *testing.T, files map[string][]map[string]any) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, rows := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewEncoder(w).Encode(rows); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func upload(t *testing.T, c *apptest.Client, name string, data []byte) (*http.Response, batchJSON) {
	t.Helper()
	resp := c.Raw(http.MethodPost, "/imports?filename="+name, bytes.NewReader(data))
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var b batchJSON
	_ = json.Unmarshal(raw, &b)
	if resp.StatusCode >= 400 {
		b.Error = string(raw)
	}
	return resp, b
}

func TestImportMergesWithRecordedPlaysAndIsRepeatable(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	// The tracker records Song A live: 09:00:05 to about 09:03:25.
	a := spotifytest.Track("A", "Song A", 200_000)
	for p := int64(2000); p <= 197_000; p += 5000 {
		fake.Play(a, p, true)
		tick(e, 5*time.Second)
	}
	fake.SetPlayback(nil)
	tick(e, 5*time.Second)
	tick(e, 5*time.Second)
	live := listPlays(t, e, "")
	if len(live) != 1 {
		t.Fatalf("%d live plays", len(live))
	}

	data := exportZip(t, map[string][]map[string]any{
		"Spotify Extended Streaming History/Streaming_History_Audio_2024_0.json": {
			historyRow("2024-05-01T10:03:20Z", "X", "Old X", 200_000, nil),
			historyRow("2024-05-01T10:06:00Z", "Y", "Old Y", 20_000, map[string]any{"reason_end": "fwdbtn", "skipped": true}),
			historyRow("2024-05-01T10:06:01Z", "Y", "Old Y", 0, nil),                                            // not a listen
			historyRow("2024-05-02T08:00:00Z", "P", "Private", 100_000, map[string]any{"incognito_mode": true}), // private session
			{"ts": "2024-05-02T09:00:00Z", "ms_played": 50_000, "spotify_track_uri": nil},                       // nothing identifiable
		},
		"Spotify Extended Streaming History/Streaming_History_Audio_2026_1.json": {
			historyRow(live[0].EndedAt.Add(2*time.Second).UTC().Format(time.RFC3339), "A", "Song A", 199_000, nil), // the live play
			historyRow("2026-11-10T10:00:00Z", "X", "Old X", 150_000, nil),
		},
		"Spotify Extended Streaming History/ReadMeFirst_ExtendedStreamingHistory.pdf": nil,
	})
	resp, b := upload(t, e.Admin, "my_spotify_data.zip", data)
	if resp.StatusCode != http.StatusCreated || b.Status != "queued" || b.RowsTotal != 7 {
		t.Fatalf("upload: %d %+v", resp.StatusCode, b)
	}
	if err := e.App.Svc.Imports.ProcessAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.Admin.MustDo(http.MethodGet, "/imports/"+b.ID, nil, http.StatusOK, &b)
	if b.Status != "done" || b.RowsDone != 7 || b.RowsInserted != 3 || b.RowsMerged != 1 || b.RowsSkipped != 3 || b.RowsDuplicate != 0 {
		t.Fatalf("after import %+v", b)
	}
	plays := listPlays(t, e, "")
	if len(plays) != 4 {
		t.Fatalf("%d plays, want 4 (one live play merged, three imported)", len(plays))
	}
	merged := plays[0]
	if merged.ID != live[0].ID || merged.ListenedMS != 199_000 || strings.Join(merged.Sources, ",") != "live,import" || merged.Source != "live" ||
		!merged.StartedAt.Equal(live[0].StartedAt) {
		t.Fatalf("merged play %+v", merged)
	}
	oldY := plays[2]
	if oldY.Track.Name != "Old Y" || !oldY.Skipped || oldY.Completed || oldY.Source != "import" || oldY.ListenedMS != 20_000 ||
		oldY.Track.ArtistNames != "Artist of Old Y" || !oldY.EndedAt.Equal(time.Date(2024, 5, 1, 10, 6, 0, 0, time.UTC)) {
		t.Fatalf("imported play %+v", oldY)
	}
	// Nothing personal from the export is stored.
	var leaks int
	for _, table := range []string{"plays", "tracks", "import_batches", "audit_log"} {
		rows, err := e.App.DB.R.Query(`SELECT * FROM ` + table)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			_ = rows.Scan(ptrs...)
			for _, v := range vals {
				if s, ok := v.(string); ok && (strings.Contains(s, "203.0.113.7") || strings.Contains(s, "secretuser")) {
					leaks++
				}
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	if leaks != 0 {
		t.Fatal("the importer stored an IP address or the Spotify username")
	}

	// The same file again is refused; the same rows in another file are duplicates.
	if resp, b := upload(t, e.Admin, "again.zip", data); resp.StatusCode != http.StatusConflict {
		t.Fatalf("same file: %d %+v", resp.StatusCode, b)
	}
	single, _ := json.Marshal([]map[string]any{
		historyRow("2024-05-01T10:03:20Z", "X", "Old X", 200_000, nil),
		historyRow("2024-06-01T10:00:00Z", "X", "Old X", 60_000, nil),
	})
	resp, b2 := upload(t, e.Admin, "Streaming_History_Audio_2024_0.json", single)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("json upload: %d %+v", resp.StatusCode, b2)
	}
	if err := e.App.Svc.Imports.ProcessAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.Admin.MustDo(http.MethodGet, "/imports/"+b2.ID, nil, http.StatusOK, &b2)
	if b2.Status != "done" || b2.RowsDuplicate != 1 || b2.RowsInserted != 1 || len(listPlays(t, e, "")) != 5 {
		t.Fatalf("second import %+v", b2)
	}

	// Deleting the first import removes its own plays and keeps the live one.
	e.Admin.MustDo(http.MethodDelete, "/imports/"+b.ID, nil, http.StatusNoContent, nil)
	plays = listPlays(t, e, "")
	if len(plays) != 2 || plays[0].ID != live[0].ID || strings.Join(plays[0].Sources, ",") != "live" {
		t.Fatalf("after delete: %+v", plays)
	}
	var list struct {
		Items []batchJSON `json:"items"`
	}
	e.Admin.MustDo(http.MethodGet, "/imports", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].ID != b2.ID {
		t.Fatalf("imports %+v", list)
	}
}

func TestImportRefusesOtherFilesAndNeedsPermission(t *testing.T) {
	e := apptest.Start(t, apptest.WithConfig(func(c *config.Config) { c.Import.MaxUploadBytes = 4096 }))
	short, _ := json.Marshal([]map[string]any{{"endTime": "2024-05-01 10:00", "artistName": "A", "trackName": "T", "msPlayed": 1000}})
	for name, data := range map[string][]byte{
		"short history": short,
		"not json":      []byte("hello"),
		"empty list":    []byte("[]"),
		"empty":         {},
		"other zip":     exportZip(t, map[string][]map[string]any{"Playlist1.json": {{"name": "x"}}}),
		"too large":     bytes.Repeat([]byte(" "), 5000),
	} {
		resp, b := upload(t, e.Admin, "x.json", data)
		if resp.StatusCode != http.StatusUnprocessableEntity && resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s: status %d %s", name, resp.StatusCode, b.Error)
		}
		if name == "short history" && !strings.Contains(b.Error, "Extended streaming history") {
			t.Fatalf("short history message: %s", b.Error)
		}
	}
	var list struct {
		Items []batchJSON `json:"items"`
	}
	e.Admin.MustDo(http.MethodGet, "/imports", nil, http.StatusOK, &list)
	if len(list.Items) != 0 {
		t.Fatalf("a refused upload left a batch: %+v", list)
	}
	ok, _ := json.Marshal([]map[string]any{historyRow("2024-05-01T10:03:20Z", "X", "Old X", 200_000, nil)})
	if resp, _ := upload(t, e.NewMember("mia"), "x.json", ok); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("member upload: %d", resp.StatusCode)
	}
	// A cancelled import stops, and can be uploaded again.
	_, b := upload(t, e.Admin, "x.json", ok)
	e.Admin.MustDo(http.MethodPost, "/imports/"+b.ID+"/cancel", nil, http.StatusOK, &b)
	if err := e.App.Svc.Imports.ProcessAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.Admin.MustDo(http.MethodGet, "/imports/"+b.ID, nil, http.StatusOK, &b)
	if b.Status != "cancelled" || b.RowsDone != 0 {
		t.Fatalf("cancelled %+v", b)
	}
	if resp, b := upload(t, e.Admin, "x.json", ok); resp.StatusCode != http.StatusCreated {
		t.Fatalf("re-upload after cancel: %d %s", resp.StatusCode, b.Error)
	}
}

func TestReconcileFillsGapsFromRecentlyPlayed(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	a, b := spotifytest.Track("A", "Song A", 200_000), spotifytest.Track("B", "Song B", 180_000)
	for p := int64(2000); p <= 197_000; p += 5000 {
		fake.Play(a, p, true)
		tick(e, 5*time.Second)
	}
	fake.SetPlayback(nil)
	tick(e, 5*time.Second)
	tick(e, 5*time.Second)
	live := listPlays(t, e, "")[0]

	// Spotify reports the live play, and one PlayHead never saw.
	missedEnd := live.StartedAt.Add(-10 * time.Minute)
	fake.Lock()
	fake.World().Recent = []spotify.PlayedItem{
		{Track: a, PlayedAt: live.EndedAt.Add(3 * time.Second), Context: &spotify.Context{Type: "playlist", URI: "spotify:playlist:pl1"}},
		{Track: b, PlayedAt: missedEnd, Context: &spotify.Context{Type: "album", URI: "spotify:album:alB"}},
	}
	fake.Unlock()
	for range 2 { // a second run changes nothing
		res, err := e.App.Svc.Reconciler.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		_ = res
	}
	plays := listPlays(t, e, "")
	if len(plays) != 2 {
		t.Fatalf("%d plays, want 2", len(plays))
	}
	if strings.Join(plays[0].Sources, ",") != "live,recent" || plays[0].ID != live.ID || plays[0].ListenedMS != live.ListenedMS {
		t.Fatalf("live play after reconcile %+v", plays[0])
	}
	got := plays[1]
	if got.Source != "recent" || got.Track.Name != "Song B" || !got.EndedAt.Equal(missedEnd) || got.ListenedMS != 180_000 ||
		got.Context == nil || got.Context.Type != "album" {
		t.Fatalf("backfilled play %+v", got)
	}
	var one struct {
		Uncertain bool `json:"uncertain"`
	}
	e.Admin.MustDo(http.MethodGet, "/plays/"+got.ID, nil, http.StatusOK, &one)
	if !one.Uncertain {
		t.Fatal("a backfilled play is an estimate and must say so")
	}
}

func TestEnrichmentCompletesImportedTracks(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) {
		c.Spotify.BackgroundEvery, c.Spotify.EnrichEvery = time.Second, time.Second
	}))
	connectSpotify(t, e, e.Admin)
	full := spotifytest.Track("X", "Old X (Remastered)", 201_000)
	fake.Handle("GET /tracks/X", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(full)
	})
	fake.Handle("GET /tracks/GONE", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"status":404,"message":"Resource not found"}}`))
	})
	data, _ := json.Marshal([]map[string]any{
		historyRow("2024-05-01T10:03:20Z", "X", "Old X", 200_000, nil),
		historyRow("2024-05-02T10:03:20Z", "X", "Old X", 200_000, nil),
		historyRow("2024-05-03T10:03:20Z", "GONE", "Removed", 100_000, nil),
	})
	upload(t, e.Admin, "Streaming_History_Audio_2024_0.json", data)
	if err := e.App.Svc.Imports.ProcessAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		e.Clock.Advance(5 * time.Second)
		if err := e.App.RunJob(context.Background(), "metadata.enrich"); err != nil {
			t.Fatal(err)
		}
	}
	plays := listPlays(t, e, "?q=remastered")
	if len(plays) != 2 || plays[0].Track.Album == nil || plays[0].Track.Album.ImageURL == "" || plays[0].Track.ArtistNames != "Artist of Old X (Remastered), Guest" {
		t.Fatalf("enriched plays %+v", plays)
	}
	var states string
	rows, _ := e.App.DB.R.Query(`SELECT spotify_uri || '=' || metadata_state FROM tracks ORDER BY spotify_uri`)
	defer rows.Close()
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		states += s + " "
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if states != "spotify:track:GONE=gone spotify:track:X=full " {
		t.Fatalf("track states: %s", states)
	}
	var stubs int
	_ = e.App.DB.R.QueryRow(`SELECT count(*) FROM artists WHERE spotify_uri = 'stub:artist:artist of old x'`).Scan(&stubs)
	if stubs != 0 {
		t.Fatal("the name-only artist row was not replaced")
	}
	n := fake.Calls("GET /tracks/GONE")
	e.Clock.Advance(5 * time.Second)
	_ = e.App.RunJob(context.Background(), "metadata.enrich")
	if fake.Calls("GET /tracks/GONE") != n {
		t.Fatal("a track Spotify no longer has was looked up again")
	}
}

// A play imported for a track first seen in the import is stored with length 0
// (the track is a name-only stub). It counts while the length is unknown; once
// the enrichment learns the length, the minimum listened share applies to it.
func TestEnrichmentAppliesMinListenedShareToImportedPlays(t *testing.T) {
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) {
		c.Spotify.BackgroundEvery, c.Spotify.EnrichEvery = time.Second, time.Second
	}))
	connectSpotify(t, e, e.Admin)
	fake.Handle("GET /tracks/X", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(spotifytest.Track("X", "Old X", 200_000))
	})
	data, _ := json.Marshal([]map[string]any{
		historyRow("2024-05-01T10:03:20Z", "X", "Old X", 10_000, nil),  // 5 % of the track: short
		historyRow("2024-05-02T10:03:20Z", "X", "Old X", 200_000, nil), // all of it
	})
	upload(t, e.Admin, "Streaming_History_Audio_2024_0.json", data)
	if err := e.App.Svc.Imports.ProcessAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	count := func(query string) int {
		var m struct {
			Items []struct {
				ListenedMS int64 `json:"listened_ms"`
				Short      bool  `json:"short"`
			} `json:"items"`
		}
		e.Admin.MustDo(http.MethodGet, "/plays"+query, nil, http.StatusOK, &m)
		return len(m.Items)
	}
	if n := count(""); n != 2 {
		t.Fatalf("before the length is known: %d plays shown, want 2 (nothing to take a share of)", n)
	}
	for range 3 {
		e.Clock.Advance(5 * time.Second)
		if err := e.App.RunJob(context.Background(), "metadata.enrich"); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(""); n != 1 {
		t.Fatalf("after enrichment: %d plays shown, want 1 (the short one hidden)", n)
	}
	if n := count("?include_all=true"); n != 2 {
		t.Fatalf("after enrichment with include_all: %d plays shown, want 2", n)
	}
	var s struct {
		Started int64 `json:"started"`
	}
	e.Admin.MustDo(http.MethodGet, "/stats/summary?period=all", nil, http.StatusOK, &s)
	if s.Started != 1 {
		t.Fatalf("statistics count %d plays, want 1", s.Started)
	}
}
