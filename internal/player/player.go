// Package player controls Spotify playback and reads and edits the Spotify
// library and playlists. Everything here is a live call to Spotify: PlayHead
// keeps no copy of the library to read from (internal/library keeps a
// baseline only to publish library changes as events).
package player

import (
	"context"
	"database/sql"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// Service talks to Spotify for the API.
type Service struct {
	domain.Deps
	Client *spotify.Client
	// Nudge asks the tracker to look at the player again soon.
	Nudge func()
	// Hold stops the tracker's polls until release is called, ctx ends or
	// max has passed (nil: no tracker to hold).
	Hold func(ctx context.Context, max time.Duration) (release func(), err error)
	// Log gets one player.queue line per add_to_queue call (nil: none).
	Log *slog.Logger
	// QueueChecks are the waits before each read of the queue that confirms
	// an add (nil: DefaultQueueChecks).
	QueueChecks []time.Duration
	// Library publishes the library and playlist changes made here (nil:
	// none).
	Library LibraryEvents
}

// Writer writes inside the transaction that audits a change.
type Writer = func(ctx context.Context, tx *sql.Tx, now time.Time) error

// LibraryEvents publishes library and playlist changes made through the
// service. The Saving and Editing methods are called before a write is sent
// to Spotify; the others after Spotify accepted it, and return what to write
// in the transaction that audits it (nil: nothing).
type LibraryEvents interface {
	// SavingTracks and EditingPlaylist return a function that ends the
	// change in flight; it is called when the change is written or failed.
	SavingTracks() func()
	EditingPlaylist(id string) func() // "" before a playlist is created
	TracksSaved(ctx context.Context, uris []string, removed bool) Writer
	PlaylistItemsEdited(ctx context.Context, id string, uris []string, position *int, removed bool) Writer
	PlaylistCreated(ctx context.Context, p *spotify.Playlist, uris []string, itemsKnown bool) Writer
	PlaylistUpdated(ctx context.Context, p *spotify.Playlist) Writer
}

// holdLibrary marks a change through the service as in flight for the
// library check; the returned function ends it.
func (s *Service) holdLibrary(hold func(LibraryEvents) func()) func() {
	if s.Library == nil {
		return func() {}
	}
	return hold(s.Library)
}

func (s *Service) nudge() {
	if s.Nudge != nil {
		s.Nudge()
	}
}

var uriRE = regexp.MustCompile(`^spotify:(track|episode|album|artist|playlist|show):[A-Za-z0-9]{1,64}$`)

// NormalizeURI accepts a Spotify URI or an open.spotify.com link and returns
// the URI and its type.
func NormalizeURI(v string) (uri, typ string, ok bool) {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "https://open.spotify.com/") {
		u, err := url.Parse(v)
		if err != nil {
			return "", "", false
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 3 && strings.HasPrefix(parts[0], "intl-") {
			parts = parts[1:]
		}
		if len(parts) != 2 {
			return "", "", false
		}
		v = "spotify:" + parts[0] + ":" + parts[1]
	}
	m := uriRE.FindStringSubmatch(v)
	if m == nil {
		return "", "", false
	}
	return v, m[1], true
}

func isItem(typ string) bool { return typ == "track" || typ == "episode" }

// itemURIs validates a list of track or episode URIs.
func itemURIs(field string, in []string, maxN int) ([]string, error) {
	if len(in) == 0 {
		return nil, domain.Invalid(field, "give at least one Spotify URI")
	}
	if len(in) > maxN {
		return nil, domain.Invalid(field, "at most %d URIs at a time", maxN)
	}
	out := make([]string, len(in))
	for i, v := range in {
		uri, typ, ok := NormalizeURI(v)
		if !ok || !isItem(typ) {
			return nil, domain.Invalid(field, "%q is not a track or episode URI (spotify:track:… or spotify:episode:…)", v)
		}
		out[i] = uri
	}
	return out, nil
}

// PlaylistID accepts a playlist id, URI or link and returns the id.
func PlaylistID(v string) (string, error) {
	if uri, typ, ok := NormalizeURI(v); ok {
		if typ != "playlist" {
			return "", domain.Invalid("id", "%q is not a playlist", v)
		}
		return strings.TrimPrefix(uri, "spotify:playlist:"), nil
	}
	if !regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`).MatchString(v) {
		return "", domain.Invalid("id", "%q is not a playlist id or URI", v)
	}
	return v, nil
}

// ---------- shapes ----------

// Ref names an artist, album or show at Spotify.
type Ref struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// Item is a track or episode as Spotify describes it.
type Item struct {
	URI         string `json:"uri" doc:"Spotify URI; pass it to play, add_to_queue and the playlist tools."`
	Kind        string `json:"kind" enum:"track,episode,local"`
	Name        string `json:"name"`
	ArtistNames string `json:"artist_names"`
	Artists     []Ref  `json:"artists"`
	Album       *Ref   `json:"album,omitempty" doc:"The album, or the show of an episode."`
	ImageURL    string `json:"image_url,omitempty"`
	DurationMS  int64  `json:"duration_ms"`
	Explicit    bool   `json:"explicit"`
	Playable    *bool  `json:"playable,omitempty" doc:"False when Spotify says the track cannot be played in the account's market; absent when Spotify does not say."`
}

func image(imgs []spotify.Image) string {
	best, w := "", 1<<30
	// The smallest image of at least 200 px is enough for lists.
	for _, i := range imgs {
		if i.URL != "" && i.Width >= 200 && i.Width < w {
			best, w = i.URL, i.Width
		}
	}
	if best == "" && len(imgs) > 0 {
		best = imgs[0].URL
	}
	return best
}

func toItem(it *spotify.Item) *Item {
	if it == nil || it.URI == "" {
		return nil
	}
	out := &Item{URI: it.URI, Kind: "track", Name: it.Name, DurationMS: it.DurationMS, Explicit: it.Explicit, Artists: []Ref{}, Playable: it.IsPlayable}
	switch {
	case it.Type == "episode":
		out.Kind = "episode"
	case it.IsLocal:
		out.Kind = "local"
	}
	var names []string
	for _, a := range it.Artists {
		out.Artists = append(out.Artists, Ref{URI: a.URI, Name: a.Name})
		names = append(names, a.Name)
	}
	out.ArtistNames = strings.Join(names, ", ")
	switch {
	case it.Show != nil:
		out.Album = &Ref{URI: it.Show.URI, Name: it.Show.Name}
		out.ArtistNames = it.Show.Name
		out.ImageURL = image(it.Images)
		if out.ImageURL == "" {
			out.ImageURL = image(it.Show.Images)
		}
	case it.Album != nil:
		out.Album = &Ref{URI: it.Album.URI, Name: it.Album.Name}
		out.ImageURL = image(it.Album.Images)
	}
	return out
}

// Device is a Spotify Connect device that can play now.
type Device struct {
	ID             string `json:"id" doc:"Spotify's device id; pass it as device_id. Empty for devices Spotify does not let apps address."`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Active         bool   `json:"active" doc:"True for the device that is playing or would play."`
	Restricted     bool   `json:"restricted" doc:"True when the device accepts no commands from apps."`
	VolumePercent  *int   `json:"volume_percent,omitempty"`
	SupportsVolume bool   `json:"supports_volume"`
}

// Devices lists the devices Spotify can play on right now.
func (s *Service) Devices(ctx context.Context) ([]Device, error) {
	list, err := s.Client.Devices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Device, 0, len(list))
	for _, d := range list {
		out = append(out, Device{ID: d.ID, Name: d.Name, Type: d.Type, Active: d.IsActive, Restricted: d.IsRestricted,
			VolumePercent: d.VolumePercent, SupportsVolume: d.SupportsVolume})
	}
	return out, nil
}

// Queue is what plays now and next.
type Queue struct {
	Current *Item  `json:"current,omitempty"`
	Next    []Item `json:"next" doc:"Upcoming items, in order (Spotify shows at most 20)."`
}

// Queue returns the player's queue.
func (s *Service) Queue(ctx context.Context) (*Queue, error) {
	q, err := s.Client.Queue(ctx)
	if err != nil {
		return nil, err
	}
	return toQueue(q), nil
}

// ---------- commands ----------

// PlayInput says what to play. All empty: resume.
type PlayInput struct {
	URIs           []string
	ContextURI     string
	OffsetURI      string
	OffsetPosition *int
	PositionMS     *int64
	DeviceID       string
}

// Play starts or resumes playback.
func (s *Service) Play(ctx context.Context, in PlayInput) error {
	r := spotify.PlayRequest{DeviceID: in.DeviceID, OffsetPosition: in.OffsetPosition, PositionMS: in.PositionMS}
	if len(in.URIs) > 0 && in.ContextURI != "" {
		return domain.Invalid("uris", "give either uris or context_uri, not both")
	}
	if len(in.URIs) > 0 {
		uris, err := itemURIs("uris", in.URIs, 100)
		if err != nil {
			return err
		}
		r.URIs = uris
	}
	if in.ContextURI != "" {
		uri, typ, ok := NormalizeURI(in.ContextURI)
		if !ok || isItem(typ) {
			return domain.Invalid("context_uri", "%q is not an album, artist, playlist or show URI; put tracks in uris", in.ContextURI)
		}
		r.ContextURI = uri
	}
	if in.OffsetURI != "" {
		uri, typ, ok := NormalizeURI(in.OffsetURI)
		if !ok || !isItem(typ) {
			return domain.Invalid("offset_uri", "%q is not a track or episode URI", in.OffsetURI)
		}
		if r.ContextURI == "" {
			return domain.Invalid("offset_uri", "offset_uri needs context_uri")
		}
		r.OffsetURI, r.OffsetPosition = uri, nil
	}
	if r.OffsetPosition != nil && r.ContextURI == "" && len(r.URIs) == 0 {
		return domain.Invalid("offset_position", "offset_position needs context_uri or uris")
	}
	defer s.nudge()
	return s.Client.Play(ctx, r)
}

// Pause pauses playback.
func (s *Service) Pause(ctx context.Context, deviceID string) error {
	defer s.nudge()
	return s.Client.Pause(ctx, deviceID)
}

// Skip goes to the next or the previous item.
func (s *Service) Skip(ctx context.Context, previous bool, deviceID string) error {
	defer s.nudge()
	if previous {
		return s.Client.Previous(ctx, deviceID)
	}
	return s.Client.Next(ctx, deviceID)
}

// Seek moves within the current item.
func (s *Service) Seek(ctx context.Context, positionMS int64, deviceID string) error {
	defer s.nudge()
	return s.Client.Seek(ctx, positionMS, deviceID)
}

// Options are the player settings to change; nil leaves one as it is.
type Options struct {
	VolumePercent *int
	Shuffle       *bool
	Repeat        *string
}

// SetOptions changes volume, shuffle and repeat.
func (s *Service) SetOptions(ctx context.Context, o Options) error {
	if o.VolumePercent == nil && o.Shuffle == nil && o.Repeat == nil {
		return domain.Invalid("volume_percent", "give volume_percent, shuffle or repeat")
	}
	defer s.nudge()
	if o.VolumePercent != nil {
		if err := s.Client.Volume(ctx, *o.VolumePercent); err != nil {
			return err
		}
	}
	if o.Shuffle != nil {
		if err := s.Client.Shuffle(ctx, *o.Shuffle); err != nil {
			return err
		}
	}
	if o.Repeat != nil {
		return s.Client.Repeat(ctx, *o.Repeat)
	}
	return nil
}

// Transfer moves playback to another device.
func (s *Service) Transfer(ctx context.Context, deviceID string, play *bool) error {
	defer s.nudge()
	return s.Client.Transfer(ctx, deviceID, play)
}

// ---------- search ----------

// ArtistHit, AlbumHit and PlaylistHit are search results.
type ArtistHit struct {
	URI      string   `json:"uri"`
	Name     string   `json:"name"`
	ImageURL string   `json:"image_url,omitempty"`
	Genres   []string `json:"genres,omitempty"`
}

// AlbumHit is an album or a show.
type AlbumHit struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	ArtistNames string `json:"artist_names"`
	ImageURL    string `json:"image_url,omitempty"`
	ReleaseDate string `json:"release_date,omitempty"`
	Kind        string `json:"kind,omitempty"`
}

// PlaylistHit is a playlist.
type PlaylistHit struct {
	ID            string `json:"id"`
	URI           string `json:"uri"`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Owner         string `json:"owner,omitempty"`
	ImageURL      string `json:"image_url,omitempty"`
	Total         *int   `json:"total,omitempty" doc:"Number of items, when Spotify says."`
	Public        *bool  `json:"public,omitempty"`
	Collaborative bool   `json:"collaborative"`
}

func toPlaylist(p *spotify.Playlist) *PlaylistHit {
	if p == nil || p.ID == "" {
		return nil
	}
	out := &PlaylistHit{ID: p.ID, URI: p.URI, Name: p.Name, Description: p.Description, Owner: p.Owner.DisplayName, ImageURL: image(p.Images),
		Public: p.Public, Collaborative: p.Collaborative}
	if out.Owner == "" {
		out.Owner = p.Owner.ID
	}
	if n := p.Total(); n >= 0 {
		out.Total = &n
	}
	return out
}

// SearchResult groups the hits by type.
type SearchResult struct {
	Tracks    []Item        `json:"tracks"`
	Artists   []ArtistHit   `json:"artists"`
	Albums    []AlbumHit    `json:"albums"`
	Playlists []PlaylistHit `json:"playlists"`
	Episodes  []Item        `json:"episodes"`
	Shows     []AlbumHit    `json:"shows"`
}

// SearchTypes are the types Search accepts.
var SearchTypes = []string{"track", "artist", "album", "playlist", "episode", "show"}

// Search searches Spotify's catalogue.
func (s *Service) Search(ctx context.Context, query string, types []string, limit, offset int) (*SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, domain.Invalid("q", "give something to search for")
	}
	if len(types) == 0 {
		types = []string{"track"}
	}
	for _, t := range types {
		ok := false
		for _, k := range SearchTypes {
			ok = ok || k == t
		}
		if !ok {
			return nil, domain.Invalid("types", "%q is not a search type; use %s", t, strings.Join(SearchTypes, ", "))
		}
	}
	r, err := s.Client.Search(ctx, query, types, limit, offset)
	if err != nil {
		return nil, err
	}
	out := &SearchResult{Tracks: []Item{}, Artists: []ArtistHit{}, Albums: []AlbumHit{}, Playlists: []PlaylistHit{}, Episodes: []Item{}, Shows: []AlbumHit{}}
	if r.Tracks != nil {
		for _, it := range r.Tracks.Items {
			if v := toItem(it); v != nil {
				out.Tracks = append(out.Tracks, *v)
			}
		}
	}
	if r.Episodes != nil {
		for _, it := range r.Episodes.Items {
			if it != nil && it.Type == "" {
				it.Type = "episode"
			}
			if v := toItem(it); v != nil {
				v.Kind = "episode"
				out.Episodes = append(out.Episodes, *v)
			}
		}
	}
	if r.Artists != nil {
		for _, a := range r.Artists.Items {
			if a != nil && a.URI != "" {
				out.Artists = append(out.Artists, ArtistHit{URI: a.URI, Name: a.Name, ImageURL: image(a.Images), Genres: a.Genres})
			}
		}
	}
	if r.Albums != nil {
		for _, a := range r.Albums.Items {
			if a == nil || a.URI == "" {
				continue
			}
			var names []string
			for _, ar := range a.Artists {
				names = append(names, ar.Name)
			}
			out.Albums = append(out.Albums, AlbumHit{URI: a.URI, Name: a.Name, ArtistNames: strings.Join(names, ", "), ImageURL: image(a.Images),
				ReleaseDate: a.ReleaseDate, Kind: a.AlbumType})
		}
	}
	if r.Shows != nil {
		for _, sh := range r.Shows.Items {
			if sh != nil && sh.URI != "" {
				out.Shows = append(out.Shows, AlbumHit{URI: sh.URI, Name: sh.Name, ArtistNames: sh.Publisher, ImageURL: image(sh.Images), Kind: "show"})
			}
		}
	}
	if r.Playlists != nil {
		for _, p := range r.Playlists.Items {
			if v := toPlaylist(p); v != nil {
				out.Playlists = append(out.Playlists, *v)
			}
		}
	}
	return out, nil
}

// ---------- library ----------

// Entry is an item with the time it was added to a list.
type Entry struct {
	Item
	AddedAt string `json:"added_at,omitempty"`
}

// List is one page of a Spotify list.
type List[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total" doc:"Number of items in the whole list."`
	Offset int `json:"offset"`
	// NextOffset is present when there are more items.
	NextOffset *int `json:"next_offset,omitempty" doc:"Pass as offset for the next page; absent on the last page."`
}

func nextOffset(offset, got, total int) *int {
	if n := offset + got; got > 0 && n < total {
		return &n
	}
	return nil
}

// SavedTracks lists the saved ("liked") tracks, newest first.
func (s *Service) SavedTracks(ctx context.Context, limit, offset int) (*List[Entry], error) {
	p, err := s.Client.SavedTracks(ctx, spotify.LaneInteractive, limit, offset)
	if err != nil {
		return nil, err
	}
	out := &List[Entry]{Items: []Entry{}, Total: p.Total, Offset: offset, NextOffset: nextOffset(offset, len(p.Items), p.Total)}
	for _, e := range p.Items {
		if it := toItem(e.Track); it != nil {
			out.Items = append(out.Items, Entry{Item: *it, AddedAt: e.AddedAt})
		}
	}
	return out, nil
}

// Saved says whether one URI is in the library.
type Saved struct {
	URI   string `json:"uri"`
	Saved bool   `json:"saved"`
}

// Contains reports which of the URIs are in the library.
func (s *Service) Contains(ctx context.Context, uris []string) ([]Saved, error) {
	list, err := itemURIs("uris", uris, 40)
	if err != nil {
		return nil, err
	}
	flags, err := s.Client.LibraryContains(ctx, spotify.LaneInteractive, list)
	if err != nil {
		return nil, err
	}
	out := make([]Saved, len(list))
	for i, u := range list {
		out[i] = Saved{URI: u, Saved: i < len(flags) && flags[i]}
	}
	return out, nil
}

// audit records an action, and what the library writer w adds, in one
// transaction.
func (s *Service) audit(ctx context.Context, action, kind, id string, details map[string]any, w Writer) error {
	return s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		if err := domain.Audit(ctx, tx, now, action, kind, id, details); err != nil {
			return err
		}
		if w != nil {
			return w(ctx, tx, now)
		}
		return nil
	})
}

