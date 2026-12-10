// Package oauthsrv is the OAuth 2.1 authorization server MCP clients sign in
// through: authorization code with PKCE (S256 only) for public clients,
// rotating refresh tokens, dynamic client registration (RFC 7591), client id
// metadata documents, and the metadata of RFC 8414 and RFC 9728. It issues
// opaque tokens that are valid for the MCP endpoint only.
package oauthsrv

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/audit"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/platform/ids"
	"github.com/aurimasniekis/go-playhead/internal/platform/netpolicy"
	"github.com/aurimasniekis/go-playhead/internal/platform/ratelimit"
	"github.com/aurimasniekis/go-playhead/internal/platform/reqmeta"
)

// Token prefixes. The shape matches API tokens so logs redact them the same way.
const (
	AccessPrefix  = "pha_"
	RefreshPrefix = "phr_"
)

var tokenRE = regexp.MustCompile(`^ph[ar]_[a-z2-7]{8}_[A-Za-z0-9_-]{43}$`)

// Scopes are the permissions a connected app may be granted. Nothing that
// administers PlayHead, deletes history or needs a recent sign-in is here.
var Scopes = []auth.Permission{auth.PermPlaybackRead, auth.PermPlaybackControl, auth.PermLibraryRead, auth.PermLibraryWrite, auth.PermHistoryRead}

const (
	requestTTL      = 10 * time.Minute
	codeTTL         = 2 * time.Minute
	maxRedirects    = 10
	maxMetadataSize = 64 << 10
	metadataMaxAge  = 24 * time.Hour
)

// Options configure the server.
type Options struct {
	// PublicURL is the issuer; MCPPath the resource path the tokens are for.
	PublicURL, MCPPath                string
	DynamicRegistration, MetadataDocs bool
	AccessTTL, RefreshTTL, GrantTTL   time.Duration
	MaxClients                        int
	// FetchPolicy guards the fetch of client metadata documents.
	FetchPolicy netpolicy.Policy
}

// Service is the authorization server.
type Service struct {
	domain.Deps
	Opts Options
	Log  *slog.Logger

	registerLimit *ratelimit.Limiter
	authLimit     *ratelimit.Limiter
	revokeLimit   *ratelimit.Limiter
	tokenLimit    *ratelimit.Limiter
	http          *http.Client
}

// New builds the server.
func New(d domain.Deps, o Options, log *slog.Logger) *Service {
	o.PublicURL = strings.TrimRight(o.PublicURL, "/")
	// A client metadata document is read from the exact address given: a
	// redirect could make another site's document pass as this client's.
	fetch := o.FetchPolicy.Client(5 * time.Second)
	fetch.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Service{Deps: d, Opts: o, Log: log,
		registerLimit: ratelimit.New(10, 10, d.Clock.Now), authLimit: ratelimit.New(30, 30, d.Clock.Now), tokenLimit: ratelimit.New(120, 60, d.Clock.Now),
		revokeLimit: ratelimit.New(30, 30, d.Clock.Now), http: fetch}
}

// Resource is the identifier of the protected resource: the MCP endpoint.
func (s *Service) Resource() string { return s.Opts.PublicURL + s.Opts.MCPPath }

// ResourceMetadataURL is where clients find the protected resource metadata.
func (s *Service) ResourceMetadataURL() string {
	return s.Opts.PublicURL + "/.well-known/oauth-protected-resource" + s.Opts.MCPPath
}

// allGlobal is the key of the ceiling every caller shares, so that many
// addresses together cannot do what one may not.
const allKey = "*"

// allow applies a limiter per caller (IPv6 by /64) and, times ten, overall.
func allow(l *ratelimit.Limiter, ip string) bool {
	if ok, _ := l.Allow(reqmeta.RateKey(ip)); !ok {
		return false
	}
	ok, _ := l.AllowN(allKey, 0.1)
	return ok
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func newToken(prefix string) string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + strings.ToLower(base32.StdEncoding.EncodeToString(b)) + "_" + random(32)
}

