# 0163 — An end of life can be accepted

Status: accepted
Date: 2026-12-27
Amends: 0039 (assets), 0141 (fine as it is)

## Context
Something used past its end of life on purpose, for example in a VLAN without internet, was counted on Home for good. The ways out were to delete the date, to call the asset retired, or
to turn off the counts for everything (issue 28).

## Decision
- **Accept…** on an asset near or past its end of life, as on Exposure: an optional comment and an optional day to be asked again. It isn't counted on Home or in the figure on Assets, which says how
  many are accepted. The date stays, marked as accepted, with the comment, who and when. *Stop accepting* takes it back.
- **It holds for the date it was said about.** Another end-of-life date counts again and says why. So does the day to be asked again. Accepted before the date, it holds when the date passes.
- **Assets has a section End of life**, soonest first. An asset without a warranty date showed its end of life nowhere on the page.
- Kept in the asset's row (`eol_accepted_for`, `_note`, `_by`, `_at`, `eol_review`), written by `PUT /api/assets/{id}/eol-accepted` only: saving the asset's form doesn't touch it. The public showcase
  leaves out the comment and who said it.

## Consequences
- The day to be asked again sends no message; end of life never has. It is counted on Home.
