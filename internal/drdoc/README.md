# internal/drdoc — M22 (decision 0037)
The disaster-recovery document. Pure: `Load` reads its input through `Source` (the store), `Build` writes it.

- **Markdown is the one source**: the page previews it, `/api/dr.md` and `rackward dr` download it, `PDF` renders it.
- Sections: at a glance; **boot order** (power by feed depth, UPSes first → network by hops from the router → NAS →
  servers → each host's guests in Proxmox start order from their kept config: `startup: order=` first, then `onboot`,
  then not started at boot → services to check); one section per infrastructure device in that order (management
  address, controller, rack, power feed, uplink and port, credentials *location*, configs kept, backup status, blast
  radius in one line, the backups of data it holds that isn't a device (datasets), runbooks then notes, its guests with
  their backups and notes); lab-wide runbooks and notes;
  services to check (table); notes about things no longer in the inventory; *What's missing* (also `Doc.Gaps`).
- Clients get a section only when documented (a note or credentials location) or when they're a UPS / PDU / plug;
  management controllers appear under their host. Note bodies' headings are pushed below the section's level.
- Never a secret: credentials are the user's location text (the API refuses secrets); configs are named, not shown.
- `PDF` (`render.go`; the writer is `internal/pdf` since M24, `pdf.go` keeps drdoc's short names): the Markdown subset (headings, paragraphs, bold / italic / code, links with their
  address, nested / numbered / task lists, quotes, fenced code, tables, rules) laid out on A4 with Helvetica and Courier
  (standard Type 1 fonts, never embedded, WinAnsi text; characters outside it get ASCII stand-ins or `?`), Flate
  content streams, a footer with the date and "Page n of N". No dependency. Long words are cut in one pass.
