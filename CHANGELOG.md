# Changelog

What changed in each Rackward release. Versions follow [semver](https://semver.org): `vMAJOR.MINOR.PATCH`.
Each release gets a `## vX.Y.Z — YYYY-MM-DD` section before it's tagged: the release workflow attaches this file
and uses the section as the release notes, and the app shows it under *What's new* after an upgrade
(decision 0034). Work not released yet goes under *Unreleased*. The `VERSION` file is the number a build from
source carries; set it to the new number with the release's section.

## v1.42.0 — 2027-01-02

- **Rooms, for what isn't in a rack.** Add the living room or the terrace next to your racks, and put the TV, a speaker or the switch on the desk in it, linked to a device or not.
  End a cable at a room or at something in it, and the room shows how each thing is wired, all the way back to the rack. A rack or media box can stand in a room too. Works without any rack.
  (Contributed by dvanvolk.)
- **The map is smoother, above all a large one.** Moving the mouse over cables no longer makes the whole map fade and come back each time, and it does less work while nothing happens.
- **A device you add by hand can be one Rackward already found.** Choose it under *Same as a device Rackward found*: it's then on the map once, with your name and ports, and its address and state from the scans, instead of
  twice with an IP conflict. Good for an old switch that only your router knows. (Asked for on Discord.)
- **Patch panels can have a letter,** like the one on the panel itself: ports then read A1 to A24 and B1 to B24 in racks, cable lists, labels and exports. New panels get the first free letter; yours stay as they are until
  you add one under *Racks → Arrange hardware*. On a floor plan, a wall jack shows its rack and port, such as Rack 01-B7. (Contributed by Eltarius.)
- **Services are checked at their home address, not the Tailscale one.** A VM or container host that is also in a VPN was often checked, and opened from Services, at its VPN address. Existing checks move over by themselves,
  except those you edited. (Reported by AlTaiRius.)
- **Fixed: after a restart, working devices no longer show a red dot for 5 minutes.** Rackward could start before the network was up, and its first scan then failed for every source. It now scans again after a few
  seconds, until the network is there. The dot on a source's card on Home says *last scan failed* when you point at it: the device itself may well be up.
- **Synology bonds show the LAN ports in them,** also with Open vSwitch on, where the bond and its address were missing until now. (Contributed by Eltarius, tested by magicdude4eva.)
- **One line for a bond between a UniFi switch and a Synology,** with the combined speed, such as 2G. It used to show as a single 1G cable. (Contributed by Eltarius.)
- **Devices drawn with their real front take only the room they need on the map.** (Contributed by Eltarius.)
- **Server cards on the map show the case you chose and its iLO or iDRAC port,** with each cable in its own socket. Turn on *Server cards* and *Real fronts* under *View*. (Contributed by Eltarius.)
- **The QNAP TS-864eU to pick in racks, and 4,800 more device types** whose real ports Rackward knows, many of them cameras. (Contributed by schmidi.)
- **Fixed: the Home Assistant card works with a user who is no administrator,** as its guide advises. Its ready-made blocks (people home, lights and switches on) asked for something Home Assistant allows
  administrators only, and counted each time as a wrong login there.
- **Fixed: the Beszel card works with a read-only user.** Until now it took only a superuser's login, although its own steps said otherwise.

## v1.41.0 — 2027-01-02

- **Security: passwords in notes could reach AI assistants.** Rackward flags a note that looks like it holds a password or key, and promises not to show it to an assistant connected over MCP.
  Searches, lists and the recovery plan still showed it. Now it's withheld everywhere. If you connected an assistant, or run Rackward without a login, and had a password in a note: change that password.
  Logins you gave Rackward for your sources were never shown. (Reported by Yusufbek10 and zjean.)
- **24-hour or 12-hour time, as you like.** *Settings → Time*, next to *Size* and *Language*. *Auto* leaves it to your browser. Kept in each browser. (Contributed by magicdude4eva.)
- **Dutch on every page,** with the setup guides of all sources and the usual error messages. Pick it under *Settings → Language*. (Contributed by zjean.)
- **Fixed: dates and times in English follow your browser again.** Since v1.40.0 they were always written the American way, like 1/31/2027, 3:05 PM.
- **Fixed: a picture can be used as a floor plan again.** Every file was refused with *That file isn't an image the browser can read*. (Fixed by schmidi, reported by AlTaiRius.)
- **Fixed: a floor you remove is gone from the page right away.** It used to stay until you opened the page again. (Reported by AlTaiRius.)

## v1.40.0 — 2027-01-01

- **German and French on every page,** with the setup guides of all sources and the usual error messages. What your devices write, logs and the recovery document stay as they are. (Contributed by Eltarius.)
- **Racks: lay a device on a shelf flat or upright.** Pick *Horizontal* or *Vertical* in the item's form; the picture follows, for this place only. (Contributed by Eltarius.)
- **Racks: 39 more models to pick.** 35 of them are for where your line comes in, in France: Livebox, Freebox, SFR and Bouygues boxes, business routers and fibre handoff devices, with their real ports. Also the
  NETGEAR JGS516PE, Freebox Pop, Synology DS918+ and HPE DL360p Gen8. (Contributed by Eltarius.)
- **No unreadable characters after a device's name.** Some devices, such as a humidifier, send a few bytes of their memory along with their name over DHCP. Those are left out now.
  A device you had seen with such a name gets its real one at the next scan. (Contributed by pepo72.)
- **Pick a subnet's VLAN from the ones Rackward found,** or type any number. A number that a source reports links the subnet to that VLAN: its name shows in the list, and a click opens it. (Contributed by schmidi.)
- **A gateway or Linux machine read over SNMP shows only its real ports.** Its bridges, VLANs and dummy interfaces no longer count as ports, so a UniFi Cloud Gateway Fiber has 7 instead of 13.
- **A Synology's bond shows up, with the ports in it,** and a port with nothing plugged in no longer shows as up. Which ports belong to the bond isn't read yet.
- **Zerobyte and Healthchecks on Backups.** Add Zerobyte to see every backup with its last good run and why one failed, and the copies it sends to another repository. Add a Healthchecks project to
  see the jobs that report to it: failed, didn't call in time, or never called at all. *Sources → Add* has the steps for both.
- **Updates lists the applications on your UniFi console,** not only the firmware: UniFi Network with the version it runs and the one the console offers. Protect, Access and Talk show too once
  Rackward's account may view them; the guide says what each of those roles opens. Nothing to set up for Network. (Asked for by magicdude4eva, worked out on a real console by Eltarius.)
- **CrowdSec as a source.** *Exposure* now also shows who is kept out: every address CrowdSec blocks, why in plain words, and for how long, and how many more its blocklists hold. If it blocks one of your
  own devices or your own internet address, that is at the top, with the commands to let it in again, and you can get a message (*Alerts → Choose notifications → Security*). Its key can only read.

## v1.39.0 — 2027-01-01

- **Gear stays in the rack when its device leaves the inventory,** whether you removed the device or its source no longer lists it. It keeps its place, name and model, the cables on it,
  what powers it and its management controller. When the device comes back, link it again in the item's form. Until now the place and every cable on it were deleted. (Contributed by dvanvolk.)
- **IP addresses: see where your notes and the network disagree.** *To check* lists addresses another device is on than the one you wrote down, planned ones that are in use, and ones whose device
  moved, was deleted or hasn't been seen for 30 days (unless it's marked *Fine when it's off*). *Not written down* lists the addresses you have no note about. A scan still never changes what you wrote. (Contributed by dsmitty166.)
- **Give a subnet its VLAN.** Open a subnet on *IP addresses* and assign one, also when no source reports it. A scan never changes it. (Contributed by schmidi.)
- **Virtual IP addresses.** Mark an address that moves between devices (keepalived, VRRP, a cluster), from the conflict list or its description: it is no longer reported as a conflict or as a changed address. (Contributed by schmidi.)
- **Say what a device really is.** *Change type…* on a device's page and in the map's side panel, for one its source takes for something else, like your provider's router listed as a client. Scans keep your
  choice. As a router it is on the map even when its cable isn't known, and you can be told when it is gone. *Use the source's type* goes back.
- **Rackward speaks German and French.** Choose the language under *Settings → Language*; each browser remembers its own, for view-only users too. English stays the default. Setup guides, messages from your devices
  and some less-used pages are still in English. How to help, or add your language: https://github.com/Bestbow35/rackward/blob/main/docs/translating.md (Contributed by Eltarius and Hellraiser28.)

## v1.38.0 — 2027-01-01

- **Self-signed certificates are remembered.** When you add a source whose device signs its own certificate, Rackward used to stop checking it. Now it shows the certificate's
  fingerprint, to compare with your browser's, and from then on accepts only that one: no password or key is sent to a server that presents another. Sources you already have work
  as before; open one and press *Check the certificate* to remember its certificate. In `config.yaml` it is `cert_sha256`, for actions too. (Contributed by pepo72.)
- **IP addresses: name a subnet.** Give one that has no name a name, or change one that says little, like "dhcp": click the pencil next to it under *Subnets*. Empty the field to go back to the name its
  source gives it. Nothing changes on your router. (Contributed by dsmitty166.)
- **Put many devices in a zone at once:** in *View → Devices not in a zone*, **Add 8 to Rack 01** takes in every device that already stands on that zone. Anywhere on the map, select devices and choose **Add to zone**. One *Undo* takes it all back. (Contributed by dsmitty166.)
- **Wired devices can follow their switch into a zone:** check *Devices plugged into this zone's switches belong to it too* in a zone's editor, and its clients are in the zone, also those you plug in later. A zone you choose for a device yourself always wins, also *No zone*. Off unless you turn it on. (Contributed by dsmitty166.)
- **A host is no longer blamed while something on it still answers:** containers inside a VM count too before Rackward says that a host isn't answering. When a container in a VM fails just before its whole host does, you get one message instead of two.
- **Discard means discard:** an IP address note or asset record you discard right after typing is no longer added.
- **No more doubles when something fails halfway:** if a device you add by hand is saved but its cable isn't, *Try again* keeps the same device. The same goes for a Home card and its widget.
- **Racks:** the Racknex UM-SBC-202 is no longer drawn as a UCTRONICS rack. (Contributed by magicdude4eva.)
- **Racks:** a detailed drawing for the Synology DS1019+. (Contributed by magicdude4eva.)
- **Gear library:** 21 more Racknex rack mounts, for Raspberry Pis and FRITZ!Box routers. (Contributed by magicdude4eva.)
- **Rackward in other languages:** the Sources page can be translated too, and German has it. Nothing changes for you yet: the choice of language stays hidden. (Contributed by Hellraiser28.)
- **Do you use Floor plans?** We're thinking about removing that page and would like to hear from you first. Nothing changes in this version. Vote or tell us what you use it for: https://github.com/Bestbow35/rackward/discussions/137

## v1.37.0 — 2026-12-31

- **IP addresses: one list of every address, and your own notes on them.** *All addresses* shows what was discovered and what you wrote down, with a name, a description and who to ask. A planned address is never offered as free, and Rackward tells you when a different device is on one. A scan never changes what you wrote. (Contributed by dsmitty166.)
- **USB printers on the map, through CUPS.** A new source shows each USB printer with the machine it is plugged into, and warns about low toner, a stopped queue or a printer that is offline. (Contributed by zjean.)
- **Routers with TR-069 management, through GenieACS.** A new source reads model, firmware, networks, the internet connection, connected devices and Wi-Fi. It only reads. Tried on one real router. (Contributed by marcelo-jrkiko.)
- **Hardware you can recognise:** detailed drawings for 178 models in racks, the side panel and the device page, and smaller ones on the map. A cable ends on the same socket in every view. (Contributed by Eltarius.)
- **Racks: you can see where one thing ends and the next begins.** Everything mounted has a clear edge and ears with screws. (Contributed by dvanvolk.)
- **Map zones:** devices put in a zone leave room for tall real fronts. A change that can't be saved leaves nothing behind, and *Undo* waits its turn. (Contributed by dsmitty166 and Eltarius.)
- **Find the devices that aren't in a zone:** *View → Devices not in a zone* points them out, and you can step through them and set each one's zone. (Contributed by dsmitty166.)
- **A new zone makes room for itself:** whatever stands in its frame without belonging to it moves outside, and one *Undo* takes it all back. (Contributed by dsmitty166.)
- **Get started is clearer:** it names what Rackward reads now, such as Docker, ESXi and more routers, and lists Backups and Power. A step that isn't for you can be skipped. Pi-hole and other sources that can't draw the map no longer tick the network step, so it can show up again for you.
- **About has a button for the Discord server,** beside the Telegram chat.
- **Updates lists only what is still there:** a device that is gone, such as a second entry of the same router from long ago, no longer shows up as needing an update.
- **Stratix switches keep their cables in place** when you fit an expansion module. (Contributed by Eltarius.)
- **No "possible unmanaged switch" on an access point's radio.** (Contributed by pepo72.)
- **Gear library:** Synology DS1019+, Eaton Ellipse PRO 850 IEC and Racknex UM-SBC-202. (Contributed by magicdude4eva.)

## v1.36.0 — 2026-12-31

- **Rackward is on Discord:** a help forum, a place to show your setup, and a channel for trying new things on your own gear. [Join the server](https://discord.gg/JwuEU7hmTB).
  The Telegram chat stays open too.
- **DIN rails,** for switches on a wall or in a control panel: *Racks → New rack → DIN rails*, with 1 to 12 rails. What you clip on a rail stands upright and to scale, with every port
  in its place. Drag it along the rail, to another rail, or to and from a rack. The upgrade clears the *Undo* steps kept in Racks once; the racks themselves don't change.
  (Contributed by dsmitty166.)
- **Industrial switches have their real fronts:** Allen-Bradley Stratix 2500 (1783-LMS8), 5200 (CMS6B, CMS10DN, CMS20DN), 5400 (HMS4SG8EG4CGN), 5700 (BMS20CGN) and 5800 (MMS10 and MMS10AR),
  and the FortiSwitch Rugged 112F-POE. On a rail, on the switch's page and in the map's side panel every jack, terminal and printed number is where it really is, and the lamp beside a port is lit
  when it has a link. A Stratix 5800 can have an expansion module beside it: choose it under *What's in it* on the switch's page or in the rack. The map draws the same front plainer, with large
  port numbers clear of the cables. (Contributed by dsmitty166; the plainer map front is an idea of Eltarius.)
- **FortiSwitch 124G and 124G-FPOE** have their real fronts too. (Contributed by dsmitty166.)
- **Stratix switches are Rockwell Automation's,** no longer Cisco's, and their empty SFP cages stay in the list of ports. Some older Cisco switches can show their empty cages now too.
- **Racks have their real proportions:** a rack unit has its true height for its width, so gear no longer looks squashed. That makes a rack about half as tall again; *Compact view* beside the zoom
  brings the lower one back, and your browser remembers it. (Contributed by Eltarius.)
- **Only real hardware takes up rack space:** a server's iLO, iDRAC or IPMI and its virtual machines no longer can. Add the server itself, and its management controller belongs to it. What you
  placed before stays where it is. A server in *Racks* shows its hypervisor and what runs on it. (Contributed by Eltarius.)
- **A device put in a zone never lands on another card,** also when the zone is full, collapsed, or has clients or Wi-Fi devices in it that you hid. If the change can't be saved, the map no longer
  says it moved, and *Undo* takes back the change before it. On a phone, *Undo* is within reach while the device's panel is open. (Found by Eltarius, contributed by dsmitty166.)
- **No false IP conflict between Fortinet devices.** They leave the factory with 192.168.1.99, and a FortiSwitch keeps it beside the address it is given, so several of them were one big
  conflict. The address is now left out while it isn't used. An open conflict goes away by itself after a few scans. (Contributed by dsmitty166.)
- **MikroTik: the configuration history has only real changes.** Traffic counters, spanning tree state, pool usage and the address from your provider counted as configuration, so some routers
  had a new version at every scan. They are left out now, and flow control, which was missing, is in. The first scan after upgrading shows one last change for it. (Contributed by pepo72.)
- **Rackward in other languages:** the map, Services and Alerts have their French texts, and Services has its German ones. Nothing changes for you yet: the choice of language stays hidden until
  the main pages are translated. How to help: [docs/translating.md](docs/translating.md). (Contributed by Eltarius and Hellraiser28.)

## v1.35.0 — 2026-12-30

- **Set a device's zone from the device itself:** click it on the map and its panel says which zone it is in, such as *Equipment room › Rack 01*. Pick another one, *No zone* or *New zone…* there.
  If its card stands outside the zone, it moves to a free place in it, and one Undo takes back both. (Contributed by dsmitty166.)
- **MikroTik: Wi-Fi clients on their access point.** With the wifi package (RouterOS 7.13 and later), the registration table puts each client on its access point with its
  band and signal, also before it has an ARP entry. On a CAPsMAN every CAP is an access point; a client goes to its CAP by MAC address, or by an identity only one CAP
  has, and otherwise stays without one instead of a guess. The read-only group needs nothing new. (Contributed by pepo72.)
- **Three sources for older hardware:** HP iLO 3 (ProLiant G7 servers, which have no Redfish), HP P2000 / MSA disk arrays and IBM
  Storwize. They show power supplies, fans, temperatures, controllers, every disk and RAID set, with alerts when a part fails; a G7
  server and a Storwize also what they draw. All read-only, each with its steps under *Sources → Add*. Written from HP's and IBM's
  manuals and not tried on real ones yet: tell us how yours does.
- **FortiSwitches: the devices plugged into them get their cables.** Rackward now reads the MAC table of a FortiSwitch, which numbers its rows where other switches put the address, so every entry
  was left out. While the table changes, Rackward reads it again, so that a device doesn't end up on its neighbour's port. If a table doesn't hold still, the one of an earlier scan is used, and the
  source says so. (Contributed by dsmitty166.)
- **No more cable to a device that is on Wi-Fi.** A switch has a Wi-Fi device in its MAC table on the port that leads to its access point. When nothing else was on that port, the map drew a cable
  to it. Such a cable goes away by itself, without a "link down" alert. This needs a source that says who is on Wi-Fi, such as UniFi, Omada or MikroTik. (Contributed by dsmitty166.)
- **No false "link down" for a device with another one behind it,** such as a door hub with its reader. When the switch had both on its port, the map lost the cable to the first one. If a cable
  you added by hand joins the two, the cable to the switch now stays, and Rackward doesn't suggest an unmanaged switch there. (Contributed by dsmitty166.)
- **Rackward in other languages:** the racks can be translated too, and German has them. Nothing changes for you yet: the
  choice of language stays hidden until the main pages are translated. How to help:
  [docs/translating.md](docs/translating.md). (Contributed by Hellraiser28.)

## v1.34.0 — 2026-12-30

- **Zones can be collapsed:** click a zone's name to fold it. It then shows how many devices are in it and how many need a look, and every cable that leaves it stays as its own line. Point at a
  cable to see both ends, or click it to open just the zones it needs; *Previous view* brings you back. *Tidy up*
  now also keeps a switch above the zones it serves. (Contributed by Eltarius.)
- **A cable in a bond no longer shows as down when its switch moves an address to another port of the bond.** A switch can learn an address on any port of a bond, so a quiet port says nothing
  about its cable. It stays up while its port is up and another cable of the bond is seen, and an address that changes port is no "link moved". (Reported by dsmitty166.)
- **OpenWrt: port forwards and DHCP pools are read when an option is written as a list,** as iStoreOS does. One such option left out all of them. (Reported by nickdlkk.)
- **Media: a request whose newest season is only announced is no longer "stuck".** Without an air date yet, it now says "up to date, more episodes to come", without an alert.
  (Reported by magicdude4eva.)
- **Racks: small network ports are readable,** instead of a blur of pins and lights. (Contributed by Ohems.)
- **Two unmanaged switches in a row, added by hand,** no longer put every device behind the first one. A device you cabled by hand (to the second switch, or to a port on the first) stays where your
  cable says, instead of also hanging off the first switch, which drew it twice and showed `1+1`. (Contributed by pepo72.)
- **A NAS's shared folders** are listed on its device page by volume, with how full each volume is and what each folder takes. Health also
  says how large a NAS volume is and how much is left. (Contributed by schmidi.)
- **Alerts to WeCom, Feishu and DingTalk groups.** The Alerts page now offers the group robots of
  WeCom （企业微信）, Feishu （飞书） and DingTalk （钉钉）: paste the robot's webhook address (and its
  signing secret, if you turned signing on) and Rackward sends there, test message included. In
  `config.yaml` they are `wecom://<key>`, `feishu://<token>[?secret=…]` and
  `dingtalk://<token>[?secret=…]` targets. WeCom's was tried for real, the other two weren't yet. (Contributed by nickdlkk.)

## v1.33.0 — 2026-12-30

- **Zones on the map,** if you want them: draw a room or a rack around devices, give it a name and a color, and put zones inside each other. Moving a zone takes everything in it along, a lock keeps it
  in place, and Undo covers it all. Choose *Add → Create zone*, or select devices first. Without zones the map stays as it is. (Contributed by Eltarius, an idea of dsmitty166.)
- **Updates: how to update, and where.** Each row that needs updating has *How to update*: the steps for that very thing, such as the menu in TrueNAS or UniFi, or commands you can copy. They name the very
  Proxmox container (with a snapshot first), Docker compose folder and service, or Kubernetes workload or Helm release, and the way back. Parts of k3s itself say to update k3s. Rackward only shows them.
- **Kubernetes: the Gateway API.** Names from `HTTPRoute`s now get uptime checks, certificates and their place on the Cluster page,
  like Ingress names, with their Gateway as the proxy. If you already read a cluster, run the `kubectl apply` command of the guide once more (setup guide §8b).
  (Contributed by schmidi.)
- **FortiSwitches: which port each cable of an aggregate is in.** LLDP doesn't say, so Rackward compares the traffic at both ends: what one sends, the other receives. Until that is clear, the map names
  the ports it can be ("port25 or port26") instead of the trunk, and draws the cable into the sockets of those ports. When all but one are known, the last one follows.
- **FortiSwitches: a cable that was in the inventory twice before v1.32.0 is there once,** without a "link down" alert. The switch's own `internal` interface is no longer a port with a cable in it.
  (Both contributed by dsmitty166.)
- **Centec switches (CentecOS) over SNMP** are recognised as switches, with their model, version, serial number and ports. The V530-24T8X has its front panel, marked approximate: a photo of
  the front helps us check it. If you already have one on the map, it changes at the next scan and keeps its name, place, cables and notes. The switch shows no MAC table over SNMP, so its cables
  come from its neighbours or are added by hand. (Contributed by dsmitty166.)
- **No more cable that ends on a switch's VLAN.** When only a switch's own MAC address is known, its port now shows as unknown.
- **SNMP: model and serial number of more devices,** those that name their one part without saying what it is. (Contributed by dsmitty166.)
- **Rackward in other languages:** the map can be translated too, and German has it. Nothing changes for you yet: the
  choice of language stays hidden until the main pages are translated. How to help:
  [docs/translating.md](docs/translating.md). (Contributed by Hellraiser28.)

## v1.32.0 — 2026-12-29

- **"Fine as it is" for a disk, share or anything else under Health,** with a comment if you like. For a backup NAS that is on once a week: its share no longer counts as a problem or alerts,
  also when it comes and goes. If something else goes wrong with it, or it gets worse, you hear about it again. You find it under Health, on the device's page and in the alert.
- **"Fine when it's off" now also works for a NAS, server or PC,** not only for VMs and containers. While it is off, there is no alert for it, what runs on it, its cable or its source.
- **QNAP,** a new choice on the Sources page (QTS and QuTS hero): the NAS with its ports, processor and memory use, volumes, shared folders with their sizes, storage pools, drives and the firmware
  update it offers. Apps, containers and VMs aren't read yet. Tried in part on one TS-864eU with QTS 5.2.11: please tell us how it goes on yours. (Contributed by schmidi.)
- **TP-Link TL-SG108E and TL-SG108PE** are a new source: ports and link speed, LAGs and VLANs, read from the switch's web page with its admin password, because it has no read-only login.
  They don't show which device is on which port, so what is behind one is on the map without a port until you add its cable. Tried on a real one of each, hardware V3. (Contributed by zjean.)
- **A switch that shows no MAC table finds its place on the map,** with the devices behind it, when a switch next to it does show one. When a device nobody knows is on the same port, it isn't
  linked: that could be a switch in between. Add the cable by hand then. (Contributed by zjean.)
- **FortiSwitches managed by a FortiGate: the right cables, once each.** Over SNMP, the trunks that FortiLink makes by itself now show as bonds with their ports. A cable to the FortiGate or to
  another switch is drawn from port to port, and a bond of two cables counts as two. A bond that loses a cable no longer says that the other one moved. (Contributed by dsmitty166.)
- **Synology: its cables reach the right LAN port,** also with Open vSwitch on. When DSM doesn't tell, *Match LAN ports…* on the NAS's page lets you say which client it is. One failed reading no
  longer moves its cable to another device, and a session DSM refuses is tried once more. (Contributed by Eltarius.)
- **Ubiquiti EdgeRouter: the devices behind it, from one source.** Fill in the community of the router's SNMP agent and the EdgeRouter source also finds the devices on its networks. Adding the
  router a second time as an SNMP device is no longer needed; if you have both, that keeps working. (Contributed by zjean.)
- **One Home card for several devices that answer the same way:** add them under *Devices* on an *Any JSON API* widget. A table gets a column for each, a list says which device a row is from.
  They are read at the same time, so one that is down only leaves its own column empty. (Contributed by mcheng916.)
- **Home as YAML: `url:` on a found card** sets the address it opens, such as the one of your reverse proxy. Take the line out and the card follows the app's address again. (Contributed by mcheng916.)
- **The map: a switch for bundled cables** (View → *Bundle cables*), to follow each one by itself. Rows whose bundles touched now share one. *Server cards* keep a host and its iLO or iDRAC together,
  also with the lists hidden. (Contributed by Eltarius.)
- **Racks: the model picker of a 10″ rack says when it hides 19″ models,** and can show them. Before, it only said that nothing matches. (Contributed by Eltarius.)
- **A renamed admin keeps the name when the password in the config changes.** Before, the name went back to `admin` without a word. (Contributed by Eltarius.)
- **Proxmox: a backup job saved with its numbers as text can be read.** Before, adding such a server failed with "cannot unmarshal string". (Contributed by Eltarius.)
- **A server and its iLO stay one device** when a scan of the network fails: their serial number joins them too. (Contributed by Eltarius.)
- **No more false "link down" alerts after a controller restarts.** An alert makes Rackward scan again at once, and that scan counted towards `gone_after_cycles`. Only scheduled scans and *Scan now*
  count now. (Contributed by secman101.)
- **No more cable between two access points that isn't there.** Some switches pass on what access points announce, so two of them looked connected to each other. Add the cable from each to its
  switch by hand if no source shows it. (Contributed by zjean.)
- **Rackward in other languages:** Home and *Get started* can be translated too, with German and French so far. Nothing changes for you yet: the choice of language stays hidden until the main pages
  are translated. How to help: [docs/translating.md](docs/translating.md). (Contributed by Hellraiser28 and Eltarius.)

## v1.31.0 — 2026-12-29

- **Ubiquiti EdgeRouter,** a new choice on the Sources page: its ports, networks and VLANs, DHCP leases and reservations, port forwards, firmware updates, and an alert when the internet connection drops.
  It needs a user of the level Operator, which can't change anything. To put the devices behind it on the map too, add the same router as an SNMP device. (Contributed by zjean.)
- **SNMP reads a router's ARP table:** the devices on its networks appear on the map. If you already have a router as an SNMP device, many can appear at once after this update. (Contributed by zjean.)
- **A new source gets a real name:** *Test* fills in the name of the device it read, instead of `swos-2`. Only when it reads one device and you haven't typed a name yourself. (Contributed by zjean.)
- **Proxmox: one VM can no longer stop the whole source.** When the guest agent in a VM didn't know a command, as on OPNsense, nothing was read from Proxmox at all. Now only that VM's disk space is
  shown as not known.
- **Server cards: the iLO or iDRAC cable reaches its port** when the switch only knows the controller by its MAC address and the port catalog says which port is for management. (Contributed by Eltarius.)
- **Home as YAML: the check finds what the save would refuse,** such as a widget without its key or with a setting it doesn't know. Before, such a document passed, and saving it stopped partway. A card that
  already has the most widgets it can hold can now have them all replaced at once.
- **Groundwork for Rackward in other languages,** starting with German. Nothing changes for you yet: the choice of language stays hidden until the main pages are translated. How to help:
  [docs/translating.md](docs/translating.md). (Contributed by Hellraiser28.)
- Rackward's web part builds on a Mac again. (Contributed by zjean.)

## v1.30.0 — 2026-12-29

- **Headscale,** a new choice on the Sources page: see every machine in your private network, whether it is connected, and which of your devices it is. Exposure lists what is open to that network (your home
  network through one machine, or an exit node), and you're told when something new is opened. Two weeks before a machine's key runs out, Rackward warns you. Headscale has no read-only keys; Rackward only reads.
- **NetBird,** also new on the Sources page, hosted or your own server: the same for a NetBird network, with a token that can't change anything. It also shows single hosts and names opened to the network, and knows
  your devices by serial number or MAC, so a machine with another name is still recognised.
- **A new release shows up by itself.** With the release check on, Rackward now asks GitHub once an hour instead of once a day, and the banner with the *Update* button appears on open pages as soon as
  a release is found, also after *Check now*. Before, it could take up to 10 minutes or a reload of the page. Still nothing is sent but the request itself.
- **Several releases behind? *Update* says so.** Pressing it first looks for the newest release. It then lists every release since yours, with a link to its notes, and says that the update goes straight to
  the newest. The banner and the message to your alert targets say it too.
- **Every open page loads the new version after an update,** also About and Settings.
- **An unmanaged switch that dies is named in the alert.** When everything behind a switch you added by hand stops answering at once, you get one message that says that
  switch is probably down, not one for every device on it. It needs checks on devices on at least two of its cables. (Contributed by zjean.)
- **A switch added by hand is no longer blamed for everything behind it.** With its own port filled in on the cable, it counted as unreachable all the time. (Contributed by zjean.)
- **TP-Link TL-SG108PE** is in the gear library. (Contributed by zjean.)

## v1.29.0 — 2026-12-28

- **Cisco,** a new choice on the Sources page: Catalyst, Nexus and the small business switches (SG, CBS, C1200, C1300) with every port, its VLANs, PoE and port channels, which device is on which port in every
  VLAN, and the cables to their neighbours over CDP. Access points, desk phones and other Cisco switches they are cabled to are on the map too. Add your wireless controller as well (Catalyst 9800, the
  older AireOS ones, Cisco Business) to see who is on which access point. With SNMP v2c or v3; the guide has the commands. Built from Cisco's documentation and recordings of real
  devices, not tried on one yet: please tell us how it goes on yours.
- **A Cisco switch you already added as an SNMP device** gets the same without doing anything. With SNMP v3 it needs one more line on the switch; Rackward says which.
- **Stackable switches show their model and serial** over SNMP, whoever made them.
- **TP-Link Omada,** a new choice on the Sources page: everything your Omada controller (6.4 or newer) knows about a site is on the map. Switches with every port, its VLANs, PoE and LAGs, access points and
  who is on their Wi-Fi, the gateway with its networks, leases, port forwards and VPN servers, and the cables between them. It uses an Open API credential with the Viewer role, so it can't change anything; the
  guide beside the form shows how to make one. Built from TP-Link's documentation, not tried with real devices yet: please tell us how it goes on yours.
- **HPE iLO 4: both power supplies, and no false temperature alarms.** iLO gives all its power supplies one name, so only the first was shown and a fault in the second stayed hidden. And a sensor without a
  limit says 0 °C, which was taken as the limit. Thanks to Eltarius for finding both.
- **Server cards** on the map (*View → Server cards*, off until you turn it on): a server, its iLO or iDRAC and its VMs and containers on one card, with the network ports the cables go into. By Eltarius.
- **UniFi gateways and switches look like the real ones:** the ports of 25 gateways and three switches are where they are on the hardware, the Dream Machine Beast, Dream Wall and Enterprise Firewall Core
  among them, and cables go around neighbouring sockets. By Eltarius.
- **UniFi: no more warning about an `mld0` port** on every scan for a device bridged over Wi-Fi 7 multi-link. By secman101.

## v1.28.0 — 2026-12-28

- **Reminders, if you want them:** the small clock beside a notification (or a whole category) tells you again every 6 hours, every day, every week or as often as you like, for as long as
  the problem lasts. Off unless you turn it on. Rules have it too (`remind` in config.yaml).
- **Acknowledge** an alert you know about: its reminders stop, it stays on the page and is still watched.
- **Told again when it gets worse**, not when nothing changed: a disk with another fault or more bad sectors, a pool that loses one more disk.
- **Early warnings stay on the Alerts page** under *Needs a look* until they are over, and you now get one message when they are. A warning that comes and goes is sent once: it is over when
  two readings in a row were fine.
- **The same disk warning isn't sent again and again.** When a Proxmox host couldn't read a disk's SMART values for once (a sleeping disk), the disk counted as well again, and its warning
  was sent anew at the next reading. It now stays as it was for up to a day. The same goes for two sources of the same kind that both see one machine (two Proxmox entries for one cluster,
  say): what only one of them reports no longer disappears when the other one is read. And a Synology that leaves out a drive's SMART result or error count for once no longer counts as good
  news.
- **From the racks to the map.** Hardware you drew in a rack that no source reads can be put on the map: click it, then *Add to map*. Its cables stay on their ports.
  (Contributed by zjean.)
- **A cable that leaves the rack can go to a real device,** such as an access point on the ceiling, also through a patch panel. The connection then shows on the map too. (Contributed by
  zjean.)
- **Apps that only your reverse proxy can reach are checked, and have a card on Home.** With Caddy, Nginx Proxy Manager or Traefik as a source, a name that leads to something without a check
  of its own (a container without a published port, say) is now checked over that name. Only names that lead to your own network, and only once they have answered. Apps that already have a
  check keep their one card. With the proxy down you get one alert, not one per name. (Contributed by zjean.)
- **TelltaleDNS,** next to Pi-hole, AdGuard Home and Technitium: its local names and the names it knows your devices by, upstreams, blocking on or off, a check of its DNS port, and new
  releases. With a widget for Home: queries, blocked, clients and more of the last 24 hours. Tried on a real one. (Contributed by zjean.)
- **Media: a season that is still airing isn't stuck** when every episode that has aired is in. It says when the next one airs.
- **Media: an app you set up by its domain is no longer offered again** under *Found on your network*. Rackward looks where your reverse proxy sends that name, and asks Plex, Jellyfin and
  Emby who they are. Anything else in that list can be hidden.
- **HPE iLO 5 as a source** no longer fails with "HTTP 308": an iLO wants a slash at the end of every address, and now gets it. Not tried on a real one yet: tell us if yours works.
- **Caddy: Rackward no longer reads the whole config,** only the part with your sites. With a DNS challenge the rest holds your DNS provider's API key. Nothing to do for the update, but
  change the `path` line of the read-only window in your Caddyfile to `path /config/apps/http` (setup guide §11b), so nobody else with the window's password can read that key either.
  (Contributed by zjean.)
- **Home:** a new widget that was ready without typing anything (it reads a source you already have) is no longer lost when you close the card with *Done* instead of *Add widget*.
  (Contributed by zjean.)
- **A DNS server in a container** (Pi-hole too) is no longer named after its container's ID, but after its source.
- **Racks:** a switch you added by hand has its ports numbered 1, 2, 3 instead of a row of overlapping "Port1", "Port2".
- **About** says when the *Update* button is on, why there may be nothing to press, and how to turn it off. Italics in the release notes are shown as such, without their asterisks.
- **Large updates:** the installer now also waits longer for a database that isn't in the usual folder.

## v1.27.1 — 2026-12-28

- **Update Rackward with a button.** For installations by the installer or the Proxmox script: run the installer once with `--allow-upgrades` (*How to update* has the command to copy)
  and the banner for a new release has an *Update* button, for admins. It asks first, says how it is going, and when it doesn't work says why and the version you had runs on. It installs
  official releases only, and never by itself. This replaces the *Upgrade* action, which needed settings in `config.yaml` and whose button never showed. (Contributed by ryanm7780.)
- **The Update button works in Docker too.** Add `RACKWARD_CONTAINER_UPDATES: "true"` to the container's environment. Rackward then downloads the release into its volume, checks it and restarts
  on it, without access to Docker, and goes back by itself when the new version doesn't start. Without the setting nothing changes.
- **Safer large updates.** The installer waits up to 10 minutes while a new version is still changing a large database, instead of putting the old version back too soon. After a power cut in
  the middle of an update, the copy of the database from before it is kept, so you can still go back. Uninstalling removes the previous version's program too.
- **Pangolin works.** In v1.26.0 the source failed with "this isn't the integration API" on any Pangolin with its usual database. Now tried on a real one.
- **Kopia works,** as a source and on Home. In v1.26.0 it answered every question with "check credentials". Duplicati, Backrest and UrBackup were tried on real ones too.
- **74 more apps known by name** on Home and in Services, most with their icon: NPMplus, Paperless-AI, ComfyUI, Proxmox Datacenter Manager and Mail Gateway, PatchMon, Termix, CasaOS, Umbrel,
  Odoo, GLPI, Mattermost, Matomo, Music Assistant and many more. Their usual ports are tried in containers and VMs too.
- **Home:** the Arcane widget works with Arcane 3, and with a source's key the Arcane and Pangolin widgets show what that key may read and name the permission that is missing for the rest.
- **Docker, Podman and Portainer, tried on real ones,** and so are the restart actions for containers and services. With a Portainer token that may see no containers, *Test* now says so
  instead of finding nothing.
- **Updates:** a build number is no longer taken for a newer version (Komodo's 254622078), and a Podman container on the newest image no longer counts as outdated.
  With Podman, each container is reported as updated once after this release: its image's checksum is read in another way now.
- **Pi-hole, AdGuard Home, Technitium and Caddy, tried on real ones.** Technitium's DHCP reservations now show, and name their device, also while the device is off.
- **Domains:** a name that a proxy sends to `localhost` leads to the container behind that port. With Caddy, a login in front (Authelia, authentik) is no longer shown as the app, and sites on
  a port other than 443 count as HTTPS.
- **Linux hosts, restic, Borg and SNMP, tried on real ones.** A VM's virtual disk no longer shows *SMART FAILED*, a VM read over SNMP joins its entry from Proxmox, and the Borg steps
  in the guide work now: `borg info --json --last 10`.
- **Kubernetes and signing in with Pocket ID, authentik or Authelia, tried on real ones.** An app deleted from the cluster leaves quietly instead of raising an alert, and an app without a
  running pod no longer counts as updated.
- **Home, 20 widgets tried on the real apps:** Keycloak 26.8 needs one more setting, which the guide and the message now name. OpenCloud shows a quota only when every space has one.
- **Home, 30 of the widgets that come from Homepage, tried on the real apps:** qBittorrent signs in again from version 5.2 on, Homebox's labels show with its newest version, and Healthchecks can be
  tested without a check's UUID.
- **Alerts:** a notice without a link now has a text of its own, which Gotify and Pushover need.
- **Exposure:** a web server's start page no longer counts as an app with its own login. Dockhand and Arcane are recognised by their pages, and NPMplus, Proxmox Datacenter Manager, Termix,
  CasaOS and Umbrel count as apps that manage your lab.
- **Komodo, Arcane and Dockhand, tried on real ones.** A Docker host whose agent calls its manager (the usual setup of Komodo 2 and Arcane 3) now joins its own VM instead of standing beside
  it. A host you read twice, directly and through a manager or through two of them, shows each container once, with one alert instead of several. The guides say how to make keys that don't run out.
- There is no v1.27.0 to download: it was tagged, but its release was never published. This one has everything meant for it.

## v1.26.0 — 2026-12-28

- **View-only users.** A login for family, a wall tablet or a colleague: they see every page about the lab and can't change anything. Notes, logs, config backups, the recovery plan and
  your sources stay closed to them. A user can stay signed in for a year.
- **Sign in with Pocket ID, authentik, Authelia** or another app with OpenID Connect. The new page *Users and access* shows the steps. New people only look until you say otherwise, and your
  name and password keep working. Behind Authelia or authentik as a proxy, groups can decide who is an admin.
- **Connect a program.** Pick Homepage, Prometheus, Home Assistant, Uptime Kuma, Telegraf or Zabbix, and copy the finished configuration. API tokens moved to *Users and access* and belong to
  a user now; the ones you have keep working.
- **Any Linux machine** as a source, with node_exporter: system, disks, RAID, temperatures, waiting updates, and whether it needs a restart.
- **Processor, memory and running time** of Proxmox hosts, VMs and containers, MikroTik and UniFi devices, on their page and on the map.
- **Backups from any script.** Your script calls a link when it finishes. You are told when it fails or when the call doesn't come.
- **Duplicati, Kopia, Backrest and UrBackup** as sources, and a reminder to try a restore.
- **Komodo, Arcane and Dockhand** as sources: the containers of every Docker host they look after.
- **Pangolin** as a source: your public names, where they lead, and which are open to everyone.
- **Updates knows the apps in your containers and VMs:** Immich, Vaultwarden, Nextcloud, Grafana and more than 20 others, with known CVEs for most of them.
- **Widgets for 23 more apps** on Home, among them Ollama, n8n, Wazuh, NetBox, Keycloak, BookStack and Coolify.
- **MikroTik RouterOS: the devices behind the router** are listed as clients, from its ARP table. DHCP leases from Pi-hole or another server now give them their names. (Asked for by RenderErr.)
- **Velop: a device without a known address is listed**, like cameras. (Reported by RenderErr.)
- **A container you delete behind Portainer is gone from Rackward too**, after two scans and without an alert. When Portainer can't reach a host, its containers keep their last state.
- **I removed it.** Take anything that is gone for good out of Rackward, on its page or on the alert. (Both reported by eins2.)
- **Accept an end of life** for something you keep using on purpose, with a comment and a day to be asked again. (Asked for by eins2.)
- **Map: *Add → Cable* offers every device**, also one that isn't on the map yet, like those behind an unmanaged switch.

The sign-in apps, the Docker managers, Pangolin, the four backup programs and the new widgets were built from the apps' own documentation and source code and tried with made-up answers, not
with real ones: tell us how yours does.

## v1.25.1 — 2026-12-27

Fixes only:

- **Undo works in media boxes.** After moving something sideways, turning it or changing where its ports face, *Undo* left it as it was, and the steps before it were gone.
- **Gear that carries something in a media box**, like a Raspberry Pi mount, is drawn as wide as it is. It was drawn across the whole box, over what is beside it. It can't be turned
  upright while something stands on it.
- **Holes are called holes everywhere.** A device's page and the floor plan said "U36" or "52U rack" for a media box, and a shelf in one was a "Shelf, 6U".
- **Map: a Docker host's card doesn't cover the device below it** when neither has a known cable. *Tidy up* corrects a map that is already drawn.
- **Wi-Fi clients on Home** no longer count an access point that is on another one's Wi-Fi.
- **Media: *Ready* counts only what is ready.** Declined requests were listed there too; they are under *All*.
- **Media: HolyArrs without a library folder** is told on the diagram, as it is for Radarr and Sonarr.

## v1.25.0 — 2026-12-27

- **Rackward in Docker.** There is an official image for amd64 and arm64, `ghcr.io/bestbow35/rackward`, made with every release. The README has the command, a Compose file, and how to
  update and go back. When an update doesn't start, the version you had runs again by itself with your data as it was before the update, and the app says so. (Image contributed by zjean.)
- **Media boxes in Racks.** Add the enclosure in your wall as a box with numbered holes. Shelves and gear go in by hole number, gear lies flat on the backboard or stands upright, at
  the left, middle or right, so several fit side by side, and the cables are drawn to it like in a rack. (Contributed by secman101.)
- **HolyArrs on the Media page.** Rackward finds it on your network; a read-only API key is enough. It takes the place of Seerr, Radarr, Sonarr, and Lidarr on the
  diagram: every request is followed from approval until you can watch it, in HolyArrs' own words, and so are the downloads it started by itself. Library & storage
  counts what it holds and compares it with your media server, and there is a Home card. (Contributed by ryanm7780.)
- **A Docker container you delete is gone from Rackward too.** After two scans it leaves the inventory, with its services and checks, and it doesn't alert as gone. Ones that
  were already listed as gone go by themselves. A stopped container stays and alerts as before. (Contributed by ryanm7780.)
- **UniFi: access points without a cable are joined to the one they are on.** A U6 Extender, or any access point with a wireless uplink, stood on the map by itself. It now has a
  dotted line with the band and signal, and the warning about its `vwire` port is gone. (Contributed by ryanm7780.)
- **Proxmox Backup Server: sync jobs that push are listed.** Only the ones that pull were, so an offsite copy made by a push job was missing from Backups and a failed one wasn't told.
  If you have sync jobs with a remote, the account also needs the view-only role RemoteAudit on `/remote`: the source's guide has the two lines. (Contributed by ryanm7780.)
- **Docker, Traefik, Proxmox Backup Server and NUT are checked against real ones**, by ryanm7780: what Rackward shows is what they say themselves. The setup guide has what was compared.

## v1.24.0 — 2026-12-27

- **Kubernetes apps are checked by their name.** Every name that leads to an app in your cluster and answers now has an uptime check on Services, a card on Home and, with HTTPS, its
  certificate's end date. Names that don't resolve on your network, or that lead to someone else's address, are left alone.
- **Ports of a cluster are listed under their app**, not under the machine that happened to be asked. Checks you already have move over with their history.
- **Exposure knows the whole cluster.** A port forward to any of its machines, or to its shared address (MetalLB, for example), now shows which app or which names it opens.
- **One alert when the way into the cluster is down**, not one for every name behind it.
- **The Cluster page looks like the rest of Rackward.** Figures on top, each app with its icon and state, and one coloured cable for everything that uses the same database or service.
  Point at a card to see only its own cables. A click shows what it uses, what uses it and where it runs. It fits any screen, and names say whether they answer.
- **Settings uses the whole screen.** Light or dark and the size are in the top corner, each page has a switch for the sidebar, and the exports are together.
- **API tokens are readable again.** The list of tokens was drawn over the text below it. Setup for Homepage, Prometheus, Home Assistant and AI assistants is now one tab each, closed until you pick one.
- **Sources are cards with their logo and state,** the ones that don't answer first. Adding one is a short list with logos and a search.
- **Installs that ran a test build of renaming devices** (pull request 12) update normally and keep their names. v1.23.0 refused their database.

## v1.23.0 — 2026-12-27

- **Accept an exposure.** You know that port is open and it is meant to be? *Accept…* on the Exposure page turns it green, with a comment if you like, and stops counting it. If it ever
  leads somewhere else or gets riskier, it comes back.
- **Fine when it's off.** Test machines you keep switched off no longer alert: turn it on on the VM's or container's page, or for all of them at once with the button in the alert. While
  one is off, what runs in it isn't a problem either.
- **Home says what the other pages found.** The line at the top also counts exposures to check, certificates running out and assets near end of life, and each leads to its page. It
  only shows what needs a look; Page settings turns it off.
- **Rename any device.** *Rename* on a device's page, or in the panel on the map, gives it your own name everywhere in Rackward. Scans keep it, nothing changes on the
  device itself, and the old name still finds it. *Use the source's name* goes back. (Contributed by ryanm7780.)
- **VMs and containers with more than one network card** no longer show as deleted and new again every few scans when UniFi, or another source that lists clients,
  sees each card. Their extra cards no longer show as separate clients or as an IP conflict. (Contributed by ryanm7780.)
- **Synology: no warning while data scrubbing runs.** DSM reports the scrub in place of "normal", and Rackward took that for a problem.
- **Media: a request for some seasons becomes "Ready"** once those are there. It waited for the whole series, and was then listed as stuck.

## v1.22.1 — 2026-12-27

Fixes only:

- **Adding a widget to the strip at the top of Home works again** (*Edit*, then *Add* in the strip). It stopped the whole page, for everyone. So did choosing *Any JSON API* for a card.
- **No more "guests down" for VMs that were off all along.** Proxmox briefly starts a switched-off VM to back it up, and Rackward took that for the VM starting and stopping.
- **Port 443 of Nginx Proxy Manager is HTTPS**, not "plain HTTP: logins cross the internet unencrypted". It corrects itself a minute or so after the upgrade.
- **Icons you can see.** Portainer, Proxmox Backup Server, Ollama, Backrest and a few more had their light and dark versions swapped.

## v1.22.0 — 2026-12-26

- **Kubernetes and K3s** are a new source: the nodes, every app with its state and image updates, open ports, and Ingress names on Domains with the app behind each. An app stays the same
  device through every update, so new pods don't fill your changes or alerts. It needs a token that can only read; the guide has the commands.
- **Cluster**, a new page for it: which name leads to which app, and which databases and services that app uses. Add it to the sidebar with *Rearrange tabs*.
- **A speed for cables you add by hand**, from 100 Mbps to 100 Gbps, for direct links and switches that don't report one.
  This and the two above were contributed by pretor on GitHub.
- **Wi-Fi by hand.** Put any device on any access point, whatever the brand: *Add → Wi-Fi* on the map, or *Wi-Fi* instead of *Cable* when you add a device. Good for phones, smart plugs
  and mesh nodes that Rackward can't see on Wi-Fi itself. If a source does see the device, the map shows what the source says.
- **Linksys Velop** is a new source: its nodes, which node each device is on with its signal, DHCP leases, firmware updates and the internet connection. It needs the Velop's admin
  password, because Linksys has no read-only login; Rackward only sends a fixed list of reads. It was written without a Velop at hand, so please tell us how it does on yours.
- **Ignore** on Updates and Backups: a VM that needs no backup, or an update you don't want, until something newer comes or always. It isn't counted and doesn't alert, and
  *Ignored* lists it, with *Show again*.
- **No more duplicate apps from Docker hosts.** Rackward looked for services at Docker's internal address, which is the same on every Docker host, so the
  apps of one machine showed up under the others, with checks that failed at random. Those go by themselves a minute or so after the upgrade.
- **An icon for custom media apps.** Choose Discord, Telegram, another built-in icon or your own image in the app's form. Before, it only showed the letters of its name.
- **A service you remove stays removed.** The Services page lists what you removed, with *Bring back*.
- **Image updates follow `latest`.** Apps with a long-term version, like Portainer, no longer get the short-term one suggested.
- **Plex** shows whether it is up to date, and no longer a security hole from 2020 that was fixed long ago.
- A VM's config is listed once when two Proxmox nodes report it.
- The "+… more" line on the Media diagram no longer runs over the edge of its card.

## v1.21.0 — 2026-12-26

- **When will it be full?** Health → *Disk space* says "Full in about 3 weeks" under the bar of every pool, storage and guest disk that is growing. What will be
  full within 30 days comes first, shows under *Needs attention* on Home and on the map, and sends one alert if you have *Also early* on. Point at it to
  see what it rests on. It needs about a week of readings; Proxmox storages have a date right away, because Proxmox remembers a month. Change the 30 days with
  `health.full_within`.
- **Proxmox Backup Server**: the Backups page shows when a datastore will be full, as the server works it out itself.
- New in `/metrics`: `rackward_storage_full_timestamp_seconds`.
- **Custom apps on the Media page.** Add a Discord bot, or any other app that sends requests to Seerr or Tofa, and it shows on the diagram in front of it. It needs no
  login: Media → *Set up apps* → *Add a custom app*, give it a name and choose the container or VM it runs on. It shows as down, and can alert you, when that stops.
- The Media diagram picks a drawing that fits when the window is too narrow for the one you chose.
- **Glances 5** works: set *API version* to 5 on the card. If the version is wrong, the card now says so.
- **Omada 6.4 and BookOrbit 3.13** work again on Home, with nothing to set.
- **NPMplus** works as a source and on Home. It has the same setup as Nginx Proxy Manager, with `https://` in the address. Tell us if something looks wrong on yours.
- **Kea 3**: the guide shows how to connect without the Control Agent, which Kea 3.2 no longer has.
- The UniFi guide has the address for UniFi OS Server.
- A VPN tunnel that is up but passes nothing keeps its *Since* time.

## v1.20.0 — 2026-12-26

- **Showcase shows the real tabs.** Pick any tab, from Home and the map to Media, Services and Backups, and get a picture of it exactly as it looks, with names and
  IP addresses replaced. The same device has the same made-up name on every tab. Desktop, large screen or phone, light or dark, with or without the
  sidebar, or a single rack. You can click around in the preview first; nothing there changes your Rackward.
- App names, makers and models stay, because they don't say whose lab it is. Addresses are left out unless you want made-up ones, and so are film titles.
- Public links show these pictures too. Links you made before keep their old drawings until you press *Take again*.

## v1.19.0 — 2026-12-26

A release about safety and reliability, after a full check of the code.

- **Alerts get through.** A message that can't be delivered is tried again for as long as the problem lasts, also after a restart. Before,
  Rackward gave up after three tries, and an outage of your internet could swallow the alert about it. The Alerts page shows what isn't
  delivered yet and why.
- **One bad answer no longer stops everything.** If a device or an app sends something Rackward can't read, only that source or widget shows an error.
- **Rolling back keeps your data.** `rackward rollback` only puts the old database back when the older version really needs it, and keeps the current one next to it.
- **Pages come back by themselves** after an update, a reverse proxy error or a long sleep, with fresh data. If you were signed out, you see the sign-in.
- **Your passwords and keys stay with their server.** When you change a source's, app's or widget's address to another server, enter its password or key
  again. An address with a username and password inside is refused.
- **Without a login (`auth: none`)** Rackward answers only to IP addresses, local names and the name in `base_url`, so a website can't read your network through your
  browser. Do you open it under another name? Add it to `server.allowed_hosts`.
- **Signing in is harder to guess**, also behind a reverse proxy, where each person now has their own limit. The admin account can only be created from your own network.
- **A flood of syslog messages** can't push out the record of sign-ins and changes, and one sender can't take all connections.
- If the port is taken, Rackward says so and stops at once, before it touches the database.
- Releases are signed: `gh attestation verify` shows that GitHub built them from this code.

## v1.18.0 — 2026-12-25

- **Cards on the map, the way you want them.** *Show all* lists everything that runs on a server. Fold any list away, hide a NAS's drives, or drag a
  card's corner to make it any size. What it grows over moves aside, *Undo* takes it back, and every browser shows the same.
- **Tidier cables on the map.** Devices on one switch that stand in a line now share one bundle, with a branch to each. Line them up with *Select* and it
  bundles by itself. No cable is slanted or runs behind another device any more, and when you put something in its way, it moves aside.
- **Point at a device and its cable lights up**, from the port to the device, while the rest steps back. Point at a bundle to see every port in it.
- **Pictures of what devices are**: cameras, doorbells, door hubs, chimes and access points, and also UPSs, printers, phones, computers, TVs, speakers, light
  switches, smart plugs, thermostats and cars, when their model, maker or name says so. On the map, in the search, on a device's panel and in the racks' list.
- **TrueNAS pools show the sizes TrueNAS shows**: what you can really use, with used and free space, instead of the raw size with parity.
  Space reserved for volumes now counts as used, so a pool that is nearly given away can start to warn.
- **Services says which containers it doesn't check, and why.** A closed list under the table: no published port, UDP only, another container's
  network, nothing answered. A container's own page says it too.
- **Check a port yourself.** If Rackward can't find an app's port, press *Check a port…* on Services or on the device's page. No config file, no restart.
- **Containers on the host's network are found** (`network_mode: host`), at the ports their image declares.
- **Tofa on the Media page.** Rackward finds it on your network; a read-only API key is enough. It shows its libraries, how many are watching and the last scan,
  compares it with Radarr and Sonarr, and there is a Home card. Built from Tofa's documentation: tell us if something looks wrong on your server.
- **Requests made in Tofa are followed** like Seerr's: from approval through Radarr or Sonarr until you can watch them. One that Radarr or Sonarr doesn't have
  says that someone has to add it. Rackward reads the titles, not who asked.
- IP addresses on the map are no longer cut off.
- **Deleting an app or guest no longer looks like an outage.** When you delete a TrueNAS app, or a VM or container on Proxmox, Rackward first makes sure
  that it's really gone and then sends nothing. A deleted TrueNAS app now leaves the inventory by itself. One that crashed or stopped still alerts.
- **Remove a device in UniFi and it leaves Rackward too.** A switch, access point or gateway that you removed there used to stay on the map as "gone"
  forever. Now it goes by itself after about 15 minutes. One that's only off or unplugged stays, and still alerts.
- **Remove any card on Home.** *Edit*, click the card, *Remove card*: also for a card Rackward found. If its app doesn't answer any more, its check and
  history go too. If it still answers, the card moves to *Hidden* and you can put it back.
- New exact models: Beelink Mini S12 Pro, Dell OptiPlex 7050 Micro and TinyPilot Voyager 2a.
- **More models with every port in its place.** The order of the ports is now confirmed on a manual or photo for the Lenovo M700, M900, M910q and P330 Tiny,
  OptiPlex 5050 Micro, Wyse 5070, HP t630 and the back of the t620, Mac mini M1 and M4, Raspberry Pi 3B, Orange Pi 5 Plus, ODROID-H4+, Turing Pi 2,
  ZimaBoard 832, ZimaBlade, CyberPower OR1500LCDRM1U, and APC SMT1500, AP7900B and AP7921B.

## v1.17.0 — 2026-12-23

- **Choose what Rackward tells you about.** *Alerts → Choose notifications* lists everything it can notice, by category, each with a switch that
  saves by itself. Start from *Serious only*, *Recommended*, *Everything* or *Nothing*, search, undo, and pick where each one goes. Every switch
  says how often that happened in the last 30 days. Ready-made rules you didn't edit become switches by themselves; your own rules stay.
- **New notifications**: a port that keeps going up and down, a source Rackward can't read any more, an available update, and a new high or
  critical security hole in something you run. If a message couldn't be sent during an internet outage, you now hear about it afterwards.
- **Routers and switches look like themselves on the map.** You see the real front with its ports, and every cable is plugged into
  the port it really uses. Your devices stay where you put them; *Tidy up* makes room for the wider fronts. *View → Real fronts* turns it off.
- **Your real hardware in the rack.** Pick the exact model and Rackward draws its front and back, with each port, power socket and console where it is.
  Add the network cards and power supplies it has, and plug cables into them. What you already mounted keeps its look until you choose the exact model.
- **About 160 exact models** of common homelab gear: UniFi, MikroTik, TP-Link, Netgear and Cisco, Dell and HPE servers, mini PCs, NAS, Raspberry Pi and
  other small boards, UPSes and PDUs. The release notes list them all. Where a layout wasn't checked against a photo or manual, the page says so.
- **Describe your own gear.** Is your device not in the library? Say which ports it has on the front and back, watch the drawing as you go, and use it
  in racks and on the map.
- **The map says what it doesn't know.** When a source fails twice in a row, its devices turn amber and say since when there is no data, instead of
  showing as up. Devices of unknown status have their own count, and a bond says "1 of 2 down".
- **See what is plugged in where at a glance.** Every device on the map shows the port it is plugged into. Each port name sits on its own cable, never on
  another one.
- **Large networks fit on the map.** More than 8 clients on one switch fold into one card that opens a list with each client's port; a device with a problem
  always stays visible. Dragging keeps up with hundreds of devices. *View → Fold clients* turns folding off.
- **The Media page keeps up.** While you have it open, Rackward reads your media apps every 15 seconds instead of once a minute. If reading stops,
  the page says since when.
- **FileFlows' numbers match FileFlows.** Rackward could show a file as processing long after it was done, on the Media page and on Home. It now
  takes the counts from FileFlows' own page, also without a token.
- **No more cables to ports that don't exist.** UniFi can report a device on a port its switch doesn't have, such as port 8 of a 5-port Flex Mini.
  Rackward now ignores that, and cables it drew that way go without an alert.

### Also new

- **Add a device by its model.** On the map, choose the exact model of a switch, server or NAS that nothing can read, and its ports are there, in their places.
- **Show on the map**: a device's page and the steps of a cable alert open the map at that device.
- A device's page and its panel on the map show its real front, the page also its back and the cards in it. A port with an unmanaged switch behind it names
  the devices there.
- Labels, the port map, power and floor plans name a port of your exact model the way it's printed: "PCIe slot 1: Port 1", "Outlet 3".
- Cables you added by hand go down when a port they are plugged into has no link.
- New alerts and failed checks show on the map at once, without waiting for a scan.
- The map opens with your devices in view on tablets and in small windows, and *Tidy up* uses several rows when one would be too wide.
- The map asks before removing a device or a cable in Rackward's own window, and its legend shows unmanaged switches.
- The bottom of the sidebar has a new order: Collapse, Rearrange tabs, Account, Settings, and Log out last.

### Fixed

- One cable of a bond could show as down when a router also reported the server the bond goes to.
- When you picked another model than the device reports, the reported one's front was still drawn.
- Choosing a model that doesn't exist broke a device's page request.
- Adding a device on the map didn't work without choosing a cable for it.

### Exact models in this release

- **Gateways and routers**: UniFi Dream Machine Pro, SE and Pro Max, Dream Router 7, Cloud Gateway Ultra, Max and Fiber, EdgeRouter X; MikroTik CCR2004-1G-12S+2XS,
  hEX S and RB5009; TP-Link ER605; GL.iNet Flint 2 (GL-MT6000); Protectli FW4B and VP2420; PC Engines APU2; the common four-port 2.5G firewall box.
- **Switches**: UniFi Flex Mini, Flex 2.5G 8 PoE, Lite 8 and 16 PoE, Pro 24 PoE, Pro Max 16 and 24 PoE, Aggregation; MikroTik CRS305, CRS309, CRS310-8G+2S+,
  CRS326-24G-2S+ and CRS328-24P; TP-Link TL-SG108 and TL-SG108E; Netgear GS308 and GS308E; Cisco Catalyst 2960X-24TS-L, 24PS-L and 48TS-L, SG300-28;
  Brocade ICX 6450.
- **Access points**: UniFi U7 Pro and Lite, U6 Lite, Plus, LR and Pro, AC Lite, LR and Pro; TP-Link EAP610, EAP650 and EAP670.
- **Servers**: Dell PowerEdge R620, R630, R640, R710, R720, R720xd, R730, R730xd, R740 and R740xd; HPE DL380 G7, DL380p Gen8, DL380 Gen9, MicroServer Gen8
  and Gen10 Plus.
- **Mini PCs**: Lenovo Tiny (M700, M710q, M720q, M900, M910q, M920q, M70q, M75q Gen 2, M90q, P330); HP EliteDesk 800 G2 to G5 and ProDesk 400 and 600 G4 minis,
  t620 and t630; Dell OptiPlex 3050 to 7070 Micro (not the 7050) and Wyse 5070; Mac mini M1, M2 and M4; Minisforum MS-01, MS-A2, UM690 and UM790 Pro;
  Beelink SER5, SER8, EQ12, EQ14 and ME mini.
- **Small boards**: Raspberry Pi 3B, 3B+, 4B, 5 and Zero 2 W; Orange Pi 5 and 5 Plus; NanoPi R4S, R5S and R6S; ODROID-H3 and H4+; Jetson Orin Nano; Turing Pi 2;
  ZimaBoard 832 and ZimaBlade; Home Assistant Green; PiKVM V3 and V4 Plus; JetKVM; NanoKVM; GL.iNet Comet (GL-RM1).
- **Storage**: UniFi UNAS Pro and UNVR; Synology DS220+, DS224+, DS920+ and DS923+; UGREEN DXP2800 and DXP4800 Plus; Aoostar WTR Pro; Dell MD1200 and MD1220,
  NetApp DS4243 and DS4246 and EMC KTN-STL3 disk shelves.
- **Power**: UniFi UPS 2U and PDU Pro; CyberPower CP1500PFCLCD, CP1500PFCRM2U, OR500LCDRM1U, OR1500LCDRM1U and CPS1215RMS; APC SMT1500, SMT1500RM2U, BX1500M,
  BR1500G, AP7900B and AP7921B; Tripp Lite RS-1215-RA.
- **Rack parts**: 24-port patch, fiber and keystone panels, the DeskPi 10-inch patch panel, 1U and 10-inch shelves and the UCTRONICS Pi rack.

## v1.16.1 — 2026-12-22

- **A map you can read when it all fits.** Zoomed out, each device shows a large name, its state and the one fact that
  matters; the details come back as you zoom in. Cables run in square lanes instead of across other devices, small devices
  stand in columns, what is fine stays quiet and what is down turns red. Your own layout stays as it is until you press
  *Tidy up*. Straight cables are still there, in the new *View* menu with everything else the map can show.
- **Needs attention lists what matters most first**: what is down, disks filling up and hardware, then network, backups and
  sources, then app messages and stuck downloads. The card can leave out *Stalled downloads* or *App messages*, and each text
  is one line, in full when you point at it.
- **Cables in the racks are easy to see again.** They are drawn in full in every mode, and run on the rack's rails, so names
  and status lights stay readable. Only when you select hardware or point at a cable do the others step back.
- **Point at a cable to see its whole route.** A box shows where it starts, each cable with its color and label, each patch
  panel port it goes through, front and back, and where it ends, with the device seen at the far end of a wall jack. The
  whole run lights up. It works on a port with a cable in it too, from the front and the rear, and with a tap on a phone.
- **Drag and drop hardware right away again.** Your devices and the hardware library are back beside the racks when you open
  the page, and an empty slot can be clicked again. *Add hardware* brings you to that list instead of opening a form.
- **Go through what's wrong.** The counts on the map now say what is down or needs a look. Click them to step from one to the
  next, with open alerts shown on the cards.
- **See what goes down with a device.** *Show on the map* in a device's panel marks everything that would be cut off or stop.
- **Follow a VLAN.** Pick one under *View* to see which cables, ports and devices carry it, and cables where only one end does.
- **Undo on the map**, with the button or Ctrl+Z, for moves, *Line up*, *Tidy up* and Wi-Fi group changes.
- **Click a cable** for its ports, speed, VLANs, how Rackward knows about it, and its ends in Racks.
- **Open a device and its way to the router lights up.** The map moves when the panel would cover the device you clicked.
- **The map's search finds more**: MAC addresses, serials, guests' addresses, Wi-Fi devices that aren't shown and devices that
  aren't on the map, with the arrow keys to choose.
- **The browser tab says Rackward on every page.** On Home it showed the page's own title instead.
- Fixed on the map: devices moved with the arrow keys weren't saved, Enter didn't open a device, and the note about a possible
  unmanaged switch covered the router on small screens.

## v1.16.0 — 2026-12-22

- **Racks open in View.** Click any hardware to see its health, power, cables and guests beside the racks. Its cables light
  up, followed through patch panels. With nothing selected, the panel lists each rack's free space and power, and what needs
  a look. Moving and mounting are in *Arrange hardware*, patching in *Cabling*.
- **Shelves and the rear of the rack.** Drop mini PCs, Raspberry Pis or small switches on a shelf, side by side, each with
  its own status, ports and cables. Switch to *Rear* to see patch panel backs and servers' network ports, patch there, and
  mount gear such as a PDU on the rear rails.
- **Undo for the racks**, with the button or Ctrl+Z. It brings back removed hardware, or a whole rack, with its cables and its
  place on the floor plan. The last 20 changes are kept.
- **Layouts per screen.** Save named Home layouts beside the main one (a wall tablet, a phone), each with its own page
  settings, groups, card places and hidden cards. Each browser remembers which one it shows, and `#/home?layout=wall-tablet`
  opens one by address. Make them in *Edit → More → Layouts*. Home as YAML edits one layout at a time.
- **Arrange Home for me** (*Edit → More*, and offered once after a new install's first scan) proposes a layout: rows that
  fill the page, cards with widgets first, extra ports of a recognised app hidden, and widgets that can use a login Rackward
  already has. You see every change before applying. It never renames, recolours or moves a card to another group.
- **Home keeps versions.** Before each YAML apply, Homepage import and layout preset, Rackward saves Home as it was. *Edit →
  More → Versions* lists the last 20, says what restoring each would change, and puts one back, widgets and their keys
  included.
- **Share a layout.** *Edit → More → Share this layout* makes a file you can post anywhere: the page settings, the groups and
  where each app goes, and no addresses, names, keys, links, bookmarks, widgets or notes. *Import a shared layout* shows
  which of its apps you have before anything changes.
- **Six built-in wallpapers** (aurora, dusk, slate, meadow, ember, tide), each with a light and a dark look, and **layout
  presets**: *Compact*, *Comfortable* and *Wall display*, readable from across a room. Both are in *Page settings*.
- **Choose the lines on your cards.** *Page settings* can turn off a card's address, the device it runs on, a guest's line
  ("LXC running on …") and its description, for every card, and each card can choose its own.
- **Find my router** on Get started reads the web page of the gateway this host uses (no login) and, when it can tell what it
  is, offers the matching source's form with the address filled in.
- **Find and color hardware in the racks.** Search by name, model or address, and color by power, ports in use or warranty,
  with the figure on each device.
- **Arranging racks is quicker**: drop something on another item to swap them, move it with the up and down arrow keys,
  duplicate it, and drag with a finger on a phone or tablet (hold for a moment first).
- **Links that open the right thing.** A device's page opens the racks with that device selected, or its mount form when it
  isn't in a rack yet. Power and floor plans open the rack they name.
- **Racks look clearer**: the inside of a rack is dark in both themes, so names on shelves and mini PCs can be read. Every
  port of a 48-port patch panel is drawn. On phones and tablets each rack gets the width it needs.
- **Removing hardware or a rack says what goes with it**: how many cables, and which items don't go back to the list.
- **Patch into a port that is already in use.** Clicking a patch panel port and then a switch port with a discovered link
  opens the route with both filled in. Before, it was refused. Panel ports whose back is already wired can be used too.
- **Rack fronts tell the truth about status.** A UPS says *ON LINE* only when it reports mains power, and *ON BATT* on
  battery. A device with a health warning has an amber light. Fronts show the model the device reports, not the drawing's,
  and a UPS or PDU from the device list is mounted as one.
- **Home as YAML applies even when a card has gone.** If a scan no longer finds a service or source that your document
  lists, that card is skipped and shown as a warning with its line, and everything else is applied. Before, the whole
  document was refused.
- **Clock, note and other widget-only cards in Home as YAML.** Renaming or moving one no longer fails on Apply, and
  leaving one out of the document removes it, like a link (listed as a removal before you apply).
- **Hide IPs is saved with the page.** Turning off addresses in *Page settings* hides them in every browser. The
  *Hide IPs* button still works, for this browser only, until you click it again. A browser where you had already
  hidden them keeps them hidden.
- **The "same height" setting says what it does.** It is now *All rows in a group match its tallest card*, with a note
  that cards in one row already line up and that it can leave empty space. Pages look the same as before.
- **Picking the same file again works.** Opening the same YAML file twice, or choosing the same background, icon or
  floor plan image again, now reads it again instead of doing nothing.

## v1.15.0 — 2026-12-21

- **A cleaner Media diagram.** Each kind of title (movies, TV, music, books) is now one cable that runs through the apps it uses, instead
  of a line from every app to every other. Lights still run along the cables, and the titles being searched for, downloaded or waiting
  are listed beside the app that has them; click one to see its route. Point at a card to see what each app does. Prefer another
  look? The switch above the diagram also offers *Tracks* (one straight line per kind, shared apps as tall cards) and *Every line*
  (the full map, with a light running each route); your browser remembers the pick.
- **See what needs looking at, right on Home.** A full disk, a failing container, a certificate about to expire, or what Radarr
  itself complains about now shows on that app's card, and the top of Home counts everything that needs attention. It works without
  setting up any alerts.
- **More live figures on the cards.** Cards show what Rackward already knows: disk space, the last backup, the version or a waiting
  update, and for routers, NAS and Proxmox their guests, ports, Wi-Fi clients and storage. *Page settings* can switch these off.
- **Cards that need no app.** *Edit → Add → A card* makes one for the weather (with a forecast, and search by place name), a calendar, a
  clock, a note, a news feed, a camera, a web page, your network at a glance, or everything that needs attention.
- **OpenWrt is recognised when you add its address.** If an address already has a card, you can open that card or move it to the group
  you picked, and the message is readable again.
- **Home fixes.** The calendar's buttons and a feed's links work without opening the app behind the card, lists on cards use the whole
  width, long names take a second line, and on phones each card has the full width.
- **Books on the Media page.** Add Audiobookshelf under *Set up apps*, and Rackward shows your audiobooks and podcasts, how many
  hours they are, how many people are listening, its scans, and books that have lost their files. Add Chaptarr, which finds and
  downloads books, and each one is followed from download to folder, along a cable of its own in the diagram, with the reason when
  one waits. *Library & storage* counts them and finds them on your NAS. The Audiobookshelf widget on Home can use the same key.
  We have only tried Chaptarr on a new, empty install: please tell us if a number is wrong on yours.

## v1.14.0 — 2026-12-20

- **Music on the Media page.** Add Lidarr and Navidrome under *Set up apps*; Rackward finds them on your network. Albums
  are followed from download to folder, along lines of their own in the diagram, with Lidarr's reason when one waits. Navidrome shows its songs, its scans
  and how many are playing, and *Library & storage* counts your artists and tracks and finds the music on your NAS. Plex, Emby
  and Jellyfin music libraries are shown too. The Home widgets can use the same logins.
  We have only tried it on new, empty installs: please tell us if a number is wrong on yours.
- **Searches go both ways in the media diagram.** The line to Prowlarr has an arrow at each end: the app asks, the results come back,
  and the app picks what to download. Lines also show only what is really connected: an app without a library folder, a download client
  or indexers says so or has no line.
- **The folders a media app needs.** Each app on the Media page, and its form under *Set up apps*, now says which folders it
  has to reach and whether its Proxmox container has them. If one is missing, Rackward shows the commands, filled in from a container
  that has it. For VMs and other machines it shows the general steps.
- **How to fix it, on every alert.** Open an alert, or press its new *How to fix* button, and Rackward shows what to do: for a full
  container, the exact commands to clear it or make its disk bigger; for a stopped VM, the command to start it; for a stuck
  download, what Sonarr or Radarr's message means. It looks at the latest reading, so it also says when something is
  fine again. Rackward shows commands and never runs them. The Health page has these steps for pools, disks, backups,
  certificates and everything else it watches too.
- **Disk space at a glance.** Health has a *Disk space* view with every container, VM, pool and storage, the fullest first, and
  says how to make room from 70% on, before the warning at 85%. Services shows how full the disk behind each service is.
- **Hide the IP addresses on Home.** *Hide IPs*, at the top right of Home, takes the address off every card, for a screenshot
  or a screen others can see. The browser remembers it; press *Show IPs* to bring them back.

## v1.13.0 — 2026-12-20

- **Bazarr on the Media page.** Add it under *Set up apps* with its API key; Rackward finds it on your network. The page
  shows how many movies and episodes miss subtitles, and says when a subtitle provider refuses your login, has reached
  its limit, or none of them works. Its Home widget can use the same key.
- **UniFi NAS (UNAS).** Add it on the Sources page with a local account on the NAS. Rackward shows its storage pools and
  RAID state, every disk and SSD cache, its ports and its updates, with the usual alerts. The Media page finds your movies, TV and
  downloads on its shared drives and shows their sizes. We have no UniFi NAS to test on: please tell us what it shows on yours.

## v1.12.0 — 2026-12-20

- **SABnzbd on the Media page.** Usenet users no longer see "not set up" where qBittorrent would be. Add SABnzbd under
  *Set up apps* with its API key, alone or next to qBittorrent: requests are followed through downloading and
  unpacking, and a paused queue, a failed download or a news server that refuses the login is shown with its reason.
  Rackward also finds it on your network, and its Home widget can use the same key.
- **New apps are found within minutes.** Rackward scanned a new container once, usually before its app was installed, and
  not again for a day. It now scans new ones every 5 minutes on their first day, and *look again* on the Media page
  scans everything right away. Port 7777 (SABnzbd from the Proxmox community script) is scanned too.
- **Know when a container or VM runs out of disk space.** Rackward now watches how full each Proxmox container and VM is
  from the inside, with the same limits and alerts as your storages (85% and 95%). VMs need the QEMU guest agent; one
  without it says so. *How to fix this* on the Health page shows what to clear, whether the storage has room, and the
  exact command to make the disk bigger, plus the steps inside a VM. Rackward never runs them itself.
- **The Media diagram shows only the apps you have.** Apps that aren't set up no longer appear as faint cards with lines
  through them. The diagram is laid out for your setup: without a download client, for example, Radarr and Sonarr lead
  straight to their folders. With one, it now shows them grabbing the finished file from Downloads and putting it in
  their own folder.
- **Back goes back.** The browser's back button (or your mouse's) now returns to the tab, row or panel you had open
  before, on every page. From *Library & storage* it used to skip the Media page altogether.

## v1.11.0 — 2026-12-20

- **Emby and Jellyfin on the Media page.** Add either one (or both, next to Plex) under *Set up apps* with an API key.
  Requests are followed until your server can play them, the diagram shows how many are streaming, and *Library &
  storage* compares what Radarr and Sonarr downloaded with what your server lists. Rackward finds both on your network
  by itself, and their Home widgets can use the same key.
- **See when your media server is scanning.** The Media page shows that Plex, Emby or Jellyfin is scanning its libraries
  (with the percentage for Emby and Jellyfin) and when the last scan ended. The comparison says so too, so a half-scanned
  library no longer looks like missing files.
- **No more false "stuck" without Plex.** On a stack without Plex, every finished request stayed at "Being added to Plex"
  and counted as stuck after an hour. With no media server set up, Rackward now goes by what Seerr says.

## v1.10.0 — 2026-12-20

- **The Media page shows the route and tells you what to do.** Requests are now drawn as a diagram: Seerr, Radarr and
  Sonarr, Prowlarr, qBittorrent, your folders, FileFlows and Plex, each with its icon from Home. A line pulses while
  the apps at both its ends answer, and a dot runs on it for each request moving there; *Pause motion* stops both.
  Below it, requests are grouped by what they're waiting for, the ones that need you first. Each group says what to do
  and links to the right page in the app. Open a request to see what happened to it, what comes next and where its
  files are, and to see its route on the diagram. On a phone the diagram becomes a short list of steps.
- **See why a download isn't imported.** The Media page shows the reason Sonarr or Radarr gives, such as "Not an
  upgrade for existing episode file". Downloads they found by themselves are followed too, not only Seerr requests.
- **FileFlows' queue without a subscription.** Newer FileFlows versions showed only that they were up. Turn on the
  Fenrus Dashboard Endpoint in FileFlows and enter its token in Rackward: the Media page and the Home widget then show
  how many files wait, are being processed and failed, and the space saved.
- **Clearer library figures.** Library & storage shows files, snapshots and free space as a bar, and the folder cards
  no longer count a title twice when both Plex and Radarr or Sonarr list it.
- **Front panels look like the hardware.** A device's panel is now drawn in its real colour (silver UniFi, black
  EdgeSwitch, white MikroTik, graphite TP-Link…), as a rack unit with ears or as a small desktop box, with a screen
  where the front has one. The rack view does the same. Layout files can set it with `look:`.
- **More real fronts.** Over 440 models that had no photo now follow a product picture, a data sheet or an identical
  chassis, including Ubiquiti, MikroTik, TP-Link, Fortinet, Juniper, Meraki and Zyxel gear, and Extreme's purple 4220,
  5320, 5420, 5520 and 5720. A front panel can now leave a gap between port groups (`g8`).
- **Port lights blink.** A port with a live link lights its link light and flickers its activity light, and a port
  that draws PoE blinks an orange PoE light. This works on the device page, the rack view and the map's port panel.
  With reduced motion set, the lights stay on and don't blink.
- **The demo has a media stack,** and no longer contacts any address when it looks for media apps.

## v1.9.0 — 2026-12-14

- **Arrange Home freely: group widths and sections.** In edit mode each group takes a width of its row (¼, ⅓, ½, ⅔,
  ¾ or all of it): drag its right edge or pick it in the group's settings. Groups flow left to right and wrap, so
  you can put four stacked groups side by side, or one wide group next to a narrow one. A group can also sit inside
  another, which becomes a section with its own heading (say *Services* over *Media*, *Apps* and *Network*). Drag a
  group in or out, or choose where it sits. Homepage imports keep their nested groups as sections, and exports write
  them back nested.
- **Edit Home as YAML.** *Edit → More → Edit as YAML* shows all of Home in one file: page settings, groups and
  sections, widths, cards, widgets, bookmarks and the info strip. It's checked as you type, with problems shown by
  line and a list of exactly what *Apply* will change. Nothing changes until you apply it. Keys and passwords never
  appear in the file, and you can download it and load it back.

- **Set up a switch's front panel by dragging.** *Edit layout* on a device page now shows the panel itself. Drag
  groups to reorder them, start a group on a new line or leave space before it, and drag the device's ports to the
  positions where they really are. On a phone, tap a port and then its position. Click a position to give it a name
  (*Uplink*, *NAS*). Start from the device's own ports or an empty panel, and add common groups (management, 24 or 48
  RJ45, SFP+) in one click. Give each group the switch's own port names, such as `1/1/{n}` on a Brocade ICX or
  `Gi1/0/{n}` on a Cisco, picked from a list of common ones. Ports are then listed as the switch names them, and a
  discovered switch's ports go to the right place by themselves. A device added by hand gets a button that adds the
  ports the layout needs, and greyed-out positions are explained. A new *console* group type draws console and USB
  sockets without taking a network port, so the ports beside them keep their numbers.
