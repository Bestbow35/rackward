// The gear library in the browser (decision 0117): exact models with every
// socket placed by the server (internal/gear). Nothing here decides where a
// socket is or what its key is; it searches, fits parts and turns a model into
// a rack look.
import { useEffect, useState } from "react";
import type { Ports, RackItemKind, Slot } from "./api";
import type { Category, Look, Preset, Style } from "./hardware";
import { tc, tr } from "./i18n";

export interface Socket {
  key: string; // what a cable is saved with: "p7", "s2", "bmc", "in1", "pcie1.p1"
  label: string;
  title?: string;
  type: string;
  speed?: string;
  poe?: string;
  role?: string;
  shared?: boolean;
  row: number; // 0 = top
  col: number;
}
export interface SocketBlock {
  rows: number;
  cols: number;
  gap?: number;
  cluster?: number;
  slot?: string; // belongs to this slot; no ports = it's empty
  ports: Socket[];
}
export interface GearSide {
  checked: boolean;
  lines: SocketBlock[][];
}
export interface GearFaces {
  front?: GearSide;
  rear?: GearSide;
  side?: GearSide;
}
/** Sockets in one frame of a panel, row by row. */
export interface PanelSockets {
  of: string[];
  at: [number, number];
  size: [number, number];
  cols?: number;
  turn?: "left" | "right" | "up" | "out" | "in";
  bare?: boolean;
  color?: string;
  num?: [number, number][];
  lamps?: [number, number][];
}
/** Anything on a panel that isn't a socket. */
export interface PanelMark {
  draw: string;
  at?: [number, number];
  size?: [number, number];
  text?: string;
  turn?: number;
  from?: "start" | "end";
  bold?: boolean;
  italic?: boolean;
  dim?: boolean;
  color?: string;
  poles?: number;
  points?: [number, number][];
  path?: string;
}
/** A front as it really looks, in millimetres (internal/gear/panel.go). */
export interface Panel {
  color: string;
  radius?: number;
  lamp?: "round" | "bar" | "arrow" | "dome";
  left?: number;
  sockets: PanelSockets[];
  marks?: PanelMark[];
}
export interface BaySet {
  id: string;
  name: string;
  sets: { side: "front" | "rear" | "inside"; size: string; count: number; rows?: number }[];
}
export interface GearSlot {
  id: string;
  name: string;
  type: string;
  part?: string; // fitted unless the user says otherwise
}
export type GearCategory = "network" | "wifi" | "servers" | "storage" | "computers" | "boards" | "power" | "cabling" | "console" | "other";
export interface Gear {
  id: string;
  brand: string;
  model: string;
  name?: string;
  category: GearCategory;
  kind: RackItemKind;
  match?: string[];
  netbox?: string;
  look?: string; // the finish of a model NetBox doesn't have ("black desk")
  rank?: number;
  u: number; // 0 = not made for a rack
  mm?: [number, number, number]; // width, depth, height
  mount: "rack19" | "rack10" | "desk" | "wall" | "din" | "board";
  watts?: number;
  va?: number;
  poe?: number;
  bays?: BaySet[];
  slots?: GearSlot[];
  source?: string;
  seen?: string;
  faces: GearFaces;
  panel?: Panel;
  own?: boolean;
}
export interface GearPart {
  id: string;
  brand?: string;
  name: string;
  fits: string;
  watts?: number;
  mm?: [number, number, number]; // a module beside its device: width, depth, height
  block?: SocketBlock;
  panel?: Panel;
  source?: string;
}
export interface GearLibrary {
  gear: Gear[]; // most common first
  parts: GearPart[];
  byId: Map<string, Gear>;
  partById: Map<string, GearPart>;
}
/** The user's choice of parts: slot → part, "" = empty; "bays" → a drive layout. */
export type Parts = Record<string, string>;

export const gearCategories: { id: GearCategory; label: string }[] = [
  { id: "network", label: tr("Network") },
  { id: "wifi", label: tr("Wi-Fi") },
  { id: "servers", label: tr("Servers") },
  { id: "storage", label: tr("Storage") },
  { id: "computers", label: tr("Mini PCs") },
  { id: "boards", label: tr("Boards") },
  { id: "power", label: tr("Power") },
  { id: "cabling", label: tr("Patch & cabling") },
  { id: "console", label: tr("KVM & console") },
  { id: "other", label: tr("Shelves & other") },
];

