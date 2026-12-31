# 0204 — Remembering a self-signed certificate

Status: accepted
Date: 2026-12-31
Amends: 0049 (the certificate check in the source form)

## Context
Most devices sign their own certificate. The form then turned verification off, so someone between Rackward and the device, at that moment or
any time later, wouldn't be noticed and would get the source's password or key. 0049 named the way to close it: remember the certificate.

## Decision
- **`cert_sha256`**, for every source with `insecure` and for the HTTP entries of `actions`: the SHA-256 of the server's own certificate. Only
  that certificate is accepted, whoever signed it and whatever its name and dates. It takes the place of `insecure` and `ca_file`, also when
  they are set, and doesn't count as verification turned off (no warning).
- **The certificate itself, not its public key** (discussion 122): it is the fingerprint a browser and `openssl` show, so it can be compared. A renewed
  certificate must be remembered again even if its key is the same.
- **One place:** `httpx.TLSConfig`, which every source goes through, WebSockets included. The check is part of the TLS handshake, so nothing is sent
  to another server; the error names the fingerprint it presents. A test tries every kind of source against a server with another certificate.
- **The form remembers it unasked** when this host can't trust the certificate, where the form used to tick *Don't verify*. The fingerprint is shown
  before it is saved: a *Save* that finds it first leaves the form open. A choice made by hand is never changed.
- **A saved source is never changed on its own.** *Check the certificate* reads what the server presents now, and *Remember this certificate*
  takes it. When it differs from the remembered one the form says so before offering it.
- **The certificate is read where the source reads:** the check is told the kind, because a FRITZ!Box answers on another port than its web page.
- **What borrows a source's login keeps to its certificate:** a home widget. The start page's look at a source's public page sends no login and only skips
  verification, as before.

## Consequences
- The first look is still trust on first use, unless the fingerprint is compared.
- A device that renews its certificate stops being read until the new one is remembered. For short-lived certificates, or several servers behind one
  address, `ca_file` fits better; the Kubernetes guide says so.
- A Kubernetes source's Prometheus address isn't held to the API server's certificate: it is verified as usual, or not with `insecure`.
- Existing sources with `insecure` go on as they are. Nothing nags about them.
- Not included: media apps and widgets with an address of their own, service checks and the login provider. They keep their settings elsewhere and their
  forms don't read the certificate.
