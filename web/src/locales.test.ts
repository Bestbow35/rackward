import { afterEach, expect, it, vi } from "vitest";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

it.each([
  ["fr", "1 câble", "2 câbles", "Utiliser", "Usage", "aujourd’hui", "dans 2 mois"],
  ["de", "1 Kabel", "2 Kabel", "Zugang", "Nutzung", "heute", "in 2 Monaten"],
])("distinguishes counted cables, IP usage and the widget action in %s", async (code, one, two, action, usage, today, later) => {
  vi.stubGlobal("localStorage", { getItem: (key: string) => key === "rackward.language" ? code : null });
  vi.stubGlobal("document", { documentElement: {} });
  const { t, tc, tn } = await import("./i18n");
  vi.unstubAllGlobals();
  const { daysText } = await import("./AssetsPage");
  expect(tn(1, "{n} cable", "{n} cables")).toBe(one);
  expect(tn(2, "{n} cable", "{n} cables")).toBe(two);
  expect(t("Use")).toBe(action);
  expect(tc("IP address", "Use")).toBe(usage);
  expect(daysText(0)).toBe(today);
  expect(daysText(60)).toBe(later);
});

it.each([
  ["fr", "En service", "Procédure", "Avant de commencer", "saturation dans environ 3 semaines", "le certificat expire dans 8 jours"],
  ["de", "Im Einsatz", "Anleitung", "Vorbereitung", "in etwa 3 Wochen voll", "Zertifikat läuft in 8 Tagen ab"],
])("localises display text but keeps note types, Markdown and unknown diagnostics in %s", async (code, inUse, runbook, before, forecast, cert) => {
  vi.stubGlobal("localStorage", { getItem: (key: string) => key === "rackward.language" ? code : null });
  vi.stubGlobal("document", { documentElement: {} });
  await import("./i18n");
  vi.unstubAllGlobals();

  const { statusText } = await import("./AssetsPage");
  expect(statusText.in_use).toBe(inUse);
  const { noteTemplates } = await import("./noteTemplates");
  const template = noteTemplates("2026-01-01").find((x) => x.id === "runbook");
  expect(template).toMatchObject({ label: runbook, kind: "runbook" });
  expect(template?.body).toContain(`## ${before}\n\n- [ ] `);

  const { stockName } = await import("./LabelsPage");
  const kind = code === "fr" ? "étiquette d’adresse" : "Adressetikett";
  expect(stockName("DK-11201 address 29 × 90 mm")).toBe(`DK-11201 · ${kind} 29 × 90 mm`);
  expect(stockName("Custom label 12 mm")).toBe("Custom label 12 mm");

  const { healthText } = await import("./healthText");
  expect(healthText("full in about 3 weeks")).toBe(forecast);
  expect(healthText("certificate expires in 8 days; disk A")).toBe(`${cert}; disk A`);
  expect(healthText("full in about 3 weeks (reported by NAS)")).toBe("full in about 3 weeks (reported by NAS)");
  expect(healthText("certificate expired 8 days")).toBe("certificate expired 8 days");
});
