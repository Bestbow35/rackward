package sources

// genieProvision is the GenieACS provision script the guide gives (also in the
// setup guide §5h): on each inform, at most every five minutes, GenieACS reads
// from the router what Rackward shows. It sets nothing.
const genieProvision = `const now = Date.now(300 * 1000);
const roots = {
  InternetGatewayDevice: [
    "DeviceInfo.*", "ManagementServer.*",
    "LANDevice.*.LANHostConfigManagement.*", "LANDevice.*.LANHostConfigManagement.IPInterface.*.*",
    "LANDevice.*.LANHostConfigManagement.DHCPStaticAddress.*.*", "LANDevice.*.LANEthernetInterfaceConfig.*.*",
    "LANDevice.*.Hosts.Host.*.*", "LANDevice.*.WLANConfiguration.*.*", "LANDevice.*.WLANConfiguration.*.PreSharedKey.1.*",
    "LANDevice.*.WLANConfiguration.*.AssociatedDevice.*.*", "WANDevice.*.WANEthernetInterfaceConfig.*",
    "WANDevice.*.WANConnectionDevice.*.WANIPConnection.*.*", "WANDevice.*.WANConnectionDevice.*.WANIPConnection.*.PortMapping.*.*",
    "WANDevice.*.WANConnectionDevice.*.WANPPPConnection.*.*", "WANDevice.*.WANConnectionDevice.*.WANPPPConnection.*.PortMapping.*.*"
  ],
  Device: [
    "DeviceInfo.*", "ManagementServer.*", "Ethernet.Interface.*.*", "IP.Interface.*.*", "IP.Interface.*.IPv4Address.*.*",
    "Routing.Router.*.IPv4Forwarding.*.*", "NAT.InterfaceSetting.*.*", "NAT.PortMapping.*.*",
    "DHCPv4.Server.Pool.*.*", "DHCPv4.Server.Pool.*.StaticAddress.*.*", "DHCPv4.Server.Pool.*.Client.*.*",
    "DHCPv4.Server.Pool.*.Client.*.IPv4Address.*.*", "Hosts.Host.*.*", "WiFi.Radio.*.*", "WiFi.SSID.*.*",
    "WiFi.AccessPoint.*.*", "WiFi.AccessPoint.*.Security.*", "WiFi.AccessPoint.*.AssociatedDevice.*.*"
  ]
};
for (const root in roots)
  for (const p of roots[root])
    declare(root + "." + p, {path: now, value: now});`
