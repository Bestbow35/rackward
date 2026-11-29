# 0037 — M22: notes, runbooks, blast radius and the disaster-recovery document
Status: accepted
Date: 2026-11-26
Amends: 0013 (the dependency graph also answers "what depends on this"), 0036 (power feeds are dependencies for the
blast radius); continues past M13–M21 while their live checks wait (owner's call: build everything, then test)

## Context
M22: Markdown notes per device/service, versioned, searchable; attachments (manuals, invoices); blast radius ("if
this dies, these go down") from the alert dependency graph (M6); a disaster-recovery document generated from
dependencies + notes: boot order, credentials *location* (never secrets), steps. Done-when: clicking the core switch
lists every affected service; the DR doc exports as Markdown/PDF.

Found while designing:
- The alert graph (`alert.Graph`) already knows, for every device, its parents (neighbours one hop closer to a router,
  over links up or seen in the last 24 h), each guest's host, each device's services, each media app's device and
  service. It walks *up* (root cause). The blast radius is the same graph walked *down*.
- The power feeds the user types in (M21, `power_feed`) say which devices a UPS / PDU / plug powers. That's a
  dependency too: a UPS that dies takes down what only it feeds.
- Proxmox guest configs are already kept (M20) with `onboot` and `startup: order=…,up=…`: the guests' real boot order.
- The DR document is needed when the lab is down, and Rackward often runs on the lab. It has to be exported and kept
  elsewhere, and readable without Rackward.
- No PDF library is in the dependency list. A text PDF with the standard fonts (Helvetica, Courier: never embedded,
  every viewer has them) is a few hundred lines of Go.

## Decision
- **Blast radius** (`alert.Graph.Impact`, pure, on the stored state): start with a dead device; repeat until nothing
  changes: a guest dies with its host; a device whose parents are **all** dead is cut off; a device whose power feeds
  all come from dead devices loses power. Devices with only some parents or feeds dead are listed as **losing
  redundancy**, not as down. Then every service on a dead device, the media apps on them (and the apps whose checked
  service is dead), and every domain (M11 route) whose proxy or backend is on a dead device. A service as the subject:
  its media apps and domains. Each hit says why (`runs on`, `cut off`, `power`) and through what. Shown on the device
  page (*If this goes down*), the map's side panel (counts, and every affected service listed), and in the DR doc.
  The alert engine itself is unchanged: power feeds aren't used for root causes yet.
- **Notes** (migration `00030`, store `notes.go`): `note(subject, kind, title, body, version, created/updated, by)`,
  where subject is `device:<id>`, `service:<id>` or `""` (lab-wide) and kind is `note` or `runbook`. **Every save is
  a version** (`note_version`, all kept: notes are small); restoring a version saves it as a new one. No foreign key
  to the device: a note outlives a removed device (it's what you need to rebuild it), and is listed under "things no
  longer in the inventory". Written only by the API.
- **Search**: `LIKE` over title, body and attachment names (case-insensitive), with a snippet around the first match.
  A homelab has hundreds of notes, not millions; no FTS index to keep in step.
- **Attachments** (`attachment`, in the database: one file to back up): up to **25 MB each**, stored once per note by
  SHA-256. Served with `Content-Disposition: attachment`, `nosniff` and a `sandbox` CSP; only PDFs and raster images
  (PNG, JPEG, GIF, WebP) may be opened inline, everything else is `application/octet-stream`. SVG and HTML are
  never served inline (same-origin script).
- **Credentials location** (`credential_ref(subject, location)`): per device, *where* its login is kept ("password
  manager › Lab › pve-01 root", "sticker under the NAS"). The API **refuses** a value that looks like a secret (a
  `password: x` / `token=x` pair, or a long token mixing letters, digits and symbols that isn't a URL or path), and
  a note that looks like it holds one is saved with a warning shown on it. Rackward never stores secrets in notes.
- **DR document** (`internal/drdoc`, pure): built from the state, services, power feeds, BMCs, racks, backups, configs,
  notes and credential locations into **Markdown** (the one source; the page previews it, `.md` downloads it):
  1. *At a glance*, and how to use the document (keep a copy off the lab).
  2. *Boot order*, suggested from the dependencies: power (UPSes, PDUs), network (routers, then switches and APs by
     hops from the router), storage (NAS kinds), servers, then each host's guests in their own start order (`startup`
     order, then the rest with `onboot`, then guests not started at boot), then the services to check.
  3. Per device in that order: management address, controller (BMC), rack position, power feed, uplink, credentials
     location (or "not recorded"), config kept in Rackward (date), backups (status, last good copy), blast radius in
     one line, runbooks then notes in full, its guests with their notes.
  4. Lab-wide runbooks and notes; 5. services to check; 6. *What's missing* (devices with no credentials location, no
     runbook; guests with no backup).
- **PDF**: `drdoc.PDF` renders that Markdown (headings, paragraphs, bold, code, lists, tasks, quotes, tables as rows,
  rules) to A4 with the standard fonts and WinAnsi text (characters outside it are replaced: `→` as `->`), page numbers
  and the date in the footer. **No new dependency.** `GET /api/dr` (Markdown + gaps), `GET /api/dr.md`,
  `GET /api/dr.pdf`, and `rackward dr [-pdf] [-o file]`, which reads the database without the server running.
- **API**: `GET /api/notes?q=&subject=&kind=`, `POST /api/notes`, `GET|PUT|DELETE /api/notes/{id}`,
  `GET /api/notes/{id}/versions[/{v}]`, `POST /api/notes/{id}/attachments` (multipart), `GET|DELETE
  /api/attachments/{id}`, `GET|PUT /api/credentials/{subject}`, `GET /api/impact?subject=`. Writes are in the audit log.
- **UI**: a *Docs* group in the sidebar: **Notes** (search, filters, editor with preview, versions with restore,
  attachments) and **Recovery** (the document, what's missing, Markdown / PDF / print). On the device page: *Notes &
  runbooks* (with the credentials location) and *If this goes down*. The map's side panel: the blast radius. Markdown
  is rendered by a small built-in renderer to React elements (no HTML from notes reaches the page; links only
  http(s), mailto and in-app `#/`).
- **Demo**: a lab-wide runbook, notes and credentials locations on the gateway, core switch, pve-01 and nas-01, seeded
  once on a fresh demo database.

## Consequences
- The blast radius follows the map's view of reachability: devices behind a dead switch are "cut off" even if they
  still run (they're unreachable from the router, which is what users and alerts see).
- A lab without a router source has no network parents: its blast radius is guests, services and power only.
- Power feeds count only for the blast radius and the DR doc, not yet for alert root causes.
- The DR document is only as good as the notes and credential locations typed in; *What's missing* says where it's thin.
- The PDF is plain text with the standard fonts: no images, no Unicode beyond WinAnsi. The browser's print view is
  there for a nicer copy.
- Attachments grow the database; 25 MB each is the cap, there's no total cap.
