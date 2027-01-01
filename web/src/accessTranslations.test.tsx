import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import { tokenScopeTextsIn } from "../tools/i18n-read.mjs";
import { ApiTokens } from "./ApiTokens";
import { prometheusSnippet } from "./connect";
import { setCatalogForTest } from "./i18n";
import de from "./locales/de.json";
import fr from "./locales/fr.json";
import { updateSteps } from "./updateFix";

afterEach(() => {
  setCatalogForTest({});
  vi.unstubAllGlobals();
});

it("reads complete token permissions, leaving out IDs, routes and unrelated fields", () => {
  expect(tokenScopeTextsIn(`var tokenScopes = []TokenScope{
    {Name: ScopeRead, Label: "Read", About: "Can read " +
      "lab data.", Reads: []string{"/api/summary"}},
}
var other = Entry{Label: "Unrelated"}`)).toEqual(["token scope::Read", "token scope::Can read lab data."]);
});

it.each([
  ["fr", fr, "Lecture", "Changer de version"],
  ["de", de, "Lesen", "Version ändern"],
] as const)("translates token permissions and upgrade instructions without changing commands (%s)", (_language, catalog, read, change) => {
  setCatalogForTest(catalog);
  vi.stubGlobal("window", { location: { origin: "https://example.invalid" } });
  const scope = { name: "read", label: "Read", about: "New permission from the server.", reads: [] };
  const list = { enabled: true, mode: "password", max: 1, tokens: [], scopes: [scope] };
  const html = renderToStaticMarkup(<ApiTokens list={list} admin="admin" users={[]} reload={() => {}} />);
  expect(html).toContain(`<strong>${read}</strong>`);
  expect(html).toContain(scope.about);
  expect(prometheusSnippet("https://example.invalid")).toContain("scrape_interval: 30s\n    scheme: https");
  const steps = updateSteps({
    key: "web", kind: "container", name: "web", version: "web:1.0", latest: "1.1", status: "outdated",
    install: { by: "compose", dir: "/opt/demo", service: "web" },
  });
  expect(steps[0]).toMatchObject({ title: change, code: "web:1.1" });
  expect(steps[1]?.code).toBe("cd /opt/demo\ndocker compose pull web\ndocker compose up -d web");
});
