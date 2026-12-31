// Package netbird reads the machines of a NetBird network (decision 0179):
// the hosted service or your own server, with the token of a service user
// whose role is Auditor or User, which can't change anything. GET only. See README.md.
package netbird

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "netbird"

// Raw file names.
const (
	FilePeers     = "peers.json"
	FileUsers     = "users.json"
	FileGroups    = "groups.json"
	FileAccounts  = "accounts.json"
	FileRoutes    = "routes.json"
	FileNetworks  = "networks.json" // with each one's routers and resources
	FileExitNodes = "exit-nodes.json"
	FileTokens    = "tokens.json" // of the service user Rackward reads as
	FileServer    = "_server.json"
	FileMissing   = "_missing.txt" // "<part>: <why>", one per line
)

const (
	callTimeout = 20 * time.Second
	serverKey   = "server"
	// longLogin: a network whose machines sign in again more often than this
	// (the default is every day) is meant to be like that. No warnings then.
	longLogin = 30 * 24 * time.Hour
	staleKey  = 30 * 24 * time.Hour // as Headscale's
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.NetBird {
			if !c.Enabled {
				continue
			}
			x, err := New(c, log)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out = append(out, x)
		}
		return out, nil
	})
}

// Peer is a machine, from GET /api/peers. Where it connects from (its public
// address, its city) is left out on purpose.
type Peer struct {
	ID        string    `json:"id"`
	Name      string    `json:"name" scrub:"host"`
	Hostname  string    `json:"hostname" scrub:"host"`
	DNSLabel  string    `json:"dns_label" scrub:"host"`
	IP        string    `json:"ip"`
	IPv6      string    `json:"ipv6,omitempty"`
	Connected bool      `json:"connected"`
	LastSeen  time.Time `json:"last_seen"`
	LastLogin time.Time `json:"last_login"`
	UserID    string    `json:"user_id" scrub:"label"`
	Expires   bool      `json:"login_expiration_enabled"`
	Expired   bool      `json:"login_expired"`
	Ephemeral bool      `json:"ephemeral"`
	Serial    string    `json:"serial_number" scrub:"serial"`
	Cards     []struct {
		MAC string `json:"mac"`
	} `json:"network_addresses"`
}

// User is GET /api/users, without the e-mail address.
type User struct {
	ID      string `json:"id" scrub:"label"`
	Name    string `json:"name" scrub:"label"`
	Current bool   `json:"is_current"`
	Role    string `json:"role"`
}

// Group is GET /api/groups: which machines are in it.
type Group struct {
	ID    string `json:"id"`
	Peers []struct {
		ID string `json:"id"`
	} `json:"peers"`
}

// Account is GET /api/accounts: how long a sign-in lasts.
type Account struct {
	Settings struct {
		LoginSeconds int64 `json:"peer_login_expiration"`
		LoginExpires bool  `json:"peer_login_expiration_enabled"`
	} `json:"settings"`
}

// Through is who carries a route: one machine or groups of them.
type Through struct {
	Enabled bool     `json:"enabled"`
	Peer    string   `json:"peer"`
	Groups  []string `json:"peer_groups"`
}

// Route is GET /api/routes, the older way to open a network.
type Route struct {
	Through
	Network string   `json:"network"`
	Domains []string `json:"domains" scrub:"host"`
}

// Resource is what a network opens: a subnet, a host or a domain.
type Resource struct {
	Address string `json:"address" scrub:"host"`
	Enabled bool   `json:"enabled"`
}

// Network is one of GET /api/networks with its routers and resources.
type Network struct {
	ID        string     `json:"id"`
	Routers   []Through  `json:"routers"`
	Resources []Resource `json:"resources"`
}

// ExitNode is GET /api/exit-nodes (newer versions).
type ExitNode struct {
	Enabled bool `json:"enabled"`
	Peers   []struct {
		PeerID  string `json:"peer_id"`
		Enabled bool   `json:"enabled"`
	} `json:"peers"`
}

// Token is GET /api/users/<id>/tokens.
type Token struct {
	Expires time.Time `json:"expiration_date"`
}

