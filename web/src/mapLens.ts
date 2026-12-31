// What the map can point out (decision 0112), worked out from what the other
// pages already read: a device's way to the router, what has a problem, what
// goes down with a device, and which cables carry a VLAN. Pure: Topology.tsx
// fetches and draws.

import type { DeviceDTO, HealthDTO, Impact, IncidentDTO, IPAMReport, ServiceDTO, TopoLink, TopoNode, Topology } from "./api";
import { tn, tr } from "./i18n";
import type { Join } from "./layout";
import { zonesOf } from "./mapZones";
import { healthWord, noDataText, statusOf } from "./status";
import { sinceText } from "./time";

/** Something the map is showing: these devices and cables stand out, the rest is faded. */
export interface View {
  /** Per device on the map: what is said on its card ("" = nothing, it only stays lit). */
  nodes: Map<string, Mark>;
  /** Link IDs that stay lit, and how. */
  links: Map<string, Tone>;
}
export type Tone = "bad" | "warn" | "on";
export interface Mark {
  tone: Tone;
  note: string;
}

/** A device's way to the nearest router over cables, Wi-Fi and USB, itself and the router included, and what it is
 * joined to directly. */
export function pathToRouter(id: string, nodes: TopoNode[], joins: Join[]): { path: string[]; near: Set<string> } {
  const next = new Map<string, string[]>();
  for (const j of joins)
    for (const [p, q] of [
      [j.a.device_id, j.b.device_id],
      [j.b.device_id, j.a.device_id],
    ] as const)
      next.set(p, [...(next.get(p) ?? []), q]);
  const routers = new Set(nodes.filter((n) => n.kind === "router").map((n) => n.id));
  const near = new Set([id, ...(next.get(id) ?? [])]);
  const from = new Map<string, string>([[id, ""]]);
  const queue = [id];
  for (let i = 0; i < queue.length; i++) {
    const at = queue[i]!;
    if (routers.has(at)) {
      const path: string[] = [];
      for (let x = at; x; x = from.get(x)!) path.push(x);
      return { path: path.reverse(), near };
    }
    for (const n of next.get(at) ?? []) if (!from.has(n)) (from.set(n, at), queue.push(n));
  }
  return { path: [id], near };
}

/** Where a device is plugged in on its way to the router. */
export interface Uplink {
  on: string; // the device at the other end
  ports: string[]; // that device's ports, one per cable
}

/** Per device, the cables to the neighbour that leads to a router (or, without one, to the device with the most
 * cables). A router has none. */
export function uplinks(nodes: TopoNode[], links: TopoLink[]): Map<string, Uplink> {
  const next = new Map<string, { to: string; port: string }[]>();
  for (const l of links)
    for (const [me, it] of [[l.a, l.b], [l.b, l.a]] as const) {
      const list = next.get(me.device_id) ?? [];
      list.push({ to: it.device_id, port: me.label || me.interface });
      next.set(me.device_id, list);
    }
  const out = new Map<string, Uplink>();
  const seen = new Set<string>();
  const start = (ids: string[]) => {
    ids.forEach((id) => seen.add(id));
    for (let i = 0; i < ids.length; i++) {
      const at = ids[i]!;
      for (const { to, port } of next.get(at) ?? []) {
        const u = out.get(to);
        if (u?.on === at) u.ports.push(port);
        else if (!seen.has(to)) (seen.add(to), ids.push(to), out.set(to, { on: at, ports: [port] }));
      }
    }
  };
  start(nodes.filter((n) => n.kind === "router").map((n) => n.id));
  for (const n of [...nodes].sort((a, b) => (next.get(b.id)?.length ?? 0) - (next.get(a.id)?.length ?? 0))) if (!seen.has(n.id)) start([n.id]);
  return out;
}

/** A port as it is printed beside a socket: "Port 12" → "12", "sfp-sfpplus3" → "3". */
export function portTag(ports: string[]): string {
  const first = ports.find(Boolean);
  if (!first) return "";
  const short = first.replace(/^(port|ether|eth|eno|ens|enp|em|nic|sfp-sfpplus|sfpplus|sfp|lan|ge-0\/0\/|xe-0\/0\/)\s*(?=\d)/i, "").replace(/\s*\(.*\)$/, "");
  return `${short.length > 6 ? `${short.slice(0, 5)}…` : short}${ports.length > 1 ? `+${ports.length - 1}` : ""}`;
}

