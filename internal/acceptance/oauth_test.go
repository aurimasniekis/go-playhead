package acceptance_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/config"
)

const oauthVerifier = "a-code-verifier-that-is-long-enough-to-be-valid-0123456789"

func oauthChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// oauthClient is an MCP client's side of the OAuth flow, over plain HTTP.
type oauthClient struct {
	t        *testing.T
	e        *apptest.Env
	http     *http.Client
	clientID string
	redirect string
}

func newOAuthClient(t *testing.T, e *apptest.Env, redirect string) *oauthClient {
	t.Helper()
	c := &oauthClient{t: t, e: e, redirect: redirect,
		http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	status, body := c.postJSON("/oauth/register", map[string]any{"client_name": "Test agent", "redirect_uris": []string{redirect}})
	if status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, body)
	}
	c.clientID, _ = body["client_id"].(string)
	if c.clientID == "" || body["client_secret"] != nil || body["token_endpoint_auth_method"] != "none" {
		t.Fatalf("registration answer: %v", body)
	}
	return c
}

func (c *oauthClient) postJSON(path string, in any) (int, map[string]any) {
	c.t.Helper()
	b, _ := json.Marshal(in)
	resp, err := c.http.Post(c.e.Server.URL+path, "application/json", strings.NewReader(string(b)))
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (c *oauthClient) form(path string, v url.Values) (int, map[string]any) {
	c.t.Helper()
	resp, err := c.http.PostForm(c.e.Server.URL+path, v)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (c *oauthClient) params(over map[string]string) url.Values {
	v := url.Values{"response_type": {"code"}, "client_id": {c.clientID}, "redirect_uri": {c.redirect}, "state": {"st-1"},
		"code_challenge": {oauthChallenge(oauthVerifier)}, "code_challenge_method": {"S256"}, "resource": {c.e.Server.URL + "/api/v1/mcp"},
		"scope": {"playback.read history.read"}}
	for k, val := range over {
		if val == "" {
			v.Del(k)
		} else {
			v.Set(k, val)
		}
	}
	return v
}

// authorize opens the authorization endpoint like a browser would and
// returns the status and where it redirects.
func (c *oauthClient) authorize(over map[string]string) (int, *url.URL, string) {
	c.t.Helper()
	resp, err := c.http.Get(c.e.Server.URL + "/oauth/authorize?" + c.params(over).Encode())
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	loc, _ := url.Parse(resp.Header.Get("Location"))
	return resp.StatusCode, loc, string(b)
}

// approve runs authorize and has user approve the scopes; it returns the code.
func (c *oauthClient) approve(user *apptest.Client, scopes ...string) string {
	c.t.Helper()
	status, loc, body := c.authorize(nil)
	if status != http.StatusFound || loc.Path != "/oauth/consent" || loc.Query().Get("req") == "" {
		c.t.Fatalf("authorize: %d %v %s", status, loc, body)
	}
	var out struct {
		RedirectTo string `json:"redirect_to"`
	}
	user.MustDo(http.MethodPost, "/oauth/request/decision", map[string]any{"req": loc.Query().Get("req"), "approve": true, "scopes": scopes}, 200, &out)
	back, err := url.Parse(out.RedirectTo)
	if err != nil || !strings.HasPrefix(out.RedirectTo, c.redirect) {
		c.t.Fatalf("redirect_to = %q", out.RedirectTo)
	}
	q := back.Query()
	if q.Get("state") != "st-1" || q.Get("iss") != c.e.Server.URL || q.Get("code") == "" {
		c.t.Fatalf("authorization response: %v", q)
	}
	return q.Get("code")
}

func (c *oauthClient) exchange(code string, over map[string]string) (int, map[string]any) {
	v := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.redirect}, "client_id": {c.clientID},
		"code_verifier": {oauthVerifier}, "resource": {c.e.Server.URL + "/api/v1/mcp"}}
	for k, val := range over {
		v.Set(k, val)
	}
	return c.form("/oauth/token", v)
}

