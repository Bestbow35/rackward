// Management controllers (decision 0019): which device is whose iLO / iDRAC /
// IPMI. The user says so; these helpers only name and rank the choices.
import type { BMCHost, RackItem, TopoNode } from "./api";
import { gearLibrary, gearOf, isGear, sockets } from "./gear";
import { presetFor, type Preset } from "./hardware";
import { t } from "./i18n";

/** What a vendor calls its controller: "iDRAC", "iLO", "IPMI"… ("BMC" if unknown). */
export function bmcKind(...hints: (string | undefined)[]): string {
  const s = hints.filter(Boolean).join(" ").toLowerCase();
  if (/dell|idrac|poweredge/.test(s)) return "iDRAC";
  if (/hewlett|\bhpe?\b|\bilo\b|proliant|\bdl\d{3}|\bml\d{3}/.test(s)) return "iLO";
  if (/lenovo|xclarity|\bxcc\b|thinksystem|\bimm\b/.test(s)) return "XClarity";
  if (/cisco|cimc|\bucs/.test(s)) return "CIMC";
  if (/super ?micro|ipmi|asrock|gigabyte|\basus/.test(s)) return "IPMI";
  return "BMC";
}

/** A vendor family, to match a server with its controller ("Dell Inc." ~ "Dell"). */
function family(v?: string): string {
  const s = (v ?? "").toLowerCase();
  if (/dell/.test(s)) return "dell";
  if (/hewlett|\bhpe?\b/.test(s)) return "hpe";
  if (/super ?micro/.test(s)) return "supermicro";
  if (/lenovo|\bibm\b/.test(s)) return "lenovo";
  if (/cisco/.test(s)) return "cisco";
  return s.split(/\s+/)[0] ?? "";
}

const bmcName = /idrac|\bilo\b|ipmi|\bbmc\b|\bxcc\b|\bimm\b|cimc|-mgmt|oob/i;
const serverKinds = new Set(["server", "nas"]);

/** The name of a controller's host as people say it. */
export function hostName(h: BMCHost): string {
  if (h.name) return h.name;
  if (h.item_kind) return presetFor(h.item_kind as RackItem["kind"], h.item_preset ?? "", 2).name;
  return t("a server");
}

/** The kind of controller this is, from its host and itself. */
export function controllerKind(h: BMCHost | undefined, self?: { vendor?: string; name?: string }): string {
  return bmcKind(h?.vendor, h?.item_preset, h?.name, self?.vendor, self?.name);
}

/** Devices that could be a host's controller, likeliest first; `suggested` is a strong match. */
export function controllerCandidates(host: { id?: string; vendor?: string; name?: string; model?: string; preset?: string }, nodes: TopoNode[]) {
  const fam = family(host.vendor || host.model || host.preset || host.name);
  return nodes
    .filter((n) => n.id !== host.id && !n.bmc && (!n.bmc_of || n.bmc_of.device_id === host.id))
    .filter((n) => !["switch", "router", "ap", "unmanaged"].includes(n.kind))
    .map((n) => {
      let score = 0;
      if (bmcName.test(`${n.name} ${n.model ?? ""}`)) score += 3;
      if (fam && family(n.vendor) === fam) score += 2;
      if (n.kind === "client" || n.kind === "other") score += 1;
      if (serverKinds.has(n.kind)) score -= 2;
      return { n, score, suggested: score >= 2 };
    })
    .sort((a, b) => b.score - a.score || a.n.name.localeCompare(b.n.name, undefined, { numeric: true }));
}

export type HostChoice = { key: string; label: string; host: { host_device_id: string } | { host_item_id: number }; suggested: boolean };

/** Machines a controller could belong to: server devices, and server rack items not linked to a device. */
export function hostCandidates(ctl: TopoNode | { id: string; vendor?: string; name?: string }, nodes: TopoNode[], items: RackItem[], rackName: (it: RackItem) => string): HostChoice[] {
  const fam = family(ctl.vendor);
  const out: HostChoice[] = [];
  for (const n of nodes) {
    if (n.id === ctl.id || n.bmc_of) continue;
    if (n.bmc && n.bmc.device_id !== ctl.id) continue; // already has one
    if (!serverKinds.has(n.kind) && !(n.kind === "other" && family(n.vendor) === fam)) continue;
    out.push({ key: `d:${n.id}`, label: `${n.name}${n.model_name || n.model ? ` · ${n.model_name || n.model}` : ""}`, host: { host_device_id: n.id }, suggested: !!fam && family(n.vendor) === fam });
  }
  for (const it of items) {
    if (it.device_id || !["server", "storage", "computer"].includes(it.kind)) continue;
    const exact = gearOf(it, undefined, gearLibrary());
    if (exact && !hasMgmtPort(exact)) continue;
    const p = presetFor(it.kind, it.preset ?? "", it.height);
    const name = it.label || it.model || (p.vendor ? `${p.vendor} ${p.name}` : p.name);
    out.push({
      key: `i:${it.id}`,
      label: t("{name} · {rack}, not on the network", { name, rack: rackName(it) }),
      host: { host_item_id: it.id },
      suggested: !!fam && family(`${p.vendor ?? ""} ${it.model ?? ""} ${it.preset ?? ""}`) === fam,
    });
  }
  return out.sort((a, b) => Number(b.suggested) - Number(a.suggested) || a.label.localeCompare(b.label, undefined, { numeric: true }));
}

/** An exact model says whether it has a management port (a disk shelf has none); else server-like looks do. */
export const hasMgmtPort = (p: Preset) => (isGear(p) ? sockets(p.faces).some((s) => s.key === "bmc") : ["server", "blade", "pc"].includes(p.look.t));

/** Whether a device could be some server's management controller: made by a server maker, and not something of theirs that
 *  is known to be network gear (a Cisco switch, access point or wireless controller; an HPE switch). */
export const maybeBmc = (d: { kind: string; vendor?: string; model?: string }) =>
  /dell|hewlett|\bhpe?\b|super ?micro|lenovo|cisco/i.test(d.vendor ?? "") &&
  !["switch", "router", "ap"].includes(d.kind) &&
  !/^(C9800|AIR-|IP Phone)/i.test(d.model ?? "");
