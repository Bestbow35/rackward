# 0188 — TP-Link Easy Smart switches, read through their web page

Status: accepted
Date: 2026-12-28

## Context
The TP-Link TL-SG108E and TL-SG108PE (hardware V3 on both) should be found, get their ports and VLANs, and be linked on the map, as other
switches are. What V3 offers was read from TP-Link's own newest V3 firmware (SG108E `20171214`, SG108PE `20200415`), whose web pages are stored
uncompressed. A real SG108E and SG108PE V3 were read in December 2026 and answered as their firmware says.

| | In the V3 firmware |
|---|---|
| Name, model + hardware version, firmware, MAC, IP | `SystemInfoRpm.htm`, `info_ds` |
| Ports: on/off, speed now, LAG | `PortSettingRpm.htm`, `max_port_num`, `all_info` (`state`, `spd_act`, `trunk_info`) |
| 802.1Q VLANs: tagged and untagged members (and names, not kept: a port has no field for them) | `Vlan8021QRpm.htm`, `qvlan_ds` |
| PVID of each port | `Vlan8021QPvidRpm.htm`, `pvid_ds` |
| MAC table | no page. Only a debug text in the firmware |
| SNMP, LLDP | no page, no sign of an agent |
| PoE watts or status (SG108PE) | no page. V3 has only PoE recovery (ping and restart) and extend mode |

## Approaches
1. **The web page (proposed).** Has everything above and works through a router. Needs the admin password, over HTTP.
2. **UDP 29808, the protocol of TP-Link's utility.** The same data and no more, by broadcast, so not across subnets or from an ordinary Docker
   network. It would find switches without an address being typed in, but its replies are only scrambled with a fixed key.
3. **By hand only.** Works today: add it as an unmanaged switch. No VLANs, port state or speeds.

## Decision
- **A new source `tplink_easysmart`**, one entry per switch: URL, user name (default `admin`), password. Same shape as `swos` (0004).
- **Read-only by a fixed list of pages.** These switches change settings with GET requests (`qvlanSet.cgi?…`, probably `reboot.cgi` too), so refusing
  other methods is not enough. The collector requests the four pages above and `Logout.htm`, from one list in the code, and may post only to
  `logon.cgi`. A test fails if it asks for anything else.
- **Log in, read, log out, every cycle.** The V3 firmware sets no cookie, so the switch most likely knows a session by the client's IP address:
  while Rackward is logged in, anyone else on its address would be too. Logging out keeps that short, also when the answer to the login got lost. The switch limits how many may be logged in, and says so
  (`errType` 3 and 4): reported as that, not as a wrong password. So is an SG108PE that wants a new password first (6).
- **Speeds** from the page's own list: 0 no link, 2–3 10, 4–5 100, 6 1000 Mbps. Any other code is unknown.
- **VLANs only when 802.1Q is on.** The PVID is the untagged VLAN, tagged members are the tagged ones. Port-based and MTU VLANs are not reported.
- **A new linking rule for a managed switch that never shows a MAC table.** When a port of another switch has learned this switch's MAC, has no LLDP
  or LACP evidence, and holds no other switch, router or access point, the two are linked (`fdb`, 50; this switch's port unknown). The other devices
  on that port are put behind it, port unknown, as for an unmanaged switch added by hand. A cable added by hand always wins. When more than one port
  qualifies, none is chosen. Only this rule places such a switch, also when it is alone on the port. When unsure there is no link:
  - **A MAC nobody knows on that port stops it**: it could be a switch or router in between. The link notes say so. This places fewer switches; a
    cable by hand solves it, and then the devices behind it are placed too.
  - **What has the switch's gateway address counts as a router**, also when a source lists it as an ordinary client.
  - **The other tables must agree**: each other switch that knows this one must see it through the port that leads to the chosen switch.
  - **The source says that it never shows a table** (`Snapshot.NoMACTable`). A switch whose table couldn't be read this time is not one of these, or
    the map would change for one scan.
- **The limit is in the guide, not a warning.** That the switch has no MAC table never changes, and a warning means something to fix. The source's
  guide in the app and the setup guide say that the devices behind it have no port until their cable is added by hand.

## Not included
PoE figures, traffic counters, configuration backup, changing anything, other Easy Smart models (they may work, but are not claimed), and finding
switches by broadcast.

## Testing
Synthetic fixtures for both models, built from the V3 pages and marked SYNTHETIC. Tests for the parser, the page list, login refused and login full, and
the linking rule: one switch, two in a row, one behind a router's port, and a cable by hand. Since December 2026
also a scrubbed recording of each real switch; the synthetic SG108E stays for its LAG, which neither real one has.

## To check on the real switches
Whether a session follows the IP address, whether reading logs a browser out, and whether the switch passes LLDP on: then the switch above it would
hear a server behind it as its own neighbour, and link the two directly. A cable added by hand corrects that.
