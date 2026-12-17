// Package library finds changes to the connected account's liked songs and
// playlists and publishes them as events. Spotify has no webhooks, so it keeps
// a baseline (what it last saw) and compares Spotify's lists with it: changes
// made through PlayHead are published at once, the rest are found by a
// periodic check that makes at most one Spotify call per step on the
// background lane. The first check after an account is connected only takes
// the baseline and publishes nothing.
package library

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Client is the part of the Spotify client the library check uses.
type Client interface {
	SavedTracks(ctx context.Context, lane spotify.Lane, limit, offset int) (*spotify.Paging[spotify.SavedTrack], error)
	LibraryContains(ctx context.Context, lane spotify.Lane, uris []string) ([]bool, error)
	MyPlaylists(ctx context.Context, lane spotify.Lane, limit, offset int) (*spotify.Paging[*spotify.Playlist], error)
	PlaylistItems(ctx context.Context, lane spotify.Lane, id string, limit, offset int) (*spotify.Paging[spotify.PlaylistItem], error)
	Playlist(ctx context.Context, lane spotify.Lane, id string) (*spotify.Playlist, error)
}

// Which playlists' items are compared.
const (
	PlaylistsOff   = "off"
	PlaylistsOwned = "owned"
	PlaylistsAll   = "all"
)

// Options configure the library check.
type Options struct {
	// Enabled turns the check and the events on (they also need the event
	// recorder to be enabled).
	Enabled bool
	// Interval is how often a check starts.
	Interval time.Duration
	// Playlists is off, owned (owned or collaborative) or all.
	Playlists string
	// PageSize is the page size of list reads (default 50, Spotify's most).
	PageSize int
}

const (
	// maxHeadPages bounds the pages read from the top of the liked songs
	// before the check reads the whole list instead.
	maxHeadPages = 4
	// maxAttempts bounds re-reads of a list that changed while it was read.
	maxAttempts = 3
	// containsBatch is how many URIs one library contains call checks.
	containsBatch = 40
)

var (
	// errRestart: the list changed through PlayHead while it was being read.
	errRestart = errors.New("library: list changed while read")
	// errBusy: a change through PlayHead is in flight (sent or being
	// sent to Spotify, its event not yet written): what the check read may
	// or may not include it, so nothing is committed now.
	errBusy = errors.New("library: a change is in flight")
	// errShort: Spotify answered a contains call with fewer answers than asked.
	errShort = errors.New("library: short answer")
)

// Syncer runs the library check. Step is called by a job; the hook methods
// (hook.go) are called by the player service.
type Syncer struct {
	domain.Deps
	Client Client
	Opts   Options
	Log    *slog.Logger

	mu        sync.Mutex // one step at a time
	cyc       *cycle
	lastStart time.Time
	kicked    atomic.Bool

	gmu  sync.Mutex
	gens map[string]int64
	busy map[string]int // changes through PlayHead in flight, by key

	// unread: playlists whose items Spotify refused to give (403 or 404),
	// not asked for again until their snapshot changes or a day passes.
	unread map[string]unreadable
}

// unreadable is a playlist whose items cannot be read.
type unreadable struct {
	snapshot string
	at       time.Time
}

// unreadableRetry is how long an unreadable playlist is left alone.
const unreadableRetry = 24 * time.Hour

// Active reports whether the check runs: it is enabled and events are on.
func (s *Syncer) Active() bool {
	return s != nil && s.Opts.Enabled && s.Events != nil && s.Events.Enabled
}

// Kick makes the next step start a check (after the one running).
func (s *Syncer) Kick() { s.kicked.Store(true) }

func (s *Syncer) pageSize() int {
	if s.Opts.PageSize > 0 {
		return s.Opts.PageSize
	}
	return 50
}

// Keys of the lists a PlayHead change can make stale while they are read.
const keyLiked, keyPlaylists = "liked", "playlists"

