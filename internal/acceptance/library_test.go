package acceptance_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/app"
	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/config"
	"github.com/aurimasniekis/go-playhead/internal/pulsetest"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

// libraryEnv starts PlayHead with events on (published to a memory sink)
// against a fake account with liked songs and playlists, connected.
func libraryEnv(t *testing.T, opts ...apptest.Option) (*apptest.Env, *spotifytest.Fake, *memorySink) {
	t.Helper()
	sink := &memorySink{}
	opts = append([]apptest.Option{apptest.WithConfig(func(c *config.Config) {
		c.Events.Pulse.Enabled, c.Events.Pulse.URL, c.Events.Pulse.CredsFile = true, "tls://pulse.invalid:4222", "/nonexistent.creds"
	}), apptest.WithOptions(func(o *app.Options) { o.PulseSink = sink })}, opts...)
	e, fake := spotifyEnv(t, opts...)
	for _, id := range []string{"A", "B", "C", "D", "E", "X", "Y"} {
		fake.AddTracks(spotifytest.Track(id, "Song "+id, 200_000))
	}
	fake.Like("spotify:track:C", "spotify:track:B", "spotify:track:A") // A is the newest
	fake.AddPlaylist("pl1", "Mine", "", "spotify:track:A", "spotify:track:B", "spotify:track:A")
	fake.AddPlaylist("pl2", "Theirs", "Alice", "spotify:track:C")
	connectSpotify(t, e, e.Admin)
	sink.drain(t, e)
	return e, fake, sink
}

// syncLibrary runs one library check to its end, advancing the clock past
// the background lane's spacing before each step.
func syncLibrary(t *testing.T, e *apptest.Env) {
	t.Helper()
	lib := e.App.Svc.Library
	lib.Kick()
	for range 1000 {
		e.Clock.Advance(3 * time.Second)
		busy, err := lib.Step(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !busy {
			return
		}
	}
	t.Fatal("the library check did not finish")
}

func entries(ev sentEvent) map[string]float64 {
	out := map[string]float64{}
	for _, x := range ev.Data["items"].([]any) {
		m := x.(map[string]any)
		out[m["item"].(map[string]any)["uri"].(string)] = m["count"].(float64)
	}
	return out
}

func TestLibraryFirstCheckPublishesNothing(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("the first check published %s", types(evs))
	}
	var liked, items int
	_ = e.App.DB.R.QueryRow(`SELECT count(*) FROM library_saved_tracks`).Scan(&liked)
	_ = e.App.DB.R.QueryRow(`SELECT coalesce(sum(copies), 0) FROM library_playlist_items WHERE playlist_id = 'pl1'`).Scan(&items)
	if liked != 3 || items != 3 {
		t.Fatalf("baseline: %d liked, %d items in pl1", liked, items)
	}

	// Nothing changed: nothing published, and the playlists' items are not
	// read again (their snapshot ids did not move). Followed playlists are
	// not watched by default.
	reads := fake.Calls("GET /playlists/pl1/items")
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("a quiet check published %s", types(evs))
	}
	if n := fake.Calls("GET /playlists/pl1/items"); n != reads {
		t.Fatalf("pl1 items read %d more times with the same snapshot", n-reads)
	}
	if n := fake.Calls("GET /playlists/pl2/items"); n != 0 {
		t.Fatalf("a followed playlist's items were read %d times", n)
	}

	// Changes made while the account was connected anew are taken into a new
	// baseline silently.
	fake.Like("spotify:track:D")
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:E") })
	connectSpotify(t, e, e.Admin)
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("the check after reconnecting published %s", types(evs))
	}
}

