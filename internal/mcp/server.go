// Package mcp is Rackward's read-only MCP server (M31, decision 0071): the
// Streamable HTTP transport with JSON responses, tools only. Every tool answers
// from Rackward's own read routes through a Reader, which can only GET: nothing
// here can change the lab, and the package imports neither internal/actions
// nor internal/api (an import test holds it to that).
package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Reader GETs one of Rackward's read routes in-process, e.g.
// "/api/devices?q=pve". It returns the body of a 200 answer, or an *HTTPError.
type Reader interface {
	Get(ctx context.Context, path string) ([]byte, error)
}

// HTTPError is a read route's refusal (404 for an unknown device, 503 when a
// part of the store isn't there).
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Message) }

// Protocol revisions. Modern is the current one (stateless: every request
// carries its version in _meta); the legacy ones open with initialize.
const (
	Modern = "2026-07-28"
	Legacy = "2025-11-25"
)

var (
	modernVersions = []string{Modern}
	legacyVersions = []string{Legacy, "2025-06-18", "2025-03-26"}
)

// SupportedVersions lists every revision the server speaks, newest first.
func SupportedVersions() []string { return append(slices.Clone(modernVersions), legacyVersions...) }

// _meta keys of the 2026-07-28 revision.
const (
	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo   = "io.modelcontextprotocol/serverInfo"
)

// JSON-RPC and MCP error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
	codeHeaderMismatch = -32020
	codeBadVersion     = -32022
)

// MaxBody is the largest request accepted.
const MaxBody = 1 << 20

// cacheTTL is how long a client may keep server/discover and tools/list.
const cacheTTL = time.Hour

// Instructions are sent to the client with discovery and initialize.
const Instructions = "Rackward is a read-only view of a homelab: devices, cables and switch ports, services and their checks, " +
	"alerts, health, backups, updates, certificates, exposure to the internet, IP addresses, notes and the disaster " +
	"recovery plan, all discovered automatically. Every tool only reads; nothing can be changed through this server. " +
	"Name a device or service the way the lab does (its name, an address, a MAC or its ID); search finds names. " +
	"Lists are paged: pass next_cursor back as cursor for more."

