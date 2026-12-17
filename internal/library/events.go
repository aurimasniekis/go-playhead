package library

import (
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/events"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// How a change was found.
const (
	// ByPlayHead: the change was made through PlayHead and published at once.
	ByPlayHead = "playhead"
	// ByPoll: the library check found it (a change made in another Spotify
	// app, or one made through PlayHead that could not be confirmed at once).
	ByPoll = "poll"
)

// Ref names an artist, album or show.
type Ref struct {
	URI  string `json:"uri" doc:"Spotify URI."`
	Name string `json:"name"`
}

// Item is a track or episode in a library event, as Spotify described it
// when PlayHead last saw it.
type Item struct {
	URI        string `json:"uri" doc:"Spotify URI."`
	Kind       string `json:"kind" enum:"track,episode,local"`
	Name       string `json:"name"`
	Artists    []Ref  `json:"artists" doc:"The artists; empty for an episode."`
	Album      *Ref   `json:"album,omitempty" doc:"The album, or the show of an episode."`
	DurationMS int64  `json:"duration_ms"`
}

// TrackSaved is the payload of playhead.library.track_saved.v1.
type TrackSaved struct {
	Track      Item       `json:"track"`
	AddedAt    *time.Time `json:"added_at,omitempty" doc:"When Spotify says the track was saved (Spotify's added_at)."`
	DetectedAt time.Time  `json:"detected_at" doc:"When PlayHead made or found the change: up to library.interval (and the time a check takes) after it happened when it was found by polling."`
	DetectedBy string     `json:"detected_by" enum:"playhead,poll" doc:"playhead: made through PlayHead and published at once; poll: found by the library check."`
}

// TrackRemoved is the payload of playhead.library.track_removed.v1.
type TrackRemoved struct {
	Track      Item      `json:"track" doc:"The track as PlayHead last saw it in the library."`
	DetectedAt time.Time `json:"detected_at" doc:"When PlayHead made or found the change. Spotify keeps no time for a removal, so this is the only time there is."`
	DetectedBy string    `json:"detected_by" enum:"playhead,poll" doc:"playhead: made through PlayHead and published at once; poll: found by the library check."`
}

// Playlist describes a playlist in an event.
type Playlist struct {
	ID            string `json:"id" doc:"Spotify's playlist id."`
	URI           string `json:"uri" doc:"Spotify URI."`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	OwnerID       string `json:"owner_id" doc:"Spotify user id of the owner."`
	OwnerName     string `json:"owner_name,omitempty"`
	Owned         bool   `json:"owned" doc:"The connected account owns the playlist."`
	Public        *bool  `json:"public,omitempty" doc:"Absent when Spotify does not say."`
	Collaborative bool   `json:"collaborative"`
	Total         int    `json:"total" doc:"Number of items, as Spotify listed it (-1 when it did not say)."`
}

// PlaylistChanged is the payload of the playlist created and deleted events.
type PlaylistChanged struct {
	Playlist   Playlist  `json:"playlist" doc:"For deleted, the playlist as PlayHead last saw it."`
	DetectedAt time.Time `json:"detected_at" doc:"When PlayHead made or found the change. Spotify gives no time for these changes."`
	DetectedBy string    `json:"detected_by" enum:"playhead,poll"`
}

// PlaylistFields are the details of a playlist that playlist.updated reports.
type PlaylistFields struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	Public        *bool  `json:"public,omitempty"`
	Collaborative bool   `json:"collaborative"`
}

// PlaylistUpdated is the payload of playhead.playlist.updated.v1.
type PlaylistUpdated struct {
	Playlist   Playlist       `json:"playlist" doc:"The playlist after the change."`
	Changed    []string       `json:"changed" doc:"The fields that changed: name, description, public, collaborative."`
	Previous   PlaylistFields `json:"previous" doc:"The details before the change; the new ones are in playlist."`
	DetectedAt time.Time      `json:"detected_at"`
	DetectedBy string         `json:"detected_by" enum:"playhead,poll"`
}

