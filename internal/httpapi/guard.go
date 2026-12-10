package httpapi

import (
	"net/http"

	"github.com/aurimasniekis/go-playhead/internal/api"
	"github.com/aurimasniekis/go-playhead/internal/auth"
)

// guard applies the same checks as API operations to a plain handler:
// authentication, sign-in limits, CSRF for unsafe browser requests and the
// permission.
func guard(w http.ResponseWriter, r *http.Request, perm auth.Permission) (*auth.Principal, bool) {
	p := auth.FromContext(r.Context())
	fail := func(e *api.Error) (*auth.Principal, bool) { api.WriteError(w, r, e); return nil, false }
	switch {
	case !p.Authenticated():
		return fail(api.Unauthorized())
	case p.Limit != auth.LimitNone:
		return fail(api.Errorf(http.StatusForbidden, string(p.Limit), "finish signing in first"))
	case r.Method != http.MethodGet && r.Method != http.MethodHead && p.Kind == auth.KindUser && !p.CSRFChecked:
		if p.CSRFOrigin != "" {
			return fail(api.Errorf(http.StatusForbidden, "origin_mismatch", "this page is open at "+p.CSRFOrigin+", but PlayHead only accepts changes from its public URL"))
		}
		return fail(api.Errorf(http.StatusForbidden, "csrf_invalid", "your session changed since this page loaded; reload the page and try again"))
	case !p.Can(perm):
		return fail(api.Forbidden("this action needs the " + string(perm) + " permission, which your account or token does not have"))
	}
	return p, true
}
