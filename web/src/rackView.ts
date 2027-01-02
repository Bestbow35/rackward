// What the Racks page says about hardware and cables (decision 0111). Pure: no React, no I/O.
import { isGear, isNetwork, socketFor, socketMap, sockets } from "./gear";
import type { Asset, CableEnd, ManualDeviceInput, Ports, PowerMeter, PowerReport, Rack, RackCable, RackItem, RackItemInput, RackItemKind, TopoLink, TopoNode } from "./api";
import { tc, tn, tr } from "./i18n";
import type { Wire, WireEnd } from "./RackCables";
import { kindNames, type Preset } from "./hardware";
import { BOX_W, HOLE_PX, isBox, isDin, RAIL_PX, sameColumn } from "./boxView";

/** A rack unit is 1.75 inches high. Scale it to the face, excluding the cabinet and rails. */
export function unitPitch(inches: Rack["width"], faceWidth: number, compact: boolean): number {
  return compact ? 30 : Math.round(faceWidth * 1.75 / inches);
}

/** Unzoomed cabinet width, bay width and pixels per rack unit (per hole in a media box, per rail of a wall with DIN rails).
 *  `din` is how wide such a wall is drawn. */
export function rackSize(r: Pick<Rack, "width" | "form">, compact: boolean, din = 0) {
  const rails = 72; // cabinet padding + both number rails
  if (isDin(r)) return { W: din + rails, bayW: din, U: RAIL_PX };
  if (isBox(r)) return { W: BOX_W + rails, bayW: BOX_W, U: HOLE_PX };
  const W = Math.round(560 * (r.width === 10 ? 0.56 : 1));
  return { W, bayW: W - rails, U: unitPitch(r.width, W - rails, compact) };
}

/** The unit under the pointer, counted from the bottom of the bay at its on-screen scale. */
export function unitAt(units: number, bay: Pick<DOMRect, "bottom" | "height">, y: number): number {
  return Math.max(1, Math.min(units, Math.floor((bay.bottom - y) / (bay.height / units)) + 1));
}

// "24 ports" and "2U" in a drawing's name, as the language writes them.
const portsInName = new RegExp(`\\b\\d+(?=${tn(24, "{n} port", "{n} ports").replace("24", "")}\\b)`);
const unitsInName = `\\b${tr("{n}U", { n: "\\d+" })}\\b`;

/** The model printed on a front: what the user typed, else what the device reports, else the drawing's name with
 * the item's own port count and height ("Switch, 24 ports" drawn with 48 is "Switch, 48 ports"). */
export function modelText(it: Pick<RackItem, "model" | "ports" | "height"> & Partial<Pick<RackItem, "shelf_id" | "room_id" | "preset" | "kind" | "cols">>, preset: Preset, node?: TopoNode): string {
  if (it.model) return it.model;
  const reported = node?.model_name || node?.model;
  if (reported) return reported;
  if ((it.shelf_id || (it.room_id && !isGear(preset))) && !it.preset && it.kind) return kindNames[it.kind]; // not the default drawing, itself a shelf with a PC
  let name = it.ports ? preset.name.replace(portsInName, String(it.ports)) : preset.name;
  if (it.cols || it.room_id) name = name.replace(new RegExp(`,? ${unitsInName}`), ""); // in a media box its height is holes, in a room it has none
  else if (it.height !== preset.height && !it.shelf_id) name = name.replace(new RegExp(unitsInName), tr("{n}U", { n: it.height }));
  return preset.vendor ? `${preset.vendor} ${name}` : name;
}

export type Lamp = "up" | "warn" | "down" | "off";

/** A front's status light: up and healthy, up with something to look at, down, or not known. */
export function lampOf(node: TopoNode, ups?: PowerMeter): Lamp {
  if (!node.present) return "off";
  if (node.status === "down") return "down";
  if (node.status !== "up") return "off";
  if (node.health && (node.health.degraded > 0 || node.health.warning > 0)) return "warn";
  if (ups && (ups.state === "on_battery" || ups.state === "off" || ups.low_battery || ups.overload || ups.replace_battery)) return "warn";
  return "up";
}

