// Widget "fileflows", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/fileflows/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/fileflows"
)

// ffRefused holds until when a refused FileFlows token isn't sent again, by a
// hash of address and token: FileFlows blocks an address that keeps sending a
// wrong one (decision 0088).
var ffRefused sync.Map

const ffRefusedWait = 30 * time.Minute

var errFFRefused = errors.New("FileFlows refused the token: copy it again from its Fenrus Dashboard Endpoint setting (the same token is tried again after 30 minutes)")

// ffFenrus: read /webhook/fenrus, not /api/status: chosen, or a token is set.
func ffFenrus(c *Conf) bool { return c.In("version") == "2" || c.In("key") != "" }

func ffRead(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
	if !ffFenrus(conf) {
		v, err := c.GetJSON(ctx, "/api/status", nil)
		if err != nil {
			return nil, err
		}
		return Docs{"status": v}, nil
	}
	id := sha256.Sum256([]byte(conf.URL + "\x00" + conf.In("key")))
	if t, ok := ffRefused.Load(id); ok && time.Now().Before(t.(time.Time)) {
		return nil, errFFRefused
	}
	v, err := c.GetJSON(ctx, "/webhook/fenrus", nil)
	var se *httpx.StatusError
	if errors.As(err, &se) {
		switch se.Code {
		case http.StatusNotFound:
			return nil, errors.New("FileFlows' Fenrus Dashboard Endpoint is off: turn it on in FileFlows")
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
			ffRefused.Store(id, time.Now().Add(ffRefusedWait))
			return nil, errFFRefused
		}
	}
	if err != nil {
		return nil, err
	}
	ffRefused.Delete(id)
	// The page's own figures go first (decision 0121): the endpoint can count a
	// file as processing long after its run ended.
	if m, ok := v.(map[string]any); ok {
		if b, _, err := c.Do(ctx, http.MethodGet, "/", nil, nil, true); err == nil {
			if n := fileflows.ParsePage(b); n != nil {
				m["Processing"], m["Unprocessed"] = float64(n.Running), float64(n.Upcoming)
				m["Processed"], m["Failed"] = float64(n.Finished), float64(n.Failed)
			}
		}
	}
	return Docs{"status": v}, nil
}

func init() {
	// Version 1 answers /api/status; newer versions only /webhook/fenrus, with
	// capitalised keys and a token. Both are named "status".
	pick := func(v1, v2 string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			if ffFenrus(c) {
				return getNum(d, "status", v2)
			}
			return getNum(d, "status", v1)
		}
	}
	from := []string{"status"}
	register(&Def{
		Slug: "fileflows", Name: "FileFlows", Apps: []string{"fileflows"}, Upstream: up("fileflows"),
		Auth: Auth{Kind: AuthHeader, Name: "X-Webhook-Token", Optional: true},
		Inputs: []Input{{Name: "key", Label: "Token", Type: "password", Secret: true,
			Help: "Newer versions: the token of FileFlows' Fenrus Dashboard Endpoint. With one set, API 2 is used."}, {Name: "version", Label: "API", Type: "select", Options: []string{"1", "2"}, Default: "1",
			Help: "1: /api/status (older versions). 2: /webhook/fenrus (newer versions, where /api needs a subscription)."}},
		Adapter: AdapterFunc(ffRead),
		Fields: []Field{
			{Key: "queue", Label: "Queue", Format: FNumber, Default: true, From: from, Value: pick("queue", "Unprocessed")},
			{Key: "processing", Label: "Processing", Format: FNumber, Default: true, From: from, Value: pick("processing", "Processing")},
			{Key: "processed", Label: "Processed", Format: FNumber, Default: true, From: from, Value: pick("processed", "Processed")},
			{Key: "time", Label: "Time", Format: FText, Default: true, Optional: true, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					if ffFenrus(c) {
						return nil, errAbsent // the card leaves it out
					}
					if s, _ := get(d, "status", "time").(string); s != "" {
						return s, nil
					}
					return "0:00", nil
				}},
			{Key: "failed", Label: "Failed", Format: FNumber, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					if !ffFenrus(c) {
						return nil, errNotOnVersion
					}
					return getNum(d, "status", "Failed")
				}},
			{Key: "saved", Label: "Saved", Format: FBytes, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					if !ffFenrus(c) {
						return nil, errNotOnVersion
					}
					libs, err := list(d, "status", "Libraries")
					if err != nil {
						return nil, err
					}
					var saved float64
					for _, l := range libs {
						m, _ := l.(map[string]any)
						was, _ := num(m["OriginalSize"])
						is, _ := num(m["FinalSize"])
						saved += was - is
					}
					return max(saved, 0), nil
				}},
		},
		Borrow: []Borrow{{From: "media", Kind: "fileflows", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs:    "FileFlows' address and, on newer versions, the token of its Fenrus Dashboard Endpoint (no license needed).",
			Steps:    []string{"Use FileFlows' web address (port 19200 by default).", "On a newer FileFlows turn on the Fenrus Dashboard Endpoint (off by default) and enter its token here."},
			ReadOnly: "Rackward only reads the status with GET; it never starts, stops or changes a flow.",
			Failures: []string{"HTTP 404 or a page that isn't JSON on API 1: newer versions keep /api behind a subscription; use the token instead.",
				"The endpoint is off: turn on the Fenrus Dashboard Endpoint in FileFlows.",
				"The token is refused: copy it again. FileFlows blocks an address that keeps sending a wrong one, so Rackward waits 30 minutes before it tries the same one again."},
		},
	})
}
