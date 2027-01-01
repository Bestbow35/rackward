# 0027 — First run: account creation, Get started, setup guides, alerts in the app
Status: accepted
Date: 2026-11-24
Amends: 0009 (login: `serve` no longer refuses to start without a password hash), 0015 (sources and targets in
the app: rules and step-by-step guides join them), 0013 (alert rules can be made in the app), M9 (`install.sh` no
longer generates a password)

## Context
A fresh install, as the owner tried it on 2026-11-24, went like this:
- `install.sh` printed a random admin password once. Lose the terminal and you're locked out.
- After logging in, nothing said what to do next. The map was empty, and only clicking through every sidebar tab
  turned up the Sources page as the place to start.
- The Sources page offered a row of buttons (UniFi Network, Proxmox VE…) with one line of help each. How to create
  the read-only access each one needs was only in `docs/setup-guide.md`, which a user of the packaged app never sees.
- Media apps are found on guests that other sources discovered. With no sources, the Media page just said "Nothing
  new", with no hint that the servers had to be added first.
- Alert rules could only be written in `config.yaml` (then restart). The Alerts page said so in one sentence, and
  a target meant writing a shoutrrr URL by hand.

## Decision
**Account creation on first run, like Nginx Proxy Manager.**
- In `password` mode with no `admin_password_hash`, `serve` starts and logs a warning with the address. The UI
  asks the first visitor to create the admin account: username and password (8–72 bytes, typed twice). It's
  stored in the database (`admin_account`, one row, bcrypt) and logs that browser in. `POST /api/setup` works only
  while no account exists; the insert is one-row-only at the database level too.
- Login takes a username and password. A hash from the config still works, as the user `admin`, and then setup
  is off and the password can't be changed in the app.
- **Account** page: change the username or password (the current password is required; a new password logs out
  every other browser). `rackward reset-login` deletes the account for a forgotten password; restart and set it up
  again. Sources, alerts and settings are kept.
- `install.sh` no longer generates a password; `--password` still presets one (user `admin`, hash in the env file).
- Risk accepted (as in NPM and Grafana): whoever opens the page first owns the install. The installer and the log
  say to do it right away, and the form says so too.

**Get started.** A checklist page (`#/start`) that a new install (no sources) opens on. Its steps tick themselves
off from real state: (1) a network source, (2) a server or storage source, (3) a source read successfully,
(4) an alert target and a rule. A source that fails shows its error there. The sidebar shows "Get started n/4" at
the top until all four are done, then keeps it under Setup. An empty map shows a card pointing to it.

**A step-by-step guide for every source kind.** `internal/sources/guides.go` gives each kind a category (network,
servers, storage, proxies), one line on what it adds, what you need, numbered steps with copyable commands, how to
tell the access is read-only, common failures, and its setup-guide section. The Sources page groups kinds by
category in the order to add them and shows the guide beside the form. `TestEveryKindHasAGuide` fails for any
registered collector without a form and a guide, so every source still to be built (M13 onward) has to ship one.
Media apps have the same per-app steps in their form.

**Media says what it needs first.** With no server or storage source, the Media setup shows a callout: add your
network and the servers the apps run on, and the apps then appear under *Found on your network*.

**Alerts set up in the app.** Rules made in the app are stored (`alert_rule`) and merged with `config.yaml`'s
(config wins a name, as for targets). The Alerts page:
- explains how alerts work in four lines (one message per root cause, the fresh look and wait, the recovery
  message, targets vs rules);
- until a target and a rule exist, shows a two-step setup: (1) pick a service (ntfy, Discord, Telegram, email,
  Slack, Gotify, Pushover, webhook, or any shoutrrr URL), fill in its few fields with that service's own steps
  beside them (the UI builds the URL), send a test, save; (2) tick what to hear about in plain words (services
  down, devices offline, links down, health trouble on by default; media, early warnings, new devices, network
  changes, media ready optional). Each choice becomes a rule;
- afterwards, rules can be edited or added by hand (kinds in plain words, targets, device/service patterns,
  cooldown, "urgent" = `immediate`). A target can't be removed while an app rule still sends to it.

## Consequences
- `RequireAuthReady` no longer fails; `check-config -ready` passes without a hash and still prints
  `password missing` (meaning: set on first visit).
- Existing installs with a hash in `rackward.env` keep working unchanged (user `admin`).
- New tables: `admin_account`, `alert_rule` (migration 00020).
- A new collector needs, besides fixtures and a parser test: its form in `sources.go`, its guide in `guides.go`,
  and its setup-guide section (CONTRIBUTING.md).

## Amendment (2026-12-31) — Skipping a step, and what ticks one
- Steps 1, 2 and 4 can be skipped and put back. Without it, someone whose router Rackward can't read kept an unfinished
  *Get started* on top of the sidebar for good. A skipped step isn't counted; done anyway, it counts as done. The
  choice is a UI setting (`setup_skipped`, no migration), so every browser gets the same.
- A source that only adds names, addresses or printers (Pi-hole, AdGuard Home, Technitium, TelltaleDNS, Kea, Headscale,
  NetBird, CUPS) no longer ticks step 1 or 2; `web/src/setup.ts` lists them. A new one of that sort is added there. An
  install that finished step 1 that way sees the step again, with a line saying why.
- When every source failed, step 3 says so instead of "Reading your sources now".
