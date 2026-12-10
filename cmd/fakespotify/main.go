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
	f.SetDevices(spotifytest.DefaultDevice, spotify.Device{ID: "device-2", Name: "Phone", Type: "Smartphone", SupportsVolume: true})
	f.Lock()
	f.World().Free = *free
	for _, i := range []int{1, 3, 5, 7} { // a few liked songs, newest first
		f.World().Saved = append(f.World().Saved, tracks[i].URI)
	}
	f.Unlock()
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