// connect runs the whole flow and returns the access and refresh tokens.
func (c *oauthClient) connect(user *apptest.Client, scopes ...string) (access, refresh string) {
	c.t.Helper()
	status, tok := c.exchange(c.approve(user, scopes...), nil)
	if status != http.StatusOK {
		c.t.Fatalf("token: %d %v", status, tok)
	}
	access, _ = tok["access_token"].(string)
	refresh, _ = tok["refresh_token"].(string)
	if !strings.HasPrefix(access, "pha_") || !strings.HasPrefix(refresh, "phr_") || tok["token_type"] != "Bearer" {
		c.t.Fatalf("token answer: %v", tok)
	}
	return access, refresh
}

func (c *oauthClient) refresh(token string) (int, map[string]any) {
	return c.form("/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {c.clientID}})
}

// mcpStatus reports the HTTP status of an MCP initialize with the token.
func mcpStatus(t *testing.T, e *apptest.Env, token string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, e.Server.URL+"/api/v1/mcp", strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestOAuthDiscoveryFromTheMCPEndpoint(t *testing.T) {
	e := apptest.Start(t)
	resp, err := http.Post(e.Server.URL+"/api/v1/mcp", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	challenge := resp.Header.Get("WWW-Authenticate")
	want := `resource_metadata="` + e.Server.URL + `/.well-known/oauth-protected-resource/api/v1/mcp"`
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(challenge, want) {
		t.Fatalf("401 challenge = %d %q", resp.StatusCode, challenge)
	}
	get := func(path string) map[string]any {
		t.Helper()
		r, err := http.Get(e.Server.URL + path)
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, err, r.StatusCode)
		}
		defer r.Body.Close()
		var m map[string]any
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	for _, p := range []string{"/.well-known/oauth-protected-resource/api/v1/mcp", "/.well-known/oauth-protected-resource"} {
		m := get(p)
		if m["resource"] != e.Server.URL+"/api/v1/mcp" || m["authorization_servers"].([]any)[0] != e.Server.URL {
			t.Fatalf("%s = %v", p, m)
		}
	}
	as := get("/.well-known/oauth-authorization-server")
	if as["issuer"] != e.Server.URL || as["token_endpoint"] != e.Server.URL+"/oauth/token" || as["registration_endpoint"] != e.Server.URL+"/oauth/register" ||
		len(as["code_challenge_methods_supported"].([]any)) != 1 || as["code_challenge_methods_supported"].([]any)[0] != "S256" {
		t.Fatalf("authorization server metadata = %v", as)
	}
	for _, s := range as["scopes_supported"].([]any) {
		if strings.HasPrefix(s.(string), "settings.") || strings.HasPrefix(s.(string), "users.") || s == "tokens.manage" || s == "history.write" {
			t.Fatalf("scope %v must not be grantable to an app", s)
		}
	}
}

func TestOAuthConnectsAnMCPClient(t *testing.T) {
	e := apptest.Start(t)
	c := newOAuthClient(t, e, "http://127.0.0.1:53111/callback")

	// The consent page shows who asks and what for.
	_, loc, _ := c.authorize(nil)
	var req struct {
		ClientName   string `json:"client_name"`
		ClientKind   string `json:"client_kind"`
		RedirectHost string `json:"redirect_host"`
		Scopes       []struct {
			Scope                string
			Requested, Available bool
		} `json:"scopes"`
	}
	e.Admin.MustDo(http.MethodGet, "/oauth/request?req="+loc.Query().Get("req"), nil, 200, &req)
	if req.ClientName != "Test agent" || req.ClientKind != "dynamic" || req.RedirectHost != "this computer" || len(req.Scopes) != 5 {
		t.Fatalf("request = %+v", req)
	}
	for _, s := range req.Scopes {
		if want := s.Scope == "playback.read" || s.Scope == "history.read"; s.Requested != want || !s.Available {
			t.Fatalf("scope %+v", s)
		}
	}

	access, _ := c.connect(e.Admin, "playback.read", "history.read")
	cs := mcpSession(t, e, access)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) == 0 {
		t.Fatalf("list tools: %v", err)
	}
	var plays struct {
		Items []any `json:"items"`
	}
	callTool(t, cs, "list_plays", map[string]any{}, &plays)
	// A permission that was not granted is refused, even though the user holds it.
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "pause", Arguments: map[string]any{}})
	if err == nil && !res.IsError {
		t.Fatalf("pause without playback.control succeeded: %s", toolText(res))
	}

	// The token is for the MCP endpoint only.
	if r := e.WithToken(access).Do(http.MethodGet, "/plays", nil); r.Status != http.StatusUnauthorized {
		t.Fatalf("OAuth token on a REST route = %d", r.Status)
	}
	if r := e.WithToken(access).Do(http.MethodGet, "/auth/session", nil); r.Status == http.StatusOK && strings.Contains(string(r.Body), `"admin"`) {
		t.Fatalf("OAuth token read the session: %s", r.Body)
	}

	// It shows as a connected app, and disconnecting ends it at once.
	var apps struct {
		Items []struct {
			ID         string   `json:"id"`
			ClientName string   `json:"client_name"`
			Scopes     []string `json:"scopes"`
		} `json:"items"`
	}
	e.Admin.MustDo(http.MethodGet, "/oauth/grants", nil, 200, &apps)
	if len(apps.Items) != 1 || apps.Items[0].ClientName != "Test agent" || len(apps.Items[0].Scopes) != 2 {
		t.Fatalf("connected apps = %+v", apps)
	}
	member := e.NewMember("mia")
	if r := member.Do(http.MethodDelete, "/oauth/grants/"+apps.Items[0].ID, nil); r.Status != http.StatusNotFound {
		t.Fatalf("a member disconnected someone else's app: %d", r.Status)
	}
	e.Admin.MustDo(http.MethodDelete, "/oauth/grants/"+apps.Items[0].ID, nil, 204, nil)
	if s := mcpStatus(t, e, access); s != http.StatusUnauthorized {
		t.Fatalf("MCP after disconnect = %d", s)
	}
	seen := map[string]bool{}
	for _, a := range e.AuditActions() {
		seen[a] = true
	}
	if !seen["oauth.approve:success"] || !seen["oauth.connect:success"] || !seen["oauth.revoke:success"] {
		t.Fatalf("audit = %v", e.AuditActions())
	}
}

