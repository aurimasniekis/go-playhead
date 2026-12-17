// Package config loads PlayHead's typed configuration from built-in defaults, one
// optional YAML file, environment variables and command-line overrides, in
// increasing order of precedence.
//
// Every key has a dotted path (http.listen) and a matching environment
// variable PLAYHEAD_<UPPER_PATH> with dots replaced by underscores
// (PLAYHEAD_HTTP_LISTEN). Secret values are never accepted from the YAML file:
// fields tagged secret:"true" can only come from the environment, or from the
// file named by their sibling *_file key.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// EnvPrefix is prepended to every environment variable name.
const EnvPrefix = "PLAYHEAD_"

// Config is the complete typed configuration.
type Config struct {
	HTTP     HTTP     `yaml:"http"`
	Log      Log      `yaml:"log"`
	Database Database `yaml:"database"`
	Locale   Locale   `yaml:"locale"`
	Auth     Auth     `yaml:"auth"`
	MCP      MCP      `yaml:"mcp"`
	Spotify  Spotify  `yaml:"spotify"`
	Tracker  Tracker  `yaml:"tracker"`
	Library  Library  `yaml:"library"`
	Import   Import   `yaml:"import"`
	Stats    Stats    `yaml:"stats"`
	Events   Events   `yaml:"events"`
	Secrets  Secrets  `yaml:"secrets"`
}

// HTTP configures listeners and request limits.
type HTTP struct {
	Listen           string        `yaml:"listen" desc:"Main listener address for the API and web UI."`
	ManagementListen string        `yaml:"management_listen" desc:"Separate unauthenticated listener for /metrics, /healthz and /readyz. Keep it on loopback. Empty serves them on the main listener."`
	PublicURL        string        `yaml:"public_url" desc:"Externally visible base URL, used for cookies, CSRF origin checks and OAuth redirects."`
	ReadTimeout      time.Duration `yaml:"read_timeout" desc:"Maximum duration for reading an entire request."`
	WriteTimeout     time.Duration `yaml:"write_timeout" desc:"Maximum duration before timing out writes of a response."`
	IdleTimeout      time.Duration `yaml:"idle_timeout" desc:"Keep-alive idle timeout."`
	ShutdownTimeout  time.Duration `yaml:"shutdown_timeout" desc:"Grace period for in-flight requests on shutdown."`
	MaxBodyBytes     int64         `yaml:"max_body_bytes" desc:"Default maximum request body size in bytes."`
	TrustedProxies   []string      `yaml:"trusted_proxies" desc:"CIDR ranges of reverse proxies whose X-Forwarded-For is trusted for client addresses (rate limits, audit)."`
}

// Log configures structured logging.
type Log struct {
	Level  string `yaml:"level" desc:"Log level: debug, info, warn or error."`
	Format string `yaml:"format" desc:"Log format: json or text."`
}

// Database configures SQLite storage.
type Database struct {
	Path                string `yaml:"path" desc:"SQLite database file path."`
	BackupBeforeMigrate bool   `yaml:"backup_before_migrate" desc:"Write <path>.pre-<version>.bak before applying migrations to an existing database."`
}

// Locale configures how dates are interpreted.
type Locale struct {
	Timezone string `yaml:"timezone" desc:"IANA timezone that defines days, weekdays and hours in statistics."`
}