- **Start a panel from a real switch's layout.** *Edit layout → Start from* now lists built-in layouts and the
  layouts you've saved on other devices. Pick one to copy its groups, port names and console sockets, so a panel
  you've set up once is a click away for the next switch. Built in now: the Brocade ICX 6450-48P (console and
  management stacked, a 2×2 SFP+ block, 48 PoE+ ports in blocks of 12). An ICX 6450-48P that Rackward discovers
  gets that panel by itself. Ports named `GigabitEthernet1/1/1` match the layout's `1/1/1`.
- **Switches without a built-in layout look much closer to the real thing.** 734 models now have a panel drawn from
  their own product photo: which ports are on the left, how they're grouped, where the SFP, SFP+ and QSFP cages and
  the console and management sockets sit. Other 24- and 48-port switches are drawn in blocks of 12, as most have
  them, instead of one long row. The management port gets a group of its own at the right end instead of being drawn
  as port 1. In the editor, *Block* is now *Ports per block*, 12 is filled in for 24- and 48-port groups, and
  there's a new *even on top* order for TP-Link-style numbering. These panels are marked *approximate*; if one is
  off, *Edit layout* fixes it.
- **Ports are listed by their place on the panel.** When a panel's groups each number from 1 (*Management 1–2*,
  *SFP+ 1–4*, *1gb 1–48*), every port list, cable picker, rack cable and port map now shows the port with its
  switch name, its group and number, or the name you gave it, as in `Port7 (1gb 1)`. Before, they showed only the
  device's own name for the port, numbered across the whole panel.

