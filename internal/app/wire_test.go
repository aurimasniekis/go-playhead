package app

import (
	"strings"
	"testing"
)

// TestFeatureOrder keeps the explicit wiring order valid: every slice comes
// after the slices it needs, and the check itself catches misordering.
func TestFeatureOrder(t *testing.T) {
	if err := checkFeatureOrder(features); err != nil {
		t.Fatal(err)
	}
	noop := func(*App, *Services) error { return nil }
	for _, tc := range []struct {
		name string
		fs   []feature
		want string
	}{
		{"needs a later slice", []feature{{name: "tracker", needs: []string{"core"}, wire: noop}, {name: "core", wire: noop}}, "wired after it"},
		{"unknown dependency", []feature{{name: "core", wire: noop}, {name: "x", needs: []string{"nope"}, wire: noop}}, "unknown feature"},
		{"duplicate", []feature{{name: "core", wire: noop}, {name: "core", wire: noop}}, "listed twice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkFeatureOrder(tc.fs)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// TestWiringIsOrderSafe wires the real slices in the listed order, with and
// without an App.
func TestWiringIsOrderSafe(t *testing.T) {
	a := newTestApp(t)
	if a.Svc == nil || a.Svc.Deps.Changes == nil {
		t.Fatal("core services not wired")
	}
	if s := emptyServices(); s.AuthAPI == nil {
		t.Fatal("OpenAPI shells not wired")
	}
}
