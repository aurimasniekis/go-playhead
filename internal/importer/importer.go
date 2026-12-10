package importer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/catalog"
	"github.com/aurimasniekis/go-playhead/internal/changes"
	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/platform/ids"
	"github.com/aurimasniekis/go-playhead/internal/tracker"
)

// Batch statuses.
const (
	Queued    = "queued"
	Running   = "running"
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// chunkRows is how many rows one transaction handles.
const chunkRows = 2000

// minPlayed drops rows that are not a listen (Spotify logs zero-length ones).
const minPlayedMS = 1000

// Service imports history exports.
type Service struct {
	domain.Deps
	// Dir holds uploaded exports until they are imported.
	Dir string
	// MaxBytes bounds one upload.
	MaxBytes int64
	// RecordPrivate imports rows marked incognito.
	RecordPrivate bool
	Log           *slog.Logger

	run  sync.Mutex // one batch at a time
	wake chan struct{}
	once sync.Once
}

func (s *Service) init() { s.once.Do(func() { s.wake = make(chan struct{}, 1) }) }

// Batch is one uploaded export.
type Batch struct {
	ID            string     `json:"id"`
	Filename      string     `json:"filename"`
	SizeBytes     int64      `json:"size_bytes"`
	Status        string     `json:"status" enum:"queued,running,done,failed,cancelled"`
	RowsTotal     int64      `json:"rows_total"`
	RowsDone      int64      `json:"rows_done" doc:"Rows handled so far."`
	RowsInserted  int64      `json:"rows_inserted" doc:"New plays."`
	RowsMerged    int64      `json:"rows_merged" doc:"Rows that matched a play PlayHead had already recorded."`
	RowsDuplicate int64      `json:"rows_duplicate" doc:"Rows already imported before."`
	RowsSkipped   int64      `json:"rows_skipped" doc:"Rows without a track, shorter than a second, or from a private session."`
	FirstAt       *time.Time `json:"first_at,omitempty" doc:"Earliest stream in the export."`
	LastAt        *time.Time `json:"last_at,omitempty" doc:"Latest stream in the export."`
	Error         string     `json:"error,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	Revision      int64      `json:"revision"`
}

const batchCols = `id, filename, size_bytes, status, rows_total, rows_done, rows_inserted, rows_merged, rows_duplicate, rows_skipped,
	first_ts, last_ts, error, created_at, started_at, finished_at, revision`

func scanBatch(sc interface{ Scan(...any) error }) (*Batch, error) {
	b := &Batch{}
	var first, last, started, finished sql.NullInt64
	var created int64
	if err := sc.Scan(&b.ID, &b.Filename, &b.SizeBytes, &b.Status, &b.RowsTotal, &b.RowsDone, &b.RowsInserted, &b.RowsMerged, &b.RowsDuplicate,
		&b.RowsSkipped, &first, &last, &b.Error, &created, &started, &finished, &b.Revision); err != nil {
		return nil, err
	}
	b.FirstAt, b.LastAt, b.StartedAt, b.FinishedAt = domain.FromNullMS(first), domain.FromNullMS(last), domain.FromNullMS(started), domain.FromNullMS(finished)
	b.CreatedAt = domain.FromMS(created)
	return b, nil
}

// List returns the imports, newest first.
func (s *Service) List(ctx context.Context) ([]*Batch, error) {
	rows, err := s.DB.R.QueryContext(ctx, `SELECT `+batchCols+` FROM import_batches ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Batch{}
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Get returns one import.
func (s *Service) Get(ctx context.Context, id string) (*Batch, error) {
	b, err := scanBatch(s.DB.R.QueryRowContext(ctx, `SELECT `+batchCols+` FROM import_batches WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("import")
	}
	return b, err
}

func (s *Service) file(id string) string { return filepath.Join(s.Dir, id+".upload") }

// Upload stores an export and queues it. The file is read once to check its
// format and count its rows before anything is recorded.
func (s *Service) Upload(ctx context.Context, filename string, body io.Reader) (*Batch, error) {
	s.init()
	filename = strings.TrimSpace(filepath.Base(strings.ReplaceAll(filename, `\`, "/")))
	if filename == "" || filename == "." || filename == "/" {
		filename = "export"
	}
	if len(filename) > 200 {
		filename = filename[:200]
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	id := ids.NewAt(ids.Import, now)
	tmp, err := os.OpenFile(s.file(id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: path built from a generated id
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(s.file(id))
		}
	}()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(body, s.MaxBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if size > s.MaxBytes {
		return nil, domain.Invalid("file", "the file is larger than the limit of %d MiB (import.max_upload_bytes)", s.MaxBytes>>20)
	}
	if size == 0 {
		return nil, domain.Invalid("file", "the file is empty")
	}
	var total int64
	var first, last time.Time
	err = eachRow(s.file(id), func(_ int, r *Row) error {
		total++
		if t, ok := r.End(); ok {
			if first.IsZero() || t.Before(first) {
				first = t
			}
			if t.After(last) {
				last = t
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, ErrFormat):
		return nil, domain.Invalid("file", "this is not a Spotify extended streaming history: upload the zip Spotify sent, or one of its Streaming_History_Audio_*.json files")
	case err != nil:
		return nil, domain.Invalid("file", "%s", err.Error())
	case total == 0 || last.IsZero():
		return nil, domain.Invalid("file", "the export contains no streams")
	}
	sum := hex.EncodeToString(h.Sum(nil))
	err = s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		var old, status string
		err := tx.QueryRowContext(ctx, `SELECT id, status FROM import_batches WHERE sha256 = ?`, sum).Scan(&old, &status)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		case status == Failed || status == Cancelled:
			// A failed or cancelled attempt is replaced; its rows stay and are
			// recognised as duplicates.
			if _, err := tx.ExecContext(ctx, `DELETE FROM import_batches WHERE id = ?`, old); err != nil {
				return err
			}
		default:
			return domain.Conflict("this file was already uploaded")
		}
		var by any
		if p := auth.FromContext(ctx); p.UserID != "" {
			by = p.UserID
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO import_batches(id, filename, sha256, size_bytes, status, rows_total, first_ts, last_ts, created_by, created_at)
			VALUES (?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?)`, id, filename, sum, size, total, first.UnixMilli(), last.UnixMilli(), by, now.UnixMilli()); err != nil {
			return err
		}
		if err := domain.Audit(ctx, tx, now, "import.create", "import", id, map[string]any{"filename": filename, "rows": total}); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindImport, ID: id, Action: changes.Created})
	})
	if err != nil {
		return nil, err
	}
	keep = true
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return s.Get(ctx, id)
}

