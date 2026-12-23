// Cables in the rack view (decision 0019): which to draw (cables typed in,
// discovered links not yet routed), where (measured from the drawn ports,
// across every rack on the page), and the forms to describe them.
// Within a rack, short runs sag between ports and long runs go down the
// nearer cable channel; between racks, cables go up the channel, over the
// tops and down the other rack; a cable that leaves the rack goes up and out
// through the top, with a count per side.
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode, type RefObject } from "react";
import { api, type Ports, type Rack, type RackCable, type RackItem, type TopoLink, type TopoNode } from "./api";
import { cableHex, guessMedia, mediaNames, speedBands, speedChoices, speedColor, speedText, UNKNOWN_SPEED, type Media } from "./cables";
import { createPortal } from "react-dom";
import { gearLibrary, gearOf, gearPortText } from "./gear";
import { presetFor } from "./hardware";
import { RunCard, type RunNames } from "./RackRoute";
import { runOf } from "./rackView";
import { Icon } from "./Icons";
import { SaveStatus, useSavedValue } from "./autosave";

export interface WireEnd {
  item: number;
  port: string;
}

export interface Wire {
  key: string;
  a: WireEnd;
  b?: WireEnd;
  exit?: string; // the cable leaves the rack, to here
  physical: string; // the cable's own color (hex)
  media: Media;
  speed: number;
  down: boolean; // a discovered link that is down
  idle: boolean; // plugged into a port with no link right now
  rear: boolean; // runs behind the rack (a patch panel's back)
  title: string;
  cable?: RackCable;
  link?: TopoLink;
}

export type ColorMode = "speed" | "color";

const isRear = (port: string) => /^r\d+$/.test(port);
export const sourceName: Record<string, string> = { lldp: "found by LLDP", lacp: "found by LACP", fdb: "found by MAC table", manual: "added by hand" };

/** A port's name for people: "port 7", "SFP 2", "back of 12", or the interface name. */
export function portName(port: string): string {
  if (port === "nic") return "network port";
  if (port === "bmc") return "management port (iLO / iDRAC)";
  if (/^\d+$/.test(port)) return `port ${port}`;
  if (/^r\d+$/.test(port)) return `back of port ${port.slice(1)}`;
  if (/^p\d+$/.test(port)) return `port ${port.slice(1)}`;
  if (/^s\d+$/.test(port)) return `SFP ${port.slice(1)}`;
  return port;
}

export function itemName(it: RackItem | undefined, byId: Map<string, TopoNode>): string {
  if (!it) return "?";
  const n = it.device_id ? byId.get(it.device_id) : undefined;
  return it.label || n?.name || it.model || presetFor(it.kind, it.preset, it.height).name;
}

const natural = (x: string, y: string) => x.localeCompare(y, undefined, { numeric: true });

/** The port a device's end of a link is drawn at: a bond (bond0, LAG1) is
 * resolved to one of its member ports, so each member link gets its own jack
 * (in port order: the first link on the other side gets the first member).
 * An end with no port at all is the device's network port, "nic". */
export function endResolver(links: TopoLink[], live: Map<string, Ports>) {
  const members = (dev: string, bond: string) =>
    (live.get(dev)?.ports ?? [])
      .filter((p) => p.physical && p.bond_parent === bond)
      .map((p) => p.name)
      .sort(natural);
  const assign = new Map<string, string>(); // `${link}|${dev}` → member
  const groups = new Map<string, { link: TopoLink; other: string }[]>();
  for (const l of links)
    for (const [me, other] of [
      [l.a, l.b],
      [l.b, l.a],
    ] as const) {
      if (!me.interface || members(me.device_id, me.interface).length === 0) continue;
      const k = `${me.device_id}|${me.interface}`;
      groups.set(k, [...(groups.get(k) ?? []), { link: l, other: `${other.device_id}|${other.interface}` }]);
    }
  for (const [k, list] of groups) {
    const [dev, bond] = k.split("|") as [string, string];
    const ms = members(dev, bond);
    list.sort((x, y) => natural(x.other, y.other));
    list.forEach((x, i) => ms[i] && assign.set(`${x.link.id}|${dev}`, ms[i]!));
  }
  return (linkId: string | undefined, dev: string | undefined, iface: string): string => {
    if (!iface) return "nic";
    if (linkId && dev) return assign.get(`${linkId}|${dev}`) ?? iface;
    return iface;
  };
}

/** Everything to draw: cables typed in, then discovered links nobody routed yet. */
export function buildWires(opts: {
  racks: Rack[];
  cables: RackCable[];
  links: TopoLink[];
  byId: Map<string, TopoNode>;
  live: Map<string, Ports>;
  showFound: boolean;
  /** Management controller device → the rack item it manages (its "bmc" port). */
  bmcItem?: Map<string, number>;
}): Wire[] {
  const { racks, cables, links, byId, live, showFound, bmcItem } = opts;
  const items = new Map<number, RackItem>();
  for (const r of racks) for (const it of r.items) items.set(it.id, it);
  const mounted = new Map<string, RackItem>();
  for (const it of items.values()) if (it.device_id) mounted.set(it.device_id, it);
  const linkById = new Map(links.map((l) => [l.id, l]));
  const resolve = endResolver(links, live);
  const livePort = (e: WireEnd) => {
    const it = items.get(e.item);
    return it?.device_id ? live.get(it.device_id)?.ports.find((p) => p.name === e.port) : undefined;
  };
  const gearText = (e: WireEnd) => {
    const it = items.get(e.item);
    return it && gearPortText(gearOf(it, it.device_id ? live.get(it.device_id) : undefined, gearLibrary()), e.port);
  };
  // The port's own name, with its faceplate position's ("Port7 (1gb 1)", decision 0083).
  const name = (e: WireEnd) => `${itemName(items.get(e.item), byId)} ${livePort(e)?.display ?? gearText(e) ?? portName(e.port)}`;

  const out: Wire[] = [];
  const used = new Set<string>();
  const routed = new Set<string>();
  for (const c of cables) {
    if (!items.has(c.a_item) || (c.b_item && !items.has(c.b_item))) continue;
    // A cable saved on a bond is drawn at the member its link resolves to.
    const at = (item: number, port: string) => ({ item, port: c.link_id ? resolve(c.link_id, items.get(item)?.device_id, port) : port });
    const a = at(c.a_item, c.a_port);
    const b = c.b_item ? at(c.b_item, c.b_port!) : undefined;
    used.add(`${a.item}:${a.port}`);
    if (b) used.add(`${b.item}:${b.port}`);
    if (c.link_id) routed.add(c.link_id);
    const link = c.link_id ? linkById.get(c.link_id) : undefined;
    const pa = livePort(a);
    const pb = b ? livePort(b) : undefined;
    const speed = c.speed_mbps || (pa?.oper_up ? pa.speed_mbps : 0) || (pb?.oper_up ? pb.speed_mbps : 0) || link?.speed_mbps || 0;
    const media = (c.media as Media) || guessMedia(pa?.kind ?? pb?.kind, a.port);
    const down = link?.status === "down";
    const idle = !link && ((!!pa && !pa.oper_up) || (!!pb && !pb.oper_up));
    out.push({
      key: `c${c.id}`,
      a,
      b,
      exit: b ? undefined : c.exit,
      physical: cableHex[c.color] ?? c.color,
      media,
      speed,
      down,
      idle,
      rear: isRear(a.port) || (!!b && isRear(b.port)),
      title: `${c.label ? `${c.label} · ` : ""}${name(a)} → ${b ? name(b) : `leaves the rack: ${c.exit}`} · ${speed ? speedText(speed) : "speed unknown"} ${media}${
        down ? " · down" : ""
      }${idle ? " · no link right now" : ""} · click to edit`,
      cable: c,
      link,
    });
  }
  if (!showFound) return out;
  // Where a device's end of a link is in the racks: its own item, or (for an
  // iLO / iDRAC) its server's management port.
  const place = (dev: string, iface: string, link: string): WireEnd | undefined => {
    const it = mounted.get(dev);
    if (it) return { item: it.id, port: resolve(link, dev, iface) };
    const host = bmcItem?.get(dev);
    return host !== undefined && items.has(host) ? { item: host, port: "bmc" } : undefined;
  };
  for (const l of links) {
    if (routed.has(l.id)) continue;
    let a = place(l.a.device_id, l.a.interface, l.id);
    let b = place(l.b.device_id, l.b.interface, l.id);
    let eb = l.b;
    if (!a && b) [a, b, eb] = [b, undefined, l.a];
    if (!a) continue;
    if (used.has(`${a.item}:${a.port}`) || (b && used.has(`${b.item}:${b.port}`))) continue;
    const other = byId.get(eb.device_id)?.name || byId.get(eb.device_id)?.mgmt_ip || "an unnamed device";
    const pa = livePort(a);
    const pb = b ? livePort(b) : undefined;
    out.push({
      key: `l${l.id}`,
      a,
      b,
      exit: b ? undefined : other,
      physical: "#7f8ea3",
      media: guessMedia(pa?.kind ?? pb?.kind, a.port),
      speed: (pa?.oper_up ? pa.speed_mbps : 0) || l.speed_mbps || 0,
      down: l.status === "down",
      idle: false,
      rear: false,
      title: `${name(a)} ↔ ${b ? name(b) : other} · ${l.speed_mbps ? speedText(l.speed_mbps) : "speed unknown"} · ${sourceName[l.source] ?? l.source}${
        l.status === "down" ? " · down" : ""
      } · click to route it`,
      link: l,
    });
  }
  return out;
}