func TestLibraryLikesThroughPlayHeadPublishOnce(t *testing.T) {
	e, _, sink := libraryEnv(t)
	syncLibrary(t, e)

	e.Admin.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	evs := sink.drain(t, e)
	if types(evs) != "library.track_saved.v1" {
		t.Fatalf("save: %s", types(evs))
	}
	d := evs[0].Data
	track := d["track"].(map[string]any)
	if evs[0].Subject != "evt.playhead.library.track_saved.x" || track["uri"] != "spotify:track:X" || track["name"] != "Song X" ||
		track["kind"] != "track" || track["album"].(map[string]any)["name"] != "Album of Song X" || len(track["artists"].([]any)) != 2 ||
		d["detected_by"] != "playhead" || d["added_at"] == nil || d["detected_at"] == nil {
		t.Fatalf("track_saved %+v", evs[0])
	}
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("the check published the save again: %s", types(evs))
	}

	e.Admin.MustDo(http.MethodPost, "/library/remove", map[string]any{"uris": []string{"spotify:track:X", "spotify:track:A"}},
		http.StatusNoContent, nil)
	evs = sink.drain(t, e)
	if types(evs) != "library.track_removed.v1 library.track_removed.v1" || evs[1].Data["track"].(map[string]any)["name"] != "Song A" ||
		evs[1].Data["detected_by"] != "playhead" || evs[1].Data["added_at"] != nil {
		t.Fatalf("remove: %s %+v", types(evs), evs)
	}
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("the check published the removal again: %s", types(evs))
	}
	// Removing what is not liked publishes nothing.
	e.Admin.MustDo(http.MethodPost, "/library/remove", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("removing an unliked track published %s", types(evs))
	}
}

func TestLibraryFindsLikesMadeElsewhere(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	e.App.Svc.Library.Opts.PageSize = 2 // several pages
	fake.Like("spotify:track:D", "spotify:track:E")
	syncLibrary(t, e)
	sink.drain(t, e)

	// Additions only: read from the top.
	fake.Like("spotify:track:X")
	syncLibrary(t, e)
	evs := sink.drain(t, e)
	if types(evs) != "library.track_saved.v1" || evs[0].Data["detected_by"] != "poll" || evs[0].Data["added_at"] == nil {
		t.Fatalf("added elsewhere: %s %+v", types(evs), evs)
	}
	contains := fake.Calls("GET /me/library/contains")

	// An addition and removals: the whole list is read, and each removal is
	// confirmed before it is published.
	fake.Unlike("spotify:track:B", "spotify:track:E")
	fake.Like("spotify:track:Y")
	syncLibrary(t, e)
	evs = sink.drain(t, e)
	if types(evs) != "library.track_saved.v1 library.track_removed.v1 library.track_removed.v1" {
		t.Fatalf("changed elsewhere: %s", types(evs))
	}
	if evs[0].Subject != "evt.playhead.library.track_saved.y" || evs[1].Subject != "evt.playhead.library.track_removed.b" ||
		evs[2].Subject != "evt.playhead.library.track_removed.e" || evs[1].Data["detected_by"] != "poll" {
		t.Fatalf("changed elsewhere: %+v", evs)
	}
	if fake.Calls("GET /me/library/contains") == contains {
		t.Fatal("removals were not confirmed")
	}
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("published twice: %s", types(evs))
	}

	// The list moves while it is read (a like elsewhere between two pages
	// pushes every track down one place): no track is reported removed that
	// was not, and the like is found.
	fake.Unlike("spotify:track:C")
	fired := false
	fake.After("GET /me/tracks", func() {
		if !fired {
			fired = true
			fake.Like("spotify:track:B")
		}
	})
	syncLibrary(t, e)
	fake.After("GET /me/tracks", nil)
	syncLibrary(t, e)
	evs = sink.drain(t, e)
	got := map[string]int{}
	for _, ev := range evs {
		got[ev.Subject]++
	}
	if len(evs) != 2 || got["evt.playhead.library.track_removed.c"] != 1 || got["evt.playhead.library.track_saved.b"] != 1 {
		t.Fatalf("moving list: %s %v", types(evs), got)
	}
}

