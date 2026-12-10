package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Bridge relays MCP over stdio (one JSON-RPC message per line) to a
// Rackward's POST /mcp, for clients that only start local commands
// (`rackward mcp`). It holds no state but the legacy version an initialize
// agreed on, which later requests name in their header.
type Bridge struct {
	URL     string // …/mcp
	Token   string // an API token with the mcp scope ("" with server.auth: none)
	Client  *http.Client
	Timeout time.Duration // per request; default 60s
	Log     *slog.Logger  // to stderr: stdout is the protocol

	legacy string // the version initialize agreed on, if any
}

// Run relays until in ends or ctx is done.
func (b *Bridge) Run(ctx context.Context, in io.Reader, out io.Writer) error {
	if b.Client == nil {
		b.Client = &http.Client{}
	}
	if b.Timeout <= 0 {
		b.Timeout = 60 * time.Second
	}
	if b.Log == nil {
		b.Log = slog.New(slog.DiscardHandler)
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), MaxBody+1)
	w := bufio.NewWriter(out)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if reply := b.relay(ctx, line); reply != nil {
			if _, err := w.Write(append(reply, '\n')); err != nil {
				return err
			}
			if err := w.Flush(); err != nil {
				return err
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return sc.Err()
}

// relay sends one message and returns the line to write back (nil: none).
func (b *Bridge) relay(ctx context.Context, line []byte) []byte {
	var req rpcRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return errorLine(nil, codeParse, "not JSON: "+err.Error())
	}
	var p rpcParams
	if len(req.Params) > 0 {
		_ = json.Unmarshal(req.Params, &p)
	}
	ctx, cancel := context.WithTimeout(ctx, b.Timeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, b.URL, bytes.NewReader(line))
	if err != nil {
		return errorLine(req.ID, codeInternal, "rackward mcp: "+err.Error())
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "application/json, text/event-stream")
	if b.Token != "" {
		hr.Header.Set("Authorization", "Bearer "+b.Token)
	}
	switch v := metaString(p.Meta, metaVersion); {
	case v != "":
		hr.Header.Set("MCP-Protocol-Version", v)
	case b.legacy != "" && req.Method != "initialize":
		hr.Header.Set("MCP-Protocol-Version", b.legacy)
	}
	if req.Method != "" {
		hr.Header.Set("Mcp-Method", headerSafe(req.Method))
	}
	if req.Method == "tools/call" {
		hr.Header.Set("Mcp-Name", headerSafe(p.Name))
	}
	resp, err := b.Client.Do(hr)
	if err != nil {
		b.Log.Warn("rackward mcp: request failed", "method", req.Method, "err", err)
		return errorLine(req.ID, codeInternal, "rackward mcp: Rackward didn't answer: "+err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode == http.StatusAccepted || len(req.ID) == 0 {
		return nil // a notification: nothing to send back
	}
	var reply struct {
		JSONRPC string          `json:"jsonrpc"`
		Result  json.RawMessage `json:"result"`
	}
	if json.Unmarshal(body, &reply) != nil || reply.JSONRPC != "2.0" {
		msg := strings.TrimSpace(string(body))
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		b.Log.Warn("rackward mcp: refused", "status", resp.StatusCode, "msg", msg)
		return errorLine(req.ID, codeInternal, fmt.Sprintf("rackward mcp: Rackward answered HTTP %d: %s", resp.StatusCode, msg))
	}
	if req.Method == "initialize" {
		var r struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if json.Unmarshal(reply.Result, &r) == nil && r.ProtocolVersion != "" {
			b.legacy = r.ProtocolVersion
		}
	}
	var compact bytes.Buffer
	if json.Compact(&compact, body) != nil {
		return errorLine(req.ID, codeInternal, "rackward mcp: unreadable answer")
	}
	return compact.Bytes()
}

// headerSafe writes a value that isn't plain printable ASCII in the
// revision's =?base64?…?= form.
func headerSafe(s string) string {
	for _, c := range s {
		if c < 0x20 || c > 0x7e {
			return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
		}
	}
	if strings.HasPrefix(s, "=?base64?") {
		return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
	}
	return s
}

func errorLine(id json.RawMessage, code int, msg string) []byte {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": rpcError{Code: code, Message: msg}})
	return b
}