## v1.8.0 — 2026-12-14

- **Logs → Where logs come from warns about host names.** When Rackward is opened by a name instead of an IP address,
  the setup instructions now say that syslog goes straight to the server on its syslog port, never through a reverse
  proxy or tunnel, so the server's own IP may be needed instead.
- **Linux log setup says it needs root.** The copy-paste commands for sending a Linux machine's logs now use `sudo`
  and say plainly that a regular user can't set it up. They also end with a test line that shows on the Logs page
  within seconds.
- **An alert for failed logins.** When one address fails to log in 5 times within 10 minutes (SSH, a console, a web
  sign-in, on any machine whose logs Rackward gets), Rackward raises *failed logins*: one message per address per
  hour at most, naming the machines and the user names tried. Turn it on under Alerts → *Someone keeps failing to
  log in*.
- **Under the hood: less duplicated code.** Repeated helpers in the collectors and the change tracker now share one
  copy, and code nothing used is gone. Nothing you see changes.

## v1.7.0 — 2026-12-13

- **Links on Home get their app's icon and widgets.** A card added with *Add a link* (say, Home Assistant) is now
  recognised like a found app: Rackward reads its page (only for addresses on your own network, never the internet),
  or failing that goes by its name or host name. It shows the app's icon and suggests the app's widget, and every
  link's settings have a Widgets section. Removing a link removes its widgets and uploaded icons too.
