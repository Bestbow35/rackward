package model

import (
	"net/netip"
	"strconv"
	"strings"
)

// internalPrefixes name interfaces that are a host's own plumbing for the
// containers and VMs it runs, not a network a cable reaches (M16, decision
// 0031): Docker's and Podman's bridges, veth pairs, libvirt's and LXC's NAT
// bridges, Kubernetes CNI devices, Proxmox's firewall bridges. Every Docker
// host has 172.17.0.1 on docker0: counting it would make every pair of Docker
// hosts an IP conflict.
var internalPrefixes = []string{"docker", "veth", "virbr", "lxcbr", "lxdbr", "incusbr", "podman", "cni", "flannel",
	"cali", "cilium", "kube-", "weave", "fwbr", "fwln", "fwpr", "vnet"}

// InternalInterface reports whether an interface name is container / VM
// plumbing (see internalPrefixes), or the loopback. Docker's user networks are
// "br-" + 12 hex digits; other bridges named br-* (OpenWrt's br-lan) are real.
func InternalInterface(name string) bool {
	n := strings.ToLower(name)
	if n == "lo" {
		return true
	}
	for _, p := range internalPrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	if h, ok := strings.CutPrefix(n, "br-"); ok && len(h) == 12 {
		for _, c := range h {
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return false
			}
		}
		return true
	}
	return false
}

// CountableIP reports whether an address on an interface is one a network
// hands out and two devices could fight over: unicast, not loopback,
// link-local or unspecified, and not on container / VM plumbing.
func CountableIP(ip netip.Addr, iface string) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	if ip.Is4() && ip.As4()[0] == 255 {
		return false
	}
	return !InternalInterface(iface)
}

// MaskBits is a netmask's prefix length: "255.255.254.0", "23" and "/23" are
// all 23. Anything else (not a mask, a mask with a gap, a number past 32) is
// 0, unknown.
func MaskBits(mask string) int {
	if n, err := strconv.Atoi(strings.TrimPrefix(mask, "/")); err == nil {
		if n < 0 || n > 32 {
			return 0
		}
		return n
	}
	a, err := netip.ParseAddr(mask)
	if err != nil || !a.Is4() {
		return 0
	}
	b := a.As4()
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	n := 0
	for v&0x80000000 != 0 {
		n++
		v <<= 1
	}
	if v != 0 {
		return 0
	}
	return n
}
