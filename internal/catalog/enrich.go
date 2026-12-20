package catalog

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// maxAttempts is how often a lookup is tried before PlayHead gives up on a row.
const maxAttempts = 5

// Enricher completes catalogue rows that hold only names: tracks from an
// imported history, the artists' pictures and genres, and the names of
// playlists playback started from. It asks Spotify for one item at a time on
// the background lane, the most played first, and stops as soon as the client
// says it is busy or its own budget (Every, PerHour) is spent.
type Enricher struct {
	domain.Deps
	Get func(ctx context.Context, path string, out any) (found bool, err error)
	Log *slog.Logger
	// PerRun bounds the lookups of one run.
	PerRun int
	// Every is the shortest time between two lookups, and PerHour the most
	// lookups in any hour (0: no limit). A lookup the client held back
	// (ErrBusy), or that was never sent (no account, not configured, reconnect needed), does not count. The budget is kept in memory.
	Every   time.Duration
	PerHour int
	// OnBacklog, when set, is told at the start of each run how many tracks
	// wait for metadata.
	OnBacklog func(n int)

	mu     sync.Mutex
	recent []time.Time // lookups sent in the last hour, oldest first
}

// errBudget stops a run when the enrichment budget is spent.
var errBudget = errors.New("the metadata lookup budget is spent for now")

// allow reports whether a lookup may be sent now.
func (e *Enricher) allow(now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	cut := 0
	for cut < len(e.recent) && now.Sub(e.recent[cut]) >= time.Hour {
		cut++
	}
	e.recent = e.recent[cut:]
	if n := len(e.recent); n > 0 && e.Every > 0 && now.Sub(e.recent[n-1]) < e.Every {
		return false
	}
	return e.PerHour <= 0 || len(e.recent) < e.PerHour
}

func (e *Enricher) spent(at time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.recent = append(e.recent, at)
}

// get is Get within the budget.
func (e *Enricher) get(ctx context.Context, path string, out any) (bool, error) {
	now := e.Clock.Now()
	if !e.allow(now) {
		return false, errBudget
	}
	found, err := e.Get(ctx, path, out)
	// A call that was never sent (held back, or no account to call as) does
	// not count against the budget.
	if !errors.Is(err, spotify.ErrBusy) && !errors.Is(err, spotify.ErrNotConnected) &&
		!errors.Is(err, spotify.ErrNotConfigured) && !errors.Is(err, spotify.ErrReauthRequired) {
		e.spent(now)
	}
	return found, err
}

// Backlog counts the tracks that wait for metadata.
func (e *Enricher) Backlog(ctx context.Context) (int, error) {
	var n int
	err := e.DB.R.QueryRowContext(ctx, `SELECT count(*) FROM tracks WHERE metadata_state = 'stub' AND metadata_attempts < ? AND spotify_uri LIKE 'spotify:%'`,
		maxAttempts).Scan(&n)
	return n, err
}

// stop reports whether err means "no more calls now".
func stop(err error) bool {
	return errors.Is(err, errBudget) || errors.Is(err, spotify.ErrBusy) || errors.Is(err, spotify.ErrNotConnected) || errors.Is(err, spotify.ErrNotConfigured) ||
		errors.Is(err, spotify.ErrReauthRequired) || spotify.IsStatus(err, http.StatusTooManyRequests)
}

type stub struct{ id, uri string }

