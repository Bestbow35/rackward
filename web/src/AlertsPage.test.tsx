import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import { alertTextsIn } from "../tools/i18n-read.mjs";
import type { AlertChoices, AlertDTO, AlertTopic, DeviceDTO, HealthDTO } from "./api";

async function french() {
  vi.stubGlobal("localStorage", { getItem: (key: string) => key === "rackward.language" ? "fr" : null });
  vi.stubGlobal("document", { documentElement: {} });
  await import("./i18n");
  vi.unstubAllGlobals();
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

const disk: AlertTopic = {
  id: "disk", label: "A disk is failing", level: "essential", on: true, notify: ["phone"],
  remind_s: 7200, past: 0, rules: ["disk"], missing: "a server or NAS source",
};
const choices: AlertChoices = {
  chosen: true, editable: true, days: 30, targets: [],
  categories: [{
    id: "storage", label: "Disks and storage", help: "Failing disks, broken pools, full storage",
    topics: [disk, { ...disk, id: "disk.early", early_of: "disk", label: "Also early: worn out, too hot, or first errors", on: false }],
  }],
};

it("reads the fixed choice texts and the combined label on an early warning", () => {
  const keys = alertTextsIn(`var Categories = []Category{
    {"storage", "Disks and storage", "About disks"},
  }
  var Topics = []Topic{
    {ID: "disk", Label: "A disk is failing",
      Help: "See the disk", Needs: "a server or NAS source"},
    {ID: "disk.early", EarlyOf: "disk", Label: "Also early: too hot"},
  }`);
  expect(keys).toEqual(["Disks and storage", "About disks", "A disk is failing", "See the disk", "a server or NAS source",
    "Also early: too hot", "A disk is failing: also early: too hot"].map((s) => "alert topic::" + s));
});

it("searches the translated choices with or without accents, leaving the saved switches alone", async () => {
  await french();
  const { localizeChoices, topicLabel } = await import("./alertTopics");
  const { quickSet, search, topicsOf } = await import("./choices");
  const original = structuredClone(choices);
  const local = localizeChoices(choices);
  expect(local.categories[0]!.label).toBe("Disques et stockage");
  expect(topicsOf(local)[0]!.missing).toBe("une source de type serveur ou NAS");
  for (const q of ["défaillance", "defaillance", "surchauffe", "NVMe"]) {
    expect(search(local, q).flatMap((g) => g.topics.map((x) => x.id))).toEqual(["disk", "disk.early"]);
  }
  expect(quickSet(local, "none")).toEqual(quickSet(original, "none"));
  expect(choices).toEqual(original);
  expect(topicLabel("A disk is failing: also early: worn out, too hot, or first errors")).toContain("signes d’usure");
  expect(topicLabel("Unknown wording")).toBe("Unknown wording");
});

it("keeps English without a selected language", async () => {
  const { localizeChoices } = await import("./alertTopics");
  expect(localizeChoices(choices)).toEqual(choices);
});

it("translates tabs and reminders, keeping their durations and notification URLs", async () => {
  await french();
  const { AlertsPage } = await import("./AlertsPage");
  const { UIProvider } = await import("./uiSettings");
  const html = renderToStaticMarkup(
    <UIProvider initial={{ default_page: "alerts", nav: null }} onLoggedOut={() => {}}>
      <AlertsPage onLoggedOut={() => {}} />
    </UIProvider>,
  );
  expect(html).toContain("Événements");
  expect(html).toContain("Choisir les notifications");
  const { every, fromHours } = await import("./howOften");
  expect([every(0), every(5400), every(86400), every(172800)]).toEqual(["jamais", "toutes les 1,5 h", "chaque jour", "tous les 2 jours"]);
  expect(fromHours("1,5")).toBe(5400);
  const { TARGET_SERVICES } = await import("./AlertSetup");
  const ntfy = TARGET_SERVICES.find((x) => x.id === "ntfy")!;
  expect(ntfy.url({})).toEqual({ error: "Saisissez le nom du sujet." });
  expect(ntfy.url({ topic: "demo", server: "https://notify.example" })).toBe("ntfy://notify.example/demo");
});

it("translates repair steps without translating names, commands or raw alert data", async () => {
  await french();
  const { alertFix } = await import("./fix");
  const alert: AlertDTO = { id: 1, rule: "demo", kind: "guest_stopped", subject: "device:demo", summary: "VM demo stopped", state: "root", created_at: "" };
  const vm = { id: "demo", guest_kind: "vm", guest_id: "123", sources: ["proxmox"], parent_id: "host" } as DeviceDTO;
  const host = { id: "host", name: "host-01" } as DeviceDTO;
  const fix = alertFix(alert, { devices: [vm, host] });
  expect(fix.about).toBe(alert.summary);
  expect(fix.steps[0]!.title).toBe("Démarrer");
  expect(fix.steps[0]!.text).toContain("host-01");
  expect(fix.steps[0]!.code).toBe("qm status 123\nqm start 123");
});

it("recognizes stock incident titles while keeping unknown and raw data intact", async () => {
  await french();
  const { incidentTitle, incidentCause } = await import("./incidentText");
  const ups = { key: "health:ups-01", title: "ups-01: 2 health problems", cause: "ups-01 on battery, ups-01 battery low" };
  expect(incidentTitle(ups)).toBe("ups-01 · 2 problèmes de santé");
  expect(incidentCause(ups)).toBe("ups-01 fonctionne sur batterie, batterie faible sur ups-01");
  const login = { key: "login:10.0.0.9", notice: true, title: "5 failed logins from 10.0.0.9 on 2 devices (a, b) in 10 minutes, as demo" };
  expect(incidentTitle(login)).toBe("5 échecs de connexion depuis 10.0.0.9 sur 2 appareils (a, b) en 10 minutes avec les identifiants demo");
  expect(incidentTitle({ ...login, key: "other" })).toBe(login.title);
  expect(incidentTitle({ key: "service:7", title: "app $& {name} down" })).toBe("app $& {name} est indisponible");
  expect(incidentTitle({ key: "service:7", title: "new wording" })).toBe("new wording");
  expect(incidentTitle({ key: "device:hub", title: "Hub probably down" })).toBe("Hub semble indisponible");
  expect(incidentTitle({ key: "backup-job:demo", notice: true, title: "Backup failed: backup job test on demo · E_IO" })).toBe("Échec de la sauvegarde · tâche de sauvegarde « test » sur demo · E_IO");
  expect(incidentTitle({ key: "backup-job:demo", notice: true, title: "Backup failed: backup job test on demo · 1 of 22 guests failed" })).toContain("échec pour 1 invité sur 22");
  expect(incidentTitle({ key: "exposure:demo", notice: true, title: "Reachable from the internet: example (port forward on router)" })).toBe("Accessible depuis Internet · example (redirection de port sur router)");
  expect(incidentCause({ key: "device:hub", title: "VM demo stopped", cause: "reported stopped by lab" })).toBe("arrêt signalé par lab");
  expect(incidentTitle({ key: "ip:10.0.0.9", notice: true, title: "IP conflict: 10.0.0.9 is used by a and b" })).toBe("Conflit d’adresses IP · a et b utilisent 10.0.0.9");
  expect(incidentTitle({ key: "ip:10.0.0.9", notice: true, title: "IP conflict cleared: 10.0.0.9 is no longer shared (a device was removed)" })).toBe("Conflit résolu pour 10.0.0.9 après le retrait d’un appareil");
  expect(incidentCause({ ...ups, cause: "details, including, commas" })).toBe("details, including, commas");
});

it("keeps a faulty component distinct from a temperature warning", async () => {
  await french();
  const { healthFix } = await import("./fix");
  const part: HealthDTO = {
    kind: "sensor", status: "degraded", detail: { type: "part" }, reasons: [], name: "Module A",
    device_id: "demo", device_name: "lab-01", source: "demo", summary: "fault", since: "", read_at: "",
  };
  const steps = healthFix(part);
  expect(steps[0]!.text).toContain("Module A présente un défaut sur lab-01");
  expect(steps[1]!.title).toBe("Réinsérer ou remplacer le composant");
});