/** The color a wire is drawn in. */
export function wireColor(w: Wire, mode: ColorMode): string {
  if (w.down) return "#d93a3a";
  if (mode === "color") return w.physical;
  return w.speed ? speedColor(w.speed) : UNKNOWN_SPEED;
}

type P = { x: number; y: number; over?: boolean }; // over: the back of a panel seen from the front, at its top edge
type Box = { l: number; r: number; t: number; b: number; top?: number };

/** A run through the points with rounded corners (cable-manager style). */
function ortho(pts: P[], radius = 7): string {
  const ps: P[] = [];
  for (const p of pts) {
    const q = ps[ps.length - 1];
    if (!q || Math.abs(p.x - q.x) > 0.5 || Math.abs(p.y - q.y) > 0.5) ps.push(p);
  }
  if (ps.length < 2) return "";
  let d = `M${ps[0]!.x},${ps[0]!.y}`;
  for (let i = 1; i < ps.length - 1; i++) {
    const a = ps[i - 1]!;
    const p = ps[i]!;
    const b = ps[i + 1]!;
    const la = Math.hypot(p.x - a.x, p.y - a.y);
    const lb = Math.hypot(b.x - p.x, b.y - p.y);
    const r = Math.min(radius, la / 2, lb / 2);
    d += ` L${p.x - ((p.x - a.x) / la) * r},${p.y - ((p.y - a.y) / la) * r} Q${p.x},${p.y} ${p.x + ((b.x - p.x) / lb) * r},${p.y + ((b.y - p.y) / lb) * r}`;
  }
  const z = ps[ps.length - 1]!;
  return `${d} L${z.x},${z.y}`;
}

/** An end of a cable as drawn: the port, its item's box, and whether it's a patch panel's back. */
type End = { p: P; box: Box; rear: boolean };

/** Where a cable leaves its item toward dir (-1 up, +1 down): the item's edge (a panel's back is already there). */
const edgeY = (e: End, dir: number) => (e.rear ? e.p.y : dir > 0 ? e.box.b - 1 : e.box.t + 1);

/** The cable channels start this far out on the rails, so the cables in them don't cover status lights and names. */
const CHANNEL = 5;

/** Short hops hang between the ports; longer runs go out along the item's
 * edge, down the nearer cable channel and back in. */
function inRack(a: End, b: End, bay: Box, lane: number): string {
  const dx = b.p.x - a.p.x;
  const dy = b.p.y - a.p.y;
  if (!a.rear && !b.rear && Math.abs(dy) < 6 && Math.abs(dx) < 160) {
    const sag = 10 + Math.min(26, Math.abs(dx) * 0.12);
    return `M${a.p.x},${a.p.y} C${a.p.x},${a.p.y + sag} ${b.p.x},${b.p.y + sag} ${b.p.x},${b.p.y}`;
  }
  if (!a.rear && !b.rear && Math.abs(dy) < 75 && Math.abs(dx) < 150) {
    const s = Math.sign(dy) || 1;
    const k = Math.min(24, Math.abs(dy) / 2 + 8);
    return `M${a.p.x},${a.p.y} C${a.p.x},${a.p.y + s * k} ${b.p.x},${b.p.y - s * k} ${b.p.x},${b.p.y}`;
  }
  const dir = Math.sign(dy) || 1;
  const ya = edgeY(a, dir);
  const yb = edgeY(b, -dir);
  const left = (a.p.x + b.p.x) / 2 < (bay.l + bay.r) / 2;
  const cx = left ? bay.l - CHANNEL + lane : bay.r + CHANNEL - lane;
  return ortho([a.p, { x: a.p.x, y: ya }, { x: cx, y: ya }, { x: cx, y: yb }, { x: b.p.x, y: yb }, b.p]);
}

/** Where cables leaving a rack end: just above its cabinet. */
const exitY = (bay: Box) => (bay.top ?? bay.t - 12) - 4;

/** Up the channel and out of the top of the rack. */
function exitPath(a: End, bay: Box, cx: number): string {
  const ya = edgeY(a, -1);
  return ortho([a.p, { x: a.p.x, y: ya }, { x: cx, y: ya }, { x: cx, y: exitY(bay) }]);
}

/** Between racks: up and over the tops when side by side; through the gap
 * between them when one is above the other. */
function betweenRacks(a: End, b: End, A: Box, B: Box, lane: number): string {
  const below = B.t > A.b;
  const above = A.t > B.b;
  if (below || above) {
    const [u, l, U, L] = below ? [a, b, A, B] : [b, a, B, A];
    const toRight = (L.l + L.r) / 2 > (U.l + U.r) / 2;
    const ux = toRight ? U.r + CHANNEL - lane : U.l - CHANNEL + lane;
    const lx = toRight ? L.l - CHANNEL + lane : L.r + CHANNEL - lane;
    const gap = U.b + 14 + lane;
    const ya = edgeY(u, 1);
    const yb = edgeY(l, -1);
    return ortho([u.p, { x: u.p.x, y: ya }, { x: ux, y: ya }, { x: ux, y: gap }, { x: lx, y: gap }, { x: lx, y: yb }, { x: l.p.x, y: yb }, l.p]);
  }
  const toRight = (B.l + B.r) / 2 > (A.l + A.r) / 2;
  const ax = toRight ? A.r + CHANNEL - lane : A.l - CHANNEL + lane;
  const bx = toRight ? B.l - CHANNEL + lane : B.r + CHANNEL - lane;
  const top = Math.min(A.t, B.t) - 12 - lane;
  const ya = edgeY(a, -1);
  const yb = edgeY(b, -1);
  return ortho([a.p, { x: a.p.x, y: ya }, { x: ax, y: ya }, { x: ax, y: top }, { x: bx, y: top }, { x: bx, y: yb }, { x: b.p.x, y: yb }, b.p]);
}

/** Draws every wire over the racks. Measures in its container's own (unscaled)
 * coordinates, so a zoom transform on it needs no re-measuring. The container
 * is the SVG's parent: its own ref is attached before this effect runs, a
 * parent's ref isn't. */