func keyPlaylist(id string) string { return "playlist:" + id }

// bump marks a list as changed through PlayHead: a read of it that started
// before is not committed.
func (s *Syncer) bump(key string) {
	s.gmu.Lock()
	defer s.gmu.Unlock()
	if s.gens == nil {
		s.gens = map[string]int64{}
	}
	s.gens[key]++
}

// hold marks changes through PlayHead as in flight on the keys, from before
// the write is sent to Spotify until its event is written (or it failed).
// While one is in flight a check commits nothing for the key, and a read
// that started meanwhile is read again after: either way the check never
// compares Spotify's lists with a baseline that the change has not reached.
// The returned function ends it; it is safe to call more than once.
func (s *Syncer) hold(keys ...string) func() {
	s.gmu.Lock()
	if s.gens == nil {
		s.gens, s.busy = map[string]int64{}, map[string]int{}
	}
	if s.busy == nil {
		s.busy = map[string]int{}
	}
	for _, k := range keys {
		s.gens[k]++
		s.busy[k]++
	}
	s.gmu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.gmu.Lock()
			defer s.gmu.Unlock()
			for _, k := range keys {
				s.gens[k]++
				s.busy[k]--
			}
		})
	}
}

// check says whether what was read at gen may be committed: errBusy while a
// change through PlayHead is in flight, errRestart when one happened since.
func (s *Syncer) check(key string, gen int64) error {
	s.gmu.Lock()
	defer s.gmu.Unlock()
	switch {
	case s.busy[key] > 0:
		return errBusy
	case s.gens[key] != gen:
		return errRestart
	}
	return nil
}

func (s *Syncer) gen(key string) int64 {
	s.gmu.Lock()
	defer s.gmu.Unlock()
	return s.gens[key]
}

// cycle is one check in progress. It lives in memory: a restart begins a new
// check, and the baseline is only changed by complete reads.
type cycle struct {
	acct  account
	liked *likedScan
	lists *listScan
	items []*itemScan
}

// Step does the next part of the check: at most one Spotify call. It
// reports whether a check is still in progress.
func (s *Syncer) Step(ctx context.Context) (bool, error) {
	if !s.Active() {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cyc == nil {
		now := s.Clock.Now()
		kicked := s.kicked.Swap(false)
		if !kicked && !s.lastStart.IsZero() && now.Sub(s.lastStart) < s.Opts.Interval {
			return false, nil
		}
		s.lastStart = now
		c, err := s.begin(ctx)
		if err != nil || c == nil {
			return false, err
		}
		s.cyc = c
	}
	err := s.advance(ctx)
	switch {
	case err == nil:
	case errors.Is(err, spotify.ErrBusy), spotify.IsStatus(err, http.StatusTooManyRequests):
		return true, nil // the background lane is busy: the same call next step
	case errors.Is(err, spotify.ErrNotConnected), errors.Is(err, spotify.ErrNotConfigured), errors.Is(err, spotify.ErrReauthRequired):
		s.cyc = nil
		return false, nil
	default:
		s.cyc = nil
		return false, err
	}
	return s.cyc != nil, nil
}

// begin starts a check. A new connection (another account, or the same one
// connected again) or a first check resets the baseline, which the check
// then takes silently.
func (s *Syncer) begin(ctx context.Context) (*cycle, error) {
	acct, ok, err := loadAccount(ctx, s.DB.R)
	if err != nil || !ok {
		return nil, err
	}
	st, err := loadState(ctx, s.DB.R)
	if err != nil {
		return nil, err
	}
	if st == nil || st.userID != acct.userID || st.authorizedAt != acct.authorizedAt {
		if err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error { return resetBaseline(ctx, tx, now, acct) }); err != nil {
			return nil, err
		}
		st = &state{userID: acct.userID, authorizedAt: acct.authorizedAt}
		s.bump(keyLiked)
		s.bump(keyPlaylists)
		if s.Log != nil {
			s.Log.InfoContext(ctx, "library.baseline_reset")
		}
	}
	if s.Opts.Playlists == PlaylistsOff && st.playlistsReady {
		// Not watched: a baseline kept now would be stale when they are
		// watched again, and its changes would then be published as news.
		if err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error { return resetPlaylists(ctx, tx, now) }); err != nil {
			return nil, err
		}
		st.playlistsReady = false
		s.bump(keyPlaylists)
	}
	c := &cycle{acct: acct}
	if acct.has("user-library-read") {
		c.liked = &likedScan{ready: st.likedReady}
	}
	if s.Opts.Playlists != PlaylistsOff && acct.has("playlist-read-private") {
		c.lists = &listScan{ready: st.playlistsReady}
	}
	if c.liked == nil && c.lists == nil {
		return nil, nil
	}
	return c, nil
}

