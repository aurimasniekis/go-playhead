package spotify

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Paging is one page of a Spotify list.
type Paging[T any] struct {
	Items  []T    `json:"items"`
	Total  int    `json:"total"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
	Next   string `json:"next"`
}

// Queue is GET /me/player/queue.
type Queue struct {
	CurrentlyPlaying *Item  `json:"currently_playing"`
	Queue            []Item `json:"queue"`
}

// PlayRequest starts or resumes playback. The zero value resumes.
type PlayRequest struct {
	DeviceID       string
	ContextURI     string   // an album, artist, playlist or show
	URIs           []string // tracks or episodes
	OffsetURI      string   // start the context at this item
	OffsetPosition *int     // or at this zero-based position
	PositionMS     *int64
}

// Owner is the user who owns a playlist.
type Owner struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

// Playlist is a full or simplified playlist. Spotify renamed the item count
// from tracks to items in 2026; both are read.
type Playlist struct {
	ID            string  `json:"id"`
	URI           string  `json:"uri"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	Public        *bool   `json:"public"`
	Collaborative bool    `json:"collaborative"`
	SnapshotID    string  `json:"snapshot_id"`
	Images        []Image `json:"images"`
	Owner         Owner   `json:"owner"`
	Items         *struct {
		Total int `json:"total"`
	} `json:"items"`
	Tracks *struct {
		Total int `json:"total"`
	} `json:"tracks"`
}

// Total is the number of items in the playlist (-1 when Spotify did not say).
func (p *Playlist) Total() int {
	switch {
	case p.Items != nil:
		return p.Items.Total
	case p.Tracks != nil:
		return p.Tracks.Total
	}
	return -1
}

// PlaylistItem is one entry of a playlist. Spotify sends the entry as item
// (2026) or track (before).
type PlaylistItem struct {
	AddedAt string `json:"added_at"`
	Item    *Item  `json:"item"`
	Track   *Item  `json:"track"`
}

// Entry returns the track or episode (nil for removed items).
func (p PlaylistItem) Entry() *Item {
	if p.Item != nil {
		return p.Item
	}
	return p.Track
}

// SavedTrack is one entry of the saved tracks.
type SavedTrack struct {
	AddedAt string `json:"added_at"`
	Track   *Item  `json:"track"`
}

// SearchResult is GET /search. Lists can contain nulls, which are dropped.
type SearchResult struct {
	Tracks    *Paging[*Item]     `json:"tracks"`
	Artists   *Paging[*Artist]   `json:"artists"`
	Albums    *Paging[*Album]    `json:"albums"`
	Playlists *Paging[*Playlist] `json:"playlists"`
	Episodes  *Paging[*Item]     `json:"episodes"`
	Shows     *Paging[*Show]     `json:"shows"`
}

// PlayedItem is one entry of the recently played list.
type PlayedItem struct {
	Track    *Item     `json:"track"`
	PlayedAt time.Time `json:"played_at"`
	Context  *Context  `json:"context"`
}

func deviceQuery(deviceID string) url.Values {
	if deviceID == "" {
		return nil
	}
	return url.Values{"device_id": {deviceID}}
}

func (c *Client) command(ctx context.Context, method, path string, q url.Values, body any) error {
	_, err := c.Do(ctx, LaneInteractive, method, path, q, body, nil)
	return err
}

// Devices lists the available Spotify Connect devices.
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	var out struct {
		Devices []Device `json:"devices"`
	}
	_, err := c.Do(ctx, LaneInteractive, http.MethodGet, pathDevices, nil, nil, &out)
	return out.Devices, err
}

// Queue returns the playing item and what comes next.
func (c *Client) Queue(ctx context.Context) (*Queue, error) {
	var q Queue
	_, err := c.Do(ctx, LaneInteractive, http.MethodGet, pathQueue, nil, nil, &q)
	return &q, err
}

// Play starts or resumes playback.
func (c *Client) Play(ctx context.Context, r PlayRequest) error {
	body := map[string]any{}
	if r.ContextURI != "" {
		body["context_uri"] = r.ContextURI
	}
	if len(r.URIs) > 0 {
		body["uris"] = r.URIs
	}
	switch {
	case r.OffsetURI != "":
		body["offset"] = map[string]any{"uri": r.OffsetURI}
	case r.OffsetPosition != nil:
		body["offset"] = map[string]any{"position": *r.OffsetPosition}
	}
	if r.PositionMS != nil {
		body["position_ms"] = *r.PositionMS
	}
	var b any
	if len(body) > 0 {
		b = body
	}
	return c.command(ctx, http.MethodPut, pathPlay, deviceQuery(r.DeviceID), b)
}

