package oauthsrv

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/platform/reqmeta"
)

// ConsentPath is the web page that asks the user.
const ConsentPath = "/oauth/consent"

// Mount adds the endpoints clients call. They are at the root, outside the
// API prefix, and never read cookies: none of them acts for a signed-in user.
// Cross-origin reads are allowed for the same reason (browser-based clients).
func (s *Service) Mount(r chi.Router) {
	r.Get("/.well-known/oauth-protected-resource", s.cors(s.resourceMetadata))
	r.Get("/.well-known/oauth-protected-resource"+s.Opts.MCPPath, s.cors(s.resourceMetadata))
	r.Get("/.well-known/oauth-authorization-server", s.cors(s.serverMetadata))
	r.Get("/oauth/authorize", s.authorize)
	for _, p := range []string{"/oauth/register", "/oauth/token", "/oauth/revoke"} {
		r.Options(p, s.cors(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	}
	r.Post("/oauth/register", s.cors(s.register))
	r.Post("/oauth/token", s.cors(s.token))
	r.Post("/oauth/revoke", s.cors(s.revoke))
}

func (s *Service) cors(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, MCP-Protocol-Version")
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, e *Error) { writeJSON(w, e.Status, e) }

func scopeNames() []string {
	out := make([]string, len(Scopes))
	for i, p := range Scopes {
		out[i] = string(p)
	}
	return out
}

func (s *Service) resourceMetadata(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"resource": s.Resource(), "authorization_servers": []string{s.Opts.PublicURL}, "scopes_supported": scopeNames(),
		"bearer_methods_supported": []string{"header"}, "resource_name": "PlayHead",
	})
}

func (s *Service) serverMetadata(w http.ResponseWriter, _ *http.Request) {
	m := map[string]any{
		"issuer": s.Opts.PublicURL, "authorization_endpoint": s.Opts.PublicURL + "/oauth/authorize", "token_endpoint": s.Opts.PublicURL + "/oauth/token",
		"revocation_endpoint": s.Opts.PublicURL + "/oauth/revoke", "response_types_supported": []string{"code"}, "response_modes_supported": []string{"query"},
		"grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"}, "revocation_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported": scopeNames(), "authorization_response_iss_parameter_supported": true,
		"client_id_metadata_document_supported": s.Opts.MetadataDocs,
	}
	if s.Opts.DynamicRegistration {
		m["registration_endpoint"] = s.Opts.PublicURL + "/oauth/register"
	}
	writeJSON(w, http.StatusOK, m)
}

func ip(r *http.Request) string {
	if m := reqmeta.From(r.Context()); m.IP != "" {
		return m.IP
	}
	return r.RemoteAddr
}

func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	var in Registration
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		writeErr(w, oauthErr(http.StatusBadRequest, "invalid_client_metadata", "the body must be a JSON object"))
		return
	}
	out, e := s.Register(r.Context(), ip(r), in)
	if e != nil {
		writeErr(w, e)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// authorize starts the flow in the user's browser. It stores the request and
// hands over to the consent page, which asks for sign-in when needed.
func (s *Service) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	handle, err := s.Authorize(r.Context(), ip(r), AuthorizeParams{ResponseType: q.Get("response_type"), ClientID: q.Get("client_id"),
		RedirectURI: q.Get("redirect_uri"), Scope: q.Get("scope"), State: q.Get("state"), CodeChallenge: q.Get("code_challenge"),
		CodeChallengeMethod: q.Get("code_challenge_method"), Resource: q.Get("resource")})
	switch e := err.(type) { //nolint:errorlint // both are returned unwrapped by Authorize
	case nil:
		http.Redirect(w, r, ConsentPath+"?req="+url.QueryEscape(handle), http.StatusFound)
	case *Error:
		// Say it here; see Authorize for why nothing is redirected.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(e.Status)
		_, _ = w.Write([]byte(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">` +
			`<title>PlayHead</title><body style="font-family:system-ui,sans-serif;max-width:32rem;margin:15vh auto;padding:0 1.5rem;line-height:1.5">` +
			`<h1 style="font-size:1.25rem">This app cannot be connected</h1><p>` + html.EscapeString(e.Description) +
			`.</p><p>Nothing was shared. Close this page and try again from the app.</p></body></html>`))
	default:
		http.Error(w, "the request could not be handled", http.StatusInternalServerError)
	}
}