// --- loading: once for the whole app, again after the user's own gear changes ---

const none: GearLibrary = { gear: [], parts: [], byId: new Map(), partById: new Map() };
let kept: GearLibrary | null = null;
let asking: Promise<GearLibrary> | null = null;
const listeners = new Set<() => void>();

export function makeLibrary(gear: Gear[], parts: GearPart[]): GearLibrary {
  return { gear, parts, byId: new Map(gear.map((g) => [g.id, g])), partById: new Map(parts.map((p) => [p.id, p])) };
}

export function loadGear(again = false): Promise<GearLibrary> {
  if (again) asking = null;
  asking ??= fetch("/api/gear", { credentials: "same-origin" })
    .then(async (r) => {
      if (!r.ok) throw new Error(tr("the gear library answered {status}", { status: r.status }));
      const d = (await r.json()) as { gear: Gear[]; parts: GearPart[] };
      const added = [...(kept?.byId.values() ?? [])].filter((g) => g.id.startsWith("nb/")); // NetBox types in use stay
      kept = makeLibrary(d.gear, d.parts);
      for (const g of added) kept.byId.set(g.id, g);
      listeners.forEach((f) => f());
      return kept;
    })
    .catch((e: unknown) => {
      asking = null; // the next one to need it asks again
      throw e;
    });
  return asking;
}

/** The library; empty until it is there. A page works without it: old looks are drawn. `need` = false: don't ask for it yet. */
export function useGear(need = true): { lib: GearLibrary; ready: boolean; error: string } {
  const [, redraw] = useState(0);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!need) return;
    const f = () => redraw((n) => n + 1);
    listeners.add(f);
    loadGear().then(
      () => setError(""),
      (e: unknown) => setError(e instanceof Error ? e.message : String(e)),
    );
    return () => void listeners.delete(f);
  }, [need]);
  return { lib: kept ?? none, ready: kept !== null, error };
}

/** Puts a NetBox type beside the library, so what is saved with it can be drawn. It isn't in the search. */
export function keepGear(g: Gear) {
  if (!kept || kept.byId.has(g.id)) return;
  kept = { ...kept, byId: new Map(kept.byId).set(g.id, g) };
  listeners.forEach((f) => f());
}

/** Fetches the NetBox types that saved racks use. */
export async function wantGear(ids: (string | undefined)[], get: (slug: string) => Promise<Gear>) {
  await loadGear();
  const missing = [...new Set(ids)].filter((id): id is string => !!id?.startsWith("nb/") && !kept?.byId.has(id));
  await Promise.all(missing.map((id) => get(id.slice(3)).then(keepGear, () => undefined))); // gone from the catalog: the simple look stays
}

/** For code outside a component; a page that draws gear also calls useGear. */
export const gearLibrary = (): GearLibrary => kept ?? none;

// --- search ---

export interface GearFilter {
  category?: GearCategory | "";
  brand?: string;
  minPorts?: number; // network ports
  rack?: 10 | 19; // only what fits this rack, on its rails or on a shelf
  checked?: boolean; // only layouts that were checked
}

const norm = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, "");

/** "Dell PowerEdge R730"; the brand's last word isn't said twice ("Raspberry Pi 5"). */
export function gearName(g: Pick<Gear, "brand" | "model" | "name">): string {
  const name = g.name ?? g.model;
  const words = g.brand === "Generic" ? [] : g.brand.split(" ");
  if (name.startsWith(`${words.at(-1)} `)) words.pop();
  return [...words, name].join(" ");
}

const networkTypes = new Set(["rj45", "sfp", "sfp+", "sfp28", "qsfp+", "qsfp28"]);
export const isNetwork = (s: Pick<Socket, "type" | "role">) => networkTypes.has(s.type) && !["patch", "pass", "serial", "acp"].includes(s.role ?? "");

export function sockets(f: GearFaces): Socket[] {
  return [f.front, f.rear, f.side].flatMap((s) => s?.lines.flat().flatMap((b) => b.ports) ?? []);
}

/** Every side with sockets was read from a figure or photo. */
export const allChecked = (g: Pick<Gear, "faces">) => [g.faces.front, g.faces.rear, g.faces.side].every((s) => !s || s.checked);

/** A 10″ rack hides 19″ mounts by default. Gear that can sit on a shelf stays in the list. */
export const fitsRack = (g: Pick<Gear, "mount">, rack?: number) => rack !== 10 || g.mount !== "rack19";

