# 0094 — The Media diagram shows only what is set up

Status: accepted; replaces 0086's fixed canvas and its "dimmed and dashed" missing apps
Date: 2026-12-20

## Context
The diagram had ten cards at fixed places. An app that wasn't set up was drawn dimmed, with its lines, so someone
without Prowlarr, a download client or FileFlows saw a route through three apps they don't have.

## Decision
- **Cards** (`cards` in `mediaFlow.ts`): an app only when it is set up (a down one stays); Downloads with a download
  client; a Movies / TV folder when its app is set up or the media server has such titles.
- **Places and lines** are worked out from the cards (`mediaLayout.ts`): empty columns close up, the rest spread over
  the width, a lane nobody uses is gone. 
- **Files go through Radarr and Sonarr** (owner, 2026-12-20): the client saves to Downloads, the app grabs the file there
  and puts it in its own folder. The line says "copies" with a torrent client (Downloads keeps its own), "moves" with
  only Usenet. This replaces the old Downloads → folder line.
- **Without a download client** there is no Downloads card: the app leads straight to its folder ("adds"), and a request
  that is downloading is shown at the app. Without Prowlarr there is no search line, without FileFlows nothing between the folders.
- **Tracing** uses the cards there are: a stage without a card is shown at the nearest one on its route.
- Apps are added with *Set up apps* only.

## Consequences
- `mediaFlow.test.ts` lays out every mix of apps and checks that no line crosses a card or another line, and that
  labels and titles are clear. A new card goes into `COLUMNS` and has to pass it.
