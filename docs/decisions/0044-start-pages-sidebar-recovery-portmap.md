# 0044 — Start pages, a short sidebar with Settings, password reset in the app, port map export
Status: accepted
Date: 2026-11-29
Amends: 0019 (sidebar), 0024 (start page: Home or the map only), 0027 (forgotten password: CLI only; a config
password couldn't be changed in the app)

## Context
The owner's review of the web UI (2026-11-29):
- The setup commands on Sources didn't copy. `navigator.clipboard` exists only in a secure context (https or
  localhost), and Rackward is normally opened as `http://<LAN address>`, where it's undefined. Every copy button
  failed silently there.
- A forgotten password could only be fixed on the host (`rackward reset-login`), and a password set in the config
  couldn't be changed in the app at all.
- The sidebar listed every one of some 25 pages.
- Only Home offered "Make this my start page".
- There was no way to get the port map (what is plugged in where) out of Rackward.

## Decision
**Copying** goes through one function (`web/src/clipboard.ts`): the Clipboard API where the page is a secure
context, else a hidden text box and `execCommand("copy")`, which browsers allow over plain http. If both refuse,
the text is selected and the button says which keys to press.

**Password reset in the app** uses a one-time **recovery code** (20 characters, 100 random bits, only its SHA-256
stored), made at first run (shown once, copy or save as a file) and on the Account page (current password needed).
`POST /api/account/reset {username, code, password}` needs no login, is rate limited like signing in, logs every
other browser out and answers with a new code. There's no email, so without a code the host is still the way back:
anything weaker would let whoever reaches the page take it over. `rackward reset-login` stays.

**A config password can be changed in the app.** The change is stored as an account that stands in for the
config's hash (`admin_account.replaces_config`, a SHA-256 of that hash). It applies only while the config still
holds that hash, so putting a new one in the config takes the login back; `reset-login` removes it too. If the
database can't be read, the replaced password isn't accepted. Migration `00035` (34 is left unused: an unreleased
build had a migration with that number, and a database that ran it would skip a new one).

**Sidebar and Settings.** The sidebar holds the pinned pages (default: Home, Map, Racks, Services, Health,
Backups, Updates, Alerts, Logs) and Settings. Settings lists every page with an *In sidebar* tick, and holds the
start page, the theme (moved from the sidebar), the port map export and links to Account, Sources and About. A page
that isn't pinned shows in the sidebar while it's open, with a button to pin it. Get started still sits on top
until setup is complete. The choice is stored on the server (`ui_setting` `nav`), the same in every browser.

**The tabs' order** is the order of `nav`. A tab is dragged with the mouse, moved with Alt + ↑ / ↓, or, under
*Rearrange tabs*, with its arrows or by its grip (a finger on the tab itself scrolls the menu). It sits where it's
put: each group's heading stays above that group's largest run of tabs, so moving one tab never removes a heading.
Pinning a page puts it with its group without disturbing the order; *Reset the sidebar* restores both.

**Start page.** `default_page` may be any page that shows the lab (20 of them), and each has the button in its
header (the map under its title). Tools and setup pages don't.

**Port map export** (`GET /api/portmap?format=pdf|csv|cables[&device=]`, `internal/portmap`): totals, every cable
with both ends, then port by port. Counting rule: a **cable** is a cord or run drawn in a rack, or a discovered /
hand-added link that no drawn cord accounts for. A link drawn between the same two ports as a cord is that cord. A
link whose port holds a cord to a patch panel or out of the rack travels *over* those cords (followed through the
panel) and isn't counted again. Bonds aren't cables, their members are. A cord on a link's port that goes straight
to some other device port contradicts it: both are listed, with a note. Nothing is guessed.

## Consequences
- Accounts made before this have no recovery code until one is made on the Account page; if the password is already
  forgotten, `reset-login` is needed once more.
- `PUT /api/settings` takes `default_page` and `nav`, either or both.
- Existing installs get the short default sidebar on upgrade; every page is one click away under Settings.

## Amendment (2026-12-29) — Keep the admin username across config password changes

A rename alone used to expire with the password override (#61). A different config hash now takes back
the password and disables the old recovery code while keeping the name chosen for that config login.
Only an account with a nonempty `replaces_config` supplies a name here. An unrelated first-run account
stays separate. If an older version let another user take that name, the config login stays `admin`.

The first read of a superseded override records which rule applied in Logs. It leaves the stored row
alone, so restoring the exact previous hash still restores its override until the next account edit.
`reset-login` deletes the row and restores the default name `admin` when a config password is set.