// advance runs sub-steps until one has called Spotify or the check is done.
func (s *Syncer) advance(ctx context.Context) error {
	c := s.cyc
	for {
		var called, done bool
		var err error
		switch {
		case c.liked != nil:
			called, done, err = s.likedStep(ctx, c)
			if done {
				c.liked = nil
			}
		case c.lists != nil:
			called, done, err = s.listStep(ctx, c)
			if done {
				c.lists = nil
			}
		case len(c.items) > 0:
			called, done, err = s.itemStep(ctx, c, c.items[0])
			if done {
				c.items = c.items[1:]
			}
		default:
			s.cyc = nil
			return nil
		}
		if err != nil || called {
			if err == nil && c.liked == nil && c.lists == nil && len(c.items) == 0 {
				s.cyc = nil
			}
			return err
		}
	}
}

// ---------- liked songs ----------

type savedEntry struct {
	addedAt string
	item    Item
}

// likedScan reads the liked songs. With a baseline it first reads from the
// top (Spotify lists them newest first) until it meets a known track; when
// the count then matches, only additions happened. Otherwise it reads the
// whole list, and checks every known track it did not see with "contains"
// before reporting it removed, so a list that moved while it was read never
// produces a false removal.
type likedScan struct {
	ready      bool
	started    bool
	full       bool
	gen        int64
	known      map[string]bool
	seen       map[string]savedEntry
	order      []string // as listed, newest first
	offset     int
	pages      int
	firstTotal int
	total      int
	baseTotal  int // the total Spotify reported at the last full read (-1: none)
	shifted    bool
	adopted    bool // a change through PlayHead was carried on over
	attempts   int
	verifying  bool
	candidates []string
	removed    []string
	// A read carried on over a change through PlayHead may hold tracks that
	// were liked and unliked in the window (its "known" set is older than
	// the baseline). Before such a read is committed, the tracks it would
	// add to the baseline are confirmed with "contains".
	committing bool            // only the commit is left
	confirming bool            // confirming the tracks in toConfirm
	confirmed  bool            // the confirmation is done
	toConfirm  []string        // tracks to confirm
	notLiked   map[string]bool // confirmed not liked: not written
}

func (s *Syncer) restartLiked(ctx context.Context, l *likedScan) error {
	known, err := likedURIs(ctx, s.DB.R)
	if err != nil {
		return err
	}
	st, err := loadState(ctx, s.DB.R)
	if err != nil {
		return err
	}
	base := -1
	if st != nil {
		base = st.likedTotal
	}
	*l = likedScan{ready: l.ready, started: true, full: !l.ready, gen: s.gen(keyLiked), known: known, seen: map[string]savedEntry{},
		attempts: l.attempts, baseTotal: base}
	return nil
}