- **Add a link from just an address.** Paste an IP and port (say `10.0.0.20:8123`), a name or a full address, and
  Rackward opens it to see what app it is, then fills in the name, group and icon. What you type yourself is kept. The
  form now explains how this works, and a link's settings take a bare address too. If the address already has a card,
  it says so and offers to open that card instead of making a second one.
- **39 more apps recognised**, each with its icon and widget suggestion: among them Arcane, Dockhand, What's up
  Docker, Watchtower, Argo CD, FRITZ!Box, NetBird, Pangolin, NetAlertX, Channels DVR, Dispatcharr, Unmanic, BookLore,
  Medusa, pyLoad, qui, slskd, Ghostfolio, mailcow, Spoolman and RomM.
- **Rackward says what a widget needs.** When it recognises an app, *Add a link* and the card's Widgets section say
  whether its widget needs an API key, token or password (or only when the app's login is on), and which.
- **Set a card up as a source in one click.** When a card is an app Rackward can also read as a source or a media
  app (Pi-hole, Proxmox, Nginx Proxy Manager, Sonarr, Plex and more), its settings offer *Set it up as a source*. The
  form opens with the address filled in, and you only add the read-only login or key. If a source already reads that
  address, the card says which.
- **New source: FRITZ!Box.** Rackward reads a FRITZ!Box over TR-064: every device it knows (name, address, Wi-Fi or
  cable) for the map, DHCP leases, firmware updates on the Updates page, and whether the internet connection is up
  (with an alert when it drops). It uses a FRITZ!Box user with no rights ticked at all, so it can't change anything.
  Port forwards and Wi-Fi settings aren't read, because the box shows those only to users who could also change
  them. Written from FRITZ!'s documentation; not yet tried on a real box, so reports are welcome.

## v1.6.2 — 2026-12-12

- **Security fixes.** Rackward is now built with Go 1.27.5, which fixes five problems in Go's standard library that
  Rackward's code reaches. Specially crafted JSON, file uploads (note attachments) or web requests could make it use
  too much memory or CPU. A sixth fix, in how international domain names are handled, comes with `golang.org/x/net`
  v0.64.0. None of them let anyone run code or read data. The risk was someone on your network slowing Rackward
  down or stopping it. Nothing else changes, and nothing in the database changes.
- **For contributors:** a code of conduct and a checklist for pull requests.

## v1.6.1 — 2026-12-10

- **Nothing you set up is lost by clicking away.** Changes now save by themselves across the whole app, not only on
  Home.
  - **On Home**, a new widget, link or bookmark adds itself once it's complete: a widget once it can be read, a link
    or bookmark once it has a name and an address. Closing the drawer is enough; no *Add* or *Done* needed. A new
    group or tab name you typed is kept too.
  - **Elsewhere, editing something saves as you go:**
    - service checks, faceplate layouts and devices added by hand;
    - assets and their settings;
    - floors, rooms and labels;
    - racks and mounted hardware;
    - Power's price and outlets, and Media's library settings;
    - where a device's credentials are kept, and alert rules.
  - **Notes save when you leave them**, so each edit is one version instead of one per pause. Rack cables and wall
    jacks also save when you leave them, never while a port name is half typed.
  - **A form you leave unfinished remembers what you typed** in this browser, and puts it back next time with a way
    to start over. Passwords and keys are never kept this way.
  - *Cancel* is now *Discard*: the way to close without keeping it.

  Sign-in, passwords, API tokens and the forms that take an app's credentials still save with their button, on
  purpose. Decision 0075.

## v1.6.0 — 2026-12-10

- **Home is now a start page you build yourself.** It still finds every web app by itself. Each card now also shows:
  - the app's icon, its response time and uptime;
  - its full address;
  - the VM or container it runs in.

  Arrange cards in groups, side by side or stacked, put groups on tabs, and add bookmarks and Favorites. An info strip
  across the top holds a greeting, the date and time, a web search, this host's CPU, memory and disks, and the weather.
  Typing anywhere searches. Decisions 0065, 0072.
- **Live numbers from 169 apps.** Widgets ported from Homepage put an app's own numbers on its card: Pi-hole's blocked
  queries, Sonarr's queue, Plex's streams, Proxmox's guests, qBittorrent's speeds, and many more.
  - Add one in the browser. Rackward suggests the right widget for the app it found, and can reuse the address and key
    of a source or media app you already set up. *Test* shows every value before you save.
  - Every widget only reads, and keys are stored encrypted.
  - Widgets that call a public internet service (weather, stocks…) stay off until you allow them in Settings.

  The full list is in `docs/widgets.md`.
- **Arrange Home by dragging, and see every change as you make it.** In edit mode:
  - Drag cards, groups, bookmarks and info items anywhere, including into Favorites or Hidden. It works with a mouse,
    a finger (hold for a moment), or the arrow keys. The page scrolls by itself near the edges, and every move has
    *Undo*.
  - Drag a card's corner to make it 2–4 columns wide, and pick small, normal or large cards for the page.
  - Every setting, from a card's name to the background's blur, shows on the page while you change it and saves by
    itself. There are no Save buttons any more.

  Decision 0073.
- **Your own background behind the whole app.** The image you pick for Home now sits behind the sidebar and every page,
  or on Home only, if you prefer. The sidebar lets it show through: the new *Sidebar* slider sets how much. Text
  over the image stays readable in both themes. This also fixes the image covering the sidebar at full opacity.
  Decision 0074.
- **Colour your cards.** Give every card a colour and opacity in Page settings, so the background shows through, or give
  one card its own colour as a tint, a gradient or solid. With a solid colour, the text turns black or white to stay
  readable.
- **Coming from Homepage?** Import your `settings.yaml`, `services.yaml`, `bookmarks.yaml` and `widgets.yaml`. You see the
  plan before anything changes, and can export back to the same four files. The `homepage.*` labels on Docker containers
  are offered as suggestions on their cards.
- **Ask your AI assistant about your lab.** A read-only MCP server at `/mcp`, for an API token with the new *MCP* scope.
  It answers questions such as what changed this week, why a service is down, what a device takes down with it, where
  something is plugged in, and what's exposed or outdated. The answers come from the same data the pages show, and it
  can't change anything. For clients that only speak stdio, there is `rackward mcp`. Decision 0071.
- **The device inventory as CSV or Markdown.** The map's export button, and `/api/devices.csv` or `.md` with a token, give
  one row per device: model, serial, addresses, rack and U, floor, the switch port it's plugged into, and its host.
  Decision 0070.
- **Service checks can be turned off.** `services.checks: false` stops every probe and check Rackward makes on its own.
  The pages, `check-config` and `rackward checks` say so. Decision 0070.
- **Juniper EX2200-C switches over SNMP.** A switch that names itself by MAC address is no longer mistaken for a name.
  This comes with recordings of two real switches, contributed in pull request #6.

An update changes the database (schema 47). As always, the installer copies it first, and `rackward rollback` puts
the previous version back.

## v1.5.3 — 2026-12-07

- **Rackward fits big screens.** On a 1440p screen pages use more of the width. On a 4K screen everything is drawn larger
  (to look about as it does on a 1440p screen; with display scaling, less), instead of small text in a narrow column. The map,
  racks and floor plans scale with it. Phones and 1080p look exactly as before. To choose a size yourself, use
  Settings → Appearance → UI size (kept in that browser). Decision 0064.
- **The demo looks like a real homelab.** `rackward serve --demo` now runs a lab the size Rackward is built for: four
  UniFi switches and three Wi-Fi 6/7 access points, a 10G aggregation switch with a bonded rack server and NAS, 23
  guests running a typical self-hosted stack (media server and its apps, photos, monitoring, Home Assistant, a router
  VM), a 12-disk NAS, cameras and 25 clients. The same problems still happen every 15 minutes. Decision 0063.
- **Shift-click and Ctrl-click keep Wi-Fi groups whole too.** Picking devices on the map with Shift-click, Ctrl/Cmd-click
  or a Shift-drag box, without Select mode, now follows the same rule as Select mode: one device of a Wi-Fi group picks
  the whole group, dropping one drops them all, and picking exactly one group opens its editor. Shift-click now adds a
  device to the picks as Ctrl-click does, and the first device picked that way stays picked.

## v1.5.2 — 2026-12-07

- **Updates no longer sign you out.** Logins are kept in the database, so a restart or an update leaves you signed in
  until the login expires (`server.session_ttl`, 7 days), you log out, or the password changes. Only a hash of each
  login is stored, so a copy or backup of the database can't be used to sign in. A new password in the config, or
  `rackward reset-login`, still ends every login.
- **An open page moves to the new version by itself.** After an update, a tab left open used to keep the old version until
  it was reloaded by hand. It now notices the new version when it reconnects and reloads. If something you typed isn't
  saved yet, it asks first with a *Reload* bar instead. A tab opened before this release still needs one manual refresh.
  Decision 0061.
- **One way to arrange Wi-Fi devices on the map.** Line up and Wi-Fi groups now work as one. Pick exactly one access
  point's Wi-Fi devices, from *Arrange Wi-Fi devices* on its panel or by hand, and *Line up* makes them its Wi-Fi group;
  the *Save as … layout* checkbox is gone, and *Remove Wi-Fi group* is in the bar. A Wi-Fi device's panel says how it's
  placed, and one placed by hand has *Put back under …* to follow its access point again.
- **Select leaves Wi-Fi groups alone.** Select is for the map's main devices: picking one device of a Wi-Fi group picks
  the whole group (and un-picking one un-picks it), Line up skips group devices, and they can't be dragged out of their
  group. A group changes only in its editor (*Edit Wi-Fi group*, or that group picked on its own), and one device is taken
  out with *Take out of …'s Wi-Fi group* on its panel. Devices an earlier Line up had quietly pulled out of a group are
  listed as taken out, with *Add back*.
- **Put a Wi-Fi group where you want it.** While arranging, *Above · Below · Left · Right* in the bar puts the group on
  that side of its access point, and it stays on that side as you change rows or columns. Or drag the group's frame by
  its edge or its name to put it anywhere. Dragging the access point no longer closes the bar, and a click anywhere
  else on the map finishes arranging, as *Done* does.
- **Escape leaves Select mode on the map** again after a device had been clicked; it used to pick that device instead.
  Decision 0062.

## v1.5.1 — 2026-12-06

- **VMware ESXi under Servers.** Sources → *Servers and virtual machines* now has **VMware ESXi**, with a form that has only
  what ESXi uses (v3, SHA and AES already set) and the whole setup guide in the app: turning the agent on, the user from
  hashed passwords, the firewall, checking it answers, proving it can't change anything, and what to expect. It is read
  over SNMP as before and listed as VMware ESXi. Decision 0060.

## v1.5.0 — 2026-12-06

- **Wi-Fi groups.** An access point can keep the layout of its Wi-Fi devices: *Arrange Wi-Fi devices* on its panel sets them
  out with Line up and *Save as …'s Wi-Fi group layout* keeps that grid for the access point. Devices that join or roam in
  fill it by name, one that leaves closes the gap, and the group moves with its access point and keeps its grid on
  *Re-arrange*. A device dragged out of it stays out until added back. Decision 0059 (contributed).
- **Juniper EX switches.** Two EX switches are no longer merged into one device on the MAC every Junos switch reports on its
  internal `bme0` interface; more generally, two devices that each report their own LLDP chassis MAC stay two devices even if
  they share another MAC or management address (a shared serial still merges them), and a store that already merged them splits
  them again (decision 0058). Logical interfaces such as `ge-0/1/0.0` map to their physical port, or `ae0.0` to `ae0`, for any
  vendor (IF-MIB `ifStackTable`), so a cable no longer shows twice and MAC tables, VLANs and LAG members land on the real port.
  (contributed)

## v1.4.0 — 2026-12-05

- **API tokens.** Settings → *API tokens* makes read-only keys for dashboards and automations. A token is shown once, kept only
  as a SHA-256, can expire, is revocable, and records when and from where it was last used. It can only `GET`, only the pages on
  its scope's list (*Read*, *Metrics*), and never notes, config backups, logs, accounts or actions; a token in the address is
  refused. Tokens need a login (`server.auth: password` or `proxy`). Decision 0055, `docs/integrations.md`.
- **`/api/summary` and a gethomepage widget.** The lab in a dozen counts (devices and services up and down, alerts open, updates,
  exposures, backups, certificates, UPSes on battery, sources that failed) for a dashboard. Settings shows a ready widget.
- **`/metrics` for Prometheus**, written by hand in the text format (no new dependency): one series per device, service, cable,
  UPS, disk, certificate and source, current state only, and no sample where something isn't known. A `metrics` token reads it
  (or set `metrics.public: true` for a Prometheus that can't send a header; `check-config` warns). Includes a Grafana dashboard
  in `docs/` and a Home Assistant `rest:` configuration shown in Settings. Decision 0056.
- **Linked notes.** `[[Note title]]`, `[[device:…|label]]` and `[[service:…|label]]` link notes to each other and to what they're
  about; typing `[[` opens a picker. Each note lists what it is *Linked from*, a device's page lists the notes that mention it,
  a note that isn't written yet is shown as such (click to write it), and a removed device says so. Notes outlive devices.
- **Notes that stay current.** A note can ask to be read again every 3, 6 or 12 months: a *Due* filter, a badge, a count on
  Home, and *Mark reviewed*. A device's note shows what changed on the device since it was last edited or reviewed (config,
  updates, cables, addresses, guests), with a link to its changes. New notes can start from a runbook, incident, decision or
  service template.
- **Export every note as Markdown.** Notes → *Export*: a zip of plain files, one per note, attachments beside them, links turned
  into links between the files. The recovery plan writes note links as plain names. Decision 0057.
- A device ID inside a note's link no longer trips the "looks like a password" warning.
- Database schema 41 (two migrations: tokens, note links and review dates). The copy `install.sh` makes before migrating still
  applies.

## v1.3.2 — 2026-12-04

- **VMware ESXi over SNMP** (from a contribution by robkleinpeter): add an ESXi host as an SNMP source and Rackward reads
  the host's hardware, its VMs as guests with their network cards' MACs and port groups, and its datastores as storage
  health. ESXi 6.7 U3 and 8.0 U3 were recorded; setup guide §9b and the in-app SNMP guide have the `esxcli` steps.
  Read-only: the ESXi agent has no SET support at all.
- **Scan now confirms a move.** A device that moved (to another access point, or off a switch port) used to show in both
  places until the next scheduled scan, because a cable only goes down after it's missing for `gone_after_cycles` cycles
  (default 2). *Scan now* now runs that many cycles in a row, so one click shows the move. The button stays on
  *Scanning…* until they're done. Decision 0052.
- **Wi-Fi roaming is recorded.** A device that moves to another access point is a `wifi_roamed` change (which AP to which, and
  the signal) in the changes list and the log. It sends no message unless you make an alert rule for it (Alerts → *Add a custom
  rule*), since phones roam all day. The demo shows one: `phone-01` walks to the other access point and back. Decision 0053.
- **Map: a *Select* button** in the toolbar. Switch it on, then drag a box on the map or click devices (tap on a phone) to pick
  several; drag one and they all move, and all are saved. Right-drag or Space-drag pans, **Esc** drops the picks (again: leaves
  Select mode). Shift-drag a box or Ctrl/Cmd-click does the same without the button.
- **Map: Wi-Fi devices go with their access point.** In Select mode, dragging an access point carries the Wi-Fi devices on it, and
  they settle in a neat block under it when you let go. A Wi-Fi device you placed by hand is organised under its new access point
  when it moves to another one, instead of staying behind. Decision 0054.
- **Map: line up the picked devices in a grid.** Choose *Rows* or *Columns* and how many, and the other direction grows as
  far as it needs (3 rows: as many columns as it takes; 3 columns: as many rows). Two sliders set the space across and the
  space down, 0 to 200 px, and the devices follow as you move them. *Undo* puts them back. Your choice is remembered.
- **Map: the devices on an access point stand in a column under it** (a second one past 8), and a device added later goes
  at the bottom of it. Names sort naturally in a fresh layout (`c2` before `c10`).

## v1.3.1 — 2026-12-03

- **A device on a VM's or container's address is no longer folded into it.** When the router or controller saw the
  address on a different MAC than the one Rackward knows for it (a second device on the same IP, or a stale entry),
  the two became one device: the VM picked up the other MAC and no IP conflict was reported. Now they stay two
  devices and the address is reported as an IP conflict (IPAM, the changes list, and any alert rule for it).
- MAC addresses written without leading zeros (`2:c4:b5:0:1a:71`, as BSD and macOS `arp` print them) are recognised.
- **About has a *Join the chat* card** with a link to the project's Telegram chat, and the README says what to write
  there: what you'd like Rackward to do, what gear you run, and your version.
- Every release's database is now upgraded in the tests to the current version, checking that nothing is lost.

## v1.3.0 — 2026-12-01

**Upgrading:** the database is copied, then upgraded (`rackward rollback` goes back). VMs and containers already
deleted in Proxmox are removed from Rackward in the first scans after the upgrade, with their services and check
history.

**If you run a Docker socket proxy for Rackward and limited it with `ufw`, as the old guide said: it is open to your
whole network.** Docker's published ports bypass `ufw`. Add the `DOCKER-USER` rule from the new guide (*Sources →
Docker host*, or the setup guide §8).

