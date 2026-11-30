# collector/unraid — M12
See ../README.md for the contract, docs/setup-guide.md §6a for access setup and decision 0026.
Unraid 7.2+ (or the Unraid Connect plugin) over its GraphQL API, `POST /graphql` with an `x-api-key` of the
**Viewer** role. Only the fixed `query` documents in `sections` are sent (`readOnly`; no mutations). Each part is
its own query, with fallbacks for an older API that lacks a field. Fixtures: `testdata/unraid/7.2/` (synthetic,
from the generated schema).

| Query | Raw file | Gives | When |
|---|---|---|---|
| `info { os system versions }` | `info.json` | hostname, board, version (required) | every run |
| `info { networkInterfaces }` | `network.json` | NICs (MAC on physical ones only), bonds, bridges, VLANs, addresses | every run |
| `docker { containers }` | `docker.json` | containers → guests; published TCP ports + WebUI → service hints; macvlan address | every run |
| `vms { domains }` | `vms.json` | VMs → guests | every run |
| `array { … }` | `array.json` | array state + usage, parity / data / cache slots | health due |
| `disks { … }` | `disks.json` | model, serial, SMART OK/unknown, temperature; unassigned disks | health due |
| `shares { … }` | `shares.json` | shares (details of the array item); each also an unsized `StorageArea`, on the array or pool whose usage it reports (decision 0046) | health due |
| `parityHistory { … }` | `parity.json` | the newest parity check: status, errors | health due |
| `me { roles }` | — | warn if the key has more than VIEWER | once per collector |

## Notes
- A part that fails (not readable with this key, not in this API version) is listed in `_missing.txt` and shown
  as a source warning; only `info` is required. A GraphQL answer with data *and* errors is kept (warnings).
- `BigInt` sizes may come as numbers or strings (`num`); array sizes are KB, physical disks bytes.
- Storage (decision 0046): the array and each cache pool are sized `StorageArea`s. A share's `used` is **not**
  its own size. Without `shares.json` no storage is reported (the last reading stays).
- Health items: pool `array`, pool per cache pool, disk per assigned slot (`parity`, `disk1`, `cache`) and per
  unassigned disk (device name). The boot flash is left out. Parity check age isn't graded (decision 0026).
- Bonds and bridges share the NIC's MAC: only the physical NIC carries it (correlation reaches the rest through
  it). Docker/VM plumbing interfaces (`docker0`, `veth*`, `virbr*`, `vnet*`, `shim-*`…) are skipped.