func TestOAuthAuthorizeRefusals(t *testing.T) {
	e := apptest.Start(t)
	c := newOAuthClient(t, e, "https://agent.example/cb")
	for _, tc := range []struct {
		name    string
		over    map[string]string
		wantErr string // unused: no refusal is ever redirected (kept for the reader)
	}{
		{"unregistered redirect", map[string]string{"redirect_uri": "https://evil.example/cb"}, ""},
		{"redirect with extra path", map[string]string{"redirect_uri": "https://agent.example/cb/x"}, ""},
		{"missing redirect", map[string]string{"redirect_uri": ""}, ""},
		{"unknown client", map[string]string{"client_id": "phc_nope"}, ""},
		{"no pkce", map[string]string{"code_challenge": "", "code_challenge_method": ""}, "invalid_request"},
		{"plain pkce", map[string]string{"code_challenge_method": "plain"}, "invalid_request"},
		{"short challenge", map[string]string{"code_challenge": "abc"}, "invalid_request"},
		{"implicit", map[string]string{"response_type": "token"}, "unsupported_response_type"},
		{"other resource", map[string]string{"resource": "https://other.example/mcp"}, "invalid_target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Anyone can register any redirect address, so a refusal is shown
			// here and never bounces the browser to the client.
			status, loc, body := c.authorize(tc.over)
			if status != http.StatusBadRequest || loc.String() != "" || !strings.Contains(body, "cannot be connected") {
				t.Fatalf("got %d, Location %q", status, loc)
			}
		})
	}
}