- Adding a source, **Rackward checks the certificate and sets "Don't verify the TLS certificate" for you**: ticked for
  a self-signed one, left off for a trusted one. A trusted certificate with the wrong name or past its date stays
  verified, with what to fix. Your own tick is never changed.
- **Every source's setup guide was gone through**: the port Rackward needs, missing steps, and what the usual errors
  mean. The Docker, UniFi and NUT steps are corrected.
- The Proxmox guide now says how to get **every VM and container showing up fully**: the QEMU guest agent per
  operating system, how to check it, and the rest.
- **A source's Test says more**: it lists its warnings, such as a missing permission (it only counted them), and
  counts routes, DNS records, leases, backups and power readings, so a working source no longer says "nothing
  reported".
- **A new sidebar**: Home, Map, Racks, Services, Backups, Power, Updates, Alerts, Logs, Media and Sources, with
  Account always at the very bottom. Health is under *Settings*. A sidebar you arranged keeps its tabs.
- Fixed: **a VM or container deleted in Proxmox stayed in the app**, sometimes with its services shown as down. It's
  now removed after two scans, with its services, their check history and the containers inside it. Events, notes and
  asset records stay. If an old guest's services moved to a new guest that got the same ID, remove them once under
  *Services*.
- Fixed: **a backup status file with an `http://` or `https://` address couldn't be added**, in the app or in
  `config.yaml` ("duplicate collector name").
