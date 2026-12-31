# Translating Rackward

A language is one file, `web/src/locales/<language>.json`. The app finds it by itself. You need Node 22 and no other tool.

The choice under *Settings → Language* is hidden until the main pages can be translated. Until then, switch in the browser's
console: `localStorage.setItem("rackward.language", "fr")`, then reload; `"en"` brings English back.

## Add a language

```sh
cd web && npm ci
npm run i18n -- fr        # starts src/locales/fr.json with every text (fr, nl, pt-BR, …)
```

Then write the translation beside each English text:

```json
"Log out": "Se déconnecter",
"Move {page} up": "Monter {page}",
"{n} ports": { "one": "{n} port", "many": "{n} ports", "other": "{n} ports" }
```

- **You don't have to do all of it.** What you leave empty is shown in English.
- `{page}`, `{n}` and the like are filled in by the app: keep them as they are, wherever your language wants them.
- A text with several forms depends on a number. The tool writes the forms your language has.
- `button::Done` is the word *Done* on a button. The part before `::` only says where it's used; leave it out.
- Product names, file names and commands stay as they are.

Look at it with `make demo` (or `make web-dev` while you work), then open a pull request with the one file. `npm test`
checks that no `{name}` got lost.

## Keep one up to date

```sh
npm run i18n              # what each language still lacks, and what it has that nothing says any more
npm run i18n -- fr        # the same, written into fr.json
```

## In the code

Texts are written in English where they're used, inside `t()`:

```tsx
import { t, tc, tn } from "./i18n";
import { rich } from "./rich";

<button title={t("Log out")}>
t("Move {page} up", { page: p.label })            // never `Move ${p.label} up`: word order differs
tn(n, "{n} port", "{n} ports")                    // never n === 1 ? … : …
tc("button", "Done")                              // one English word, two meanings
rich("Open {page}.", { page: <a …>{t("Settings")}</a> })   // a sentence with an element in it
```

The text has to stand there as one plain string, or the tool can't find it (a test checks this). Changing an English text is
always fine: other languages show the new English one until someone translates it. You don't have to touch their files.

In a file where `t` is already something else (a tile, a time, a tab), import `tr`: the same function under another name.

The Alerts page also uses fixed notification choices from `internal/alert/topics.go`. The reader picks up their labels,
help and prerequisites there under `alert topic::`. An early warning has a second, combined label in the incident history.
Translate both. The choice IDs and the messages people receive stay the same.

Home, *Get started*, the map, the racks, sign-in, Settings, Services, Alerts and Sources use the catalog. Other pages and server output such as raw
diagnostics, source guides and widget field names can still appear in English. A group Rackward names itself (*Media*,
*Network*) keeps the name stored with your layout.