/** What needs a look on a device, in words ("" = nothing). */
export function troubleOf(node: TopoNode, ups?: PowerMeter): string {
  if (!node.present) return tr("not seen any more");
  if (node.status === "down") return tc("status", "down");
  if (node.status !== "up") return "";
  const h = node.health;
  const out: string[] = [];
  if (ups?.state === "on_battery") out.push(tr("on battery"));
  if (ups?.state === "off") out.push(tr("output off"));
  if (ups?.low_battery) out.push(tr("battery low"));
  if (ups?.overload) out.push(tr("overloaded"));
  if (ups?.replace_battery) out.push(tr("replace the battery"));
  if (h?.degraded) out.push(tr("{n} degraded", { n: h.degraded }));
  if (h?.warning) out.push(tn(h.warning, "{n} warning", "{n} warnings"));
  return out.join(", ");
}

/** Each UPS device's reading; the worst one when a device reports several. */
export function upsByDevice(rep: PowerReport | null): Map<string, PowerMeter> {
  const rank = (m: PowerMeter) => (m.state === "on_battery" ? 0 : m.state === "off" ? 1 : m.low_battery || m.overload || m.replace_battery ? 2 : 3);
  const out = new Map<string, PowerMeter>();
  for (const m of rep?.ups ?? []) {
    const was = out.get(m.device_id);
    if (!was || rank(m) < rank(was)) out.set(m.device_id, m);
  }
  return out;
}

/** A UPS's screen. "ON LINE" means it runs on mains, so it is only said when the UPS itself reports that. */
export function upsScreen(linked: boolean, up: boolean, ups?: PowerMeter): string {
  if (!linked) return "UPS";
  if (!up) return "OFFLINE";
  switch (ups?.state) {
    case "online":
      return "ON LINE";
    case "on_battery":
      return "ON BATT";
    case "bypass":
      return "BYPASS";
    case "off":
      return "OUTPUT OFF";
    default:
      return "REACHABLE";
  }
}

const touches = (c: RackCable, items: Set<number>) => items.has(c.a_item) || (!!c.b_item && items.has(c.b_item));

/** "a and b", or the one there is. */
const both = (a: string, b: string) => (a && b ? tr("{a} and {b}", { a, b }) : a || b);

/** The question before an item with cables, or a shelf with things on it, leaves its rack ("" = just do it). */
export function removeItemQuestion(name: string, id: number, cables: RackCable[], rack?: Rack, room?: string): string {
  const on = (rack?.items ?? []).filter((it) => it.shelf_id === id);
  const n = cables.filter((c) => touches(c, new Set([id, ...on.map((it) => it.id)]))).length;
  if (!n && !on.length) return "";
  const things = on.length ? tn(on.length, "the thing on it", "the {n} things on it") : "";
  const plugged = !n ? "" : things ? tn(n, "the cable plugged in", "the {n} cables plugged in") : tn(n, "the cable plugged into it", "the {n} cables plugged into it");
  if (room) return tr("Remove {name} from {room}? That also removes {what}. You can undo it.", { name, room, what: both(things, plugged) });
  return tr("Remove {name} from the rack? That also removes {what}. You can undo it.", { name, what: both(things, plugged) });
}

/** The question before a rack is removed: what goes back to the list, and what is deleted. */
export function removeRackQuestion(rack: Rack, cables: RackCable[]): string {
  const linked = rack.items.filter((it) => it.device_id).length;
  const other = rack.items.length - linked;
  const n = cables.filter((c) => touches(c, new Set(rack.items.map((it) => it.id)))).length;
  const lost = both(other ? tn(other, "{n} item that isn't linked to a device", "{n} items that aren't linked to a device") : "", n ? tn(n, "{n} cable", "{n} cables") : "");
  return [
    tr("Remove {name}?", { name: rack.name }),
    linked ? tn(linked, "{n} linked device goes back to the list.", "{n} linked devices go back to the list.") : "",
    lost ? tn(other + n, "{what} is deleted.", "{what} are deleted.", { what: lost }) : "",
    linked || lost ? tr("You can undo it.") : "",
  ]
    .filter(Boolean)
    .join(" ");
}

const portKey = (e: WireEnd) => `${e.item}:${e.port}`;

/** The wires to light up for an item: those plugged into it, followed through patch panels to where they really go. */
export const wiresOf = (wires: Wire[], item: number, panels: Set<number>): Set<string> => wiresFrom(wires, (w) => w.a.item === item || w.b?.item === item, panels);

