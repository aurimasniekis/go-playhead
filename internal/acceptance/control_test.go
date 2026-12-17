package acceptance_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// controlEnv is a connected instance with three tracks and one active device.
func controlEnv(t *testing.T) (*apptest.Env, *spotifytest.Fake) {
	t.Helper()
	e, fake := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) { c.Tracker.Enabled = true }))
	connectSpotify(t, e, e.Admin)
	fake.AddTracks(spotifytest.Track("A", "Song A", 200_000), spotifytest.Track("B", "Song B", 180_000), spotifytest.Track("C", "Other C", 90_000))
	fake.SetDevices(spotifytest.DefaultDevice, spotify.Device{ID: "device-2", Name: "Phone", Type: "Smartphone"})
	return e, fake
}

func TestControlPlaybackOverHTTP(t *testing.T) {
	e, fake := controlEnv(t)
	c := e.Admin

	var devices struct {
		Items []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Active bool   `json:"active"`
		} `json:"items"`
	}
	c.MustDo(http.MethodGet, "/playback/devices", nil, http.StatusOK, &devices)
	if len(devices.Items) != 2 || devices.Items[0].ID != "device-1" || !devices.Items[0].Active {
		t.Fatalf("devices %+v", devices)
	}

	// Play two tracks (one given as a link), then look.
	c.MustDo(http.MethodPost, "/playback/play", map[string]any{"uris": []string{"spotify:track:A", "https://open.spotify.com/track/B?si=x"}}, http.StatusNoContent, nil)
	var now nowJSON
	c.MustDo(http.MethodPost, "/playback/poll", nil, http.StatusOK, &now)
	if now.Status != "playing" || now.Track == nil || now.Track.Name != "Song A" {
		t.Fatalf("now %+v", now)
	}
	var queue struct {
		Current *struct {
			URI string `json:"uri"`
		} `json:"current"`
		Next []struct {
			URI         string `json:"uri"`
			ArtistNames string `json:"artist_names"`
		} `json:"next"`
	}
	c.MustDo(http.MethodGet, "/playback/queue", nil, http.StatusOK, &queue)
	if queue.Current == nil || queue.Current.URI != "spotify:track:A" || len(queue.Next) != 1 || queue.Next[0].URI != "spotify:track:B" {
		t.Fatalf("queue %+v", queue)
	}

	c.MustDo(http.MethodPost, "/playback/queue", map[string]any{"uris": []string{"spotify:track:C"}}, http.StatusOK, nil)
	c.MustDo(http.MethodPost, "/playback/seek", map[string]any{"position_ms": 30000}, http.StatusNoContent, nil)
	c.MustDo(http.MethodPost, "/playback/options", map[string]any{"volume_percent": 25, "shuffle": true, "repeat": "context"}, http.StatusNoContent, nil)
	c.MustDo(http.MethodPost, "/playback/pause", map[string]any{}, http.StatusNoContent, nil)
	e.Clock.Advance(time.Second)
	c.MustDo(http.MethodPost, "/playback/poll", nil, http.StatusOK, &now)
	if now.Status != "paused" || now.ProgressMS != 30000 || now.Device == nil || *now.Device.VolumePercent != 25 {
		t.Fatalf("after commands %+v", now)
	}
	c.MustDo(http.MethodPost, "/playback/play", map[string]any{}, http.StatusNoContent, nil)
	c.MustDo(http.MethodPost, "/playback/skip", map[string]any{}, http.StatusNoContent, nil)
	e.Clock.Advance(time.Second)
	c.MustDo(http.MethodPost, "/playback/poll", nil, http.StatusOK, &now)
	if now.Track.Name != "Other C" { // what the user queued plays before the rest of the uris
		t.Fatalf("after skip %+v", now.Track)
	}
	c.MustDo(http.MethodPost, "/playback/transfer", map[string]any{"device_id": "device-2", "play": true}, http.StatusNoContent, nil)
	c.MustDo(http.MethodPost, "/playback/play", map[string]any{"context_uri": "spotify:album:alA", "offset_uri": "spotify:track:A"}, http.StatusNoContent, nil)

	got := strings.Join(fake.Commands(), "\n")
	for _, want := range []string{
		`PUT /me/player/play {"uris":["spotify:track:A","spotify:track:B"]}`,
		"POST /me/player/queue?uri=spotify%3Atrack%3AC",
		"PUT /me/player/seek?position_ms=30000",
		"PUT /me/player/volume?volume_percent=25",
		"PUT /me/player/shuffle?state=true",
		"PUT /me/player/repeat?state=context",
		"PUT /me/player/pause\n",
		"POST /me/player/next",
		`PUT /me/player {"device_ids":["device-2"],"play":true}`,
		`PUT /me/player/play {"context_uri":"spotify:album:alA","offset":{"uri":"spotify:track:A"}}`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("Spotify did not receive %q; got:\n%s", want, got)
		}
	}

	// Validation happens before Spotify is called.
	n := len(fake.Commands())
	for name, body := range map[string]map[string]any{
		"both":        {"uris": []string{"spotify:track:A"}, "context_uri": "spotify:album:x"},
		"not a track": {"uris": []string{"spotify:album:x"}},
		"junk":        {"uris": []string{"javascript:alert(1)"}},
		"offset":      {"offset_uri": "spotify:track:A"},
	} {
		if r := c.Do(http.MethodPost, "/playback/play", body); r.Status != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status %d %s", name, r.Status, r.Body)
		}
	}
	if r := c.Do(http.MethodPost, "/playback/options", map[string]any{"volume_percent": 140}); r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("volume 140: %d", r.Status)
	}
	if len(fake.Commands()) != n {
		t.Fatal("an invalid request reached Spotify")
	}
}