- Fixed: a container running in a VM or LXC could be listed without that host.

## v1.2.1 — 2026-11-30

**Upgrading:** no database change. In a Proxmox container, if the installer command says `curl: command not found`, run
`apt-get update && apt-get install -y curl` first.

- **How to update**, step by step, for the installer, the Proxmox script and a source build: in the app (About and
  the update banner), in the README and at the end of each release's notes.
- Fixed: `rackward rollback` on an installed host stopped with "no such file": it looked for `config.yaml` in the
  current folder. It now finds the installed one.

## v1.2.0 — 2026-11-30

**Upgrading:** the database is copied, then upgraded (`rackward rollback` goes back). The app will ask whether to tell
you about new releases. If you had the release check on already, new releases now also go to your alert targets
(switch it off on the About page). Media libraries are read every 15 minutes; change or switch that off on the Media
page. NAS storage appears after the first scan.

- **Hear about updates.** Rackward now asks once whether to tell you about new releases. Say yes and a banner on
  every page names the new version with the command to install it, and a message goes to your alert targets (turn
  that off on the About page). Nothing contacts GitHub unless you say yes.
- **Media → Library & storage.** How many movies and series Radarr and Sonarr hold and how much room they take,
  side by side with what Plex has; lists of what differs (downloaded but not in Plex, episode counts, and more);
  and every qBittorrent torrent counted by state.
