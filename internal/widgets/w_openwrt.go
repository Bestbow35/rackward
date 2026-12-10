// Widget "openwrt", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/openwrt/widget.js, proxy.js and methods/. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine; every ubus call is checked against AllowRPC
// before it leaves, and the session is kept between reads.

package widgets

import (
	"context"
	"errors"
)

const owNoSession = "00000000000000000000000000000000"

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			obj, method := "system", "info"
			if n == "device" {
				obj, method = "network.device", "status"
			}
			v, err := owCall(ctx, c, conf, obj, method)
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	iface := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			name := c.In("interface")
			if name == "" {
				return nil, errors.New("set the interface to read")
			}
			dev, ok := get(d, "device", "").(map[string]any)
			if !ok {
				return nil, errors.New("no devices in the answer")
			}
			m, ok := dev[name].(map[string]any)
			if !ok {
				return nil, errors.New("no interface " + name)
			}
			if key == "up" {
				return upDown(truthy(m["up"])), nil
			}
			f, _ := num(get(Docs{"m": m}, "m", "statistics."+key))
			return f, nil
		}
	}
	register(&Def{
		Slug: "openwrt", Name: "OpenWrt", Apps: []string{"openwrt"}, Upstream: up("openwrt", "widget.js", "proxy.js", "methods/"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{required(userInput), required(passInput),
			{Name: "interface", Label: "Interface", Type: "text", Help: "For the interface fields: a device name (eth1, wan, br-lan)."}},
		Adapter: adapter,
		AllowRPC: []string{"POST /ubus call session login", "POST /ubus call system info",
			"POST /ubus call network.device status"},
		Fields: []Field{
			{Key: "uptime", Label: "Uptime", Format: FDuration, Default: true, From: []string{"system"}, Value: pathNum("system", "uptime")},
			{Key: "cpuLoad", Label: "Load", Format: FNumber, Default: true, From: []string{"system"},
				Value: func(d Docs, _ *Conf) (any, error) {
					l, err := getNum(d, "system", "load.1")
					return l / 65536, err
				}},
			{Key: "status", Label: "Status", Format: FText, From: []string{"device"}, Value: iface("up")},
			{Key: "bytesTx", Label: "Sent", Format: FBytes, From: []string{"device"}, Value: iface("tx_bytes")},
			{Key: "bytesRx", Label: "Received", Format: FBytes, From: []string{"device"}, Value: iface("rx_bytes")},
		},
		Borrow: []Borrow{{From: "source", Kind: "openwrt", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Guide: Guide{
			Needs: "The router's LuCI address and the read-only rackward login the OpenWrt source uses (setup guide, OpenWrt). " +
				"If the router is a source already, pick *Use the OpenWrt source*.",
			Steps: []string{"The source's ACL file already allows `system info`; for the interface fields add `\"network.device\": [ \"status\" ]` to its ubus read list.",
				"`/etc/init.d/rpcd restart`."},
			ReadOnly: "The rackward login's ACL has read rights only. Rackward checks every ubus call against its own list (session login, system info, network.device status) before sending it.",
			Failures: []string{"ubus … access denied (-32002): the ACL doesn't list that call; add it and restart rpcd.",
				"no interface eth1: use a device name `ubus call network.device status` lists."},
		},
	})
}

// owCall makes one ubus call, logging in first (and again once when the
// session has expired).
func owCall(ctx context.Context, c *Client, conf *Conf, obj, method string) (any, error) {
	call := func() (any, int, error) {
		sid := c.Session["sid"]
		if sid == "" {
			sid = owNoSession
		}
		body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "call", "params": []any{sid, obj, method, map[string]any{}}}
		v, _, err := c.PostJSON(ctx, "/ubus", body, nil)
		if err != nil {
			return nil, 0, err
		}
		if code, ok := num(get(Docs{"v": v}, "v", "error.code")); ok {
			return nil, int(code), errors.New("ubus " + obj + " " + method + ": " + toString(get(Docs{"v": v}, "v", "error.message")))
		}
		st, _ := num(get(Docs{"v": v}, "v", "result.0"))
		if st != 0 {
			return nil, -int(st), errors.New("ubus " + obj + " " + method + ": status " + itoa(int(st)))
		}
		out, _ := Lookup(v, "result.1")
		return out, 0, nil
	}
	if c.Session["sid"] == "" {
		if err := owLogin(ctx, c, conf); err != nil {
			return nil, err
		}
	}
	v, code, err := call()
	if code == -32002 || code == -6 { // access denied / session expired
		if err := owLogin(ctx, c, conf); err != nil {
			return nil, err
		}
		v, _, err = call()
	}
	return v, err
}

func owLogin(ctx context.Context, c *Client, conf *Conf) error {
	delete(c.Session, "sid")
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "call", "params": []any{owNoSession, "session", "login",
		map[string]string{"username": conf.In("username"), "password": conf.In("password")}}}
	v, _, err := c.PostJSON(ctx, "/ubus", body, nil)
	if err != nil {
		return err
	}
	sid, _ := get(Docs{"v": v}, "v", "result.1.ubus_rpc_session").(string)
	if sid == "" {
		return errors.New("OpenWrt refused the login (check the username and password)")
	}
	c.Session["sid"] = sid
	return nil
}
