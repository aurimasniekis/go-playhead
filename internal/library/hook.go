package library

import (
	"context"
	"database/sql"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Writer writes inside the transaction that audits a change made through
// PlayHead.
type Writer = func(ctx context.Context, tx *sql.Tx, now time.Time) error

// The methods below publish changes made through PlayHead at once. The
// player service calls the Before method before it sends the write to
// Spotify and the other after Spotify accepted it, and runs the returned
// writer in the transaction that audits the change. Each writer updates the
// baseline as it publishes, so the check never publishes the change again;
// when the change cannot be described at once (a read failed, or the list
// moved), the writer publishes nothing and the next check, started at once,
// finds it.

// SavingTracks is called before liked songs are saved or removed.
func (s *Syncer) SavingTracks() { s.bump(keyLiked) }

// EditingPlaylist is called before a playlist's items or details change, or
// with "" before a playlist is created.
func (s *Syncer) EditingPlaylist(id string) {
	if id == "" {
		s.bump(keyPlaylists)
		return
	}
	s.bump(keyPlaylist(id))
	s.bump(keyPlaylists)
}

func (s *Syncer) warn(ctx context.Context, msg string, err error) {
	s.Kick()
	if s.Log != nil {
		s.Log.WarnContext(ctx, msg, "err", err)
	}
}

// TracksSaved publishes saved or removed liked songs.
func (s *Syncer) TracksSaved(ctx context.Context, uris []string, removed bool) Writer {
	var tracks []string
	for _, u := range uris {
		if isTrack(u) {
			tracks = append(tracks, u)
		}
	}
	if len(tracks) == 0 {
		return nil
	}
	st, err := loadState(ctx, s.DB.R)
	if err != nil || st == nil || !st.likedReady {
		return nil // no baseline yet: the first check takes it silently
	}
	if removed {
		return func(ctx context.Context, tx *sql.Tx, now time.Time) error {
			s.bump(keyLiked)
			for _, u := range tracks {
				it, err := deleteSaved(ctx, tx, u)
				if err != nil {
					return err
				}
				if it != nil {
					if err := s.Events.Append(ctx, tx, now, KindTrackRemoved, key(u), TrackRemoved{Track: *it, DetectedAt: now.UTC(),
						DetectedBy: ByPlayHead}); err != nil {
						return err
					}
				}
			}
			return nil
		}
	}
	// Spotify lists the liked songs newest first: the saved ones are on top.
	page, err := s.Client.SavedTracks(ctx, spotify.LaneInteractive, s.pageSize(), 0)
	if err != nil {
		s.warn(ctx, "library.read_failed", err)
		return nil
	}
	found := map[string]savedEntry{}
	for _, e := range page.Items {
		if e.Track != nil && e.Track.URI != "" {
			found[e.Track.URI] = savedEntry{addedAt: e.AddedAt, item: toItem(e.Track)}
		}
	}
	return func(ctx context.Context, tx *sql.Tx, now time.Time) error {
		s.bump(keyLiked)
		for _, u := range tracks {
			e, ok := found[u]
			if !ok {
				s.Kick()
				continue
			}
			ins, err := insertSaved(ctx, tx, u, e.addedAt, e.item)
			if err != nil {
				return err
			}
			if ins {
				if err := s.Events.Append(ctx, tx, now, KindTrackSaved, key(u), TrackSaved{Track: e.item, AddedAt: parseTime(e.addedAt),
					DetectedAt: now.UTC(), DetectedBy: ByPlayHead}); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// watchedRow loads a playlist whose items are compared and whose baseline is
// taken (nil otherwise).
func (s *Syncer) watchedRow(ctx context.Context, id string) *playlistRow {
	st, err := loadState(ctx, s.DB.R)
	if err != nil || st == nil || !st.playlistsReady {
		return nil
	}
	row, err := loadPlaylist(ctx, s.DB.R, id, st.userID)
	if err != nil || row == nil || !row.itemsReady || !s.watched(row.Playlist) {
		return nil
	}
	return row
}

// PlaylistItemsEdited publishes items added to or removed from a playlist.
// Spotify removes every copy of a removed item.
func (s *Syncer) PlaylistItemsEdited(ctx context.Context, id string, uris []string, position *int, removed bool) Writer {
	row := s.watchedRow(ctx, id)
	if row == nil || len(uris) == 0 {
		return nil
	}
	if removed {
		return func(ctx context.Context, tx *sql.Tx, now time.Time) error {
			s.bump(keyPlaylist(id))
			var out []Entry
			for _, u := range uris {
				r, err := removeItem(ctx, tx, id, u)
				if err != nil {
					return err
				}
				if r != nil {
					out = append(out, Entry{Item: r.item, Count: r.copies})
				}
			}
			if len(out) == 0 {
				return nil
			}
			total, err := itemTotal(ctx, tx, now, id)
			if err != nil {
				return err
			}
			return s.Events.Append(ctx, tx, now, KindItemsRemoved, key(id), PlaylistItemsChanged{Playlist: row.ref(), Items: out, Total: total,
				DetectedAt: now.UTC(), DetectedBy: ByPlayHead})
		}
	}
	// Read the added entries back where they landed, for their details.
	p, err := s.Client.Playlist(ctx, spotify.LaneInteractive, id)
	if err != nil {
		s.warn(ctx, "library.read_failed", err)
		return nil
	}
	n := len(uris)
	start := p.Total() - n
	if position != nil && *position < start {
		start = max(*position, 0)
	}
	if start < 0 {
		s.Kick()
		return nil
	}
	var got []spotify.PlaylistItem
	for off := start; off < start+n; {
		page, err := s.Client.PlaylistItems(ctx, spotify.LaneInteractive, id, min(s.pageSize(), start+n-off), off)
		if err != nil {
			s.warn(ctx, "library.read_failed", err)
			return nil
		}
		if len(page.Items) == 0 {
			break
		}
		got = append(got, page.Items...)
		off += len(page.Items)
	}
	if len(got) < n {
		s.Kick()
		return nil
	}
	var order []string
	byURI := map[string]*Entry{}
	for i, u := range uris {
		x := got[i].Entry()
		if x == nil || x.URI != u {
			s.Kick() // the playlist moved meanwhile: the check finds the change
			return nil
		}
		e := byURI[u]
		if e == nil {
			e = &Entry{Item: toItem(x)}
			byURI[u] = e
			order = append(order, u)
		}
		e.Count++
		if t := parseTime(got[i].AddedAt); t != nil && (e.AddedAt == nil || t.After(*e.AddedAt)) {
			e.AddedAt = t
		}
	}
	return func(ctx context.Context, tx *sql.Tx, now time.Time) error {
		s.bump(keyPlaylist(id))
		out := make([]Entry, 0, len(order))
		for _, u := range order {
			e := byURI[u]
			if err := addCopies(ctx, tx, id, u, e.Count, e.Item); err != nil {
				return err
			}
			out = append(out, *e)
		}
		total, err := itemTotal(ctx, tx, now, id)
		if err != nil {
			return err
		}
		return s.Events.Append(ctx, tx, now, KindItemsAdded, key(id), PlaylistItemsChanged{Playlist: row.ref(), Items: out, Total: total,
			DetectedAt: now.UTC(), DetectedBy: ByPlayHead})
	}
}

// PlaylistCreated publishes a playlist created through PlayHead. Its items
// are taken into the baseline silently by the next check, which starts at
// once.
func (s *Syncer) PlaylistCreated(ctx context.Context, sp *spotify.Playlist) Writer {
	st, err := loadState(ctx, s.DB.R)
	if err != nil || st == nil || !st.playlistsReady || sp == nil || sp.ID == "" {
		return nil
	}
	p := toPlaylist(sp, st.userID)
	return func(ctx context.Context, tx *sql.Tx, now time.Time) error {
		s.bump(keyPlaylists)
		s.Kick()
		old, err := loadPlaylist(ctx, tx, p.ID, st.userID)
		if err != nil || old != nil {
			return err
		}
		if err := savePlaylist(ctx, tx, now, p); err != nil {
			return err
		}
		return s.Events.Append(ctx, tx, now, KindPlaylistCreated, key(p.ID), PlaylistChanged{Playlist: p, DetectedAt: now.UTC(),
			DetectedBy: ByPlayHead})
	}
}

// PlaylistUpdated publishes a change to a playlist's details made through
// PlayHead; sp is the playlist read back after the change.
func (s *Syncer) PlaylistUpdated(ctx context.Context, sp *spotify.Playlist) Writer {
	st, err := loadState(ctx, s.DB.R)
	if err != nil || st == nil || !st.playlistsReady || sp == nil || sp.ID == "" {
		return nil
	}
	p := toPlaylist(sp, st.userID)
	return func(ctx context.Context, tx *sql.Tx, now time.Time) error {
		s.bump(keyPlaylists)
		old, err := loadPlaylist(ctx, tx, p.ID, st.userID)
		if err != nil || old == nil {
			return err
		}
		ch := changedFields(old.fields(), p)
		if len(ch) == 0 {
			return nil
		}
		if p.Total < 0 {
			p.Total = old.Total
		}
		if err := savePlaylist(ctx, tx, now, p); err != nil {
			return err
		}
		return s.Events.Append(ctx, tx, now, KindPlaylistUpdated, key(p.ID), PlaylistUpdated{Playlist: p, Changed: ch, Previous: old.fields(),
			DetectedAt: now.UTC(), DetectedBy: ByPlayHead})
	}
}
