# collector/ilo (kind `ilo`)
See ../README.md for the contract, docs/setup-guide.md §14g for access setup and decision 0197.
An HP iLO 3 over RIBCL (XML over `POST /ribcl`). Fixture: `testdata/ilo/synthetic-dl360-g7/`, hand-written after HP's iLO 3
scripting guide.

| Request | Raw file | Gives | When |
|---|---|---|---|
| `GET_SERVER_NAME`, `GET_HOST_POWER_STATUS`, `GET_POWER_READINGS`, `GET_HOST_DATA` | `server.xml` | name, on / off, watts, model, serial, NIC MACs (required) | every run |
| `GET_EMBEDDED_HEALTH` | `health.xml` | fans, temperatures, power supplies, CPUs, DIMMs, drives | health due, or no MACs in the first |

## Notes
- httpx lets only these two bodies through: the same address resets the server.
- An answer is several XML documents in a row, often invalid (`tags.go`). A drive list comes in three spellings.
- `HEALTH_AT_A_GLANCE` fills in only for parts that gave no items.
