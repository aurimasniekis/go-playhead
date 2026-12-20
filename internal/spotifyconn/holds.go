package spotifyconn

import (
	"context"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Holds reads the rate-limit holds kept by SaveHold, by lane. Holds that have
// ended are returned too (their strikes still set the next back-off).
func (s *Service) Holds(ctx context.Context) (map[spotify.Lane]spotify.Hold, error) {
	rows, err := s.DB.R.QueryContext(ctx, `SELECT lane, until_at, strikes FROM spotify_holds`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[spotify.Lane]spotify.Hold{}
	for rows.Next() {
		var (
			lane    string
			until   int64
			strikes int
		)
		if err := rows.Scan(&lane, &until, &strikes); err != nil {
			return nil, err
		}
		for _, l := range spotify.Lanes {
			if l.String() == lane {
				out[l] = spotify.Hold{Until: time.UnixMilli(until).UTC(), Strikes: strikes}
			}
		}
	}
	return out, rows.Err()
}

// ClearHolds forgets every kept hold and returns how many lanes had one that was
// still running or had strikes. A running PlayHead keeps its holds in memory and
// would save them again, so stop it first.
func (s *Service) ClearHolds(ctx context.Context) (int, error) {
	var n int
	if err := s.DB.W.QueryRowContext(ctx, `SELECT count(*) FROM spotify_holds WHERE until_at > ? OR strikes > 0`, s.Clock.Now().UnixMilli()).Scan(&n); err != nil {
		return 0, err
	}
	if _, err := s.DB.W.ExecContext(ctx, `DELETE FROM spotify_holds`); err != nil {
		return 0, err
	}
	return n, nil
}

// SaveHold keeps a lane's hold (spotify.Client.OnHold).
func (s *Service) SaveHold(ctx context.Context, lane spotify.Lane, h spotify.Hold) error {
	var until int64
	if !h.Until.IsZero() {
		until = h.Until.UnixMilli()
	}
	_, err := s.DB.W.ExecContext(ctx, `INSERT INTO spotify_holds(lane, until_at, strikes, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(lane) DO UPDATE SET until_at = excluded.until_at, strikes = excluded.strikes,
			updated_at = excluded.updated_at, revision = revision + 1`, lane.String(), until, h.Strikes, s.Clock.Now().UnixMilli())
	return err
}