// PlaylistRef names a playlist.
type PlaylistRef struct {
	ID   string `json:"id" doc:"Spotify's playlist id."`
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// Entry is one track or episode added to or removed from a playlist.
type Entry struct {
	Item    Item       `json:"item"`
	Count   int        `json:"count" doc:"How many copies were added or removed: a playlist can hold the same item more than once, and each copy counts."`
	AddedAt *time.Time `json:"added_at,omitempty" doc:"Added only: when Spotify says the newest copy was added."`
}

// PlaylistItemsChanged is the payload of the playlist items_added and
// items_removed events.
type PlaylistItemsChanged struct {
	Playlist   PlaylistRef `json:"playlist"`
	Items      []Entry     `json:"items"`
	Total      int         `json:"total" doc:"Items in the playlist after the change, as PlayHead counted them."`
	DetectedAt time.Time   `json:"detected_at" doc:"When PlayHead made or found the change. A removal has no time at Spotify."`
	DetectedBy string      `json:"detected_by" enum:"playhead,poll"`
}

// Event kinds.
var (
	KindTrackSaved = events.Register(events.Kind{Entity: "library", Action: "track_saved", Version: 1, Example: TrackSaved{},
		Trigger: "a track is added to the liked songs: through PlayHead (at once) or in another Spotify app (found by the library " +
			"check). The key is the Spotify track id in lowercase. Not sent for what was already liked when PlayHead first looked."})
	KindTrackRemoved = events.Register(events.Kind{Entity: "library", Action: "track_removed", Version: 1, Example: TrackRemoved{},
		Trigger: "a track is removed from the liked songs. The key is the Spotify track id in lowercase."})
	KindPlaylistCreated = events.Register(events.Kind{Entity: "playlist", Action: "created", Version: 1, Example: PlaylistChanged{},
		Trigger: "a playlist appears in the account's playlists: created (owned is true) or followed. The key is the Spotify playlist id in lowercase. " +
			"Its items at that moment are not sent as items_added."})
	KindPlaylistDeleted = events.Register(events.Kind{Entity: "playlist", Action: "deleted", Version: 1, Example: PlaylistChanged{},
		Trigger: "a playlist leaves the account's playlists: deleted, or unfollowed (Spotify does not tell them apart). The key is the Spotify playlist id in lowercase."})
	KindPlaylistUpdated = events.Register(events.Kind{Entity: "playlist", Action: "updated", Version: 1, Example: PlaylistUpdated{},
		Trigger: "a playlist's name, description, public or collaborative flag changes. The key is the Spotify playlist id in lowercase."})
	KindItemsAdded = events.Register(events.Kind{Entity: "playlist", Action: "items_added", Version: 1, Example: PlaylistItemsChanged{},
		Trigger: "tracks or episodes are added to a watched playlist (see library.playlists): one event per change made through " +
			"PlayHead, or per playlist and check for changes found by polling. The key is the Spotify playlist id in lowercase."})
	KindItemsRemoved = events.Register(events.Kind{Entity: "playlist", Action: "items_removed", Version: 1, Example: PlaylistItemsChanged{},
		Trigger: "tracks or episodes are removed from a watched playlist. Moving items within it sends nothing. The key is the Spotify playlist id in lowercase."})
)

// toItem describes a Spotify item.
func toItem(it *spotify.Item) Item {
	out := Item{URI: it.URI, Kind: "track", Name: it.Name, DurationMS: it.DurationMS, Artists: []Ref{}}
	switch {
	case it.Type == "episode":
		out.Kind = "episode"
	case it.IsLocal || strings.HasPrefix(it.URI, "spotify:local:"):
		out.Kind = "local"
	}
	for _, a := range it.Artists {
		out.Artists = append(out.Artists, Ref{URI: a.URI, Name: a.Name})
	}
	switch {
	case it.Show != nil:
		out.Album = &Ref{URI: it.Show.URI, Name: it.Show.Name}
	case it.Album != nil:
		out.Album = &Ref{URI: it.Album.URI, Name: it.Album.Name}
	}
	return out
}

// toPlaylist describes a Spotify playlist for the account userID.
func toPlaylist(p *spotify.Playlist, userID string) Playlist {
	return Playlist{ID: p.ID, URI: p.URI, Name: p.Name, Description: p.Description, OwnerID: p.Owner.ID, OwnerName: p.Owner.DisplayName,
		Owned: p.Owner.ID != "" && p.Owner.ID == userID, Public: p.Public, Collaborative: p.Collaborative, Total: p.Total()}
}

// key is the subject key for a Spotify URI or id: its last part in lowercase
// when that is a plain Spotify id, else "local". Pulse accepts only lowercase
// subject tokens; Spotify ids are case sensitive, so two ids can share a key
// and consumers identify the object by the URI in the payload.
func key(uri string) string {
	k := uri[strings.LastIndex(uri, ":")+1:]
	if k == "" || len(k) > 64 {
		return "local"
	}
	for _, r := range k {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return "local"
		}
	}
	if strings.HasPrefix(uri, "spotify:local:") {
		return "local"
	}
	return strings.ToLower(k)
}

func parseTime(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil || s == "" {
		return nil
	}
	t = t.UTC()
	return &t
}