/** The wires a test picks, each followed through patch panels to where it really goes. */
export function wiresFrom(wires: Wire[], starts: (w: Wire) => boolean, panels: Set<number>): Set<string> {
  const byPort = new Map<string, Wire>();
  for (const w of wires) for (const e of [w.a, w.b]) if (e) byPort.set(portKey(e), w);
  const out = new Set<string>();
  const queue = wires.filter(starts);
  for (let w = queue.pop(); w; w = queue.pop()) {
    if (out.has(w.key)) continue;
    out.add(w.key);
    for (const e of [w.a, w.b]) {
      if (!e || !panels.has(e.item)) continue;
      const through = e.port.startsWith("r") ? e.port.slice(1) : `r${e.port}`; // the other side of the same port
      const next = byPort.get(`${e.item}:${through}`);
      if (next) queue.push(next);
    }
  }
  return out;
}

/** A place a run passes: an item, with the port the cable comes in at and the one it leaves by, or outside the rack. */
export interface Stop {
  item?: number;
  in?: string;
  out?: string;
  exit?: string;
  room?: number; // the room it ends at, when that is all that is known
}
/** A whole run, end to end: legs[i] joins stops[i] and stops[i + 1]. */
export interface Run {
  stops: Stop[];
  legs: Wire[];
}

/** The run a wire belongs to, followed both ways through patch panels (front n to back n). It starts at hardware when
 * one end is hardware, and ends outside the rack when it leaves it. */
export function runOf(wires: Wire[], wire: Wire, panels: Set<number>): Run {
  const byPort = new Map<string, Wire>();
  for (const w of wires) for (const e of [w.a, w.b]) if (e) byPort.set(portKey(e), w);
  const seen = new Set([wire.key]);
  const walk = (from: Wire, to: WireEnd | undefined): Run => {
    const run: Run = { stops: [], legs: [] };
    for (let w = from, e = to; ; ) {
      if (!e) {
        run.stops.push({ exit: w.exit ?? "", ...(w.room ? { room: w.room } : {}) });
        return run;
      }
      const through = e.port.startsWith("r") ? e.port.slice(1) : `r${e.port}`;
      const next = panels.has(e.item) ? byPort.get(`${e.item}:${through}`) : undefined;
      if (!next || seen.has(next.key)) {
        run.stops.push({ item: e.item, in: e.port });
        return run;
      }
      seen.add(next.key);
      run.stops.push({ item: e.item, in: e.port, out: through });
      run.legs.push(next);
      e = portKey(next.a) === `${e.item}:${through}` ? next.b : next.a;
      w = next;
    }
  };
  const flip = (r: Run): Run => ({ stops: r.stops.map((s) => ({ ...s, in: s.out, out: s.in })).reverse(), legs: [...r.legs].reverse() });
  const before = flip(walk(wire, wire.a));
  const after = walk(wire, wire.b);
  const run: Run = { stops: [...before.stops, ...after.stops], legs: [...before.legs, wire, ...after.legs] };
  const rank = (s: Stop) => (s.item === undefined ? 2 : panels.has(s.item) ? 1 : 0);
  return rank(run.stops[0]!) > rank(run.stops[run.stops.length - 1]!) ? flip(run) : run;
}

/** Where a cable plugged in at a port really starts: that port, or through patch panels the hardware behind it.
 * undefined = nothing is plugged in behind the panel. */
export function originOf(from: WireEnd, wires: Wire[], panels: Set<number>): WireEnd | undefined {
  if (!panels.has(from.item)) return from;
  const through = from.port.startsWith("r") ? from.port.slice(1) : `r${from.port}`;
  const w = wires.find((x) => [x.a, x.b].some((e) => e && e.item === from.item && e.port === through));
  if (!w) return undefined;
  const s = runOf(wires, w, panels).stops[0]!; // hardware first, when an end is hardware
  return s.item === undefined || panels.has(s.item) ? undefined : { item: s.item, port: s.out ?? s.in ?? "" };
}

/** A device's own name for a port of a rack drawing; "" when it isn't known (its "nic"). */
export function interfaceAt(port: string, live?: Ports): string {
  return live?.ports.find((p) => p.name === port)?.name ?? socketMap(live).port.get(port) ?? "";
}

/** The link already known between a port and a device: a cable drawn there is tied to it, not added to the map again. */
export function knownLink(links: TopoLink[], near: CableEnd, far: CableEnd): TopoLink | undefined {
  const is = (e: TopoLink["a"], x: CableEnd) => e.device_id === x.device_id && (!x.interface || e.interface === x.interface);
  return links.find((l) => (is(l.a, near) && is(l.b, far)) || (is(l.b, near) && is(l.a, far)));
}

