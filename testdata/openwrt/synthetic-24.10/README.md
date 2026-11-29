Synthetic OpenWrt 24.10 answers (a router VM: WAN on eth0, LAN bridge on eth1, VLAN 20 on the
bridge, WireGuard wg0), written from the ubus / rpcd / LuCI sources. Each file is the data part of
one ubus answer as Fetch stores it (re-encoded through its wire type). Not a recording.

M17 (decision 0032): `wg0` has a `listen_port` (a WireGuard server); `uci-upnpd.json` (miniupnpd on) and
`upnp.json` (luci-app-upnp's `get_status`: two mappings, one permanent) are hand-written from luci-app-upnp's rpcd
script. Unverified until a real router with luci-app-upnp is recorded.
