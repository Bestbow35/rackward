// What a map card lists under its summary: on a host, what's running on it
// (its guests and containers with their open ports, and its own services); on
// a NAS, also its pools with the drives in each. Built from what the other
// pages already read.

import type { DeviceDTO, HealthDTO, HealthStatus, MapCard, ServiceDTO, Status, TopoNode } from "./api";
import { tr } from "./i18n";
import { NODE_H, NODE_W } from "./layout";
import { poolSpace } from "./poolSpace";
import { statusText } from "./status";

export interface ServiceRow {
  key: string;
  name: string;
  ports: string;
  status: Status;
  title: string;
}

export interface Drive {
  name: string;
  status: HealthStatus;
  title: string;
}

export interface PoolBlock {
  name: string;
  status?: HealthStatus; // none for drives that are in no pool
  used?: number; // percent
  about: string; // "raidz1", with its size when that is all there is: "raidz1 · 24 TB"
  space?: { used: string; free: string }; // as the NAS shows it
  fullIn?: string; // "full in about 5 weeks", when that is less than FULL_TOLD away (decision 0133)
  drives: Drive[];
  drivesAbout: string; // "4 × 8.0 TB HDD · 36–38 °C"
}

export interface CardDetails {
  host?: { os?: string; guests: DeviceDTO[] };
  services: ServiceRow[];
  stopped: string[]; // guests that aren't running
  pools: PoolBlock[];
}

const MAX_PORTS = 3;
const FULL_TOLD = 60 * 86400_000;
/** What a card lists until all of it is asked for (decisions 0112, 0123). */
export const MAX_SERVICES = 12;

/** A size as the API gives it: bytes, or text such as "8000 GB". */
export function sizeText(v: unknown): string {
  let n = typeof v === "number" ? v : 0;
  if (typeof v === "string") {
    const gb = /^([\d.]+)\s*GB$/.exec(v);
    if (!gb) return v;
    n = Number(gb[1]) * 1e9;
  }
  if (!(n > 0)) return "";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let i = 0;
  while (n >= 1000 && i < units.length - 1) (n /= 1000), i++;
  return `${n >= 100 || Number.isInteger(n) ? n.toFixed(0) : n.toFixed(1)} ${units[i]}`;
}

const text = (v: unknown) => (typeof v === "string" ? v : "");
const byName = (a: { name: string }, b: { name: string }) => a.name.localeCompare(b.name, undefined, { numeric: true });

function checkStatus(s: ServiceDTO): Status {
  return s.check.status === "up" || s.check.status === "down" ? s.check.status : "unknown";
}

function running(
  node: TopoNode,
  guests: Map<string, DeviceDTO[]>,
  services: Map<string, ServiceDTO[]>,
  hosts?: Map<string, DeviceDTO>,
): Pick<CardDetails, "services" | "stopped" | "host"> {
  const rows: ServiceRow[] = [];
  const stopped: string[] = [];
  const direct: DeviceDTO[] = [];
  const describe = (s: ServiceDTO) => `${s.name}${s.port && !s.name.includes(`:${s.port}`) ? ` :${s.port}` : ""}: ${statusText[checkStatus(s)]}`;
  const addServices = (id: string, guest?: string) => {
    for (const s of [...(services.get(id) ?? [])].sort((a, b) => (a.port ?? 0) - (b.port ?? 0))) {
      const name = s.port ? s.name.replace(` :${s.port}`, "") : s.name;
      const title = guest ? `${guest} · ${describe(s)}` : describe(s);
      rows.push({ key: `s${s.id}`, name, ports: s.port ? `:${s.port}` : "", status: checkStatus(s), title });
    }
  };
  addServices(node.id);
  // Its guests, and theirs (containers in a VM).
  const all: DeviceDTO[] = [];
  const queue = [node.id];
  const seen = new Set(queue);
  while (queue.length > 0) {
    for (const g of guests.get(queue.shift()!) ?? []) {
      if (seen.has(g.id) || !g.present) continue;
      seen.add(g.id);
      queue.push(g.id);
      all.push(g);
    }
  }
  for (const g of all.sort(byName)) {
    // The guest gets its own row. Keep its services and nested containers
    // searchable even when the grouped card only shows direct guests.
    if (hosts && g.parent_id === node.id && (g.guest_kind === "vm" || g.guest_kind === "lxc")) {
      direct.push(g);
      addServices(g.id, g.name);
      continue;
    }
    if (g.status === "down") {
      stopped.push(g.name);
      continue;
    }
    const mine = services.get(g.id) ?? [];
    const ports = [...new Set(mine.flatMap((s) => (s.port ? [s.port] : [])))].sort((a, b) => a - b);
    const shown = ports.slice(0, MAX_PORTS).map((p) => `:${p}`);
    if (ports.length > MAX_PORTS) shown.push(`+${ports.length - MAX_PORTS}`);
    const status = mine.some((s) => checkStatus(s) === "down") ? "down" : g.status;
    rows.push({ key: g.id, name: g.name, ports: shown.join(" "), status, title: [g.name, ...mine.map(describe)].join("\n") });
  }
  if (!direct.length) return { services: rows, stopped };
  const host = hosts?.get(node.id);
  const os = [host?.os, host?.os_version].filter(Boolean).join(" ") || undefined;
  direct.sort((a, b) => (a.guest_id ?? "").localeCompare(b.guest_id ?? "", undefined, { numeric: true }) || byName(a, b));
  return { services: rows, stopped, host: { os, guests: direct } };
}