/** What the form to add a rack item to the map starts with (decision 0172). */
export function deviceFrom(it: RackItem, p: Preset, kind: ManualDeviceInput["kind"]): ManualDeviceInput {
  const model = modelText(it, p);
  const base = { name: (it.label || model).slice(0, 100), kind, mgmt_ip: "" };
  if (isGear(p))
    return {
      ...base, gear: p.gear.id, parts: it.parts, vendor: p.vendor ?? "", model: p.gear.model,
      ports: sockets(p.faces).filter((s) => isNetwork(s) && !(s.shared && s.type !== "rj45")).length,
    };
  const sfp = p.look.t === "switch" ? (p.look.sfp ?? 0) : 0;
  return { ...base, vendor: it.model ? "" : (p.vendor ?? ""), model: (it.model || (p.vendor ? p.name : "")).slice(0, 100), ports: Math.min(96, (it.ports || p.ports || 0) + sfp) };
}

/** The port a cable on a simple drawing ("p7", "s1") goes to once the item is a device added by hand with Port1…PortN:
 * the cages come after the copper ports. undefined = it stays as it is. */
export function handPort(port: string, copper: number, ports: number): string | undefined {
  const m = /^([ps])(\d+)$/.exec(port);
  if (!m) return undefined;
  const n = Number(m[2]) + (m[1] === "s" ? copper : 0);
  return n <= ports ? `Port${n}` : undefined;
}

/** The discovered link a run carries: the one a cable is tied to, else the only one seen at the port it starts or ends at. */
export function linkOfRun(run: Run, links: TopoLink[], deviceOf: (item: number) => string | undefined): TopoLink | undefined {
  const tied = run.legs.find((w) => w.link)?.link;
  if (tied) return tied;
  for (const s of run.stops) {
    const dev = s.item === undefined ? undefined : deviceOf(s.item);
    const port = s.in ?? s.out;
    if (!dev || !port) continue;
    const at = links.filter((l) => [l.a, l.b].some((e) => e.device_id === dev && e.interface === port));
    if (at.length === 1) return at[0];
  }
  return undefined;
}

/** The end of that link that isn't in the racks, when exactly one end isn't: what is at the far end of the cable. */
export function farEnd(run: Run, link: TopoLink | undefined, deviceOf: (item: number) => string | undefined): TopoLink["a"] | undefined {
  if (!link) return undefined;
  const here = new Set(run.stops.map((s) => (s.item === undefined ? undefined : deviceOf(s.item))));
  const away = [link.a, link.b].filter((e) => !here.has(e.device_id));
  return away.length === 1 ? away[0] : undefined;
}

/** What plugging a cable in hand into a port with a discovered link does (decision 0111): a free patch panel front
 * describes the whole run (the route form); anything else is saved as the cable the user says it is, tied to the
 * link when the link is known to run through it. */
export function plugIntoLink(from: WireEnd, at: WireEnd, w: Wire, panels: Set<number>, cables: RackCable[]): { route: Wire } | { cable: { link_id?: string } } {
  const link = w.link!.id;
  const flipped: Wire = w.b && portKey(w.b) === portKey(at) ? { ...w, a: w.b, b: w.a } : w;
  const front = panels.has(from.item) && !from.port.startsWith("r");
  const backTaken = cables.some((c) => (c.a_item === from.item && c.a_port === `r${from.port}`) || (c.b_item === from.item && c.b_port === `r${from.port}`));
  if (front && !backTaken) return { route: flipped };
  return { cable: panels.has(from.item) || flipped.b?.item === from.item ? { link_id: link } : {} };
}

// --- where things fit (internal/store/rack.go has the same rules, and the last word) ---

export type Face = "front" | "rear";
type Placed = Pick<RackItem, "kind" | "height"> & Partial<Pick<RackItem, "side" | "depth" | "mount" | "across" | "cols">>;

const halfDepth = new Set<RackItemKind>(["switch", "router", "patch", "pdu", "kvm", "cable", "blank", "fan", "other"]);
const holds = new Set<RackItemKind>(["shelf", "computer", "other"]);
const neverOnShelf = new Set<RackItemKind>(["patch", "shelf", "cable", "blank", "fan", "console"]);
export const MAX_ON_SHELF = 12;

export const sideOf = (it: Pick<RackItem, "side">): Face => it.side ?? "front";
export const fullDepth = (it: Pick<RackItem, "kind" | "depth">) => (it.depth ? it.depth === "full" : !halfDepth.has(it.kind));

