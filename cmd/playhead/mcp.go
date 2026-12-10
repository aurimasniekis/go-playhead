package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aurimasniekis/go-playhead/internal/app"
	"github.com/aurimasniekis/go-playhead/internal/mcp"
)

func init() { extraCommands["mcp"] = cmdMCP }

const mcpUsage = `Usage: playhead mcp <command>

  stdio [--endpoint URL]   Serve MCP over standard input/output for local agents. Tool calls are sent to a
                           running PlayHead (PLAYHEAD_ENDPOINT, default http://127.0.0.1:8080) with the API token
                           from PLAYHEAD_TOKEN or the file named by PLAYHEAD_TOKEN_FILE.
  tools                    Print the tool reference as Markdown.
`

func cmdMCP(args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && isHelp(args[0]) {
		fmt.Fprint(stdout, mcpUsage)
		return nil
	}
	if len(args) == 0 {
		fmt.Fprint(stderr, mcpUsage)
		return errors.New("mcp: expected stdio or tools")
	}
	desc := app.DescribeAPI("v1")
	switch args[0] {
	case "tools":
		s, err := mcp.New(desc, nil, mcp.Options{Version: version})
		if err != nil {
			return err
		}
		_, err = io.WriteString(stdout, s.Markdown())
		return err
	case "stdio":
		fs := flag.NewFlagSet("mcp stdio", flag.ContinueOnError)
		fs.SetOutput(stderr)
		endpoint := fs.String("endpoint", envOr("PLAYHEAD_ENDPOINT", "http://127.0.0.1:8080"), "PlayHead base URL")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		token, err := readToken()
		if err != nil {
			return err
		}
		s, err := mcp.New(desc, mcp.Remote{Endpoint: *endpoint, Client: &http.Client{Timeout: 60 * time.Second}}, mcp.Options{Version: version})
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return s.RunStdio(ctx, token)
	}
	return fmt.Errorf("mcp: unknown command %q", args[0])
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// readToken reads the API token from PLAYHEAD_TOKEN or PLAYHEAD_TOKEN_FILE (never argv).
func readToken() (string, error) {
	if v := os.Getenv("PLAYHEAD_TOKEN"); v != "" {
		return strings.TrimSpace(v), nil
	}
	if f := os.Getenv("PLAYHEAD_TOKEN_FILE"); f != "" {
		b, err := os.ReadFile(f) //nolint:gosec // operator-chosen path
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	return "", errors.New("set PLAYHEAD_TOKEN or PLAYHEAD_TOKEN_FILE to an API token (create one with: playhead admin token create)")
}
