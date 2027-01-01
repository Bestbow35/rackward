import { describe, expect, it } from "vitest";
import type { AlertDTO, DeviceDTO, HealthDTO, MediaDTO, ServiceDTO } from "./api";
import { KIND_TEXT } from "./AlertSetup";
import { goneDevices } from "./Gone";
import { alertFix, diskSpace, fixes, fullest, healthFix, NOTHING_TO_FIX, quote, type Known } from "./fix";

const GiB = 1024 ** 3;
const health = (x: Partial<HealthDTO>): HealthDTO =>
  ({ device_id: "ct", device_name: "media-01", kind: "filesystem", name: "/", status: "warning", summary: "90% full", reasons: ["90% full"], source: "proxmox", since: "", read_at: "", used_pct: 90, detail: { guest: "lxc", vmid: 103, node: "pve-01", used: 7.2 * GiB, total: 8 * GiB, volume: "rootfs", store: "local-zfs", store_avail: 900 * GiB }, ...x }) as HealthDTO;
const alert = (kind: string, subject: string, x: Partial<AlertDTO> = {}): AlertDTO => ({ id: 1, rule: "r", kind, subject, summary: `${kind} ${subject}`, state: "root", created_at: "", ...x });
const device = (x: Partial<DeviceDTO>): DeviceDTO => ({ id: "ct", name: "media-01", kind: "server", status: "up", present: true, sources: ["proxmox"], guest_kind: "lxc", guest_id: "103", parent_id: "pve", ...x }) as DeviceDTO;
const service = (status: string): ServiceDTO => ({ id: 7, name: "HTTP :7878", device_id: "ct", check: { status, target: "http://10.0.0.5:7878" } }) as ServiceDTO;
const known: Known = { health: [health({})], devices: [device({}), device({ id: "pve", name: "pve-01", guest_kind: undefined, guest_id: undefined })], services: [service("down")], media: { apps: [], edges: [], requests: [], stages: [] } };
const code = (s: { code?: string }[]) => s.map((x) => x.code ?? "").join("\n");

describe("alertFix", () => {
  it("leads from a disk alert to the command for that container", () => {
    expect(code(alertFix(alert("health_warning", "health:ct/filesystem//"), known).steps)).toContain("pct resize 103 rootfs +3G");
  });
  it("says when it is fine again, and offers nothing to do", () => {
    const f = alertFix(alert("health_warning", "health:ct/filesystem//"), { ...known, health: [health({ status: "ok", used_pct: 75 })] });
    expect(f.fine).toContain("75%");
    expect(f.steps).toEqual([]);
  });
  it("knows what to do for every kind of alert", () => {
    for (const kind of Object.keys(KIND_TEXT)) {
      const media = kind.startsWith("media_request");
      const subject = kind.startsWith("health") || kind.startsWith("ups") ? "health:ct/filesystem//" : kind === "service_down" ? "service:7" : media ? "request:seerr/1" : kind === "media_stage_down" ? "app:radarr" : "device:nas";
      const m = { ...known.media, requests: [{ key: "seerr/1", stage: "importing", stage_app: "sonarr", stuck: true }] } as unknown as MediaDTO;
      const n = alertFix(alert(kind, subject), { ...known, media: m }).steps.length;
      if (NOTHING_TO_FIX.includes(kind)) expect(n, kind).toBe(0);
      else expect(n, kind).toBeGreaterThan(0);
    }
  });
  it("works before anything is loaded", () => {
    for (const s of ["health:x/disk/sda", "service:1", "device:x", "app:x", "request:x/1", "link:x", ""]) expect(() => alertFix(alert("service_down", s), {})).not.toThrow();
  });
  it("puts a full disk before the log when a service is down", () => {
    const s = alertFix(alert("service_down", "service:7"), known).steps;
    expect(s[0]!.title).toContain("disk is nearly full");
    expect(code(s)).toContain("pct exec 103 -- systemctl --failed");
    expect(alertFix(alert("service_down", "service:7"), { ...known, services: [service("up")] }).fine).toBeTruthy();
  });
  it("starts a stopped VM with qm", () => {
    expect(code(alertFix(alert("guest_stopped", "device:vm"), { devices: [device({ id: "vm", guest_kind: "vm", guest_id: "201", status: "down" })] }).steps)).toContain("qm start 201");
  });
});