function drive(h: HealthDTO): Drive {
  const d = h.detail ?? {};
  const facts = [text(d.model), sizeText(d.size), h.temp_c === undefined ? "" : `${h.temp_c} °C`, h.summary];
  return { name: h.name, status: h.status, title: [h.name, ...facts.filter(Boolean)].join("\n") };
}

function drivesAbout(disks: HealthDTO[]): string {
  const kinds = new Map<string, number>();
  for (const h of disks) {
    const d = h.detail ?? {};
    const k = [sizeText(d.size), text(d.type).toUpperCase()].filter(Boolean).join(" ") || "drive";
    kinds.set(k, (kinds.get(k) ?? 0) + 1);
  }
  const temps = disks.flatMap((h) => (h.temp_c === undefined ? [] : [h.temp_c]));
  const lo = Math.min(...temps);
  const hi = Math.max(...temps);
  return [...[...kinds].map(([k, n]) => `${n} × ${k}`), temps.length === 0 ? "" : lo === hi ? `${lo} °C` : `${lo}–${hi} °C`].filter(Boolean).join(" · ");
}

function storage(items: HealthDTO[]): PoolBlock[] {
  const disks = items.filter((h) => h.kind === "disk").sort(byName);
  let pools = items.filter((h) => h.kind === "pool");
  if (pools.length === 0) pools = items.filter((h) => h.kind === "storage");
  const inPool = new Set<string>();
  const members = (p: HealthDTO) => disks.filter((h) => text(h.detail?.pool) === p.name);
  // The pool with the most drives first.
  pools.sort((a, b) => members(b).length - members(a).length || byName(a, b));
  const out: PoolBlock[] = pools.map((p) => {
    const mine = members(p);
    for (const h of mine) inPool.add(h.name);
    const d = p.detail ?? {};
    const space = p.kind === "pool" ? poolSpace(d) : undefined;
    return {
      name: p.name,
      status: p.status,
      used: p.used_pct,
      space,
      fullIn: p.full_at && Date.parse(p.full_at) - Date.now() < FULL_TOLD ? p.full_in : undefined,
      about: [text(d.layout), space ? "" : sizeText(p.kind === "pool" ? d.size : d.total)].filter(Boolean).join(" · "),
      drives: mine.map(drive),
      drivesAbout: drivesAbout(mine),
    };
  });
  const loose = disks.filter((h) => !inPool.has(h.name));
  if (loose.length > 0) {
    out.push({ name: inPool.size > 0 ? tr("Other drives") : tr("Drives"), about: "", drives: loose.map(drive), drivesAbout: drivesAbout(loose) });
  }
  return out;
}

