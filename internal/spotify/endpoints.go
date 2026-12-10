package spotify

// Every Spotify path lives here so an API change is one edit. Paths are
// relative to Config.APIBaseURL (…/v1) unless noted. Checked against the Web
// API reference and the February to July 2026 change logs: batch getters
// (/tracks?ids=) are gone, playlist tracks moved to /items, and the library
// writes to /me/library with Spotify URIs.
const (
	pathAuthorize = "/authorize" // accounts service
	pathToken     = "/api/token" // accounts service

	pathMe             = "/me"
	pathPlayer         = "/me/player"
	pathDevices        = "/me/player/devices"
	pathQueue          = "/me/player/queue"
	pathRecentlyPlayed = "/me/player/recently-played"
	pathPlay           = "/me/player/play"
	pathPause          = "/me/player/pause"
	pathSeek           = "/me/player/seek"
	pathVolume         = "/me/player/volume"
	pathShuffle        = "/me/player/shuffle"
	pathRepeat         = "/me/player/repeat"
	pathNext           = "/me/player/next"
	pathPrevious       = "/me/player/previous"

	pathSearch          = "/search"
	pathTrack           = "/tracks/"   // + id
	pathAlbum           = "/albums/"   // + id
	pathArtist          = "/artists/"  // + id
	pathEpisode         = "/episodes/" // + id
	pathShow            = "/shows/"    // + id
	pathSavedTracks     = "/me/tracks"
	pathLibrary         = "/me/library"
	pathLibraryContains = "/me/library/contains"
	pathMyPlaylists     = "/me/playlists"
	pathPlaylist        = "/playlists/" // + id, + "/items"
)

// SearchMaxLimit is the largest page Spotify's search returns since February 2026.
const SearchMaxLimit = 10

// RefreshTokenLifetimeDays is how many days a refresh token works after the user
// authorised the app (refreshing does not extend it).
const RefreshTokenLifetimeDays = 180

// Scopes are requested when the account is connected. Features whose scope
// was not granted are reported as unavailable.
var Scopes = []string{
	"user-read-playback-state", "user-read-currently-playing", "user-modify-playback-state", "user-read-recently-played",
	"user-library-read", "user-library-modify",
	"playlist-read-private", "playlist-read-collaborative", "playlist-modify-private", "playlist-modify-public",
}
