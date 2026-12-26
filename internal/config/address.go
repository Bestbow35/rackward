package config

import (
	"net/url"
	"strings"
)

// SameServer reports whether two addresses reach the same server: same scheme,
// host and port. A stored password or key isn't sent to another one without
// being entered again (decision 0131).
func SameServer(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == b {
		return true
	}
	x, y := serverOf(a), serverOf(b)
	return x != "" && x == y
}

func serverOf(s string) string {
	if !strings.Contains(s, "://") { // host or host:port
		return strings.ToLower(s)
	}
	u, err := url.Parse(s)
	if err != nil || (u.Host == "" && u.Scheme != "file") {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

// HasLogin reports whether an address carries a username or password
// (https://user:password@host).
func HasLogin(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && u.User != nil
}

// HideLogin returns an address without the password in it.
func HideLogin(s string) string {
	if u, err := url.Parse(s); err == nil && u.User != nil {
		return u.Redacted()
	}
	return s
}
