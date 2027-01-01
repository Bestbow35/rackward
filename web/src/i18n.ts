// The language of the interface. The English text is the key: t("Log out") looks it up in src/locales/<language>.json, and
// what that file lacks stays English, so a new or changed text never breaks a page or waits for a translator.
// A language is one file there and nothing else; docs/translating.md says how. No React here: plain modules use it too.
import { useState } from "react";

/** A text, or its plural forms by Intl.PluralRules' names (one, few, many, other). */
export type Entry = string | Partial<Record<Intl.LDMLPluralRule, string>>;
export type Catalog = Record<string, Entry>;
export type Vars = Record<string, string | number>;

const files = import.meta.glob<Catalog>("./locales/*.json", { import: "default" });
const codeOf = (path: string) => path.slice(path.lastIndexOf("/") + 1, -".json".length);

/** English, then every file in src/locales. */
export const languages: string[] = ["en", ...Object.keys(files).map(codeOf).sort()];

// The main pages use the catalog (decision 0182). English remains the default.
export const languagePickerReady = true;

/** A language in its own words: "Deutsch". */
export function languageName(code: string): string {
  const name = new Intl.DisplayNames([code], { type: "language" }).of(code) ?? code;
  return name.charAt(0).toLocaleUpperCase(code) + name.slice(1);
}

const KEY = "rackward.language";

export function savedLanguage(from: () => string | null = () => localStorage.getItem(KEY)): string {
  try {
    const l = from();
    return l && languages.includes(l) ? l : "en";
  } catch {
    return "en"; // no storage, or no browser (tests)
  }
}

/** The language this page is drawn in. */
export const language = savedLanguage();

/** How dates and times are written. In English: as the browser does, since "en" alone means the American way. */
export const localeFor = (lang: string): string | undefined => (lang === "en" ? undefined : lang);
export const dateLocale = localeFor(language);

let catalog: Catalog = {};
/** For tests: draw with this catalog. */
export function setCatalogForTest(c: Catalog) {
  catalog = c;
}

// Every module that imports this one waits here, so a text in a constant is translated too. That is also why another
// language loads the page again. English loads nothing.
const file = files[`./locales/${language}.json`];
if (file) {
  try {
    catalog = await file();
    document.documentElement.lang = language;
  } catch {
    /* the file didn't load: English */
  }
}

const fill = (text: string, vars?: Vars): string =>
  vars ? text.replace(/\{(\w+)\}/g, (all, name: string) => (Object.hasOwn(vars, name) ? String(vars[name]) : all)) : text;

const own = (key: string): Entry | undefined => (Object.hasOwn(catalog, key) ? catalog[key] : undefined);

/** The text in the chosen language. {name} in it is replaced from vars. Write the text out, never build it: the tool reads it here. */
export function t(text: string, vars?: Vars): string {
  const e = own(text);
  return fill((typeof e === "string" && e) || text, vars);
}

/** t under another name, for files where t is already something else (a tile, a tab, a time). */
export { t as tr };

/** The same English word with two meanings: tc("the way", "up") and tc("a status", "up") are translated on their own. */
export function tc(context: string, text: string, vars?: Vars): string {
  const e = own(`${context}::${text}`);
  return fill((typeof e === "string" && e) || text, vars);
}

/** A counted text: tn(n, "{n} port", "{n} ports"). The second one is the key; {n} is always there. */
export function tn(n: number, one: string, other: string, vars?: Vars, lang = language): string {
  const e = own(other);
  const said = typeof e === "object" ? (e[new Intl.PluralRules(lang).select(n)] ?? e.other) : e;
  return fill(said || (n === 1 ? one : other), { n, ...vars });
}

/** The language and how to pick another, which loads the page again. */
export function useLanguage(): [string, (code: string) => void] {
  const [now, setNow] = useState(language);
  const pick = (code: string) => {
    try {
      localStorage.setItem(KEY, code);
    } catch {
      return; // storage blocked: after a reload it would be English again
    }
    setNow(code);
    location.reload();
  };
  return [now, pick];
}
