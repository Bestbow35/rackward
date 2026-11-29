# testdata/smartplug
**SYNTHETIC**, hand-written from the vendors' API docs (no plug in the lab).

| Fixture | What |
|---|---|
| `synthetic-shelly-gen1/` | Shelly Plug S (Gen1): `/shelly` + `/status`, one relay and meter (total in watt-minutes) |
| `synthetic-shelly-gen2/` | Shelly Plus Plug US (Gen2): `Shelly.GetDeviceInfo` + `Shelly.GetStatus` |
| `synthetic-tasmota/` | A Tasmota plug: `Status 0` |
