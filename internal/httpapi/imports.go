package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/auth"
	"github.com/aurimasniekis/go-playhead/internal/importer"
)

// ImportUploadPath is the upload route, relative to the API prefix.
const ImportUploadPath = "/imports"

// Imports exposes the history imports.
type Imports struct {
	Svc *importer.Service
}

// Register adds the import operations. The upload itself is a browser route.
func (h *Imports) Register(a *api.API) {
	tags := []string{"History import"}
	api.Register(a, api.Op{ID: "list-imports", Method: http.MethodGet, Path: "/imports", Summary: "List the history imports",
		Description: "Uploaded Spotify history exports and how far each one is. Exports are uploaded in the web UI (Settings, Import).",
		Tags:        tags, Permission: auth.PermHistoryRead, MCP: api.MCPRead},
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Items []*importer.Batch `json:"items"`
			}
		}, error) {
			list, err := h.Svc.List(ctx)
			if err != nil {
				return nil, err
			}
			out := &struct {
				Body struct {
					Items []*importer.Batch `json:"items"`
				}
			}{}
			out.Body.Items = list
			return out, nil
		})
	api.Register(a, api.Op{ID: "get-import", Method: http.MethodGet, Path: "/imports/{id}", Summary: "Show one history import",
		Tags: tags, Permission: auth.PermHistoryRead, MCP: api.MCPRead},
		func(ctx context.Context, in *idPath) (*struct{ Body *importer.Batch }, error) {
			return body(h.Svc.Get(ctx, in.ID))
		})
	api.Register(a, api.Op{ID: "cancel-import", Method: http.MethodPost, Path: "/imports/{id}/cancel", Summary: "Stop a history import",
		Description: "Stops a queued or running import. Plays it already added stay; delete the import to remove them.",
		Tags:        tags, Permission: auth.PermHistoryWrite, MCP: api.MCPNone},
		func(ctx context.Context, in *idPath) (*struct{ Body *importer.Batch }, error) {
			return body(h.Svc.Cancel(ctx, in.ID))
		})
	api.Register(a, api.Op{ID: "delete-import", Method: http.MethodDelete, Path: "/imports/{id}", Summary: "Delete a history import and its plays",
		Description: "Removes the import and every play that came only from it. Plays PlayHead also recorded itself are kept.",
		Tags:        tags, Permission: auth.PermHistoryWrite, Status: http.StatusNoContent, Reauth: true, MCP: api.MCPNone},
		func(ctx context.Context, in *idPath) (*struct{}, error) { return nil, h.Svc.Delete(ctx, in.ID) })
}

// MountBrowserRoutes adds the upload: the raw file as the request body, its
// name in the filename query parameter. It is not an API operation because
// the body is a large binary stream.
func (h *Imports) MountBrowserRoutes(r chi.Router) { r.Post(ImportUploadPath, h.upload) }

func (h *Imports) upload(w http.ResponseWriter, r *http.Request) {
	if _, ok := guard(w, r, auth.PermHistoryWrite); !ok {
		return
	}
	b, err := h.Svc.Upload(r.Context(), r.URL.Query().Get("filename"), r.Body)
	if err != nil {
		api.WriteError(w, r, api.FromError(err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(b)
}