describe("a container that is gone", () => {
  const box = (x: Partial<DeviceDTO>) => device({ id: "c1", name: "budget", guest_kind: "container", guest_id: "budget", parent_id: "pve", source: "portainer", sources: ["portainer"], present: false, ...x });
  const steps = (d: DeviceDTO) => alertFix(alert("device_gone", `device:${d.id}`), { devices: [d, ...known.devices!] }).steps;
  it("is looked for on its Docker host, not at a cable", () => {
    const s = steps(box({}));
    expect(code(s)).toContain("docker ps -a --filter 'name=^/budget$'");
    expect(s.map((x) => x.title + x.text).join()).not.toMatch(/power|PoE|cable/i);
    expect(s.at(-1)!.text).toContain("I removed it");
    expect(code(steps(box({ source: "kubernetes" })))).not.toContain("docker");
  });
  it("can be removed from the alert while it is gone", () => {
    const a = [alert("device_gone", "device:c1"), alert("device_gone", "device:c1"), alert("device_gone", "device:c2", { recovered_at: "2026-12-27T10:00:00Z" }), alert("device_down", "device:c3")];
    expect(goneDevices(a)).toEqual(["c1"]);
  });
});

describe("fixes", () => {
  it("says the same advice once for many stuck requests", () => {
    const requests = [1, 2, 3].map((id) => ({ key: `seerr/${id}`, stage: "importing", stage_app: "sonarr", stuck: true, reason: id === 3 ? "Permission denied" : "import blocked: not an upgrade" }));
    const f = fixes([1, 2, 3].map((id) => alert("media_request_stuck", `request:seerr/${id}`, { id })), { media: { ...known.media, requests } as unknown as MediaDTO });
    expect(f.map((x) => x.more.length)).toEqual([1, 0]);
  });
  it("recognises what Sonarr really says", () => {
    const title = (reason: string, stage = "importing") => alertFix(alert("media_request_stuck", "request:s/1"), { media: { ...known.media, requests: [{ key: "s/1", stage, stage_app: "sonarr", stuck: true, reason }] } as unknown as MediaDTO }).steps[0]!.title;
    expect(title("importing for 6 h: Caution: Found executable file with extension: '.exe'")).toBe("Remove it and block it");
    expect(title("importing for 6 h: Caution: Found potentially dangerous file with extension: .zipx")).toBe("Remove it and block it");
    expect(title("import blocked: Found matching series via grab history, but release was matched to series by ID. Automatic import is not possible.")).toBe("Import it by hand");
    expect(title("importing for 6 h: Not a Custom Format upgrade for existing episode file(s).")).toBe("Remove it from the queue");
    expect(title("importing for 6 h: Invalid video file, unsupported extension: ''")).toBe("Look at what was downloaded");
    expect(title("downloading for 37 days: stalled: nobody is sending it", "downloading")).toBe("Try another release");
    expect(title("searching for 53 days", "searching")).toBe("See what there is");
  });
  it("looks at the cause, not at what it took down", () => {
    expect(fixes([alert("service_down", "service:7"), alert("service_down", "service:8", { state: "suppressed" })], known)).toHaveLength(1);
  });
});