// Pause pauses playback.
func (c *Client) Pause(ctx context.Context, deviceID string) error {
	return c.command(ctx, http.MethodPut, pathPause, deviceQuery(deviceID), nil)
}

// Next skips to the next item.
func (c *Client) Next(ctx context.Context, deviceID string) error {
	return c.command(ctx, http.MethodPost, pathNext, deviceQuery(deviceID), nil)
}

// Previous goes back to the previous item.
func (c *Client) Previous(ctx context.Context, deviceID string) error {
	return c.command(ctx, http.MethodPost, pathPrevious, deviceQuery(deviceID), nil)
}

// Seek moves to a position in the current item.
func (c *Client) Seek(ctx context.Context, positionMS int64, deviceID string) error {
	q := url.Values{"position_ms": {strconv.FormatInt(positionMS, 10)}}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	return c.command(ctx, http.MethodPut, pathSeek, q, nil)
}

// Volume sets the volume, 0 to 100.
func (c *Client) Volume(ctx context.Context, percent int) error {
	return c.command(ctx, http.MethodPut, pathVolume, url.Values{"volume_percent": {strconv.Itoa(percent)}}, nil)
}

// Shuffle switches shuffle on or off.
func (c *Client) Shuffle(ctx context.Context, on bool) error {
	return c.command(ctx, http.MethodPut, pathShuffle, url.Values{"state": {strconv.FormatBool(on)}}, nil)
}

// Repeat sets the repeat mode: off, track or context.
func (c *Client) Repeat(ctx context.Context, mode string) error {
	return c.command(ctx, http.MethodPut, pathRepeat, url.Values{"state": {mode}}, nil)
}

// Transfer moves playback to a device.
func (c *Client) Transfer(ctx context.Context, deviceID string, play *bool) error {
	body := map[string]any{"device_ids": []string{deviceID}}
	if play != nil {
		body["play"] = *play
	}
	return c.command(ctx, http.MethodPut, pathPlayer, nil, body)
}

// AddToQueue appends a track or episode to the queue.
func (c *Client) AddToQueue(ctx context.Context, uri, deviceID string) error {
	q := url.Values{"uri": {uri}}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	return c.command(ctx, http.MethodPost, pathQueue, q, nil)
}

// Track returns one track as it plays in the connected account's market:
// is_playable says whether it can be played there, and a relinked track
// comes back with the URI of the version that plays and linked_from.
func (c *Client) Track(ctx context.Context, id string) (*Item, error) {
	var out Item
	found, err := c.Do(ctx, LaneInteractive, http.MethodGet, pathTrack+url.PathEscape(id), url.Values{"market": {"from_token"}}, nil, &out)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &Error{Status: http.StatusNotFound, Message: "the track was not found"}
	}
	return &out, nil
}

// RecentlyPlayed lists tracks played after a time (at most 50).
func (c *Client) RecentlyPlayed(ctx context.Context, lane Lane, after time.Time, limit int) ([]PlayedItem, error) {
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if !after.IsZero() {
		q.Set("after", strconv.FormatInt(after.UnixMilli(), 10))
	}
	var out struct {
		Items []PlayedItem `json:"items"`
	}
	_, err := c.Do(ctx, lane, http.MethodGet, pathRecentlyPlayed, q, nil, &out)
	return out.Items, err
}

func page(limit, offset int) url.Values {
	return url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
}

// Search finds tracks, artists, albums, playlists, shows and episodes.
// Spotify returns at most SearchMaxLimit results per type and page.
func (c *Client) Search(ctx context.Context, query string, types []string, limit, offset int) (*SearchResult, error) {
	q := page(min(limit, SearchMaxLimit), offset)
	q.Set("q", query)
	q.Set("type", strings.Join(types, ","))
	// The account's market: Spotify then relinks tracks to the version
	// that plays there and says is_playable for each.
	q.Set("market", "from_token")
	var out SearchResult
	_, err := c.Do(ctx, LaneInteractive, http.MethodGet, pathSearch, q, nil, &out)
	return &out, err
}