func TestOAuthRegistrationRules(t *testing.T) {
	e := apptest.Start(t)
	c := &oauthClient{t: t, e: e, http: http.DefaultClient}
	for _, tc := range []struct {
		name string
		in   map[string]any
		ok   bool
	}{
		{"https", map[string]any{"redirect_uris": []string{"https://a.example/cb"}}, true},
		{"loopback", map[string]any{"redirect_uris": []string{"http://localhost/cb", "http://[::1]:9/cb"}}, true},
		{"app scheme", map[string]any{"redirect_uris": []string{"cursor://anysphere.cursor-mcp/oauth/callback"}}, true},
		{"none", map[string]any{"client_name": "x"}, false},
		{"plain http", map[string]any{"redirect_uris": []string{"http://a.example/cb"}}, false},
		{"javascript", map[string]any{"redirect_uris": []string{"javascript:alert(1)"}}, false},
		{"browser launcher", map[string]any{"redirect_uris": []string{"microsoft-edge:https://evil.example/"}}, false},
		{"web address inside an app scheme", map[string]any{"redirect_uris": []string{"myapp:https://evil.example/"}}, false},
		{"look-alike host", map[string]any{"redirect_uris": []string{"https://аpple.example/cb"}}, false},
		{"data", map[string]any{"redirect_uris": []string{"data:text/html,x"}}, false},
		{"fragment", map[string]any{"redirect_uris": []string{"https://a.example/cb#x"}}, false},
		{"credentials", map[string]any{"redirect_uris": []string{"https://u:p@a.example/cb"}}, false},
		{"confidential", map[string]any{"redirect_uris": []string{"https://a.example/cb"}, "token_endpoint_auth_method": "client_secret_basic"}, false},
		{"password grant", map[string]any{"redirect_uris": []string{"https://a.example/cb"}, "grant_types": []string{"password"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := c.postJSON("/oauth/register", tc.in)
			if (status == http.StatusCreated) != tc.ok {
				t.Fatalf("status %d %v", status, body)
			}
		})
	}
	// A name cannot carry control characters or text-direction tricks onto the consent page.
	e.Clock.Advance(10 * time.Minute) // past the registration rate limit
	_, body := c.postJSON("/oauth/register", map[string]any{"client_name": "Good\u202eapp\n\x00", "redirect_uris": []string{"https://a.example/cb"}})
	if body["client_name"] != "Goodapp" {
		t.Fatalf("client_name = %q", body["client_name"])
	}
}

func TestOAuthLoopbackPortIsFree(t *testing.T) {
	e := apptest.Start(t)
	c := newOAuthClient(t, e, "http://127.0.0.1/callback")
	for uri, ok := range map[string]bool{
		"http://127.0.0.1:49152/callback":        true,
		"http://127.0.0.1:49152/other":           false,
		"http://localhost:49152/callback":        false,
		"http://127.0.0.1.evil.example/callback": false,
	} {
		status, _, _ := c.authorize(map[string]string{"redirect_uri": uri})
		if (status == http.StatusFound) != ok {
			t.Errorf("%s: status %d, want ok=%v", uri, status, ok)
		}
	}
}

func TestOAuthConsentNeedsTheUser(t *testing.T) {
	e := apptest.Start(t)
	c := newOAuthClient(t, e, "https://agent.example/cb")
	_, loc, _ := c.authorize(nil)
	req := loc.Query().Get("req")
	decision := map[string]any{"req": req, "approve": true, "scopes": []string{"playback.read"}}

	if r := e.NewBrowser().Do(http.MethodPost, "/oauth/request/decision", decision); r.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous decision = %d", r.Status)
	}
	// An API token is not a person: it cannot approve an app.
	tok := e.CreateToken("root", true)
	if r := e.WithToken(tok).Do(http.MethodPost, "/oauth/request/decision", decision); r.Status != http.StatusForbidden {
		t.Fatalf("token decision = %d %s", r.Status, r.Body)
	}
	// A session without its CSRF token (a forged cross-site post) is refused.
	forged := e.SignIn("admin", apptest.AdminPassword)
	forged.SetCSRF("")
	if r := forged.Do(http.MethodPost, "/oauth/request/decision", decision); r.Status != http.StatusForbidden {
		t.Fatalf("decision without CSRF = %d", r.Status)
	}
	// Only what an app may hold, and only what the user holds.
	for _, scopes := range [][]string{{"settings.write"}, {"tokens.manage"}, {"history.write"}, {"nope"}, {}} {
		if r := e.Admin.Do(http.MethodPost, "/oauth/request/decision", map[string]any{"req": req, "approve": true, "scopes": scopes}); r.Status != http.StatusUnprocessableEntity {
			t.Fatalf("scopes %v = %d %s", scopes, r.Status, r.Body)
		}
	}
	member := e.NewMember("mia")
	if r := member.Do(http.MethodPost, "/oauth/request/decision", map[string]any{"req": req, "approve": true, "scopes": []string{"playback.control"}}); r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("member granted playback.control: %d", r.Status)
	}
	// Refusing tells the client, and the request cannot be decided twice.
	var out struct {
		RedirectTo string `json:"redirect_to"`
	}
	e.Admin.MustDo(http.MethodPost, "/oauth/request/decision", map[string]any{"req": req, "approve": false}, 200, &out)
	if u, _ := url.Parse(out.RedirectTo); u.Query().Get("error") != "access_denied" || u.Query().Get("code") != "" {
		t.Fatalf("refusal redirect = %q", out.RedirectTo)
	}
	if r := e.Admin.Do(http.MethodPost, "/oauth/request/decision", decision); r.Status != http.StatusNotFound {
		t.Fatalf("second decision = %d", r.Status)
	}
	// A request left alone expires.
	_, loc, _ = c.authorize(nil)
	e.Clock.Advance(11 * time.Minute)
	if r := e.Admin.Do(http.MethodGet, "/oauth/request?req="+loc.Query().Get("req"), nil); r.Status != http.StatusNotFound {
		t.Fatalf("expired request = %d", r.Status)
	}
}

