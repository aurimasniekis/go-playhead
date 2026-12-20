package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/store"
)

// account is the connected Spotify account as the baseline needs it.
type account struct {
	userID       string
	authorizedAt int64
	scopes       map[string]bool
}

func (a account) has(scope string) bool { return a.scopes[scope] }

// loadAccount returns the connected account; ok is false when none is.
func loadAccount(ctx context.Context, q store.Execer) (account, bool, error) {
	var a account
	var scopes string
	var auth sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT spotify_user_id, authorized_at, scopes FROM spotify_account WHERE id = 'spotify' AND status = 'connected'`).
		Scan(&a.userID, &auth, &scopes)
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	if a.userID == "" {
		return a, false, nil // saved while the profile read was refused: wait for it
	}
	a.authorizedAt = auth.Int64
	a.scopes = map[string]bool{}
	for _, s := range strings.Fields(scopes) {
		a.scopes[s] = true
	}
	return a, true, nil
}

// state is the library_state row.
type state struct {
	userID         string
	authorizedAt   int64
	likedReady     bool
	likedTotal     int
	playlistsReady bool
}

func loadState(ctx context.Context, q store.Execer) (*state, error) {
	var s state
	err := q.QueryRowContext(ctx, `SELECT spotify_user_id, authorized_at, liked_ready, liked_total, playlists_ready FROM library_state WHERE id = 1`).
		Scan(&s.userID, &s.authorizedAt, &s.likedReady, &s.likedTotal, &s.playlistsReady)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// resetBaseline forgets the baseline: the next check takes it again,
// silently, under this connection.
func resetBaseline(ctx context.Context, tx *sql.Tx, now time.Time, a account) error {
	for _, q := range []string{`DELETE FROM library_saved_tracks`, `DELETE FROM library_playlist_items`, `DELETE FROM library_playlists`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	ms := domain.MS(now)
	_, err := tx.ExecContext(ctx, `INSERT INTO library_state(id, spotify_user_id, authorized_at, liked_ready, playlists_ready, created_at, updated_at)
		VALUES (1, ?, ?, 0, 0, ?, ?)
		ON CONFLICT(id) DO UPDATE SET spotify_user_id = excluded.spotify_user_id, authorized_at = excluded.authorized_at, liked_ready = 0,
			liked_total = -1, playlists_ready = 0, liked_checked_at = NULL, playlists_checked_at = NULL, updated_at = excluded.updated_at, revision = revision + 1`,
		a.userID, a.authorizedAt, ms, ms)
	return err
}

// setLikedReady marks the liked songs baseline taken; total is what Spotify
// reported at the read.
func setLikedReady(ctx context.Context, tx *sql.Tx, now time.Time, total int) error {
	_, err := tx.ExecContext(ctx, `UPDATE library_state SET liked_ready = 1, liked_total = ?, liked_checked_at = ?, updated_at = ?,
		revision = revision + 1 WHERE id = 1`, total, domain.MS(now), domain.MS(now))
	return err
}

// adjustLikedTotal follows a change made through PlayHead in the total
// Spotify reports (a total of -1, none, stays).
func adjustLikedTotal(ctx context.Context, tx *sql.Tx, delta int) error {
	if delta == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE library_state SET liked_total = liked_total + ? WHERE id = 1 AND liked_total >= 0`, delta)
	return err
}

// resetPlaylists forgets the playlists baseline (the playlists are not
// watched): taking it again later is silent.
func resetPlaylists(ctx context.Context, tx *sql.Tx, now time.Time) error {
	for _, q := range []string{`DELETE FROM library_playlist_items`, `DELETE FROM library_playlists`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE library_state SET playlists_ready = 0, playlists_checked_at = NULL, updated_at = ?, revision = revision + 1 WHERE id = 1`,
		domain.MS(now))
	return err
}

// clearItems forgets one playlist's items baseline (it is no longer
// watched): taking it again later is silent.
func clearItems(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM library_playlist_items WHERE playlist_id = ?`, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE library_playlists SET items_ready = 0, snapshot_id = '', revision = revision + 1 WHERE id = ?`, id)
	return err
}

func setPlaylistsReady(ctx context.Context, tx *sql.Tx, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE library_state SET playlists_ready = 1, playlists_checked_at = ?, updated_at = ?, revision = revision + 1 WHERE id = 1`,
		domain.MS(now), domain.MS(now))
	return err
}

// ---------- liked songs ----------

func likedURIs(ctx context.Context, q store.Execer) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT uri FROM library_saved_tracks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out[u] = true
	}
	return out, rows.Err()
}