func (s *Service) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") || r.ParseForm() != nil {
		writeErr(w, invalidRequest("send the parameters as application/x-www-form-urlencoded"))
		return
	}
	f := r.PostForm
	if r.Header.Get("Authorization") != "" || f.Get("client_secret") != "" {
		writeErr(w, oauthErr(http.StatusUnauthorized, "invalid_client", "this server has public clients only: send client_id, without a secret"))
		return
	}
	out, e := s.Token(r.Context(), ip(r), TokenParams{GrantType: f.Get("grant_type"), Code: f.Get("code"), RedirectURI: f.Get("redirect_uri"),
		ClientID: f.Get("client_id"), CodeVerifier: f.Get("code_verifier"), RefreshToken: f.Get("refresh_token"), Resource: f.Get("resource")})
	if e != nil {
		writeErr(w, e)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) revoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.ParseForm() == nil {
		s.Revoke(r.Context(), ip(r), r.PostForm.Get("token"))
	}
	w.WriteHeader(http.StatusOK)
}

// ---------- operations for the signed-in user ----------

type requestIn struct {
	Req string `query:"req" required:"true" minLength:"20" maxLength:"100" doc:"The req parameter of the consent page."`
}

type decisionIn struct {
	Body struct {
		Req     string   `json:"req" minLength:"20" maxLength:"100"`
		Approve bool     `json:"approve"`
		Scopes  []string `json:"scopes,omitempty" maxItems:"20" doc:"The permissions to grant; required when approving."`
	}
}

type decisionOut struct {
	Body struct {
		RedirectTo string `json:"redirect_to" doc:"Send the browser here to finish."`
	}
}

type grantID struct {
	ID string `path:"id" maxLength:"64"`
}

// Register adds the consent and connected-app operations. They are for
// browser sessions; none is an MCP tool.
func (s *Service) RegisterOps(a *api.API) {
	tags := []string{"Connected apps"}
	api.Register(a, api.Op{ID: "get-oauth-request", Method: http.MethodGet, Path: "/oauth/request", Summary: "Show an app's request to connect",
		Description: "What the consent page shows: which app asks, where the answer goes and which permissions it wants.",
		Tags:        tags, Permission: auth.PermPlaybackRead, MCP: api.MCPNone},
		func(ctx context.Context, in *requestIn) (*struct{ Body *Request }, error) {
			r, err := s.GetRequest(ctx, in.Req)
			if err != nil {
				return nil, err
			}
			return &struct{ Body *Request }{Body: r}, nil
		})
	api.Register(a, api.Op{ID: "decide-oauth-request", Method: http.MethodPost, Path: "/oauth/request/decision", Summary: "Approve or refuse an app",
		Tags: tags, Permission: auth.PermPlaybackRead, MCP: api.MCPNone},
		func(ctx context.Context, in *decisionIn) (*decisionOut, error) {
			to, err := s.Decide(ctx, in.Body.Req, in.Body.Approve, in.Body.Scopes)
			if err != nil {
				return nil, err
			}
			out := &decisionOut{}
			out.Body.RedirectTo = to
			return out, nil
		})
	api.Register(a, api.Op{ID: "list-connected-apps", Method: http.MethodGet, Path: "/oauth/grants", Summary: "List the connected apps",
		Description: "Apps that were approved to use PlayHead through MCP: your own, or everyone's if you manage users.",
		Tags:        tags, Permission: auth.PermTokensManage, MCP: api.MCPNone},
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Items []Grant `json:"items"`
			}
		}, error) {
			list, err := s.Grants(ctx)
			if err != nil {
				return nil, err
			}
			out := &struct {
				Body struct {
					Items []Grant `json:"items"`
				}
			}{}
			out.Body.Items = list
			return out, nil
		})
	api.Register(a, api.Op{ID: "disconnect-app", Method: http.MethodDelete, Path: "/oauth/grants/{id}", Summary: "Disconnect an app",
		Description: "Ends the app's access at once. It can ask to connect again.",
		Tags:        tags, Permission: auth.PermTokensManage, Status: http.StatusNoContent, MCP: api.MCPNone},
		func(ctx context.Context, in *grantID) (*struct{}, error) { return nil, s.RevokeGrant(ctx, in.ID) })
}
