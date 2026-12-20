# 0084 — Each model's front is drawn in its own finish and size

Date: 2026-12-14
Status: accepted

## Context

Decision 0083 gave most models the right port blocks, but every faceplate was drawn as the same grey box. The owner
asked for the rest of the hardware to look like their UniFi gear does on paper: the real front, at the real size.
The NetBox photos cover 1,045 of the 3,257 catalog models with eight or more ports.

## Decision

- **A look per model** (`faceplates/_looks.yaml`): a finish colour, then `desk` for a desktop box, `screen` for a
  display at the left, `center` or `right` for where the ports sit. Hint files and saved layouts can carry `look:`.
  A model that isn't listed takes its maker's usual finish, and counts as a desktop box when it has no rack height,
  or is under 2U with ten ports or fewer. A server in a rack is always drawn full width.
- **Drawn on both views.** The device page draws rack ears, the finish, the screen and the height in units; a desktop
  box wraps its ports. The rack view takes the finish over the brand preset's, keeps a panel's lines, and draws a
  desktop box narrower than the rack.
- **Where the fronts come from.** Finish and size of photographed models are measured from the NetBox front images.
  For models without one: a model with the same maker, port list, height and model number as a photographed one takes
  its panel and look (224 models); others were read from the maker's product pictures and data sheets (166 models,
  Ubiquiti, MikroTik, TP-Link and Fortinet; on 2026-12-19 another 38 from Meraki's installation guides and Zyxel's sales guide, and the purple finish of Extreme's 4220, 5320, 5420, 5520 and 5720 from their quick references). Pictures are never shipped.

## Consequences

- 1,103 models have a panel read from a picture and 1,564 a look of their own. 1,693 models still have neither:
  they keep the port-list layout in their maker's finish. For the common switch (24 or 48 copper ports in blocks of 12, a few uplinks) that layout is what the photos show, so a researched panel would only repeat it; listing such a model in `_panels.yaml` gains nothing. More can be added to the two files without code.
- Like panels, looks are read from small pictures: a hint file or the editor wins.
