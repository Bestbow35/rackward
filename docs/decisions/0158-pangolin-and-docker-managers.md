# 0158: Pangolin, and Docker managers besides Portainer

**Status:** accepted, 2026-12-27 (owner)

## Context
Portainer is one of several programs people run their Docker hosts with; Komodo, Arcane and Dockhand have grown next to it. Without a source for them, each host needs a socket proxy of its
own. And Pangolin does for many what Cloudflare Tunnel does for others, but its names were missing on Domains and Exposure. It also knows something no other source tells: whether a
visitor has to sign in before the app answers.

## Decision
- **Three kinds in the `docker` package, one parser.** Each manager's answers are the raw files; the parser turns them into the Engine API's shapes, and hosts, containers, ports and
  health come out as for Docker and Portainer.
- **Only the container list is required.** Host info, images and networks may be missing; the source says which and with what right they come.
- **Komodo's `Inspect` permission isn't asked for.** It would give the ports of containers on the host's network, and every container's environment with it.
- **A Komodo agent in a container describes that container.** Its name is dropped when it is the ID of a container on that server, its system when an agent container runs there. The machine
  is found by the address in Komodo, and beside Core by Komodo's own.
- **A deleted container leaves, a silent host keeps its state,** as behind Portainer (0162). Arcane and Dockhand give Docker's own count to hold the list against. Komodo has none per
  server, but shows all containers to who may read the server, so its list counts unless it is empty.
- **Both of Arcane's paths** (`/api/agents` since 3, `/api/environments` before) and Komodo's names before and after 2.3 are tried, so nobody has to say which version runs.
- **Their own word on updates isn't used.** With an image's digest Rackward compares for itself, the same for every container.
- **Pangolin is one GET with a key that may only list.** Not its targets, which need another right and a call each: so whether a target speaks HTTP or HTTPS isn't known, and a backend may
  now have no scheme.
- **`Route.Login`**: not known, nothing, or what is asked for, in words. Exposure uses it: behind a sign-in a name is fine whatever the app, but one that manages the lab stays a warning.
  Other proxies leave it empty and are graded as before.
- **Plain ports are routes without a name** (`Port`, `Protocol`). They show on Exposure, not on Domains.
- **An offline Pangolin site changes nothing.** Its names are still public, and an alert about a new exposure at each reconnect would be noise.

## Consequences
- Migration `00082_route_login.sql` makes the `route` table anew: its uniqueness has to know ports. Going back loses the plain ports only. No new dependency.
- The widgets of all four on Home can borrow the source.
- A resource's rules in Pangolin (paths or countries let through) aren't in the list: such a name shows as asking for a login.
- Komodo's stacks and swarms, Arcane's projects and Dockhand's stacks aren't read, only containers.
- None of the four was tried on a real install. (All four were on 2026-12-28: decision 0166 for the Docker managers. Pangolin on SQLite sends `sso` and `whitelist` as 1 and 0, though its own
  API description says yes/no, so v1.26.0 couldn't read it.)