/** Where a device is on the map: itself, or the host its guest or container runs on. "" = nowhere. */
export function onMap(nodes: TopoNode[], devices: DeviceDTO[]): (id: string | undefined) => string {
  const here = new Set(nodes.map((n) => n.id));
  const parent = new Map(devices.map((d) => [d.id, d.parent_id]));
  return (id) => {
    const seen = new Set<string>();
    for (let x = id; x && !seen.has(x); x = parent.get(x)) {
      if (here.has(x)) return x;
      seen.add(x);
    }
    return "";
  };
}

/** Something on the map that needs a look. */
export interface Problem {
  key: string;
  nodes: string[]; // the device it's on; a cable's two ends
  links: string[];
  level: "down" | "warn";
  title: string; // the device, or the cable
  lines: string[]; // what is wrong with it
  alerts: number; // open alerts among them
  source?: string; // it is about every device this source reported (nodes), not about one
}

/** Everything on the map with a problem, the worst first: devices and cables that are down, health that isn't ok, and
 * open alerts (one about a guest or a service is on its host). */
export function problemsOf(t: Topology, incidents: IncidentDTO[], devices: DeviceDTO[], services: ServiceDTO[], health: HealthDTO[]): Problem[] {
  const at = onMap(t.nodes, devices);
  const byId = new Map(t.nodes.map((n) => [n.id, n]));
  const host = new Map(services.map((s) => [s.id, s.device_id]));
  const nameOf = (id: string) => byId.get(id)?.name || byId.get(id)?.mgmt_ip || tr("a device");
  const out = new Map<string, Problem>();
  const on = (n: string): Problem => {
    let p = out.get(n);
    if (!p) out.set(n, (p = { key: n, nodes: [n], links: [], level: "warn", title: nameOf(n), lines: [], alerts: 0 }));
    return p;
  };
  const cable = (l: TopoLink): Problem => {
    let p = out.get(l.id);
    if (!p) {
      const end = (e: TopoLink["a"]) => [nameOf(e.device_id), e.label || e.interface].filter(Boolean).join(" ");
      p = { key: l.id, nodes: [l.a.device_id, l.b.device_id], links: [l.id], level: "down", title: `${end(l.a)} ↔ ${end(l.b)}`, lines: [], alerts: 0 };
      out.set(l.id, p);
    }
    return p;
  };
  const down = (n: TopoNode) => n.present && n.status === "down" && !n.wifi_only;
  // The cables of a device that is down are down with it: one problem, not one each.
  const broken = (l: TopoLink): Problem => {
    const dead = [l.a, l.b].find((e) => byId.has(e.device_id) && down(byId.get(e.device_id)!));
    return dead ? on(dead.device_id) : cable(l);
  };
  for (const i of incidents) {
    if (i.notice || i.warning || i.state === "resolved") continue; // a warning shows as the health it is about
    const link = i.link_id && t.links.find((l) => l.id === i.link_id);
    // One about a cable that is back up is on its way out: it isn't a cable that is down.
    const p = link ? (link.status === "down" ? broken(link) : on(link.a.device_id)) : at(i.device_id ?? (i.service_id === undefined ? undefined : host.get(i.service_id)));
    if (!p) continue;
    const q = typeof p === "string" ? on(p) : p;
    q.lines.push(i.title);
    q.alerts++;
  }
  for (const n of t.nodes) {
    if (down(n)) {
      const p = on(n.id);
      p.level = "down";
      if (p.alerts === 0) p.lines.unshift(tr("not answering"));
    }
    const h = n.health;
    if (h && h.degraded + h.warning > 0) {
      const bad = health.filter((x) => x.device_id === n.id && (x.status === "degraded" || x.status === "warning"));
      on(n.id).lines.push(...(bad.length > 0 ? bad.map((x) => (x.summary ? `${x.name}: ${x.summary}` : `${x.name}: ${healthWord(x.status)}`)) : [tn(h.degraded + h.warning, "{n} health warning", "{n} health warnings")]));
    }
  }
  // A source that stopped answering: one problem, however many devices it reported.
  const silent = new Map<string, TopoNode[]>();
  for (const n of t.nodes) if (n.no_data && !n.wifi_only && statusOf(n) === "nodata") silent.set(n.no_data.source, [...(silent.get(n.no_data.source) ?? []), n]);
  for (const [source, ns] of silent) {
    if (ns.length === 1) on(ns[0]!.id).lines.push(noDataText(ns[0]!));
    else {
      const since = ns.map((n) => n.no_data!.since).sort()[0]!;
      const lines = [tr("{n} devices show what it last said, at {when}", { n: ns.length, when: sinceText(since) })];
      out.set(`source:${source}`, { key: `source:${source}`, nodes: ns.map((n) => n.id), links: [], level: "warn", title: tr("{name} doesn't answer", { name: source }), lines, alerts: 0, source });
    }
  }
  for (const l of t.links) {
    if (l.status !== "down") continue;
    const p = broken(l);
    if (p.lines.length === 0) p.lines.push(tr("cable down"));
  }
  const rank = (p: Problem) => (p.level === "down" ? 0 : 1);
  return [...out.values()].sort((a, b) => rank(a) - rank(b) || a.title.localeCompare(b.title, undefined, { numeric: true }));
}

