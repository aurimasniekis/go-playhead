package tracker

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/catalog"
	"github.com/aurimasniekis/go-playhead/internal/changes"
	"github.com/aurimasniekis/go-playhead/internal/platform/ids"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// MatchSlack is how far apart two reports of the same listen may be and
// still be the same play.
const MatchSlack = 60 * time.Second

// Recent is the part of the Spotify client the reconciler uses.
type Recent interface {
	RecentlyPlayed(ctx context.Context, lane spotify.Lane, after time.Time, limit int) ([]spotify.PlayedItem, error)
}

// Reconciler fills gaps in the recorded plays from Spotify's recently played
// list: what played while PlayHead was down, or between two polls. Spotify
// lists only tracks (no episodes) played for more than about 30 seconds, and
// only the last 50.
type Reconciler struct {
	Store  *Store
	Client Recent
}

// Result counts what one reconciliation did.
type Result struct {
	Seen, Matched, Inserted int
}

// Run compares the recently played list with the recorded plays.
func (r *Reconciler) Run(ctx context.Context) (Result, error) {
	var res Result
	h, err := r.Store.Health(ctx)
	if err != nil || h.Paused {
		return res, err
	}
	var cursor int64
	err = r.Store.DB.R.QueryRowContext(ctx, `SELECT recent_cursor_ms FROM poller_state WHERE id = 1`).Scan(&cursor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return res, err
	}
	var after time.Time
	if cursor > 0 {
		after = time.UnixMilli(cursor)
	}
	items, err := r.Client.RecentlyPlayed(ctx, spotify.LanePoller, after, 50)
	switch {
	case errors.Is(err, spotify.ErrBusy), spotify.IsStatus(err, 429), errors.Is(err, spotify.ErrNotConnected), errors.Is(err, spotify.ErrNotConfigured),
		errors.Is(err, spotify.ErrReauthRequired):
		return res, nil // nothing to do now; the next run tries again
	case err != nil:
		return res, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].PlayedAt.Before(items[j].PlayedAt) })
	err = r.Store.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		for _, it := range items {
			if it.Track == nil || it.Track.URI == "" || it.PlayedAt.IsZero() {
				continue
			}
			res.Seen++
			playedAt := it.PlayedAt.UnixMilli()
			cursor = max(cursor, playedAt)
			trackID, err := catalog.UpsertItem(ctx, tx, now, it.Track)
			if err != nil {
				return err
			}
			// played_at is when the track ended.
			started := playedAt - it.Track.DurationMS
			var known int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM plays WHERE track_id = ? AND recent_played_at = ?`, trackID, playedAt).Scan(&known); err != nil {
				return err
			}
			if known > 0 {
				continue
			}
			var id string
			err = tx.QueryRowContext(ctx, `SELECT id FROM plays WHERE track_id = ? AND recent_played_at IS NULL
					AND started_at <= ? AND coalesce(ended_at, last_seen_at) >= ?
				ORDER BY abs(coalesce(ended_at, last_seen_at) - ?) LIMIT 1`,
				trackID, playedAt+MatchSlack.Milliseconds(), started-MatchSlack.Milliseconds(), playedAt).Scan(&id)
			switch {
			case err == nil:
				res.Matched++
				if _, err := tx.ExecContext(ctx, `UPDATE plays SET recent_played_at = ?, sources = sources | ?, updated_at = ? WHERE id = ?`,
					playedAt, SourceRecent, now.UnixMilli(), id); err != nil {
					return err
				}
				continue
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
			res.Inserted++
			id = ids.NewAt(ids.Play, it.PlayedAt)
			contextID, err := catalog.UpsertContext(ctx, tx, now, it.Context)
			if err != nil {
				return err
			}
			// How long it was listened to is not known: the track's length
			// is the best estimate, and the play is marked uncertain.
			if _, err := tx.ExecContext(ctx, `INSERT INTO plays(id, track_id, started_at, ended_at, last_seen_at, listened_ms, duration_ms,
					last_progress_ms, max_progress_ms, context_id, end_reason, completed, uncertain, source, sources, recent_played_at, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'unknown', 1, 1, 'recent', ?, ?, ?, ?)`,
				id, trackID, started, playedAt, playedAt, it.Track.DurationMS, it.Track.DurationMS, it.Track.DurationMS, it.Track.DurationMS,
				nullStr(contextID), SourceRecent, playedAt, now.UnixMilli(), now.UnixMilli()); err != nil {
				return err
			}
			if err := catalog.MarkFirstPlayed(ctx, tx, trackID, time.UnixMilli(started)); err != nil {
				return err
			}
			if err := changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindPlay, ID: id, Action: changes.Created}); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO poller_state(id, recent_cursor_ms, updated_at) VALUES (1, ?, ?)
			ON CONFLICT(id) DO UPDATE SET recent_cursor_ms = max(recent_cursor_ms, excluded.recent_cursor_ms)`, cursor, now.UnixMilli())
		return err
	})
	return res, err
}
