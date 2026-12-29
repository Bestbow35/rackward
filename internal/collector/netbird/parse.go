package netbird

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func read[T any](raw collector.Raw, file string, v *T) error {
	b, ok := raw[file]
	if !ok {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("netbird: %s: %w", file, err)
	}
	return nil
}

// Parse turns the raw answers into a snapshot: the server, its network, and
// which sign-ins end soon.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	if _, ok := raw[FilePeers]; !ok {
		return nil, fmt.Errorf("netbird: %s missing", FilePeers)
	}
	var (
		peers    []Peer
		users    []User
		groups   []Group
		accounts []Account
		routes   []Route
		nets     []Network
		exits    []ExitNode
		tokens   []Token
		srv      Server
	)
	for _, err := range []error{read(raw, FilePeers, &peers), read(raw, FileUsers, &users), read(raw, FileGroups, &groups),
		read(raw, FileAccounts, &accounts), read(raw, FileRoutes, &routes), read(raw, FileNetworks, &nets),
		read(raw, FileExitNodes, &exits), read(raw, FileTokens, &tokens), read(raw, FileServer, &srv)} {
		if err != nil {
			return nil, err
		}
	}

	snap := collector.NewSnapshot(name, Kind)
	d := model.Device{Key: serverKey, Kind: model.KindOther, Name: name, Observed: true, Status: model.StatusUp, Source: Kind}
	if ip, err := netip.ParseAddr(srv.Host); err == nil {
		d.MgmtIP = ip.String()
	} else {
		d.Hostname = srv.Host
	}
	snap.Devices = append(snap.Devices, d)

	owner := map[string]string{}
	for _, u := range users {
		owner[u.ID] = u.Name
	}
	var login time.Duration // how long a sign-in lasts, 0 = for ever or not known
	if len(accounts) > 0 && accounts[0].Settings.LoginExpires {
		login = time.Duration(accounts[0].Settings.LoginSeconds) * time.Second
	}
	pn := model.PrivateNet{DeviceKey: serverKey, Kind: Kind, Source: name, Machines: []model.NetMachine{}}
	at := map[string]int{}
	for _, p := range peers {
		short, _, _ := strings.Cut(p.DNSLabel, ".")
		m := model.NetMachine{ID: p.ID, Name: cmp.Or(short, p.Name, p.Hostname, "machine "+p.ID), Hostname: p.Hostname, Owner: owner[p.UserID],
			Addresses: []string{}, Online: p.Connected, LastSeen: when(p.LastSeen), Ephemeral: p.Ephemeral, Serial: p.Serial}
		for _, a := range []string{p.IP, p.IPv6} {
			if ip, err := netip.ParseAddr(a); err == nil {
				m.Addresses = append(m.Addresses, ip.String())
			}
		}
		for _, n := range p.Cards {
			if mac := model.MustMAC(n.MAC); model.UsableMAC(mac) && !slices.Contains(m.MACs, mac) {
				m.MACs = append(m.MACs, mac)
			}
		}
		if t := when(p.LastLogin); p.UserID != "" && p.Expires && login > 0 && t != nil { // NetBird's own rule: only who signed in as a user
			end := t.Add(login)
			if p.Expired && end.After(srv.Read) { // the server says so, whatever the arithmetic
				end = srv.Read
			}
			m.KeyExpires, m.KeyShort = &end, login < longLogin
		}
		at[p.ID] = len(pn.Machines)
		pn.Machines = append(pn.Machines, m)
	}

	members := map[string][]string{}
	for _, g := range groups {
		for _, p := range g.Peers {
			members[g.ID] = append(members[g.ID], p.ID)
		}
	}
	open := func(t Through, what string) {
		if !t.Enabled || what == "" {
			return
		}
		ids := []string{t.Peer}
		for _, g := range t.Groups {
			ids = append(ids, members[g]...)
		}
		for _, id := range ids {
			i, ok := at[id]
			if !ok {
				continue
			}
			m := &pn.Machines[i]
			if p, err := netip.ParsePrefix(what); err == nil {
				if p.Bits() == 0 {
					m.ExitNode = true
					continue
				}
				what = p.Masked().String()
			}
			if !slices.Contains(m.Routes, what) {
				m.Routes = append(m.Routes, what)
			}
		}
	}
	for _, r := range routes {
		if len(r.Domains) > 0 {
			for _, x := range r.Domains {
				open(r.Through, x)
			}
			continue
		}
		open(r.Through, r.Network)
	}
	for _, n := range nets {
		for _, r := range n.Routers {
			for _, x := range n.Resources {
				if x.Enabled {
					open(r, x.Address)
				}
			}
		}
	}
	for _, x := range exits {
		for _, p := range x.Peers {
			open(Through{Enabled: x.Enabled && p.Enabled, Peer: p.PeerID}, "0.0.0.0/0")
		}
	}
	for _, l := range strings.Split(strings.TrimSpace(string(raw[FileMissing])), "\n") {
		if l != "" {
			pn.Missing = append(pn.Missing, l)
		}
	}
	for i := range pn.Machines {
		slices.Sort(pn.Machines[i].Routes)
	}
	slices.SortFunc(pn.Machines, func(a, b model.NetMachine) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	snap.PrivateNets = []model.PrivateNet{pn}

	// Only a snapshot that read what it takes may say that nothing ends.
	if _, ok := raw[FileAccounts]; !ok {
		return snap, nil
	}
	snap.HealthRead = []string{serverKey}
	ends := func(what string, t *time.Time) {
		if t != nil && srv.Read.Sub(*t) <= staleKey {
			snap.Health = append(snap.Health, model.Health{DeviceKey: serverKey, Kind: model.HealthVPNKey, Name: what, Status: model.HealthOK,
				NotAfter: t, Source: Kind})
		}
	}
	if login >= longLogin {
		for i := range pn.Machines {
			if m := &pn.Machines[i]; !m.Ephemeral {
				ends(m.Name, m.KeyExpires)
			}
		}
	}
	if len(tokens) == 1 { // with several, nothing says which one is used here
		ends(model.VPNKeyOwn, when(tokens[0].Expires))
	}
	return snap, nil
}

// when is a time, nil for "never" (the year 1).
func when(t time.Time) *time.Time {
	if t.Year() <= 1970 {
		return nil
	}
	t = t.UTC().Truncate(time.Second)
	return &t
}
