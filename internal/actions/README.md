# internal/actions — everything Rackward can change (M26, decisions 0023, 0042)

The only package that writes to anything outside Rackward. **Collectors never import it** (a test checks).

- `New(config.Actions, Options)` builds nothing when `actions.enabled` is false: no key file is read, no client
  made. An entry that can't be used (unreadable key or CA file) is logged and left out.
- `Offer(subject, Inventory)` decides what can be done **now** to `device:<id>`, `app:<name>` or `rackward`, from
  the stored state the caller read. Nothing is offered unless the kind is in an entry's `allow` (or `wol.enabled`)
  and the target is reported by the source the entry is named after.
- `Run(ctx, Action)` runs one offered action within `actions.timeout`. A `Result` with `Pending` means accepted but
  not seen to finish.
- Each HTTP system has its own client: an **allow list** of method + path (anything else never leaves the process),
  no redirects, TLS verified unless `insecure`, or only the certificate in `cert_sha256` accepted.
- **Look before writing**: Proxmox (the VMID is still that guest), Docker / Portainer (the engine is the
  container's host), UniFi (the controller lists the device; the port supplies PoE).
- SSH: pinned host key, two fixed commands (`systemctl restart -- <unit>`, `is-active`), listed units only.
- Wake-on-LAN: magic packets to the configured, the machine's and this host's broadcast addresses.
- Upgrade (decision 0164): writes the wanted tag for the root helper (`install.sh --allow-upgrades`), which is its switch: it doesn't
  need `actions.enabled`. In the container image the helper is `internal/container` (`UpgradeFiles.Container`, decision 0168). `Upgrades` says whether it can and how the one asked for is doing; `CheckUpgrade`, called every few
  seconds, reads the helper's answer once.

Who asked, the typed confirmation, one-at-a-time and the log entry are the API's (`internal/api/actions.go`).
Nothing calls `Run` but a signed-in person's request: no alert or rule runs an action.

A new kind: its constant and entry in `config/actions.go` (validation + warning), offer + run here, the allow
rules, a row in `TestDisabledByDefault`'s `lab()`, a test against a stand-in, and setup guide §14h.
