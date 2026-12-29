# 0180 — The interface in other languages

Status: accepted
Date: 2026-12-29

## Context

Every text is English and written where it's used. Rackward changes daily, so a translation must never hold up a change or
break a page, and adding a language should take one file and no knowledge of the code.

## Decision

The English text is the key: `t("Log out")` looks it up in `web/src/locales/<language>.json` and shows the English one if
it isn't there. Code stays readable, a new text needs no second file, and a changed one falls back to English by itself.
Counted texts go through `Intl.PluralRules`, sentences with elements in them stay whole (`rich`), and `tc` tells two
meanings of one word apart.

No new dependency: it's about 100 lines (`web/src/i18n.ts`, `rich.tsx`). i18next or Lingui would bring features
Rackward doesn't use, and a build step or a runtime to keep up to date.

The language is chosen in Settings and kept in this browser, like the theme and the size. It isn't taken from the browser's
language while translations are incomplete: nobody gets a half-translated page they didn't ask for. Choosing one loads the
page again, so texts in constants (`pages.ts`) are translated too. Only the chosen language is downloaded; English loads
nothing.

`npm run i18n` lists what a language lacks and writes new texts into its file. The tests fail on a lost `{name}` or a text
the tool can't read, never on a missing translation.

It comes in steps: first the frame (sidebar, sign-in, Settings, page names) with German, then page by page. Until the main pages are done (Home, Map, Racks, Services, Alerts, Sources, Settings), the choice in Settings
is hidden (`languagePickerReady` in `i18n.ts`), so no release offers a half-translated Rackward. Translators set
`rackward.language` in the browser's storage to see their work.

## Consequences

Pages not converted yet, and everything the server says, are English in every language. Two places with the same English text
share one translation unless they use `tc`. Fixing a typo in an English text loses its translations until someone runs
the tool and moves them.
