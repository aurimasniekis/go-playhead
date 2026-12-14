// Package catalog keeps the tracks, albums, artists, devices and contexts
// that plays refer to. Rows are created from what Spotify sends with the
// playback state, or as stubs from the names in an imported history.
package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/platform/ids"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Metadata states.
const (
	Full = "full" // complete, from Spotify
	Stub = "stub" // names only; the enrichment job completes it
	Gone = "gone" // Spotify no longer knows it
)

// Kinds of track rows.
const (
	KindTrack   = "track"
	KindEpisode = "episode"
	KindLocal   = "local"
)

// IsLocal reports whether uri names a local file.
func IsLocal(uri string) bool { return strings.HasPrefix(uri, "spotify:local:") }

// IDFromURI returns the Spotify id of spotify:<type>:<id> ("" for others).
func IDFromURI(uri string) string {
	parts := strings.Split(uri, ":")
	if len(parts) == 3 && parts[0] == "spotify" && parts[1] != "local" {
		return parts[2]
	}
	return ""
}

// ContextType maps a context URI to a type the schema knows.
func ContextType(uri, typ string) string {
	switch typ {
	case "playlist", "album", "artist", "show", "collection":
		return typ
	}
	parts := strings.Split(uri, ":")
	if len(parts) >= 3 && parts[0] == "spotify" {
		switch parts[1] {
		case "playlist", "album", "artist", "show":
			return parts[1]
		case "user":
			if parts[len(parts)-1] == "collection" {
				return "collection"
			}
			if len(parts) >= 5 && parts[3] == "playlist" {
				return "playlist"
			}
		}
	}
	return "other"
}

// largest and smallest pick artwork by width (Spotify lists widest first,
// but that is not promised).
func largest(imgs []spotify.Image) string {
	best, w := "", -1
	for _, i := range imgs {
		if i.URL != "" && i.Width > w {
			best, w = i.URL, i.Width
		}
	}
	return best
}

func smallest(imgs []spotify.Image) string {
	best, w := "", int(^uint(0)>>1)
	for _, i := range imgs {
		if i.URL != "" && i.Width < w {
			best, w = i.URL, i.Width
		}
	}
	return best
}

func names(artists []spotify.Artist) string {
	out := make([]string, 0, len(artists))
	for _, a := range artists {
		if a.Name != "" {
			out = append(out, a.Name)
		}
	}
	return strings.Join(out, ", ")
}

// UpsertArtist creates or refreshes an artist and returns its id. A
// simplified artist (no images) never downgrades a full row.
func UpsertArtist(ctx context.Context, tx *sql.Tx, now time.Time, a spotify.Artist) (string, error) {
	uri := a.URI
	if uri == "" {
		if a.Name == "" {
			return "", nil
		}
		uri = "local:artist:" + strings.ToLower(a.Name)
	}
	state := Stub
	if len(a.Images) > 0 || len(a.Genres) > 0 {
		state = Full
	}
	genres := "[]"
	if len(a.Genres) > 0 {
		b, _ := json.Marshal(a.Genres)
		genres = string(b)
	}
	ms := now.UnixMilli()
	var id string
	err := tx.QueryRowContext(ctx, `INSERT INTO artists(id, spotify_uri, spotify_id, name, image_url, genres, metadata_state, metadata_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(spotify_uri) DO UPDATE SET
			name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE artists.name END,
			image_url = CASE WHEN excluded.metadata_state = 'full' THEN excluded.image_url ELSE artists.image_url END,
			genres = CASE WHEN excluded.metadata_state = 'full' THEN excluded.genres ELSE artists.genres END,
			metadata_state = CASE WHEN excluded.metadata_state = 'full' THEN 'full' ELSE artists.metadata_state END,
			metadata_at = CASE WHEN excluded.metadata_state = 'full' THEN excluded.metadata_at ELSE artists.metadata_at END,
			updated_at = excluded.updated_at
		RETURNING id`,
		ids.NewAt(ids.Artist, now), uri, IDFromURI(uri), a.Name, largest(a.Images), genres, state, ms, ms, ms).Scan(&id)
	return id, err
}

// UpsertAlbum creates or refreshes an album and returns its id.
func UpsertAlbum(ctx context.Context, tx *sql.Tx, now time.Time, a spotify.Album) (string, error) {
	uri := a.URI
	if uri == "" {
		if a.Name == "" {
			return "", nil
		}
		uri = "local:album:" + strings.ToLower(a.Name)
	}
	kind := a.AlbumType
	switch kind {
	case "album", "single", "compilation":
	default:
		kind = "album"
	}
	return upsertAlbumRow(ctx, tx, now, uri, kind, a.Name, names(a.Artists), a.ReleaseDate, largest(a.Images), smallest(a.Images), a.TotalTracks,
		a.URI != "", a.Artists)
}

