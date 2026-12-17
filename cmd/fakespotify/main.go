// Command fakespotify serves a stand-in for Spotify's accounts service and
// Web API, for running PlayHead by hand without a Spotify account. It is the
// fake the tests use, with a clock: the current track advances in real time
// and the next one starts when it ends.
//
//	go run ./cmd/fakespotify -listen 127.0.0.1:9099
//
// Then start PlayHead with
//
//	PLAYHEAD_SPOTIFY_CLIENT_ID=fake-client-id
//	PLAYHEAD_SPOTIFY_CLIENT_SECRET=fake-client-secret
//	PLAYHEAD_SPOTIFY_ACCOUNTS_BASE_URL=http://127.0.0.1:9099
//	PLAYHEAD_SPOTIFY_API_BASE_URL=http://127.0.0.1:9099/v1
//
// and connect under Settings → Spotify; the fake approves at once. It keeps
// everything in memory and has no artwork: image addresses point nowhere.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
	"github.com/aurimasniekis/go-playhead/internal/spotifytest"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:9099", "address to listen on")
	free := flag.Bool("free", false, "act as a free account: control commands answer PREMIUM_REQUIRED")
	library := flag.Int("library", 0, "also like this many extra tracks by a few artists and fill the account with playlists, to try long lists")
	dropQueue := flag.Bool("drop-queue", false, "accept queue adds without queueing anything, as Spotify does for an idle or sleeping device")
	remixes := flag.Bool("market-remixes", false, "add a remix that cannot play in the account's market and one Spotify relinks to another version")
	queueLag := flag.Int("queue-lag", 0, "show queued items only after this many reads of the queue, as Spotify shows them late")
	keepQueue := flag.Bool("keep-queue-on-play", false, "keep the queue when playback is restarted with a track, as a client does that keeps the user's queue (clear_queue then fails)")
	flag.Parse()

	f := spotifytest.New()
	var tracks []*spotify.Item
	for i, t := range []struct {
		name string
		dur  time.Duration
	}{
		{"Harbour Lights", 3*time.Minute + 12*time.Second}, {"Slow Tide", 4*time.Minute + 5*time.Second},
		{"Paper Kites", 2*time.Minute + 48*time.Second}, {"Night Bus Home", 3 * time.Minute}, {"Short One", 45 * time.Second},
		{"Glass Garden", 5*time.Minute + 30*time.Second}, {"Second Wind", 3*time.Minute + 33*time.Second},
		{"Low Sun", 2*time.Minute + 20*time.Second},
	} {
		tracks = append(tracks, spotifytest.Track(fmt.Sprintf("T%02d", i+1), t.name, t.dur.Milliseconds()))
	}
	f.AddTracks(tracks...)
	if *remixes {
		addMarketTracks(f)
	}
	f.SetDevices(spotifytest.DefaultDevice, spotify.Device{ID: "device-2", Name: "Phone", Type: "Smartphone", SupportsVolume: true})
	f.Lock()
	f.World().Free = *free
	f.World().DropQueueAdds = *dropQueue
	f.World().QueueLag = *queueLag
	f.World().KeepQueueOnPlay = *keepQueue
	for _, i := range []int{1, 3, 5, 7} { // a few liked songs, newest first
		f.World().Saved = append(f.World().Saved, tracks[i].URI)
	}
	f.Unlock()
	if *library > 0 {
		seedLibrary(f, *library)
	}
	f.Play(tracks[0], 0, true)

	go func() {
		const step = 500 * time.Millisecond
		for range time.Tick(step) {
			f.Advance(step)
		}
	}()

	log.Printf("fake Spotify on http://%s (client id %s, client secret %s)", *listen, spotifytest.ClientID, spotifytest.ClientSecret)
	srv := &http.Server{Addr: *listen, Handler: f, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

// seedLibrary likes n extra tracks (newest first) by five artists with three albums each, and adds playlists: a
// long one, a few named ones and 55 "Daily Mix" lists from another owner, so that every list spans several pages.
func seedLibrary(f *spotifytest.Fake, n int) {
	artists := []string{"Aurora Lane", "Blue Harbor", "Cedar Choir", "Delta Fox", "Ember Hall"}
	first := []string{"Amber", "Brisk", "Calm", "Distant", "Electric", "Faded", "Golden", "Hollow", "Ivory", "Jade"}
	second := []string{"Anthem", "Bridge", "Canyon", "Dawn", "Echo", "Field", "Garden", "Harbour", "Island", "Journey", "Kite", "Lantern"}
	items := make([]*spotify.Item, n)
	uris := make([]string, n)
	for i := range items {
		artist := artists[i%len(artists)]
		it := spotifytest.Track(fmt.Sprintf("L%03d", i+1), fmt.Sprintf("%s %s", first[i%len(first)], second[(i/len(first))%len(second)]), int64(150_000+(i%40)*3_000))
		ref := spotify.Artist{ID: fmt.Sprintf("lar%d", i%len(artists)), URI: fmt.Sprintf("spotify:artist:lar%d", i%len(artists)), Name: artist}
		it.Artists = []spotify.Artist{ref}
		it.Album.Artists = []spotify.Artist{ref}
		it.Album.ID = fmt.Sprintf("lal%d-%d", i%len(artists), (i/len(artists))%3)
		it.Album.URI = "spotify:album:" + it.Album.ID
		it.Album.Name = fmt.Sprintf("%s, Volume %d", artist, (i/len(artists))%3+1)
		items[i], uris[i] = it, it.URI
	}
	f.AddTracks(items...)
	var evening []string
	for i, u := range uris {
		if i%len(artists) == 2 {
			evening = append(evening, u)
		}
	}
	f.Lock()
	f.World().Saved = append([]string(nil), uris...)
	f.Unlock()
	f.AddPlaylist("big", "Big Mix", "", uris...)
	f.AddPlaylist("morning", "Morning Run", "", uris[:min(12, n)]...)
	f.AddPlaylist("evening", "Evening Wind Down", "", evening...)
	for i := 1; i <= 55; i++ {
		f.AddPlaylist(fmt.Sprintf("dm%02d", i), fmt.Sprintf("Daily Mix %02d", i), "Spotify", uris[i%n])
	}
	f.AddPlaylist("roadtrip", "Road Trip 2024", "Alice", uris[:min(5, n)]...)
}

// addMarketTracks adds two remixes for trying queue adds across markets:
// "Harbour Lights (Night Remix)" cannot be played in the account's market
// (Spotify accepts queueing it and drops it), and "Slow Tide (Club Remix)" is
// relinked to another version, as Spotify does for a track licensed per market.
func addMarketTracks(f *spotifytest.Fake) {
	locked := spotifytest.Track("X01", "Harbour Lights (Night Remix)", 4*60_000)
	no := false
	locked.IsPlayable = &no
	relinked := spotifytest.Track("X03", "Slow Tide (Club Remix)", 5*60_000)
	relinked.LinkedFrom = &spotify.Ref{ID: "X02", URI: "spotify:track:X02"}
	f.AddTracks(locked, relinked)
	f.Handle("GET /tracks/X01", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"X01","uri":"spotify:track:X01","type":"track","name":"Harbour Lights (Night Remix)","is_playable":false,"restrictions":{"reason":"market"}}`))
	})
}
