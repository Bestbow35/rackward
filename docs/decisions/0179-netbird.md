# 0179 — Private networks: NetBird

Status: accepted
Date: 2026-12-28
Amends: 0178 (Private networks)

## Context
NetBird is the second private network of decision 0178. Its server can be run at home, so it could be tried for real without an account.

## Decision
- **Same place, same rules** as Headscale: `model.PrivateNet`, no devices, Exposure's own part, `vpn_key`. No migration.
- **A service user with the role Auditor or User.** Unlike Headscale's keys it can't change anything. NetBird 0.86 lets every service user read everything, whatever its role; its code calls that temporary, so the guide
  names Auditor first.
- **Serial number and MAC decide first** which device a machine is; NetBird tells them. Only when they lead to exactly one device: a bridge or a cloned VM can share them. Then address and name, as before. It still
  only links, never merges.
- **Open to the network** are enabled routes, the enabled resources of networks with an enabled router, and exit nodes, for each machine that carries them (also through a group). Hosts and domains are listed as they are.
- **Sign-ins under 30 days aren't warned about.** NetBird's default is one day; a warning each day about what the owner chose is noise. The page still shows when each ends.
- **Left out on purpose:** public addresses, places and e-mail addresses. Rackward has no use for them.

## Consequences
- Policies (which group may reach what) aren't read, as in 0178.
- A client in a container reports the container's MAC: name or address decide.