// UpsertShow stores a podcast show as an album of kind show.
func UpsertShow(ctx context.Context, tx *sql.Tx, now time.Time, s spotify.Show) (string, error) {
	if s.URI == "" {
		return "", nil
	}
	return upsertAlbumRow(ctx, tx, now, s.URI, "show", s.Name, s.Publisher, "", largest(s.Images), smallest(s.Images), 0, true, nil)
}

func upsertAlbumRow(ctx context.Context, tx *sql.Tx, now time.Time, uri, kind, name, artistNames, release, img, imgSmall string, total int,
	full bool, artists []spotify.Artist) (string, error) {
	state := Stub
	if full {
		state = Full
	}
	ms := now.UnixMilli()
	var id string
	err := tx.QueryRowContext(ctx, `INSERT INTO albums(id, spotify_uri, spotify_id, kind, name, artist_names, release_date, image_url, image_url_small,
			total_tracks, metadata_state, metadata_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(spotify_uri) DO UPDATE SET
			name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE albums.name END,
			kind = CASE WHEN excluded.metadata_state = 'full' THEN excluded.kind ELSE albums.kind END,
			artist_names = CASE WHEN excluded.artist_names <> '' THEN excluded.artist_names ELSE albums.artist_names END,
			release_date = CASE WHEN excluded.release_date <> '' THEN excluded.release_date ELSE albums.release_date END,
			image_url = CASE WHEN excluded.image_url <> '' THEN excluded.image_url ELSE albums.image_url END,
			image_url_small = CASE WHEN excluded.image_url_small <> '' THEN excluded.image_url_small ELSE albums.image_url_small END,
			total_tracks = CASE WHEN excluded.total_tracks > 0 THEN excluded.total_tracks ELSE albums.total_tracks END,
			metadata_state = CASE WHEN excluded.metadata_state = 'full' THEN 'full' ELSE albums.metadata_state END,
			metadata_at = CASE WHEN excluded.metadata_state = 'full' THEN excluded.metadata_at ELSE albums.metadata_at END,
			updated_at = excluded.updated_at
		RETURNING id`,
		ids.NewAt(ids.Album, now), uri, IDFromURI(uri), kind, name, artistNames, release, img, imgSmall, total, state, ms, ms, ms).Scan(&id)
	if err != nil || len(artists) == 0 {
		return id, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM album_artists WHERE album_id = ?`, id); err != nil {
		return "", err
	}
	pos := 0
	for _, a := range artists {
		aid, err := UpsertArtist(ctx, tx, now, a)
		if err != nil {
			return "", err
		}
		if aid == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO album_artists(album_id, artist_id, position) VALUES (?, ?, ?)`, id, aid, pos); err != nil {
			return "", err
		}
		pos++
	}
	return id, nil
}

// ErrNoURI means Spotify sent an item PlayHead cannot identify.
var ErrNoURI = errors.New("the item has no URI")