// Error is an OAuth error answer (RFC 6749 section 5.2).
type Error struct {
	Status      int    `json:"-"`
	Code        string `json:"error"`
	Description string `json:"error_description,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Description }

func oauthErr(status int, code, desc string) *Error {
	return &Error{Status: status, Code: code, Description: desc}
}

func invalidRequest(desc string) *Error {
	return oauthErr(http.StatusBadRequest, "invalid_request", desc)
}
func invalidGrant(desc string) *Error { return oauthErr(http.StatusBadRequest, "invalid_grant", desc) }

// ---------- clients ----------

// Client is a registered OAuth client.
type Client struct {
	ID           string
	ClientID     string
	Kind         string
	Name         string
	ClientURI    string
	RedirectURIs []string
}

var schemeRE = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)

// Schemes a redirect URI may never use: they run or read content in the
// user's browser instead of handing the code to an app.
// The last group are schemes that make a browser open a web address given
// after them, which would turn an "app" redirect into a website.
var badSchemes = []string{"javascript", "data", "vbscript", "file", "blob", "about", "ftp", "ws", "wss", "chrome", "view-source",
	"microsoft-edge", "googlechrome", "googlechromes", "firefox", "intent", "android-app", "ms-browser-extension", "read", "feed", "mailto", "tel", "sms"}

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x20 || s[i] >= 0x7f {
			return false
		}
	}
	return true
}

func isLoopback(host string) bool { return host == "127.0.0.1" || host == "::1" || host == "localhost" }

// checkRedirect validates one redirect URI of a registration: https, http on
// loopback only, or an app's private scheme; never a fragment.
func checkRedirect(raw string) error {
	if len(raw) > 2000 {
		return errors.New("a redirect URI is too long")
	}
	if !ascii(raw) {
		// Also keeps look-alike host names off the consent page: an
		// international name must be given in its xn-- form.
		return errors.New("a redirect URI must be plain ASCII (use the xn-- form of an international host name)")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Fragment != "" || strings.Contains(raw, "#") {
		return errors.New("redirect URIs must be absolute and have no fragment")
	}
	switch {
	case u.Scheme == "https":
		if u.Host == "" || u.User != nil {
			return errors.New("an https redirect URI needs a host and no credentials")
		}
	case u.Scheme == "http":
		if !isLoopback(u.Hostname()) || u.User != nil {
			return errors.New("an http redirect URI is only allowed on localhost, 127.0.0.1 or [::1]")
		}
	case !schemeRE.MatchString(u.Scheme) || slices.Contains(badSchemes, u.Scheme) || strings.Contains(u.Opaque+u.Path, "://"):
		return errors.New("the redirect URI scheme " + u.Scheme + " is not allowed")
	}
	return nil
}

// matchRedirect reports whether got is one of the registered URIs. The match
// is exact, except that the port of a loopback http URI is free (RFC 8252
// section 7.3: native apps listen on a port chosen at run time).
func matchRedirect(registered []string, got string) bool {
	for _, r := range registered {
		if r == got {
			return true
		}
	}
	g, err := url.Parse(got)
	if err != nil || g.Scheme != "http" || !isLoopback(g.Hostname()) || g.User != nil || g.Fragment != "" {
		return false
	}
	for _, r := range registered {
		u, err := url.Parse(r)
		if err == nil && u.Scheme == "http" && u.Hostname() == g.Hostname() && u.Path == g.Path && u.RawQuery == g.RawQuery && u.User == nil {
			return true
		}
	}
	return false
}

func scanClient(sc interface{ Scan(...any) error }) (*Client, error) {
	c := &Client{}
	var uris string
	if err := sc.Scan(&c.ID, &c.ClientID, &c.Kind, &c.Name, &c.ClientURI, &uris); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(uris), &c.RedirectURIs)
	return c, nil
}

const clientCols = `id, client_id, kind, name, client_uri, redirect_uris`

// Registration is an RFC 7591 client registration request, and its answer.
type Registration struct {
	ClientID                string   `json:"client_id,omitempty"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at,omitempty"`
	ClientName              string   `json:"client_name,omitempty"`
	ClientURI               string   `json:"client_uri,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types,omitempty"`
	ResponseTypes           []string `json:"response_types,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method,omitempty"`
	Scope                   string   `json:"scope,omitempty"`
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x200b && r <= 0x200f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1 // control characters and text-direction overrides
		}
		return r
	}, strings.TrimSpace(s))
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

// validate checks a registration and returns its cleaned values.
func (r *Registration) validate() *Error {
	if len(r.RedirectURIs) == 0 || len(r.RedirectURIs) > maxRedirects {
		return oauthErr(http.StatusBadRequest, "invalid_redirect_uri", "give between 1 and 10 redirect_uris")
	}
	for _, u := range r.RedirectURIs {
		if err := checkRedirect(u); err != nil {
			return oauthErr(http.StatusBadRequest, "invalid_redirect_uri", err.Error())
		}
	}
	if m := r.TokenEndpointAuthMethod; m != "" && m != "none" {
		return oauthErr(http.StatusBadRequest, "invalid_client_metadata", "only public clients are supported: token_endpoint_auth_method must be none")
	}
	for _, g := range r.GrantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			return oauthErr(http.StatusBadRequest, "invalid_client_metadata", "grant type "+g+" is not supported")
		}
	}
	for _, t := range r.ResponseTypes {
		if t != "code" {
			return oauthErr(http.StatusBadRequest, "invalid_client_metadata", "response type "+t+" is not supported")
		}
	}
	r.ClientName = cleanName(r.ClientName)
	if r.ClientName == "" {
		r.ClientName = "Unnamed app"
	}
	if u, err := url.Parse(r.ClientURI); err != nil || (u.Scheme != "https" && u.Scheme != "http") || len(r.ClientURI) > 300 {
		r.ClientURI = ""
	}
	return nil
}