func TestOAuthCodeExchangeRefusals(t *testing.T) {
	e := apptest.Start(t)
	c := newOAuthClient(t, e, "https://agent.example/cb")
	other := newOAuthClient(t, e, "https://agent.example/cb")
	for _, tc := range []struct {
		name string
		over map[string]string
		want string
	}{
		{"wrong verifier", map[string]string{"code_verifier": strings.Repeat("x", 50)}, "invalid_grant"},
		{"another client", map[string]string{"client_id": other.clientID}, "invalid_grant"},
		{"another redirect", map[string]string{"redirect_uri": "https://agent.example/other"}, "invalid_grant"},
		{"another resource", map[string]string{"resource": "https://other.example/mcp"}, "invalid_target"},
		{"client secret", map[string]string{"client_secret": "s3cret"}, "invalid_client"},
		{"other grant type", map[string]string{"grant_type": "client_credentials"}, "unsupported_grant_type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := c.approve(e.Admin, "playback.read")
			status, body := c.exchange(code, tc.over)
			if status < 400 || body["error"] != tc.want || body["access_token"] != nil {
				t.Fatalf("got %d %v", status, body)
			}
			if tc.want == "invalid_grant" {
				// The failed attempt spent the code.
				if status, body := c.exchange(code, nil); status != http.StatusBadRequest {
					t.Fatalf("code still valid after a failed exchange: %v", body)
				}
			}
		})
	}
	t.Run("expired code", func(t *testing.T) {
		code := c.approve(e.Admin, "playback.read")
		e.Clock.Advance(3 * time.Minute)
		if status, body := c.exchange(code, nil); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
			t.Fatalf("got %d %v", status, body)
		}
	})
	t.Run("replayed code ends what it obtained", func(t *testing.T) {
		code := c.approve(e.Admin, "playback.read")
		status, tok := c.exchange(code, nil)
		if status != 200 {
			t.Fatalf("first exchange: %v", tok)
		}
		access := tok["access_token"].(string)
		if s := mcpStatus(t, e, access); s != http.StatusOK {
			t.Fatalf("MCP with a fresh token = %d", s)
		}
		if status, body := c.exchange(code, nil); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
			t.Fatalf("replay: %d %v", status, body)
		}
		if s := mcpStatus(t, e, access); s != http.StatusUnauthorized {
			t.Fatalf("MCP after a code replay = %d", s)
		}
	})
}