export function searchGear(list: Gear[], q: string, f: GearFilter = {}): Gear[] {
  const words = q.toLowerCase().split(/\s+/).map(norm).filter(Boolean);
  const all = norm(q);
  const score = (g: Gear): number => {
    const names = [g.model, g.name ?? "", ...(g.match ?? [])].filter(Boolean).flatMap((n) => [norm(n), norm(g.brand + n)]);
    if (names.includes(all)) return 0;
    if (names.some((n) => n.startsWith(all))) return 1;
    const text = names.join(" ") + " " + g.category + " " + g.kind;
    return words.every((w) => text.includes(w)) ? 2 : -1;
  };
  return list
    .filter(
      (g) =>
        (!f.category || g.category === f.category) &&
        (!f.brand || g.brand === f.brand) &&
        (!f.minPorts || sockets(g.faces).filter(isNetwork).length >= f.minPorts) &&
        fitsRack(g, f.rack) &&
        (!f.checked || allChecked(g)),
    )
    .map((g, i) => ({ g, i, s: all ? score(g) : 0 }))
    .filter((x) => x.s >= 0)
    .sort((a, b) => a.s - b.s || a.i - b.i) // the list is most common first
    .map((x) => x.g);
}

// --- parts ---

/** The part in a slot: the user's choice, else the usual one; "" = empty. */
export const partIn = (g: Gear, slot: string, parts?: Parts) => parts?.[slot] ?? g.slots?.find((s) => s.id === slot)?.part ?? "";

/** The faces with the user's parts in their slots. */
export function withParts(g: Gear, parts: Parts | undefined, lib: GearLibrary): GearFaces {
  if (!parts || !g.slots) return g.faces;
  const fit = (b: SocketBlock): SocketBlock => {
    if (!b.slot) return b;
    // Some enclosures stack two independent modules in one physical block.
    // Replace only the rows belonging to the selected slot.
    const slots = [...new Set(b.ports.map(p => p.key.split(".")[0]!))];
    if (slots.length > 1 && slots.every(id => g.slots?.some(s => s.id === id))) {
      if (!slots.some(id => id in parts)) return b;
      const ports = slots.flatMap(id => {
        const original = b.ports.filter(p => p.key.startsWith(id + "."));
        if (!(id in parts)) return original;
        const row = Math.min(...original.map(p => p.row));
        const block = lib.partById.get(partIn(g, id, parts))?.block;
        return block?.ports.map(p => ({ ...p, key: id + "." + p.key, row: p.row + row })) ?? [];
      });
      return { ...b, ports };
    }
    if (!(b.slot in parts)) return b;
    const part = lib.partById.get(partIn(g, b.slot, parts))?.block;
    return part ? { ...part, slot: b.slot, gap: b.gap, ports: part.ports.map((p) => ({ ...p, key: `${b.slot}.${p.key}` })) } : { slot: b.slot, gap: b.gap, rows: 1, cols: 1, ports: [] };
  };
  const side = (s?: GearSide) => s && { ...s, lines: s.lines.map((l) => l.map(fit)) };
  return { front: side(g.faces.front), rear: side(g.faces.rear), side: side(g.faces.side) };
}

/** Only what differs from the model's usual parts is saved. */
export function keepParts(g: Gear, parts: Parts): Parts {
  return Object.fromEntries(
    Object.entries(parts).filter(([slot, part]) => (slot === "bays" ? !!g.bays && part !== g.bays[0]?.id : part !== (g.slots?.find((s) => s.id === slot)?.part ?? ""))),
  );
}

export const baysOf = (g: Gear, parts?: Parts): BaySet | undefined => g.bays?.find((b) => b.id === parts?.bays) ?? g.bays?.[0];

// --- in a rack ---

const styles: Record<string, Style> = {
  dell: "dell", hpe: "hpe", hp: "hpe", lenovo: "lenovo", cisco: "cisco", synology: "synology", netapp: "netapp", ubiquiti: "unifi",
  mikrotik: "mikrotik", netgear: "netgear", tplink: "tplink", apc: "apc", cyberpower: "cyberpower", tripplite: "tripplite",
};

/** Units it takes on the rails; something not made for a rack takes the units it is high. */
export const gearUnits = (g: Gear) => Math.max(1, Math.ceil(g.u || (g.mm?.[2] ?? 44) / 44.45));