// Register stores a dynamically registered client.
func (s *Service) Register(ctx context.Context, ip string, in Registration) (*Registration, *Error) {
	if !s.Opts.DynamicRegistration {
		return nil, oauthErr(http.StatusForbidden, "access_denied", "dynamic client registration is switched off on this server")
	}
	if !allow(s.registerLimit, ip) {
		return nil, oauthErr(http.StatusTooManyRequests, "temporarily_unavailable", "too many registrations; try again in a minute")
	}
	if e := in.validate(); e != nil {
		return nil, e
	}
	now := s.Clock.Now()
	id := ids.NewAt(ids.OAuthClient, now)
	uris, _ := json.Marshal(in.RedirectURIs)
	full := false
	err := s.DB.Tx(ctx, func(tx *sql.Tx) error {
		ok, err := s.room(ctx, tx, now, "dynamic")
		if err != nil || !ok {
			full = !ok
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO oauth_clients(id, client_id, kind, name, client_uri, redirect_uris, created_at) VALUES (?, ?, 'dynamic', ?, ?, ?, ?)`,
			id, id, in.ClientName, in.ClientURI, string(uris), now.UnixMilli())
		return err
	})
	if err != nil {
		s.Log.ErrorContext(ctx, "oauth.register_failed", "err", err.Error())
		return nil, oauthErr(http.StatusInternalServerError, "server_error", "the registration could not be stored")
	}
	if full {
		return nil, oauthErr(http.StatusServiceUnavailable, "temporarily_unavailable", "this server holds its maximum number of registered clients")
	}
	return &Registration{ClientID: id, ClientIDIssuedAt: now.Unix(), ClientName: in.ClientName, ClientURI: in.ClientURI, RedirectURIs: in.RedirectURIs,
		GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"}, TokenEndpointAuthMethod: "none"}, nil
}

// room reports whether one more client of kind may be stored. Each kind has
// its own limit, so registrations cannot crowd out metadata clients. At the
// limit, clients nobody ever approved make room, oldest first, once they are
// ten minutes old (the life of an authorization request).
func (s *Service) room(ctx context.Context, tx *sql.Tx, now time.Time, kind string) (bool, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM oauth_clients WHERE kind = ?`, kind).Scan(&n); err != nil {
		return false, err
	}
	if n < s.Opts.MaxClients {
		return true, nil
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM oauth_clients WHERE id IN (
		SELECT id FROM oauth_clients WHERE kind = ? AND created_at < ? AND id NOT IN (SELECT client_id FROM oauth_grants)
		ORDER BY created_at LIMIT ?)`, kind, now.Add(-requestTTL).UnixMilli(), max(s.Opts.MaxClients/10, 1))
	if err != nil {
		return false, err
	}
	freed, _ := res.RowsAffected()
	return freed > 0, nil
}

// client finds a client by the client_id it sends. An https URL names a
// client metadata document, which is fetched (and cached for a day).
func (s *Service) client(ctx context.Context, clientID string) (*Client, *Error) {
	unknown := oauthErr(http.StatusBadRequest, "invalid_client", "unknown client_id")
	if clientID == "" || len(clientID) > 500 {
		return nil, unknown
	}
	var fetched sql.NullInt64
	c, err := scanClient(s.DB.R.QueryRowContext(ctx, `SELECT `+clientCols+` FROM oauth_clients WHERE client_id = ?`, clientID))
	// A switch that is off also stops the clients it once let in.
	if err == nil && ((c.Kind == "dynamic" && !s.Opts.DynamicRegistration) || (c.Kind == "metadata" && !s.Opts.MetadataDocs)) {
		return nil, unknown
	}
	if err == nil && c.Kind == "dynamic" {
		return c, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, oauthErr(http.StatusInternalServerError, "server_error", "the client could not be read")
	}
	if err == nil {
		_ = s.DB.R.QueryRowContext(ctx, `SELECT fetched_at FROM oauth_clients WHERE id = ?`, c.ID).Scan(&fetched)
		if fetched.Valid && s.Clock.Now().Sub(time.UnixMilli(fetched.Int64)) < metadataMaxAge {
			return c, nil
		}
	}
	if !s.Opts.MetadataDocs || !strings.HasPrefix(clientID, "https://") {
		return nil, unknown
	}
	doc, ferr := s.fetchMetadata(ctx, clientID)
	if ferr != nil {
		if c != nil {
			return c, nil // keep using the copy we have
		}
		s.Log.InfoContext(ctx, "oauth.client_metadata_rejected", "err", ferr.Error())
		return nil, oauthErr(http.StatusBadRequest, "invalid_client", "the client metadata document could not be used: "+ferr.Error())
	}
	now := s.Clock.Now()
	uris, _ := json.Marshal(doc.RedirectURIs)
	id := ids.NewAt(ids.OAuthClient, now)
	if c != nil {
		id = c.ID
	}
	full := false
	err = s.DB.Tx(ctx, func(tx *sql.Tx) error {
		if c == nil {
			ok, err := s.room(ctx, tx, now, "metadata")
			if err != nil || !ok {
				full = !ok
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO oauth_clients(id, client_id, kind, name, client_uri, redirect_uris, created_at, fetched_at)
			VALUES (?, ?, 'metadata', ?, ?, ?, ?, ?)
			ON CONFLICT(client_id) DO UPDATE SET name = excluded.name, client_uri = excluded.client_uri, redirect_uris = excluded.redirect_uris,
				fetched_at = excluded.fetched_at`, id, clientID, doc.ClientName, doc.ClientURI, string(uris), now.UnixMilli(), now.UnixMilli()); err != nil {
			return err
		}
		// Another request may have stored this client first, under its own id.
		return tx.QueryRowContext(ctx, `SELECT id FROM oauth_clients WHERE client_id = ?`, clientID).Scan(&id)
	})
	if err != nil || full {
		return nil, oauthErr(http.StatusServiceUnavailable, "temporarily_unavailable", "the client could not be stored")
	}
	return &Client{ID: id, ClientID: clientID, Kind: "metadata", Name: doc.ClientName, ClientURI: doc.ClientURI, RedirectURIs: doc.RedirectURIs}, nil
}

// fetchMetadata reads a client id metadata document. The URL must be https
// with a path, and the document must name that same URL as its client_id.
func (s *Service) fetchMetadata(ctx context.Context, clientID string) (*Registration, error) {
	u, err := url.Parse(clientID)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Path == "" || u.Path == "/" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("a client id URL must be https with a path and no fragment or credentials")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	f, err := s.Opts.FetchPolicy.Fetch(ctx, s.http, clientID, maxMetadataSize)
	if err != nil {
		return nil, errors.New("it could not be fetched")
	}
	defer f.Body.Close()
	var doc Registration
	if err := json.NewDecoder(f.Body).Decode(&doc); err != nil {
		return nil, errors.New("it is not JSON")
	}
	if doc.ClientID != clientID {
		return nil, errors.New("its client_id is not its own URL")
	}
	if e := doc.validate(); e != nil {
		return nil, errors.New(e.Description)
	}
	return &doc, nil
}