func TestControlErrorsHaveStableCodes(t *testing.T) {
	e, fake := controlEnv(t)
	c := e.Admin
	fake.SetDevices(spotify.Device{ID: "device-2", Name: "Phone", Type: "Smartphone"}) // none active
	if r := c.Do(http.MethodPost, "/playback/play", map[string]any{"uris": []string{"spotify:track:A"}}); r.Status != http.StatusConflict || r.Code != "no_active_device" {
		t.Fatalf("no device: %d %s", r.Status, r.Code)
	}
	c.MustDo(http.MethodPost, "/playback/play", map[string]any{"uris": []string{"spotify:track:A"}, "device_id": "device-2"}, http.StatusNoContent, nil)
	if r := c.Do(http.MethodPost, "/playback/options", map[string]any{"volume_percent": 10}); r.Status != http.StatusConflict || r.Code != "device_restricted" {
		t.Fatalf("volume on a device without volume: %d %s", r.Status, r.Code)
	}
	fake.Lock()
	fake.World().Free = true
	fake.Unlock()
	if r := c.Do(http.MethodPost, "/playback/pause", map[string]any{}); r.Status != http.StatusForbidden || r.Code != "premium_required" {
		t.Fatalf("free account: %d %s", r.Status, r.Code)
	}
	fake.FailNext("GET /me/player/devices", spotifytest.Failure{Status: 429, RetryAfter: 7})
	if r := c.Do(http.MethodGet, "/playback/devices", nil); r.Status != http.StatusTooManyRequests || r.Code != "spotify_rate_limited" {
		t.Fatalf("rate limited: %d %s", r.Status, r.Code)
	}

	// A member can look but not control.
	member := e.NewMember("mia")
	if r := member.Do(http.MethodPost, "/playback/pause", map[string]any{}); r.Status != http.StatusForbidden || r.Code != "forbidden" {
		t.Fatalf("member control: %d %s", r.Status, r.Code)
	}
	if r := member.Do(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:A"}}); r.Status != http.StatusForbidden {
		t.Fatalf("member save: %d", r.Status)
	}
	e.Clock.Advance(10 * time.Second)
	member.MustDo(http.MethodGet, "/playback/queue", nil, http.StatusOK, nil)
}