// Save adds tracks or episodes to the library, or removes them.
func (s *Service) Save(ctx context.Context, uris []string, remove bool) error {
	list, err := itemURIs("uris", uris, 40)
	if err != nil {
		return err
	}
	action := "library.save"
	defer s.holdLibrary(func(l LibraryEvents) func() { return l.SavingTracks() })()
	if remove {
		action = "library.remove"
		err = s.Client.LibraryRemove(ctx, list)
	} else {
		err = s.Client.LibrarySave(ctx, list)
	}
	if err != nil {
		return err
	}
	var w Writer
	if s.Library != nil {
		w = s.Library.TracksSaved(ctx, list, remove)
	}
	return s.audit(ctx, action, "library", "library", map[string]any{"uris": list}, w)
}

// ---------- playlists ----------

// Playlists lists the playlists the connected account owns or follows.
func (s *Service) Playlists(ctx context.Context, limit, offset int) (*List[PlaylistHit], error) {
	p, err := s.Client.MyPlaylists(ctx, spotify.LaneInteractive, limit, offset)
	if err != nil {
		return nil, err
	}
	out := &List[PlaylistHit]{Items: []PlaylistHit{}, Total: p.Total, Offset: offset, NextOffset: nextOffset(offset, len(p.Items), p.Total)}
	for _, pl := range p.Items {
		if v := toPlaylist(pl); v != nil {
			out.Items = append(out.Items, *v)
		}
	}
	return out, nil
}

