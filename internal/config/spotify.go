package config

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Spotify configures the Spotify Web API client. One Spotify account is
// connected for the whole instance, from Settings.
type Spotify struct {
	ClientID         string        `yaml:"client_id" desc:"Client id of a Spotify developer app. Empty disables Spotify. Register <http.public_url>/api/v1/spotify/callback as a redirect URI of the app."`
	ClientSecret     string        `yaml:"client_secret" secret:"true" desc:"Client secret of the Spotify app (environment only)."`
	ClientSecretFile string        `yaml:"client_secret_file" desc:"File containing spotify.client_secret."`
	AccountsBaseURL  string        `yaml:"accounts_base_url" desc:"Spotify accounts service base URL (authorize and token endpoints)."`
	APIBaseURL       string        `yaml:"api_base_url" desc:"Spotify Web API base URL."`
	BackgroundEvery  time.Duration `yaml:"background_interval" desc:"Shortest time between background Spotify calls (the library check and metadata enrichment). Playback polling and user actions are not slowed by it."`
	EnrichEvery      time.Duration `yaml:"enrich_interval" desc:"Shortest time between two metadata lookups (tracks, artists and playlists that hold only names, such as after a history import). Keeps enrichment well below Spotify's quota; playback polling and user actions are not slowed by it."`
	EnrichPerHour    int           `yaml:"enrich_per_hour" desc:"Most metadata lookups in any hour. With enrich_interval it bounds how fast a large import is completed."`
}

// Configured reports whether a Spotify account can be connected.
func (s Spotify) Configured() bool { return s.ClientID != "" && s.ClientSecret != "" }

// Tracker configures playback tracking.
type Tracker struct {
	Enabled              bool          `yaml:"enabled" desc:"Poll Spotify and record plays. Off: PlayHead still controls playback and serves recorded history."`
	PlayingInterval      time.Duration `yaml:"playing_interval" desc:"How often the playback state is polled while something plays (the poll before a track ends comes sooner)."`
	PausedInterval       time.Duration `yaml:"paused_interval" desc:"How often the playback state is polled while paused."`
	IdleInterval         time.Duration `yaml:"idle_interval" desc:"How often the playback state is polled while nothing is active; twice as long after ten idle minutes."`
	PauseGrace           time.Duration `yaml:"pause_grace" desc:"How long a paused track may stay paused before its play is closed. Resuming later continues the same play."`
	MinPlay              time.Duration `yaml:"min_play" desc:"Listening time from which a play counts in play counts. Listening time itself always adds up every play."`
	RecordPrivate        bool          `yaml:"record_private" desc:"Record plays made in a Spotify private session, and incognito rows of an imported history."`
	ReconcileInterval    time.Duration `yaml:"reconcile_interval" desc:"How often Spotify's recently played list is compared with the recorded plays to fill gaps."`
	ObservationRetention time.Duration `yaml:"observation_retention" desc:"How long the log of playback state transitions is kept (the plays themselves are kept forever)."`
}

// Library configures library change events (liked songs and playlists).
type Library struct {
	Enabled   bool          `yaml:"enabled" desc:"Watch the liked songs and playlists for changes and publish them as events. Runs only while events.pulse.enabled is true; the first check publishes nothing."`
	Interval  time.Duration `yaml:"interval" desc:"How often a check for changes made in other Spotify apps starts. Changes made through PlayHead are published at once."`
	Playlists string        `yaml:"playlists" desc:"Whose playlists' items are compared: owned (owned by the account, or collaborative), all (also followed ones), or off (no playlist events)."`
}

// Stats configures which plays count in the history and the statistics.
type Stats struct {
	MinListenedPercent int `yaml:"min_listened_percent" desc:"A play counts in the history and in every statistic only when at least this percentage of the track was listened to. 0 counts every play. Shorter plays are still recorded and can be shown with include_all."`
}

// Import configures history imports.
type Import struct {
	MaxUploadBytes int64 `yaml:"max_upload_bytes" desc:"Maximum size of one uploaded Spotify history export (zip or JSON) in bytes."`
}

func spotifyDefaults() Spotify {
	return Spotify{ //nolint:gosec // G101: Spotify's public endpoint URLs, not credentials
		AccountsBaseURL: "https://accounts.spotify.com",
		APIBaseURL:      "https://api.spotify.com/v1",
		BackgroundEvery: 2 * time.Second,
		EnrichEvery:     30 * time.Second,
		EnrichPerHour:   20,
	}
}