function group<T>(items: T[], key: (t: T) => string | undefined): Map<string, T[]> {
  const out = new Map<string, T[]>();
  for (const t of items) {
    const k = key(t);
    if (!k) continue;
    const g = out.get(k);
    if (g) g.push(t);
    else out.set(k, [t]);
  }
  return out;
}

/** Details per map node, for the nodes that have any. */
export function cardDetails(nodes: TopoNode[], devices: DeviceDTO[], services: ServiceDTO[], health: HealthDTO[], servers = false): Map<string, CardDetails> {
  const hosts = servers ? new Map(devices.map((d) => [d.id, d])) : undefined;
  const guests = group(devices, (d) => d.parent_id);
  const svcs = group(services, (s) => s.device_id);
  const items = group(health, (h) => h.device_id);
  const out = new Map<string, CardDetails>();
  for (const n of nodes) {
    if (n.kind === "client" || n.bmc_of) continue;
    const host = n.kind === "server" || n.kind === "nas" || guests.has(n.id);
    const d: CardDetails = {
      ...(host ? running(n, guests, svcs, n.kind === "server" ? hosts : undefined) : { services: [], stopped: [] }),
      pools: n.kind === "nas" ? storage(items.get(n.id) ?? []) : [],
    };
    if (d.host || d.services.length > 0 || d.stopped.length > 0 || d.pools.length > 0) out.set(n.id, d);
  }
  return out;
}

/** The narrowest and widest a card can be made, and the least height that still shows some of a list. */
export const CARD_MAX_W = 1000;
export const CARD_MIN_H = 150;

const INNER = 24; // the card's border and its lists' padding

/** How a card of this width sets out its lists. */
export function listColumns(w: number): { services: number; pools: number } {
  return { services: Math.max(2, Math.floor((w - INNER) / 150)), pools: Math.max(1, Math.floor((w - INNER) / 200)) };
}

export const has = (card: MapCard | undefined, word: NonNullable<MapCard["look"]>[number]) => !!card?.look?.includes(word);

/** How many of the running things a card lists: all when asked, or when it was given a height, which then decides. */
const listLimit = (count: number, card?: MapCard) => (has(card, "all") || card?.h ? count : Math.min(count, MAX_SERVICES));
export const listed = (d: CardDetails, card?: MapCard) => listLimit(d.services.length, card);
export const listedGuests = (d: CardDetails, card?: MapCard) => listLimit(d.host?.guests.length ?? 0, card);

/** Roughly how much taller than a usual card its lists make it, for placing devices before they've been drawn. */
export function detailsHeight(d: CardDetails | undefined, card?: MapCard): number {
  if (!d) return 0;
  const cols = listColumns(card?.w ?? NODE_W);
  let h = 0;
  if (d.pools.length > 0) {
    h += has(card, "no-pools") ? 36 : 39;
    const perRow = Math.floor(((card?.w ?? NODE_W) - INNER - 14 * (cols.pools - 1)) / cols.pools / 26);
    const tall = (p: PoolBlock) => 18 + (p.used === undefined ? 0 : 8) + (p.space ? 15 : 0) + (p.fullIn ? 15 : 0) + (p.drives.length && !has(card, "no-drives") ? 19 + 30 * Math.ceil(p.drives.length / perRow) : 0);
    if (!has(card, "no-pools")) for (let i = 0; i < d.pools.length; i += cols.pools) h += Math.max(...d.pools.slice(i, i + cols.pools).map(tall)) + (i > 0 ? 9 : 0);
  }
  const folded = has(card, "no-running");
  if (d.host) {
    h += 36;
    if (!folded) h += 25 * listedGuests(d, card) + (d.host.guests.length > MAX_SERVICES ? 18 : 0);
  } else if (d.services.length > 0 || d.stopped.length > 0) {
    h += folded ? 36 : 39;
    if (!folded) h += 18 * (Math.ceil(listed(d, card) / cols.services) + Number(d.services.length > MAX_SERVICES) + Number(d.stopped.length > 0));
  }
  return card?.h ? Math.min(h, Math.max(0, card.h - NODE_H)) : h;
}