/** Its size with the modules beside it: width, depth and height in mm. */
export function sizeOf(g: Gear | undefined, parts: Parts | undefined, lib: GearLibrary): [number, number, number] | undefined {
  if (!g?.mm) return undefined;
  const beside = (g.slots ?? []).reduce((n, s) => n + (lib.partById.get(partIn(g, s.id, parts))?.mm?.[0] ?? 0), 0);
  return [g.mm[0] + beside, g.mm[1], g.mm[2]];
}

/** Hides the other side of the rack; undefined = by kind, as before. */
export const gearDepth = (g: Gear): "full" | "half" | undefined => (g.mm?.[1] ? (g.mm[1] >= 400 ? "full" : "half") : undefined);

function gearLook(g: Gear, parts?: Parts): Look {
  const style = styles[norm(g.brand)] ?? "generic";
  const front = baysOf(g, parts)?.sets.find((s) => s.side === "front");
  const cages = sockets(g.faces).filter((s) => isNetwork(s) && s.type !== "rj45").length;
  switch (g.kind) {
    case "server":
    case "storage":
      return { t: "server", bays: front?.count ?? 0, bay: front && front.size !== "3.5" ? "sff" : "lff", style };
    case "switch":
    case "router":
      return { t: "switch", sfp: cages, style };
    case "patch":
      return { t: "patch", fiber: sockets(g.faces).some((s) => s.type === "lc") };
    case "ups":
      return { t: "ups", style };
    case "pdu":
      return { t: "pdu", style };
    case "kvm":
      return { t: "kvm" };
    case "shelf":
      return { t: "shelf" };
    case "computer":
      return { t: "minipc" };
    default:
      return { t: "generic" };
  }
}

export interface GearPreset extends Preset {
  gear: Gear;
  faces: GearFaces;
  parts?: Parts;
}

const rackCategory: Record<GearCategory, Category> = {
  network: "network", wifi: "network", servers: "servers", storage: "storage", computers: "other", boards: "other", power: "power", cabling: "cabling", console: "console", other: "other",
};

/** A model as a rack look: everything that takes a Preset takes this. */
export function gearPreset(g: Gear, parts: Parts | undefined, lib: GearLibrary): GearPreset {
  const patch = g.kind === "patch" ? sockets({ front: g.faces.front }).length : undefined;
  return {
    id: `gear:${g.id}`, name: g.name ?? g.model, vendor: g.brand === "Generic" ? undefined : g.brand, category: rackCategory[g.category], kind: g.kind,
    height: gearUnits(g), width: g.mount === "rack19" ? 19 : g.mount === "rack10" ? 10 : 0, ports: patch ?? sockets(g.faces).filter(isNetwork).length,
    look: gearLook(g, parts), gear: g, faces: withParts(g, parts, lib), parts,
  };
}

export const isGear = (p: Preset): p is GearPreset => "gear" in p;

// --- live ports and saved cables ---

/** Which live port sits in which socket, as the server matched them; both ways. */
export function socketMap(live?: Ports): { port: Map<string, string>; socket: Map<string, string> } {
  const port = new Map<string, string>();
  const socket = new Map<string, string>();
  for (const s of live?.faceplate?.groups.flatMap((b) => b.ports as (Slot & { socket?: string })[]) ?? [])
    if (s.socket && s.interface) {
      port.set(s.socket, s.interface);
      socket.set(s.interface, s.socket);
    }
  return { port, socket };
}

/** The socket to draw a saved cable end at: a socket key as it is, a live port's
 * name where the server put it, "nic" on the first free copper port. undefined
 * = this model has no such port; the cable is kept and drawn beside it. */
export function socketFor(saved: string, faces: GearFaces, live?: Ports, model?: string): string | undefined {
  const all = sockets(faces);
  if (all.some((s) => s.key === saved)) return saved;
  if (all.some((s) => s.role === "patch") && /^r\d+$/.test(saved)) return all.some((s) => s.key === saved.slice(1)) ? saved : undefined;
  const at = socketMap(live).socket.get(saved);
  if (at) return at;
  // The older NetBox DL360p treated the management jack as a switch port.
  if (saved === "m1" && model === "hpe-dl360p-gen8" && all.some(s => s.key === "bmc")) return "bmc";
  if (saved === "nic") return (all.find((s) => isNetwork(s) && s.type === "rj45" && s.role !== "mgmt") ?? all.find(isNetwork))?.key;
  return undefined;
}