/** Can other things stand on it? Only what is drawn as a shelf or a Raspberry Pi mount. */
export const isShelf = (it: RackItem, look: Preset["look"]) => !it.shelf_id && !it.mount && holds.has(it.kind) && (look.t === "shelf" || look.t === "pi");
export const canShelve = (kind: RackItemKind) => !neverOnShelf.has(kind);
export const onShelf = (r: Pick<Rack, "items">, shelf: number) => r.items.filter((it) => it.shelf_id === shelf).sort((a, b) => (a.slot ?? 0) - (b.slot ?? 0));

/** How many of a rack's units have something in them, on either side; how many DIN rails have something on them. */
export function usedUnits(r: Rack): number {
  const used = new Set<number>();
  for (const it of r.items) if (!isDin(r) || it.shelf_id) for (let u = it.position; u < it.position + it.height; u++) used.add(u);
  return used.size;
}

const overlap = (a: { position: number; height: number }, b: { position: number; height: number }) =>
  a.position < b.position + b.height && b.position < a.position + a.height;

/** Positions where an item fits, highest first. */
export function freeStarts(r: Rack, it: Placed, except = 0): number[] {
  const out: number[] = [];
  if (isDin(r)) return out; // things are clipped on a rail, which holds them like a shelf
  for (let position = r.units - it.height + 1; position >= 1; position--) {
    const here = { position, height: it.height };
    // In a box, things that take different thirds of the width share holes; a rack has its two faces.
    const clash = (o: RackItem) => (isBox(r) ? sameColumn(o, it) : sideOf(o) === sideOf(it) || fullDepth(o) || fullDepth(it));
    if (!r.items.some((o) => o.id !== except && !o.shelf_id && overlap(o, here) && clash(o))) out.push(position);
  }
  return out;
}

/** Where an item goes with the up or down arrow: the next free place that way. */
export function nudge(r: Rack, it: RackItem, up: boolean): number | undefined {
  const starts = freeStarts(r, it, it.id);
  return up ? starts.filter((p) => p > it.position).pop() : starts.find((p) => p < it.position);
}

/** Can two mounted items change places? Neighbours always can; others when each fits where the other was. */
export function canSwap(racks: Rack[], a: RackItem, b: RackItem): boolean {
  if (a.id === b.id || a.shelf_id || b.shelf_id) return false;
  const rackOf = (it: RackItem) => racks.find((q) => q.id === it.rack_id);
  const [ra, rb] = [rackOf(a), rackOf(b)];
  if (ra && rb && (ra.form ?? "") !== (rb.form ?? "")) return false; // holes and units differ
  const same = a.rack_id === b.rack_id && sideOf(a) === sideOf(b) && (a.across ?? "") === (b.across ?? "");
  if (same && a.height !== b.height && (a.position + a.height === b.position || b.position + b.height === a.position)) return true;
  const fits = (x: RackItem, at: RackItem) => {
    const r = racks.find((q) => q.id === at.rack_id);
    if (!r) return false;
    const without = { ...r, items: r.items.filter((it) => it.id !== a.id && it.id !== b.id) };
    // The place trades; each stays the way up it was.
    return freeStarts(without, { ...x, side: at.side, across: at.across }).includes(at.position);
  };
  return fits(a, b) && fits(b, a) && !(same && overlap({ position: b.position, height: a.height }, { position: a.position, height: b.height }));
}

/** A suggestion only at creation. Reordering hardware never changes a printed ID. */
export function nextPanelID(items: RackItem[]): string {
  const used = new Set(items.map((it) => it.panel_id));
  const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ";
  for (const prefix of ["", ...letters]) {
    for (const letter of letters) if (!used.has(prefix + letter)) return prefix + letter;
  }
  return "";
}

export function panelName(it: RackItem, name: string): string {
  return it.panel_id && it.panel_id !== name ? `${it.panel_id} · ${name}` : name;
}

/** A copy's name: "node-1" → "node-2", the next number nobody has; a name with no number isn't copied. */
export function copyLabel(label: string, taken: Set<string>): string {
  const m = /^(.*?)(\d+)$/.exec(label);
  if (!m) return "";
  for (let n = Number(m[2]) + 1; ; n++) {
    const next = m[1] + String(n).padStart(m[2]!.length, "0");
    if (!taken.has(next)) return next;
  }
}