func (e *Enricher) pick(ctx context.Context, query string, limit int) ([]stub, error) {
	rows, err := e.DB.R.QueryContext(ctx, query, maxAttempts, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stub
	for rows.Next() {
		var s stub
		if err := rows.Scan(&s.id, &s.uri); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Run looks up to PerRun rows up. It returns how many it completed.
func (e *Enricher) Run(ctx context.Context) (int, error) {
	budget := e.PerRun
	if budget <= 0 {
		budget = 20
	}
	if e.OnBacklog != nil {
		n, err := e.Backlog(ctx)
		if err != nil {
			return 0, err
		}
		e.OnBacklog(n)
	}
	done := 0
	steps := []struct {
		query string
		one   func(ctx context.Context, s stub) error
	}{
		{`SELECT t.id, t.spotify_uri FROM tracks t WHERE t.metadata_state = 'stub' AND t.metadata_attempts < ? AND t.spotify_uri LIKE 'spotify:%'
			ORDER BY (SELECT count(*) FROM plays p WHERE p.track_id = t.id) DESC, t.id LIMIT ?`, e.track},
		{`SELECT c.id, c.uri FROM contexts c WHERE c.metadata_state = 'stub' AND c.metadata_attempts < ? AND c.type IN ('playlist', 'album', 'artist', 'show')
			ORDER BY c.last_seen_at DESC LIMIT ?`, e.context},
		{`SELECT a.id, a.spotify_uri FROM artists a WHERE a.metadata_state = 'stub' AND a.metadata_attempts < ? AND a.spotify_uri LIKE 'spotify:artist:%'
			ORDER BY (SELECT count(*) FROM track_artists ta JOIN plays p ON p.track_id = ta.track_id WHERE ta.artist_id = a.id) DESC, a.id LIMIT ?`, e.artist},
	}
	for _, st := range steps {
		if done >= budget {
			break
		}
		list, err := e.pick(ctx, st.query, budget-done)
		if err != nil {
			return done, err
		}
		for _, s := range list {
			err := st.one(ctx, s)
			if stop(err) {
				return done, nil
			}
			if err != nil {
				return done, err
			}
			done++
		}
	}
	if done > 0 {
		// Rows made from names in an import are replaced by Spotify's rows
		// once their tracks are complete.
		if _, err := e.DB.W.ExecContext(ctx, `DELETE FROM artists WHERE spotify_uri LIKE 'stub:%'
			AND id NOT IN (SELECT artist_id FROM track_artists) AND id NOT IN (SELECT artist_id FROM album_artists)`); err != nil {
			return done, err
		}
		if _, err := e.DB.W.ExecContext(ctx, `DELETE FROM albums WHERE spotify_uri LIKE 'stub:%' AND id NOT IN (SELECT album_id FROM tracks WHERE album_id IS NOT NULL)`); err != nil {
			return done, err
		}
		e.Changes.Notify()
	}
	return done, nil
}

// failed records a failed lookup: gone for a 404, one more attempt otherwise.
func (e *Enricher) failed(ctx context.Context, table, id string, found bool, err error) error {
	if stop(err) {
		return err
	}
	if err == nil && !found || spotify.IsStatus(err, http.StatusNotFound) || spotify.IsStatus(err, http.StatusBadRequest) {
		_, werr := e.DB.W.ExecContext(ctx, `UPDATE `+table+` SET metadata_state = 'gone' WHERE id = ?`, id) //nolint:gosec // G202: table is one of three fixed names
		return werr
	}
	e.Log.WarnContext(ctx, "catalog.enrich_failed", "table", table, "id", id, "err", err.Error())
	_, werr := e.DB.W.ExecContext(ctx, `UPDATE `+table+` SET metadata_attempts = metadata_attempts + 1 WHERE id = ?`, id) //nolint:gosec // G202: table is one of three fixed names
	return werr
}

func (e *Enricher) track(ctx context.Context, s stub) error {
	path := "/tracks/"
	if strings.HasPrefix(s.uri, "spotify:episode:") {
		path = "/episodes/"
	}
	var it spotify.Item
	found, err := e.get(ctx, path+IDFromURI(s.uri), &it)
	if err != nil || !found || it.URI == "" {
		return e.failed(ctx, "tracks", s.id, found && it.URI != "", err)
	}
	if it.Type == "" && path == "/episodes/" {
		it.Type = "episode"
	}
	// Spotify can answer with another URI for a relinked track: keep ours.
	it.URI = s.uri
	return e.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		_, err := UpsertItem(ctx, tx, now, &it)
		return err
	})
}

func (e *Enricher) artist(ctx context.Context, s stub) error {
	var a spotify.Artist
	found, err := e.get(ctx, "/artists/"+IDFromURI(s.uri), &a)
	if err != nil || !found || a.Name == "" {
		return e.failed(ctx, "artists", s.id, found && a.Name != "", err)
	}
	a.URI = s.uri
	return e.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		if _, err := UpsertArtist(ctx, tx, now, a); err != nil {
			return err
		}
		// An artist without pictures or genres is complete all the same.
		_, err := tx.ExecContext(ctx, `UPDATE artists SET metadata_state = 'full', metadata_at = ? WHERE id = ?`, now.UnixMilli(), s.id)
		return err
	})
}

func (e *Enricher) context(ctx context.Context, s stub) error {
	parts := strings.Split(s.uri, ":")
	if len(parts) != 3 {
		_, err := e.DB.W.ExecContext(ctx, `UPDATE contexts SET metadata_state = 'gone' WHERE id = ?`, s.id)
		return err
	}
	var out struct {
		Name   string          `json:"name"`
		Images []spotify.Image `json:"images"`
	}
	found, err := e.get(ctx, "/"+parts[1]+"s/"+parts[2], &out)
	if err != nil || !found || out.Name == "" {
		return e.failed(ctx, "contexts", s.id, found && out.Name != "", err)
	}
	_, err = e.DB.W.ExecContext(ctx, `UPDATE contexts SET name = ?, image_url = ?, metadata_state = 'full' WHERE id = ?`, out.Name, smallest(out.Images), s.id)
	return err
}
