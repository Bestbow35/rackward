import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it } from "vitest";
import { builtIn, textsIn } from "../tools/i18n-read.mjs";
import { languageName, languages, savedLanguage, setCatalogForTest, t, tc, tn, type Catalog, type Entry } from "./i18n";
import { rich } from "./rich";

const sources = import.meta.glob<string>(["./*.ts", "./*.tsx", "!./*.test.*"], { query: "?raw", import: "default", eager: true });
const catalogs = import.meta.glob<Catalog>("./locales/*.json", { import: "default", eager: true });

const names = (s: string) => [...new Set(s.match(/\{\w+\}/g) ?? [])].sort();
const forms = (e: Entry): [string, string][] => (typeof e === "string" ? [["", e]] : Object.entries(e));

afterEach(() => setCatalogForTest({}));

describe("texts", () => {
  it("stay English where the language has none", () => {
    setCatalogForTest({ "Log out": "", Home: "Start" });
    expect([t("Log out"), t("Log in"), t("Home"), t("constructor")]).toEqual(["Log out", "Log in", "Start", "constructor"]);
  });
  it("get their values, and leave alone what they have none for", () => {
    setCatalogForTest({ "Move {page} up": "{page} nach oben ({why})" });
    expect(t("Move {page} up", { page: "$& {page}" })).toBe("$& {page} nach oben ({why})");
  });
  it("are told apart by context", () => {
    setCatalogForTest({ "button::Done": "Fertig" });
    expect([tc("button", "Done"), tc("a task", "Done"), t("Done")]).toEqual(["Fertig", "Done", "Done"]);
  });
  it("count, also in languages with more than two forms", () => {
    const ports = (n: number, lang?: string) => tn(n, "{n} port", "{n} ports", undefined, lang);
    expect([ports(0), ports(1), ports(2)]).toEqual(["0 ports", "1 port", "2 ports"]);
    setCatalogForTest({ "{n} ports": { one: "{n} порт", few: "{n} порта", many: "{n} портов", other: "{n} порта" } });
    expect([1, 3, 5, 21].map((n) => ports(n, "ru"))).toEqual(["1 порт", "3 порта", "5 портов", "21 порт"]);
  });
  it("can hold elements, in the order the language wants", () => {
    setCatalogForTest({ "Open {page} in {where}.": "In {where} {page} öffnen." });
    expect(renderToStaticMarkup(<>{rich("Open {page} in {where}.", { page: <b>Map</b>, where: "<i>" })}</>)).toBe("In &lt;i&gt; <b>Map</b> öffnen.");
  });
});

describe("the language", () => {
  it("is English until another one is chosen that exists", () => {
    expect([null, "de", "xx", "../de"].map((l) => savedLanguage(() => l))).toEqual(["en", "de", "en", "en"]);
    expect(savedLanguage(() => { throw new Error("blocked"); })).toBe("en");
  });
  it("is listed in its own words", () => {
    expect(languages[0]).toBe("en");
    expect([languageName("en"), languageName("de")]).toEqual(["English", "Deutsch"]);
  });
});

describe("the reader of the source", () => {
  it("finds every kind of call", () => {
    const src = `t("a \\"b\\"") + rich('c "d"', {}) + tc("x", "e") + tr("t2") + tn(n, "f", "{n} g") + tn(list.length, "h", "{n} i")
      // t("in a comment")
      at("no") + x.t("no")`;
    expect(textsIn(src).map((x) => x.key).sort()).toEqual(['a "b"', 'c "d"', "t2", "x::e", "{n} g", "{n} i"].sort());
  });
  it("can see every text: none is put together or passed in", () => {
    const hidden = Object.entries(sources).flatMap(([f, s]) => (/\/(i18n|rich)\.tsx?$/.test(f) ? [] : builtIn(s).map((c) => `${f}: ${c}`)));
    expect(hidden).toEqual([]);
  });
});

// Missing and unused texts are fine here: English is shown, and `npm run i18n` lists them. A change of an English text must
// never have to wait for a translator.
describe.each(Object.entries(catalogs))("%s", (file, catalog) => {
  const lang = file.slice(file.lastIndexOf("/") + 1, -5);
  it("is named after a language", () => expect(new Intl.Locale(lang).toString()).toBe(lang));
  it("keeps the {names} of every text", () => {
    // "one device" may leave its {n} out; every other form says all of them.
    const same = (key: string, form: string, said: string) =>
      names(said).join() === names(key).join() || (["zero", "one", "two"].includes(form) && names(said).every((n) => names(key).includes(n)));
    const wrong = Object.entries(catalog).flatMap(([key, e]) =>
      forms(e).filter(([form, said]) => said && !same(key, form, said)).map(([form]) => `${key} ${form}`),
    );
    expect(wrong).toEqual([]);
  });
  it("has the plural forms its language uses", () => {
    const wanted = [...new Intl.PluralRules(lang).resolvedOptions().pluralCategories].sort().join();
    const wrong = Object.entries(catalog).filter(([, e]) => typeof e === "object" && Object.keys(e).sort().join() !== wanted);
    expect(wrong.map(([key]) => key)).toEqual([]);
  });
});
