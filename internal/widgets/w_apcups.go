// Widget "apcups", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/apcups/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (apcupsd's NIS protocol over TCP, with a deadline).

package widgets

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
)

// apcStatus asks apcupsd for its status over NIS (port 3551): the only
// command sent is "status". A var so tests can answer it.
var apcStatus = func(ctx context.Context, addr string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()
	var dl net.Dialer
	conn, err := dl.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	const cmd = "status"
	msg := make([]byte, 2+len(cmd))
	binary.BigEndian.PutUint16(msg, uint16(len(cmd)))
	copy(msg[2:], cmd)
	if _, err := conn.Write(msg); err != nil {
		return nil, err
	}
	return readNIS(conn)
}

// readNIS reads NIS records (a 2-byte length, then text) up to the empty one,
// as "KEY : value" lines.
func readNIS(r io.Reader) (map[string]any, error) {
	out := map[string]any{}
	var n [2]byte
	for i := 0; i < 500; i++ {
		if _, err := io.ReadFull(r, n[:]); err != nil {
			return nil, fmt.Errorf("apcupsd: %w", err)
		}
		l := binary.BigEndian.Uint16(n[:])
		if l == 0 {
			return out, nil
		}
		buf := make([]byte, l)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, fmt.Errorf("apcupsd: %w", err)
		}
		line := strings.TrimSpace(string(buf))
		if k, v, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, "END APC") {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return nil, errorText("apcupsd: too many lines")
}

func init() {
	from := []string{"status"}
	first := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			s := toString(get(d, "status", key))
			if f := strings.Fields(s); len(f) > 0 {
				if n, ok := num(f[0]); ok {
					return n, nil
				}
				return f[0], nil
			}
			return nil, nil
		}
	}
	register(&Def{
		Slug: "apcups", Name: "APC UPS (apcupsd)", Upstream: up("apcups", "widget.js", "proxy.js", "component.jsx"),
		Scheme:  "tcp",
		URLHelp: "apcupsd's network information server: tcp://host:3551.",
		Adapter: AdapterFunc(func(ctx context.Context, _ *Client, conf *Conf, _ []string) (Docs, error) {
			u, err := url.Parse(conf.URL)
			if err != nil {
				return nil, err
			}
			host := u.Host
			if u.Port() == "" {
				host = net.JoinHostPort(u.Hostname(), "3551")
			}
			st, err := apcStatus(ctx, host)
			return Docs{"status": st}, err
		}),
		Fields: []Field{
			{Key: "status", Label: "Status", Format: FText, Default: true, From: from, Path: "STATUS"},
			{Key: "load", Label: "Load", Format: FPercent, Default: true, From: from, Value: first("LOADPCT")},
			{Key: "bcharge", Label: "Battery", Format: FPercent, Default: true, From: from, Value: first("BCHARGE")},
			{Key: "timeleft", Label: "Runtime (min)", Format: FNumber, Default: true, From: from, Value: first("TIMELEFT")},
		},
		Guide: Guide{
			Needs: "apcupsd running with its network information server (NISIP, port 3551) reachable from Rackward.",
			Steps: []string{"In /etc/apcupsd/apcupsd.conf set NETSERVER on and NISIP to the address Rackward reaches (or 0.0.0.0), then restart apcupsd.",
				"Enter tcp://<host>:3551."},
			ReadOnly: "Rackward sends one NIS command, status, over its own TCP connection with a 10-second deadline. NIS has no command that changes the UPS.",
			Failures: []string{"Connection refused: NETSERVER is off or NISIP is 127.0.0.1.",
				"Rackward's own NUT source reads UPSes through NUT; this widget is for apcupsd."},
		},
	})
}
