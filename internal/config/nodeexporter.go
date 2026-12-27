package config

import (
	"fmt"
	"net/url"
	"strings"
)

// Address is where its page is: "10.0.0.30" and "http://10.0.0.30" both mean
// port 9100 and /metrics; https without a port is a web server in front of it.
func (n *NodeExporter) Address() (*url.URL, error) {
	s := strings.TrimSpace(n.URL)
	if s != "" && !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil {
		return nil, fmt.Errorf("must be the host's address, 10.0.0.30 or http://10.0.0.30:9100, got %q", n.URL)
	}
	if u.Port() == "" && u.Scheme == "http" {
		u.Host += ":9100"
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/metrics"
	}
	u.RawQuery, u.Fragment = "", ""
	return u, nil
}
