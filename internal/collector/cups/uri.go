package cups

import (
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// conn is how a queue reaches its printer. Both USB and Net false: not a
// printer we can place.
type conn struct {
	USB, Net                         bool
	Serial, Vendor, Model, Host, Key string
}

// lastScheme finds the address inside a backend that wraps another one
// ("beh:/1/0/60/usb://…", or someone's own "name:/usb://…"): the greedy
// start makes it the last known scheme.
var lastScheme = regexp.MustCompile(`(?s)^(?:.*[/:])?((?:usb|ipps?|https?|socket|lpd|dnssd)://.*)$`)

// parseURI reads a device-uri. It never returns a user name or password.
func parseURI(uri string) conn {
	// Cut the query first: an address in it isn't the one inside.
	addr, query, hasQuery := strings.Cut(uri, "?")
	m := lastScheme.FindStringSubmatch(addr)
	if m == nil {
		return conn{}
	}
	scheme, rest, _ := strings.Cut(m[1], "://")
	authority, path := rest, ""
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		authority, path = rest[:i], rest[i:]
	}
	authority = authority[strings.LastIndexByte(authority, '@')+1:]
	// Built from the parts, not by url.URL: that refuses the %20 in a service
	// name.
	key := scheme + "://" + authority + path

	if scheme == "usb" {
		c := conn{USB: true, Vendor: unescape(authority), Model: unescape(strings.TrimPrefix(path, "/")), Key: key}
		q, _ := url.ParseQuery(query)
		// Some printers have only "?" or zeros for a serial.
		if s := q.Get("serial"); model.SerialKey(s) != "" && strings.Trim(s, "0?") != "" {
			c.Serial, c.Key = s, "usb/"+s
		} else if hasQuery {
			c.Key += "?" + query
		}
		return c
	}

	ipp := scheme == "ipp" || scheme == "ipps"
	// ipp-usb announces a USB printer as a service with "(USB)" in its name.
	if (ipp || scheme == "dnssd") && strings.Contains(unescape(authority), "(USB)") {
		return conn{USB: true, Key: key}
	}
	if scheme == "dnssd" {
		return conn{}
	}
	u, err := url.Parse(scheme + "://" + authority) // checks the host and port
	if err != nil || u.Hostname() == "" {
		return conn{}
	}
	host := u.Hostname()
	if ipp && (host == "localhost" || net.ParseIP(host).IsLoopback()) {
		return conn{USB: true, Key: key}
	}
	// An "@" further on: a password with a "/" or "?" in it, and the "host" is
	// the user name.
	if strings.Contains(path+query, "@") {
		return conn{}
	}
	return conn{Net: true, Host: host}
}

// unescape keeps the text as it is when it isn't escaped properly.
func unescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}
