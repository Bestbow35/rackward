import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import type { CheckDTO, UncheckedDTO } from "./api";

// Load the actual chosen catalog, including strings read when a module first loads.
async function french() {
  vi.stubGlobal("localStorage", { getItem: (key: string) => key === "rackward.language" ? "fr" : null });
  vi.stubGlobal("document", { documentElement: {} });
  await import("./i18n");
  vi.unstubAllGlobals();
  return import("./ServicesPage");
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

const check: CheckDTO = {
  kind: "http", target: "https://app.example/", interval_s: 30, timeout_s: 5, enabled: true, insecure: false,
  manual: false, status: "up", fails: 0, since: null, last_ts: null, last_ok: true, last_latency_ms: null,
};

it("translates the filters and windows without changing the configuration examples", async () => {
  const { ServicesPage, ChecksOffNote } = await french();
  const { UIProvider } = await import("./uiSettings");
  const html = renderToStaticMarkup(
    <UIProvider initial={{ default_page: "services", nav: null }} onLoggedOut={() => {}}>
      <ServicesPage onLoggedOut={() => {}} />
      <ChecksOffNote />
    </UIProvider>,
  );
  expect(html).toContain('aria-label="Filtrer les services"');
  expect(html).toContain("Hors ligne uniquement");
  for (const label of ["24 h", "7 j", "30 j"]) expect(html).toContain(`>${label}</button>`);
  expect(html).toContain("<code>services.checks: false</code>");
  expect(html).toContain("<code>true</code>");
});

it("distinguishes a failed check from an outage and a missing device", async () => {
  const { statusText } = await french();
  expect(statusText({ ...check, fails: 1 })).toBe("en ligne, 1 échec");
  expect(statusText({ ...check, status: "unknown", fails: 2 })).toBe("contrôle en cours (2 échecs)");
  expect(statusText({ ...check, status: "down" })).toBe("hors ligne");
  expect(statusText(check, false)).toBe("en pause (appareil absent)");
});

it("localizes uptime tooltips, including periods with no checks", async () => {
  const { UptimeBars, fmtPct } = await french();
  const html = renderToStaticMarkup(<UptimeBars window="7d" bars={[
    { start: "2026-03-01T10:00:00Z", ok: 3, fail: 1, pct: 75 },
    { start: "2026-03-01T11:00:00Z", ok: 0, fail: 0, pct: null },
  ]} />);
  expect(html).toContain('aria-label="disponibilité sur 7 j"');
  expect(html).toContain("75,0 % (3 réussites, 1 échec)");
  expect(html).toContain("aucun contrôle");
  expect([fmtPct(null), fmtPct(99.01), fmtPct(99.99), fmtPct(100)]).toEqual(["—", "99,01 %", "99,9+ %", "100 %"]);
});

it("keeps the names and port numbers of unchecked containers", async () => {
  await french();
  const { Unchecked } = await import("./UncheckedList");
  const list: UncheckedDTO[] = [
    { device_id: "a", name: "app-alpha", reason: "looking", ports: [80, 443], added: [{ port: 8080, looking: true }] },
    { device_id: "b", name: "app-beta", reason: "no_ports" },
  ];
  const html = renderToStaticMarkup(<Unchecked list={list} filter="ALPHA" canAdd onChanged={() => {}} />);
  expect(html).toContain("1 conteneur actif sans contrôle");
  expect(html).toContain("Rackward examine le port que vous avez ajouté.");
  expect(html).toContain("app-alpha");
  expect(html).not.toContain("app-beta");
  expect(html).toContain("ports 80, 443");
  expect(html).toContain("analyse du port 8080…");
  expect(html).toContain('aria-label="Retirer le port 8080"');
});

it("keeps the English fallback and percentage thresholds", async () => {
  const { fmtPct, statusText } = await import("./ServicesPage");
  expect(statusText({ ...check, fails: 2 })).toBe("up, 2 failed");
  expect([fmtPct(98.35), fmtPct(99), fmtPct(99.95), fmtPct(100)]).toEqual(["98.3%", "99.00%", "99.9+%", "100%"]);
});

it("translates known check results without rewriting codes, targets or raw diagnostics", async () => {
  const { checkDetail } = await french();
  expect(checkDetail("connected")).toBe("connecté");
  expect(checkDetail("connection refused")).toBe("connexion refusée");
  expect(checkDetail("timeout after 5s")).toBe("délai dépassé après 5s");
  expect(checkDetail("HTTP 502 (expected 200-499)")).toBe("HTTP 502 (code attendu : 200-499)");
  expect(checkDetail("HTTP 204")).toBe("HTTP 204");
  expect(checkDetail("DNS: app.example: NXDOMAIN")).toBe("DNS: app.example: NXDOMAIN");
  expect(checkDetail("TLS certificate not trusted: x509: app.example")).toContain("x509: app.example");
});