func TestOAuthRefreshRotatesAndDetectsReuse(t *testing.T) {
	e := apptest.Start(t)
	c := newOAuthClient(t, e, "https://agent.example/cb")
	access1, refresh1 := c.connect(e.Admin, "playback.read")

	status, tok := c.refresh(refresh1)
	if status != 200 {
		t.Fatalf("refresh: %v", tok)
	}
	access2, refresh2 := tok["access_token"].(string), tok["refresh_token"].(string)
	if access2 == access1 || refresh2 == refresh1 || tok["scope"] != "playback.read" {
		t.Fatalf("refresh answer: %v", tok)
	}
	if s := mcpStatus(t, e, access1); s != http.StatusUnauthorized {
		t.Fatalf("old access token after refresh = %d", s)
	}
	if s := mcpStatus(t, e, access2); s != http.StatusOK {
		t.Fatalf("new access token = %d", s)
	}
	// A refresh token is not an access token, and the reverse.
	if s := mcpStatus(t, e, refresh2); s != http.StatusUnauthorized {
		t.Fatalf("refresh token on MCP = %d", s)
	}
	if status, _ := c.refresh(access2); status != http.StatusBadRequest {
		t.Fatalf("access token as refresh token = %d", status)
	}
	// Access tokens expire.
	e.Clock.Advance(61 * time.Minute)
	if s := mcpStatus(t, e, access2); s != http.StatusUnauthorized {
		t.Fatalf("expired access token = %d", s)
	}
	// The first refresh token again: someone else holds a copy. Everything ends.
	if status, body := c.refresh(refresh1); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Fatalf("reused refresh token: %d %v", status, body)
	}
	if status, body := c.refresh(refresh2); status != http.StatusBadRequest {
		t.Fatalf("refresh after reuse was detected: %d %v", status, body)
	}
	var revokes int
	for _, a := range e.AuditActions() {
		if a == "oauth.revoke:success" {
			revokes++
		}
	}
	if revokes != 1 {
		t.Fatalf("the reuse was audited %d times: %v", revokes, e.AuditActions())
	}
	var apps struct {
		Items []any `json:"items"`
	}
	// (the clock moved past the session's idle time: sign in again)
	e.SignIn("admin", apptest.AdminPassword).MustDo(http.MethodGet, "/oauth/grants", nil, 200, &apps)
	if len(apps.Items) != 0 {
		t.Fatalf("grant still listed after reuse: %v", apps.Items)
	}
}

func TestOAuthTokensFollowTheUser(t *testing.T) {
	e := apptest.Start(t)
	c := newOAuthClient(t, e, "https://agent.example/cb")
	member := e.NewMember("mia")
	access, refresh := c.connect(member, "playback.read", "history.read")
	if s := mcpStatus(t, e, access); s != http.StatusOK {
		t.Fatalf("member token = %d", s)
	}
	t.Run("revocation endpoint", func(t *testing.T) {
		c2 := newOAuthClient(t, e, "https://agent.example/cb")
		a, r := c2.connect(member, "playback.read")
		if status, _ := c2.form("/oauth/revoke", url.Values{"token": {"phr_unknown"}}); status != 200 {
			t.Fatalf("revoking an unknown token = %d", status)
		}
		if status, _ := c2.form("/oauth/revoke", url.Values{"token": {r}}); status != 200 {
			t.Fatalf("revoke = %d", status)
		}
		if s := mcpStatus(t, e, a); s != http.StatusUnauthorized {
			t.Fatalf("after revoke = %d", s)
		}
	})
	t.Run("grant lifetime", func(t *testing.T) {
		e2 := apptest.Start(t, apptest.WithConfig(func(cfg *config.Config) { cfg.MCP.OAuth.GrantTTL = 2 * time.Hour }))
		c2 := newOAuthClient(t, e2, "https://agent.example/cb")
		_, r := c2.connect(e2.Admin, "playback.read")
		e2.Clock.Advance(90 * time.Minute)
		status, tok := c2.refresh(r)
		if status != 200 || tok["expires_in"].(float64) > 30*60 {
			t.Fatalf("refresh near the end of the grant: %d %v", status, tok)
		}
		e2.Clock.Advance(31 * time.Minute)
		if status, _ := c2.refresh(tok["refresh_token"].(string)); status != http.StatusBadRequest {
			t.Fatalf("refresh after the grant ended = %d", status)
		}
	})
	// Disabling the user stops the app.
	if _, err := e.App.DB.W.Exec(`UPDATE users SET disabled_at = 1 WHERE username = 'mia'`); err != nil {
		t.Fatal(err)
	}
	if s := mcpStatus(t, e, access); s != http.StatusUnauthorized {
		t.Fatalf("disabled user's token = %d", s)
	}
	if status, _ := c.refresh(refresh); status != http.StatusBadRequest {
		t.Fatalf("disabled user's refresh = %d", status)
	}
}