// insertSaved adds a liked track; inserted is false when it was there.
func insertSaved(ctx context.Context, tx *sql.Tx, uri, addedAt string, it Item) (bool, error) {
	b, err := json.Marshal(it)
	if err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO library_saved_tracks(uri, added_at, item) VALUES (?, ?, ?) ON CONFLICT(uri) DO NOTHING`, uri, addedAt, string(b))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// deleteSaved removes a liked track and returns how it was described (nil:
// it was not there).
func deleteSaved(ctx context.Context, tx *sql.Tx, uri string) (*Item, error) {
	var raw string
	err := tx.QueryRowContext(ctx, `DELETE FROM library_saved_tracks WHERE uri = ? RETURNING item`, uri).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var it Item
	if err := json.Unmarshal([]byte(raw), &it); err != nil {
		return nil, err
	}
	return &it, nil
}

// ---------- playlists ----------

// playlistRow is a library_playlists row.
type playlistRow struct {
	Playlist
	snapshotID string
	itemsReady bool
}

func (r *playlistRow) fields() PlaylistFields {
	return PlaylistFields{Name: r.Name, Description: r.Description, Public: r.Public, Collaborative: r.Collaborative}
}

func (r *playlistRow) ref() PlaylistRef { return PlaylistRef{ID: r.ID, URI: r.URI, Name: r.Name} }

const playlistCols = `id, uri, name, description, owner_id, owner_name, public, collaborative, total, snapshot_id, items_ready`

func scanPlaylist(sc store.Scanner, userID string) (*playlistRow, error) {
	r := &playlistRow{}
	var public sql.NullBool
	if err := sc.Scan(&r.ID, &r.URI, &r.Name, &r.Description, &r.OwnerID, &r.OwnerName, &public, &r.Collaborative, &r.Total, &r.snapshotID,
		&r.itemsReady); err != nil {
		return nil, err
	}
	if public.Valid {
		v := public.Bool
		r.Public = &v
	}
	r.Owned = r.OwnerID != "" && r.OwnerID == userID
	return r, nil
}

func loadPlaylists(ctx context.Context, q store.Execer, userID string) (map[string]*playlistRow, []string, error) {
	list, err := store.Query(ctx, q, func(sc store.Scanner) (*playlistRow, error) { return scanPlaylist(sc, userID) },
		`SELECT `+playlistCols+` FROM library_playlists ORDER BY rowid`)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]*playlistRow{}
	var order []string
	for _, r := range list {
		out[r.ID] = r
		order = append(order, r.ID)
	}
	return out, order, nil
}

func loadPlaylist(ctx context.Context, q store.Execer, id, userID string) (*playlistRow, error) {
	r, err := scanPlaylist(q.QueryRowContext(ctx, `SELECT `+playlistCols+` FROM library_playlists WHERE id = ?`, id), userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

func nullBool(b *bool) any {
	if b == nil {
		return nil
	}
	return *b
}

// savePlaylist inserts or updates a playlist's details (not its items).
func savePlaylist(ctx context.Context, tx *sql.Tx, now time.Time, p Playlist) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO library_playlists(id, uri, name, description, owner_id, owner_name, public, collaborative, total, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET uri = excluded.uri, name = excluded.name, description = excluded.description, owner_id = excluded.owner_id,
			owner_name = excluded.owner_name, public = excluded.public, collaborative = excluded.collaborative, total = excluded.total,
			updated_at = excluded.updated_at, revision = revision + 1`,
		p.ID, p.URI, p.Name, p.Description, p.OwnerID, p.OwnerName, nullBool(p.Public), p.Collaborative, p.Total, domain.MS(now))
	return err
}

func deletePlaylist(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM library_playlists WHERE id = ?`, id)
	return err
}

// itemRow is one URI of a playlist's items baseline.
type itemRow struct {
	uri    string
	copies int
	item   Item
}

func loadItems(ctx context.Context, q store.Execer, playlistID string) ([]itemRow, error) {
	return store.Query(ctx, q, func(sc store.Scanner) (itemRow, error) {
		var r itemRow
		var raw string
		if err := sc.Scan(&r.uri, &r.copies, &raw); err != nil {
			return r, err
		}
		return r, json.Unmarshal([]byte(raw), &r.item)
	}, `SELECT uri, copies, item FROM library_playlist_items WHERE playlist_id = ? ORDER BY rowid`, playlistID)
}

// replaceItems stores a playlist's items baseline and the snapshot it was
// read at.
func replaceItems(ctx context.Context, tx *sql.Tx, now time.Time, playlistID, snapshotID string, order []string, copies map[string]int,
	items map[string]Item) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM library_playlist_items WHERE playlist_id = ?`, playlistID); err != nil {
		return err
	}
	total := 0
	for _, u := range order {
		b, err := json.Marshal(items[u])
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO library_playlist_items(playlist_id, uri, copies, item) VALUES (?, ?, ?, ?)`,
			playlistID, u, copies[u], string(b)); err != nil {
			return err
		}
		total += copies[u]
	}
	_, err := tx.ExecContext(ctx, `UPDATE library_playlists SET snapshot_id = ?, items_ready = 1, total = ?, updated_at = ?, revision = revision + 1
		WHERE id = ?`, snapshotID, total, domain.MS(now), playlistID)
	return err
}

// addCopies records n more copies of an item.
func addCopies(ctx context.Context, tx *sql.Tx, playlistID, uri string, n int, it Item) error {
	b, err := json.Marshal(it)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO library_playlist_items(playlist_id, uri, copies, item) VALUES (?, ?, ?, ?)
		ON CONFLICT(playlist_id, uri) DO UPDATE SET copies = copies + excluded.copies, item = excluded.item, revision = revision + 1`,
		playlistID, uri, n, string(b))
	return err
}

// removeItem drops every copy of an item and returns the row (nil: none).
func removeItem(ctx context.Context, tx *sql.Tx, playlistID, uri string) (*itemRow, error) {
	r := itemRow{uri: uri}
	var raw string
	err := tx.QueryRowContext(ctx, `DELETE FROM library_playlist_items WHERE playlist_id = ? AND uri = ? RETURNING copies, item`, playlistID, uri).
		Scan(&r.copies, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, json.Unmarshal([]byte(raw), &r.item)
}

// itemTotal recounts a playlist's items and stores the count.
func itemTotal(ctx context.Context, tx *sql.Tx, now time.Time, playlistID string) (int, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(copies), 0) FROM library_playlist_items WHERE playlist_id = ?`, playlistID).Scan(&n); err != nil {
		return 0, err
	}
	_, err := tx.ExecContext(ctx, `UPDATE library_playlists SET total = ?, updated_at = ?, revision = revision + 1 WHERE id = ?`, n, domain.MS(now), playlistID)
	return n, err
}