export function CableOverlay({ wires, all, panels, names, itemRack, mode, layoutKey, interactive, active, lit, behind, tips, taps, onWire }: {
  wires: Wire[];
  all: Wire[]; // every wire, also the ones only the other side of the rack shows: a run is told whole
  panels: Set<number>;
  names: RunNames;
  itemRack: Map<number, number>;
  mode: ColorMode;
  layoutKey: string;
  interactive: boolean; // cables take clicks (cabling mode, no cable in hand)
  active?: string; // the wire being edited: the others fade
  lit?: Set<string>; // the selected hardware's wires: every other wire steps back (decisions 0111, 0113)
  behind: boolean; // the racks are seen from the rear: backs of patch panels are in plain sight
  tips: boolean; // pointing at a cable tells its run (not with a cable in hand)
  taps: boolean; // a finger's tap on a cable tells it too
  onWire: (w: Wire) => void;
}) {
  const [geo, setGeo] = useState<{ pts: Record<string, P>; items: Record<number, Box>; bays: Record<number, Box>; w: number; h: number }>({
    pts: {},
    items: {},
    bays: {},
    w: 0,
    h: 0,
  });
  const svgRef = useRef<SVGSVGElement>(null);
  const wiresKey = wires.map((w) => w.key + ":" + w.a.item + w.a.port + (w.b ? `${w.b.item}${w.b.port}` : w.exit)).join("|");
  useLayoutEffect(() => {
    const el = svgRef.current?.parentElement;
    if (!el) return;
    const measure = () => {
      const base = el.getBoundingClientRect();
      const k = el.offsetWidth ? base.width / el.offsetWidth : 1; // the zoom transform, if any
      const sx = el.scrollLeft - el.clientLeft;
      const sy = el.scrollTop - el.clientTop;
      const rel = (r: DOMRect): Box => ({
        l: (r.left - base.left) / k + sx,
        r: (r.right - base.left) / k + sx,
        t: (r.top - base.top) / k + sy,
        b: (r.bottom - base.top) / k + sy,
      });
      const bays: Record<number, Box> = {};
      el.querySelectorAll<HTMLElement>("[data-rack]").forEach((sec) => {
        const bay = sec.querySelector(".rk-bay");
        const cab = sec.querySelector(".rk-cab");
        // t: the bay's top; the cabinet's top is kept as "top" for cables leaving the rack.
        if (bay) bays[Number(sec.dataset.rack)] = { ...rel(bay.getBoundingClientRect()), top: cab ? rel(cab.getBoundingClientRect()).t : undefined };
      });
      const items: Record<number, Box> = {};
      el.querySelectorAll<HTMLElement>("[data-item]").forEach((it) => {
        items[Number(it.dataset.item)] = rel(it.getBoundingClientRect());
      });
      const pts: Record<string, P> = {};
      const find = (e: WireEnd) => {
        const key = `${e.item}:${e.port}`;
        if (pts[key]) return;
        const q = (k: string) => el.querySelector<HTMLElement>(`[data-pk="${CSS.escape(k)}"]`);
        const direct = q(key);
        const port = direct ?? (isRear(e.port) ? q(`${e.item}:${e.port.slice(1)}`) : null);
        const nics = port ? null : el.querySelector<HTMLElement>(`[data-item="${e.item}"] .hw-nics`);
        const box = items[e.item];
        const target = port ?? nics;
        if (!target) {
          if (box) pts[key] = { x: box.r - 14, y: (box.t + box.b) / 2 };
          return;
        }
        const b = rel(target.getBoundingClientRect());
        // The back of a patch panel: leave from its top edge, above the port.
        pts[key] = port && !direct && box ? { x: (b.l + b.r) / 2, y: box.t + 1, over: true } : { x: (b.l + b.r) / 2, y: (b.t + b.b) / 2 };
      };
      for (const w of wires) {
        find(w.a);
        if (w.b) find(w.b);
      }
      setGeo({ pts, items, bays, w: el.scrollWidth, h: el.scrollHeight });
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    // Each item and rack too: a face that changes size without the whole page changing.
    el.querySelectorAll("[data-rack], [data-item]").forEach((x) => ro.observe(x));
    // Fonts and live ports can move things after the first paint.
    let alive = true;
    const f = window.requestAnimationFrame(measure);
    const t = window.setTimeout(measure, 400);
    void document.fonts?.ready.then(() => alive && measure());
    return () => ((alive = false), ro.disconnect(), window.cancelAnimationFrame(f), window.clearTimeout(t));
  }, [wiresKey, layoutKey]); // eslint-disable-line react-hooks/exhaustive-deps

  const { tip, box } = useCableTip(svgRef, wires, tips, taps);
  const tipWire = tip && wires.find((w) => w.key === tip.key);
  const run = tipWire && runOf(all, tipWire, panels);
  const hot = run && new Set(run.legs.map((w) => w.key));

  // Cables leaving each rack, per side, for the count at the top; a lane per cable in each channel.
  const exits = new Map<string, { x: number; y: number; n: number; names: string[] }>();
  const lanes = new Map<string, number>();
  const lane = (k: string) => {
    const n = lanes.get(k) ?? 0;
    lanes.set(k, n + 1);
    return (n % 6) * 2.5;
  };
  const end = (e: WireEnd): End | undefined => {
    const p = geo.pts[`${e.item}:${e.port}`];
    const box = geo.items[e.item];
    return p && box ? { p, box, rear: !!p.over } : undefined;
  };
  const drawn = wires.map((w) => {
    const a = end(w.a);
    const ra = itemRack.get(w.a.item);
    const A = ra !== undefined ? geo.bays[ra] : undefined;
    if (!a || !A) return null;
    let d: string;
    if (w.b) {
      const b = end(w.b);
      const rb = itemRack.get(w.b.item);
      const B = rb !== undefined ? geo.bays[rb] : undefined;
      if (!b || !B) return null;
      if (ra === rb) {
        const left = (a.p.x + b.p.x) / 2 < (A.l + A.r) / 2;
        d = inRack(a, b, A, lane(`${ra}:${left ? "l" : "r"}`));
      } else d = betweenRacks(a, b, A, B, lane(`x:${Math.min(ra!, rb!)}:${Math.max(ra!, rb!)}`));
    } else {
      const left = a.p.x < (A.l + A.r) / 2;
      const x = left ? A.l - CHANNEL : A.r + CHANNEL;
      const ln = lane(`${ra}:${left ? "l" : "r"}`);
      d = exitPath(a, A, left ? x + ln : x - ln);
      const k = `${ra}:${left ? "l" : "r"}`;
      const e = exits.get(k) ?? { x, y: exitY(A), n: 0, names: [] };
      e.n++;
      if (e.names.length < 24) e.names.push(w.exit ?? "");
      exits.set(k, e);
    }
    const color = wireColor(w, mode);
    return (
      <g
        key={w.key}
        data-wire={w.key}
        data-a={`${w.a.item}:${w.a.port}`}
        data-b={w.b ? `${w.b.item}:${w.b.port}` : undefined}
        className={`wire m-${w.media || "copper"} ${w.cable ? "patch" : "found"} ${w.down ? "down" : ""} ${w.idle ? "idle" : ""} ${w.rear && !behind ? "rear" : ""} ${
          w.b ? "" : "exit"
        } ${active === w.key ? "active" : ""} ${lit?.has(w.key) ? "lit" : ""} ${hot?.has(w.key) ? "hot" : ""} ${color === cableHex.black ? "black" : ""}`}
        onClick={(e) => {
          // A cable drawn across a port mustn't hide it: a click on a port under the cable goes to the port.
          const port = document.elementsFromPoint(e.clientX, e.clientY).find((x) => x instanceof HTMLElement && x.matches(".pt.click"));
          if (port instanceof HTMLElement) port.click();
          else onWire(w);
        }}
      >
        <path className="hit" d={d} />
        <path className="shade" d={d} />
        <path className="core" d={d} style={{ stroke: color }} markerEnd={w.b ? undefined : "url(#rk-up)"} />
        {w.media === "fiber" && <path className="glass" d={d} />}
      </g>
    );
  });

  return (
    <>
    <svg ref={svgRef} className={`rk-wires ${interactive ? "interactive" : ""} ${active ? "has-active" : ""} ${lit ? "has-lit" : ""} ${hot ? "has-hot" : ""}`} width={geo.w} height={geo.h} aria-hidden="true">
      <defs>
        <marker id="rk-up" viewBox="0 0 10 10" refX="5" refY="5" markerWidth="5" markerHeight="5" orient="auto-start-reverse">
          <path d="M0,10 L5,0 L10,10 z" fill="context-stroke" />
        </marker>
      </defs>
      {drawn}
      {[...exits.values()].map((e, i) => (
        <g key={i} className="exit-badge">
          <title>{`Leaves the rack:\n${e.names.join("\n")}${e.n > e.names.length ? `\n… and ${e.n - e.names.length} more` : ""}`}</title>
          <rect x={e.x - 16} y={e.y - 22} width={32} height={15} rx={7.5} />
          <text x={e.x} y={e.y - 11.5} textAnchor="middle">
            ↑ {e.n}
          </text>
        </g>
      ))}
    </svg>
    {run &&
      createPortal(
        <div ref={box} className="rk-run" role="tooltip">
          <RunCard run={run} names={names} panels={panels} more={tip.more} note={tip.note?.includes("·") ? tip.note : undefined} hint={interactive ? (tipWire.cable ? "Click the cable to edit it." : "Click the cable to fill in its route.") : undefined} />
        </div>,
        document.body,
      )}
    </>
  );
}

/** Which cable the pointer is on, and a box that follows it. The cables are found by geometry, not by catching the
 * pointer: hardware and ports under a cable keep their clicks and drags. On a port, it is the cable plugged in there. */
function useCableTip(svgRef: RefObject<SVGSVGElement | null>, wires: Wire[], on: boolean, taps: boolean) {
  const [tip, setTip] = useState<{ key: string; more: number; note?: string } | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const at = useRef({ x: 0, y: 0 });
  const place = () => {
    const el = box.current;
    if (!el) return;
    const { x, y } = at.current;
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    const left = x + 16 + w > window.innerWidth - 8 ? x - 16 - w : x + 16;
    const top = y + 18 + h > window.innerHeight - 8 ? y - 14 - h : y + 18;
    el.style.left = `${Math.max(8, Math.min(left, window.innerWidth - w - 8))}px`;
    el.style.top = `${Math.max(8, top)}px`;
  };
  useLayoutEffect(place, [tip]);
  const latest = useRef(wires);
  latest.current = wires;
  useEffect(() => {
    const root = svgRef.current?.parentElement;
    if (!root || !on) return;
    let frame = 0;
    let wait = 0;
    let shown = "";
    let coming = "";
    // The browser's own tooltip of a port would cover the box: its text moves into it while the pointer is there.
    let quiet: { el: HTMLElement; title: string } | undefined;
    const hush = (el?: HTMLElement) => {
      if (quiet?.el === el) return quiet?.title;
      if (quiet && !quiet.el.title) quiet.el.title = quiet.title;
      quiet = el?.title ? { el, title: el.title } : undefined;
      el?.removeAttribute("title");
      return quiet?.title;
    };
    const hide = () => {
      window.cancelAnimationFrame(frame);
      window.clearTimeout(wait);
      frame = 0;
      hush();
      shown = coming = "";
      setTip(null);
    };
    const find = (x: number, y: number, finger: boolean): { key: string; more: number; port?: HTMLElement } | undefined => {
      const port = document.elementsFromPoint(x, y).find((e): e is HTMLElement => e instanceof HTMLElement && !!e.dataset.pk && root.contains(e));
      if (port) {
        const [item, name] = [port.dataset.pk!.slice(0, port.dataset.pk!.indexOf(":")), port.dataset.pk!.slice(port.dataset.pk!.indexOf(":") + 1)];
        const plugged = (key: string) => latest.current.find((w) => [w.a, w.b].some((e) => e && String(e.item) === item && e.port === key));
        const w = plugged(name) ?? plugged(`r${name}`);
        // An empty port says nothing to a mouse; a finger may well have meant the cable beside it.
        if (w || !finger) return w && { key: w.key, more: 0, port };
      }
      const m = svgRef.current?.getScreenCTM();
      if (!m) return undefined;
      const p = new DOMPoint(x, y).matrixTransform(m.inverse());
      const all = [...svgRef.current!.querySelectorAll<SVGGElement>(".wire")].reverse(); // the last drawn is on top
      // The line itself first, then the space around it: cables in a channel run side by side. Always the undashed
      // path, so the gaps in a cable behind the rack count too.
      const within = (width: string) => {
        svgRef.current!.style.setProperty("--hit", width);
        return all.filter((g) => g.querySelector<SVGPathElement>(".hit")?.isPointInStroke(p));
      };
      const hits = ["3", "8", ...(finger ? ["18"] : [])].map(within).find((h) => h.length);
      svgRef.current!.style.removeProperty("--hit");
      return hits && { key: hits[0]!.dataset.wire!, more: hits.length - 1 };
    };
    const show = (x: number, y: number, delay: number, finger = false) => {
      at.current = { x, y };
      const hit = find(x, y, finger);
      if (!hit) return hide();
      const note = hush(hit.port);
      const id = `${hit.key}/${hit.more}/${note ?? ""}`;
      if (id === shown) return place();
      if (id === coming) return;
      window.clearTimeout(wait);
      const next = { key: hit.key, more: hit.more, note };
      // A moment before the first one, so crossing the racks doesn't flash every cable on the way.
      if (shown || !delay) ((shown = id), setTip(next));
      else {
        coming = id;
        wait = window.setTimeout(() => ((shown = id), (coming = ""), setTip(next)), delay);
      }
    };
    const move = (e: PointerEvent) => {
      if (e.pointerType === "touch") return;
      if (e.buttons) return hide();
      const { clientX, clientY } = e;
      window.cancelAnimationFrame(frame);
      frame = window.requestAnimationFrame(() => show(clientX, clientY, 90));
    };
    // Where the finger came down: the browser moves the click itself to something clickable nearby.
    let finger: { x: number; y: number } | undefined;
    const down = (e: PointerEvent) => ((finger = e.pointerType === "touch" ? { x: e.clientX, y: e.clientY } : undefined), hide());
    const tap = (e: MouseEvent) => {
      if (!finger || !taps) return;
      const hit = find(finger.x, finger.y, true);
      if (!hit || hit.port?.matches(".click")) return;
      e.stopPropagation();
      show(finger.x, finger.y, 0, true);
    };
    root.addEventListener("pointermove", move);
    root.addEventListener("pointerleave", hide);
    root.addEventListener("click", tap, true);
    document.addEventListener("pointerdown", down, true);
    window.addEventListener("scroll", hide, true);
    window.addEventListener("wheel", hide, { passive: true, capture: true });
    return () => {
      hide();
      root.removeEventListener("pointermove", move);
      root.removeEventListener("pointerleave", hide);
      root.removeEventListener("click", tap, true);
      document.removeEventListener("pointerdown", down, true);
      window.removeEventListener("scroll", hide, true);
      window.removeEventListener("wheel", hide, true);
    };
  }, [on, taps, svgRef]);
  return { tip, box };
}

export function CableLegend({ mode }: { mode: ColorMode }) {
  return (
    <div className="rk-legend" aria-label="Cable legend">
      {mode === "speed" ? (
        <>
          {speedBands.map((b) => (
            <span key={b.label} className="lg-item">
              <i className="lg-line" style={{ background: b.color }} />
              {b.label}
            </span>
          ))}
          <span className="lg-item">
            <i className="lg-line" style={{ background: UNKNOWN_SPEED }} />
            unknown
          </span>
        </>
      ) : (
        <span className="lg-item muted">Cables in their own color; discovered links grey</span>
      )}
      <span className="lg-sep" />
      <span className="lg-item">
        <i className="lg-line copper" /> copper
      </span>
      <span className="lg-item">
        <i className="lg-line fiber" /> fiber
      </span>
      <span className="lg-item">
        <i className="lg-line dac" /> DAC
      </span>
      <span className="lg-item">
        <i className="lg-line rear" /> behind the rack
      </span>
      <span className="lg-item">
        <i className="lg-line idle" /> no link
      </span>
      <span className="lg-item">
        <i className="lg-line down" /> link down
      </span>
      <span className="lg-item">↑ leaves the rack</span>
    </div>
  );
}

/** The cabling panel's content for one cable: a title, a close button, a scrolling body. */
function DockPanel({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  return (
    <div className="dock-body">
      <header className="dock-head">
        <h3>{title}</h3>
        <button className="icon-btn ghost" onClick={onClose} title="Close (Esc)" aria-label="Close">
          <Icon name="close" size={16} />
        </button>
      </header>
      {children}
    </div>
  );
}

function useRun() {
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const run = async (f: () => Promise<void>) => {
    setBusy(true);
    setErr("");
    try {
      await f();
    } catch (x) {
      setErr(x instanceof Error ? x.message : String(x));
    } finally {
      setBusy(false);
    }
  };
  return { err, busy, run };
}

function MediaSpeed({ media, setMedia, speed, setSpeed, autoNote }: {
  media: Media;
  setMedia: (m: Media) => void;
  speed: number;
  setSpeed: (n: number) => void;
  autoNote?: string;
}) {
  return (
    <>
      <label>
        Type
        <select value={media} onChange={(e) => setMedia(e.target.value as Media)}>
          <option value="">Auto (from the ports)</option>
          {(Object.keys(mediaNames) as Exclude<Media, "">[]).map((m) => (
            <option key={m} value={m}>
              {mediaNames[m]}
            </option>
          ))}
        </select>
      </label>
      <label>
        Speed
        <select value={speed} onChange={(e) => setSpeed(Number(e.target.value))}>
          {speedChoices.map((s) => (
            <option key={s} value={s}>
              {s === 0 ? `Auto${autoNote ? ` (${autoNote})` : " (from the live link)"}` : speedText(s)}
            </option>
          ))}
        </select>
      </label>
    </>
  );
}

function Swatches({ colors, color, setColor }: { colors: string[]; color: string; setColor: (c: string) => void }) {
  return (
    <div className="wide field">
      <span className="field-label">Cable color</span>
      <span className="swatches big" role="group" aria-label="Cable color">
        {colors.map((c) => (
          <button type="button" key={c} className="sw" aria-pressed={color === c} title={c} style={{ background: cableHex[c] }} onClick={() => setColor(c)} />
        ))}
      </span>
    </div>
  );
}

export type PortChoices = (item: number) => { name: string; label: string }[];
/** A saved cable end for people: its live name, its name on the exact model, or its key in words. */
export type PortText = (item: number, port: string) => string;

/** Pick which port of an item an end is in (only for items with known ports). */
function EndPort({ label, choices, value, onChange, saved, text }: {
  text: (port: string) => string;
  label: string;
  choices: { name: string; label: string }[];
  value: string;
  onChange: (v: string) => void;
  saved?: string;
}) {
  const known = choices.some((c) => c.name === value);
  return (
    <label className="wide">
      {label}
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        {!known && <option value={value}>{text(value)} (not a jack)</option>}
        {choices.map((c) => (
          <option key={c.name} value={c.name}>
            {c.label}
          </option>
        ))}
      </select>
      {saved && saved !== value && <span className="muted small">Saved on {text(saved)}, which is a bond, not a jack: save to put it on {text(value)}.</span>}
    </label>
  );
}

/** Edit a cable that was typed in. */
export function CableForm({ wire, ends, colors, portChoices, portText, racks, byId, suggest, onClose, onDone, onStored }: {
  wire: Wire;
  ends: [string, string];
  colors: string[];
  portChoices: PortChoices;
  portText: PortText;
  racks: Rack[];
  byId: Map<string, TopoNode>;
  /** Where the far end should go now (e.g. the iDRAC it goes to is a server's in a rack). */
  suggest?: { item: number; port: string; why: string };
  onClose: () => void;
  onDone: (msg: string) => void;
  /** Saved because the panel was left (another cable picked, the tab hidden): reload, keep what's open. */
  onStored?: () => Promise<void>;
}) {
  const c = wire.cable!;
  const [color, setColor] = useState(c.color);
  const [label, setLabel] = useState(c.label ?? "");
  const [media, setMedia] = useState<Media>((c.media as Media) ?? "");
  const [speed, setSpeed] = useState(c.speed_mbps ?? 0);
  const [exit, setExit] = useState(c.exit ?? "");
  // Ends start where they're drawn (a bond resolved to its member).
  const [aPort, setAPort] = useState(wire.a.port);
  const [bPort, setBPort] = useState(wire.b?.port ?? "");
  // The far end: an item anywhere in the racks, or out of the rack.
  const [bItem, setBItem] = useState<number>(c.b_item ?? 0);
  const aChoices = portChoices(c.a_item);
  const bChoices = bItem ? portChoices(bItem) : [];
  const pickItem = (id: number) => {
    setBItem(id);
    const ch = id ? portChoices(id) : [];
    if (id === c.b_item) setBPort(wire.b?.port ?? "");
    else setBPort(ch[0]?.name ?? "");
  };
  const { err, busy, run } = useRun();
  const moved = bItem !== (c.b_item ?? 0);
  const body = {
    color,
    label: label.trim(),
    media,
    speed_mbps: speed,
    exit: exit.trim(),
    a_port: aPort !== c.a_port ? aPort : undefined,
    ...(moved && bItem ? { b_item: bItem, b_port: bPort } : {}),
    ...(moved && !bItem ? { leaves: true } : {}),
    ...(!moved && bItem && bPort !== c.b_port ? { b_port: bPort } : {}),
  };
  // Saved when the panel is left: Save, ×, Esc or another cable (decision 0075). Not on every pick, because moving
  // an end is one change.
  const stored = useRef(false);
  const saver = useSavedValue(
    body,
    async (b) => {
      await api.editPatch(c.id, b);
      stored.current = true;
      await onStored?.();
    },
    { delay: -1 },
  );
  const save = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      await saver.flush();
      if (saver.state === "error") throw new Error(saver.error);
      if (stored.current) onDone("Cable saved.");
      else onClose();
    });
  };
  const close = () =>
    void saver.flush().then(() => {
      if (saver.state !== "error") onClose();
    });
  return (
    <DockPanel title={wire.rear ? "Cable behind the rack" : c.b_item ? "Patch cable" : "Cable leaving the rack"} onClose={close}>
      <form onSubmit={save}>
        <div className="cable-ends" style={{ ["--cc" as string]: cableHex[color] ?? color }}>
          <span className="end">{ends[0]}</span>
          <span className="via">
            {wire.speed ? speedText(wire.speed) : "speed unknown"} · {mediaNames[(media || wire.media || "copper") as Exclude<Media, "">]}
          </span>
          <span className="end">{ends[1]}</span>
        </div>
        {wire.link && <p className="muted small">Carries the discovered link {wire.title.split(" · ")[0]}.</p>}
        <div className="form-grid">
          {aChoices.length > 0 && <EndPort text={(x) => portText(c.a_item, x)} label="First end, port" choices={aChoices} value={aPort} onChange={setAPort} saved={c.a_port !== aPort && c.a_port === wire.a.port ? undefined : c.a_port} />}
          {suggest && bItem !== suggest.item && (
            <div className="wide replug-hint">
              <span>
                {suggest.why} Plug this end into {itemName(racks.flatMap((r) => r.items).find((it) => it.id === suggest.item), byId)}, {portText(suggest.item, suggest.port)}?
              </span>
              <button type="button" className="primary small" onClick={() => (setBItem(suggest.item), setBPort(suggest.port))}>
                Plug it in there
              </button>
            </div>
          )}
          <label className="wide">
            Other end
            <select value={bItem} onChange={(e) => pickItem(Number(e.target.value))}>
              <option value={0}>Leaves the rack</option>
              {racks.map((r) => (
                <optgroup key={r.id} label={r.name}>
                  {[...r.items]
                    .sort((x, y) => y.position - x.position)
                    .map((it) => (
                      <option key={it.id} value={it.id}>
                        U{it.position} · {itemName(it, byId)}
                      </option>
                    ))}
                </optgroup>
              ))}
            </select>
          </label>
          {bItem > 0 && bChoices.length > 0 && (
            <EndPort text={(x) => portText(bItem, x)} label="Other end, port" choices={bChoices} value={bPort} onChange={setBPort} saved={bItem === c.b_item ? c.b_port : undefined} />
          )}
          {bItem > 0 && bChoices.length === 0 && (
            <label className="wide">
              Other end, port
              <input value={bPort} maxLength={64} required onChange={(e) => setBPort(e.target.value)} placeholder="port name" />
            </label>
          )}
          <Swatches colors={colors} color={color} setColor={setColor} />
          <MediaSpeed media={media} setMedia={setMedia} speed={speed} setSpeed={setSpeed} autoNote={wire.speed && !c.speed_mbps ? speedText(wire.speed) : undefined} />
          {!bItem && (
            <label className="wide">
              Goes to
              <input value={exit} maxLength={80} required placeholder="e.g. office wall jack 12, upstairs AP, rack 2" onChange={(e) => setExit(e.target.value)} />
            </label>
          )}
          <label className="wide">
            <span>
              Label <span className="muted">(optional)</span>
            </span>
            <input value={label} maxLength={80} placeholder="e.g. uplink, camera 3" onChange={(e) => setLabel(e.target.value)} />
          </label>
        </div>
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <div className="form-actions">
          <button
            type="button"
            className="danger"
            disabled={busy}
            onClick={() =>
              void run(async () => {
                await api.unpatch(c.id);
                onDone("Cable removed.");
              })
            }
          >
            <Icon name="trash" size={15} /> Remove cable
          </button>
          {c.link_id && (
            <button
              type="button"
              disabled={busy}
              title="Remove every cable of this route and show the discovered link again"
              onClick={() =>
                void run(async () => {
                  await api.unroute(c.link_id!);
                  onDone("Back to the discovered link.");
                })
              }
            >
              Back to discovered
            </button>
          )}
          <span className="spacer" />
          <SaveStatus state={saver.state} error={saver.error} />
          <button type="submit" className="primary" disabled={busy}>
            Done
          </button>
        </div>
      </form>
    </DockPanel>
  );
}

