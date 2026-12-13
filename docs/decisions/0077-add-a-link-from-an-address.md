# 0077 — "Add a link" from a pasted address: Rackward fills in the rest
Status: accepted
Date: 2026-12-12
Amends: 0076 (links recognised like found apps), 0075 (links add themselves)

## Context
With decision 0076 a link is recognised once it's added, but adding it still meant typing a name and a full
`http://…` address. The owner asked to just paste an app's IP and have Rackward work out what it is, and for the form
to explain how it works.

## Decision
- **The address comes first** in *Add a link* and takes what people paste: `10.0.0.20:8123`, `nas.lan`, or a full
  `http(s)://` address. `home.Candidates` turns it into the addresses to try: as typed when it has a scheme, else
  `http://` then `https://` (`https://` first on 443, 8443 and 9443). Anything else (spaces, credentials, other
  schemes) isn't an address.
- **`POST /api/home/links/identify {address}`** (`home.GuessAddress`) reads each candidate's page with the local-only
  reader of 0076, 6 s each, first answer wins, and returns the address to save, a name, the app, its group and its
  bundled icon. A recognised app gives its name and category; an unknown page its title (`NameFromTitle`); otherwise a
  host name's first label. Nothing is saved, so it isn't in the audit log (like `POST /api/sources/certificate`). With
  `services.identify` off no page is read: the host name rules alone.
- **The form fills itself in** 0.6 s after the typing stops: the address with its scheme, the name and the group, but
  never over what the person typed or chose themselves (a link added from a group's own button keeps that group). A
  line under the address says what answered, or why nothing did. With a name and an address the link adds itself
  (0075).
- **A link's own settings** take a bare address the same way and save it with its scheme.
- A short explanation heads the form: what to paste, what Rackward does with it, that only local addresses are opened.

- **An address that already has a card** (its address, or another it's reached at: a proxy's name, a forward) is
  named in the lookup (`existing`). *Add a link* says "Already on Home as …", offers to open that card, and doesn't
  add the link by itself: only *Add the link* makes a second card. A link's own address doesn't count (`except`).
  Until the lookup answers, a link isn't added by itself, so a duplicate can't slip in first.

## Consequences
- Pasting `10.0.0.20:8123` is enough to add Home Assistant with its name, group, icon and widget suggestion.
- A local app that answers only on HTTPS with a self-signed certificate isn't read (TLS is verified); it's saved as
  `http://` first unless the port says HTTPS, and named by hand.
- A recognised app's group may be one the page doesn't have yet; the link then starts that group.