const speeds: Record<string, string> = { "480M": "USB 2", "100M": "100 Mb/s", "1G": "1 Gb/s" };
export const typeNames: Record<string, string> = {
  rj45: "RJ45", sfp: "SFP", "sfp+": "SFP+", sfp28: "SFP28", "qsfp+": "QSFP+", qsfp28: "QSFP28", lc: "LC", "usb-a": "USB-A", "usb-b": "USB-B", "usb-c": "USB-C", "usb-micro": "micro USB",
  hdmi: "HDMI", "mini-hdmi": "mini HDMI", "micro-hdmi": "micro HDMI", dp: "DisplayPort", "mini-dp": "mini DisplayPort", vga: "VGA", card: tr("card slot"), cord: tr("fixed power cord"), dc: tr("DC power"),
  "console-rj45": tr("console (RJ45)"), "console-usb": tr("console (USB)"), "console-db9": tr("console (serial)"), "console-rj12": tr("console (RJ12)"), db9: tr("serial port"), ps2: "PS/2",
};

/** "Port 7", "WAN", "Outlet 3", "PCIe slot 1: Port 1": as it is printed. The same words as SocketText in internal/gear. */
export function socketText(s: Socket, slotName?: string): string {
  const number = /^\d+$/.test(s.label);
  const outlet = /^o\d+$/.test(s.key);
  const what = s.title && !number ? s.title : number ? `${outlet ? tr("Outlet {n}", { n: s.label }) : tr("Port {n}", { n: s.label })}${s.title ? ` (${s.title})` : ""}` : s.label;
  return slotName ? `${slotName}: ${what}` : what;
}

/** "Port 7 · RJ45 · 1 Gb/s · PoE+": a socket's tip and its name in a cable form. */
export function socketName(s: Socket, slotName?: string): string {
  const text = socketText(s, slotName);
  const speed = s.speed && (speeds[s.speed] ?? `${s.speed.replace("G", "")} Gb/s`);
  const poe = s.poe && (s.poe === "poe-in" ? tr("powered by PoE") : s.poe.replace("poe", "PoE"));
  const type = typeNames[s.type] ?? s.type.toUpperCase();
  return [text, type !== socketText(s) ? type : "", speed, poe, s.shared ? tr("shared with another port") : ""].filter(Boolean).join(" · ");
}

/** The exact model a rack item is drawn as; a linked device's own goes first. undefined = a simple look. */
export function gearOf(it: { gear?: string; parts?: Parts }, live: Ports | undefined, lib: GearLibrary): GearPreset | undefined {
  if (!it.gear) return undefined;
  const own = live?.faceplate?.gear ? lib.byId.get(live.faceplate.gear) : undefined;
  const g = own ?? lib.byId.get(it.gear);
  return g && gearPreset(g, own ? live!.faceplate!.override?.parts : it.parts, lib);
}

/** A saved cable end on an exact model, as printed; undefined = no such socket. A panel's jacks have a front and a back: the caller names them. */
export function gearPortText(p: GearPreset | undefined, key: string): string | undefined {
  if (p && key === "m1") key = socketFor(key, p.faces, undefined, p.gear.id) ?? key;
  const s = p && p.kind !== "patch" ? sockets(p.faces).find((x) => x.key === key) : undefined;
  return s && socketText(s, slotOf(p!.gear, s));
}
const slotOf = (g: Gear, s: Socket) => g.slots?.find((x) => s.key.startsWith(`${x.id}.`))?.name;

/** The outlets of a UPS or PDU, by the number printed beside them. */
export function gearOutlets(p: GearPreset | undefined): { id: string; name?: string }[] {
  const all = p ? sockets(p.faces).filter((s) => /^o\d+$/.test(s.key)) : [];
  return new Set(all.map((s) => s.label)).size === all.length ? all.map((s) => ({ id: s.label, name: s.title })) : [];
}

