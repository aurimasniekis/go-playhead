package acceptance_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aurimasniekis/go-playhead/internal/apptest"
	"github.com/aurimasniekis/go-playhead/internal/auth"
)

type bearer struct {
	token string
	base  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(r)
}

func mcpSession(t *testing.T, e *apptest.Env, token string) *sdk.ClientSession {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "test-agent", Version: "1"}, nil)
	tr := &sdk.StreamableClientTransport{Endpoint: e.Server.URL + "/api/v1/mcp", HTTPClient: &http.Client{Transport: bearer{token, http.DefaultTransport}}}
	cs, err := client.Connect(context.Background(), tr, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func toolText(r *sdk.CallToolResult) string {
	var sb strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}

func callTool(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any, out any) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil || res.IsError {
		t.Fatalf("%s: %v %s", name, err, toolText(res))
	}
	if out != nil {
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s: decode %v: %s", name, err, b)
		}
	}
}

func TestMCPListsToolsAndReadsSession(t *testing.T) {
	e := apptest.Start(t)
	ctx := context.Background()
	cs := mcpSession(t, e, e.CreateToken("assistant", false, auth.PermPlaybackRead))

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*sdk.Tool{}
	for _, tl := range tools.Tools {
		byName[tl.Name] = tl
	}
	if byName["whoami"] == nil || !byName["whoami"].Annotations.ReadOnlyHint {
		t.Fatalf("whoami tool missing or not read-only (have %d tools)", len(byName))
	}
	var who struct {
		Kind        string   `json:"kind"`
		Permissions []string `json:"permissions"`
	}
	callTool(t, cs, "whoami", nil, &who)
	if who.Kind != "token" || strings.Join(who.Permissions, ",") != "playback.read" {
		t.Fatalf("whoami %+v", who)
	}

	rr, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "playhead://summary"})
	if err != nil || !strings.Contains(rr.Contents[0].Text, `"version"`) {
		t.Fatalf("summary resource: %v", err)
	}
}

func TestMCPRefusesBrowserSessionsAndMissingTokens(t *testing.T) {
	e := apptest.Start(t)
	body := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	resp := e.Admin.Raw(http.MethodPost, "/mcp", body, "Content-Type", "application/json", "Accept", "application/json, text/event-stream")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("browser session on MCP: %d", resp.StatusCode)
	}
	resp = e.NewBrowser().Raw(http.MethodPost, "/mcp", strings.NewReader(`{}`), "Content-Type", "application/json")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous MCP: %d", resp.StatusCode)
	}
}