/** Route a discovered link the way it really runs: through a patch panel, to
 * a device in a rack or out of the rack. Saved as cables tied to the link, all
 * at once. */
export function RouteForm({ wire, via, racks, cables, byId, colors, portChoices, portText, onClose, onDone }: {
  wire: Wire;
  via?: { panel: number; port: number }; // the patch panel port it was plugged into
  racks: Rack[];
  cables: RackCable[];
  byId: Map<string, TopoNode>;
  colors: string[];
  portChoices: PortChoices;
  portText: PortText;
  onClose: () => void;
  onDone: (msg: string) => void;
}) {
  const link = wire.link!;
  const items = new Map<number, RackItem>();
  const rackOf = new Map<number, Rack>();
  for (const r of racks)
    for (const it of r.items) {
      items.set(it.id, it);
      rackOf.set(it.id, r);
    }
  const panels = racks.flatMap((r) => r.items.filter((it) => it.kind === "patch").map((it) => ({ it, r })));
  const taken = new Set<string>();
  for (const c of cables) {
    taken.add(`${c.a_item}:${c.a_port}`);
    if (c.b_item) taken.add(`${c.b_item}:${c.b_port}`);
  }
  const portsOf = (it: RackItem) => it.ports || presetFor(it.kind, it.preset, it.height).ports || 24;
  const freeOn = (it: RackItem) => Array.from({ length: portsOf(it) }, (_, i) => i + 1).filter((n) => !taken.has(`${it.id}:${n}`));
  /** Where a panel port's back already runs to ("" = its back is free). */
  const behindPort = (it: RackItem, n: number) => {
    const c = cables.find((x) => (x.a_item === it.id && x.a_port === `r${n}`) || (x.b_item === it.id && x.b_port === `r${n}`));
    if (!c) return "";
    const [item, port] = c.a_item === it.id && c.a_port === `r${n}` ? [c.b_item, c.b_port] : [c.a_item, c.a_port];
    return item ? `${itemName(items.get(item), byId)} ${portText(item, port ?? "")}` : (c.exit ?? "");
  };

  const otherDevice = wire.b ? itemName(items.get(wire.b.item), byId) : (wire.exit ?? "");
  const nearest = panels.find((p) => rackOf.get(wire.a.item)?.id === p.r.id) ?? panels[0];
  const [panel, setPanel] = useState<number>(via?.panel ?? nearest?.it.id ?? 0);
  const panelItem = panel ? items.get(panel) : undefined;
  const free = panelItem ? freeOn(panelItem) : [];
  // Same number as the switch port is the usual 1:1 patching.
  const guess = Number((wire.a.port.match(/(\d+)$/) ?? [])[1]);
  const [port, setPort] = useState<number>(via && free.includes(via.port) ? via.port : free.includes(guess) ? guess : (free[0] ?? 0));
  const wired = panelItem && port ? behindPort(panelItem, port) : "";
  const [dest, setDest] = useState<"device" | "leaves">(wire.b ? "device" : "leaves");
  const bChoices = wire.b ? portChoices(wire.b.item) : [];
  const [bPort, setBPort] = useState(wire.b?.port ?? "");
  const [exit, setExit] = useState(otherDevice);
  const [color, setColor] = useState("blue");
  const [media, setMedia] = useState<Media>(wire.media);
  const { err, busy, run } = useRun();

  const pickPanel = (id: number) => {
    setPanel(id);
    const it = id ? items.get(id) : undefined;
    const f = it ? freeOn(it) : [];
    setPort(f.includes(guess) ? guess : (f[0] ?? 0));
  };

  const save = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      const base = { color, media, link_id: link.id };
      const toB = dest === "device" && wire.b ? { b_item: wire.b.item, b_port: bPort || "nic" } : { exit: exit.trim() || otherDevice };
      const route =
        panelItem && port
          ? [
              { ...base, a_item: wire.a.item, a_port: wire.a.port, b_item: panelItem.id, b_port: String(port) },
              ...(wired ? [] : [{ ...base, a_item: panelItem.id, a_port: `r${port}`, ...toB }]),
            ]
          : [{ ...base, a_item: wire.a.item, a_port: wire.a.port, ...toB }];
      await api.route(route);
      onDone("Route saved.");
    });
  };

  const from = `${itemName(items.get(wire.a.item), byId)} ${portText(wire.a.item, wire.a.port)}`;
  return (
    <DockPanel title="Route this cable" onClose={onClose}>
      <form onSubmit={save}>
        <p className="muted small">
          Discovered: {wire.title.split(" · click")[0]}. Say how it really runs; the rack then draws your route instead.
        </p>
        <ol className="route">
          <li>
            <strong>{from}</strong>
          </li>
          <li>
            <span className="field-label">Through a patch panel</span>
            <span className="row" style={{ margin: 0 }}>
              <select value={panel} onChange={(e) => pickPanel(Number(e.target.value))}>
                <option value={0}>No — straight to the other end</option>
                {panels.map(({ it, r }) => (
                  <option key={it.id} value={it.id}>
                    {itemName(it, byId)} ({r.name}, {portsOf(it)} ports)
                  </option>
                ))}
              </select>
              {panelItem && (
                <select value={port} onChange={(e) => setPort(Number(e.target.value))} aria-label="Patch panel port">
                  {free.length === 0 && <option value={0}>No free port</option>}
                  {free.map((n) => (
                    <option key={n} value={n}>
                      port {n}
                      {behindPort(panelItem, n) ? ` (runs to ${behindPort(panelItem, n)})` : ""}
                    </option>
                  ))}
                </select>
              )}
            </span>
            {panelItem && <span className="muted small">A patch cord to its front; the back of the same port carries on.</span>}
          </li>
          {wired ? (
            <li>
              <span className="field-label">From the back of the panel, it already goes to {wired}</span>
            </li>
          ) : (
          <li>
            <span className="field-label">{panelItem ? "From the back of the panel, it goes" : "It goes"}</span>
            {wire.b && (
              <label className="radio">
                <input type="radio" checked={dest === "device"} onChange={() => setDest("device")} /> to {otherDevice}
                {rackOf.get(wire.b.item)?.id !== rackOf.get(wire.a.item)?.id ? ` in ${rackOf.get(wire.b.item)?.name}` : ""}
                {bChoices.length > 0 ? (
                  <select value={bPort} onChange={(e) => (setBPort(e.target.value), setDest("device"))} aria-label="Port on the other end" style={{ marginLeft: 6 }}>
                    {!bChoices.some((c) => c.name === bPort) && <option value={bPort}>{portText(wire.b.item, bPort)}</option>}
                    {bChoices.map((c) => (
                      <option key={c.name} value={c.name}>
                        {c.label}
                      </option>
                    ))}
                  </select>
                ) : (
                  <span className="muted">, {portText(wire.b.item, bPort || "nic")}</span>
                )}
              </label>
            )}
            <label className="radio">
              <input type="radio" checked={dest === "leaves"} onChange={() => setDest("leaves")} /> out of the rack, to
            </label>
            {dest === "leaves" && <input value={exit} maxLength={80} onChange={(e) => setExit(e.target.value)} placeholder="e.g. office wall jack 12" />}
          </li>
          )}
        </ol>
        <div className="form-grid">
          <Swatches colors={colors} color={color} setColor={setColor} />
          <label>
            Type
            <select value={media} onChange={(e) => setMedia(e.target.value as Media)}>
              {(Object.keys(mediaNames) as Exclude<Media, "">[]).map((m) => (
                <option key={m} value={m}>
                  {mediaNames[m]}
                </option>
              ))}
            </select>
          </label>
          <span className="muted small" style={{ alignSelf: "end" }}>
            Speed comes from the link ({wire.speed ? speedText(wire.speed) : "unknown"}).
          </span>
        </div>
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <div className="form-actions">
          <span className="spacer" />
          <button type="button" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="primary" disabled={busy || (!!panelItem && !port) || (!wired && dest === "leaves" && !exit.trim() && !otherDevice)}>
            Save route
          </button>
        </div>
      </form>
    </DockPanel>
  );
}