// Cancel stops a queued or running import. Rows already imported stay.
func (s *Service) Cancel(ctx context.Context, id string) (*Batch, error) {
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		res, err := tx.ExecContext(ctx, `UPDATE import_batches SET status = 'cancelled', finished_at = ?, revision = revision + 1
			WHERE id = ? AND status IN ('queued', 'running')`, now.UnixMilli(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var one int
			if err := tx.QueryRowContext(ctx, `SELECT 1 FROM import_batches WHERE id = ?`, id).Scan(&one); errors.Is(err, sql.ErrNoRows) {
				return domain.NotFound("import")
			}
			return domain.Conflict("this import has already finished")
		}
		if err := domain.Audit(ctx, tx, now, "import.cancel", "import", id, nil); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindImport, ID: id, Action: changes.Updated})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Delete removes an import and the plays that came only from it. Plays that
// PlayHead also recorded itself are kept and lose the import's details.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.run.Lock() // not while this batch is being written
	defer s.run.Unlock()
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		var filename string
		if err := tx.QueryRowContext(ctx, `SELECT filename FROM import_batches WHERE id = ?`, id).Scan(&filename); errors.Is(err, sql.ErrNoRows) {
			return domain.NotFound("import")
		} else if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM plays WHERE import_batch_id = ? AND sources = ?`, id, tracker.SourceImport)
		if err != nil {
			return err
		}
		removed, _ := res.RowsAffected()
		if _, err := tx.ExecContext(ctx, `UPDATE plays SET sources = sources & ~?, import_key = NULL, import_batch_id = NULL, platform = '', conn_country = '',
			offline = NULL, incognito = NULL, updated_at = ?, revision = revision + 1 WHERE import_batch_id = ?`, tracker.SourceImport, now.UnixMilli(), id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM import_batches WHERE id = ?`, id); err != nil {
			return err
		}
		if err := domain.Audit(ctx, tx, now, "import.delete", "import", id, map[string]any{"filename": filename, "plays_removed": removed}); err != nil {
			return err
		}
		if err := changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindPlay, ID: "import", Action: changes.Deleted}); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindImport, ID: id, Action: changes.Deleted})
	})
	if err == nil {
		_ = os.Remove(s.file(id))
	}
	return err
}

// Run processes queued imports until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.init()
	for {
		if err := s.ProcessAll(ctx); err != nil && ctx.Err() == nil {
			s.Log.WarnContext(ctx, "import.failed", "err", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-s.Clock.After(time.Minute):
		}
	}
}

