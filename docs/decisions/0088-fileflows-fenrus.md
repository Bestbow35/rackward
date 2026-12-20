# 0088 — FileFlows' counts from its Fenrus dashboard endpoint

Date: 2026-12-19
Status: accepted
Amends: 0020 (FileFlows without its API), 0065 (the FileFlows widget)

## Context

Newer FileFlows keeps its REST API behind a subscription, so Rackward only showed that it was up and its version. Its
documentation describes a free endpoint for dashboards, `GET /webhook/fenrus`: off by default (404), protected by a
token, and answering with counts and the sizes of each library before and after. The Home widget already knew the path
but couldn't send a token.

## Decision

- **Order:** `/api/status` first, as before; when that fails and a token is set, `/webhook/fenrus`; the web page gives
  the version. The counts take the same labels as the API's, so the Media page needs no change.
- **The token** is the app's `api_key`, optional for FileFlows, sent in `X-Webhook-Token`. Never in the address, which
  ends up in logs. The Home widget has a token field and borrows the media app's.
- **A refused token (401, 403, 429) waits 30 minutes.** FileFlows blocks an address that keeps sending a wrong one. A
  changed token is tried at once.
- **No token, no call** from the media reader; an info issue says how to get the counts. Off and refused are warnings,
  and *Test* fails on them.

## Consequences

- The endpoint names no files, so a request still can't be placed in the "processing" step, and a file that failed
  isn't named. Only FileFlows' API gives that.
- The status code for a wrong token isn't documented. Any other than those above is shown as it is, and tried again on
  each round.