func (s *Syncer) likedStep(ctx context.Context, c *cycle) (called, done bool, err error) {
	l := c.liked
	if !l.started {
		if err := s.restartLiked(ctx, l); err != nil {
			return false, false, err
		}
	}
	if l.confirming {
		if len(l.toConfirm) > 0 {
			batch := l.toConfirm[:min(containsBatch, len(l.toConfirm))]
			flags, err := s.Client.LibraryContains(ctx, spotify.LaneBackground, batch)
			if err != nil {
				return true, false, err
			}
			if len(flags) < len(batch) {
				return true, false, errShort
			}
			for i, u := range batch {
				if !flags[i] {
					l.notLiked[u] = true
				}
			}
			l.toConfirm = l.toConfirm[len(batch):]
			return true, false, nil
		}
		// A removal confirmed before the change through PlayHead may have been
		// undone by it: only what is still not liked stays removed.
		l.removed = slices.DeleteFunc(l.removed, func(u string) bool { return !l.notLiked[u] })
		l.confirming, l.confirmed, l.committing = false, true, true
		return true, false, nil
	}
	if l.committing {
		return true, s.commitLiked(ctx, l), nil
	}
	if l.verifying {
		if len(l.candidates) > 0 {
			batch := l.candidates[:min(containsBatch, len(l.candidates))]
			flags, err := s.Client.LibraryContains(ctx, spotify.LaneBackground, batch)
			if err != nil {
				return true, false, err
			}
			if len(flags) < len(batch) {
				return true, false, errShort // not an answer: removing on it would be a guess
			}
			for i, u := range batch {
				if !flags[i] {
					l.removed = append(l.removed, u)
				}
			}
			l.candidates = l.candidates[len(batch):]
			if len(l.candidates) > 0 {
				return true, false, nil
			}
		}
		return true, s.commitLiked(ctx, l), nil
	}
	page, err := s.Client.SavedTracks(ctx, spotify.LaneBackground, s.pageSize(), l.offset)
	if err != nil {
		return true, false, err
	}
	if g := s.gen(keyLiked); g != l.gen {
		// Changed through PlayHead meanwhile. The silent baseline is not
		// read again (it would never finish under a stream of likes): its
		// reads are checked for moving pages instead. A read for changes is
		// read again a few times, then carried on: what it writes is
		// idempotent (a track already inserted or deleted is no event) and
		// every removal is confirmed.
		if l.ready && l.attempts < maxAttempts {
			l.attempts++
			l.started = false
			return true, false, nil
		}
		l.gen, l.adopted = g, true
	}
	if l.pages == 0 {
		l.firstTotal = page.Total
	} else if page.Total != l.firstTotal {
		l.shifted = true
	}
	l.pages++
	l.total = page.Total
	anyKnown := false
	for _, e := range page.Items {
		if e.Track == nil || e.Track.URI == "" {
			continue
		}
		u := e.Track.URI
		if _, dup := l.seen[u]; !dup {
			l.seen[u] = savedEntry{addedAt: e.AddedAt, item: toItem(e.Track)}
			l.order = append(l.order, u)
		}
		anyKnown = anyKnown || l.known[u]
	}
	l.offset += len(page.Items)
	end := len(page.Items) == 0 || l.offset >= page.Total
	if !l.full {
		if anyKnown || end {
			fresh := 0
			for _, u := range l.order {
				if !l.known[u] {
					fresh++
				}
			}
			// Spotify's total is compared with the total at the last read,
			// not with the rows: it can count entries that are not listed.
			if l.baseTotal >= 0 && page.Total == l.baseTotal+fresh {
				return true, s.commitLiked(ctx, l), nil // additions only
			}
			l.full = true
		} else if l.pages >= maxHeadPages {
			l.full = true
		}
	}
	if !end {
		return true, false, nil
	}
	if !l.ready {
		if (l.shifted || len(l.seen) != l.total) && l.attempts < maxAttempts {
			l.attempts++
			l.started = false
			return true, false, nil
		}
		return true, s.commitLiked(ctx, l), nil
	}
	for u := range l.known {
		if _, ok := l.seen[u]; !ok {
			l.candidates = append(l.candidates, u)
		}
	}
	sort.Strings(l.candidates)
	if len(l.candidates) > 0 {
		l.verifying = true
		return true, false, nil
	}
	return true, s.commitLiked(ctx, l), nil
}