- **NAS storage on the Media page** fills in by itself from a TrueNAS, Unraid or Synology source: where your movies,
  series and downloads are and what they take. Change it any time.
- The Media page's app cards show each library's size and the downloads on the NAS, and no longer list free disk
  space (a disk under 5% free is reported as an issue instead).
- Unraid and Synology storage has only been tested against made-up data: please report what it shows on yours.

## v1.1.0 — 2026-11-29

**Upgrading:** the database is copied, then upgraded (`rackward rollback` goes back). The sidebar is shorter: every
page is under **Settings**. Existing accounts have no recovery code yet: make one on the Account page.

- **Wi-Fi connections on the map.** A device on Wi-Fi, such as a wireless camera, is joined to its access point by a
  dotted arc colored by signal, with the band on it. Its panel and page show the access point, channel and signal,
  and an access point lists everything on it. They aren't cables: roaming raises no alerts. UniFi reports them. The
  map's **Wi-Fi button** also shows every phone, laptop and other device on your access points.
- Fixed: UniFi Wi-Fi cameras were given an Ethernet port they don't have.
- **A shorter sidebar.** It shows the daily pages; the new **Settings** page lists every page with an *In sidebar*
  tick to keep it on the main menu. The theme switch moved there. The choice is the same in every browser.
- **Put the sidebar's tabs in your order**: drag them, or press *Rearrange tabs* for grips and arrows (for phones
  and keyboards; Alt + ↑ / ↓ works too).
