// Package plays reads and corrects the recorded listening history.
package plays

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/catalog"
	"github.com/aurimasniekis/go-playhead/internal/changes"
	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/store"
)

// Service reads and corrects plays.
type Service struct {
	domain.Deps
	// MinPlay is the listening time from which a play counts (tracker.min_play).
	MinPlay time.Duration
	// MinListenedPercent is stats.min_listened_percent (see domain.CountedPlay).
	MinListenedPercent int
}

// DeviceRef names the device a play ran on.
type DeviceRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// Play is one listen.
type Play struct {
	ID          string           `json:"id"`
	Track       catalog.Track    `json:"track"`
	StartedAt   time.Time        `json:"started_at"`
	EndedAt     *time.Time       `json:"ended_at,omitempty" doc:"Absent while the track is still playing."`
	Open        bool             `json:"open" doc:"True for the play of the track that is loaded right now."`
	ListenedMS  int64            `json:"listened_ms" doc:"Time actually listened, without pauses."`
	DurationMS  int64            `json:"duration_ms" doc:"Length of the track."`
	Completed   bool             `json:"completed" doc:"Played to (nearly) the end."`
	Skipped     bool             `json:"skipped" doc:"Cut short by another track."`
	Uncertain   bool             `json:"uncertain" doc:"Timing or listened time is an estimate (the tracker missed part of it)."`
	Pauses      int              `json:"pauses"`
	Seeks       int              `json:"seeks"`
	Shuffle     *bool            `json:"shuffle,omitempty"`
	RepeatMode  string           `json:"repeat_mode,omitempty"`
	ReasonStart string           `json:"reason_start,omitempty"`
	EndReason   string           `json:"end_reason,omitempty"`
	Source      string           `json:"source" enum:"live,recent,import" doc:"live: seen by the tracker. recent: taken from Spotify's recently played list. import: from an uploaded history export."`
	Sources     []string         `json:"sources" doc:"Every origin that contributed to this play."`
	Device      *DeviceRef       `json:"device,omitempty"`
	Context     *catalog.Context `json:"context,omitempty"`
	Platform    string           `json:"platform,omitempty" doc:"From imported history."`
	Revision    int64            `json:"revision"`
	Short       bool             `json:"short" doc:"True for a short listen: a finished play listened to for less than stats.min_listened_percent of the track. Short plays are left out of the history and the statistics unless include_all is set. Not the counted of the Pulse events, which is about tracker.min_play."`
}

// Filter narrows a list of plays.
type Filter struct {
	From, To                                        *time.Time
	TrackID, ArtistID, AlbumID, ContextID, DeviceID string
	Source, Query                                   string
	MinListenedMS                                   int64
	// IncludeAll also lists the plays that do not count (short listens).
	IncludeAll bool
	Cursor     string
	Limit      int
}

// playCols are the columns of a play; short is the negation of the condition
// from domain.CountedPlay, selected as the column after revision.
func (s *Service) playCols() string {
	return playColsHead + "NOT " + domain.CountedPlay("p", s.MinListenedPercent) + playColsTail
}

const playColsHead = `p.id, p.started_at, p.ended_at, p.listened_ms, p.duration_ms, p.completed, p.skipped, p.uncertain, p.pauses, p.seeks, p.shuffle,
	p.repeat_mode, p.reason_start, p.end_reason, p.source, p.sources, p.platform, p.revision, `
const playColsTail = ` AS short,
	d.id, d.name, d.type, c.id, c.uri, c.type, c.name, ` + catalog.TrackCols

const playFrom = ` FROM plays p JOIN tracks t ON t.id = p.track_id` + catalog.TrackJoin + `
	LEFT JOIN devices d ON d.id = p.device_id LEFT JOIN contexts c ON c.id = p.context_id`

func scan(sc store.Scanner) (*Play, error) {
	p := &Play{}
	var started int64
	var ended sql.NullInt64
	var shuffle sql.NullBool
	var sources int
	var dID, dName, dType, cID, cURI, cType, cName sql.NullString
	dest, done := catalog.TrackDest(&p.Track)
	if err := sc.Scan(append([]any{&p.ID, &started, &ended, &p.ListenedMS, &p.DurationMS, &p.Completed, &p.Skipped, &p.Uncertain, &p.Pauses, &p.Seeks,
		&shuffle, &p.RepeatMode, &p.ReasonStart, &p.EndReason, &p.Source, &sources, &p.Platform, &p.Revision, &p.Short,
		&dID, &dName, &dType, &cID, &cURI, &cType, &cName}, dest...)...); err != nil {
		return nil, err
	}
	done()
	p.StartedAt = domain.FromMS(started)
	p.EndedAt = domain.FromNullMS(ended)
	p.Open = !ended.Valid
	if shuffle.Valid {
		p.Shuffle = &shuffle.Bool
	}
	p.Sources = []string{}
	for i, name := range []string{"live", "recent", "import"} {
		if sources&(1<<i) != 0 {
			p.Sources = append(p.Sources, name)
		}
	}
	if dID.Valid {
		p.Device = &DeviceRef{ID: dID.String, Name: dName.String, Type: dType.String}
	}
	if cID.Valid {
		p.Context = &catalog.Context{ID: cID.String, URI: cURI.String, Type: cType.String, Name: cName.String}
	}
	return p, nil
}

