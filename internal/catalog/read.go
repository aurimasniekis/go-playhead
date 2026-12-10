package catalog

import (
	"context"
	"database/sql"
	"errors"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/store"
)

// ArtistRef names an artist.
type ArtistRef struct {
	ID   string `json:"id"`
	URI  string `json:"uri" doc:"Spotify URI."`
	Name string `json:"name"`
}

// AlbumRef names an album or a podcast show.
type AlbumRef struct {
	ID            string `json:"id"`
	URI           string `json:"uri" doc:"Spotify URI."`
	Kind          string `json:"kind" enum:"album,single,compilation,show"`
	Name          string `json:"name"`
	ImageURL      string `json:"image_url,omitempty" doc:"Cover art, largest size."`
	ImageURLSmall string `json:"image_url_small,omitempty" doc:"Cover art, smallest size."`
	ReleaseDate   string `json:"release_date,omitempty"`
}

// Track is a track, podcast episode or local file.
type Track struct {
	ID          string      `json:"id"`
	URI         string      `json:"uri" doc:"Spotify URI; pass it to the playback and playlist tools."`
	Kind        string      `json:"kind" enum:"track,episode,local"`
	Name        string      `json:"name"`
	ArtistNames string      `json:"artist_names" doc:"The artists, comma separated (for an episode, the show)."`
	Artists     []ArtistRef `json:"artists,omitempty"`
	Album       *AlbumRef   `json:"album,omitempty"`
	DurationMS  int64       `json:"duration_ms"`
	Explicit    bool        `json:"explicit"`
}

// Context is what playback started from.
type Context struct {
	ID   string `json:"id"`
	URI  string `json:"uri" doc:"Spotify URI."`
	Type string `json:"type" enum:"playlist,album,artist,show,collection,other"`
	Name string `json:"name,omitempty" doc:"Empty until PlayHead has looked the name up."`
}

// TrackCols and TrackJoin select a Track (without its artist list) from
// tracks t; scan with ScanTrack.
const (
	TrackCols = `t.id, t.spotify_uri, t.kind, t.name, t.artist_names, t.duration_ms, t.explicit,
		al.id, al.spotify_uri, al.kind, al.name, al.image_url, al.image_url_small, al.release_date`
	TrackJoin = ` LEFT JOIN albums al ON al.id = t.album_id`
)

// TrackDest returns scan destinations for TrackCols and a function that
// finishes the track after the scan.
func TrackDest(t *Track) ([]any, func()) {
	var id, uri, kind, name, img, small, release sql.NullString
	return []any{&t.ID, &t.URI, &t.Kind, &t.Name, &t.ArtistNames, &t.DurationMS, &t.Explicit, &id, &uri, &kind, &name, &img, &small, &release},
		func() {
			if id.Valid {
				t.Album = &AlbumRef{ID: id.String, URI: uri.String, Kind: kind.String, Name: name.String, ImageURL: img.String,
					ImageURLSmall: small.String, ReleaseDate: release.String}
			}
		}
}

// TrackArtists lists a track's artists in order.
func TrackArtists(ctx context.Context, q store.Execer, trackID string) ([]ArtistRef, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.id, a.spotify_uri, a.name FROM track_artists ta JOIN artists a ON a.id = ta.artist_id
		WHERE ta.track_id = ? ORDER BY ta.position`, trackID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArtistRef{}
	for rows.Next() {
		var a ArtistRef
		if err := rows.Scan(&a.ID, &a.URI, &a.Name); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetTrack loads a track with its album and artists.
func GetTrack(ctx context.Context, q store.Execer, id string) (*Track, error) {
	t := &Track{}
	dest, done := TrackDest(t)
	err := q.QueryRowContext(ctx, `SELECT `+TrackCols+` FROM tracks t`+TrackJoin+` WHERE t.id = ?`, id).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("track")
	}
	if err != nil {
		return nil, err
	}
	done()
	t.Artists, err = TrackArtists(ctx, q, id)
	return t, err
}

// GetContext loads a playback context.
func GetContext(ctx context.Context, q store.Execer, id string) (*Context, error) {
	c := &Context{}
	err := q.QueryRowContext(ctx, `SELECT id, uri, type, name FROM contexts WHERE id = ?`, id).Scan(&c.ID, &c.URI, &c.Type, &c.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("context")
	}
	return c, err
}