export function problemView(ps: Problem[]): View {
  const nodes = new Map<string, Mark>();
  const links = new Map<string, Tone>();
  for (const p of ps) {
    const tone: Tone = p.level === "down" ? "bad" : "warn";
    for (const l of p.links) links.set(l, tone);
    if (p.links.length > 0) for (const n of p.nodes) nodes.has(n) || nodes.set(n, { tone: "on", note: "" });
    else {
      const note = p.source ? tr("no data") : p.lines.length === 1 ? p.lines[0]! : tn(p.lines.length, "{n} problem", "{n} problems");
      for (const n of p.nodes) if ((nodes.get(n)?.tone ?? "on") === "on") nodes.set(n, { tone, note });
    }
  }
  return { nodes, links };
}

/** The devices in no zone. Those on Wi-Fi only go with their access point (decision 0191), so they aren't listed, and
 * neither is one drawn inside another's card (`within`). */
export function unzoned(t: Topology, within: ReadonlyMap<string, string>): TopoNode[] {
  const assigned = new Set(zonesOf(t)?.flatMap((z) => z.members));
  return t.nodes.filter((n) => !n.wifi_only && !assigned.has(n.id) && !within.has(n.id));
}

export const unzonedView = (nodes: TopoNode[]): View => ({ nodes: new Map(nodes.map((n) => [n.id, { tone: "on", note: "" }])), links: new Map() });

/** What goes down with a device, on the map. A guest or a service is counted on its host. */
export function impactView(im: Impact, subject: string, t: Topology, devices: DeviceDTO[]): View {
  const at = onMap(t.nodes, devices);
  const here = new Set(t.nodes.map((n) => n.id));
  const nodes = new Map<string, Mark>();
  const guests = new Map<string, number>();
  for (const d of im.devices) {
    if (here.has(d.id)) nodes.set(d.id, { tone: "bad", note: d.reason === "power" ? tr("loses power") : d.reason === "runs_on" ? tr("stops") : d.reason === "attached" ? tr("goes with it") : tr("cut off") });
    else if (at(d.id)) guests.set(at(d.id), (guests.get(at(d.id)) ?? 0) + 1);
  }
  for (const d of im.degraded) if (here.has(d.id) && !nodes.has(d.id)) nodes.set(d.id, { tone: "warn", note: tr("loses a spare") });
  for (const [id, n] of guests) {
    const m = nodes.get(id);
    if (m) m.note += ` +${tn(n, "{n} guest", "{n} guests")}`;
    else if (id !== subject) nodes.set(id, { tone: "warn", note: tn(n, "{n} guest stop", "{n} guests stop") });
  }
  if (here.has(subject)) nodes.set(subject, { tone: "bad", note: guests.has(subject) ? `${tr("goes down")} +${tn(guests.get(subject)!, "{n} guest", "{n} guests")}` : tr("goes down") });
  const links = new Map<string, Tone>();
  // A cable is lost when what it hangs from is: the subject, or a device cut off with it.
  for (const l of t.links) {
    const [a, b] = [nodes.get(l.a.device_id), nodes.get(l.b.device_id)];
    if (a?.tone === "bad" && b?.tone === "bad") links.set(l.id, "bad");
    else if ((l.a.device_id === subject && b) || (l.b.device_id === subject && a)) links.set(l.id, "warn");
  }
  return { nodes, links };
}