export type PortPick = (cb: ((item: number, port: string) => void) | null) => void;

type Hop = { panel: number; port: number; enter: "front" | "back" };

/** Build a cable route by hand (no discovered link needed, e.g. cables plugged
 * in with no link yet): a start port, any patch panels it passes through, and
 * where it ends (a port, or out of the rack). Saved as its cables, all at once. */
export function RouteBuilder({ start: start0, racks, cables, byId, colors, portChoices, portText, onPick, armed, onClose, onDone }: {
  start?: WireEnd;
  racks: Rack[];
  cables: RackCable[];
  byId: Map<string, TopoNode>;
  colors: string[];
  portChoices: PortChoices;
  portText: PortText;
  onPick: PortPick; // ask the rack to hand over the next clicked port (null: stop)
  armed: boolean; // the rack is waiting for a port click (Esc can disarm it)
  onClose: () => void;
  onDone: (msg: string) => void;
}) {
  const items = racks.flatMap((r) => r.items.map((it) => ({ it, r })));
  const byItem = new Map(items.map((x) => [x.it.id, x]));
  const panels = items.filter((x) => x.it.kind === "patch");
  const portsOf = (it: RackItem) => it.ports || presetFor(it.kind, it.preset, it.height).ports || 24;
  const taken = new Set<string>();
  for (const c of cables) {
    taken.add(`${c.a_item}:${c.a_port}`);
    if (c.b_item) taken.add(`${c.b_item}:${c.b_port}`);
  }
  const firstPort = (item: number) => portChoices(item).find((c) => !taken.has(`${item}:${c.name}`))?.name ?? portChoices(item)[0]?.name ?? "";

  const [start, setStart] = useState<WireEnd>(start0 ?? { item: items.find((x) => x.it.kind === "switch")?.it.id ?? items[0]?.it.id ?? 0, port: "" });
  const [hops, setHops] = useState<Hop[]>([]);
  const [toItem, setToItem] = useState(true);
  const [end, setEnd] = useState<WireEnd>({ item: 0, port: "" });
  const [exit, setExit] = useState("");
  const [color, setColor] = useState("blue");
  const [media, setMedia] = useState<Media>("");
  const [speed, setSpeed] = useState(0);
  const [label, setLabel] = useState("");
  const [picking, setPicking] = useState<string>(""); // which field the next rack click fills
  const { err, busy, run } = useRun();

  // A start with no port yet gets the item's first free one.
  useEffect(() => {
    if (start.item && !start.port) setStart((s) => ({ ...s, port: firstPort(s.item) }));
  }, [start.item]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => onPick(null), []); // eslint-disable-line react-hooks/exhaustive-deps
  // Esc in the rack stops a pick: the button stops saying "Click a port…".
  useEffect(() => {
    if (!armed) setPicking("");
  }, [armed]);

  const pick = (field: string, set: (item: number, port: string) => void) => {
    if (picking === field) {
      setPicking("");
      onPick(null);
      return;
    }
    setPicking(field);
    onPick((item, port) => {
      set(item, port);
      setPicking("");
      onPick(null);
    });
  };

  // The same number as the port it comes from is the usual 1:1 patching.
  const guess = (from: string) => Number((from.match(/(\d+)$/) ?? [])[1]);
  const freeOn = (panel: number, enter: Hop["enter"]) => {
    const it = byItem.get(panel)?.it;
    if (!it) return [];
    void enter; // both sides of a port carry the same cable run
    return Array.from({ length: portsOf(it) }, (_, i) => i + 1).filter((n) => !taken.has(`${panel}:${n}`) && !taken.has(`${panel}:r${n}`));
  };
  const addHop = () => {
    const prev = hops.length ? `${hops[hops.length - 1]!.port}` : start.port;
    const panel = panels.find((x) => !hops.some((h) => h.panel === x.it.id))?.it.id ?? panels[0]?.it.id;
    if (!panel) return;
    const free = freeOn(panel, "front");
    const g = guess(prev);
    setHops([...hops, { panel, port: free.includes(g) ? g : (free[0] ?? 1), enter: "front" }]);
  };
  const setHop = (i: number, h: Partial<Hop>) => setHops(hops.map((x, j) => (j === i ? { ...x, ...h } : x)));

  // The cables: start → first hop's entry; each hop's other side → the next; the last → the end.
  const points: WireEnd[] = [start];
  for (const h of hops) {
    const front = String(h.port);
    const back = `r${h.port}`;
    points.push({ item: h.panel, port: h.enter === "front" ? front : back }, { item: h.panel, port: h.enter === "front" ? back : front });
  }
  const segs: { a: WireEnd; b?: WireEnd }[] = [];
  for (let i = 0; i < points.length; i += 2) {
    const a = points[i]!;
    const b = i + 1 < points.length ? points[i + 1] : toItem ? end : undefined;
    segs.push({ a, b });
  }
  const name = (e: WireEnd) => `${itemName(byItem.get(e.item)?.it, byId)} ${portText(e.item, e.port)}`;
  const problems: string[] = [];
  const used = new Set<string>();
  for (const e of [...points, ...(toItem ? [end] : [])]) {
    if (!e.item || !e.port) continue;
    const k = `${e.item}:${e.port}`;
    if (taken.has(k)) problems.push(`${name(e)} already has a cable`);
    if (used.has(k)) problems.push(`${name(e)} is used twice`);
    used.add(k);
  }
  const ready = !!start.item && !!start.port && (toItem ? !!end.item && !!end.port : exit.trim() !== "") && problems.length === 0 && segs.length <= 8;

  const save = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      const base = { color, media, speed_mbps: speed, label: label.trim() };
      await api.route(
        segs.map((s) => ({ ...base, a_item: s.a.item, a_port: s.a.port, ...(s.b ? { b_item: s.b.item, b_port: s.b.port } : { exit: exit.trim() }) })),
      );
      onDone(segs.length === 1 ? "Cable added." : `Route added: ${segs.length} cables.`);
    });
  };

  const itemSelect = (value: number, onChange: (id: number) => void, filter?: (it: RackItem) => boolean, aria?: string) => (
    <select value={value} onChange={(e) => onChange(Number(e.target.value))} aria-label={aria}>
      {!value && <option value={0}>Choose…</option>}
      {racks.map((r) => (
        <optgroup key={r.id} label={r.name}>
          {[...r.items]
            .filter((it) => !filter || filter(it))
            .sort((x, y) => y.position - x.position)
            .map((it) => (
              <option key={it.id} value={it.id}>
                U{it.position} · {itemName(it, byId)}
              </option>
            ))}
        </optgroup>
      ))}
    </select>
  );
  const portSelect = (item: number, value: string, onChange: (p: string) => void, aria: string) => {
    const ch = item ? portChoices(item) : [];
    if (item && ch.length === 0)
      return <input value={value} onChange={(e) => onChange(e.target.value)} placeholder="port name" aria-label={aria} maxLength={64} />;
    return (
      <select value={value} onChange={(e) => onChange(e.target.value)} aria-label={aria} disabled={!item}>
        {!ch.some((c) => c.name === value) && <option value={value}>{value ? portText(item, value) : "Choose…"}</option>}
        {ch.map((c) => (
          <option key={c.name} value={c.name} disabled={taken.has(`${item}:${c.name}`)}>
            {c.label}
            {taken.has(`${item}:${c.name}`) ? " — has a cable" : ""}
          </option>
        ))}
      </select>
    );
  };
  const pickBtn = (field: string, set: (item: number, port: string) => void) => (
    <button type="button" className={`pick-btn ${picking === field ? "on" : ""}`} onClick={() => pick(field, set)} title="Click a port in the rack to fill this in">
      {picking === field ? "Click a port…" : "Pick in rack"}
    </button>
  );

  return (
    <DockPanel title="New cable route" onClose={onClose}>
      <form onSubmit={save} className="route-build">
        <p className="muted small">
          For cables that are plugged in but have no link yet, or that discovery can't see. Choose each end and the patch panels in between, or
          use “Pick in rack” and click the port.
        </p>
        <ol className="rb-steps">
          <li>
            <span className="field-label">From</span>
            <span className="rb-row">
              {itemSelect(start.item, (id) => setStart({ item: id, port: firstPort(id) }), undefined, "Start item")}
              {portSelect(start.item, start.port, (p) => setStart({ ...start, port: p }), "Start port")}
            </span>
            {pickBtn("start", (item, port) => setStart({ item, port }))}
          </li>
          {hops.map((h, i) => (
            <li key={i} className="hop">
              <span className="field-label">
                Through a patch panel
                <button type="button" className="linklike small" onClick={() => setHops(hops.filter((_, j) => j !== i))}>
                  remove
                </button>
              </span>
              <span className="rb-row">
                {itemSelect(h.panel, (id) => setHop(i, { panel: id }), (it) => it.kind === "patch", "Patch panel")}
                <select value={h.port} onChange={(e) => setHop(i, { port: Number(e.target.value) })} aria-label="Patch panel port">
                  {Array.from({ length: portsOf(byItem.get(h.panel)?.it ?? ({ kind: "patch", ports: 24, height: 1 } as RackItem)) }, (_, k) => k + 1).map((n) => {
                    const busyHere = taken.has(`${h.panel}:${n}`) || taken.has(`${h.panel}:r${n}`);
                    return (
                      <option key={n} value={n} disabled={busyHere}>
                        port {n}
                        {busyHere ? " — has a cable" : ""}
                      </option>
                    );
                  })}
                </select>
              </span>
              <span className="seg small-seg" role="group" aria-label="Which side it comes in">
                <button type="button" aria-pressed={h.enter === "front"} onClick={() => setHop(i, { enter: "front" })}>
                  In the front, out the back
                </button>
                <button type="button" aria-pressed={h.enter === "back"} onClick={() => setHop(i, { enter: "back" })}>
                  In the back, out the front
                </button>
              </span>
            </li>
          ))}
          <li className="add">
            <button type="button" onClick={addHop} disabled={panels.length === 0 || hops.length >= 7} title={panels.length ? "" : "Add a patch panel to a rack first"}>
              + Through a patch panel
            </button>
          </li>
          <li>
            <span className="field-label">To</span>
            <span className="seg small-seg" role="group" aria-label="Where it ends">
              <button type="button" aria-pressed={toItem} onClick={() => setToItem(true)}>
                A port in a rack
              </button>
              <button type="button" aria-pressed={!toItem} onClick={() => setToItem(false)}>
                Out of the rack
              </button>
            </span>
            {toItem ? (
              <>
                <span className="rb-row">
                  {itemSelect(end.item, (id) => setEnd({ item: id, port: firstPort(id) }), undefined, "WireEnd item")}
                  {portSelect(end.item, end.port, (p) => setEnd({ ...end, port: p }), "WireEnd port")}
                </span>
                {pickBtn("end", (item, port) => setEnd({ item, port }))}
              </>
            ) : (
              <input value={exit} maxLength={80} placeholder="e.g. office wall jack 12, upstairs AP" onChange={(e) => setExit(e.target.value)} aria-label="Where it goes" />
            )}
          </li>
        </ol>

        <div className="form-grid">
          <Swatches colors={colors} color={color} setColor={setColor} />
          <MediaSpeed media={media} setMedia={setMedia} speed={speed} setSpeed={setSpeed} autoNote="from the ports when they link" />
          <label className="wide">
            <span>
              Label <span className="muted">(optional, on every cable of the route)</span>
            </span>
            <input value={label} maxLength={80} placeholder="e.g. truenas LAN 1" onChange={(e) => setLabel(e.target.value)} />
          </label>
        </div>

        <div className="rb-preview" style={{ ["--cc" as string]: cableHex[color] }}>
          <span className="field-label">
            {segs.length} cable{segs.length === 1 ? "" : "s"}
          </span>
          <ol>
            {segs.map((s, i) => (
              <li key={i}>
                {start.item ? name(s.a) : "…"} → {s.b ? (s.b.item && s.b.port ? name(s.b) : "…") : `out of the rack${exit.trim() ? `: ${exit.trim()}` : ""}`}
              </li>
            ))}
          </ol>
        </div>
        {problems.length > 0 && (
          <p className="error" role="alert">
            {problems.join("; ")}.
          </p>
        )}
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <div className="form-actions">
          <span className="spacer" />
          <button type="button" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="primary" disabled={busy || !ready}>
            Save route
          </button>
        </div>
      </form>
    </DockPanel>
  );
}