// Playlist returns one playlist.
func (s *Service) Playlist(ctx context.Context, id string) (*PlaylistHit, error) {
	id, err := PlaylistID(id)
	if err != nil {
		return nil, err
	}
	p, err := s.Client.Playlist(ctx, spotify.LaneInteractive, id)
	if err != nil {
		return nil, err
	}
	v := toPlaylist(p)
	if v == nil {
		return nil, domain.NotFound("playlist")
	}
	return v, nil
}

// PlaylistItems lists a playlist's entries.
func (s *Service) PlaylistItems(ctx context.Context, id string, limit, offset int) (*List[Entry], error) {
	id, err := PlaylistID(id)
	if err != nil {
		return nil, err
	}
	p, err := s.Client.PlaylistItems(ctx, spotify.LaneInteractive, id, limit, offset)
	if err != nil {
		return nil, err
	}
	out := &List[Entry]{Items: []Entry{}, Total: p.Total, Offset: offset, NextOffset: nextOffset(offset, len(p.Items), p.Total)}
	for _, e := range p.Items {
		if it := toItem(e.Entry()); it != nil {
			out.Items = append(out.Items, Entry{Item: *it, AddedAt: e.AddedAt})
		}
	}
	return out, nil
}

// CreatePlaylist creates a playlist, optionally with items.
func (s *Service) CreatePlaylist(ctx context.Context, name, description string, public bool, uris []string) (*PlaylistHit, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, domain.Invalid("name", "give the playlist a name")
	}
	var list []string
	if len(uris) > 0 {
		var err error
		if list, err = itemURIs("uris", uris, 100); err != nil {
			return nil, err
		}
	}
	defer s.holdLibrary(func(l LibraryEvents) func() { return l.EditingPlaylist("") })()
	p, err := s.Client.CreatePlaylist(ctx, name, description, public)
	if err != nil {
		return nil, err
	}
	var addErr error
	if len(list) > 0 {
		if addErr = s.Client.AddPlaylistItems(ctx, p.ID, list, nil); addErr == nil {
			n := len(list)
			p.Items = &struct {
				Total int `json:"total"`
			}{Total: n}
		}
	}
	var w Writer
	if s.Library != nil {
		w = s.Library.PlaylistCreated(ctx, p, list, addErr == nil)
	}
	if err := s.audit(ctx, "playlist.create", "playlist", p.ID, map[string]any{"name": name}, w); err != nil {
		return nil, err
	}
	if addErr != nil {
		return nil, addErr
	}
	v := toPlaylist(p)
	if v == nil {
		return nil, domain.NotFound("playlist")
	}
	return v, nil
}