// ---------- authorization requests ----------

// AuthorizeParams are the query parameters of /oauth/authorize.
type AuthorizeParams struct {
	ResponseType, ClientID, RedirectURI, Scope, State, CodeChallenge, CodeChallengeMethod, Resource string
}

// redirectWith adds parameters to a redirect URI, keeping its own query.
func (s *Service) redirectWith(redirectURI string, params map[string]string) string {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return redirectURI
	}
	q := u.Query()
	for k, v := range params {
		if v != "" {
			q.Set(k, v)
		}
	}
	q.Set("iss", s.Opts.PublicURL)
	u.RawQuery = q.Encode()
	return u.String()
}

var challengeRE = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// parseScope splits a scope parameter and keeps what a connected app may hold.
func parseScope(scope string) []auth.Permission {
	var out []auth.Permission
	for _, f := range strings.Fields(scope) {
		if p := auth.Permission(f); slices.Contains(Scopes, p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// Authorize validates an authorization request and stores it. It returns the
// handle of the consent page. Every refusal is a *Error to show in the
// browser, never a redirect to the client: anyone can register a client with
// any redirect address, so a redirect nobody approved would make this
// endpoint a way to bounce people from PlayHead's address to any website.
// The client hears about a refusal only from the person's decision.
func (s *Service) Authorize(ctx context.Context, ip string, p AuthorizeParams) (handle string, err error) {
	// Every request stores a row and may fetch a metadata document.
	if !allow(s.authLimit, ip) {
		return "", oauthErr(http.StatusTooManyRequests, "temporarily_unavailable", "too many requests from this address; wait a minute")
	}
	c, cerr := s.client(ctx, p.ClientID)
	if cerr != nil {
		return "", cerr
	}
	if p.RedirectURI == "" || !matchRedirect(c.RedirectURIs, p.RedirectURI) {
		return "", invalidRequest("the redirect_uri is not registered for this client")
	}
	fail := func(code, desc string) (string, error) { return "", oauthErr(http.StatusBadRequest, code, desc) }
	switch {
	case p.ResponseType != "code":
		return fail("unsupported_response_type", "only response_type=code is supported")
	case p.CodeChallengeMethod != "S256":
		return fail("invalid_request", "PKCE is required: send code_challenge with code_challenge_method=S256")
	case !challengeRE.MatchString(p.CodeChallenge):
		return fail("invalid_request", "code_challenge must be the base64url SHA-256 of the verifier")
	case len(p.State) > 1000 || len(p.Scope) > 1000:
		return fail("invalid_request", "state or scope is too long")
	case p.Resource != "" && p.Resource != s.Resource():
		return fail("invalid_target", "this server only issues tokens for "+s.Resource())
	}
	handle = random(32)
	now := s.Clock.Now()
	_, derr := s.DB.W.ExecContext(ctx, `INSERT INTO oauth_auth_requests(id, handle_hash, client_id, redirect_uri, scope, state, code_challenge, resource, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, ids.NewAt(ids.OAuthRequest, now), hash(handle), c.ID, p.RedirectURI, p.Scope, p.State, p.CodeChallenge,
		s.Resource(), now.UnixMilli(), now.Add(requestTTL).UnixMilli())
	if derr != nil {
		s.Log.ErrorContext(ctx, "oauth.authorize_failed", "err", derr.Error())
		return fail("server_error", "the request could not be stored")
	}
	return handle, nil
}

// ScopeInfo describes one permission on the consent page.
type ScopeInfo struct {
	Scope       string `json:"scope"`
	Description string `json:"description"`
	Requested   bool   `json:"requested" doc:"The app asked for it. An app that asks for nothing in particular is offered the reading permissions."`
	Available   bool   `json:"available" doc:"False when your account does not hold this permission, so it cannot be granted."`
}

// Request is what the consent page shows.
type Request struct {
	ClientName   string      `json:"client_name" doc:"The name the app gave itself. It is not verified."`
	ClientURI    string      `json:"client_uri,omitempty"`
	ClientKind   string      `json:"client_kind" enum:"dynamic,metadata" doc:"dynamic: the app registered itself without any check. metadata: the app is identified by the web address in client_id."`
	ClientID     string      `json:"client_id"`
	RedirectHost string      `json:"redirect_host" doc:"Where the browser is sent after the decision: a host name, 'this computer' for a loopback address, or an app scheme."`
	Scopes       []ScopeInfo `json:"scopes"`
	ExpiresAt    time.Time   `json:"expires_at"`
}

type requestRow struct {
	id, clientID, redirectURI, scope, state, status string
	expires                                         int64
}

func (s *Service) pending(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, handle string) (*requestRow, error) {
	r := &requestRow{}
	err := q.QueryRowContext(ctx, `SELECT id, client_id, redirect_uri, scope, state, status, expires_at FROM oauth_auth_requests WHERE handle_hash = ?`,
		hash(handle)).Scan(&r.id, &r.clientID, &r.redirectURI, &r.scope, &r.state, &r.status, &r.expires)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (r.status != "pending" || s.Clock.Now().UnixMilli() >= r.expires)) {
		return nil, domain.NotFound("authorization request")
	}
	return r, err
}

func redirectHost(raw string) string {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return ""
	case u.Scheme == "http" && isLoopback(u.Hostname()):
		return "this computer"
	case u.Scheme == "https":
		return u.Host
	}
	return "whatever opens " + u.Scheme + ": links on this device"
}

// user requires a full browser session: connecting an app is something a
// person does, not a token.
func user(ctx context.Context) (*auth.Principal, error) {
	p := auth.FromContext(ctx)
	if p.Kind != auth.KindUser {
		return nil, auth.ForbiddenError{Message: "approving an app needs a browser session"}
	}
	return p, nil
}

// GetRequest describes a pending request to the signed-in user.
func (s *Service) GetRequest(ctx context.Context, handle string) (*Request, error) {
	p, err := user(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.pending(ctx, s.DB.R, handle)
	if err != nil {
		return nil, err
	}
	c, err := scanClient(s.DB.R.QueryRowContext(ctx, `SELECT `+clientCols+` FROM oauth_clients WHERE id = ?`, r.clientID))
	if err != nil {
		return nil, err
	}
	asked := parseScope(r.scope)
	if len(asked) == 0 {
		// An app that names nothing we know is offered reading only.
		asked = []auth.Permission{auth.PermPlaybackRead, auth.PermLibraryRead, auth.PermHistoryRead}
	}
	out := &Request{ClientName: c.Name, ClientURI: c.ClientURI, ClientKind: c.Kind, ClientID: c.ClientID, RedirectHost: redirectHost(r.redirectURI),
		ExpiresAt: time.UnixMilli(r.expires).UTC()}
	for _, sc := range Scopes {
		out.Scopes = append(out.Scopes, ScopeInfo{Scope: string(sc), Description: auth.PermissionDescriptions[sc],
			Requested: slices.Contains(asked, sc), Available: p.Can(sc)})
	}
	return out, nil
}

// Decide records the user's decision and returns where to send the browser.
func (s *Service) Decide(ctx context.Context, handle string, approve bool, scopes []string) (string, error) {
	p, err := user(ctx)
	if err != nil {
		return "", err
	}
	var to string
	err = s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		r, err := s.pending(ctx, tx, handle)
		if err != nil {
			return err
		}
		c, err := scanClient(tx.QueryRowContext(ctx, `SELECT `+clientCols+` FROM oauth_clients WHERE id = ?`, r.clientID))
		if err != nil {
			return err
		}
		if !approve {
			if _, err := tx.ExecContext(ctx, `UPDATE oauth_auth_requests SET status = 'denied', user_id = ? WHERE id = ?`, p.UserID, r.id); err != nil {
				return err
			}
			to = s.redirectWith(r.redirectURI, map[string]string{"error": "access_denied", "error_description": "the user refused", "state": r.state})
			return audit.Record(ctx, tx, now, audit.Entry{Action: "oauth.deny", TargetKind: "oauth_client", TargetID: c.ID, Details: map[string]any{"client": c.Name}})
		}
		var granted []auth.Permission
		for _, sc := range scopes {
			perm := auth.Permission(sc)
			if !slices.Contains(Scopes, perm) {
				return domain.Invalid("scopes", "%q cannot be granted to an app", sc)
			}
			if !p.Can(perm) {
				return domain.Invalid("scopes", "your account does not hold %s", sc)
			}
			if !slices.Contains(granted, perm) {
				granted = append(granted, perm)
			}
		}
		if len(granted) == 0 {
			return domain.Invalid("scopes", "choose at least one permission, or refuse")
		}
		slices.Sort(granted)
		code := random(32)
		gj, _ := json.Marshal(granted)
		if _, err := tx.ExecContext(ctx, `UPDATE oauth_auth_requests SET status = 'approved', user_id = ?, granted_scopes = ?, code_hash = ?, code_expires_at = ?
			WHERE id = ?`, p.UserID, string(gj), hash(code), now.Add(codeTTL).UnixMilli(), r.id); err != nil {
			return err
		}
		to = s.redirectWith(r.redirectURI, map[string]string{"code": code, "state": r.state})
		return audit.Record(ctx, tx, now, audit.Entry{Action: "oauth.approve", TargetKind: "oauth_client", TargetID: c.ID,
			Details: map[string]any{"client": c.Name, "client_kind": c.Kind, "scopes": granted, "redirect": redirectHost(r.redirectURI)}})
	})
	return to, err
}

// ---------- tokens ----------

// TokenResponse is the token endpoint's answer.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

func scopeString(perms []auth.Permission) string {
	out := make([]string, len(perms))
	for i, p := range perms {
		out[i] = string(p)
	}
	return strings.Join(out, " ")
}

// issue stores a new access and refresh token for a grant.
func (s *Service) issue(ctx context.Context, tx *sql.Tx, now time.Time, grantID string, grantExpires int64, scopes []auth.Permission) (*TokenResponse, error) {
	access, refresh := newToken(AccessPrefix), newToken(RefreshPrefix)
	accessExp := min(now.Add(s.Opts.AccessTTL).UnixMilli(), grantExpires)
	refreshExp := min(now.Add(s.Opts.RefreshTTL).UnixMilli(), grantExpires)
	for _, t := range []struct {
		kind, raw string
		exp       int64
	}{{"access", access, accessExp}, {"refresh", refresh, refreshExp}} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO oauth_tokens(id, grant_id, kind, token_hash, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
			ids.New(ids.OAuthToken), grantID, t.kind, hash(t.raw), now.UnixMilli(), t.exp); err != nil {
			return nil, err
		}
	}
	return &TokenResponse{AccessToken: access, TokenType: "Bearer", ExpiresIn: max((accessExp-now.UnixMilli())/1000, 1), RefreshToken: refresh,
		Scope: scopeString(scopes)}, nil
}

// revokeGrant ends a grant and its tokens, and records who it belonged to.
// The audit entry is written for the grant's user: the caller of a token
// endpoint has no identity of its own.
func (s *Service) revokeGrant(ctx context.Context, tx *sql.Tx, now time.Time, grantID, why string) error {
	res, err := tx.ExecContext(ctx, `UPDATE oauth_grants SET revoked_at = ?, revoked_why = ? WHERE id = ? AND revoked_at IS NULL`, now.UnixMilli(), why, grantID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE grant_id = ?`, grantID); err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // already ended
	}
	var owner, name string
	if err := tx.QueryRowContext(ctx, `SELECT g.user_id, c.name FROM oauth_grants g JOIN oauth_clients c ON c.id = g.client_id WHERE g.id = ?`, grantID).
		Scan(&owner, &name); err != nil {
		return err
	}
	e := audit.Entry{Action: "oauth.revoke", TargetKind: "oauth_grant", TargetID: grantID, Details: map[string]any{"client": name, "user_id": owner, "reason": why}}
	if auth.FromContext(ctx).Kind != auth.KindUser {
		e.ActorID, e.ActorKind = "oauth", "system"
	}
	return audit.Record(ctx, tx, now, e)
}

// TokenParams are the form fields of /oauth/token.
type TokenParams struct {
	GrantType, Code, RedirectURI, ClientID, CodeVerifier, RefreshToken, Resource string
}

// Token exchanges an authorization code or a refresh token.
func (s *Service) Token(ctx context.Context, ip string, p TokenParams) (*TokenResponse, *Error) {
	if !allow(s.tokenLimit, ip) {
		return nil, oauthErr(http.StatusTooManyRequests, "temporarily_unavailable", "too many requests; slow down")
	}
	if p.Resource != "" && p.Resource != s.Resource() {
		return nil, oauthErr(http.StatusBadRequest, "invalid_target", "this server only issues tokens for "+s.Resource())
	}
	var out *TokenResponse
	var oe *Error
	err := s.DB.Tx(ctx, func(tx *sql.Tx) error {
		now := s.Clock.Now()
		switch p.GrantType {
		case "authorization_code":
			out, oe = s.exchangeCode(ctx, tx, now, p)
		case "refresh_token":
			out, oe = s.refresh(ctx, tx, now, p)
		default:
			oe = oauthErr(http.StatusBadRequest, "unsupported_grant_type", "use authorization_code or refresh_token")
		}
		if oe != nil && oe.Status >= http.StatusInternalServerError {
			return oe // roll back: a half-done exchange must not spend a token
		}
		return nil // commit on a refusal: it may have spent a code or ended a grant
	})
	if err != nil {
		s.Log.ErrorContext(ctx, "oauth.token_failed", "err", err.Error())
		return nil, oauthErr(http.StatusInternalServerError, "server_error", "the token could not be issued")
	}
	return out, oe
}

// serverErr wraps an internal failure; Token logs it and answers without it.
func serverErr(err error) *Error {
	return &Error{Status: http.StatusInternalServerError, Code: "server_error", Description: err.Error()}
}

func (s *Service) exchangeCode(ctx context.Context, tx *sql.Tx, now time.Time, p TokenParams) (*TokenResponse, *Error) {
	bad := invalidGrant("the authorization code is invalid, expired or already used")
	if p.Code == "" || p.CodeVerifier == "" || p.ClientID == "" {
		return nil, invalidRequest("code, code_verifier and client_id are required")
	}
	var id, clientRow, clientID, redirectURI, status, challenge, scopesJSON, resource string
	var userID, grantID sql.NullString
	var codeExp sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT r.id, r.client_id, c.client_id, r.redirect_uri, r.status, r.code_challenge, r.granted_scopes, r.resource, r.user_id,
			r.grant_id, r.code_expires_at
		FROM oauth_auth_requests r JOIN oauth_clients c ON c.id = r.client_id WHERE r.code_hash = ?`, hash(p.Code)).
		Scan(&id, &clientRow, &clientID, &redirectURI, &status, &challenge, &scopesJSON, &resource, &userID, &grantID, &codeExp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, bad
	}
	if err != nil {
		return nil, serverErr(err)
	}
	if status == "used" {
		// A code presented twice may have been stolen: what the first use
		// obtained is withdrawn (RFC 6749 section 4.1.2).
		if grantID.Valid {
			s.Log.WarnContext(ctx, "oauth.code_replayed", "grant_id", grantID.String)
			if err := s.revokeGrant(ctx, tx, now, grantID.String, "the authorization code was used twice"); err != nil {
				return nil, serverErr(err)
			}
		}
		return nil, bad
	}
	if status != "approved" || !userID.Valid || !codeExp.Valid || now.UnixMilli() >= codeExp.Int64 {
		return nil, bad
	}
	sum := sha256.Sum256([]byte(p.CodeVerifier))
	verifierOK := len(p.CodeVerifier) >= 43 && len(p.CodeVerifier) <= 128 &&
		subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
	if p.ClientID != clientID || p.RedirectURI != redirectURI || !verifierOK {
		// A failed exchange spends the code.
		if _, err := tx.ExecContext(ctx, `UPDATE oauth_auth_requests SET status = 'used' WHERE id = ?`, id); err != nil {
			return nil, serverErr(err)
		}
		return nil, bad
	}
	var scopes []auth.Permission
	_ = json.Unmarshal([]byte(scopesJSON), &scopes)
	grant := ids.NewAt(ids.OAuthGrant, now)
	grantExp := now.Add(s.Opts.GrantTTL).UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT INTO oauth_grants(id, client_id, user_id, scopes, resource, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		grant, clientRow, userID.String, scopesJSON, resource, now.UnixMilli(), grantExp); err != nil {
		return nil, serverErr(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_auth_requests SET status = 'used', grant_id = ? WHERE id = ?`, grant, id); err != nil {
		return nil, serverErr(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_clients SET last_used_at = ? WHERE id = ?`, now.UnixMilli(), clientRow); err != nil {
		return nil, serverErr(err)
	}
	if err := audit.Record(ctx, tx, now, audit.Entry{Action: "oauth.connect", TargetKind: "oauth_grant", TargetID: grant, ActorID: userID.String, ActorKind: "user",
		Details: map[string]any{"client_id": clientRow, "scopes": scopes}}); err != nil {
		return nil, serverErr(err)
	}
	out, err := s.issue(ctx, tx, now, grant, grantExp, scopes)
	if err != nil {
		return nil, serverErr(err)
	}
	return out, nil
}

func (s *Service) refresh(ctx context.Context, tx *sql.Tx, now time.Time, p TokenParams) (*TokenResponse, *Error) {
	bad := invalidGrant("the refresh token is invalid, expired or revoked")
	if !tokenRE.MatchString(p.RefreshToken) || !strings.HasPrefix(p.RefreshToken, RefreshPrefix) {
		return nil, bad
	}
	var tokenID, grantID, clientID, scopesJSON, userID string
	var exp, grantExp int64
	var used, revoked, disabled sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT t.id, t.grant_id, t.expires_at, t.used_at, c.client_id, g.scopes, g.expires_at, g.revoked_at, g.user_id, u.disabled_at
		FROM oauth_tokens t JOIN oauth_grants g ON g.id = t.grant_id JOIN oauth_clients c ON c.id = g.client_id JOIN users u ON u.id = g.user_id
		WHERE t.token_hash = ? AND t.kind = 'refresh'`, hash(p.RefreshToken)).
		Scan(&tokenID, &grantID, &exp, &used, &clientID, &scopesJSON, &grantExp, &revoked, &userID, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, bad
	}
	if err != nil {
		return nil, serverErr(err)
	}
	if p.ClientID != "" && p.ClientID != clientID {
		return nil, bad
	}
	if used.Valid {
		// A refresh token used twice means two parties hold it: the grant ends
		// and the user connects the app again.
		s.Log.WarnContext(ctx, "oauth.refresh_reused", "grant_id", grantID)
		if err := s.revokeGrant(ctx, tx, now, grantID, "a refresh token was used twice"); err != nil {
			return nil, serverErr(err)
		}
		return nil, bad
	}
	if revoked.Valid || disabled.Valid || now.UnixMilli() >= exp || now.UnixMilli() >= grantExp {
		return nil, bad
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_tokens SET used_at = ? WHERE id = ?`, now.UnixMilli(), tokenID); err != nil {
		return nil, serverErr(err)
	}
	// The access tokens of the previous round end with it.
	if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE grant_id = ? AND kind = 'access'`, grantID); err != nil {
		return nil, serverErr(err)
	}
	var scopes []auth.Permission
	_ = json.Unmarshal([]byte(scopesJSON), &scopes)
	out, err := s.issue(ctx, tx, now, grantID, grantExp, scopes)
	if err != nil {
		return nil, serverErr(err)
	}
	return out, nil
}

// Revoke ends the grant a token belongs to (RFC 7009). Unknown tokens are
// ignored, as the specification asks.
func (s *Service) Revoke(ctx context.Context, ip, token string) {
	if !tokenRE.MatchString(token) || !allow(s.revokeLimit, ip) {
		return
	}
	// Unknown tokens stop here, without taking the write lock.
	var known string
	if err := s.DB.R.QueryRowContext(ctx, `SELECT grant_id FROM oauth_tokens WHERE token_hash = ?`, hash(token)).Scan(&known); err != nil {
		return
	}
	err := s.DB.Tx(ctx, func(tx *sql.Tx) error {
		var grantID string
		if err := tx.QueryRowContext(ctx, `SELECT grant_id FROM oauth_tokens WHERE token_hash = ?`, hash(token)).Scan(&grantID); err != nil {
			return nil //nolint:nilerr // unknown token: nothing to do
		}
		return s.revokeGrant(ctx, tx, s.Clock.Now(), grantID, "revoked by the app")
	})
	if err != nil {
		s.Log.WarnContext(ctx, "oauth.revoke_failed", "err", err.Error())
	}
}

// Authenticate resolves an access token to a principal. The permissions are
// the grant's scopes that the user still holds.
func (s *Service) Authenticate(ctx context.Context, raw string) (*auth.Principal, error) {
	if !tokenRE.MatchString(raw) || !strings.HasPrefix(raw, AccessPrefix) {
		return nil, auth.ErrTokenInvalid
	}
	var grantID, scopesJSON, userID, username, role, resource string
	var exp, grantExp int64
	var revoked, disabled, lastUsed sql.NullInt64
	err := s.DB.R.QueryRowContext(ctx, `SELECT g.id, g.scopes, g.resource, g.expires_at, g.revoked_at, g.last_used_at, t.expires_at, u.id, u.username, u.role, u.disabled_at
		FROM oauth_tokens t JOIN oauth_grants g ON g.id = t.grant_id JOIN users u ON u.id = g.user_id
		WHERE t.token_hash = ? AND t.kind = 'access'`, hash(raw)).
		Scan(&grantID, &scopesJSON, &resource, &grantExp, &revoked, &lastUsed, &exp, &userID, &username, &role, &disabled)
	now := s.Clock.Now()
	if err != nil || revoked.Valid || disabled.Valid || now.UnixMilli() >= exp || now.UnixMilli() >= grantExp || resource != s.Resource() {
		return nil, auth.ErrTokenInvalid
	}
	var scopes []auth.Permission
	_ = json.Unmarshal([]byte(scopesJSON), &scopes)
	held := auth.RolePermissions(auth.Role(role))
	perms := map[auth.Permission]bool{}
	for _, sc := range scopes {
		if slices.Contains(Scopes, sc) && slices.Contains(held, sc) {
			perms[sc] = true
		}
	}
	if !lastUsed.Valid || now.Sub(time.UnixMilli(lastUsed.Int64)) > time.Minute {
		_, _ = s.DB.W.ExecContext(ctx, `UPDATE oauth_grants SET last_used_at = ? WHERE id = ?`, now.UnixMilli(), grantID)
	}
	return &auth.Principal{Kind: auth.KindToken, UserID: userID, Username: username, Role: auth.Role(role), Perms: perms, AuthMethod: "oauth", TokenID: grantID}, nil
}

// ---------- connected apps ----------

// Grant is a connected app as its user sees it.
type Grant struct {
	ID         string     `json:"id"`
	ClientName string     `json:"client_name" doc:"The name the app gave itself. It is not verified."`
	ClientURI  string     `json:"client_uri,omitempty"`
	ClientKind string     `json:"client_kind" enum:"dynamic,metadata"`
	Scopes     []string   `json:"scopes"`
	UserID     string     `json:"user_id"`
	Username   string     `json:"username"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at" doc:"When the app must be approved again."`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// Grants lists the connected apps: the caller's own, or everyone's for a
// caller who manages users.
func (s *Service) Grants(ctx context.Context) ([]Grant, error) {
	p := auth.FromContext(ctx)
	q := `SELECT g.id, c.name, c.client_uri, c.kind, g.scopes, g.user_id, u.username, g.created_at, g.expires_at, g.last_used_at
		FROM oauth_grants g JOIN oauth_clients c ON c.id = g.client_id JOIN users u ON u.id = g.user_id
		WHERE g.revoked_at IS NULL AND g.expires_at > ?`
	args := []any{s.Clock.Now().UnixMilli()}
	if !p.Can(auth.PermUsersManage) {
		q += ` AND g.user_id = ?`
		args = append(args, p.UserID)
	}
	rows, err := s.DB.R.QueryContext(ctx, q+` ORDER BY g.created_at DESC, g.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Grant{}
	for rows.Next() {
		var g Grant
		var scopes string
		var created, expires int64
		var used sql.NullInt64
		if err := rows.Scan(&g.ID, &g.ClientName, &g.ClientURI, &g.ClientKind, &scopes, &g.UserID, &g.Username, &created, &expires, &used); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(scopes), &g.Scopes)
		g.CreatedAt, g.ExpiresAt, g.LastUsedAt = domain.FromMS(created), domain.FromMS(expires), domain.FromNullMS(used)
		out = append(out, g)
	}
	return out, rows.Err()
}

// RevokeGrant disconnects an app.
func (s *Service) RevokeGrant(ctx context.Context, id string) error {
	p := auth.FromContext(ctx)
	return s.Tx(ctx, func(tx *sql.Tx, now time.Time) error {
		var owner, name string
		var revoked sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT g.user_id, c.name, g.revoked_at FROM oauth_grants g JOIN oauth_clients c ON c.id = g.client_id WHERE g.id = ?`, id).
			Scan(&owner, &name, &revoked)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (revoked.Valid || (owner != p.UserID && !p.Can(auth.PermUsersManage)))) {
			return domain.NotFound("connected app")
		}
		if err != nil {
			return err
		}
		_ = name
		return s.revokeGrant(ctx, tx, now, id, "disconnected by a user")
	})
}

