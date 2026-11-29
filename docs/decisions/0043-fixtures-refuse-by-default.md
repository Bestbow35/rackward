# 0043 — Recorded fixtures: refused unless approved, and no real last numbers
Status: accepted
Date: 2026-11-29
Amends: plan §14 (how recordings are made safe to commit), 0006's recording rules

## Context
Recordings were made safe by replacing the fields tagged as identifying and then searching for values the mapping
already knew. Both only work on what somebody thought of. Hundreds of text fields carried no decision either way,
record IDs passed untouched, and a private address kept its last number (`10.x.y.<real>`).

## Decision
- The scrubber **refuses by default**. Every file name, field and piece of text in a recorded fixture must be a line
  in `internal/scrub/approved/<kind>.txt`, normalised so that fake identifiers and digits don't matter. It checks the
  finished output, so it covers every format and custom encoding, not only tagged struct fields.
- Real-looking addresses, MACs and record IDs are refused and can't be approved.
- Record IDs (UUIDs, object IDs, hashes, key fingerprints) are replaced like serials.
- A private address gets an unrelated last number; `.1` and `.254`, the usual gateways, stay.
- Every fixture directory is classified as recorded (checked by `go test`) or hand-written.

## Consequences
- Recording something new takes a review step: the new lines are read and either replaced or approved.
- The approval lists show what committed recordings hold, in one place.
- Names the owner of a recording finds generic (pool or storage names such as `NFS_Movies`) stay readable, because
  each is approved by value; a new one is refused until someone has looked at it.
- This guards fixtures. Names written by hand into code or documents still need review before publishing.
- The Showcase export (0041) is unchanged and still keeps a device's real last number.
