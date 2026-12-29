# 0176 — Optional server cards on the network map

Status: accepted
Date: 2026-12-28

## Context

The map shows management controllers beside their hosts (0019). A host can
also run guests and their containers (0123). The flat list makes it hard to
tell which system is the physical machine and which services run in a VM.

## Decision

Offer **Server cards** in View, off by default and stored in this browser.
A server with direct, present VM or LXC guests keeps its controller and
physical connections together even when **Lists on cards** is off. Hiding
lists preserves the card width and removes the space for the guest list.

With lists enabled, show those guests, including stopped ones. Use the host's reported OS
and version, or a neutral guest heading if no OS is known. Stop the
grouped list at the direct guests. Keep services and nested containers
searchable without rendering an extra section or reserving space for it.
Turning grouping off restores the usual running list.

Show a management controller inside the card only when the two inventory
references agree and grouping them would preserve every physical link.
The controller stays selectable. Project the drawn ends of its cables onto
the server while keeping their original IDs, endpoints and VLAN data.

With **Real fronts** enabled, reuse the ports API to draw a network strip.
Use the resolved socket order and any pinned interfaces. Group adjacent
network ports and leave extra room around management sockets as space
allows. Draw sockets and cable endpoints from the same layout on resize.
A dedicated BMC socket takes the controller's cable. An additional
management interface appears separately if there is no such socket.
For a single unnamed controller cable, a single unoccupied management-only
RJ45 on a catalog panel also identifies a management jack. Show it after
the network ports when there is no gear socket order. This never pairs a
controller to a host. Ambiguous cables still end at the card edge.
The strip omits power, serial and other non-network connectors. Hide
the strip and its cable anchors together when the option is off.

The card keeps the name of the device as its title, with the model below it.
A cable that shares a bundle along a row of devices goes on into its socket.

## Consequences

The map requests ports for servers with guests when **Server cards** and
**Real fronts** are both on. Toggling lists requires no new port lookup.
A failed port lookup can fall back to known cables.
An eight-socket strip fits the default card. For larger sets, show cabled
interfaces first. If more than eight still remain, show the count and
route cables to the card edge. No extra machine or relationship is stored.
Beside a column or in a grid of devices, a bundled cable ends at the side of
the card, not in the socket.
Unrelated host records stay separate, even when names or addresses match.