- **Make this my start page** is on every page worth opening Rackward on, not only Home: the map, racks, floor
  plans, health, services, logs and the rest.
- **Export the port map** from the map, Racks, Models, Settings or a device's page: a PDF, or spreadsheets with a
  row per port or per cable. What is plugged in where, where each cable goes, how many there are, speeds, cable
  types and colors, patch panels, wall jacks, VLANs, PoE and free ports.
- **Reset a forgotten password in the app** with a recovery code, from the sign-in page or the Account page. Make one
  on the Account page (new installs get one at first run). A password set in the config can now be changed in the
  app too.
- Fixed: the copy buttons did nothing when Rackward was opened over plain http by address (the usual way on a home
  network), including the setup commands on Sources.
- Fixed: the unmanaged-switch suggestion no longer covers devices on the map (it starts folded), long page summaries
  no longer push the buttons out of line, the demo's Sources, Account and Get started pages read properly, and
  links in the release notes no longer show as raw text.

## v1.0.2 — 2026-11-29

- Fixed: Showcase refused every picture when a device or guest was named like something the pictures write themselves,
  such as `rackward` (the Proxmox helper's default container name), `uptime` or `services`.
- The example addresses in the docs, on the Media setup form and in the recorded test data have been renumbered.
- For contributors: the fixture scrubber now refuses anything in a recording that nobody has read and approved
  ([decision 0043](docs/decisions/0043-fixtures-refuse-by-default.md)).

## v1.0.1 — 2026-11-28

- Security: the WebSocket library that talks to TrueNAS now takes its masking keys from a secure random source
  ([GO-2026-6278](https://pkg.go.dev/vuln/GO-2026-6278)).
- Releases now include `LICENSE` and `THIRD_PARTY_NOTICES.txt`, the licenses of the software built into Rackward,
  and `rackward licenses` prints both.

## v1.0.0 — 2026-11-28

The first release. Some sources have been run against real hardware and others are built from their vendor's
documentation only: [which is which](https://github.com/Bestbow35/rackward#sources).

### Find and map the lab
- Discovery from one config entry per source: UniFi, MikroTik RouterOS and SwitchOS, Proxmox VE, TrueNAS, generic
  SNMP, Unraid, Synology, OPNsense, pfSense, OpenWrt, Docker and Portainer, Pi-hole, AdGuard Home, Technitium, Kea,
  Nginx Proxy Manager, Caddy, Traefik, Cloudflare Tunnel, Proxmox Backup Server, restic and Borg status files.
- A live topology map, faceplates with every port, racks with cabling, device pages, devices and cables added by hand.
  Dragged devices snap into line with each other, links move, and pointing at one shows the ports at both ends.
  Server cards list what's running on them, and NAS cards their pools and drives.
- TrueNAS apps: listed under the NAS with their state, ports, health and offered updates, on the map, start page,
  services, health, updates, domains and the recovery plan.
- Start page with every web app found, domains with reverse proxies and certificates, IP addresses and VLANs,
  what the internet can reach.
- Every page fits a phone: wide tables become one block per row, and the map, racks and floor plans work with
  fingers (pinch to zoom; things move only when you choose to move them).

### Watch it
- Service checks with uptime, health (disks, pools, storage), backups (what has none, what failed), updates
  (what's outdated, known CVEs, every version change kept), media pipeline, logs from every source and syslog.
- Config history: every version of switch, router, UniFi and Proxmox guest configs, secrets masked, side-by-side
  diffs, any version to download.
- Alerts: one message per root cause, notices for new devices, exposures, failed backups.

### Show it off, act on it
- Pictures of the map, a rack or a stats card with names and addresses replaced, and public read-only links
  you can revoke.
- Opt-in actions, off unless `config.yaml` turns them on: Wake-on-LAN, Proxmox guest power, container and
  service restarts, access point reboot, PoE port cycle, qBittorrent pause, upgrading Rackward. Confirmed,
  logged, with credentials of their own.

### Run it
- One static binary; systemd unit, installer and a Proxmox LXC helper; `--demo` with a built-in fake lab.
- First run creates the admin account in the app; sources, media apps and alert targets are set up in the app.
- Upgrades copy the database before migrating it and put it back if a migration fails; the installer keeps the
  previous version and rolls back to it when the new one doesn't start; `rackward rollback` does it by hand.
- The app shows its version, can tell you about a new release (opt-in), and shows what's new after an upgrade.
