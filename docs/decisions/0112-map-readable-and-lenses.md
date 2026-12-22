# 0112 — Map: readable when it all fits, square cables, and what it can point out
Status: accepted
Date: 2026-12-21
Amends: 0009 and 0019 (the map), 0053 (Line up's undo)

## Context
A review of the Map tab on the demo found that the whole map only fitted at 0.38 zoom on a 1600 × 950 screen, so a card's
name was 5 px tall, and 4 px on a small laptop. Also:
- a device moved with the arrow keys was never saved, and Enter on a focused device didn't open it;
- the side panel could cover the device that was clicked, and the suggestion banner covered the router;
- the search didn't find MACs, serials or Wi-Fi devices that weren't shown, and had no arrow keys;
- Re-arrange replaced the whole layout after one question, with no way back;
- the layout took cards to be 200 px wide when they are drawn 230 px, and 6 of 19 cables ran behind other devices.

The map also knew nothing of what other pages read: open alerts, what depends on what, VLANs per port.

## Decision
- **Two distances.** Below 0.72 zoom a card says only its name, large, its state and one fact (alerts, else health, else
  guests, else its address). Closer up everything is there. A card keeps its size, so nothing moves when zooming.
- **Quiet when fine.** Up is a green dot and "healthy" is gone; down is a red card. Only a lit cable moves.
- **The layout** uses the drawn sizes. Clients stand 8 to a column and short cards 3 to a column, not in a grid of four.
  Up to 6 devices joined to nothing stand beside the router. Services are listed in two columns, 12 at most and then a count.
  Saved places are never changed by this: only *Tidy up* (Re-arrange before) uses it, and new devices.
- **Square cables** (`cableRoutes.ts`), each in a lane of its own, going in at the side of a client or of a card with
  another above it. Devices side by side keep a straight cable. *View → Square cables* turns them all straight again. A port
  label with no clear spot is left out until its cable is lit, or pointed at when a selected device has more than 2 cables.
- **One slim toolbar.** What the map shows is in one *View* menu. The minimap is there as *Overview*, off at first.
- **An open device** lights its way to the nearest router and what it is joined to; the rest fades.
- **The map points something out** (`mapLens.ts`), one thing at a time, with a bar that says what: the rest fades, and
  closing the bar, or Esc, ends it. It is a filter, so it adds no step to the history (0093).
  - *Problems*, from the counts: devices and cables that are down, health that isn't ok, and open alerts, stepped through one
    by one. A guest's or a service's alert is on its host. The cables of a device that is down aren't counted again.
  - *If this goes down*, from the side panel: `/api/impact` drawn on the map. Clicking another device shows its own.
  - *A VLAN*, from the View menu: the cables whose ports carry it by `/api/ipam`, tagged or untagged. A cable that
    carries it at one end only is amber. A device that doesn't report port VLANs is taken on its other end's word.
- **A clicked cable** has a card: both ports, speed, VLANs, how it is known with the evidence, and its ends in Racks.
- **Undo** (`mapUndo.ts`) for moves, Line up, Tidy up and Wi-Fi group changes: the button, Ctrl+Z, or the message after Tidy
  up, which no longer asks first. A step keeps where everything stood; undoing saves what differs. The last 30 are kept in the
  browser until the page is reloaded. Devices that joined since stay where they are.

No server change: everything comes from answers other pages already used.

## Consequences
- The map also reads `/api/alerts?open=1` with each refresh, and `/api/ipam` once (again while a VLAN or a cable's card is open).
- Undo isn't shared: it doesn't know of moves made in another browser, and puts a device back where this one last had it.
- Live traffic on cables isn't possible yet: no collector reads port counters.
- Left for later: color by VLAN, PoE or signal; named areas and folding a switch's clients; a right-click menu.
