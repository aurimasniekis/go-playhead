package spotify

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestErrTextDropsTheQuery(t *testing.T) {
	err := fmt.Errorf("call: %w", &url.Error{Op: "Get", URL: "https://api.example.com/v1/search?q=my+private+words&type=track", Err: errors.New("connection refused")})
	got := errText(err)
	if strings.Contains(got, "private") || strings.Contains(got, "?") || !strings.Contains(got, "/v1/search") || !strings.Contains(got, "connection refused") {
		t.Fatalf("%q", got)
	}
	if !strings.HasPrefix(got, "call: Get \"https://api.example.com/v1/search\": ") {
		t.Fatalf("the wrapping context was lost: %q", got)
	}
	if errText(errors.New("plain")) != "plain" {
		t.Fatal("a plain error changed")
	}
}
