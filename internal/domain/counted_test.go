package domain

import "testing"

func TestCountedPlaySQL(t *testing.T) {
	for _, tc := range []struct {
		alias   string
		percent int
		want    string
	}{
		{"p", 0, "1 = 1"},
		{"p", -5, "1 = 1"},
		{"p", 35, "(p.ended_at IS NULL OR p.uncertain = 1 OR p.duration_ms <= 0 OR p.listened_ms * 100 >= 35 * p.duration_ms)"},
		{"", 50, "(ended_at IS NULL OR uncertain = 1 OR duration_ms <= 0 OR listened_ms * 100 >= 50 * duration_ms)"},
		{"p", 250, "(p.ended_at IS NULL OR p.uncertain = 1 OR p.duration_ms <= 0 OR p.listened_ms * 100 >= 100 * p.duration_ms)"},
	} {
		if got := CountedPlay(tc.alias, tc.percent); got != tc.want {
			t.Errorf("CountedPlay(%q, %d) = %s, want %s", tc.alias, tc.percent, got, tc.want)
		}
	}
}
