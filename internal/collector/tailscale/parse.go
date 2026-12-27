package tailscale

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

const Kind = "tailscale"

type peerInfo struct {
	Key       string
	HostName  string
	DNSName   string
	OS        string
	OSVersion string
	IPs       []string
	Online    bool
	Active    bool
	Relay     string
	CurAddr   string
	User      string
	ExitNode  bool
}

func parseLocalStatus(raw []byte) (tailnetName string, peers []peerInfo, err error) {
	var st LocalStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return "", nil, fmt.Errorf("tailscale local status: %w", err)
	}
	if st.CurrentTailnet != nil && st.CurrentTailnet.Name != "" {
		tailnetName = st.CurrentTailnet.Name
	} else if st.MagicDNSSuffix != "" {
		tailnetName = st.MagicDNSSuffix
	}
	userLogin := func(id int64) string {
		if st.User == nil {
			return ""
		}
		if u := st.User[fmt.Sprintf("%d", id)]; u != nil {
			if u.LoginName != "" {
				return u.LoginName
			}
			return u.DisplayName
		}
		return ""
	}
	addPeer := func(p *LocalPeer, isSelf bool) {
		if p == nil {
			return
		}
		host := strings.TrimSpace(p.HostName)
		dns := strings.TrimSuffix(strings.TrimSpace(p.DNSName), ".")
		if (host == "" || strings.EqualFold(host, "localhost")) && dns != "" {
			host = strings.SplitN(dns, ".", 2)[0]
		}
		if host == "" {
			return
		}
		online := p.Online
		if isSelf && (st.BackendState == "" || st.BackendState == "Running") {
			online = true
		}
		key := p.ID
		if key == "" {
			key = strings.ToLower(host)
		}
		peers = append(peers, peerInfo{
			Key:      key,
			HostName: host,
			DNSName:  dns,
			OS:       strings.TrimSpace(p.OS),
			IPs:      p.TailscaleIPs,
			Online:   online,
			Active:   p.Active,
			Relay:    p.Relay,
			CurAddr:  p.CurAddr,
			User:     userLogin(p.UserID),
			ExitNode: p.ExitNode || p.ExitNodeOption,
		})
	}
	addPeer(st.Self, true)
	keys := make([]string, 0, len(st.Peer))
	for k := range st.Peer {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		addPeer(st.Peer[k], false)
	}
	return tailnetName, peers, nil
}

func parseCloudDevices(raw []byte, now time.Time) (peers []peerInfo, err error) {
	var resp CloudDevices
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("tailscale cloud devices: %w", err)
	}
	for _, d := range resp.Devices {
		host := strings.TrimSpace(d.Hostname)
		dns := strings.TrimSuffix(strings.TrimSpace(d.Name), ".")
		if host == "" && dns != "" {
			host = strings.SplitN(dns, ".", 2)[0]
		}
		if host == "" {
			continue
		}
		online := d.ConnectedToControl
		if !online && d.LastSeen != "" {
			if t, err := time.Parse(time.RFC3339, d.LastSeen); err == nil {
				online = now.Sub(t) < 5*time.Minute
			}
		}
		key := d.NodeID
		if key == "" {
			key = d.ID
		}
		if key == "" {
			key = strings.ToLower(host)
		}
		peers = append(peers, peerInfo{
			Key:       key,
			HostName:  host,
			DNSName:   dns,
			OS:        strings.TrimSpace(d.OS),
			OSVersion: strings.TrimSpace(d.ClientVersion),
			IPs:       d.Addresses,
			Online:    online,
			User:      strings.TrimSpace(d.User),
		})
	}
	return peers, nil
}

func deviceKindForPeer(osName string) model.DeviceKind {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "linux", "freebsd", "openbsd", "synology":
		return model.KindServer
	default:
		return model.KindClient
	}
}

func buildSnapshot(sourceName, tailnetName string, peers []peerInfo, at time.Time) *collector.Snapshot {
	snap := &collector.Snapshot{
		Collector:   sourceName,
		Kind:        Kind,
		CollectedAt: at,
	}
	hubKey := "tailnet:" + sourceName
	hubName := "Tailscale"
	if tailnetName != "" {
		hubName = "Tailscale (" + tailnetName + ")"
	}
	snap.Devices = append(snap.Devices, model.Device{
		Key:      hubKey,
		Kind:     model.KindRouter,
		Name:     hubName,
		Vendor:   "Tailscale",
		Model:    "Tailnet Mesh",
		Observed: true,
		Status:   model.StatusUp,
		Source:   Kind,
	})

	for _, p := range peers {
		peerKey := "ts:" + p.Key
		hubIf := "peer-" + strings.ToLower(p.HostName)
		snap.Interfaces = append(snap.Interfaces, model.Interface{
			DeviceKey: hubKey,
			Name:      hubIf,
			Label:     p.HostName,
			OperUp:    p.Online,
			Source:    Kind,
		})

		var mgmtIP string
		var v4IPs []string
		for _, rawIP := range p.IPs {
			a, err := netip.ParseAddr(strings.TrimSpace(rawIP))
			if err != nil {
				continue
			}
			prefix := 32
			if a.Is6() {
				prefix = 128
			}
			snap.Addresses = append(snap.Addresses, model.Address{
				DeviceKey: peerKey,
				Interface: "tailscale0",
				IP:        a.String(),
				PrefixLen: prefix,
				Source:    Kind,
			})
			if a.Is4() {
				v4IPs = append(v4IPs, a.String())
				if mgmtIP == "" {
					mgmtIP = a.String()
				}
			}
		}

		st := model.StatusDown
		if p.Online {
			st = model.StatusUp
		}
		modelLabel := "Tailscale Peer"
		if p.ExitNode {
			modelLabel = "Tailscale Exit Node"
		} else if p.CurAddr != "" {
			modelLabel = "Tailscale Direct"
		} else if p.Relay != "" {
			modelLabel = "Tailscale DERP (" + p.Relay + ")"
		}
		snap.Devices = append(snap.Devices, model.Device{
			Key:       peerKey,
			Kind:      deviceKindForPeer(p.OS),
			Name:      p.HostName,
			Hostname:  p.HostName,
			Vendor:    "Tailscale",
			Model:     modelLabel,
			OS:        p.OS,
			OSVersion: p.OSVersion,
			MgmtIP:    mgmtIP,
			Observed:  true,
			Status:    st,
			Source:    Kind,
		})
		snap.Interfaces = append(snap.Interfaces, model.Interface{
			DeviceKey: peerKey,
			Name:      "tailscale0",
			Label:     p.DNSName,
			OperUp:    p.Online,
			Source:    Kind,
		})
		snap.Neighbors = append(snap.Neighbors, model.Neighbor{
			DeviceKey: hubKey,
			LocalPort: hubIf,
			Protocol:  "lldp",
			PortID:    "tailscale0",
			PortDesc:  p.DNSName,
			SysName:   p.HostName,
			MgmtIPs:   v4IPs,
			Source:    Kind,
		})
	}
	return snap
}
