# 0125 — Services says which containers aren't checked, and takes a port by hand

Date: 2026-12-23
Status: accepted
Amends: 0029 (Docker hosts), 0011 (service discovery)

## Context

A user missed containers on Services that the map showed under their Docker host. There is no limit: a container is
checked at the TCP ports it publishes, and one that publishes none was left out without a word. That includes every
container on the host's network (`network_mode: host`), for which Docker lists no ports at all.

## Decision

- **A container on the host's network is tried at the ports its image declares** (`EXPOSE`). They come from
  `GET /images/<id>/json`, for images of running host-network containers only, once per image: an image's ID is a hash of its
  content. Only the TCP ports are kept. `/containers/<id>/json` stays unused, because it holds the container's environment.
- **A declared port counts only when it can't be another's**: not SSH, not a port another container publishes, not one that two
  host-network containers declare. Then it is a hint like a published port: probing decides whether something is there, and a
  service the host already had at that port moves to the container with its history.
- **The collector says why there is no port** (`Device.PortNote`): the host's network, another container's network and whose,
  loopback only, UDP only, or none published. It is stored with the device and raises no event.
- **Services lists the running containers without a service**, closed, under the table, grouped by reason; a container's page says it
  too. "Nothing answered" waits five minutes after a container is first seen, and isn't said when discovery is off.
- **A port can be added by hand**, on the list and on every device's page. It is stored (`service_port`) and handed to discovery as one more
  hint, so discovery still finds out what is there and makes the service: one way a service comes to be. A port nothing answered at is tried
  again every five minutes, is named on the page, and can be removed. Removing the service forgets its port.
- **Refused with a reason**: a port that is checked already, one that belongs to another container on the same host address, a device without a
  known IPv4 address, and any port while discovery is off.
- **No alert, badge or count elsewhere.** Databases and background jobs are meant to have no port.
- An app of a NAS (a Synology package) is listed only when it names a port that doesn't answer: most have none.

## Consequences

- One more read per new image, through the same `IMAGES=1` section of the socket proxy. When it isn't allowed the source says so and the rest is read.
- An image that declares no port (Home Assistant) or a changed port still can't be found by itself. The list says so, and its port can be added there.
  `services.manual` stays for pings, other hosts and health URLs.
- Rackward opens connections to a port a signed-in user names, on devices it knows only. API tokens can't add one.
- If a host-network container isn't using the port its image declares and another program is, that program's service is listed under the container.