/** What a rack cable can be plugged into on a model: its network ports by the live port's name when there is one, then the rest. */
export function gearChoices(p: GearPreset, live?: Ports): { name: string; label: string }[] {
  const at = socketMap(live).port;
  const all = sockets(p.faces);
  const out = [...all.filter(isNetwork), ...all.filter((s) => !isNetwork(s))].map((s) => {
    const name = at.get(s.key);
    const lv = live?.ports.find((x) => x.name === name);
    return { name: name ?? s.key, label: `${socketName(s, slotOf(p.gear, s))}${lv ? ` · ${lv.display || lv.name}${lv.oper_up ? ` · ${tc("port", "up")}` : ""}` : ""}` };
  });
  // Ports the device reports that this model has no place for.
  const placed = new Set(at.values());
  for (const x of live?.ports ?? []) if (x.physical && !placed.has(x.name)) out.push({ name: x.name, label: tr("{name} (place not known)", { name: x.display || x.name }) });
  return out;
}

/** Old rack looks that stand for one exact model: offered in the item's form, never set by themselves. */
export const exactOf: Record<string, { gear: string; parts?: Parts }> = {
  "dell-r630": { gear: "dell-r630", parts: { bays: "sff10" } },
  "dell-r640": { gear: "dell-r640", parts: { bays: "sff10" } },
  "dell-r720-lff": { gear: "dell-r720" },
  "dell-r720xd": { gear: "dell-r720xd" },
  "dell-r730-lff": { gear: "dell-r730" },
  "dell-r730-sff": { gear: "dell-r730", parts: { bays: "sff16" } },
  "dell-r730xd": { gear: "dell-r730xd" },
  "dell-r730xd-sff": { gear: "dell-r730xd", parts: { bays: "sff24" } },
  "dell-r740-lff": { gear: "dell-r740" },
  "dell-r740-sff": { gear: "dell-r740", parts: { bays: "sff16" } },
  "dell-r740xd": { gear: "dell-r740xd" },
  "netapp-ds4246": { gear: "netapp-ds4246" },
  "dell-md1200": { gear: "dell-md1200" },
  "dell-md1220": { gear: "dell-md1220" },
  "unifi-unvr": { gear: "ubiquiti-unvr" },
  "unifi-udm-pro-max": { gear: "ubiquiti-udm-pro-max" },
  "unifi-usw-agg": { gear: "ubiquiti-usw-aggregation" },
  "mikrotik-crs309": { gear: "mikrotik-crs309-1g-8s-in" },
  "mikrotik-crs326": { gear: "mikrotik-crs326-24g-2s-rm" },
  "mikrotik-crs328": { gear: "mikrotik-crs328-24p-4s-rm" },
  "mikrotik-ccr2004": { gear: "mikrotik-ccr2004-1g-12s-2xs" },
  "mini-crs305": { gear: "mikrotik-crs305-1g-4s-in" },
  "apc-smt1500rm2u": { gear: "apc-smt1500rm2u" },
};

// --- the user's own gear (GearForm.tsx) ---

/** A block of equal sockets as it is written down: a Group of internal/gear. Fields the form doesn't show are kept. */
export interface OwnGroup {
  type?: string;
  slot?: string; // instead of type: a part of the copied model goes here
  speed?: string;
  count?: number;
  rows?: number;
  order?: string;
  start?: number;
  key?: number;
  label?: string;
  labels?: string[];
  titles?: string[];
  role?: string;
  poe?: string;
  shared?: boolean;
  below?: boolean;
  break?: boolean;
  gap?: number;
  cluster?: number;
}
export interface OwnFace {
  checked: boolean;
  groups: OwnGroup[];
}
/** A device the user describes: the fields of a gear file. */
export type OwnGear = Omit<Gear, "id" | "faces" | "own" | "source" | "seen" | "rank" | "netbox" | "match"> & { front?: OwnFace; rear?: OwnFace; side?: OwnFace };

/** What the form offers as a socket, by what it is for. */
export const socketGroups: { label: string; types: string[] }[] = [
  { label: tr("Network"), types: ["rj45", "sfp", "sfp+", "sfp28", "qsfp+", "qsfp28", "lc"] },
  { label: tr("Power"), types: ["c14", "c20", "c8", "dc", "cord", "c13", "c19", "nema-5-15r", "nema-5-20r", "schuko", "bs1363"] },
  { label: tr("USB and console"), types: ["usb-a", "usb-b", "usb-c", "usb-micro", "console-rj45", "console-usb", "console-db9", "console-rj12", "db9", "ps2"] },
  { label: tr("Video and audio"), types: ["hdmi", "mini-hdmi", "micro-hdmi", "dp", "mini-dp", "vga", "audio"] },
  { label: tr("Storage"), types: ["card", "esata", "sff-8088", "sff-8436", "sff-8644"] },
];

