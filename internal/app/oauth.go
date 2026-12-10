package app

import (
	"time"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/oauthsrv"
)

// wireOAuth builds the OAuth authorization server for MCP clients. Its
// operations are always registered; its endpoints are served, and its tokens
// accepted, only when mcp.oauth.enabled is true.
func wireOAuth(a *App, s *Services) error {
	if a == nil {
		s.registrars = append(s.registrars, (&oauthsrv.Service{}).RegisterOps)
		return nil
	}
	c := a.Cfg.MCP.OAuth
	mcpPath := api.Prefix + "/mcp"
	srv := oauthsrv.New(s.Deps, oauthsrv.Options{PublicURL: a.Cfg.HTTP.PublicURL, MCPPath: mcpPath, DynamicRegistration: c.DynamicRegistration,
		MetadataDocs: c.MetadataDocuments, AccessTTL: c.AccessTokenTTL, RefreshTTL: c.RefreshTokenTTL, GrantTTL: c.GrantTTL, MaxClients: c.MaxClients,
		FetchPolicy: a.fetchPolicy}, a.Log)
	s.OAuth = srv
	s.registrars = append(s.registrars, srv.RegisterOps)
	if !a.Cfg.MCP.Enabled || !c.Enabled {
		return nil
	}
	a.rootRoutes = append(a.rootRoutes, srv.Mount)
	a.oauthMetadataURL = srv.ResourceMetadataURL()
	a.Auth.AcceptOAuth(mcpPath, oauthsrv.AccessPrefix, srv.Authenticate)
	a.RegisterJob(Job{Name: "oauth.purge", Interval: time.Hour, RunAtStart: true, Run: srv.Purge})
	return nil
}