export type Tag = "tagged" | "untagged";

/** What a port does with VLAN v: undefined = nothing is known about the port, "" = it doesn't carry it. */
export type PortVLAN = (device: string, iface: string, bond: string | undefined, v: number) => Tag | "" | undefined;

export function portVLANs(r: IPAMReport): PortVLAN {
  const ports = new Map(r.switches.flatMap((s) => s.ports.map((p) => [`${s.id}/${p.name}`, p] as const)));
  return (device, iface, bond, v) => {
    const p = ports.get(`${device}/${iface}`) ?? (bond ? ports.get(`${device}/${bond}`) : undefined);
    if (!p) return undefined;
    return p.native === v ? "untagged" : p.all || p.tagged?.includes(v) ? "tagged" : "";
  };
}

export interface VLANView extends View {
  /** Per link, what each end that reports VLANs does with it. */
  tags: Map<string, { a: Tag | "" | undefined; b: Tag | "" | undefined }>;
  /** Cables where one end carries the VLAN and the other says it doesn't. */
  oneSided: TopoLink[];
}

/** The cables that carry VLAN v and the devices on it: those at a cable's end, or with an address in it. */
export function vlanView(r: IPAMReport, v: number, t: Topology, devices: DeviceDTO[]): VLANView {
  const at = onMap(t.nodes, devices);
  const port = portVLANs(r);
  const nodes = new Map<string, Mark>();
  const links = new Map<string, Tone>();
  const tags: VLANView["tags"] = new Map();
  const oneSided: TopoLink[] = [];
  const light = (id: string) => nodes.has(id) || nodes.set(id, { tone: "on", note: "" });
  for (const l of t.links) {
    const a = port(l.a.device_id, l.a.interface, l.a.bond, v);
    const b = port(l.b.device_id, l.b.interface, l.b.bond, v);
    if (!a && !b) continue;
    const half = a === "" || b === "";
    tags.set(l.id, { a, b });
    links.set(l.id, half ? "warn" : "on");
    if (half) oneSided.push(l);
    light(l.a.device_id);
    light(l.b.device_id);
  }
  // Every port set to it, in use or not.
  for (const s of r.switches) {
    const n = { untagged: 0, tagged: 0 };
    for (const p of s.ports) {
      if (p.bond) continue; // counted once, on its bond
      if (p.native === v) n.untagged++;
      else if (p.all || p.tagged?.includes(v)) n.tagged++;
    }
    const all = n.untagged + n.tagged;
    if (all === 0 || !t.nodes.some((x) => x.id === s.id)) continue;
    nodes.set(s.id, { tone: "on", note: n.untagged && n.tagged ? tr("{all} ports, {n} tagged", { all, n: n.tagged }) : n.tagged ? tn(all, "{n} tagged port", "{n} tagged ports") : tn(all, "{n} untagged port", "{n} untagged ports") });
  }
  const guests = new Map<string, number>();
  for (const d of r.vlans.find((x) => x.id === v)?.devices ?? []) {
    const id = at(d.id);
    if (!id) continue;
    light(id);
    if (id !== d.id) guests.set(id, (guests.get(id) ?? 0) + 1);
  }
  for (const [id, n] of guests) {
    const m = nodes.get(id)!;
    nodes.set(id, { ...m, note: [m.note, tn(n, "{n} guest on it", "{n} guests on it")].filter(Boolean).join(", ") });
  }
  return { nodes, links, tags, oneSided };
}

const hex = (s: string) => s.toLowerCase().replace(/[^0-9a-f]/g, "");

/** Whether text q (lower case, trimmed) finds a device by a MAC or a serial. Part of a MAC counts from four digits,
 * however it's written (02:00:00, 0200.00, 020000). */
export function findsHardware(q: string, d: DeviceDTO | undefined): string | undefined {
  if (!d || !q) return undefined;
  if (q.length >= 3 && d.serial?.toLowerCase().includes(q)) return tr("serial {serial}", { serial: d.serial });
  const h = hex(q);
  if (h.length >= 4 && /^[0-9a-f:.\-\s]+$/.test(q)) {
    const mac = d.macs?.find((m) => hex(m).includes(h));
    if (mac) return mac;
  }
  return undefined;
}
