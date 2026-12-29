# collector/netbird — decision 0179
The machines of a NetBird network, hosted or on an own server. Setup guide §11d.

| Call (GET, under `/api`) | Raw file | Gives |
|---|---|---|
| `/peers` | `peers.json` | machines (needed) |
| `/users` | `users.json` | owners' names; which user Rackward is |
| `/groups` | `groups.json` | who is in a group that carries a route |
| `/accounts` | `accounts.json` | how long a sign-in lasts |
| `/routes` | `routes.json` | networks, domains and exit nodes, the older way |
| `/networks`, `/networks/<id>/routers`, `…/resources` | `networks.json` | what is open through whom |
| `/exit-nodes` | `exit-nodes.json` | newer versions; missing is fine |
| `/users/<id>/tokens` | `tokens.json` | when Rackward's own token ends |

- **Service user, role Auditor or User**: reads everything, changes nothing (both tried: 403). The header is `Authorization: Token …`.
- Not kept: a machine's public address and place, users' e-mail addresses.
- `/networks` lists only the IDs of routers and resources, hence the two calls per network.
- A sign-in ends at `last_login` + the account's `peer_login_expiration`, only for a machine a user signed in
  (`user_id`) with `login_expiration_enabled`: NetBird's own rule. Under 30 days it is meant to be renewed all the
  time (`KeyShort`), and nothing is raised.
- Several tokens on the service user: nothing says which one is used here, so none is told.
- Tried on 0.86.1, own server. From the API description only: routers given as groups, `/exit-nodes` with content.