// ProcessAll imports every queued batch, and continues batches a restart
// interrupted.
func (s *Service) ProcessAll(ctx context.Context) error {
	for ctx.Err() == nil {
		var id string
		err := s.DB.R.QueryRowContext(ctx, `SELECT id FROM import_batches WHERE status IN ('queued', 'running') ORDER BY created_at, id LIMIT 1`).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.process(ctx, id); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (s *Service) finish(ctx context.Context, id, status, problem string) error {
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		if _, err := tx.ExecContext(ctx, `UPDATE import_batches SET status = ?, error = ?, finished_at = ?, revision = revision + 1
			WHERE id = ? AND status IN ('queued', 'running')`, status, problem, now.UnixMilli(), id); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindImport, ID: id, Action: changes.Updated})
	})
	if err == nil {
		_ = os.Remove(s.file(id))
	}
	return err
}

// process imports one batch in chunks, each in its own transaction, from the
// row where an earlier attempt stopped.
func (s *Service) process(ctx context.Context, id string) error {
	s.run.Lock()
	defer s.run.Unlock()
	b, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if b.Status != Queued && b.Status != Running {
		return nil
	}
	if _, err := s.DB.W.ExecContext(ctx, `UPDATE import_batches SET status = 'running', started_at = coalesce(started_at, ?) WHERE id = ? AND status IN ('queued', 'running')`,
		s.Clock.Now().UnixMilli(), id); err != nil {
		return err
	}
	skip := int(b.RowsDone)
	chunk := make([]Row, 0, chunkRows)
	flush := func() error {
		if len(chunk) == 0 {
			return nil
		}
		cont, err := s.apply(ctx, id, chunk)
		chunk = chunk[:0]
		if err != nil {
			return err
		}
		if !cont {
			return errStop
		}
		return ctx.Err()
	}
	err = eachRow(s.file(id), func(i int, r *Row) error {
		if i < skip {
			return nil
		}
		chunk = append(chunk, *r)
		if len(chunk) == chunkRows {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	switch {
	case errors.Is(err, errStop): // cancelled
		_ = os.Remove(s.file(id))
		return nil
	case ctx.Err() != nil:
		return ctx.Err() // shutting down: continue after the restart
	case err != nil:
		s.Log.WarnContext(ctx, "import.batch_failed", "import", id, "err", err.Error())
		problem := "the import could not be completed"
		if errors.Is(err, os.ErrNotExist) {
			problem = "the uploaded file is gone; upload it again"
		}
		return s.finish(ctx, id, Failed, problem)
	}
	return s.finish(ctx, id, Done, "")
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func nullBool(p *bool) any {
	if p == nil {
		return nil
	}
	return *p
}

// apply imports one chunk. It reports false when the batch was cancelled.
func (s *Service) apply(ctx context.Context, id string, rows []Row) (bool, error) {
	cont := true
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM import_batches WHERE id = ?`, id).Scan(&status); err != nil {
			return err
		}
		if status != Running {
			cont = false
			return nil
		}
		var inserted, merged, dup, skipped int64
		tracks := map[string]string{} // URI -> track id, for this chunk
		for i := range rows {
			r := &rows[i]
			uri := r.URI()
			end, ok := r.End()
			if uri == "" || !ok || r.MSPlayed < minPlayedMS || (r.Incognito != nil && *r.Incognito && !s.RecordPrivate) ||
				!strings.HasPrefix(uri, "spotify:") {
				skipped++
				continue
			}
			sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%d", r.TS, uri, r.MSPlayed))
			key := hex.EncodeToString(sum[:16])
			var one int
			err := tx.QueryRowContext(ctx, `SELECT 1 FROM plays WHERE import_key = ?`, key).Scan(&one)
			if err == nil {
				dup++
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			trackID, ok := tracks[uri]
			if !ok {
				if trackID, err = stubTrack(ctx, tx, now, r); err != nil {
					return err
				}
				tracks[uri] = trackID
			}
			endMS := end.UnixMilli()
			startMS := endMS - r.MSPlayed
			slack := tracker.MatchSlack.Milliseconds()
			var playID string
			err = tx.QueryRowContext(ctx, `SELECT id FROM plays WHERE track_id = ? AND import_key IS NULL AND ended_at IS NOT NULL
					AND started_at <= ? AND ended_at >= ? ORDER BY abs(ended_at - ?) LIMIT 1`, trackID, endMS+slack, startMS-slack, endMS).Scan(&playID)
			switch {
			case err == nil:
				// Spotify's own count of the listening time is the best one.
				if _, err := tx.ExecContext(ctx, `UPDATE plays SET import_key = ?, import_batch_id = ?, sources = sources | ?, listened_ms = ?,
						uncertain = 0, platform = ?, conn_country = ?, offline = ?, incognito = ?, updated_at = ?, revision = revision + 1 WHERE id = ?`,
					key, id, tracker.SourceImport, r.MSPlayed, cut(str(r.Platform), 100), cut(str(r.Country), 8), nullBool(r.Offline),
					nullBool(r.Incognito), now.UnixMilli(), playID); err != nil {
					return err
				}
				merged++
				continue
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
			reasonEnd := cut(str(r.ReasonEnd), 32)
			completed := reasonEnd == "trackdone"
			skippedPlay := !completed && ((r.Skipped != nil && *r.Skipped) || reasonEnd == "fwdbtn")
			if _, err := tx.ExecContext(ctx, `INSERT INTO plays(id, track_id, started_at, ended_at, last_seen_at, listened_ms, duration_ms, shuffle,
					reason_start, end_reason, completed, skipped, source, sources, import_batch_id, import_key, platform, conn_country, offline, incognito,
					created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, coalesce((SELECT duration_ms FROM tracks WHERE id = ?), 0), ?, ?, ?, ?, ?, 'import', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				ids.NewAt(ids.Play, end), trackID, startMS, endMS, endMS, r.MSPlayed, trackID, nullBool(r.Shuffle), cut(str(r.ReasonStart), 32), reasonEnd,
				completed, skippedPlay, tracker.SourceImport, id, key, cut(str(r.Platform), 100), cut(str(r.Country), 8), nullBool(r.Offline),
				nullBool(r.Incognito), now.UnixMilli(), now.UnixMilli()); err != nil {
				return err
			}
			if err := catalog.MarkFirstPlayed(ctx, tx, trackID, time.UnixMilli(startMS)); err != nil {
				return err
			}
			inserted++
		}
		if _, err := tx.ExecContext(ctx, `UPDATE import_batches SET rows_done = rows_done + ?, rows_inserted = rows_inserted + ?, rows_merged = rows_merged + ?,
			rows_duplicate = rows_duplicate + ?, rows_skipped = rows_skipped + ?, revision = revision + 1 WHERE id = ?`,
			len(rows), inserted, merged, dup, skipped, id); err != nil {
			return err
		}
		if inserted+merged > 0 {
			if err := changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindPlay, ID: "import", Action: changes.Created}); err != nil {
				return err
			}
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindImport, ID: id, Action: changes.Updated})
	})
	return cont, err
}

