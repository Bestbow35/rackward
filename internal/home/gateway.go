package home

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Suggesting the first source (decision 0107): on Get started, a click reads
// this host's default gateway's web page and names the source kind that reads
// it. Nothing else is contacted, nothing is sent but a GET, and no credentials.

// GatewayTimeout bounds the whole check; each address gets perGateway.
const (
	GatewayTimeout = 10 * time.Second
	perGateway     = 4 * time.Second
)

// DefaultGateway is the gateway of the default IPv4 route in Linux's
// /proc/net/route (the lowest metric when there are several).
func DefaultGateway(table []byte) (string, bool) {
	const rtfUp, rtfGateway = 0x1, 0x2
	best, metric := "", -1
	sc := bufio.NewScanner(bytes.NewReader(table))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[1] == "Destination" || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		if err != nil || flags&rtfUp == 0 || flags&rtfGateway == 0 {
			continue
		}
		raw, err := hex.DecodeString(f[2])
		if err != nil || len(raw) != 4 {
			continue
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], binary.BigEndian.Uint32(raw)) // the kernel writes it in host order
		ip := netip.AddrFrom4(b)
		m, err := strconv.Atoi(f[6])
		if err != nil || ip.IsUnspecified() {
			continue
		}
		if metric < 0 || m < metric {
			best, metric = ip.String(), m
		}
	}
	return best, best != ""
}

// GatewaySeen is what the gateway's page says it is.
type GatewaySeen struct {
	Address string `json:"address"`
	URL     string `json:"url,omitempty"` // the page that answered
	Title   string `json:"title,omitempty"`
	App     string `json:"app,omitempty"`
	AppName string `json:"app_name,omitempty"`
	// Kind is the source kind that reads it ("" = none does).
	Kind string `json:"kind,omitempty"`
	// Sure: the page itself says which app it is. Else App, if any, is a
	// guess from its title alone.
	Sure bool `json:"sure"`
	// SelfSigned: its HTTPS certificate isn't trusted; the page was read
	// without checking it (nothing is sent), and the source's form needs
	// "allow a self-signed certificate".
	SelfSigned bool   `json:"self_signed,omitempty"`
	Error      string `json:"error,omitempty"` // why no page answered
}

// SeeGateway reads the gateway's page, over http then https, and names what
// it is. rd is a local-only reader.
func SeeGateway(ctx context.Context, rd Reader, addr string) GatewaySeen {
	out := GatewaySeen{Address: addr}
	a, err := netip.ParseAddr(addr)
	if err != nil || !LocalAddr(a) {
		out.Error = "the gateway isn't an address on your own network"
		return out
	}
	host := addr
	if a.Is6() {
		host = "[" + addr + "]"
	}
	var page Page
	read := false
	for _, u := range []string{"http://" + host + "/", "https://" + host + "/"} {
		p, err := readOnce(ctx, rd, u, false)
		if err != nil && isCertError(err) {
			p, err = readOnce(ctx, rd, u, true)
			out.SelfSigned = err == nil
		}
		if err != nil {
			if out.Error == "" {
				out.Error = plainError(err)
			}
			continue
		}
		page, read, out.URL, out.Error = p, true, u, ""
		if p.URL != "" && strings.HasPrefix(p.URL, "https://") && strings.HasPrefix(u, "http://") {
			out.URL = "https://" + host + "/" // it sent http to https: the source talks https
		}
		break
	}
	if !read {
		return out
	}
	out.Title = strings.TrimSpace(page.Title)
	app := Identify(page)
	out.Sure = app != nil
	if app == nil {
		app = ByLink(out.Title, out.URL)
	}
	if app != nil {
		out.App, out.AppName, out.Kind = app.Slug, app.Name, AppSources[app.Slug]
	}
	if out.Kind == "" {
		out.Sure = false
	}
	return out
}

func readOnce(ctx context.Context, rd Reader, u string, insecure bool) (Page, error) {
	rctx, cancel := context.WithTimeout(ctx, perGateway)
	defer cancel()
	p, _, err := rd.Read(rctx, u, insecure)
	return p, err
}

func isCertError(err error) bool {
	var cert *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var inv x509.CertificateInvalidError
	return errors.As(err, &cert) || errors.As(err, &unknown) || errors.As(err, &host) || errors.As(err, &inv)
}
