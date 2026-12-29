# 0102 — The Media diagram can be drawn three ways; cables first

Status: accepted
Date: 2026-12-20
Amends: 0086 (the Media page), 0087 (the flow diagram), 0094 (only what is set up)

## Context
With every app set up, the diagram drew each kind (movies, TV, music, books) its own lines to Prowlarr, the download client and
Downloads: 29 lines, 29 labels always on, 14 places where lines crossed, and about 155 dashes moving at once even when nothing was on
its way. The owner liked the movement and seeing what is connected, but not the clutter. Three ideas were tried as live mock-ups
(straight tracks, cables, one light running each route). The owner picked the cables, then asked for the other two as well,
for people to choose from.

## Decision
- **One cable per kind of title**, the way such a title travels: its request in Seerr, its app (Radarr, Sonarr, Lidarr, Chaptarr), the
  shared apps it goes through, its folder, and where it is played. The cables gather into the shared apps (Seerr, Prowlarr, the
  download client, Downloads, the media server) and part again; FileFlows and Bazarr hang off the cables they work on. 4 cables
  instead of 29 lines, and none cross.
- **What is connected still comes from `layout()`'s lines** (decision 0094): a cable has a stretch only where a line is, and a line that
  isn't connected yet is a dotted stretch with its reason on it. `mediaCables.ts` only turns the lines into a drawing; `mediaLayout.ts`
  stays the one place that knows the connections and their words.
- **Lights run along a cable** while the apps on it answer; a stretch next to a down app is red and dashed, and the lights run on the
  rest. A dot runs on the stretch something is on now (as before, from `liveDots`), but none between the shared cards.
- **Titles held by a shared app are listed beside it**: what is searched for at Prowlarr, downloads at the download client with how far
  they got, what waits at Downloads. Stuck ones say so in red. Clicking one shows its route, as clicking it in the list does.
- **The words come back when asked for**: pointing at a card lights its cables, fades the rest, and says what each app does on them
  ("Radarr searches", "Radarr sends it", "Radarr copies it", "Plex scans").
- Narrow screens keep the steps; reduced motion keeps the cables still.

- **Three ways to draw it**, picked in the diagram's bar; each browser remembers the choice (`rackward.mediaLook`), cables
  by default:
  - *Cables*, as above (`mediaCables.ts`).
  - *Tracks* (`mediaTracks.ts`, `MediaTracksView.tsx`): one straight track per kind; an app several kinds share is one tall card the
    tracks run through, with the titles it has named inside it on their track, a dot at how far a download got. Lights run
    along the tracks and the points where a track meets a card glow as one passes. With a single kind there are no tall cards, so
    no titles are named on the diagram; the list below has them.
  - *Every line* (`MediaLights.tsx`): the earlier map, every connection its own line with its words, the lines resting in grey and
    one light per kind running its route in the order things happen, lighting each line and its words as it passes.
- All three take their stops from `ways()` in `mediaCables.ts`, which reads `layout()`'s lines, so none can claim a connection the
  others don't. The shared card, dots and words are in `MediaNode.tsx`.

## Consequences
- A cable is the route of a title, not who calls whom: Radarr, not Downloads, copies a file into the folder. Pointing at a card says
  who does it.
- `layout()` keeps its positions and label places: *Every line* draws them.
- With many titles at one app, only those that fit are listed, then "+N more"; the list below the diagram has them all.