// CursorKey is the sort key of a play in a list (newest first).
func CursorKey(p *Play) string { return strconv.FormatInt(p.StartedAt.UnixMilli(), 10) + "|" + p.ID }

// List returns plays newest first, one more than the limit when there are more.
func (s *Service) List(ctx context.Context, f Filter) ([]*Play, error) {
	where, args := []string{"1 = 1"}, []any{}
	add := func(cond string, a ...any) { where, args = append(where, cond), append(args, a...) }
	if f.From != nil {
		add("p.started_at >= ?", f.From.UnixMilli())
	}
	if f.To != nil {
		add("p.started_at < ?", f.To.UnixMilli())
	}
	if f.TrackID != "" {
		add("p.track_id = ?", f.TrackID)
	}
	if f.ArtistID != "" {
		add("p.track_id IN (SELECT track_id FROM track_artists WHERE artist_id = ?)", f.ArtistID)
	}
	if f.AlbumID != "" {
		add("t.album_id = ?", f.AlbumID)
	}
	if f.ContextID != "" {
		add("p.context_id = ?", f.ContextID)
	}
	if f.DeviceID != "" {
		add("p.device_id = ?", f.DeviceID)
	}
	if f.Source != "" {
		add("p.source = ?", f.Source)
	}
	if !f.IncludeAll {
		add(domain.CountedPlay("p", s.MinListenedPercent))
	}
	if f.MinListenedMS > 0 {
		add("p.listened_ms >= ?", f.MinListenedMS)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
		add(`(t.name LIKE ? ESCAPE '\' OR t.artist_names LIKE ? ESCAPE '\' OR al.name LIKE ? ESCAPE '\')`, like, like, like)
	}
	if f.Cursor != "" {
		at, id, ok := strings.Cut(f.Cursor, "|")
		ms, err := strconv.ParseInt(at, 10, 64)
		if !ok || err != nil {
			return nil, domain.Invalid("cursor", "malformed cursor")
		}
		add("(p.started_at < ? OR (p.started_at = ? AND p.id < ?))", ms, ms, id)
	}
	//nolint:gosec // G202: the pieces are fixed text chosen by a switch; every value is a placeholder
	rows, err := s.DB.R.QueryContext(ctx, `SELECT `+s.playCols()+playFrom+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY p.started_at DESC, p.id DESC LIMIT ?`, append(args, f.Limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Play{}
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Get returns one play with the track's artists.
func (s *Service) Get(ctx context.Context, id string) (*Play, error) {
	p, err := scan(s.DB.R.QueryRowContext(ctx, `SELECT `+s.playCols()+playFrom+` WHERE p.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("play")
	}
	if err != nil {
		return nil, err
	}
	p.Track.Artists, err = catalog.TrackArtists(ctx, s.DB.R, p.Track.ID)
	return p, err
}

