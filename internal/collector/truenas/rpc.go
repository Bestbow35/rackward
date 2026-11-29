package truenas

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// readMethods are the only JSON-RPC methods the client sends: logging in and
// reads. Everything else is refused before it leaves the process (the API
// key belongs to a read-only user anyway; this keeps Rackward read-only even
// with a key that isn't).
var readMethods = []string{"audit.query",
	"auth.login_with_api_key", "auth.me",
	"system.info", "interface.query",
	"pool.query", "boot.get_state", "disk.query", "disk.temperatures", "alert.list",
	// M18: backups.
	"replication.query", "cloudsync.query", "rsynctask.query", "pool.snapshottask.query", "pool.dataset.query",
	// M19: the NAS's own update status (no check, no download).
	"update.status",
	// The installed apps (never their configuration).
	"app.query",
}

// ErrNotRead is returned for a method that isn't on the read allow-list.
var ErrNotRead = errors.New("truenas: refusing a method that isn't a read (collectors are read-only)")

// rpcError is a JSON-RPC error object.
type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("JSON-RPC error %d: %s", e.Code, e.Message) }

type rpcResponse struct {
	ID     *int64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

// rpcConn is one JSON-RPC 2.0 session over a WebSocket. Calls are sequential.
type rpcConn struct {
	ws   *websocket.Conn
	next atomic.Int64
}

// dial opens wsURL (wss://host/api/<version>). The handshake honours ctx.
func dial(ctx context.Context, wsURL string, tlsCfg *tls.Config) (*rpcConn, error) {
	d := websocket.Dialer{TLSClientConfig: tlsCfg, HandshakeTimeout: 15 * time.Second, Proxy: http.ProxyFromEnvironment}
	ws, resp, err := d.DialContext(ctx, wsURL, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("websocket %s: HTTP %d: %w", wsURL, resp.StatusCode, err)
		}
		return nil, fmt.Errorf("websocket %s: %w", wsURL, err)
	}
	ws.SetReadLimit(64 << 20)
	return &rpcConn{ws: ws}, nil
}

func (c *rpcConn) Close() error { return c.ws.Close() }

// Call sends one request and waits for its response (notifications in
// between are skipped). The deadline is ctx's; a cancelled ctx closes the
// connection, so a stuck server can't hold a cycle.
func (c *rpcConn) Call(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	if !slices.Contains(readMethods, method) {
		return nil, fmt.Errorf("%w: %s", ErrNotRead, method)
	}
	if params == nil {
		params = []any{}
	}
	id := c.next.Add(1)
	dl, ok := ctx.Deadline()
	if !ok {
		dl = time.Now().Add(30 * time.Second)
	}
	_ = c.ws.SetWriteDeadline(dl)
	_ = c.ws.SetReadDeadline(dl)
	stop := context.AfterFunc(ctx, func() { _ = c.ws.Close() })
	defer stop()
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	if err := c.ws.WriteJSON(req); err != nil {
		return nil, fmt.Errorf("%s: %w", method, ctxErr(ctx, err))
	}
	for {
		_, b, err := c.ws.ReadMessage()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", method, ctxErr(ctx, err))
		}
		var r rpcResponse
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("%s: bad response: %w", method, err)
		}
		if r.ID == nil || *r.ID != id {
			continue // a notification or a stale reply
		}
		if r.Error != nil {
			return nil, fmt.Errorf("%s: %w", method, r.Error)
		}
		return r.Result, nil
	}
}

func ctxErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