func TestOAuthSwitches(t *testing.T) {
	t.Run("registration off", func(t *testing.T) {
		e := apptest.Start(t, apptest.WithConfig(func(c *config.Config) { c.MCP.OAuth.DynamicRegistration = false }))
		c := &oauthClient{t: t, e: e, http: http.DefaultClient}
		if status, _ := c.postJSON("/oauth/register", map[string]any{"redirect_uris": []string{"https://a.example/cb"}}); status != http.StatusForbidden {
			t.Fatalf("register = %d", status)
		}
		r, err := http.Get(e.Server.URL + "/.well-known/oauth-authorization-server")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		if m["registration_endpoint"] != nil {
			t.Fatalf("registration endpoint advertised: %v", m)
		}
	})
	t.Run("client cap", func(t *testing.T) {
		e := apptest.Start(t, apptest.WithConfig(func(c *config.Config) { c.MCP.OAuth.MaxClients = 2 }))
		kept := newOAuthClient(t, e, "https://agent.example/cb")
		access, _ := kept.connect(e.Admin, "playback.read")
		c := &oauthClient{t: t, e: e, http: http.DefaultClient}
		in := map[string]any{"redirect_uris": []string{"https://a.example/cb"}}
		if status, _ := c.postJSON("/oauth/register", in); status != http.StatusCreated {
			t.Fatalf("second client = %d", status)
		}
		if status, _ := c.postJSON("/oauth/register", in); status != http.StatusServiceUnavailable {
			t.Fatalf("over the cap = %d", status)
		}
		// Clients nobody approved make room after ten minutes; approved ones stay.
		e.Clock.Advance(11 * time.Minute)
		if status, _ := c.postJSON("/oauth/register", in); status != http.StatusCreated {
			t.Fatalf("after unapproved clients aged out = %d", status)
		}
		if status, tok := kept.refresh(func() string {
			_, r := kept.connect(e.SignIn("admin", apptest.AdminPassword), "playback.read")
			return r
		}()); status != 200 {
			t.Fatalf("approved client was evicted: %v", tok)
		}
		_ = access
	})
	t.Run("registration switched off later", func(t *testing.T) {
		e := apptest.Start(t)
		c := newOAuthClient(t, e, "https://agent.example/cb")
		if _, err := e.App.DB.W.Exec(`UPDATE oauth_clients SET kind = 'metadata'`); err != nil { // as if metadata_documents were on, then off
			t.Fatal(err)
		}
		e.App.Svc.OAuth.Opts.MetadataDocs = false
		if status, _, _ := c.authorize(nil); status != http.StatusBadRequest {
			t.Fatalf("a stored client of a switched-off kind was accepted: %d", status)
		}
	})
	t.Run("an app that asks for nothing is offered reading only", func(t *testing.T) {
		e := apptest.Start(t)
		c := newOAuthClient(t, e, "https://agent.example/cb")
		_, loc, _ := c.authorize(map[string]string{"scope": "openid profile"})
		var req struct {
			Scopes []struct {
				Scope     string `json:"scope"`
				Requested bool   `json:"requested"`
			} `json:"scopes"`
		}
		e.Admin.MustDo(http.MethodGet, "/oauth/request?req="+loc.Query().Get("req"), nil, 200, &req)
		for _, sc := range req.Scopes {
			if sc.Requested != strings.HasSuffix(sc.Scope, ".read") {
				t.Fatalf("scope %+v", sc)
			}
		}
	})
	t.Run("oauth off", func(t *testing.T) {
		e := apptest.Start(t, apptest.WithConfig(func(c *config.Config) { c.MCP.OAuth.Enabled = false }))
		resp, err := http.Post(e.Server.URL+"/oauth/token", "application/x-www-form-urlencoded", strings.NewReader("grant_type=refresh_token"))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		if json.NewDecoder(resp.Body).Decode(&m) == nil && m["error"] != nil {
			t.Fatalf("token endpoint answered with OAuth off: %v", m)
		}
		r2, err := http.Post(e.Server.URL+"/api/v1/mcp", "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		r2.Body.Close()
		if strings.Contains(r2.Header.Get("WWW-Authenticate"), "resource_metadata") {
			t.Fatal("resource metadata advertised with OAuth off")
		}
	})
}

// The consent page must survive a sign-in through the identity provider: the
// page to return to travels with the flow, and only a path on this site does.
func TestOIDCSignInReturnsToTheRequestedPage(t *testing.T) {
	idp := newFakeIdP(t)
	e := oidcEnv(t, idp, func(c *config.Config) { c.Auth.OIDC.AllowProvisioning = true; c.Auth.PasswordLogin = false })
	login := func(start string) string {
		t.Helper()
		c := e.NewBrowser()
		r := c.Do(http.MethodGet, start, nil)
		if r.Status != 302 {
			t.Fatalf("%s: %d", start, r.Status)
		}
		if strings.HasPrefix(r.Header.Get("Location"), "/api/v1/auth/oidc/start") { // from the sign-in page
			r = c.Do(http.MethodGet, "!"+r.Header.Get("Location"), nil)
		}
		loc, _ := url.Parse(r.Header.Get("Location"))
		q := loc.Query()
		return c.Do(http.MethodGet, "/auth/oidc/callback?state="+url.QueryEscape(q.Get("state"))+"&code="+idp.approve(q.Get("nonce")), nil).Header.Get("Location")
	}
	consent := "/oauth/consent?req=abc123"
	for start, want := range map[string]string{
		"!/sign-in?next=" + url.QueryEscape(consent):                                      consent,
		"/auth/oidc/start?purpose=login&next=" + url.QueryEscape(consent):                 consent,
		"/auth/oidc/start?purpose=login&next=" + url.QueryEscape("https://evil.example/"): "/",
		"/auth/oidc/start?purpose=login&next=" + url.QueryEscape("//evil.example/"):       "/",
		"/auth/oidc/start?purpose=login&next=" + url.QueryEscape(`/\evil.example/`):       "/",
		"/auth/oidc/start?purpose=login&next=" + url.QueryEscape("/%2f%2fevil.example"):   "/",
		"/auth/oidc/start?purpose=login":                                                  "/",
	} {
		if got := login(start); got != want {
			t.Errorf("%s: sent to %q, want %q", start, got, want)
		}
	}
}

func TestMCPNowPlayingResource(t *testing.T) {
	e := apptest.Start(t)
	c := newOAuthClient(t, e, "https://agent.example/cb")
	access, _ := c.connect(e.Admin, "playback.read")
	cs := mcpSession(t, e, access)
	res, err := cs.ReadResource(context.Background(), &sdk.ReadResourceParams{URI: "playhead://now-playing"})
	if err != nil || len(res.Contents) != 1 || !strings.Contains(res.Contents[0].Text, "server_time") {
		t.Fatalf("now-playing: %v %+v", err, res)
	}
	// Without playback.read the resource is refused.
	access2, _ := c.connect(e.Admin, "history.read")
	if _, err := mcpSession(t, e, access2).ReadResource(context.Background(), &sdk.ReadResourceParams{URI: "playhead://now-playing"}); err == nil {
		t.Fatal("now-playing was readable without playback.read")
	}
}
