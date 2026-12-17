package spotifytest

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// World is the fake account's player, library and playlists. It lives in
// Fake and is guarded by Fake's mutex.
type World struct {
	// Free makes player commands fail as they do without Premium.
	Free    bool
	Catalog []*spotify.Item
	Devices []spotify.Device
	Queue   []*spotify.Item
	Saved   []string // URIs, newest first
	// SavedAt is when each saved URI was saved (Spotify's added_at); absent: 2026-11-01T10:00:00Z.
	SavedAt  map[string]string
	Lists    []*fakePlaylist
	Recent   []spotify.PlayedItem
	Commands []string // "METHOD /path?query body", in order
	// DropQueueAdds makes queue adds answer 204 without queueing anything,
	// as Spotify does for a device that is idle or asleep.
	DropQueueAdds bool
	// QueueLag is how many queue reads after an add still leave the added
	// items out, as Spotify's queue shows them late.
	QueueLag int
	// NextLag is how many reads of the player (GET /me/player and its queue)
	// after a skip still show the state before it, as Spotify carries out a
	// skip after answering it.
	NextLag int

	hidden, hiddenReads int // the last hidden queue items, for so many reads
	// The context playing: its items, and the position of the current one.
	// The queue lists the items after it, behind the user's queue.
	ctxURIs []string
	ctxPos  int
	// Skips answered but not carried out yet (NextLag), and the reads left
	// before they are.
	pendingNext, nextLagLeft int
}

type fakePlaylist struct {
	spotify.Playlist
	URIs []string
}

// World gives tests access to the fake account's state. Hold Lock.
func (f *Fake) World() *World { return &f.w }

// AddTracks puts items into the catalogue search finds.
func (f *Fake) AddTracks(items ...*spotify.Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.w.Catalog = append(f.w.Catalog, items...)
}

// AddPlaylist adds a playlist to the account's library: its tracks are the catalogue items with the given URIs,
// and owner is the display name shown for it (empty: the signed-in user).
func (f *Fake) AddPlaylist(id, name, owner string, uris ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := spotify.Owner{ID: f.User.ID, DisplayName: f.User.DisplayName}
	if owner != "" {
		o = spotify.Owner{ID: "owner-" + id, DisplayName: owner}
	}
	f.w.Lists = append(f.w.Lists, &fakePlaylist{
		Playlist: spotify.Playlist{ID: id, URI: "spotify:playlist:" + id, Name: name, Owner: o, SnapshotID: "snap1"},
		URIs:     append([]string(nil), uris...),
	})
}

// SetDevices sets the available devices.
func (f *Fake) SetDevices(d ...spotify.Device) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.w.Devices = d
}

// Commands returns the player and library commands received so far.
func (f *Fake) Commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.w.Commands...)
}

// Advance moves playback forward by d, as time passing would: the next
// queued item (or the next catalogue track) starts when the current one ends.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settleLocked(false)
	p := f.Playback
	if p == nil || !p.IsPlaying || p.Item == nil || p.ProgressMS == nil {
		return
	}
	*p.ProgressMS += d.Milliseconds()
	for p.Item.DurationMS > 0 && *p.ProgressMS >= p.Item.DurationMS {
		over := *p.ProgressMS - p.Item.DurationMS
		if p.RepeatState != "track" {
			f.nextLocked()
		}
		*p.ProgressMS = over
	}
}

func (f *Fake) item(uri string) *spotify.Item {
	for _, it := range f.w.Catalog {
		if it.URI == uri || (it.LinkedFrom != nil && it.LinkedFrom.URI == uri) {
			return it
		}
	}
	id := uri[strings.LastIndex(uri, ":")+1:]
	return Track(id, "Track "+id, 180_000)
}

// nextLocked moves to the next item the user queued, then the next item of
// the context, or the catalogue track after the current one.
func (f *Fake) nextLocked() {
	p := f.Playback
	if len(f.w.Queue) > 0 {
		p.Item, f.w.Queue = f.w.Queue[0], f.w.Queue[1:]
		return
	}
	if f.w.ctxPos+1 < len(f.w.ctxURIs) {
		f.w.ctxPos++
		p.Item = f.item(f.w.ctxURIs[f.w.ctxPos])
		return
	}
	for i, it := range f.w.Catalog {
		if p.Item != nil && it.URI == p.Item.URI {
			p.Item = f.w.Catalog[(i+1)%len(f.w.Catalog)]
			return
		}
	}
	if len(f.w.Catalog) > 0 {
		p.Item = f.w.Catalog[0]
	}
}