// commitLiked writes what the read found; it reports whether the liked songs
// are done for this check (false: read again).
func (s *Syncer) commitLiked(ctx context.Context, l *likedScan) bool {
	l.committing = false
	if !l.confirmed && (l.adopted || (s.gen(keyLiked) != l.gen && (!l.ready || l.attempts >= maxAttempts))) {
		// Carried on over a change through PlayHead: confirm what would be
		// added to the baseline, from the gen as of now (a change after it
		// makes the commit confirm again).
		l.adopted = true
		l.gen = s.gen(keyLiked)
		l.toConfirm, l.notLiked = append(l.unconfirmed(), l.removed...), map[string]bool{}
		if len(l.toConfirm) > 0 {
			l.confirming = true
			return false
		}
		l.confirmed = true
	}
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		if err := s.check(keyLiked, l.gen); err != nil {
			return err
		}
		if !l.ready {
			for _, u := range l.order {
				if l.notLiked[u] {
					continue
				}
				e := l.seen[u]
				if _, err := insertSaved(ctx, tx, u, e.addedAt, e.item); err != nil {
					return err
				}
			}
			return setLikedReady(ctx, tx, now, l.storedTotal())
		}
		// Oldest first, as they happened.
		for i := len(l.order) - 1; i >= 0; i-- {
			u := l.order[i]
			if l.known[u] || l.notLiked[u] {
				continue
			}
			e := l.seen[u]
			ok, err := insertSaved(ctx, tx, u, e.addedAt, e.item)
			if err != nil {
				return err
			}
			if ok {
				if err := s.Events.Append(ctx, tx, now, KindTrackSaved, key(u), TrackSaved{Track: e.item, AddedAt: parseTime(e.addedAt),
					DetectedAt: now.UTC(), DetectedBy: ByPoll}); err != nil {
					return err
				}
			}
		}
		for _, u := range l.removed {
			it, err := deleteSaved(ctx, tx, u)
			if err != nil {
				return err
			}
			if it != nil {
				if err := s.Events.Append(ctx, tx, now, KindTrackRemoved, key(u), TrackRemoved{Track: *it, DetectedAt: now.UTC(),
					DetectedBy: ByPoll}); err != nil {
					return err
				}
			}
		}
		return setLikedReady(ctx, tx, now, l.storedTotal())
	})
	if errors.Is(err, errBusy) {
		s.Kick() // a change through PlayHead is being written: check again after it
		return true
	}
	if errors.Is(err, errRestart) {
		restart := l.ready && !l.adopted && l.attempts < maxAttempts
		l.attempts++
		if restart {
			l.started = false // read again
			return false
		}
		if l.attempts > 2*maxAttempts {
			s.logErr(ctx, "liked", err) // it keeps changing: the next check tries again
			return true
		}
		// Carry on: confirm again, from the gen as of now.
		l.adopted, l.confirmed, l.committing = true, false, true
		return false
	}
	if err != nil {
		s.logErr(ctx, "liked", err)
	}
	return true
}

// unconfirmed lists the tracks the commit would add to the baseline.
func (l *likedScan) unconfirmed() []string {
	var out []string
	for _, u := range l.order {
		if !l.ready || !l.known[u] {
			out = append(out, u)
		}
	}
	return out
}

// storedTotal is the total kept with the baseline: Spotify's, when the read
// was steady. A read that moved, or carried on over a change through
// PlayHead, may not match the rows: no total (-1) makes the next check read
// the whole list.
func (l *likedScan) storedTotal() int {
	if l.shifted || l.adopted {
		return -1
	}
	return l.total
}