// Purge deletes what has expired: undecided and refused requests at once,
// decided ones after a day (a used one must outlive its code, to catch a
// replay), tokens, ended grants after 30 days, and clients that nobody
// approved within an hour.
func (s *Service) Purge(ctx context.Context) error {
	now := s.Clock.Now()
	for _, q := range []struct {
		sql string
		arg int64
	}{
		{`DELETE FROM oauth_auth_requests WHERE expires_at < ? AND status IN ('pending', 'denied')`, now.UnixMilli()},
		{`DELETE FROM oauth_auth_requests WHERE created_at < ?`, now.Add(-24 * time.Hour).UnixMilli()},
		{`DELETE FROM oauth_tokens WHERE expires_at < ?`, now.Add(-24 * time.Hour).UnixMilli()},
		{`DELETE FROM oauth_grants WHERE coalesce(revoked_at, expires_at) < ?`, now.Add(-30 * 24 * time.Hour).UnixMilli()},
		{`DELETE FROM oauth_clients WHERE created_at < ? AND id NOT IN (SELECT client_id FROM oauth_grants)
			AND id NOT IN (SELECT client_id FROM oauth_auth_requests WHERE status IN ('pending', 'approved'))`, now.Add(-time.Hour).UnixMilli()},
	} {
		if _, err := s.DB.W.ExecContext(ctx, q.sql, q.arg); err != nil {
			return err
		}
	}
	return nil
}
