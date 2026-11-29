# truenas/synthetic-logs — SYNTHETIC (hand-written)
`audit.query` results (decision 0021), one file per audit database (`MIDDLEWARE`, `SUDO`, `SMB` —
TrueNAS 25.10 answers one per request), in the shapes TrueNAS 25.10.3 returned on the lab (2026-11-22).
The lab had no SUDO entries, so `audit-sudo.json` follows the documented `event_data.sudo.accept|reject`
shape and is **not** verified. Names and addresses are fake.