func (s *Syncer) logErr(ctx context.Context, list string, err error) {
	if s.Log != nil {
		s.Log.WarnContext(ctx, "library.commit_failed", "list", list, "err", err)
	}
}

// ---------- the account's playlists ----------

// listScan reads the account's playlists (their details and snapshot ids).
type listScan struct {
	ready      bool
	started    bool
	gen        int64
	offset     int
	pages      int
	firstTotal int
	shifted    bool
	attempts   int
	seen       []*spotify.Playlist
	ids        map[string]bool
}

func (s *Syncer) listStep(ctx context.Context, c *cycle) (called, done bool, err error) {
	l := c.lists
	if !l.started {
		*l = listScan{ready: l.ready, started: true, gen: s.gen(keyPlaylists), ids: map[string]bool{}, attempts: l.attempts}
	}
	page, err := s.Client.MyPlaylists(ctx, spotify.LaneBackground, s.pageSize(), l.offset)
	if err != nil {
		return true, false, err
	}
	if s.gen(keyPlaylists) != l.gen {
		l.started = false
		return true, false, nil
	}
	if l.pages == 0 {
		l.firstTotal = page.Total
	} else if page.Total != l.firstTotal {
		l.shifted = true
	}
	l.pages++
	for _, p := range page.Items {
		if p == nil || p.ID == "" || l.ids[p.ID] {
			continue
		}
		l.ids[p.ID] = true
		l.seen = append(l.seen, p)
	}
	l.offset += len(page.Items)
	if len(page.Items) > 0 && l.offset < page.Total {
		return true, false, nil
	}
	// A list that moved while it was read can miss a playlist, which would
	// read as deleted: read it again.
	if (l.shifted || len(l.seen) != page.Total) && l.attempts < maxAttempts {
		l.attempts++
		l.started = false
		return true, false, nil
	}
	queue, err := s.commitLists(ctx, c, l)
	if errors.Is(err, errBusy) {
		s.Kick()
		return true, true, nil
	}
	if errors.Is(err, errRestart) {
		l.started = false
		return true, false, nil
	}
	if err != nil {
		s.logErr(ctx, "playlists", err)
		return true, true, nil
	}
	c.items = queue
	return true, true, nil
}

// watched reports whether a playlist's items are compared.
func (s *Syncer) watched(p Playlist) bool {
	switch s.Opts.Playlists {
	case PlaylistsAll:
		return true
	case PlaylistsOwned:
		return p.Owned || p.Collaborative
	}
	return false
}

func changedFields(old PlaylistFields, p Playlist) []string {
	var out []string
	if old.Name != p.Name {
		out = append(out, "name")
	}
	if old.Description != p.Description {
		out = append(out, "description")
	}
	if (old.Public == nil) != (p.Public == nil) || (old.Public != nil && *old.Public != *p.Public) {
		out = append(out, "public")
	}
	if old.Collaborative != p.Collaborative {
		out = append(out, "collaborative")
	}
	return out
}