// skipLocked carries out one skip: the next item starts from its beginning.
func (f *Fake) skipLocked() {
	p := f.Playback
	if p == nil {
		return
	}
	f.nextLocked()
	if p.Item != nil {
		zero := int64(0)
		p.ProgressMS, p.IsPlaying, p.CurrentlyPlayingType = &zero, true, p.Item.Type
	}
}

// settleLocked carries out the skips that are still pending, unless read is
// a read of the player that NextLag still answers from before them.
func (f *Fake) settleLocked(read bool) {
	if f.w.pendingNext == 0 {
		return
	}
	if read && f.w.nextLagLeft > 0 {
		f.w.nextLagLeft--
		return
	}
	for ; f.w.pendingNext > 0; f.w.pendingNext-- {
		f.skipLocked()
	}
	f.w.nextLagLeft = 0
}

// upcomingLocked is the context's items after the current one.
func (f *Fake) upcomingLocked() []*spotify.Item {
	var out []*spotify.Item
	for _, u := range f.w.ctxURIs[min(f.w.ctxPos+1, len(f.w.ctxURIs)):] {
		out = append(out, f.item(u))
	}
	return out
}

func (f *Fake) activeDevice(id string) *spotify.Device {
	for i := range f.w.Devices {
		d := &f.w.Devices[i]
		if (id != "" && d.ID == id) || (id == "" && d.IsActive) {
			return d
		}
	}
	return nil
}

func paging[T any](r *http.Request, all []T) spotify.Paging[T] {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 {
		limit = 20
	}
	offset = min(max(offset, 0), len(all))
	end := min(offset+limit, len(all))
	items := append([]T{}, all[offset:end]...)
	return spotify.Paging[T]{Items: items, Total: len(all), Limit: limit, Offset: offset}
}

