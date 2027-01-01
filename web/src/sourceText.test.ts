import { afterEach, expect, it, vi } from "vitest";
import { collectorTextsIn, sourceTextsIn } from "../tools/i18n-read.mjs";
import type { SourceKind } from "./api";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

it("collects source instructions and shared tips without treating code, defaults or options as prose", () => {
  const keys = sourceTextsIn(
    `const stepTest = "Try it"
     var guide = Guide{
       Needs: []string{"Keep {{guestname}}", "An account"},
       Steps: []GuideStep{{Text: "One " + "step", Code: "echo hello"}, {Text: stepTest}},
       More: []GuideSection{{Title: "More", Intro: "Read this"}},
       Check: "Read only?", Tips: []string{"Check the port"}, Doc: "§3",
     }`,
    `var f = Field{Name: "mode", Label: "Mode", Help: "Select one", Default: "auto",
       Placeholder: "1 or 2", Options: []string{"auto", "manual"}}
     func addressTips() []string {
       return []string{"Check the address."}
}`,
  );
  expect(keys.sort()).toEqual([
    "Try it", "Keep {{guestname}}", "An account", "One step", "More", "Read this", "Read only?",
    "Check the port", "§3", "Mode", "Select one", "1 or 2", "Check the address.",
  ].map((text) => "source::" + text).sort());
});

it("translates the guide and the form without changing the source or its commands", async () => {
  const { setCatalogForTest } = await import("./i18n");
  const { sourceKind } = await import("./sourceText");
  setCatalogForTest({ "source::Read": "Lire", "source::Test": "Tester", "source::Admin": "Administrateur" });
  const raw: SourceKind = {
    kind: "test", label: "Test", category: "test", short: "Read", adds: "New text", help: "Test",
    fields: [{ name: "test", type: "select", label: "Admin", help: "Read", options: ["Admin"], default: "Admin" }],
    guide: {
      needs: ["Admin"], steps: [{ text: "Read", code: "Read" }], doc: "§1",
      more: [{ title: "Test", intro: "Read", steps: [{ text: "Test", code: "Test" }] }],
      check: "Read", tips: ["Read", "Untranslated tip"],
    },
  };
  const saved = structuredClone(raw);
  const local = sourceKind(raw);
  expect(local).toMatchObject({
    kind: "test", short: "Lire", adds: "New text",
    fields: [{ name: "test", label: "Administrateur", help: "Lire", options: ["Admin"], default: "Admin" }],
    guide: {
      needs: ["Administrateur"], steps: [{ text: "Lire", code: "Read" }], doc: "§1",
      more: [{ title: "Tester", intro: "Lire", steps: [{ text: "Tester", code: "Test" }] }],
      check: "Lire", tips: ["Lire", "Untranslated tip"],
    },
  });
  expect(raw).toEqual(saved);
});

it.each([
  ["fr", "Champ obligatoire", "Vérifiez les paramètres", "connexion refusée", "2 secteurs en attente", "perte de paquets de 12 %"],
  ["de", "Pflichtfeld", "Prüfe die Einstellungen", "Verbindung abgelehnt", "2 ausstehende Sektoren", "Paketverlust von 12 %"],
])("localizes diagnostics while keeping technical details and unknown messages in %s", async (code, required, settings, refused, sectors, loss) => {
  vi.stubGlobal("localStorage", { getItem: (key: string) => key === "rackward.language" ? code : null });
  vi.stubGlobal("document", { documentElement: {} });
  await import("./i18n");
  vi.unstubAllGlobals();
  const { sourceDiagnostic } = await import("./sourceDiagnostic");
  const { healthText } = await import("./healthText");

  expect(sourceDiagnostic("check the settings")).toBe(settings);
  expect(sourceDiagnostic("url: required; name: required")).toBe(`url: ${required}; name: ${required}`);
  const cert = sourceDiagnostic("Couldn't check the certificate: dial tcp 10.0.0.1:443: connect: connection refused");
  expect(cert).toContain("10.0.0.1:443");
  expect(cert).toContain(refused);
  const wrong = sourceDiagnostic("The certificate is trusted but isn't made for nas.local. It's for a.local, b.local: use that name in the address. To connect anyway, remember this certificate.");
  expect(wrong).not.toContain("trusted");
  expect(wrong).toContain("nas.local");
  expect(wrong).toContain("a.local, b.local");
  expect(sourceDiagnostic("GET /example: HTTP 403 (account lacks a read privilege for this endpoint)")).toMatch(/^GET \/example: HTTP 403 \((?!account)/);
  expect(sourceDiagnostic("qnap login: wrong username or password, or the account is disabled")).not.toContain("wrong username");
  expect(sourceDiagnostic("GET /example: tls: failed to verify certificate: x509: certificate signed by unknown authority")).not.toContain("unknown authority");
  expect(sourceDiagnostic("vendor: unexpected result {n}")).toBe("vendor: unexpected result {n}");
  expect(healthText("2 pending sectors; packet loss 12 %")).toBe(`${sectors}; ${loss}`);
  expect(healthText("on battery, 4 h 04 min left")).toContain("4 h 04 min");
  expect(healthText("on battery, 4 h 04 min left")).not.toContain("left");
  expect(healthText("low (18%, 3 min left)")).toContain("18");
  expect(healthText("low (18%, 3 min left)")).not.toContain("low");
  expect(healthText("53 °C, warning at 52 °C")).toMatch(/53 °C(?!, warning).*52 °C/);
  expect(healthText("the drive warns: read-only now, custom message")).toBe("the drive warns: read-only now, custom message");
  expect(healthText("2 pending sectors (reported by controller)")).toBe("2 pending sectors (reported by controller)");
  expect(healthText("the certificate doesn't name nas.local")).toMatch(/^(?!the certificate).*nas\.local$/);
});

it("collects fixed collector errors and warnings, skipping formatted messages and comments", () => {
  expect(collectorTextsIn(`
    err := errors.New("no answer")
    // snap.Warnf("old message")
    snap.Warnf("check the settings")
    fmt.Errorf("login failed: %w", err)
    fmt.Errorf("no device list")
  `)).toEqual(["collector::no answer", "collector::check the settings", "collector::no device list"]);
});
