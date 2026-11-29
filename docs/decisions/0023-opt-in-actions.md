# 0023 — Opt-in actions (Wake-on-LAN, restarts and more)
Status: accepted (design); built in M26
Date: 2026-11-23
Amends: plan §1 principle 2 ("read-only by default", "no start/stop in v1"), §1 non-goals (VM/container control)

## Context
Users see a problem in Rackward and then switch to another tool to fix it. The owner wants every action
built, but left to each user whether they turn them on. Read-only is a big part of why Rackward is safe
to install, so actions must never weaken the default install.

## Decision
- **Off by default, everywhere.** Global `actions.enabled: false`, then per source *and* per action kind
  (`wol`, `guest_power`, `container_restart`, `service_restart`, `ap_reboot`, `port_cycle`, `rackward_upgrade`,
  `download_pause`…). A fresh install, the demo and every upgrade start with all of them off.
- **Separate write credentials.** Collectors keep their read-only tokens. An action uses its own
  credential from `actions.<source>` (env `RACKWARD_ACTION_*`). Without it the button doesn't exist.
- **Own package, `internal/actions`.** Collectors stay read-only and never import it. The HTTP non-GET
  guard in `collector/httpx` stays; actions use their own client with an allow-list of exact endpoints.
- **Every action:** a confirm dialog naming the target and its blast radius (M22), a timeout, a result
  shown in the UI, and a `log_entry` in the *changes* category with who, what, when and outcome.
  Dangerous kinds (power off, port cycle) need the user to type the target's name.
- **Never automatic.** No action runs from an alert or rule. That could be a later decision.
- **Wake-on-LAN first**: it needs no credential (a magic packet to a MAC the inventory knows) but is
  still off until enabled.
- Login is required for every action, whatever `server.auth` is; with `auth: none` actions can't be enabled.

## Consequences
- The README and setup guide say plainly: "Rackward is read-only unless you turn actions on."
- `check-config` warns about every enabled action kind at start-up.
- Every action kind ships with a test that proves it's unreachable while disabled.
