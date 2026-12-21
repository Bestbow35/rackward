# 0107 — Suggest the first source: "Find my router"

Status: accepted
Date: 2026-12-20
Builds on: 0027 (Get started), 0077 (what a pasted address is), 0079 (a card's app set up as a source)

## Context
The first step on Get started is to connect the network, which means knowing what the router is and which source
reads it. Most homelabs' default gateway is that router, and its web page says what it is.

## Decision
- **Find my router**, in step 1 of Get started, runs only on a click: `POST /api/setup/gateway` (signed-in sessions;
  an API token can't, as with every write route).
- **Which address:** this host's default IPv4 gateway, read from `/proc/net/route` (lowest metric). Releases are
  Linux builds; elsewhere it says it can't tell. Only a local address is read (the link reader's rule).
- **What it sends:** a GET to `http://<gateway>/`, then `https://<gateway>/` if that fails, through the link reader
  (decision 0077): no credentials, at most 4 s per address and 10 s in all, at most 3 redirects. When the certificate
  can't be checked, the page is read again without checking it. Nothing is sent but the GET, and the result only
  suggests a form. It says *self-signed*, and the source's form sets "don't verify" from the address as it always
  has (decision 0049).
- **Sure or not:** sure when `Identify` names the app from the page itself (title, body, headers) and a source kind
  reads that app (`AppSources`, the map decision 0079 uses). Then: "This looks like a UniFi gateway at 10.10.0.1.
  Connect it?", which opens that source's form with the address filled in. Otherwise it says it isn't sure, names the
  page's title and any guess from it, and links to the list of network sources.
- **The demo** contacts nothing: its gateway is the lab's UniFi gateway, answered by the demo's page reader.
- With page reading turned off (`services.identify: false`), it says so and reads nothing.

## Consequences
- One click instead of choosing among 30 source kinds, for the common case of a UniFi, OPNsense, pfSense, OpenWrt,
  MikroTik or FRITZ!Box router.
- A router whose page names nothing still needs the list; the answer says why.
