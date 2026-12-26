# 0134 — Custom apps on the Media page

Status: accepted
Date: 2026-12-26
Amends: 0012 (the apps of the pipeline), 0094 (which cards the diagram has), 0102 (its three drawings)

## Context
A user has a Discord bot that people ask for titles in; it passes them to Seerr. They want that step on the diagram too. Rackward has no reader for such a
bot and can't have one: every bot is different, and most have no web page, no API and no login.

## Decision
- **A kind `custom`** with a name and nothing else that is required: no key, no address.
- **What it runs on** says whether it is up: a container, VM, NAS app or machine Rackward already reads. Stopped, or its host is down: the app is down, at once,
  because it is a reported state and not a timeout. In the app the device is kept by its ID; in `config.yaml` it is named.
- **With an address**, that decides instead: any answer below 500 is up, the same rule as for service checks. No key is ever sent.
- **With neither, or when the device is gone, it is "not checked"** (`Unchecked`). Its stored status is "up", so it is no problem anywhere, but nothing on the page calls
  it running, and no event is raised. An app that was down and can't be judged any more doesn't say it is back.
- **Its line is the user's word**: `sends_to`, or the only app that takes requests. If that app is gone, the card says *not connected* and has no line.
- **It isn't on a request's route.** Seerr knows which of its users asked, and Rackward drops that on purpose (0127). So a traced title starts at Seerr.
- **Its place:** before Seerr. In *Cables* and *Tracks* it is a small card above Seerr, where nothing else is: a column of its own would make the diagram too wide for a
  1366-pixel laptop. In *Every line* the lines around Seerr leave no room there, so it has a column. Several custom apps share the card.
- **A drawing that is too wide makes way for one that fits.** Before, the page went to the steps, and the buttons to pick another drawing were gone.
- **Alerts** use the media app rule as it is, with the device as the possible cause, so a stopped container gives one message.

## Not done, and why
- **Custom apps in other places** (a cleaner behind Radarr, say): the diagram's places are fixed and each drawing works out its own, so each place is work of its own.
- **Which requests came through it**: see above.

## Consequences
- "Up" means that the container or VM is up. A bot that has lost its connection to Discord still counts as up; the app's details say so.
- Migration 00066: `media_source.runs_on`, `sends_to`, `media_app.unchecked`.
