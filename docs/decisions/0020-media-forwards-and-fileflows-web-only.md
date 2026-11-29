# 0020 — Media: port forwards in suggestions, and FileFlows without its API
Status: accepted
Date: 2026-11-22
Amends: 0011 (the built-in port list), 0012 (reading FileFlows), 0014 (app suggestions)

## Context
Two things went wrong when setting up media apps in the app (0014):

- **Every app was suggested twice.** A router VM in front of a guest network forwards each app's port, so
  every *arr app answered at its own address and at the router's. Rackward learned that a forwarded address
  is an app it already knows (an alias, from the other apps' settings) only once that app was set up, so
  before that each app showed up two times under *Found on your network*.
- **FileFlows couldn't be read or found.** Newer FileFlows (seen on 26.11) keeps its REST API behind a paid
  FileFlows subscription: every `/api/...` path the reader uses answers 404, and its API help page is gone
  too. Only its web page answers, with its version in a meta tag. Its default port, 19200, wasn't in the
  service scan, so it was never suggested either.

## Decision
- **Port forwards fold into the app they reach** (`media.mergeForwards`). A host that answers as two or more
  *different* media apps is forwarding ports: one machine rarely runs several of them on their default
  ports and *also* has each one at its own address. Its answer for an app is folded into that app's own
  suggestion (`also_at: [{url, device}]`, shown as "also at … (port forward on …)") when exactly one other
  host answers the same way: same kind, same port, and the same version when both are known. When no
  other host answers but exactly one *configured* app is that app, the forwarded answer is dropped. In
  every less certain case (two instances of the same app, different versions, a host that answers as only
  one app) both answers stay listed. This only shapes suggestions; nothing is stored or merged.
- **FileFlows without its API.** The fetcher tries the API first: versions whose API answers without a
  login are read in full, as before. When it doesn't, but the web page is FileFlows (`<title>FileFlows</title>`),
  it records the version from the page (`<meta name="app-version">`, or `name="version"`) as `web.json`, and
  the app is **up** with an info issue saying that only its web page answers, so its queue and failed files
  aren't known. Detection recognises FileFlows by the same page.
- **Port 19200** (FileFlows' default) joins `checks.DefaultPorts`, so it can be found and suggested.
- No FileFlows subscription or login support is added: the subscription API wasn't available to verify.

## Consequences
- A FileFlows read only through its web page is a stage on the Media page that can be up or down, with its
  version, but it can't place a file in the "processing" step or report stuck or failed processing.
- Forward detection is a heuristic over answers, not a reading of the router's rules (0012 still has no
  port-forward collector); when it isn't sure, it shows both rows, as before.
- One more port is probed per address on each scan.