// UpdatePlaylist renames a playlist or changes its description or visibility.
func (s *Service) UpdatePlaylist(ctx context.Context, id string, name, description *string, public *bool) (*PlaylistHit, error) {
	id, err := PlaylistID(id)
	if err != nil {
		return nil, err
	}
	if name == nil && description == nil && public == nil {
		return nil, domain.Invalid("name", "give name, description or public")
	}
	if name != nil && strings.TrimSpace(*name) == "" {
		return nil, domain.Invalid("name", "the name cannot be empty")
	}
	defer s.holdLibrary(func(l LibraryEvents) func() { return l.EditingPlaylist(id) })()
	if err := s.Client.UpdatePlaylist(ctx, id, name, description, public); err != nil {
		return nil, err
	}
	p, getErr := s.Client.Playlist(ctx, spotify.LaneInteractive, id)
	var w Writer
	if s.Library != nil && getErr == nil {
		w = s.Library.PlaylistUpdated(ctx, p)
	}
	if err := s.audit(ctx, "playlist.update", "playlist", id, nil, w); err != nil {
		return nil, err
	}
	if getErr != nil {
		return nil, getErr
	}
	v := toPlaylist(p)
	if v == nil {
		return nil, domain.NotFound("playlist")
	}
	return v, nil
}

// EditPlaylistItems adds items to a playlist or removes them.
func (s *Service) EditPlaylistItems(ctx context.Context, id string, uris []string, position *int, remove bool) error {
	id, err := PlaylistID(id)
	if err != nil {
		return err
	}
	list, err := itemURIs("uris", uris, 100)
	if err != nil {
		return err
	}
	action := "playlist.add_items"
	defer s.holdLibrary(func(l LibraryEvents) func() { return l.EditingPlaylist(id) })()
	if remove {
		action = "playlist.remove_items"
		err = s.Client.RemovePlaylistItems(ctx, id, list)
	} else {
		err = s.Client.AddPlaylistItems(ctx, id, list, position)
	}
	if err != nil {
		return err
	}
	var w Writer
	if s.Library != nil {
		w = s.Library.PlaylistItemsEdited(ctx, id, list, position, remove)
	}
	return s.audit(ctx, action, "playlist", id, map[string]any{"uris": list}, w)
}