func trackerDefaults() Tracker {
	return Tracker{Enabled: true, PlayingInterval: 5 * time.Second, PausedInterval: 15 * time.Second, IdleInterval: 30 * time.Second,
		PauseGrace: 15 * time.Minute, MinPlay: 30 * time.Second, ReconcileInterval: 10 * time.Minute, ObservationRetention: 14 * 24 * time.Hour}
}

// validateSpotify checks the spotify, tracker, library, import and mcp.oauth keys.
func (c *Config) validateSpotify() []error {
	var errs []error
	add := func(key, format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", key, fmt.Sprintf(format, a...)))
	}
	s := c.Spotify
	if (s.ClientID == "") != (s.ClientSecret == "") {
		add("spotify", "client_id and client_secret go together (set %sSPOTIFY_CLIENT_SECRET or spotify.client_secret_file)", EnvPrefix)
	}
	for key, u := range map[string]string{"spotify.accounts_base_url": s.AccountsBaseURL, "spotify.api_base_url": s.APIBaseURL} {
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			add(key, "must be an http(s) URL")
		}
	}
	if s.BackgroundEvery < 100*time.Millisecond || s.BackgroundEvery > time.Minute {
		add("spotify.background_interval", "must be between 100ms and 1m")
	}
	if s.EnrichEvery < time.Second || s.EnrichEvery > time.Hour {
		add("spotify.enrich_interval", "must be between 1s and 1h")
	}
	if s.EnrichPerHour < 1 || s.EnrichPerHour > 3600 {
		add("spotify.enrich_per_hour", "must be between 1 and 3600")
	}
	if s.Configured() {
		// Spotify accepts https redirect URIs, or http on a loopback IP
		// literal; it refuses the name localhost.
		if u, err := url.Parse(c.HTTP.PublicURL); err == nil && u.Scheme == "http" {
			switch u.Hostname() {
			case "127.0.0.1", "::1":
			default:
				add("http.public_url", "Spotify only accepts an https redirect URI, or http on 127.0.0.1 or [::1] (not %q); change http.public_url and open PlayHead at that address", u.Hostname())
			}
		}
	}
	t := c.Tracker
	for _, d := range []struct {
		key      string
		v        time.Duration
		min, max time.Duration
	}{
		{"tracker.playing_interval", t.PlayingInterval, time.Second, time.Minute},
		{"tracker.paused_interval", t.PausedInterval, time.Second, 10 * time.Minute},
		{"tracker.idle_interval", t.IdleInterval, 5 * time.Second, 30 * time.Minute},
		{"tracker.pause_grace", t.PauseGrace, time.Minute, 24 * time.Hour},
		{"tracker.min_play", t.MinPlay, 0, 10 * time.Minute},
		{"tracker.reconcile_interval", t.ReconcileInterval, time.Minute, 24 * time.Hour},
		{"tracker.observation_retention", t.ObservationRetention, time.Hour, 366 * 24 * time.Hour},
		{"library.interval", c.Library.Interval, time.Minute, 24 * time.Hour},
	} {
		if d.v < d.min || d.v > d.max {
			add(d.key, "must be between %s and %s", d.min, d.max)
		}
	}
	switch c.Library.Playlists {
	case "owned", "all", "off":
	default:
		add("library.playlists", "must be owned, all or off (got %q)", c.Library.Playlists)
	}
	if c.Stats.MinListenedPercent < 0 || c.Stats.MinListenedPercent > 100 {
		add("stats.min_listened_percent", "must be between 0 and 100")
	}
	if c.Import.MaxUploadBytes < 1024 {
		add("import.max_upload_bytes", "must be at least 1024")
	}
	o := c.MCP.OAuth
	if o.AccessTokenTTL < time.Minute || o.AccessTokenTTL > 24*time.Hour {
		add("mcp.oauth.access_token_ttl", "must be between 1m and 24h")
	}
	if o.RefreshTokenTTL < time.Hour || o.RefreshTokenTTL > 366*24*time.Hour {
		add("mcp.oauth.refresh_token_ttl", "must be between 1h and 366 days")
	}
	if o.GrantTTL < o.RefreshTokenTTL {
		add("mcp.oauth.grant_ttl", "must not be shorter than mcp.oauth.refresh_token_ttl")
	}
	if o.MaxClients < 1 || o.MaxClients > 100000 {
		add("mcp.oauth.max_clients", "must be between 1 and 100000")
	}
	return errs
}