const moreTypeNames: Record<string, string> = {
  c14: tr("C14 power in"), c20: tr("C20 power in"), c8: tr("C8 power in"), c13: tr("C13 outlet"), c19: tr("C19 outlet"), "nema-5-15r": tr("NEMA 5-15 outlet"), "nema-5-20r": tr("NEMA 5-20 outlet"),
  schuko: tr("Schuko outlet"), bs1363: tr("UK outlet (BS 1363)"), audio: tr("Audio"), esata: "eSATA",
};
export const typeName = (t: string) => moreTypeNames[t] ?? typeNames[t] ?? t.toUpperCase();

const usualSpeed: Record<string, string> = { rj45: "1G", sfp: "1G", "sfp+": "10G", sfp28: "25G", "qsfp+": "40G", qsfp28: "100G" };
export const isNetworkType = (t?: string) => networkTypes.has(t ?? "");

/** A row of the form after an edit: what no longer fits the new values goes. */
export function changeGroup(g: OwnGroup, edit: Partial<OwnGroup>): OwnGroup {
  const n: OwnGroup = { ...g, ...edit };
  if ("type" in edit && edit.type !== g.type) {
    n.speed = usualSpeed[n.type ?? ""];
    for (const k of ["poe", "role", "label", "labels", "titles"] as const) delete n[k];
  }
  const count = Math.max(1, n.count ?? 1);
  if ("count" in edit && count > 1) {
    if (Math.max(1, g.count ?? 1) === 1) delete n.label; // one printed name isn't the name of several
    if (n.role === "mgmt") delete n.role;
  }
  if (n.labels) n.labels = n.labels.slice(0, count);
  if (n.titles) n.titles = n.titles.slice(0, count);
  if ("start" in edit || "label" in edit) delete n.labels; // they would hide what was typed
  if ((n.rows ?? 1) < 2 ? n.order !== "descending" : n.order === "descending") delete n.order;
  return n;
}

const categoryOf: Partial<Record<RackItemKind, GearCategory>> = {
  switch: "network", router: "network", server: "servers", storage: "storage", computer: "computers", ups: "power", pdu: "power", battery: "power", patch: "cabling", kvm: "console", console: "console",
};
export const categoryFor = (k: RackItemKind): GearCategory => categoryOf[k] ?? "other";

/** What is sent: empty sides left out, a panel's sockets marked as such (their backs come by themselves). */
export function ownBody(d: OwnGear): OwnGear {
  const patch = d.kind === "patch";
  const face = (f?: OwnFace): OwnFace | undefined =>
    f?.groups.length
      ? { checked: true, groups: f.groups.map((g) => (patch && !g.role && (g.type === "rj45" || g.type === "lc") ? { ...g, role: "patch" } : !patch && g.role === "patch" ? { ...g, role: undefined } : g)) }
      : undefined;
  const rack = d.mount.startsWith("rack");
  return {
    ...d, brand: d.brand.trim(), model: d.model.trim(), name: d.name?.trim() || undefined, u: rack ? d.u : 0, mm: d.mm?.some((n) => n > 0) ? d.mm : undefined,
    front: face(d.front), rear: patch ? undefined : face(d.rear), side: face(d.side),
  };
}

/** A copy of a model to start from: what says where the original came from goes. */
export function ownFrom(g: Gear & OwnGear): OwnGear {
  const { id: _id, faces: _faces, own: _own, source: _source, seen: _seen, rank: _rank, netbox: _netbox, match: _match, ...rest } = g;
  // The files leave a count of one out; the form shows it.
  const face = (f?: OwnFace) => f && { ...f, groups: f.groups.map((x) => (x.slot ? x : { ...x, count: x.count ?? 1 })) };
  return { ...rest, front: face(rest.front), rear: face(rest.rear), side: face(rest.side) };
}

/** The id of the user's own model, "acme-sw-8"; with -2, -3 … when it's taken. */
export function gearSlug(brand: string, model: string, taken: (slug: string) => boolean): string {
  const tidy = (s: string, n: number) => s.slice(0, n).replace(/-+$/, "");
  const base = tidy(`${brand} ${model}`.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+/, ""), 60) || "device";
  let slug = base;
  for (let i = 2; taken(slug); i++) slug = `${tidy(base, 60 - `-${i}`.length)}-${i}`;
  return slug;
}
