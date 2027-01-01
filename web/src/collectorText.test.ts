import { afterEach, describe, expect, it, vi } from "vitest";
import { collectorText } from "./collectorText";
import { setCatalogForTest } from "./i18n";

afterEach(() => setCatalogForTest({}));

const unchanged = (text: string) => text;

describe("collector diagnostics", () => {
  it.each([
    "not read: storage: SYNO.Storage.CGI.Storage: DSM error 105 (this user isn't allowed to read it): disks, pools and volumes need the user in the administrators group (setup guide §6b)",
    "synology login: the account is disabled (DSM error 401)",
    "synology login: refused (DSM error 799)",
    "docker: containers: not allowed (CONTAINERS=1)",
    "pihole: version: login refused (check the password or app password)",
    "node pve-2: network not read",
    "NAS: Docker has 4 containers, but this login may see none of them",
    "portainer: environments: HTTP 403 (check the access token)",
  ])("keeps English without a translation for %s", (text) => {
    expect(collectorText(text, unchanged)).toBe(text);
  });

  it("uses the DSM reason, preserves the code and never treats it as an HTTP status", () => {
    setCatalogForTest({
      "synology login: {reason} (DSM error {code})": "DSM {code} — {reason}",
      "the account is disabled": "Konto deaktiviert",
      "refused": "abgelehnt",
    });
    const detail = vi.fn(unchanged);
    expect(collectorText("synology login: the account is disabled (DSM error 401)", detail)).toBe("DSM 401 — Konto deaktiviert");
    expect(collectorText("synology login: refused (DSM error 799)", detail)).toBe("DSM 799 — abgelehnt");
    expect(collectorText("synology login: new detail (DSM error 401)", detail)).toBe("DSM 401 — new detail");
    expect(detail).not.toHaveBeenCalled();
  });

  it("keeps the affected API, permissions and guide reference in a nested warning", () => {
    setCatalogForTest({
      "not read: {error}": "Lecture impossible — {error}",
      "{api}: DSM error {code} ({reason})": "{api} — erreur DSM {code} ({reason})",
      "this user isn't allowed to read it": "lecture interdite",
      "{message}: disks, pools and volumes need the user in the administrators group (setup guide §6b)": "{message} — groupe administrators requis (§6b)",
    });
    const warning = "not read: storage: SYNO.Storage.CGI.Storage: DSM error 160 (this user isn't allowed to read it): disks, pools and volumes need the user in the administrators group (setup guide §6b)";
    expect(collectorText(warning, unchanged)).toBe("Lecture impossible — storage: SYNO.Storage.CGI.Storage — erreur DSM 160 (lecture interdite) — groupe administrators requis (§6b)");
  });

  it.each([
    ["not read: status.json: ", "status.json: "],
    ["guest config not read: qemu/101: ", "qemu/101: "],
    ["dataset sizes not read: ", ""],
    ["apps not read: ", ""],
    ["backups not read: ", ""],
    ["synology login: ", ""],
  ])("passes only the cause to the connection translator for %s", (prefix, name) => {
    setCatalogForTest({ [prefix.slice(0, prefix.length - name.length) + "{error}"]: "Fehler — {error}" });
    const detail = vi.fn(() => "Zugriff verweigert");
    expect(collectorText(prefix + "HTTP 403", detail)).toBe("Fehler — " + name + "Zugriff verweigert");
    expect(detail).toHaveBeenCalledExactlyOnceWith("HTTP 403");
  });

  it("keeps Docker proxy settings and counts without interpreting host names", () => {
    setCatalogForTest({
      "containers: {error}": "Conteneurs — {error}",
      "not allowed ({hint})": "accès refusé ({hint})",
      "{name}: Docker has {n} containers, but this login may see none of them": { one: "{name} — {n} conteneur", other: "{name} — {n} conteneurs" },
    });
    expect(collectorText("docker: containers: not allowed (CONTAINERS=1)", unchanged)).toBe("docker: Conteneurs — accès refusé (CONTAINERS=1)");
    expect(collectorText("$& {n}: Docker has 1 containers, but this login may see none of them", unchanged)).toBe("$& {n} — 1 conteneur");
    expect(collectorText("nas: Docker has 2 containers, but this login may see none of them", unchanged)).toBe("nas — 2 conteneurs");
  });

  it("recognises exact login hints even behind a product prefix", () => {
    setCatalogForTest({
      "pihole: version: {error}": "Pi-hole-Version — {error}",
      "collector::login refused (check the password or app password)": "Passwort prüfen",
      "collector::login: API key refused (check it, and that its user is enabled)": "Schlüssel und Konto prüfen",
    });
    expect(collectorText("pihole: version: login refused (check the password or app password)", unchanged)).toBe("Pi-hole-Version — Passwort prüfen");
    expect(collectorText("login: API key refused (check it, and that its user is enabled)", unchanged)).toBe("Schlüssel und Konto prüfen");
  });

  it.each([
    "not allowed (custom policy)",
    "device says: not read: storage",
    "node home: network not read by user",
    "unifi account is_super=false: custom message",
    "login refused (check the password or app password) — custom",
    "the account is disabled",
    "",
  ])("leaves unrecognised text untouched without delegating it: %s", (text) => {
    const detail = vi.fn(unchanged);
    expect(collectorText(text, detail)).toBe(text);
    expect(detail).not.toHaveBeenCalled();
  });
});
