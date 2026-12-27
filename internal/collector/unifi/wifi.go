package unifi

import (
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// parseWiFi reports every AP's radios and the wireless clients on it (M23,
// decision 0038), from stat/device's radio tables and stat/sta. Read-only
// data the collector already fetches.
func parseWiFi(snap *collector.Snapshot, devs []wireDevice, clients []wireClient) {
	keys := map[string]bool{}
	for _, d := range snap.Devices {
		keys[d.Key] = true
	}
	aps := map[string]*model.WiFiAP{}
	var order []string
	for _, d := range devs {
		mac := model.MustMAC(d.MAC)
		if mac == "" || deviceKind(d.Type) != model.KindAP && len(d.RadioTable) == 0 {
			continue
		}
		ap := &model.WiFiAP{DeviceKey: "mac:" + mac, Source: snap.Collector, Radios: radios(d), Clients: []model.WiFiClient{}}
		aps[mac] = ap
		order = append(order, mac)
	}
	for _, cl := range clients {
		if cl.IsWired {
			continue
		}
		mac, apMAC := model.MustMAC(cl.MAC), model.MustMAC(cl.ApMAC)
		ap := aps[apMAC]
		sig, ok := rawNum(cl.Signal)
		if mac == "" || ap == nil || !ok || sig >= 0 {
			continue
		}
		c := model.WiFiClient{MAC: mac, Band: model.BandOf(cl.Radio), Channel: cl.Channel, SignalDBm: int(sig),
			TxMbps: float64(cl.TxRate) / 1000, RxMbps: float64(cl.RxRate) / 1000}
		if c.Band == "" {
			c.Band = model.BandOfChannel(cl.Channel)
		}
		switch {
		case keys["mac:"+mac]:
			c.DeviceKey = "mac:" + mac
		case keys["client:"+mac]:
			c.DeviceKey = "client:" + mac
		}
		if n, ok := rawNum(cl.Noise); ok && n < 0 {
			v := int(n)
			c.NoiseDBm = &v
		}
		if s, ok := rawNum(cl.Satisfaction); ok && s >= 0 && s <= 100 {
			v := int(s)
			c.Satisfaction = &v
		}
		ap.Clients = append(ap.Clients, c)
	}
	for mac, up := range meshUplinks(devs) {
		ap := aps[up.on]
		if ap == nil || !keys["mac:"+mac] {
			continue
		}
		c := model.WiFiClient{MAC: mac, DeviceKey: "mac:" + mac, Band: model.BandOf(up.Radio), Channel: up.Channel,
			TxMbps: float64(up.RxRate) / 1000, RxMbps: float64(up.TxRate) / 1000}
		if c.Band == "" {
			c.Band = model.BandOfChannel(up.Channel)
		}
		if sig, ok := rawNum(up.Signal); ok && sig < 0 {
			c.SignalDBm = int(sig)
		}
		ap.Clients = append(ap.Clients, c)
	}
	for _, mac := range order {
		ap := aps[mac]
		slices.SortFunc(ap.Clients, func(a, b model.WiFiClient) int { return strings.Compare(a.MAC, b.MAC) })
		snap.WiFi = append(snap.WiFi, *ap)
	}
}

type meshUplink struct {
	*wireUplink
	on string // the MAC of the AP it is on
}

// meshUplinks are the APs that reach the network through another AP's Wi-Fi (decision 0147), by MAC. stat/sta doesn't
// list them. An AP that is offline keeps its last uplink, and one that lost a wireless uplink can report a wired one
// without a port, so only a connected AP with a wireless uplink counts. A circle can't be true: none of it is used.
func meshUplinks(devs []wireDevice) map[string]meshUplink {
	out := map[string]meshUplink{}
	for _, d := range devs {
		mac := model.MustMAC(d.MAC)
		if mac == "" || d.State != 1 || d.Uplink == nil || d.Uplink.Type != "wireless" {
			continue
		}
		if on := model.MustMAC(d.Uplink.UplinkMAC); on != "" {
			out[mac] = meshUplink{d.Uplink, on}
		}
	}
	var circle []string
	for mac := range out {
		at := mac
		for range len(out) {
			at = out[at].on // "" once it is on a cable
			if at == mac {
				circle = append(circle, mac)
				break
			}
		}
	}
	for _, mac := range circle {
		delete(out, mac)
	}
	return out
}

// radios merges a device's radio settings with what each radio runs now:
// the running channel and power win over settings ("auto").
func radios(d wireDevice) []model.WiFiRadio {
	out := []model.WiFiRadio{}
	idx := map[string]int{}
	for _, r := range d.RadioTable {
		band := model.BandOf(r.Radio)
		if band == "" {
			continue
		}
		x := model.WiFiRadio{Band: band, Name: r.Radio}
		if ch, ok := rawNum(r.Channel); ok && ch > 0 {
			x.Channel = int(ch)
		}
		if w, ok := rawNum(r.HT); ok && w > 0 {
			x.WidthMHz = int(w)
		}
		if p, ok := rawNum(r.TxPower); ok && p > 0 {
			x.TxPowerDBm = model.F(p)
		} else if p, ok := rawNum(r.MaxTxPower); ok && p > 0 {
			x.TxPowerDBm = model.F(p)
		}
		if g, ok := rawNum(r.AntennaGain); ok {
			x.AntennaGainDBi = model.F(g)
		}
		idx[r.Radio] = len(out)
		out = append(out, x)
	}
	for _, s := range d.RadioTableStats {
		i, ok := idx[s.Radio]
		if !ok {
			band := model.BandOf(s.Radio)
			if band == "" {
				continue
			}
			i = len(out)
			idx[s.Radio] = i
			out = append(out, model.WiFiRadio{Band: band, Name: s.Radio})
		}
		x := &out[i]
		if ch, ok := rawNum(s.Channel); ok && ch > 0 {
			x.Channel = int(ch)
		}
		if p, ok := rawNum(s.TxPower); ok && p > 0 {
			x.TxPowerDBm = model.F(p)
		}
		x.Clients = s.NumSta
		if u, ok := rawNum(s.CuTotal); ok && u >= 0 && u <= 100 {
			x.UtilPct = model.F(u)
		}
	}
	return out
}
