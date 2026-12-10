// Package changes records the change feed behind GET /api/v1/watch and fans
// out "something changed" notifications to live subscribers.
//
// A change row is written in the same transaction as the change it describes.
// After the transaction commits, the writer calls Hub.Notify; subscribers then
// read the new rows from the database, filtered by what their principal may
// see. Subscribers also poll, so changes written by another process (the CLI)
// still arrive, only later.
package changes

import (
	"context"
	"sync"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/store"
)

// Kinds and actions. The column checks only the grammar (lowercase letters
// and _, up to 32 characters).
const (
	KindPlayback = "playback" // the playback state changed (track, status, device, seek)
	KindPlay     = "play"     // a play was opened, closed, merged or deleted
	KindSpotify  = "spotify"  // the Spotify connection changed
	KindTracker  = "tracker"  // the tracker was paused, resumed or changed health
	KindImport   = "import"   // a history import progressed

	Created = "created"
	Updated = "updated"
	Deleted = "deleted"
)

// Change is one feed entry.
type Change struct {
	Seq    int64     `json:"seq"`
	Kind   string    `json:"kind"`
	ID     string    `json:"id"`
	Action string    `json:"action"`
	At     time.Time `json:"at"`
	// OwnerID and Household decide who is told: everyone when OwnerID is
	// empty or Household is true, otherwise only the owner.
	OwnerID   string `json:"-"`
	Household bool   `json:"-"`
}

// Record appends a change in the caller's transaction.
func Record(ctx context.Context, ex store.Execer, now time.Time, c Change) error {
	vis := "private"
	if c.Household {
		vis = "household"
	}
	var owner any
	if c.OwnerID != "" {
		owner = c.OwnerID
	}
	_, err := ex.ExecContext(ctx, `INSERT INTO changes(kind, id, action, at, owner_id, visibility) VALUES (?, ?, ?, ?, ?, ?)`,
		c.Kind, c.ID, c.Action, now.UnixMilli(), owner, vis)
	return err
}

// Visible returns changes after seq that userID may see, oldest first.
func Visible(ctx context.Context, q store.Execer, userID string, after int64, limit int) ([]Change, error) {
	return store.Query(ctx, q, func(sc store.Scanner) (Change, error) {
		var c Change
		var at int64
		err := sc.Scan(&c.Seq, &c.Kind, &c.ID, &c.Action, &at)
		c.At = time.UnixMilli(at).UTC()
		return c, err
	}, `SELECT seq, kind, id, action, at FROM changes
		WHERE seq > ? AND (owner_id IS NULL OR owner_id = ? OR visibility = 'household')
		ORDER BY seq LIMIT ?`, after, userID, limit)
}

// Bounds returns the oldest and newest retained sequence numbers (0, 0 when empty).
func Bounds(ctx context.Context, q store.Execer) (oldest, newest int64, err error) {
	err = q.QueryRowContext(ctx, `SELECT coalesce(min(seq), 0), coalesce(max(seq), 0) FROM changes`).Scan(&oldest, &newest)
	if err == nil && newest == 0 {
		// AUTOINCREMENT keeps counting after rows are pruned.
		var seq int64
		if e := q.QueryRowContext(ctx, `SELECT coalesce((SELECT seq FROM sqlite_sequence WHERE name = 'changes'), 0)`).Scan(&seq); e == nil {
			oldest, newest = seq+1, seq
		}
	}
	return oldest, newest, err
}

// Prune deletes changes older than the cutoff.
func Prune(ctx context.Context, ex store.Execer, before time.Time) error {
	_, err := ex.ExecContext(ctx, `DELETE FROM changes WHERE at < ?`, before.UnixMilli())
	return err
}

// Hub broadcasts commit notifications to subscribers.
type Hub struct {
	mu     sync.Mutex
	subs   map[chan struct{}]struct{}
	closed chan struct{}
	once   sync.Once
}

// NewHub returns an open hub.
func NewHub() *Hub {
	return &Hub{subs: map[chan struct{}]struct{}{}, closed: make(chan struct{})}
}

// Subscribe returns a channel that receives a value after each commit (at
// most one pending), and a function to unsubscribe.
func (h *Hub) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// Notify wakes every subscriber without blocking.
func (h *Hub) Notify() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Done is closed when the hub shuts down; streams end then.
func (h *Hub) Done() <-chan struct{} { return h.closed }

// Close ends every stream (server shutdown).
func (h *Hub) Close() { h.once.Do(func() { close(h.closed) }) }
