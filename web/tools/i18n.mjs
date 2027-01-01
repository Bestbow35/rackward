// Translations: what each language in src/locales still lacks, and what it has that no page says any more.
//   npm run i18n             the list
//   npm run i18n -- de       writes it into de.json: new texts with an empty translation (shown in English until
//                            someone fills them in), gone ones removed. A language that isn't there yet is started.
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { alertTextsIn, collectorTextsIn, sourceTextsIn, textsIn, tokenScopeTextsIn } from "./i18n-read.mjs";

const src = fileURLToPath(new URL("../src/", import.meta.url));
const texts = new Map(); // key -> counted?
for (const f of readdirSync(src).sort())
  if (/\.tsx?$/.test(f) && !/\.test\./.test(f)) for (const x of textsIn(readFileSync(src + f, "utf8"))) texts.set(x.key, x.counted || texts.get(x.key));

const topics = new URL("../../internal/alert/topics.go", import.meta.url);
for (const key of alertTextsIn(readFileSync(topics, "utf8"))) texts.set(key, false);

const tokens = new URL("../../internal/api/tokens.go", import.meta.url);
for (const key of tokenScopeTextsIn(readFileSync(tokens, "utf8"))) texts.set(key, false);

const sources = (file) => readFileSync(new URL("../../internal/sources/" + file, import.meta.url), "utf8");
for (const key of sourceTextsIn(sources("guides.go"), sources("sources.go"))) texts.set(key, false);

const collectors = new URL("../../internal/collector/", import.meta.url);
for (const file of readdirSync(collectors, { recursive: true })) {
  if (!file.endsWith(".go") || file.endsWith("_test.go")) continue;
  for (const key of collectorTextsIn(readFileSync(new URL(file, collectors), "utf8"))) texts.set(key, false);
}

const pathOf = (code) => `${src}locales/${code}.json`;
const read = (code) => (existsSync(pathOf(code)) ? JSON.parse(readFileSync(pathOf(code), "utf8")) : {});
const said = (e) => (typeof e === "object" ? Object.values(e).every(Boolean) && !!e.other : !!e);

const [code] = process.argv.slice(2);
if (code) {
  const lang = new Intl.Locale(code).toString(); // throws for what isn't a language
  const old = read(lang);
  const forms = new Intl.PluralRules(lang).resolvedOptions().pluralCategories;
  const next = {};
  for (const [key, counted] of [...texts].sort(([a], [b]) => (a < b ? -1 : 1)))
    next[key] = old[key] ?? (counted ? Object.fromEntries(forms.map((f) => [f, ""])) : "");
  writeFileSync(pathOf(lang), JSON.stringify(next, null, 2) + "\n");
}
const codes = readdirSync(src + "locales").filter((f) => f.endsWith(".json")).map((f) => f.slice(0, -5));
console.log(`${texts.size} texts`);
for (const c of codes) {
  const have = read(c);
  const missing = [...texts.keys()].filter((k) => !said(have[k]));
  const gone = Object.keys(have).filter((k) => !texts.has(k));
  console.log(`${c}: ${texts.size - missing.length} translated, ${missing.length} missing, ${gone.length} no longer used`);
  if (!code) for (const k of missing) console.log(`  missing: ${JSON.stringify(k)}`);
  if (!code) for (const k of gone) console.log(`  not used: ${JSON.stringify(k)}`);
}