// stubTrack returns the id of the row's track, creating it (with its artist
// and album, by name) when PlayHead has not seen it. The enrichment job
// completes such rows from Spotify later.
func stubTrack(ctx context.Context, tx *sql.Tx, now time.Time, r *Row) (string, error) {
	uri := r.URI()
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM tracks WHERE spotify_uri = ?`, uri).Scan(&id)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	kind, name, artist, album := catalog.KindTrack, str(r.TrackName), str(r.ArtistName), str(r.AlbumName)
	if strings.HasPrefix(uri, "spotify:episode:") {
		kind, name, artist, album = catalog.KindEpisode, str(r.EpisodeName), str(r.ShowName), str(r.ShowName)
	}
	if name == "" {
		name = "Unknown track"
	}
	ms := now.UnixMilli()
	var albumID any
	if album != "" {
		albumKind := "album"
		if kind == catalog.KindEpisode {
			albumKind = "show"
		}
		var aid string
		if err := tx.QueryRowContext(ctx, `INSERT INTO albums(id, spotify_uri, kind, name, artist_names, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(spotify_uri) DO UPDATE SET updated_at = excluded.updated_at RETURNING id`,
			ids.NewAt(ids.Album, now), "stub:album:"+strings.ToLower(artist)+"|"+strings.ToLower(album), albumKind, album, artist, ms, ms).Scan(&aid); err != nil {
			return "", err
		}
		albumID = aid
	}
	id = ids.NewAt(ids.Track, now)
	if _, err := tx.ExecContext(ctx, `INSERT INTO tracks(id, spotify_uri, spotify_id, kind, name, album_id, artist_names, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, uri, catalog.IDFromURI(uri), kind, name, albumID, artist, ms, ms); err != nil {
		return "", err
	}
	if artist != "" && kind == catalog.KindTrack {
		var arID string
		if err := tx.QueryRowContext(ctx, `INSERT INTO artists(id, spotify_uri, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(spotify_uri) DO UPDATE SET updated_at = excluded.updated_at RETURNING id`,
			ids.NewAt(ids.Artist, now), "stub:artist:"+strings.ToLower(artist), artist, ms, ms).Scan(&arID); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO track_artists(track_id, artist_id, position) VALUES (?, ?, 0)`, id, arID); err != nil {
			return "", err
		}
	}
	return id, nil
}