// Auth configures sign-in, sessions and OIDC.
type Auth struct {
	PasswordMinBytes       int           `yaml:"password_min_bytes" desc:"Minimum password length in bytes. No composition rules apply."`
	PasswordLogin          bool          `yaml:"password_login" desc:"Allow password sign-in. When false and OIDC is enabled, the sign-in page redirects to the OIDC provider."`
	RequireTOTP            bool          `yaml:"require_totp" desc:"Require every user to enrol TOTP before reaching protected pages."`
	SessionIdleTimeout     time.Duration `yaml:"session_idle_timeout" desc:"Sign out a session after this much inactivity."`
	SessionAbsoluteTimeout time.Duration `yaml:"session_absolute_timeout" desc:"Sign out a session this long after sign-in regardless of activity."`
	ReauthWindow           time.Duration `yaml:"reauth_window" desc:"How recent a sign-in must be for sensitive actions (credentials, tokens, users)."`
	CookieSecure           bool          `yaml:"cookie_secure" desc:"Mark session cookies Secure. Disable only for plain-http loopback development."`
	SignInRateLimit        int           `yaml:"sign_in_rate_limit" desc:"Password and TOTP attempts allowed per account within sign_in_rate_window (four times as many per client address); one comes back every window/limit and a success gives its attempt back."`
	SignInRateWindow       time.Duration `yaml:"sign_in_rate_window" desc:"Window for sign_in_rate_limit."`
	OIDC                   OIDC          `yaml:"oidc"`
}

// OIDC configures the optional single OIDC provider.
type OIDC struct {
	Enabled           bool     `yaml:"enabled" desc:"Enable OIDC sign-in."`
	Issuer            string   `yaml:"issuer" desc:"OIDC issuer URL."`
	ClientID          string   `yaml:"client_id" desc:"OIDC client id."`
	ClientSecret      string   `yaml:"client_secret" secret:"true" desc:"OIDC client secret (environment only)."`
	ClientSecretFile  string   `yaml:"client_secret_file" desc:"File containing the OIDC client secret."`
	Scopes            []string `yaml:"scopes" desc:"Scopes requested from the provider."`
	DisplayName       string   `yaml:"display_name" desc:"Provider name shown on the sign-in button."`
	AllowProvisioning bool     `yaml:"allow_provisioning" desc:"Create a member user for an unknown OIDC identity. Default false: unlinked identities are refused."`
}

// MCP configures the Model Context Protocol server.
type MCP struct {
	Enabled bool     `yaml:"enabled" desc:"Serve MCP over streamable HTTP at /api/v1/mcp."`
	OAuth   MCPOAuth `yaml:"oauth"`
}

// MCPOAuth configures the OAuth 2.1 authorization server MCP clients sign in through.
type MCPOAuth struct {
	Enabled             bool          `yaml:"enabled" desc:"Let MCP clients connect by signing in (OAuth 2.1 authorization code with PKCE) besides API tokens."`
	DynamicRegistration bool          `yaml:"dynamic_registration" desc:"Accept client registrations at /oauth/register without authentication (RFC 7591). Off: only clients that publish a client metadata document can connect."`
	MetadataDocuments   bool          `yaml:"metadata_documents" desc:"Accept an https URL as client_id and fetch the client's metadata document from it."`
	AccessTokenTTL      time.Duration `yaml:"access_token_ttl" desc:"Lifetime of an OAuth access token."`
	RefreshTokenTTL     time.Duration `yaml:"refresh_token_ttl" desc:"Lifetime of an unused OAuth refresh token; each use issues a new one."`
	GrantTTL            time.Duration `yaml:"grant_ttl" desc:"Longest time a connected app keeps access before the user must approve it again."`
	MaxClients          int           `yaml:"max_clients" desc:"Most registered OAuth clients kept; registration is refused beyond it."`
}

// Events configures event publishing.
type Events struct {
	Pulse Pulse `yaml:"pulse"`
}

// Pulse configures publishing to Pulse (NATS JetStream).
type Pulse struct {
	Enabled      bool          `yaml:"enabled" desc:"Publish events to Pulse."`
	URL          string        `yaml:"url" desc:"Pulse NATS URL (tls://host:port)."`
	CredsFile    string        `yaml:"creds_file" desc:"NATS .creds file with a publish grant."`
	CAFile       string        `yaml:"ca_file" desc:"Optional CA bundle for the Pulse TLS connection."`
	Source       string        `yaml:"source" desc:"CloudEvents source attribute for published events."`
	PollInterval time.Duration `yaml:"poll_interval" desc:"How often the publisher checks the outbox."`
	MaxAttempts  int           `yaml:"max_attempts" desc:"Attempts before an event is marked failed."`
	Retention    time.Duration `yaml:"retention" desc:"How long published outbox rows are kept."`
}