// SavedTracks lists the saved ("liked") tracks, newest first.
func (c *Client) SavedTracks(ctx context.Context, lane Lane, limit, offset int) (*Paging[SavedTrack], error) {
	var out Paging[SavedTrack]
	_, err := c.Do(ctx, lane, http.MethodGet, pathSavedTracks, page(limit, offset), nil, &out)
	return &out, err
}

// LibraryContains reports, for each URI, whether it is in the library.
func (c *Client) LibraryContains(ctx context.Context, lane Lane, uris []string) ([]bool, error) {
	var out []bool
	_, err := c.Do(ctx, lane, http.MethodGet, pathLibraryContains, url.Values{"uris": {strings.Join(uris, ",")}}, nil, &out)
	return out, err
}

// LibrarySave adds items to the library.
func (c *Client) LibrarySave(ctx context.Context, uris []string) error {
	return c.command(ctx, http.MethodPut, pathLibrary, url.Values{"uris": {strings.Join(uris, ",")}}, nil)
}

// LibraryRemove removes items from the library.
func (c *Client) LibraryRemove(ctx context.Context, uris []string) error {
	return c.command(ctx, http.MethodDelete, pathLibrary, url.Values{"uris": {strings.Join(uris, ",")}}, nil)
}

// MyPlaylists lists the playlists the user owns or follows.
func (c *Client) MyPlaylists(ctx context.Context, lane Lane, limit, offset int) (*Paging[*Playlist], error) {
	var out Paging[*Playlist]
	_, err := c.Do(ctx, lane, http.MethodGet, pathMyPlaylists, page(limit, offset), nil, &out)
	return &out, err
}

// Playlist returns one playlist.
func (c *Client) Playlist(ctx context.Context, lane Lane, id string) (*Playlist, error) {
	var out Playlist
	_, err := c.Do(ctx, lane, http.MethodGet, pathPlaylist+url.PathEscape(id), nil, nil, &out)
	return &out, err
}

// PlaylistItems lists a playlist's entries.
func (c *Client) PlaylistItems(ctx context.Context, lane Lane, id string, limit, offset int) (*Paging[PlaylistItem], error) {
	var out Paging[PlaylistItem]
	q := page(limit, offset)
	q.Set("additional_types", "episode")
	_, err := c.Do(ctx, lane, http.MethodGet, pathPlaylist+url.PathEscape(id)+"/items", q, nil, &out)
	return &out, err
}

// CreatePlaylist creates a playlist owned by the connected user.
func (c *Client) CreatePlaylist(ctx context.Context, name, description string, public bool) (*Playlist, error) {
	var out Playlist
	body := map[string]any{"name": name, "public": public}
	if description != "" {
		body["description"] = description
	}
	_, err := c.Do(ctx, LaneInteractive, http.MethodPost, pathMyPlaylists, nil, body, &out)
	return &out, err
}

// UpdatePlaylist changes a playlist's name, description or visibility; nil
// leaves a field as it is.
func (c *Client) UpdatePlaylist(ctx context.Context, id string, name, description *string, public *bool) error {
	body := map[string]any{}
	if name != nil {
		body["name"] = *name
	}
	if description != nil {
		body["description"] = *description
	}
	if public != nil {
		body["public"] = *public
	}
	return c.command(ctx, http.MethodPut, pathPlaylist+url.PathEscape(id), nil, body)
}

// AddPlaylistItems appends items (or inserts them at position).
func (c *Client) AddPlaylistItems(ctx context.Context, id string, uris []string, position *int) error {
	body := map[string]any{"uris": uris}
	if position != nil {
		body["position"] = *position
	}
	return c.command(ctx, http.MethodPost, pathPlaylist+url.PathEscape(id)+"/items", nil, body)
}

// RemovePlaylistItems removes every occurrence of the items. The body names
// them under both the 2026 key (items) and the earlier one (tracks).
func (c *Client) RemovePlaylistItems(ctx context.Context, id string, uris []string) error {
	list := make([]map[string]string, len(uris))
	for i, u := range uris {
		list[i] = map[string]string{"uri": u}
	}
	return c.command(ctx, http.MethodDelete, pathPlaylist+url.PathEscape(id)+"/items", nil, map[string]any{"items": list, "tracks": list})
}