// commitLists compares the playlists with the baseline and returns the
// watched playlists whose items need reading.
func (s *Syncer) commitLists(ctx context.Context, c *cycle, l *listScan) ([]*itemScan, error) {
	var queue []*itemScan
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		queue = nil
		if err := s.check(keyPlaylists, l.gen); err != nil {
			return err
		}
		rows, order, err := loadPlaylists(ctx, tx, c.acct.userID)
		if err != nil {
			return err
		}
		for _, sp := range l.seen {
			p := toPlaylist(sp, c.acct.userID)
			old := rows[p.ID]
			if err := savePlaylist(ctx, tx, now, p); err != nil {
				return err
			}
			switch {
			case !l.ready:
			case old == nil:
				if err := s.Events.Append(ctx, tx, now, KindPlaylistCreated, key(p.ID), PlaylistChanged{Playlist: p, DetectedAt: now.UTC(),
					DetectedBy: ByPoll}); err != nil {
					return err
				}
			default:
				if ch := changedFields(old.fields(), p); len(ch) > 0 {
					if err := s.Events.Append(ctx, tx, now, KindPlaylistUpdated, key(p.ID), PlaylistUpdated{Playlist: p, Changed: ch,
						Previous: old.fields(), DetectedAt: now.UTC(), DetectedBy: ByPoll}); err != nil {
						return err
					}
				}
			}
			if !s.watched(p) {
				if old != nil && old.itemsReady {
					// Its items baseline would be stale when it is watched again.
					if err := clearItems(ctx, tx, p.ID); err != nil {
						return err
					}
				}
				continue
			}
			if u, ok := s.unread[p.ID]; ok && u.snapshot == sp.SnapshotID && now.Sub(u.at) < unreadableRetry {
				continue // Spotify refused its items: not asked again until it changes or a day passes
			}
			if old == nil || !old.itemsReady || old.snapshotID != sp.SnapshotID || sp.SnapshotID == "" {
				queue = append(queue, &itemScan{id: p.ID, snapshot: sp.SnapshotID, ready: old != nil && old.itemsReady})
			}
		}
		for id := range s.unread {
			if !l.ids[id] {
				delete(s.unread, id)
			}
		}
		for _, id := range order {
			if l.ids[id] {
				continue
			}
			if err := deletePlaylist(ctx, tx, id); err != nil {
				return err
			}
			if l.ready {
				if err := s.Events.Append(ctx, tx, now, KindPlaylistDeleted, key(id), PlaylistChanged{Playlist: rows[id].Playlist,
					DetectedAt: now.UTC(), DetectedBy: ByPoll}); err != nil {
					return err
				}
			}
		}
		return setPlaylistsReady(ctx, tx, now)
	})
	return queue, err
}

// ---------- a playlist's items ----------

// itemScan reads one playlist's items, which changed since the baseline
// (another snapshot id). Items are compared as a multiset of URIs: moving
// items is no change, and each copy of a duplicate counts.
type itemScan struct {
	id, snapshot string
	ready        bool
	started      bool
	gen          int64
	offset       int
	pages        int
	firstTotal   int
	shifted      bool
	attempts     int
	confirming   bool
	copies       map[string]int
	items        map[string]Item
	added        map[string]*time.Time
	order        []string
}

func (s *Syncer) itemStep(ctx context.Context, c *cycle, it *itemScan) (called, done bool, err error) {
	if !it.started {
		*it = itemScan{id: it.id, snapshot: it.snapshot, ready: it.ready, started: true, gen: s.gen(keyPlaylist(it.id)), attempts: it.attempts,
			copies: map[string]int{}, items: map[string]Item{}, added: map[string]*time.Time{}}
	}
	gone := func(err error) bool {
		return spotify.IsStatus(err, http.StatusNotFound) || spotify.IsStatus(err, http.StatusForbidden)
	}
	if it.confirming {
		p, err := s.Client.Playlist(ctx, spotify.LaneBackground, it.id)
		if gone(err) {
			s.markUnreadable(it)
			return true, true, nil
		}
		if err != nil {
			return true, false, err
		}
		if p.SnapshotID != it.snapshot {
			// It changed while it was read: read it again at the new snapshot.
			if it.attempts < maxAttempts {
				it.attempts++
				it.snapshot = p.SnapshotID
				it.started = false
				return true, false, nil
			}
			return true, true, nil
		}
		return true, s.commitItems(ctx, c, it), nil
	}
	page, err := s.Client.PlaylistItems(ctx, spotify.LaneBackground, it.id, s.pageSize(), it.offset)
	if gone(err) {
		s.markUnreadable(it) // deleted meanwhile, or not readable: the next list read sees a deletion
		return true, true, nil
	}
	if err != nil {
		return true, false, err
	}
	if s.gen(keyPlaylist(it.id)) != it.gen {
		it.started = false
		return true, false, nil
	}
	if it.pages == 0 {
		it.firstTotal = page.Total
	} else if page.Total != it.firstTotal {
		it.shifted = true
	}
	it.pages++
	for _, e := range page.Items {
		x := e.Entry()
		if x == nil || x.URI == "" {
			continue
		}
		if it.copies[x.URI] == 0 {
			it.order = append(it.order, x.URI)
		}
		it.copies[x.URI]++
		it.items[x.URI] = toItem(x)
		if t := parseTime(e.AddedAt); t != nil && (it.added[x.URI] == nil || t.After(*it.added[x.URI])) {
			it.added[x.URI] = t
		}
	}
	it.offset += len(page.Items)
	if len(page.Items) > 0 && it.offset < page.Total {
		return true, false, nil
	}
	if it.pages > 1 || it.shifted {
		// Pages read at different times: confirm the snapshot did not move.
		it.confirming = true
		return true, false, nil
	}
	return true, s.commitItems(ctx, c, it), nil
}