// serveWorld handles the player, search, library and playlist endpoints. It
// reports false for paths it does not know. Called with the mutex held.
func (f *Fake) serveWorld(w http.ResponseWriter, r *http.Request, path string) bool {
	q := r.URL.Query()
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var body struct {
		ContextURI string   `json:"context_uri"`
		URIs       []string `json:"uris"`
		Offset     *struct {
			URI      string `json:"uri"`
			Position *int   `json:"position"`
		} `json:"offset"`
		PositionMS  *int64   `json:"position_ms"`
		DeviceIDs   []string `json:"device_ids"`
		Play        *bool    `json:"play"`
		Name        *string  `json:"name"`
		Description *string  `json:"description"`
		Public      *bool    `json:"public"`
		Position    *int     `json:"position"`
		Items       []struct {
			URI string `json:"uri"`
		} `json:"items"`
	}
	_ = json.Unmarshal(raw, &body)
	call := r.Method + " " + path
	command := strings.HasPrefix(path, "/me/player") && r.Method != http.MethodGet
	if r.Method != http.MethodGet {
		line := call
		if r.URL.RawQuery != "" {
			line += "?" + r.URL.RawQuery
		}
		if len(raw) > 0 {
			line += " " + string(raw)
		}
		f.w.Commands = append(f.w.Commands, line)
	}
	if command && f.w.Free {
		apiError(w, Failure{Status: http.StatusForbidden, Reason: "PREMIUM_REQUIRED", Message: "Player command failed: Premium required"})
		return true
	}
	// Player commands other than transfer need a device.
	var dev *spotify.Device
	if command && call != "PUT /me/player" {
		if dev = f.activeDevice(q.Get("device_id")); dev == nil {
			apiError(w, Failure{Status: http.StatusNotFound, Reason: "NO_ACTIVE_DEVICE", Message: "Player command failed: No active device found"})
			return true
		}
		if dev.IsRestricted {
			apiError(w, Failure{Status: http.StatusForbidden, Reason: "DEVICE_NOT_CONTROLLABLE", Message: "Player command failed: Restricted device"})
			return true
		}
		for i := range f.w.Devices {
			f.w.Devices[i].IsActive = f.w.Devices[i].ID == dev.ID
		}
		if f.Playback == nil {
			zero := int64(0)
			f.Playback = &spotify.Playback{RepeatState: "off", ProgressMS: &zero}
		}
		f.Playback.Device = dev
	}
	p := f.Playback
	setItem := func(it *spotify.Item) {
		zero := int64(0)
		p.Item, p.ProgressMS, p.IsPlaying, p.CurrentlyPlayingType = it, &zero, true, it.Type
	}
	done := func() { w.WriteHeader(http.StatusNoContent) }

	switch {
	case call == "GET /me/player/devices":
		writeJSON(w, http.StatusOK, map[string]any{"devices": f.w.Devices})
	case call == "GET /me/player/queue":
		out := spotify.Queue{Queue: []spotify.Item{}}
		if p != nil {
			out.CurrentlyPlaying = p.Item
		}
		shown := f.w.Queue
		if f.w.hiddenReads > 0 {
			f.w.hiddenReads--
			shown = shown[:len(shown)-min(f.w.hidden, len(shown))]
		} else {
			f.w.hidden = 0
		}
		// The user's queue comes first, then what is left of the context.
		shown = append(append([]*spotify.Item{}, shown...), f.upcomingLocked()...)
		// Spotify lists only the next 20 items.
		for _, it := range shown[:min(len(shown), 20)] {
			out.Queue = append(out.Queue, *it)
		}
		writeJSON(w, http.StatusOK, out)
	case call == "GET /me/player/recently-played":
		after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
		limit, _ := strconv.Atoi(q.Get("limit"))
		items := []spotify.PlayedItem{}
		for _, it := range f.w.Recent { // newest first
			if it.PlayedAt.UnixMilli() > after && (limit <= 0 || len(items) < limit) {
				items = append(items, it)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	case call == "PUT /me/player/play":
		switch {
		case len(body.URIs) > 0:
			start := 0
			if body.Offset != nil && body.Offset.Position != nil {
				start = min(*body.Offset.Position, len(body.URIs)-1)
			}
			// The uris are the new context; the user's queue is kept, as
			// Spotify keeps it when playback starts with new items.
			setItem(f.item(body.URIs[start]))
			p.Context = nil
			f.w.ctxURIs, f.w.ctxPos = append([]string(nil), body.URIs...), start
		case body.ContextURI != "":
			p.Context = &spotify.Context{URI: body.ContextURI, Type: strings.Split(body.ContextURI, ":")[1]}
			var uris []string
			for _, l := range f.w.Lists {
				if l.URI == body.ContextURI {
					uris = l.URIs
				}
			}
			f.w.ctxURIs, f.w.ctxPos = append([]string(nil), uris...), 0
			switch {
			case body.Offset != nil && body.Offset.URI != "":
				setItem(f.item(body.Offset.URI))
				for i, u := range uris {
					if u == body.Offset.URI {
						f.w.ctxPos = i
						break
					}
				}
			case len(uris) > 0:
				setItem(f.item(uris[0]))
			case len(f.w.Catalog) > 0:
				setItem(f.w.Catalog[0])
			default:
				setItem(Track("ctx1", "Context track", 180_000))
			}
		default:
			if p.Item == nil {
				apiError(w, Failure{Status: http.StatusForbidden, Reason: "UNKNOWN", Message: "Player command failed: Restriction violated"})
				return true
			}
			p.IsPlaying = true
		}
		if body.PositionMS != nil {
			p.ProgressMS = body.PositionMS
		}
		done()
	case call == "PUT /me/player/pause":
		p.IsPlaying = false
		done()
	case call == "POST /me/player/next":
		if f.w.NextLag > 0 {
			f.w.pendingNext++
			f.w.nextLagLeft = f.w.NextLag
		} else {
			f.skipLocked()
		}
		done()
	case call == "POST /me/player/previous":
		zero := int64(0)
		p.ProgressMS = &zero
		done()
	case call == "PUT /me/player/seek":
		ms, _ := strconv.ParseInt(q.Get("position_ms"), 10, 64)
		p.ProgressMS = &ms
		done()
	case call == "PUT /me/player/volume":
		if !dev.SupportsVolume {
			apiError(w, Failure{Status: http.StatusForbidden, Reason: "VOLUME_CONTROL_DISALLOW", Message: "Player command failed: Cannot control device volume"})
			return true
		}
		v, _ := strconv.Atoi(q.Get("volume_percent"))
		dev.VolumePercent = &v
		done()
	case call == "PUT /me/player/shuffle":
		p.ShuffleState = q.Get("state") == "true"
		done()
	case call == "PUT /me/player/repeat":
		p.RepeatState = q.Get("state")
		done()
	case call == "POST /me/player/queue":
		// Spotify accepts an add it then drops: on an idle device, or for a
		// track that cannot play in the account's market.
		it := f.item(q.Get("uri"))
		if !f.w.DropQueueAdds && (it.IsPlayable == nil || *it.IsPlayable) {
			f.w.Queue = append(f.w.Queue, it)
			if f.w.QueueLag > 0 {
				f.w.hidden++
				f.w.hiddenReads = f.w.QueueLag
			}
		}
		done()
	case call == "PUT /me/player":
		var target *spotify.Device
		if len(body.DeviceIDs) == 1 {
			target = f.activeDevice(body.DeviceIDs[0])
		}
		if target == nil {
			apiError(w, Failure{Status: http.StatusNotFound, Message: "Device not found"})
			return true
		}
		for i := range f.w.Devices {
			f.w.Devices[i].IsActive = f.w.Devices[i].ID == target.ID
		}
		if p != nil {
			p.Device = target
			if body.Play != nil {
				p.IsPlaying = *body.Play
			}
		}
		done()

	case call == "GET /search":
		needle := strings.ToLower(q.Get("q"))
		out := map[string]any{}
		for _, typ := range strings.Split(q.Get("type"), ",") {
			switch typ {
			case "track":
				var hits []*spotify.Item
				for _, it := range f.w.Catalog {
					if strings.Contains(strings.ToLower(it.Name+" "+it.Artists[0].Name), needle) {
						hits = append(hits, it)
					}
				}
				out["tracks"] = paging(r, hits)
			case "playlist":
				var hits []*spotify.Playlist
				for _, l := range f.w.Lists {
					if strings.Contains(strings.ToLower(l.Name), needle) {
						hits = append(hits, f.playlistJSON(l))
					}
				}
				hits = append(hits, nil) // Spotify's playlist results contain nulls
				out["playlists"] = paging(r, hits)
			default:
				out[typ+"s"] = spotify.Paging[*struct{}]{Items: []*struct{}{}}
			}
		}
		writeJSON(w, http.StatusOK, out)

	case strings.HasPrefix(call, "GET /tracks/"):
		// A track lookup (market=from_token): the catalogue's item with its is_playable, or a generated one.
		writeJSON(w, http.StatusOK, f.item("spotify:track:"+strings.TrimPrefix(path, "/tracks/")))
	case call == "GET /me/tracks":
		// The liked songs: the saved tracks (saved episodes are listed elsewhere).
		all := []spotify.SavedTrack{}
		for _, u := range f.w.Saved {
			if !strings.HasPrefix(u, "spotify:track:") {
				continue
			}
			at := f.w.SavedAt[u]
			if at == "" {
				at = "2026-11-01T10:00:00Z"
			}
			all = append(all, spotify.SavedTrack{AddedAt: at, Track: f.item(u)})
		}
		writeJSON(w, http.StatusOK, paging(r, all))
	case call == "GET /me/library/contains":
		out := []bool{}
		for _, u := range strings.Split(q.Get("uris"), ",") {
			out = append(out, contains(f.w.Saved, u))
		}
		writeJSON(w, http.StatusOK, out)
	case call == "PUT /me/library":
		f.saveLocked(strings.Split(q.Get("uris"), ",")...)
		w.WriteHeader(http.StatusOK)
	case call == "DELETE /me/library":
		f.w.Saved = without(f.w.Saved, strings.Split(q.Get("uris"), ","))
		w.WriteHeader(http.StatusOK)

	case call == "GET /me/playlists":
		var all []*spotify.Playlist
		for _, l := range f.w.Lists {
			all = append(all, f.playlistJSON(l))
		}
		writeJSON(w, http.StatusOK, paging(r, all))
	case call == "POST /me/playlists":
		f.seq++
		id := "pl" + strconv.Itoa(f.seq)
		l := &fakePlaylist{Playlist: spotify.Playlist{ID: id, URI: "spotify:playlist:" + id, Public: body.Public,
			Owner: spotify.Owner{ID: f.User.ID, DisplayName: f.User.DisplayName}, SnapshotID: "snap1"}}
		if body.Name != nil {
			l.Name = *body.Name
		}
		if body.Description != nil {
			l.Description = *body.Description
		}
		f.w.Lists = append(f.w.Lists, l)
		writeJSON(w, http.StatusCreated, f.playlistJSON(l))
	case strings.HasPrefix(path, "/playlists/"):
		id, rest, _ := strings.Cut(strings.TrimPrefix(path, "/playlists/"), "/")
		var l *fakePlaylist
		for _, x := range f.w.Lists {
			if x.ID == id {
				l = x
			}
		}
		if l == nil {
			apiError(w, Failure{Status: http.StatusNotFound, Message: "Resource not found"})
			return true
		}
		switch r.Method + " " + rest {
		case "GET ":
			writeJSON(w, http.StatusOK, f.playlistJSON(l))
		case "PUT ":
			if body.Name != nil {
				l.Name = *body.Name
			}
			if body.Description != nil {
				l.Description = *body.Description
			}
			if body.Public != nil {
				l.Public = body.Public
			}
			l.SnapshotID = f.next("snap")
			w.WriteHeader(http.StatusOK)
		case "GET items":
			var all []spotify.PlaylistItem
			for _, u := range l.URIs {
				all = append(all, spotify.PlaylistItem{AddedAt: "2026-11-02T10:00:00Z", Item: f.item(u)})
			}
			writeJSON(w, http.StatusOK, paging(r, all))
		case "POST items":
			at := len(l.URIs)
			if body.Position != nil {
				at = min(*body.Position, at)
			}
			l.URIs = append(l.URIs[:at:at], append(append([]string{}, body.URIs...), l.URIs[at:]...)...)
			l.SnapshotID = f.next("snap")
			writeJSON(w, http.StatusCreated, map[string]string{"snapshot_id": l.SnapshotID})
		case "DELETE items":
			var gone []string
			for _, it := range body.Items {
				gone = append(gone, it.URI)
			}
			l.URIs = without(l.URIs, gone)
			l.SnapshotID = f.next("snap")
			writeJSON(w, http.StatusOK, map[string]string{"snapshot_id": l.SnapshotID})
		default:
			return false
		}
	default:
		return false
	}
	return true
}

// saveLocked saves URIs that are not saved yet, newest first, each with
// its own added_at.
func (f *Fake) saveLocked(uris ...string) {
	if f.w.SavedAt == nil {
		f.w.SavedAt = map[string]string{}
	}
	for _, u := range uris {
		if u == "" || contains(f.w.Saved, u) {
			continue
		}
		f.seq++
		f.w.Saved = append([]string{u}, f.w.Saved...)
		f.w.SavedAt[u] = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Minute).Format(time.RFC3339)
	}
}

// Like saves tracks as another Spotify app would: newest first, with an added_at each.
func (f *Fake) Like(uris ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveLocked(uris...)
}

// Unlike removes saved tracks as another Spotify app would.
func (f *Fake) Unlike(uris ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.w.Saved = without(f.w.Saved, uris)
}

// EditPlaylist changes a playlist as another Spotify app would: fn gets its
// details and items and returns the new items. The snapshot id changes.
func (f *Fake) EditPlaylist(id string, fn func(p *spotify.Playlist, uris []string) []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.w.Lists {
		if l.ID == id {
			l.URIs = fn(&l.Playlist, append([]string(nil), l.URIs...))
			l.SnapshotID = f.next("snap")
		}
	}
}

// DeletePlaylist removes a playlist from the account's playlists (deleted or unfollowed).
func (f *Fake) DeletePlaylist(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keep []*fakePlaylist
	for _, l := range f.w.Lists {
		if l.ID != id {
			keep = append(keep, l)
		}
	}
	f.w.Lists = keep
}

func (f *Fake) playlistJSON(l *fakePlaylist) *spotify.Playlist {
	p := l.Playlist
	p.Items = &struct {
		Total int `json:"total"`
	}{Total: len(l.URIs)}
	return &p
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func without(list, gone []string) []string {
	out := []string{}
	for _, v := range list {
		if !contains(gone, v) {
			out = append(out, v)
		}
	}
	return out
}
