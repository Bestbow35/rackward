// Widget "openmediavault", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/openmediavault/widget.js, proxy.js and
// methods/*.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the
// session cookie is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// omvMethods are the reads the widget can show, by the "method" setting.
var omvMethods = []string{"services.getStatus", "smart.getListBg", "downloader.getDownloadList"}

func init() {
	rpc := func(ctx context.Context, c *Client, service, method string, params any) (any, error) {
		v, _, err := c.PostJSON(ctx, "/rpc.php", map[string]any{"service": service, "method": method, "params": params}, nil)
		if err != nil {
			return nil, err
		}
		if msg := get(Docs{"v": v}, "v", "error.message"); msg != nil {
			return nil, errorText("openmediavault: " + toString(msg))
		}
		return get(Docs{"v": v}, "v", "response"), nil
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		service, method := "services", "getStatus"
		switch conf.In("method") {
		case "smart.getListBg":
			service, method = "smart", "getListBg"
		case "downloader.getDownloadList":
			service, method = "downloader", "getDownloadList"
		}
		params := map[string]any{"limit": -1, "start": 0}
		v, err := rpc(ctx, c, service, method, params)
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			lv, lerr := rpc(ctx, c, "session", "login", map[string]string{"username": conf.In("username"), "password": conf.In("password")})
			if lerr != nil {
				return nil, lerr
			}
			if get(Docs{"v": lv}, "v", "authenticated") != true && toString(get(Docs{"v": lv}, "v", "status")) != "authenticated" {
				return nil, errorText("the login was refused: check the username and password")
			}
			v, err = rpc(ctx, c, service, method, params)
		}
		if err != nil {
			return nil, err
		}
		if method == "getListBg" { // a background job: read its output
			file := toString(v)
			pos := 0.0
			for i := 0; ; i++ {
				out, err := rpc(ctx, c, "exec", "getOutput", map[string]any{"pos": pos, "filename": file})
				if err != nil {
					return nil, err
				}
				if get(Docs{"o": out}, "o", "running") != true && !truthy(get(Docs{"o": out}, "o", "outputPending")) {
					var data any
					if s, ok := get(Docs{"o": out}, "o", "output").(string); ok && s != "" {
						if d, err := decode([]byte(s), "/rpc.php"); err == nil {
							data = get(Docs{"d": d}, "d", "data")
						}
					}
					return Docs{"list": data}, nil
				}
				if i >= 10 {
					return nil, errorText("openmediavault's SMART job didn't finish in time")
				}
				pos, _ = num(get(Docs{"o": out}, "o", "pos"))
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(500 * time.Millisecond):
				}
			}
		}
		return Docs{"list": get(Docs{"v": v}, "v", "data")}, nil
	})
	from := []string{"list"}
	only := func(m string, f func(Docs, *Conf) (any, error)) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			if defaultStr(c.In("method"), omvMethods[0]) != m {
				return nil, errAbsent
			}
			return f(d, c)
		}
	}
	cnt := func(ok func(map[string]any) bool) func(Docs, *Conf) (any, error) { return count("list", "", ok) }
	register(&Def{
		Slug: "openmediavault", Name: "openmediavault", Apps: []string{"openmediavault"},
		Upstream: up("openmediavault", "widget.js", "proxy.js", "methods/*.jsx"),
		Auth:     Auth{Kind: AuthSession},
		Inputs: []Input{required(userInput), required(passInput),
			{Name: "method", Label: "Show", Type: "select", Options: omvMethods, Default: omvMethods[0], Required: true}},
		Adapter: adapter,
		AllowRPC: []string{"POST /rpc.php session.login", "POST /rpc.php services.getStatus", "POST /rpc.php smart.getListBg",
			"POST /rpc.php exec.getOutput", "POST /rpc.php downloader.getDownloadList"},
		Fields: []Field{
			{Key: "running", Label: "Running", Format: FNumber, Default: true, From: from, Value: only("services.getStatus", cnt(func(m map[string]any) bool { return m["running"] == true }))},
			{Key: "stopped", Label: "Stopped", Format: FNumber, Default: true, From: from, Value: only("services.getStatus", cnt(func(m map[string]any) bool { return m["running"] != true }))},
			{Key: "total", Label: "Services", Format: FNumber, Default: true, From: from, Value: only("services.getStatus", cnt(nil))},
			{Key: "passed", Label: "SMART passed", Format: FNumber, Default: true, From: from,
				Value: only("smart.getListBg", cnt(func(m map[string]any) bool { return m["monitor"] == true && str(m, "overallstatus") == "GOOD" }))},
			{Key: "failed", Label: "SMART failed", Format: FNumber, Default: true, From: from,
				Value: only("smart.getListBg", cnt(func(m map[string]any) bool { return m["monitor"] == true && str(m, "overallstatus") != "GOOD" }))},
			{Key: "downloading", Label: "Downloading", Format: FNumber, Default: true, From: from,
				Value: only("downloader.getDownloadList", cnt(func(m map[string]any) bool { return m["downloading"] == true }))},
			{Key: "downloads", Label: "Downloads", Format: FNumber, Default: true, From: from, Value: only("downloader.getDownloadList", cnt(nil))},
		},
		Guide: Guide{
			Needs: "openmediavault's web address, a user's name and password, and what to show.",
			Steps: []string{"Use a user that can sign in to the web UI (OMV's RPC needs an admin for these reads).",
				"Pick what to show: services, SMART status, or the downloader plugin's list."},
			ReadOnly: "Rackward sends only these RPC calls: session.login, services.getStatus, smart.getListBg with exec.getOutput (reading the SMART job's output), and downloader.getDownloadList. Any other method is refused before it leaves.",
			Failures: []string{"The login was refused: wrong username or password.",
				"\"didn't finish in time\": the SMART job is slow on many disks; it's read again at the next interval."},
		},
	})
}
