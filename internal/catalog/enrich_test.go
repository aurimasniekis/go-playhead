package catalog

import (
	"context"
	"testing"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/domain"
	"github.com/aurimasniekis/go-playhead/internal/platform/clock"
	"github.com/aurimasniekis/go-playhead/internal/spotify"
)

// TestGetBudgetIgnoresCallsNeverSent: a call refused before a request was sent
// does not use up the hourly budget.
func TestGetBudgetIgnoresCallsNeverSent(t *testing.T) {
	for name, err := range map[string]error{
		"busy":          spotify.ErrBusy,
		"not connected": spotify.ErrNotConnected,
		"not config":    spotify.ErrNotConfigured,
		"reauth":        spotify.ErrReauthRequired,
	} {
		t.Run(name, func(t *testing.T) {
			e := &Enricher{Deps: domain.Deps{Clock: clock.NewFake(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))}, PerHour: 2}
			e.Get = func(context.Context, string, any) (bool, error) { return false, err }
			for range 5 {
				if _, got := e.get(context.Background(), "/x", nil); got != err {
					t.Fatalf("get: %v, want %v", got, err)
				}
			}
			if len(e.recent) != 0 {
				t.Fatalf("%d calls counted against the budget", len(e.recent))
			}
		})
	}
	// A call that was sent counts, and the budget then stops the run.
	e := &Enricher{Deps: domain.Deps{Clock: clock.NewFake(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))}, PerHour: 2}
	e.Get = func(context.Context, string, any) (bool, error) { return true, nil }
	for range 2 {
		if _, err := e.get(context.Background(), "/x", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.get(context.Background(), "/x", nil); err != errBudget {
		t.Fatalf("third call: %v, want the budget error", err)
	}
}