// Server answers POST /mcp.
type Server struct {
	Reader  Reader
	Version string // Rackward's version, sent as the server's
	Log     *slog.Logger
	Timeout time.Duration // per request; default 30s
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type rpcParams struct {
	Meta            map[string]json.RawMessage `json:"_meta"`
	Name            string                     `json:"name"`
	Arguments       map[string]any             `json:"arguments"`
	Cursor          string                     `json:"cursor"`
	ProtocolVersion string                     `json:"protocolVersion"` // initialize (legacy)
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// failure is an error answer with its HTTP status.
type failure struct {
	status int
	err    rpcError
}

func fail(status, code int, msg string, data any) *failure {
	return &failure{status: status, err: rpcError{Code: code, Message: msg, Data: data}}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		// No stream to open (GET) and no session to end (DELETE).
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "this MCP server answers POST only", http.StatusMethodNotAllowed)
		return
	}
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/json" {
		writeRPC(w, http.StatusUnsupportedMediaType, nil, nil, &rpcError{Code: codeInvalidRequest, Message: "send application/json"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	if err != nil || len(body) > MaxBody {
		writeRPC(w, http.StatusRequestEntityTooLarge, nil, nil, &rpcError{Code: codeInvalidRequest, Message: "request too large or unreadable"})
		return
	}
	body = bytes.TrimSpace(body)
	if len(body) > 0 && body[0] == '[' {
		writeRPC(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeInvalidRequest, Message: "batches are not supported: send one message per request"})
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeRPC(w, http.StatusBadRequest, nil, nil, &rpcError{Code: codeParse, Message: "not JSON: " + err.Error()})
		return
	}
	if req.JSONRPC != "2.0" {
		writeRPC(w, http.StatusBadRequest, req.ID, nil, &rpcError{Code: codeInvalidRequest, Message: `jsonrpc must be "2.0"`})
		return
	}
	if req.Method == "" || len(req.ID) == 0 {
		// A notification (notifications/initialized, …) or a client's answer:
		// nothing to say back.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var p rpcParams
	if len(req.Params) > 0 && string(req.Params) != "null" {
		if err := json.Unmarshal(req.Params, &p); err != nil {
			writeRPC(w, http.StatusBadRequest, req.ID, nil, &rpcError{Code: codeInvalidParams, Message: "params: " + err.Error()})
			return
		}
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	result, f := s.dispatch(ctx, r.Header, req.Method, &p)
	if f != nil {
		writeRPC(w, f.status, req.ID, nil, &f.err)
		return
	}
	writeRPC(w, http.StatusOK, req.ID, result, nil)
}

// dispatch picks the revision from the request: modern _meta, or the legacy
// handshake and what follows it.
func (s *Server) dispatch(ctx context.Context, h http.Header, method string, p *rpcParams) (any, *failure) {
	version := metaString(p.Meta, metaVersion)
	header := headerValue(h, "MCP-Protocol-Version")
	if version == "" {
		if slices.Contains(modernVersions, header) {
			return nil, fail(http.StatusBadRequest, codeInvalidParams, "_meta is missing "+metaVersion, nil)
		}
		if header != "" && !slices.Contains(legacyVersions, header) {
			return nil, fail(http.StatusBadRequest, codeBadVersion, "Unsupported protocol version",
				map[string]any{"supported": SupportedVersions(), "requested": header})
		}
		return s.legacy(ctx, method, p)
	}
	if !slices.Contains(modernVersions, version) {
		return nil, fail(http.StatusBadRequest, codeBadVersion, "Unsupported protocol version",
			map[string]any{"supported": SupportedVersions(), "requested": version})
	}
	if header != version {
		return nil, fail(http.StatusBadRequest, codeHeaderMismatch, "the MCP-Protocol-Version header must equal _meta's protocolVersion", nil)
	}
	if got := headerValue(h, "Mcp-Method"); got != method {
		return nil, fail(http.StatusBadRequest, codeHeaderMismatch, "the Mcp-Method header must equal the request's method", nil)
	}
	if method == "tools/call" && headerValue(h, "Mcp-Name") != p.Name {
		return nil, fail(http.StatusBadRequest, codeHeaderMismatch, "the Mcp-Name header must equal the tool's name", nil)
	}
	if _, ok := p.Meta[metaCapabilities]; !ok {
		return nil, fail(http.StatusBadRequest, codeInvalidParams, "_meta is missing "+metaCapabilities, nil)
	}
	switch method {
	case "server/discover":
		return s.discover(), nil
	case "tools/list":
		return s.toolList(p)
	case "tools/call":
		return s.call(ctx, p)
	}
	return nil, fail(http.StatusNotFound, codeNoMethod, "no method "+method+" (this server only offers tools)", nil)
}

// legacy answers 2025-11-25 and older clients: initialize, ping and the tools.
// Nothing is kept between requests, so no session ID is given out.
func (s *Server) legacy(ctx context.Context, method string, p *rpcParams) (any, *failure) {
	switch method {
	case "initialize":
		v := p.ProtocolVersion
		if !slices.Contains(legacyVersions, v) {
			v = Legacy
		}
		return map[string]any{"protocolVersion": v, "capabilities": capabilities(), "serverInfo": s.info(),
			"instructions": Instructions}, nil
	case "ping":
		return map[string]any{}, nil
	case "server/discover":
		return s.discover(), nil
	case "tools/list":
		return s.toolList(p)
	case "tools/call":
		return s.call(ctx, p)
	}
	return nil, fail(http.StatusOK, codeNoMethod, "no method "+method+" (this server only offers tools)", nil)
}

func capabilities() map[string]any {
	return map[string]any{"tools": map[string]any{"listChanged": false}}
}

func (s *Server) info() map[string]any {
	return map[string]any{"name": "rackward", "title": "Rackward", "version": s.Version}
}

func (s *Server) meta() map[string]any { return map[string]any{metaServerInfo: s.info()} }

func (s *Server) discover() map[string]any {
	return map[string]any{"resultType": "complete", "supportedVersions": SupportedVersions(), "capabilities": capabilities(),
		"instructions": Instructions, "ttlMs": cacheTTL.Milliseconds(), "cacheScope": "private", "_meta": s.meta()}
}

func (s *Server) toolList(p *rpcParams) (any, *failure) {
	if p.Cursor != "" {
		return nil, fail(http.StatusOK, codeInvalidParams, "invalid cursor: every tool is on the first page", nil)
	}
	list := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		list = append(list, t.describe())
	}
	return map[string]any{"resultType": "complete", "tools": list, "ttlMs": cacheTTL.Milliseconds(), "cacheScope": "private",
		"_meta": s.meta()}, nil
}

// call runs a tool. A problem with the arguments or the lab is the tool's
// answer (isError), not a protocol error: the model reads it and tries again.
func (s *Server) call(ctx context.Context, p *rpcParams) (any, *failure) {
	t := toolByName(p.Name)
	if t == nil {
		return nil, fail(http.StatusOK, codeInvalidParams, "Unknown tool: "+p.Name, nil)
	}
	a, err := newArgs(t, p.Arguments)
	var out O
	if err == nil {
		out, err = t.run(ctx, s.Reader, a)
	}
	res := map[string]any{"resultType": "complete", "_meta": s.meta()}
	if err != nil {
		msg := err.Error()
		var he *HTTPError
		if errors.As(err, &he) {
			msg = "Rackward couldn't answer: " + he.Message
		}
		if s.Log != nil && !errors.As(err, new(argError)) {
			s.Log.Warn("mcp: tool failed", "tool", t.Name, "err", err)
		}
		res["content"] = []map[string]any{{"type": "text", "text": msg}}
		res["isError"] = true
		return res, nil
	}
	text, merr := json.Marshal(out)
	if merr != nil {
		return nil, fail(http.StatusOK, codeInternal, "could not encode the answer", nil)
	}
	res["content"] = []map[string]any{{"type": "text", "text": string(text)}}
	res["structuredContent"] = out
	return res, nil
}

func writeRPC(w http.ResponseWriter, status int, id json.RawMessage, result any, e *rpcError) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	msg := map[string]any{"jsonrpc": "2.0", "id": id}
	if e != nil {
		msg["error"] = e
	} else {
		msg["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(msg)
}

func metaString(m map[string]json.RawMessage, key string) string {
	var s string
	if raw, ok := m[key]; ok {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

// headerValue reads an MCP header, decoding the =?base64?…?= form the
// revision uses for values that aren't plain ASCII.
func headerValue(h http.Header, name string) string {
	v := strings.TrimSpace(h.Get(name))
	if strings.HasPrefix(v, "=?base64?") && strings.HasSuffix(v, "?=") {
		if b, err := base64.StdEncoding.DecodeString(v[len("=?base64?") : len(v)-2]); err == nil {
			return string(b)
		}
	}
	return v
}
