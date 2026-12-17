package library

import "testing"

func TestKey(t *testing.T) {
	for in, want := range map[string]string{
		"spotify:track:4uLU6hMCjMI75M1A2tKUQC": "4ulu6hmcjmi75m1a2tkuqc",
		"37i9dQZF1DXcBWIGoYBM5M":               "37i9dqzf1dxcbwigoybm5m",
		"spotify:local:Artist:Album:Title:180": "local",
		"spotify:track:has.dot":                "local",
		"":                                     "local",
	} {
		if got := key(in); got != want {
			t.Errorf("key(%q) = %q, want %q", in, got, want)
		}
	}
}
