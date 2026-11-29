package actions

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// wolPort is the UDP port magic packets go to ("discard").
const wolPort = 9

// wolRounds: UDP gets lost, so each packet goes out more than once.
const wolRounds = 3

type (
	sendFunc      func(ctx context.Context, to netip.AddrPort, payload []byte) error
	localNetsFunc func() []netip.Prefix
)

// offerWoL: wake a physical machine that isn't up. Network gear and guests
// aren't offered (a guest is started by its hypervisor).
func (r *Runner) offerWoL(d *diff.Device, inv Inventory) []Action {
	if !r.cfg.WoL.Enabled || d.IsGuest() || (d.Present && d.Status == model.StatusUp) {
		return nil
	}
	switch d.Kind {
	case model.KindServer, model.KindNAS, model.KindClient, model.KindOther:
	default:
		return nil
	}
	var macs []net.HardwareAddr
	for _, m := range d.MACs {
		hw, err := net.ParseMAC(model.MustMAC(m))
		if err != nil || len(hw) != 6 || hw[0]&1 != 0 || strings.Trim(hw.String(), "0:") == "" {
			continue
		}
		macs = append(macs, hw)
	}
	if len(macs) == 0 {
		return nil
	}
	var ips []model.Address
	for _, a := range inv.Addresses {
		if a.DeviceID == d.ID {
			ips = append(ips, a)
		}
	}
	return []Action{{Kind: config.ActionKindWoL, Verb: VerbWake, Label: "Wake", Target: nameOf(d), Via: "Wake-on-LAN",
		Detail: fmt.Sprintf("A magic packet is sent for %s. Wake-on-LAN must be on in the machine's firmware and network card.",
			plural(len(macs), "its network address", "its "+strconv.Itoa(len(macs))+" network addresses")),
		run: func(ctx context.Context) (Result, error) { return r.wake(ctx, macs, ips) }}}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// magicPacket is six 0xFF followed by the MAC sixteen times.
func magicPacket(mac net.HardwareAddr) []byte {
	p := slices.Repeat([]byte{0xff}, 6)
	for range 16 {
		p = append(p, mac...)
	}
	return p
}

// broadcast is a network's directed broadcast address.
func broadcast(p netip.Prefix) (netip.Addr, bool) {
	a := p.Addr().Unmap()
	if !a.Is4() || p.Bits() < 8 || p.Bits() > 30 {
		return netip.Addr{}, false
	}
	b := a.As4()
	v := binary.BigEndian.Uint32(b[:]) | (^uint32(0) >> p.Bits())
	binary.BigEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b), true
}

// destinations are where to send: the configured addresses, the broadcast
// address of each subnet the machine was seen in and of each of this host's
// networks, and the local broadcast.
func (r *Runner) destinations(ips []model.Address) []netip.Addr {
	var out []netip.Addr
	add := func(a netip.Addr) {
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	for _, s := range r.cfg.WoL.Broadcast {
		if a, err := netip.ParseAddr(s); err == nil && a.Is4() {
			add(a)
		}
	}
	for _, x := range ips {
		if a, err := netip.ParseAddr(x.IP); err == nil && x.PrefixLen > 0 {
			if b, ok := broadcast(netip.PrefixFrom(a, x.PrefixLen)); ok {
				add(b)
			}
		}
	}
	for _, p := range r.wolLocal() {
		if b, ok := broadcast(p); ok {
			add(b)
		}
	}
	add(netip.AddrFrom4([4]byte{255, 255, 255, 255}))
	return out
}

func (r *Runner) wake(ctx context.Context, macs []net.HardwareAddr, ips []model.Address) (Result, error) {
	to := r.destinations(ips)
	sent := map[netip.Addr]bool{}
	var last error
	for round := range wolRounds {
		if round > 0 {
			select {
			case <-ctx.Done():
				return Result{}, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		for _, mac := range macs {
			p := magicPacket(mac)
			for _, a := range to {
				if err := r.wolSend(ctx, netip.AddrPortFrom(a, wolPort), p); err != nil {
					last = err
					continue
				}
				sent[a] = true
			}
		}
	}
	if len(sent) == 0 {
		if last == nil {
			last = errors.New("nowhere to send")
		}
		return Result{}, fmt.Errorf("the magic packet couldn't be sent: %w", last)
	}
	var where, names []string
	for _, a := range to {
		if sent[a] {
			where = append(where, a.String())
		}
	}
	for _, m := range macs {
		names = append(names, m.String())
	}
	return Result{Message: "magic packet sent for " + strings.Join(names, ", ") + " to " + strings.Join(where, ", ") +
		"; a machine takes a moment to come up"}, nil
}

// sendUDP sends one datagram (Go allows broadcast on UDP sockets).
func sendUDP(ctx context.Context, to netip.AddrPort, payload []byte) error {
	var d net.Dialer
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	c, err := d.DialContext(ctx, "udp4", to.String())
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetWriteDeadline(dl)
	}
	_, err = c.Write(payload)
	return err
}

// localNets are the IPv4 networks of this host's broadcast interfaces.
func localNets() []netip.Prefix {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 || i.Flags&net.FlagLoopback != 0 ||
			model.InternalInterface(i.Name) {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP.To4())
			bits, _ := n.Mask.Size()
			if ok && !ip.IsLinkLocalUnicast() {
				out = append(out, netip.PrefixFrom(ip, bits))
			}
		}
	}
	return out
}
