package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPEndpoint(t *testing.T) {
	for in, want := range map[string]string{"http://rackward:8080": "http://rackward:8080/mcp", "https://r.lab/": "https://r.lab/mcp",
		"http://r:8080/mcp": "http://r:8080/mcp", "http://r/sub": "http://r/sub/mcp"} {
		if got, err := mcpEndpoint(in); err != nil || got != want {
			t.Errorf("mcpEndpoint(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "rackward:8080", "ftp://r", "http://u:p@r", "http://r/?token=x"} {
		if _, err := mcpEndpoint(bad); err == nil {
			t.Errorf("mcpEndpoint(%q) accepted", bad)
		}
	}
}

// rackward mcp relays stdin to /mcp with the token from its file, and says
// so on stderr when that file is readable by others.
func TestMCPCommand(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	tok := filepath.Join(dir, "token")
	if err := os.WriteFile(tok, []byte("rwt_abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := stdin
	defer func() { stdin = old }()
	stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"mcp", "-url", srv.URL, "-token-file", tok}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if strings.TrimSpace(out.String()) != `{"jsonrpc":"2.0","id":1,"result":{}}` || auth != "Bearer rwt_abc" {
		t.Errorf("out %q, auth %q", out.String(), auth)
	}
	if !strings.Contains(errb.String(), "can be read by other users") {
		t.Errorf("no warning about the token file's mode: %q", errb.String())
	}
	if err := os.WriteFile(tok, []byte("hunter2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"mcp", "-url", srv.URL, "-token-file", tok}, &out, &errb); code != 1 {
		t.Errorf("a file without a token: exit %d", code)
	}
}
