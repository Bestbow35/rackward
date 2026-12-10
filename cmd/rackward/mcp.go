package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/mcp"
)

// stdin is the bridge's input (tests swap it).
var stdin io.Reader = os.Stdin

// mcpCmd is `rackward mcp`: a stdio bridge to a Rackward's /mcp for MCP
// clients that only start local commands (M31, decision 0071). stdout is the
// protocol; everything else goes to stderr.
func mcpCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rawURL := fs.String("url", os.Getenv("RACKWARD_MCP_URL"), "Rackward's address, e.g. http://rackward:8080 (env RACKWARD_MCP_URL)")
	tokenFile := fs.String("token-file", os.Getenv("RACKWARD_MCP_TOKEN_FILE"), "file holding an API token with the mcp scope (env RACKWARD_MCP_TOKEN_FILE)")
	timeout := fs.Duration("timeout", time.Minute, "longest wait for one answer")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	endpoint, err := mcpEndpoint(*rawURL)
	if err != nil {
		fmt.Fprintf(stderr, "rackward mcp: %v\n", err)
		return 2
	}
	token := ""
	if *tokenFile != "" {
		b, err := os.ReadFile(*tokenFile) //nolint:gosec // G703: the token file the person names on their own command line
		if err != nil {
			fmt.Fprintf(stderr, "rackward mcp: %v\n", err)
			return 1
		}
		token = strings.TrimSpace(string(b))
		if !strings.HasPrefix(token, "rwt_") {
			fmt.Fprintf(stderr, "rackward mcp: %s doesn't hold a Rackward API token (rwt_…)\n", *tokenFile)
			return 1
		}
		if st, err := os.Stat(*tokenFile); err == nil && st.Mode().Perm()&0o077 != 0 { //nolint:gosec // G703: same file
			fmt.Fprintf(stderr, "rackward mcp: warning: %s can be read by other users (chmod 600 it)\n", *tokenFile)
		}
	}
	b := &mcp.Bridge{URL: endpoint, Token: token, Timeout: *timeout,
		Log: slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))}
	if err := b.Run(ctx, stdin, stdout); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "rackward mcp: %v\n", err)
		return 1
	}
	return 0
}

// mcpEndpoint turns "http://host:8080" (or …/mcp) into the /mcp address.
func mcpEndpoint(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("-url is required, e.g. -url http://rackward:8080")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("-url %q: give http(s)://host[:port]", raw)
	}
	if u.User != nil || u.RawQuery != "" {
		return "", errors.New("-url: no user, password or query in the address (the token goes in -token-file)")
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/mcp") {
		u.Path += "/mcp"
	}
	return u.String(), nil
}
