package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Bestbow35/rackward/internal/mcp"
)

// The MCP server (M31, decision 0071) answers from these read routes only,
// served in-process. Every one is a GET: the reader can't reach anything else,
// so no tool can change the lab whatever a client sends.
var mcpRoutes = map[string]bool{
	"GET /api/devices":               true,
	"GET /api/devices/{id}":          true,
	"GET /api/devices/{id}/versions": true,
	"GET /api/devices/{id}/ports":    true,
	"GET /api/events":                true,
	"GET /api/services":              true,
	"GET /api/services/{id}":         true,
	"GET /api/alerts":                true,
	"GET /api/impact":                true,
	"GET /api/exposure":              true,
	"GET /api/backups":               true,
	"GET /api/updates":               true,
	"GET /api/routes":                true,
	"GET /api/ipam":                  true,
	"GET /api/notes":                 true,
	"GET /api/notes/{id}":            true,
	"GET /api/dr.md":                 true,
}

// maxMCPRead caps one in-process answer (the IPAM report of a big lab is the largest).
const maxMCPRead = 32 << 20

// mcpReader serves the MCP tools' GETs from the API's own mux, inside the
// auth middleware: the token was checked once, on POST /mcp.
type mcpReader struct {
	mux *http.ServeMux
}

func (m mcpReader) Get(ctx context.Context, path string) ([]byte, error) {
	u, err := url.Parse(path)
	if err != nil || u.IsAbs() || !strings.HasPrefix(u.Path, "/api/") {
		return nil, fmt.Errorf("mcp: %q is not an API path", path)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	req.RemoteAddr = "127.0.0.1:0"
	req = req.WithContext(forAssistant(forProgram(context.WithValue(req.Context(), sessionKey, "mcp"))))
	if _, pattern := m.mux.Handler(req); !mcpRoutes[pattern] {
		return nil, fmt.Errorf("mcp: %s is not a route the MCP server reads", u.Path)
	}
	rec := &memWriter{header: http.Header{}, status: http.StatusOK}
	m.mux.ServeHTTP(rec, req)
	if rec.over {
		return nil, &mcp.HTTPError{Status: http.StatusInsufficientStorage, Message: "the answer is too big"}
	}
	if rec.status != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		msg := http.StatusText(rec.status)
		if json.Unmarshal(rec.body.Bytes(), &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return nil, &mcp.HTTPError{Status: rec.status, Message: msg}
	}
	return rec.body.Bytes(), nil
}

// memWriter is an in-memory http.ResponseWriter.
type memWriter struct {
	header http.Header
	status int
	wrote  bool
	body   bytes.Buffer
	over   bool
}

func (w *memWriter) Header() http.Header { return w.header }

func (w *memWriter) WriteHeader(code int) {
	if !w.wrote {
		w.status, w.wrote = code, true
	}
}

func (w *memWriter) Write(b []byte) (int, error) {
	w.wrote = true
	if w.body.Len()+len(b) > maxMCPRead {
		w.over = true
		return 0, fmt.Errorf("mcp: answer over %d bytes", maxMCPRead)
	}
	return w.body.Write(b)
}