// Delete removes a play from the history. The open play cannot be deleted:
// the tracker is still writing it.
func (s *Service) Delete(ctx context.Context, id string, revision int64) error {
	return s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		var rev int64
		var ended sql.NullInt64
		var uri, name string
		var started int64
		err := tx.QueryRowContext(ctx, `SELECT p.revision, p.ended_at, p.started_at, t.spotify_uri, t.name FROM plays p JOIN tracks t ON t.id = p.track_id
			WHERE p.id = ?`, id).Scan(&rev, &ended, &started, &uri, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFound("play")
		}
		if err != nil {
			return err
		}
		if !ended.Valid {
			return domain.Conflict("this play is still open; delete it after the track has ended")
		}
		if err := domain.CheckRevision(revision, rev); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM plays WHERE id = ?`, id); err != nil {
			return err
		}
		if err := domain.Audit(ctx, tx, now, "play.delete", "play", id, map[string]any{"track": name, "uri": uri,
			"started_at": domain.FromMS(started).Format(time.RFC3339)}); err != nil {
			return err
		}
		return changes.Record(ctx, tx, now, changes.Change{Kind: changes.KindPlay, ID: id, Action: changes.Deleted})
	})
}

// Totals summarise the plays of one track, artist or album.
type Totals struct {
	Plays         int64      `json:"plays" doc:"Plays of at least 30 seconds."`
	ListenedMS    int64      `json:"listened_ms"`
	FirstPlayedAt *time.Time `json:"first_played_at,omitempty"`
	LastPlayedAt  *time.Time `json:"last_played_at,omitempty"`
}

// counted is the condition that leaves short listens out unless all is set.
func (s *Service) counted(all bool) string {
	if all {
		return domain.CountedPlay("p", 0)
	}
	return domain.CountedPlay("p", s.MinListenedPercent)
}

func (s *Service) totals(ctx context.Context, cond string, arg any, all bool) (Totals, error) {
	var t Totals
	var first, last sql.NullInt64
	err := s.DB.R.QueryRowContext(ctx, `SELECT coalesce(sum(p.listened_ms >= ?), 0), coalesce(sum(p.listened_ms), 0), min(p.started_at), max(p.started_at)
		FROM plays p JOIN tracks t ON t.id = p.track_id WHERE `+cond+" AND "+s.counted(all), s.MinPlay.Milliseconds(), arg).Scan(&t.Plays, &t.ListenedMS, &first, &last)
	t.FirstPlayedAt, t.LastPlayedAt = domain.FromNullMS(first), domain.FromNullMS(last)
	return t, err
}

// TrackDetail is a track with its listening totals.
type TrackDetail struct {
	catalog.Track
	Totals Totals `json:"totals"`
}

// Track returns a track and how much it was played.
func (s *Service) Track(ctx context.Context, id string, all bool) (*TrackDetail, error) {
	t, err := catalog.GetTrack(ctx, s.DB.R, id)
	if err != nil {
		return nil, err
	}
	tot, err := s.totals(ctx, "p.track_id = ?", id, all)
	return &TrackDetail{Track: *t, Totals: tot}, err
}

// TrackCount is a track with a play count.
type TrackCount struct {
	catalog.Track
	Plays      int64 `json:"plays"`
	ListenedMS int64 `json:"listened_ms"`
}

func (s *Service) topTracks(ctx context.Context, cond string, arg any, all bool) ([]TrackCount, error) {
	//nolint:gosec // G202: cond is fixed text from the callers; every value is a placeholder
	rows, err := s.DB.R.QueryContext(ctx, `SELECT `+catalog.TrackCols+`, coalesce(sum(p.listened_ms >= ?), 0) AS n, coalesce(sum(p.listened_ms), 0)
		FROM tracks t`+catalog.TrackJoin+` LEFT JOIN plays p ON p.track_id = t.id AND `+s.counted(all)+` WHERE `+cond+`
		GROUP BY t.id ORDER BY n DESC, t.disc_number, t.track_number, t.name LIMIT 100`, s.MinPlay.Milliseconds(), arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrackCount{}
	for rows.Next() {
		var tc TrackCount
		dest, done := catalog.TrackDest(&tc.Track)
		if err := rows.Scan(append(dest, &tc.Plays, &tc.ListenedMS)...); err != nil {
			return nil, err
		}
		done()
		out = append(out, tc)
	}
	return out, rows.Err()
}

// ArtistDetail is an artist with listening totals and their most played tracks.
type ArtistDetail struct {
	ID       string       `json:"id"`
	URI      string       `json:"uri" doc:"Spotify URI."`
	Name     string       `json:"name"`
	ImageURL string       `json:"image_url,omitempty"`
	Totals   Totals       `json:"totals"`
	Tracks   []TrackCount `json:"tracks" doc:"The artist's tracks that were played, most played first (at most 100)."`
}

// Artist returns an artist and how much they were played.
func (s *Service) Artist(ctx context.Context, id string, all bool) (*ArtistDetail, error) {
	a := &ArtistDetail{}
	err := s.DB.R.QueryRowContext(ctx, `SELECT id, spotify_uri, name, image_url FROM artists WHERE id = ?`, id).Scan(&a.ID, &a.URI, &a.Name, &a.ImageURL)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("artist")
	}
	if err != nil {
		return nil, err
	}
	const cond = "t.id IN (SELECT track_id FROM track_artists WHERE artist_id = ?)"
	if a.Totals, err = s.totals(ctx, cond, id, all); err != nil {
		return nil, err
	}
	a.Tracks, err = s.topTracks(ctx, cond, id, all)
	return a, err
}

// AlbumDetail is an album (or show) with listening totals and its played tracks.
type AlbumDetail struct {
	catalog.AlbumRef
	ArtistNames string       `json:"artist_names"`
	TotalTracks int          `json:"total_tracks,omitempty"`
	Totals      Totals       `json:"totals"`
	Tracks      []TrackCount `json:"tracks" doc:"The album's tracks PlayHead knows, most played first (at most 100)."`
}

// Album returns an album and how much it was played.
func (s *Service) Album(ctx context.Context, id string, all bool) (*AlbumDetail, error) {
	a := &AlbumDetail{}
	err := s.DB.R.QueryRowContext(ctx, `SELECT id, spotify_uri, kind, name, image_url, image_url_small, release_date, artist_names, total_tracks
		FROM albums WHERE id = ?`, id).Scan(&a.ID, &a.URI, &a.Kind, &a.Name, &a.ImageURL, &a.ImageURLSmall, &a.ReleaseDate, &a.ArtistNames, &a.TotalTracks)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFound("album")
	}
	if err != nil {
		return nil, err
	}
	if a.Totals, err = s.totals(ctx, "t.album_id = ?", id, all); err != nil {
		return nil, err
	}
	a.Tracks, err = s.topTracks(ctx, "t.album_id = ?", id, all)
	return a, err
}