describe("healthFix", () => {
  it("names the pool and only offers ZFS commands for ZFS", () => {
    const p = { kind: "pool" as const, name: "tank", status: "degraded" as const, reasons: ["pool DEGRADED"], used_pct: 40 };
    expect(code(healthFix(health({ ...p, source: "truenas" })))).toContain("sudo zpool status -v tank");
    expect(code(healthFix(health({ ...p, source: "synology" })))).toBe("");
  });
  it("has something for every kind that can warn", () => {
    for (const kind of ["pool", "disk", "storage", "filesystem", "backup", "cert", "gateway", "vpn", "vpn_key", "container", "dns", "ups", "battery", "sensor", "psu", "restart", "printer"] as const) {
      expect(healthFix(health({ kind })).length, kind).toBeGreaterThan(0);
      expect(healthFix(health({ kind, status: "ok", detail: {} })), kind).toEqual([]);
    }
  });
  it("starts a stopped print queue, replaces what is low, else looks at the printer", () => {
    const p = (reasons: string[]) => healthFix(health({ kind: "printer", name: "printer", reasons, summary: reasons.join("; "), detail: { queues: ["office", "labels"] } }));
    expect(code(p(["queue is stopped"]))).toBe("cupsenable office\ncupsenable labels");
    const low = p(["Black Toner is low"]);
    expect(low.map((s) => s.title)).toEqual(["Replace what is low"]);
    expect(low[0]!.text).toContain("Black Toner is low");
    expect(p(["queue is stopped", "Black Toner is low"])).toHaveLength(2);
    expect(p(["media jam"]).map((s) => s.title)).toEqual(["Look at the printer"]);
    const off = p(["offline"]);
    expect(off.map((s) => s.title)).toEqual(["Switch the printer on"]);
    expect(off[0]!.text).toContain("cable");
    expect(p(["offline", "media jam"]).map((s) => s.title)).toEqual(["Switch the printer on", "Look at the printer"]);
  });
  it("knows a supply from paper in the printer's own words, and keeps the rest", () => {
    const titles = (...reasons: string[]) => healthFix(health({ kind: "printer", reasons, detail: {} })).map((s) => s.title);
    for (const r of ["toner low", "toner empty", "marker supply low", "marker supply empty", "ink low", "developer low", "Black Toner is low"]) expect(titles(r), r).toEqual(["Replace what is low"]);
    for (const r of ["media empty", "media low"]) expect(titles(r), r).toEqual(["Look at the printer"]);
    expect(titles("Black Toner is low", "media jam")).toEqual(["Replace what is low", "Look at the printer"]);
    const both = healthFix(health({ kind: "printer", reasons: ["toner empty", "media jam"], detail: {} }));
    expect(both[0]!.text).not.toContain("media jam");
    expect(both[1]!.text).not.toContain("toner");
  });
  it("speaks of the app the machine signs in with", () => {
    const steps = (source: string, name: string) => JSON.stringify(healthFix(health({ kind: "vpn_key", name, source })));
    expect(steps("netbird", "desk")).toContain("netbird up");
    expect(steps("netbird", "desk") + steps("netbird", "Rackward's API key")).not.toMatch(/tailscale|headscale/i);
    expect(steps("headscale", "desk")).toContain("tailscale up");
  });
  it("quotes names for the shell", () => {
    expect(quote("tank")).toBe("tank");
    expect(quote("a b; rm -rf /")).toBe("'a b; rm -rf /'");
    expect(quote("-x")).toBe("'-x'");
  });
});

describe("disk space", () => {
  const pool = health({ device_id: "ct", kind: "pool", name: "tank", used_pct: 95 });
  it("shows a guest's own disk before a pool", () => {
    expect(fullest("ct", [pool, health({ used_pct: 20 })])!.used_pct).toBe(20);
    expect(fullest("ct", [pool])!.name).toBe("tank");
    expect(fullest("other", [pool])).toBeUndefined();
  });
  it("lists the fullest first and what can't be seen last", () => {
    const unseen = health({ status: "unknown", used_pct: undefined, name: "disks" });
    expect(diskSpace([unseen, health({ used_pct: 20 }), pool, health({ kind: "cert" })]).map((x) => x.used_pct)).toEqual([95, 20, undefined]);
  });
  it("puts what will be full soon first, by date (decision 0133)", () => {
    const soon = (used_pct: number, full_at: string, in_: string) => health({ kind: "storage", used_pct, full_at, full_in: in_, reasons: [in_] });
    const later = health({ kind: "pool", used_pct: 59, status: "ok", reasons: [], full_at: "2027-08-20T00:00:00Z", full_in: "full in about 8 months" });
    const list = [health({ used_pct: 90 }), soon(64, "2027-01-18T00:00:00Z", "full in about 3 weeks"), later, soon(30, "2026-12-30T00:00:00Z", "full in about 4 days")];
    expect(diskSpace(list).map((x) => x.used_pct)).toEqual([30, 64, 90, 59]);
  });
  it("says how to make room for what will be full soon", () => {
    const soon = { used_pct: 64, summary: "full in about 3 weeks", reasons: ["full in about 3 weeks"] };
    expect(code(healthFix(health({ ...soon, kind: "storage", name: "nas-backups" })))).toContain("pvesm list nas-backups");
    expect(code(healthFix(health({ ...soon, detail: { guest: "lxc", vmid: 103, node: "pve-01", used: 12 * GiB, total: 32 * GiB, volume: "rootfs" } })))).toContain("pct resize 103 rootfs +8G");
  });
});