// Secrets configures the key that seals secrets stored in the database.
type Secrets struct {
	Key     string `yaml:"key" secret:"true" desc:"32-byte key (base64 or hex) that seals secrets stored in the database, such as the Spotify refresh token (environment only). When empty and key_file is unset, a key is generated on first start in playhead.secret-key beside the database; back it up with the database."`
	KeyFile string `yaml:"key_file" desc:"File containing secrets.key."`
}

// Defaults returns the built-in defaults.
func Defaults() Config {
	return Config{
		HTTP: HTTP{
			Listen:           "127.0.0.1:8080",
			ManagementListen: "127.0.0.1:9090",
			PublicURL:        "http://127.0.0.1:8080",
			ReadTimeout:      30 * time.Second,
			WriteTimeout:     60 * time.Second,
			IdleTimeout:      120 * time.Second,
			ShutdownTimeout:  15 * time.Second,
			MaxBodyBytes:     1 << 20,
		},
		Log:      Log{Level: "info", Format: "json"},
		Database: Database{Path: "data/playhead.db", BackupBeforeMigrate: true},
		Locale:   Locale{Timezone: "Europe/Vilnius"},
		Auth: Auth{
			PasswordMinBytes:       12,
			PasswordLogin:          true,
			SessionIdleTimeout:     30 * time.Minute,
			SessionAbsoluteTimeout: 12 * time.Hour,
			ReauthWindow:           10 * time.Minute,
			CookieSecure:           true,
			SignInRateLimit:        5,
			SignInRateWindow:       15 * time.Minute,
			OIDC: OIDC{
				Scopes:      []string{"openid", "profile", "email"},
				DisplayName: "Single sign-on",
			},
		},
		MCP: MCP{Enabled: true, OAuth: MCPOAuth{Enabled: true, DynamicRegistration: true, MetadataDocuments: true,
			AccessTokenTTL: time.Hour, RefreshTokenTTL: 30 * 24 * time.Hour, GrantTTL: 180 * 24 * time.Hour, MaxClients: 500}},
		Spotify: spotifyDefaults(),
		Tracker: trackerDefaults(),
		Library: Library{Enabled: true, Interval: 5 * time.Minute, Playlists: "owned"},
		Import:  Import{MaxUploadBytes: 512 << 20},
		Stats:   Stats{MinListenedPercent: 35},
		Events: Events{Pulse: Pulse{
			Source:       "playhead",
			PollInterval: 2 * time.Second,
			MaxAttempts:  20,
			Retention:    7 * 24 * time.Hour,
		}},
	}
}