// UpsertItem stores a track, episode or local file as Spotify describes it,
// with its album (or show) and artists, and returns the track id.
func UpsertItem(ctx context.Context, tx *sql.Tx, now time.Time, it *spotify.Item) (string, error) {
	if it == nil || it.URI == "" {
		return "", ErrNoURI
	}
	kind := KindTrack
	switch {
	case it.Type == "episode":
		kind = KindEpisode
	case it.IsLocal || IsLocal(it.URI):
		kind = KindLocal
	}
	var albumID string
	var err error
	artistNames := names(it.Artists)
	switch {
	case kind == KindEpisode && it.Show != nil:
		show := *it.Show
		if len(show.Images) == 0 {
			show.Images = it.Images
		}
		albumID, err = UpsertShow(ctx, tx, now, show)
		artistNames = show.Name
	case it.Album != nil:
		albumID, err = UpsertAlbum(ctx, tx, now, *it.Album)
	}
	if err != nil {
		return "", err
	}
	var album any
	if albumID != "" {
		album = albumID
	}
	ms := now.UnixMilli()
	var id string
	err = tx.QueryRowContext(ctx, `INSERT INTO tracks(id, spotify_uri, spotify_id, kind, name, album_id, artist_names, duration_ms, explicit, disc_number,
			track_number, isrc, metadata_state, metadata_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'full', ?, ?, ?)
		ON CONFLICT(spotify_uri) DO UPDATE SET kind = excluded.kind, name = excluded.name,
			album_id = coalesce(excluded.album_id, tracks.album_id), artist_names = excluded.artist_names, duration_ms = excluded.duration_ms,
			explicit = excluded.explicit, disc_number = excluded.disc_number, track_number = excluded.track_number,
			isrc = CASE WHEN excluded.isrc <> '' THEN excluded.isrc ELSE tracks.isrc END,
			metadata_state = 'full', metadata_at = excluded.metadata_at, updated_at = excluded.updated_at
		RETURNING id`,
		ids.NewAt(ids.Track, now), it.URI, IDFromURI(it.URI), kind, it.Name, album, artistNames, it.DurationMS, it.Explicit, it.DiscNumber,
		it.TrackNumber, it.ExternalIDs["isrc"], ms, ms, ms).Scan(&id)
	if err != nil {
		return "", err
	}
	// Plays of a track first seen as a stub (an import) were stored with length 0;
	// now the length is known, so the minimum listened share can apply to them.
	if it.DurationMS > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE plays SET duration_ms = ? WHERE track_id = ? AND duration_ms = 0`, it.DurationMS, id); err != nil {
			return "", err
		}
	}
	if len(it.Artists) > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM track_artists WHERE track_id = ?`, id); err != nil {
			return "", err
		}
		pos := 0
		for _, a := range it.Artists {
			aid, err := UpsertArtist(ctx, tx, now, a)
			if err != nil {
				return "", err
			}
			if aid == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO track_artists(track_id, artist_id, position) VALUES (?, ?, ?)`, id, aid, pos); err != nil {
				return "", err
			}
			pos++
		}
	}
	return id, nil
}

// DeviceKey identifies a device for change detection: its Spotify id, or its
// name and type when Spotify gives no id.
func DeviceKey(d *spotify.Device) string {
	switch {
	case d == nil:
		return ""
	case d.ID != "":
		return d.ID
	case d.Name != "":
		return "name:" + d.Name + "|" + d.Type
	}
	return ""
}

// UpsertDevice records a device as seen now and returns its id ("" for nil).
func UpsertDevice(ctx context.Context, tx *sql.Tx, now time.Time, d *spotify.Device) (string, error) {
	if d == nil || (d.ID == "" && d.Name == "") {
		return "", nil
	}
	ms := now.UnixMilli()
	var id string
	var err error
	if d.ID != "" {
		err = tx.QueryRowContext(ctx, `SELECT id FROM devices WHERE spotify_device_id = ?`, d.ID).Scan(&id)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT id FROM devices WHERE spotify_device_id IS NULL AND name = ? AND type = ?`, d.Name, d.Type).Scan(&id)
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		id = ids.NewAt(ids.Device, now)
		var sid any
		if d.ID != "" {
			sid = d.ID
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO devices(id, spotify_device_id, name, type, supports_volume, first_seen_at, last_seen_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, sid, d.Name, d.Type, d.SupportsVolume, ms, ms)
		return id, err
	case err != nil:
		return "", err
	}
	_, err = tx.ExecContext(ctx, `UPDATE devices SET name = ?, type = ?, supports_volume = ?, last_seen_at = ? WHERE id = ?`,
		d.Name, d.Type, d.SupportsVolume, ms, id)
	return id, err
}

// UpsertContext records a playback context as seen now and returns its id
// ("" when there is none).
func UpsertContext(ctx context.Context, tx *sql.Tx, now time.Time, c *spotify.Context) (string, error) {
	if c == nil || c.URI == "" {
		return "", nil
	}
	ms := now.UnixMilli()
	var id string
	err := tx.QueryRowContext(ctx, `INSERT INTO contexts(id, uri, type, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(uri) DO UPDATE SET last_seen_at = excluded.last_seen_at RETURNING id`,
		ids.NewAt(ids.PlayContext, now), c.URI, ContextType(c.URI, c.Type), ms, ms).Scan(&id)
	return id, err
}

// MarkFirstPlayed lowers first_played_at of a track and its artists to at.
func MarkFirstPlayed(ctx context.Context, tx *sql.Tx, trackID string, at time.Time) error {
	ms := at.UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE tracks SET first_played_at = ? WHERE id = ? AND (first_played_at IS NULL OR first_played_at > ?)`,
		ms, trackID, ms); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE artists SET first_played_at = ? WHERE (first_played_at IS NULL OR first_played_at > ?)
		AND id IN (SELECT artist_id FROM track_artists WHERE track_id = ?)`, ms, ms, trackID)
	return err
}