func TestLibraryPlaylistEvents(t *testing.T) {
	e, fake, sink := libraryEnv(t)
	syncLibrary(t, e)

	// Through PlayHead: two copies of X, published at once with count 2.
	e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items", map[string]any{"uris": []string{"spotify:track:X", "spotify:track:X"}},
		http.StatusNoContent, nil)
	evs := sink.drain(t, e)
	if types(evs) != "playlist.items_added.v1" {
		t.Fatalf("add: %s", types(evs))
	}
	d := evs[0].Data
	if evs[0].Subject != "evt.playhead.playlist.items_added.pl1" || d["detected_by"] != "playhead" || d["total"].(float64) != 5 ||
		d["playlist"].(map[string]any)["name"] != "Mine" || entries(evs[0])["spotify:track:X"] != 2 {
		t.Fatalf("items_added %+v", d)
	}
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("the check published the add again: %s", types(evs))
	}

	// Removing through PlayHead removes every copy.
	e.Admin.MustDo(http.MethodPost, "/playlists/pl1/items/remove", map[string]any{"uris": []string{"spotify:track:A"}}, http.StatusNoContent, nil)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.items_removed.v1" || entries(evs[0])["spotify:track:A"] != 2 || evs[0].Data["total"].(float64) != 3 {
		t.Fatalf("remove: %s %+v", types(evs), evs)
	}
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("the check published the removal again: %s", types(evs))
	}

	// Elsewhere: one copy of X goes, Y comes, B moves. Found by polling.
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string {
		return []string{"spotify:track:Y", "spotify:track:X", "spotify:track:B"}
	})
	syncLibrary(t, e)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.items_added.v1 playlist.items_removed.v1" {
		t.Fatalf("elsewhere: %s", types(evs))
	}
	if a, r := entries(evs[0]), entries(evs[1]); len(a) != 1 || a["spotify:track:Y"] != 1 || len(r) != 1 || r["spotify:track:X"] != 1 ||
		evs[0].Data["detected_by"] != "poll" || evs[1].Data["total"].(float64) != 3 {
		t.Fatalf("elsewhere: %+v", evs)
	}
	// Only moving items is no change.
	fake.EditPlaylist("pl1", func(_ *spotify.Playlist, u []string) []string { return []string{u[2], u[1], u[0]} })
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("a reorder published %s", types(evs))
	}

	// Details: renamed through PlayHead at once, described elsewhere by polling.
	e.Admin.MustDo(http.MethodPatch, "/playlists/pl1", map[string]any{"name": "Mine, renamed"}, http.StatusOK, nil)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.updated.v1" {
		t.Fatalf("rename: %s", types(evs))
	}
	if d := evs[0].Data; d["detected_by"] != "playhead" || d["previous"].(map[string]any)["name"] != "Mine" ||
		d["playlist"].(map[string]any)["name"] != "Mine, renamed" || len(d["changed"].([]any)) != 1 || d["changed"].([]any)[0] != "name" {
		t.Fatalf("rename %+v", d)
	}
	fake.EditPlaylist("pl1", func(p *spotify.Playlist, u []string) []string {
		p.Description = "Road songs"
		p.Collaborative = true
		return u
	})
	syncLibrary(t, e)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.updated.v1" || strings.Join([]string{evs[0].Data["changed"].([]any)[0].(string), evs[0].Data["changed"].([]any)[1].(string)}, ",") != "description,collaborative" ||
		evs[0].Data["detected_by"] != "poll" {
		t.Fatalf("updated elsewhere: %s %+v", types(evs), evs)
	}

	// Created through PlayHead: published once; its items are not.
	var created struct {
		ID string `json:"id"`
	}
	e.Admin.MustDo(http.MethodPost, "/playlists", map[string]any{"name": "Fresh", "uris": []string{"spotify:track:C"}}, http.StatusCreated, &created)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.created.v1" || evs[0].Data["playlist"].(map[string]any)["owned"] != true ||
		evs[0].Data["playlist"].(map[string]any)["total"].(float64) != 1 || evs[0].Subject != "evt.playhead.playlist.created."+strings.ToLower(created.ID) {
		t.Fatalf("create: %s %+v", types(evs), evs)
	}
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("the check published the new playlist again: %s", types(evs))
	}

	// Followed and deleted elsewhere. A followed playlist's items are not watched.
	fake.AddPlaylist("pl3", "Shared with me", "Bob", "spotify:track:D")
	fake.DeletePlaylist("pl2")
	syncLibrary(t, e)
	evs = sink.drain(t, e)
	if types(evs) != "playlist.created.v1 playlist.deleted.v1" {
		t.Fatalf("followed and deleted: %s", types(evs))
	}
	if p := evs[0].Data["playlist"].(map[string]any); p["owned"] != false || p["owner_name"] != "Bob" || evs[0].Data["detected_by"] != "poll" {
		t.Fatalf("followed %+v", evs[0].Data)
	}
	if p := evs[1].Data["playlist"].(map[string]any); p["id"] != "pl2" || p["name"] != "Theirs" {
		t.Fatalf("deleted %+v", evs[1].Data)
	}
	fake.EditPlaylist("pl3", func(_ *spotify.Playlist, u []string) []string { return append(u, "spotify:track:E") })
	syncLibrary(t, e)
	if evs := sink.drain(t, e); len(evs) != 0 {
		t.Fatalf("a followed playlist's change published %s", types(evs))
	}
}