/** Is a port drawn on this side of the rack? Patch panels have a jack on both; servers and UPSes show theirs on both. */
export function portOn(face: Face, e: WireEnd, it: RackItem | undefined, preset: Preset | undefined, live?: Ports): boolean {
  if (!it) return false;
  if (it.shelf_id) return true;
  const look = preset?.look;
  // An exact model says what is on its back; what is only there ends at the item's edge on the front.
  if (sideOf(it) !== face && it.kind !== "patch" && preset && isGear(preset) && preset.faces.rear) return fullDepth(it) && !!socketFor(e.port, { rear: preset.faces.rear }, live, preset.gear.id);
  const back = /^r\d+$/.test(e.port);
  if (sideOf(it) === face) return !back;
  if (it.kind === "patch") return back;
  return fullDepth(it) && !!look && ["server", "blade", "pc", "ups"].includes(look.t);
}

// --- coloring the racks ---

export type Tinting = "status" | "power" | "ports" | "warranty";
export interface Tint {
  level: "none" | "ok" | "warn" | "bad" | "l1" | "l2" | "l3" | "l4"; // l1–l4: little to a lot
  text: string;
}

export function tintsFor(how: Tinting, racks: Rack[], data: { live: Map<string, Ports>; cables: RackCable[]; power: PowerReport | null; assets: Asset[]; portsOf: (it: RackItem) => number }): Map<number, Tint> {
  const out = new Map<number, Tint>();
  const items = racks.flatMap((r) => r.items);
  if (how === "power") {
    const draw = (it: RackItem) => data.power?.devices?.find((d) => (!!it.device_id && d.device_id === it.device_id) || d.rack_item_id === it.id)?.watts;
    const most = Math.max(1, ...items.map((it) => draw(it) ?? 0));
    for (const it of items) {
      const w = draw(it);
      if (w !== undefined) out.set(it.id, { level: (["l1", "l2", "l3", "l4"] as const)[Math.min(3, Math.floor((w / most) * 4))]!, text: `${Math.round(w)} W` });
      else if (it.device_id) out.set(it.id, { level: "none", text: tr("not measured") });
    }
  }
  if (how === "ports") {
    const plugged = new Map<number, Set<string>>();
    const plug = (item: number | undefined, port: string | undefined) => item && port && !port.startsWith("r") && plugged.set(item, (plugged.get(item) ?? new Set()).add(port));
    for (const c of data.cables) (plug(c.a_item, c.a_port), plug(c.b_item, c.b_port));
    for (const it of items) {
      const phys = (it.device_id && data.live.get(it.device_id)?.ports.filter((p) => p.physical)) || [];
      const total = phys.length || data.portsOf(it);
      if (!total) continue;
      const used = phys.length ? phys.filter((p) => p.oper_up).length : Math.min(total, plugged.get(it.id)?.size ?? 0);
      const share = used / total;
      out.set(it.id, { level: total < 4 ? "ok" : share >= 0.9 ? "bad" : share >= 0.7 ? "warn" : "ok", text: tr("{used} / {total} ports", { used, total }) });
    }
  }
  if (how === "warranty") {
    const byDevice = new Map(data.assets.filter((a) => a.device_id).map((a) => [a.device_id!, a]));
    for (const it of items) {
      if (!it.device_id) continue;
      const a = byDevice.get(it.device_id);
      if (!a || a.warranty === "none") out.set(it.id, { level: "none", text: tr("no date") });
      else if (a.warranty === "ended") out.set(it.id, { level: "bad", text: tr("ended") });
      else out.set(it.id, { level: a.warranty === "ending" ? "warn" : "ok", text: a.warranty_days === undefined ? tr("covered") : tn(a.warranty_days, "{n} day left", "{n} days left") });
    }
  }
  return out;
}

/** The items a search finds: by name, model, address or rack. */
export function findItems(q: string, racks: Rack[], textOf: (it: RackItem) => string): number[] {
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return [];
  return racks.flatMap((r) =>
    [...r.items]
      .sort((a, b) => b.position - a.position)
      .filter((it) => {
        const t = `${textOf(it)} ${r.name}`.toLowerCase();
        return words.every((w) => t.includes(w));
      })
      .map((it) => it.id),
  );
}

/** What dragging an item somewhere sends: off a shelf unless it is put on one. */
export const placeAt = (it: RackItemInput, at: { rack_id: number; position: number; side: Face; height?: number }): RackItemInput => ({ ...it, shelf_id: 0, slot: 0, orientation: undefined, ...at, height: at.height ?? it.height });
