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