// markUnreadable remembers a playlist whose items Spotify refused.
func (s *Syncer) markUnreadable(it *itemScan) {
	if it.ready {
		return // it was readable: a refusal now may not last, the next check asks again
	}
	if s.unread == nil {
		s.unread = map[string]unreadable{}
	}
	s.unread[it.id] = unreadable{snapshot: it.snapshot, at: s.Clock.Now()}
}

// commitItems compares the items read with the baseline; it reports whether
// the playlist is done (false: read again).
func (s *Syncer) commitItems(ctx context.Context, c *cycle, it *itemScan) bool {
	err := s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		if err := s.check(keyPlaylist(it.id), it.gen); err != nil {
			return err
		}
		row, err := loadPlaylist(ctx, tx, it.id, c.acct.userID)
		if err != nil || row == nil {
			return err
		}
		if !row.itemsReady {
			return replaceItems(ctx, tx, now, it.id, it.snapshot, it.order, it.copies, it.items)
		}
		old, err := loadItems(ctx, tx, it.id)
		if err != nil {
			return err
		}
		had := map[string]int{}
		for _, r := range old {
			had[r.uri] = r.copies
		}
		var added, removed []Entry
		for _, u := range it.order {
			if d := it.copies[u] - had[u]; d > 0 {
				added = append(added, Entry{Item: it.items[u], Count: d, AddedAt: it.added[u]})
			}
		}
		for _, r := range old {
			if d := r.copies - it.copies[r.uri]; d > 0 {
				removed = append(removed, Entry{Item: r.item, Count: d})
			}
		}
		if err := replaceItems(ctx, tx, now, it.id, it.snapshot, it.order, it.copies, it.items); err != nil {
			return err
		}
		total := 0
		for _, n := range it.copies {
			total += n
		}
		if len(added) > 0 {
			if err := s.Events.Append(ctx, tx, now, KindItemsAdded, key(it.id), PlaylistItemsChanged{Playlist: row.ref(), Items: added,
				Total: total, DetectedAt: now.UTC(), DetectedBy: ByPoll}); err != nil {
				return err
			}
		}
		if len(removed) > 0 {
			if err := s.Events.Append(ctx, tx, now, KindItemsRemoved, key(it.id), PlaylistItemsChanged{Playlist: row.ref(), Items: removed,
				Total: total, DetectedAt: now.UTC(), DetectedBy: ByPoll}); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, errBusy) {
		s.Kick()
		return true
	}
	if errors.Is(err, errRestart) {
		it.started = false
		return false
	}
	if err != nil {
		s.logErr(ctx, "playlist", err)
		return true
	}
	delete(s.unread, it.id)
	return true
}

// isTrack reports whether a URI is a Spotify track (the liked songs hold
// only tracks).
func isTrack(uri string) bool { return strings.HasPrefix(uri, "spotify:track:") }
