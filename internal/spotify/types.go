package spotify

// The structs below decode the parts of Spotify's responses PlayHead uses.
// Fields Spotify removed in 2026 (popularity, available_markets, user
// product) are not read; every field is optional on the wire.

// Image is one artwork size.
type Image struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Artist is a full or simplified artist.
type Artist struct {
	ID     string   `json:"id"`
	URI    string   `json:"uri"`
	Name   string   `json:"name"`
	Images []Image  `json:"images"`
	Genres []string `json:"genres"`
}

// Album is a full or simplified album.
type Album struct {
	ID          string   `json:"id"`
	URI         string   `json:"uri"`
	Name        string   `json:"name"`
	AlbumType   string   `json:"album_type"`
	ReleaseDate string   `json:"release_date"`
	TotalTracks int      `json:"total_tracks"`
	Images      []Image  `json:"images"`
	Artists     []Artist `json:"artists"`
}

// Show is a podcast show.
type Show struct {
	ID        string  `json:"id"`
	URI       string  `json:"uri"`
	Name      string  `json:"name"`
	Publisher string  `json:"publisher"`
	Images    []Image `json:"images"`
}

// Item is a track or an episode. Type is "track" or "episode"; local files
// are tracks with IsLocal and a spotify:local: URI.
type Item struct {
	ID          string            `json:"id"`
	URI         string            `json:"uri"`
	Type        string            `json:"type"`
	Name        string            `json:"name"`
	DurationMS  int64             `json:"duration_ms"`
	Explicit    bool              `json:"explicit"`
	IsLocal     bool              `json:"is_local"`
	DiscNumber  int               `json:"disc_number"`
	TrackNumber int               `json:"track_number"`
	Album       *Album            `json:"album"`
	Artists     []Artist          `json:"artists"`
	Show        *Show             `json:"show"`
	Images      []Image           `json:"images"` // episodes
	ExternalIDs map[string]string `json:"external_ids"`
	// IsPlayable, LinkedFrom and Restrictions are sent only when the
	// request names a market (market=from_token). LinkedFrom is the track
	// that was asked for when Spotify relinked it to another one.
	IsPlayable   *bool `json:"is_playable,omitempty"`
	LinkedFrom   *Ref  `json:"linked_from,omitempty"`
	Restrictions *struct {
		Reason string `json:"reason"`
	} `json:"restrictions,omitempty"`
}

// Ref is a bare reference to another Spotify object.
type Ref struct {
	ID  string `json:"id"`
	URI string `json:"uri"`
}

// Device is a Spotify Connect device. ID can be empty for restricted devices.
type Device struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	IsActive         bool   `json:"is_active"`
	IsPrivateSession bool   `json:"is_private_session"`
	IsRestricted     bool   `json:"is_restricted"`
	VolumePercent    *int   `json:"volume_percent"`
	SupportsVolume   bool   `json:"supports_volume"`
}

// Context is what playback started from: a playlist, album, artist or show.
type Context struct {
	Type string `json:"type"`
	URI  string `json:"uri"`
}

// Playback is GET /me/player. Timestamp is the last state change at Spotify,
// not the time of the response.
type Playback struct {
	Device               *Device  `json:"device"`
	ShuffleState         bool     `json:"shuffle_state"`
	RepeatState          string   `json:"repeat_state"`
	Context              *Context `json:"context"`
	Timestamp            int64    `json:"timestamp"`
	ProgressMS           *int64   `json:"progress_ms"`
	IsPlaying            bool     `json:"is_playing"`
	Item                 *Item    `json:"item"`
	CurrentlyPlayingType string   `json:"currently_playing_type"`
	Actions              struct {
		Disallows map[string]bool `json:"disallows"`
	} `json:"actions"`
}

// User is GET /me.
type User struct {
	ID          string  `json:"id"`
	AccountID   string  `json:"account_id"`
	DisplayName string  `json:"display_name"`
	URI         string  `json:"uri"`
	Images      []Image `json:"images"`
}

// Token is the token endpoint's answer.
type Token struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}