func TestSearchLibraryAndPlaylists(t *testing.T) {
	e, fake := controlEnv(t)
	c := e.Admin
	var found struct {
		Tracks []struct {
			URI         string `json:"uri"`
			Name        string `json:"name"`
			ArtistNames string `json:"artist_names"`
			ImageURL    string `json:"image_url"`
		} `json:"tracks"`
		Playlists []struct {
			ID string `json:"id"`
		} `json:"playlists"`
		Artists []any `json:"artists"`
	}
	c.MustDo(http.MethodGet, "/search?q=song&types=track,playlist,artist", nil, http.StatusOK, &found)
	if len(found.Tracks) != 2 || found.Tracks[0].URI != "spotify:track:A" || found.Tracks[0].ArtistNames != "Artist of Song A, Guest" ||
		found.Tracks[0].ImageURL == "" || found.Playlists == nil || found.Artists == nil {
		t.Fatalf("search %+v", found)
	}
	if r := c.Do(http.MethodGet, "/search?q=x&types=banana", nil); r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("bad type: %d", r.Status)
	}
	if r := c.Do(http.MethodGet, "/search?q=x&limit=50", nil); r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("limit over Spotify's maximum: %d", r.Status)
	}

	// Library.
	c.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:A", "spotify:track:B"}}, http.StatusNoContent, nil)
	var saved struct {
		Items []struct {
			URI   string `json:"uri"`
			Saved bool   `json:"saved"`
		} `json:"items"`
	}
	c.MustDo(http.MethodGet, "/library/contains?uris=spotify:track:A,spotify:track:C", nil, http.StatusOK, &saved)
	if len(saved.Items) != 2 || !saved.Items[0].Saved || saved.Items[1].Saved {
		t.Fatalf("contains %+v", saved)
	}
	c.MustDo(http.MethodPost, "/library/remove", map[string]any{"uris": []string{"spotify:track:A"}}, http.StatusNoContent, nil)
	var list struct {
		Items []struct {
			URI     string `json:"uri"`
			AddedAt string `json:"added_at"`
		} `json:"items"`
		Total      int  `json:"total"`
		NextOffset *int `json:"next_offset"`
	}
	c.MustDo(http.MethodGet, "/library/tracks", nil, http.StatusOK, &list)
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].URI != "spotify:track:B" || list.Items[0].AddedAt == "" || list.NextOffset != nil {
		t.Fatalf("saved tracks %+v", list)
	}

	// Playlists.
	var pl struct {
		ID    string `json:"id"`
		URI   string `json:"uri"`
		Name  string `json:"name"`
		Total *int   `json:"total"`
		Owner string `json:"owner"`
	}
	c.MustDo(http.MethodPost, "/playlists", map[string]any{"name": "Road trip", "description": "For the car", "uris": []string{"spotify:track:A", "spotify:track:B"}},
		http.StatusCreated, &pl)
	if pl.ID == "" || pl.Name != "Road trip" || pl.Total == nil || *pl.Total != 2 || pl.Owner != "Fake Listener" {
		t.Fatalf("created %+v", pl)
	}
	c.MustDo(http.MethodPost, "/playlists/"+pl.ID+"/items", map[string]any{"uris": []string{"spotify:track:C"}, "position": 0}, http.StatusNoContent, nil)
	c.MustDo(http.MethodPost, "/playlists/"+pl.URI+"/items/remove", map[string]any{"uris": []string{"spotify:track:A"}}, http.StatusNoContent, nil)
	c.MustDo(http.MethodGet, "/playlists/"+pl.ID+"/items?limit=1", nil, http.StatusOK, &list)
	if list.Total != 2 || len(list.Items) != 1 || list.Items[0].URI != "spotify:track:C" || list.NextOffset == nil || *list.NextOffset != 1 {
		t.Fatalf("items %+v", list)
	}
	c.MustDo(http.MethodPatch, "/playlists/"+pl.ID, map[string]any{"name": "Road trip 2"}, http.StatusOK, &pl)
	if pl.Name != "Road trip 2" {
		t.Fatalf("renamed %+v", pl)
	}
	var lists struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	c.MustDo(http.MethodGet, "/playlists", nil, http.StatusOK, &lists)
	if len(lists.Items) != 1 || lists.Items[0].Name != "Road trip 2" {
		t.Fatalf("lists %+v", lists)
	}
	if r := c.Do(http.MethodGet, "/playlists/nope", nil); r.Status != http.StatusNotFound {
		t.Fatalf("missing playlist: %d", r.Status)
	}
	if r := c.Do(http.MethodGet, "/playlists/has%20space", nil); r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("bad playlist id: %d", r.Status)
	}
	_ = fake

	// Lasting changes are in the audit log.
	actions := strings.Join(e.AuditActions(), ",")
	for _, a := range []string{"library.save", "library.remove", "playlist.create", "playlist.add_items", "playlist.remove_items", "playlist.update"} {
		if !strings.Contains(actions, a) {
			t.Fatalf("audit lacks %s: %s", a, actions)
		}
	}
}

func TestAgentSearchesQueuesAndReadsPlayback(t *testing.T) {
	e, _ := controlEnv(t)
	tok := e.CreateToken("agent", false, auth.PermPlaybackRead, auth.PermPlaybackControl, auth.PermLibraryRead, auth.PermHistoryRead)
	cs := mcpSession(t, e, tok)

	var found struct {
		Tracks []struct {
			URI string `json:"uri"`
		} `json:"tracks"`
	}
	callTool(t, cs, "search", map[string]any{"q": "song b"}, &found)
	if len(found.Tracks) != 1 || found.Tracks[0].URI != "spotify:track:B" {
		t.Fatalf("search %+v", found)
	}
	callTool(t, cs, "play", map[string]any{"body": map[string]any{"uris": []string{"spotify:track:A"}}}, nil)
	callTool(t, cs, "add_to_queue", map[string]any{"body": map[string]any{"uris": []string{found.Tracks[0].URI}}}, nil)
	var now nowJSON
	callTool(t, cs, "poll_playback", nil, &now)
	if now.Status != "playing" || now.Track == nil || now.Track.Name != "Song A" {
		t.Fatalf("now %+v", now)
	}
	callTool(t, cs, "get_playback", nil, &now)
	var plays struct {
		Items []playJSON `json:"items"`
	}
	callTool(t, cs, "list_plays", map[string]any{"limit": 5}, &plays)
	if len(plays.Items) != 1 || !plays.Items[0].Open {
		t.Fatalf("plays %+v", plays)
	}

	// The token has no library.write: the tool is refused, with the reason.
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "save_to_library", Arguments: map[string]any{"body": map[string]any{"uris": []string{"spotify:track:A"}}}})
	if err == nil && !res.IsError {
		t.Fatal("a token without library.write saved a track")
	}
	// A read-only token sees the write tools refused too.
	ro := mcpSession(t, e, e.CreateToken("reader", false, auth.PermPlaybackRead))
	res, err = ro.CallTool(context.Background(), &sdk.CallToolParams{Name: "pause", Arguments: map[string]any{}})
	if err == nil && !res.IsError {
		t.Fatal("a read-only token paused playback")
	}
	if err == nil && !strings.Contains(toolText(res), "playback.control") {
		t.Fatalf("the refusal does not name the missing permission: %s", toolText(res))
	}
}