func TestLibraryChecksAreOffWithoutEvents(t *testing.T) {
	for name, opt := range map[string]apptest.Option{
		"pulse off":   apptest.WithConfig(func(c *config.Config) {}),
		"library off": apptest.WithConfig(func(c *config.Config) { c.Library.Enabled = false; c.Events.Pulse.Enabled = true }),
	} {
		t.Run(name, func(t *testing.T) {
			e, fake := spotifyEnv(t, opt, apptest.WithOptions(func(o *app.Options) { o.PulseSink = &memorySink{} }),
				apptest.WithConfig(func(c *config.Config) {
					c.Events.Pulse.URL, c.Events.Pulse.CredsFile = "tls://pulse.invalid:4222", "/x.creds"
				}))
			connectSpotify(t, e, e.Admin)
			if busy, err := e.App.Svc.Library.Step(context.Background()); busy || err != nil {
				t.Fatalf("step: %v %v", busy, err)
			}
			if n := fake.Calls("GET /me/tracks"); n != 0 {
				t.Fatalf("%d liked songs reads", n)
			}
		})
	}
}

// TestLibraryEventsReachPulse publishes through the real Pulse client to an
// embedded server shaped like Pulse and checks what a consumer receives.
func TestLibraryEventsReachPulse(t *testing.T) {
	ps := pulsetest.Start(t)
	creds := ps.CredsFile("playhead", pulsetest.Grants{Publish: []string{"evt.playhead.>"}})
	e, _ := spotifyEnv(t, apptest.WithConfig(func(c *config.Config) {
		c.Events.Pulse.Enabled, c.Events.Pulse.URL, c.Events.Pulse.CredsFile = true, ps.URL, creds
	}))
	connectSpotify(t, e, e.Admin)
	syncLibrary(t, e)
	e.Admin.MustDo(http.MethodPost, "/library/save", map[string]any{"uris": []string{"spotify:track:X"}}, http.StatusNoContent, nil)
	if n, err := e.App.Publisher.Drain(context.Background()); err != nil || n != 1 {
		var rows, attempts int
		var last string
		_ = e.App.DB.R.QueryRow(`SELECT count(*), max(attempts), coalesce(max(last_error), '') FROM event_outbox`).Scan(&rows, &attempts, &last)
		t.Fatalf("drain: %d %v (outbox %d rows, %d attempts, %q)", n, err, rows, attempts, last)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := ps.JS().Stream(ctx, pulsetest.Stream)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := stream.GetLastMsgForSubject(ctx, "evt.playhead.library.track_saved.x")
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("ce-type") != "playhead.library.track_saved.v1" || msg.Header.Get("Nats-Msg-Id") == "" ||
		!strings.Contains(string(msg.Data), `"uri":"spotify:track:X"`) || !strings.Contains(string(msg.Data), `"detected_by":"playhead"`) {
		t.Fatalf("message %v %s", msg.Header, msg.Data)
	}
	if strings.Contains(string(msg.Data), spotifytest.ClientSecret) {
		t.Fatal("a secret in the payload")
	}
}