// Validate reports every problem in c joined into one error.
func (c *Config) Validate() error {
	var errs []error
	add := func(key, format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", key, fmt.Sprintf(format, a...)))
	}
	if c.HTTP.Listen == "" {
		add("http.listen", "must not be empty")
	}
	if c.HTTP.ManagementListen != "" && c.HTTP.ManagementListen == c.HTTP.Listen {
		add("http.management_listen", "must differ from http.listen (leave empty to serve on the main listener)")
	}
	if !strings.HasPrefix(c.HTTP.PublicURL, "http://") && !strings.HasPrefix(c.HTTP.PublicURL, "https://") {
		add("http.public_url", "must start with http:// or https://")
	}
	for _, p := range c.HTTP.TrustedProxies {
		if _, err := netip.ParsePrefix(p); err != nil {
			add("http.trusted_proxies", "invalid CIDR %q", p)
		}
	}
	if c.HTTP.MaxBodyBytes < 1024 {
		add("http.max_body_bytes", "must be at least 1024")
	}
	for k, d := range map[string]time.Duration{
		"http.read_timeout": c.HTTP.ReadTimeout, "http.write_timeout": c.HTTP.WriteTimeout,
		"http.idle_timeout": c.HTTP.IdleTimeout, "http.shutdown_timeout": c.HTTP.ShutdownTimeout,
		"auth.session_idle_timeout": c.Auth.SessionIdleTimeout, "auth.session_absolute_timeout": c.Auth.SessionAbsoluteTimeout,
		"auth.reauth_window": c.Auth.ReauthWindow, "auth.sign_in_rate_window": c.Auth.SignInRateWindow,
	} {
		if d <= 0 {
			add(k, "must be a positive duration")
		}
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		add("log.level", "must be one of debug, info, warn, error (got %q)", c.Log.Level)
	}
	switch c.Log.Format {
	case "json", "text":
	default:
		add("log.format", "must be json or text (got %q)", c.Log.Format)
	}
	if c.Database.Path == "" {
		add("database.path", "must not be empty")
	}
	if _, err := time.LoadLocation(c.Locale.Timezone); err != nil || c.Locale.Timezone == "" {
		add("locale.timezone", "unknown IANA timezone %q", c.Locale.Timezone)
	}
	if c.Auth.PasswordMinBytes < 8 {
		add("auth.password_min_bytes", "must be at least 8")
	}
	if c.Auth.SessionAbsoluteTimeout < c.Auth.SessionIdleTimeout {
		add("auth.session_absolute_timeout", "must not be shorter than auth.session_idle_timeout")
	}
	if c.Auth.SignInRateLimit < 1 {
		add("auth.sign_in_rate_limit", "must be at least 1")
	}
	if !c.Auth.PasswordLogin && !c.Auth.OIDC.Enabled {
		add("auth.password_login", "cannot be false unless auth.oidc.enabled is true")
	}
	if o := c.Auth.OIDC; o.Enabled {
		if o.Issuer == "" {
			add("auth.oidc.issuer", "required when OIDC is enabled")
		}
		if o.ClientID == "" {
			add("auth.oidc.client_id", "required when OIDC is enabled")
		}
		if o.ClientSecret == "" {
			add("auth.oidc.client_secret", "required when OIDC is enabled (set %sAUTH_OIDC_CLIENT_SECRET or auth.oidc.client_secret_file)", EnvPrefix)
		}
		if !containsString(o.Scopes, "openid") {
			add("auth.oidc.scopes", "must include openid")
		}
	}
	if p := c.Events.Pulse; p.Enabled {
		if !strings.HasPrefix(p.URL, "tls://") && !strings.HasPrefix(p.URL, "nats://") {
			add("events.pulse.url", "must be a tls:// (or nats:// for local testing) URL")
		}
		if p.CredsFile == "" {
			add("events.pulse.creds_file", "required when Pulse is enabled")
		}
		if p.Source == "" {
			add("events.pulse.source", "must not be empty")
		}
		if p.MaxAttempts < 1 {
			add("events.pulse.max_attempts", "must be at least 1")
		}
		if p.PollInterval <= 0 {
			add("events.pulse.poll_interval", "must be a positive duration")
		}
	}
	if c.Secrets.Key != "" && !validSecretKey(c.Secrets.Key) {
		add("secrets.key", "must be 32 bytes encoded as base64 or hex")
	}
	errs = append(errs, c.validateSpotify()...)
	return joinSorted(errs)
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Error lists every configuration problem.
type Error struct {
	Problems []string
}

func (e *Error) Error() string {
	return "invalid configuration:\n  - " + strings.Join(e.Problems, "\n  - ")
}

func joinSorted(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	out := &Error{}
	for _, e := range errs {
		var ce *Error
		if errors.As(e, &ce) {
			out.Problems = append(out.Problems, ce.Problems...)
			continue
		}
		out.Problems = append(out.Problems, e.Error())
	}
	sortStrings(out.Problems)
	return out
}