// Server is where the source is read.
type Server struct {
	Host string    `json:"host" scrub:"host"`
	Read time.Time `json:"read"`
}

// WireType is the type of a raw file, for the scrubber.
func WireType(file string) any {
	switch file {
	case FilePeers:
		return &[]Peer{}
	case FileUsers:
		return &[]User{}
	case FileGroups:
		return &[]Group{}
	case FileAccounts:
		return &[]Account{}
	case FileRoutes:
		return &[]Route{}
	case FileNetworks:
		return &[]Network{}
	case FileExitNodes:
		return &[]ExitNode{}
	case FileTokens:
		return &[]Token{}
	case FileServer:
		return &Server{}
	}
	return nil
}

// Collector reads one NetBird network.
type Collector struct {
	name, base, host string
	hc               *http.Client
	now              func() time.Time
}

// New builds a collector.
func New(c config.NetBird, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Timeout: callTimeout, Log: log,
		Auth: func(r *http.Request) { r.Header.Set("Authorization", "Token "+c.Token) }})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: strings.TrimRight(c.URL, "/"), host: u.Hostname(), hc: hc, now: time.Now}, nil
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) { return Parse(c.name, raw) }

// list reads a list; an answer that isn't one is an error.
func list[T any](ctx context.Context, c *Collector, path string) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	b, err := httpx.Get(ctx, c.hc, c.base+"/api"+path)
	if err != nil {
		return nil, err
	}
	var v []T
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, errors.New("not the answer expected")
	}
	return v, nil
}

// Fetch implements collector.Fetcher.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	keep := func(file string, v any) {
		raw[file], _ = json.MarshalIndent(v, "", " ") // plain structs: can't fail
	}
	peers, err := list[Peer](ctx, c, "/peers")
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			return nil, errors.New("netbird refused the token: it is wrong, or it has expired")
		}
		return nil, fmt.Errorf("netbird: /api/peers: %w (the address is the management server's, https://api.netbird.io for the hosted service)", err)
	}
	keep(FilePeers, peers)

	var missing []string
	miss := func(part string, err error) bool {
		if err != nil {
			missing = append(missing, part+": "+err.Error())
		}
		return err != nil
	}
	users, err := list[User](ctx, c, "/users")
	if !miss("owners", err) {
		keep(FileUsers, users)
	}
	groups, err := list[Group](ctx, c, "/groups")
	if !miss("groups", err) {
		keep(FileGroups, groups)
	}
	accounts, err := list[Account](ctx, c, "/accounts")
	if !miss("when sign-ins end", err) {
		keep(FileAccounts, accounts)
	}
	routes, err := list[Route](ctx, c, "/routes")
	if !miss("routes", err) {
		keep(FileRoutes, routes)
	}
	// The list has only the IDs of a network's routers and resources.
	found, err := list[struct {
		ID string `json:"id"`
	}](ctx, c, "/networks")
	if !miss("networks", err) {
		nets := make([]Network, len(found))
		for i := range nets {
			n := &nets[i]
			n.ID = found[i].ID
			p := "/networks/" + url.PathEscape(n.ID)
			if n.Routers, err = list[Through](ctx, c, p+"/routers"); miss("networks", err) {
				break
			}
			if n.Resources, err = list[Resource](ctx, c, p+"/resources"); miss("networks", err) {
				break
			}
		}
		if err == nil {
			keep(FileNetworks, nets)
		}
	}
	// Older versions have no such list: their exit nodes are routes.
	if x, err := list[ExitNode](ctx, c, "/exit-nodes"); err == nil {
		keep(FileExitNodes, x)
	}
	for _, u := range users {
		if u.Current {
			if ts, err := list[Token](ctx, c, "/users/"+url.PathEscape(u.ID)+"/tokens"); err == nil {
				keep(FileTokens, ts)
			}
		}
	}
	keep(FileServer, Server{Host: c.host, Read: c.now().UTC().Truncate(time.Second)})
	if len(missing) > 0 {
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, ctx.Err()
}
