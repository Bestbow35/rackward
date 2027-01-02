// Cables in the rack view (decision 0019): which to draw (cables typed in,
// discovered links not yet routed), where (measured from the drawn ports,
// across every rack on the page), and the forms to describe them.
// Within a rack, short runs sag between ports and long runs go down the
// nearer cable channel; between racks, cables go up the channel, over the
// tops and down the other rack; a cable that leaves the rack goes up and out
// through the top, with a count per side.
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode, type RefObject } from "react";
import { api, type CableEnd, type HomeRoom, type Ports, type Rack, type RackCable, type RackItem, type TopoLink, type TopoNode } from "./api";
import { cableHex, colorNames, guessMedia, mediaNames, mediaWords, speedBands, speedChoices, speedColor, speedText, UNKNOWN_SPEED, type Media } from "./cables";
import { createPortal } from "react-dom";
import { isAggregateLink } from "./edges";
import { gearLibrary, gearOf, gearPortText } from "./gear";
import { presetFor } from "./hardware";
import { tc, tn, tr } from "./i18n";
import { RunCard, type RunNames } from "./RackRoute";
import { modelText, panelName, runOf } from "./rackView";
import { allGear, holderOf, holders, placeIn, roomLabel, roomNamed } from "./rooms";
import { spot, type Edge } from "./boxView";
import { betweenRacks, CHANNEL, exitPath, exitY, inRack, leavesUp, type Box, type End, type P } from "./rackPaths";
import { Icon } from "./Icons";
import { SaveStatus, useSavedValue } from "./autosave";
import { DevicePick, PortPick } from "./ManualTools";

export interface WireEnd {
  item: number;
  port: string;
}

export interface Wire {
  key: string;
  a: WireEnd;
  b?: WireEnd;
  exit?: string; // the cable leaves the rack, to here
  room?: number; // that is this room, no gear in it chosen yet
  physical: string; // the cable's own color (hex)
  media: Media;
  speed: number;
  down: boolean; // a discovered link that is down
  idle: boolean; // plugged into a port with no link right now
  rear: boolean; // runs behind the rack (a patch panel's back)
  /** What the cable is and where it runs; the title adds what a click does. */
  about: string;
  title: string;
  cable?: RackCable;
  link?: TopoLink;
}

export type ColorMode = "speed" | "color";

const isRear = (port: string) => /^r\d+$/.test(port);
export const sourceName: Record<string, string> = { lldp: tr("found by LLDP"), lacp: tr("found by LACP"), fdb: tr("found by MAC table"), manual: tr("added by hand") };

/** A port's name for people: "port 7", "SFP 2", "back of 12", or the interface name. */
export function portName(port: string, panelID = ""): string {
  if (port === "nic") return tr("network port");
  if (port === "bmc") return tr("management port (iLO / iDRAC)");
  if (/^\d+$/.test(port)) return tr("port {n}", { n: panelID + port });
  if (/^r\d+$/.test(port)) return tr("back of port {n}", { n: panelID + port.slice(1) });
  if (/^p\d+$/.test(port)) return tr("port {n}", { n: port.slice(1) });
  if (/^s\d+$/.test(port)) return `SFP ${port.slice(1)}`;
  return port;
}

export function itemName(it: RackItem | undefined, byId: Map<string, TopoNode>): string {
  if (!it) return "?";
  const n = it.device_id ? byId.get(it.device_id) : undefined;
  const look = presetFor(it.kind, it.preset, it.height);
  return panelName(it, it.label || n?.name || it.model || (it.room_id ? modelText(it, look) : look.name));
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
  rooms?: HomeRoom[];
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
  for (const it of allGear(racks, opts.rooms ?? [])) items.set(it.id, it);
  const mounted = new Map<string, RackItem>();
  for (const it of items.values()) if (it.device_id) mounted.set(it.device_id, it);
  const linkById = new Map(links.map((l) => [l.id, l]));
  // A MAC table link between aggregates identifies no cable and takes no member's jack.
  const cableLinks = links.filter((l) => !isAggregateLink(l));
  const resolve = endResolver(cableLinks, live);
  const livePort = (e: WireEnd) => {
    const it = items.get(e.item);
    return it?.device_id ? live.get(it.device_id)?.ports.find((p) => p.name === e.port) : undefined;
  };
  const gearText = (e: WireEnd) => {
    const it = items.get(e.item);
    return it && gearPortText(gearOf(it, it.device_id ? live.get(it.device_id) : undefined, gearLibrary()), e.port);
  };
  // The port's own name, with its faceplate position's ("Port7 (1gb 1)", decision 0083).
  const name = (e: WireEnd) => `${itemName(items.get(e.item), byId)} ${livePort(e)?.display ?? gearText(e) ?? portName(e.port, items.get(e.item)?.panel_id)}`;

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
    const about = [
      c.label,
      `${name(a)} → ${b ? name(b) : c.b_room ? (c.exit ?? "") : tr("leaves the rack: {where}", { where: c.exit ?? "" })}`,
      `${speed ? speedText(speed) : tr("speed unknown")} ${mediaWords[media] ?? media}`,
      down && tc("cable", "down"),
      idle && tr("no link right now"),
    ].filter(Boolean).join(" · ");
    out.push({
      key: `c${c.id}`,
      a,
      b,
      exit: b ? undefined : c.exit,
      room: b ? undefined : c.b_room,
      physical: cableHex[c.color] ?? c.color,
      media,
      speed,
      down,
      idle,
      rear: isRear(a.port) || (!!b && isRear(b.port)),
      about,
      title: `${about} · ${tr("click to edit")}`,
      cable: c,
      link,
    });
  }
  if (!showFound) return out;
  // An iLO / iDRAC can still have an old mounting of its own. Prefer the
  // server's management port, but let a cable saved on either item win.
  const place = (dev: string, iface: string, link: string): WireEnd | undefined => {
    const it = mounted.get(dev);
    const port = it && resolve(link, dev, iface);
    const host = bmcItem?.get(dev);
    if (host !== undefined && items.has(host) && !(it && used.has(`${it.id}:${port}`))) return { item: host, port: "bmc" };
    return it && port ? { item: it.id, port } : undefined;
  };
  for (const l of cableLinks) {
    if (routed.has(l.id)) continue;
    let a = place(l.a.device_id, l.a.interface, l.id);
    let b = place(l.b.device_id, l.b.interface, l.id);
    let eb = l.b;
    if (!a && b) [a, b, eb] = [b, undefined, l.a];
    if (!a) continue;
    if (used.has(`${a.item}:${a.port}`) || (b && used.has(`${b.item}:${b.port}`))) continue;
    const other = byId.get(eb.device_id)?.name || byId.get(eb.device_id)?.mgmt_ip || tr("an unnamed device");
    const pa = livePort(a);
    const pb = b ? livePort(b) : undefined;
    const about = [
      `${name(a)} ↔ ${b ? name(b) : other}`,
      l.speed_mbps ? speedText(l.speed_mbps) : tr("speed unknown"),
      sourceName[l.source] ?? l.source,
      l.status === "down" && tc("cable", "down"),
    ].filter(Boolean).join(" · ");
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
      about,
      title: `${about} · ${tr("click to route it")}`,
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

/** A wire as the racks see it: one to gear in a room leaves the rack there (RoomCables draws the rest of the way).
 * undefined = it touches no rack. */
function towardRoom(w: Wire, itemRack: Map<number, number>, names: RunNames): Wire | undefined {
  const [inA, inB] = [itemRack.has(w.a.item), !!w.b && itemRack.has(w.b.item)];
  if (!w.b || (inA && inB)) return inA ? w : undefined;
  const [near, far] = inA ? [w.a, w.b] : [w.b, w.a];
  return inA || inB ? { ...w, a: near, b: undefined, exit: [names.name(far.item), names.where(far.item)].filter(Boolean).join(" · ") } : undefined;
}

/** Draws every wire over the racks. Measures in its container's own (unscaled)
 * coordinates, so a zoom transform on it needs no re-measuring. The container
 * is the SVG's parent: its own ref is attached before this effect runs, a
 * parent's ref isn't. */
export function CableOverlay({ wires, elsewhere, all, panels, names, itemRack, mode, layoutKey, interactive, active, lit, behind, tips, taps, onWire }: {
  wires: Wire[];
  elsewhere?: Set<string>; // wires drawn all the way to a room's tile (RoomCables), not here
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
  const [geo, setGeo] = useState<{ pts: Record<string, P>; items: Record<number, Box>; edges: Record<number, Edge>; bays: Record<number, Box>; w: number; h: number }>({
    pts: {},
    items: {},
    edges: {},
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
        // t: the bay's top; the cabinet's top and bottom are kept for cables leaving the rack.
        const around = cab ? rel(cab.getBoundingClientRect()) : undefined;
        if (bay) bays[Number(sec.dataset.rack)] = { ...rel(bay.getBoundingClientRect()), top: around?.t, bottom: around?.b };
      });
      const items: Record<number, Box> = {};
      const edges: Record<number, Edge> = {};
      el.querySelectorAll<HTMLElement>("[data-item]").forEach((it) => {
        items[Number(it.dataset.item)] = rel(it.getBoundingClientRect());
        if (it.dataset.edge) edges[Number(it.dataset.item)] = it.dataset.edge as Edge;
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
      setGeo({ pts, items, edges, bays, w: el.scrollWidth, h: el.scrollHeight });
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
  const exits = new Map<string, { x: number; y: number; up: boolean; n: number; names: string[] }>();
  const lanes = new Map<string, number>();
  const lane = (k: string) => {
    const n = lanes.get(k) ?? 0;
    lanes.set(k, n + 1);
    return (n % 6) * 2.5;
  };
  const end = (e: WireEnd): End | undefined => {
    const p = geo.pts[`${e.item}:${e.port}`];
    const box = geo.items[e.item];
    return p && box ? { p, box, rear: !!p.over, edge: geo.edges[e.item] } : undefined;
  };
  const drawn = wires.map((w0) => {
    const w = elsewhere?.has(w0.key) ? undefined : towardRoom(w0, itemRack, names);
    if (!w) return null;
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
      const up = leavesUp(a, A);
      const k = `${ra}:${left ? "l" : "r"}:${up}`;
      const e = exits.get(k) ?? { x, y: exitY(A, up), up, n: 0, names: [] };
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
            <title>{`${tr("Leaves the rack:")}\n${e.names.join("\n")}${e.n > e.names.length ? `\n${tr("… and {n} more", { n: e.n - e.names.length })}` : ""}`}</title>
          <rect x={e.x - 16} y={e.up ? e.y - 22 : e.y + 7} width={32} height={15} rx={7.5} />
          <text x={e.x} y={e.up ? e.y - 11.5 : e.y + 17.5} textAnchor="middle">
            {e.up ? "↑" : "↓"} {e.n}
          </text>
        </g>
      ))}
    </svg>
    {run &&
      createPortal(
        <div ref={box} className="rk-run" role="tooltip">
            <RunCard run={run} names={names} panels={panels} more={tip.more} note={tip.note?.includes("·") ? tip.note : undefined} hint={interactive ? (tipWire.cable ? tr("Click the cable to edit it.") : tr("Click the cable to fill in its route.")) : undefined} />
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
    <div className="rk-legend" aria-label={tr("Cable legend")}>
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
            {tr("unknown")}
          </span>
        </>
      ) : (
        <span className="lg-item muted">{tr("Cables in their own color; discovered links grey")}</span>
      )}
      <span className="lg-sep" />
      <span className="lg-item">
        <i className="lg-line copper" /> {tr("copper")}
      </span>
      <span className="lg-item">
        <i className="lg-line fiber" /> {tr("fiber")}
      </span>
      <span className="lg-item">
        <i className="lg-line dac" /> DAC
      </span>
      <span className="lg-item">
        <i className="lg-line rear" /> {tr("behind the rack")}
      </span>
      <span className="lg-item">
        <i className="lg-line idle" /> {tr("no link")}
      </span>
      <span className="lg-item">
        <i className="lg-line down" /> {tr("link down")}
      </span>
      <span className="lg-item">{tr("↑ leaves the rack")}</span>
    </div>
  );
}

/** The cabling panel's content for one cable: a title, a close button, a scrolling body. */
function DockPanel({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  return (
    <div className="dock-body">
      <header className="dock-head">
        <h3>{title}</h3>
        <button className="icon-btn ghost" onClick={onClose} title={tr("Close (Esc)")} aria-label={tr("Close")}>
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
        {tr("Type")}
        <select value={media} onChange={(e) => setMedia(e.target.value as Media)}>
          <option value="">{tr("Auto (from the ports)")}</option>
          {(Object.keys(mediaNames) as Exclude<Media, "">[]).map((m) => (
            <option key={m} value={m}>
              {mediaNames[m]}
            </option>
          ))}
        </select>
      </label>
      <label>
        {tr("Speed")}
        <select value={speed} onChange={(e) => setSpeed(Number(e.target.value))}>
          {speedChoices.map((s) => (
            <option key={s} value={s}>
              {s === 0 ? autoNote ? tr("Auto ({why})", { why: autoNote }) : tr("Auto (from the live link)") : speedText(s)}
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
      <span className="field-label">{tr("Cable color")}</span>
      <span className="swatches big" role="group" aria-label={tr("Cable color")}>
        {colors.map((c) => (
          <button type="button" key={c} className="sw" aria-pressed={color === c} title={colorNames[c] ?? c} style={{ background: cableHex[c] }} onClick={() => setColor(c)} />
        ))}
      </span>
    </div>
  );
}

/** The choices of a cable's end: gear in every rack and room and, with "places", each room itself as its id below
 * zero, for when what is at the end isn't known yet. */
function GearOptions({ racks, rooms, byId, filter, places }: {
  racks: Rack[];
  rooms: HomeRoom[];
  byId: Map<string, TopoNode>;
  filter?: (it: RackItem) => boolean;
  places?: boolean;
}) {
  return holders(racks, rooms).map((h) => {
    const items = h.items.filter((it) => !filter || filter(it));
    if (!items.length && !(places && h.room)) return null;
    return (
      <optgroup key={h.key} label={h.name}>
        {places && h.room && <option value={-h.room.id}>{tr("{room}, not said where", { room: h.name })}</option>}
        {items.map((it) => (
          <option key={it.id} value={it.id}>
            {[h.rack ? spot(h.rack, it.position, 1) : placeIn(h, it), itemName(it, byId)].filter(Boolean).join(" · ")}
          </option>
        ))}
      </optgroup>
    );
  });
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
        {!known && <option value={value}>{tr("{port} (not a jack)", { port: text(value) })}</option>}
        {choices.map((c) => (
          <option key={c.name} value={c.name}>
            {c.label}
          </option>
        ))}
      </select>
      {saved && saved !== value && <span className="muted small">{tr("Saved on {saved}, which is a bond, not a jack: save to put it on {port}.", { saved: text(saved), port: text(value) })}</span>}
    </label>
  );
}

/** Edit a cable that was typed in. */
export function CableForm({ wire, ends, colors, portChoices, portText, racks, rooms, byId, suggest, onClose, onDone, onStored }: {
  wire: Wire;
  ends: [string, string];
  colors: string[];
  portChoices: PortChoices;
  portText: PortText;
  racks: Rack[];
  rooms: HomeRoom[];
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
  // The far end: gear in a rack or a room, a room alone (its id below zero), or out of the rack.
  const was = c.b_item ?? (c.b_room ? -c.b_room : 0);
  const [bItem, setBItem] = useState<number>(was);
  const aChoices = portChoices(c.a_item);
  const bChoices = bItem > 0 ? portChoices(bItem) : [];
  const pickItem = (id: number) => {
    setBItem(id);
    const ch = id > 0 ? portChoices(id) : [];
    if (id === c.b_item) setBPort(wire.b?.port ?? "");
    else setBPort(ch[0]?.name ?? "");
  };
  const { err, busy, run } = useRun();
  const moved = bItem !== was;
  // Typed as text, and exactly one room is called that: offered, never done by itself.
  const named = !bItem && !c.jack_id ? roomNamed(rooms, exit) : undefined;
  const body = {
    color,
    label: label.trim(),
    media,
    speed_mbps: speed,
    exit: exit.trim(),
    a_port: aPort !== c.a_port ? aPort : undefined,
    ...(moved && bItem > 0 ? { b_item: bItem, b_port: bPort } : {}),
    ...(moved && bItem < 0 ? { b_room: -bItem } : {}),
    ...(moved && !bItem ? { leaves: true } : {}),
    ...(!moved && bItem > 0 && bPort !== c.b_port ? { b_port: bPort } : {}),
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
      if (stored.current) onDone(tr("Cable saved."));
      else onClose();
    });
  };
  const close = () =>
    void saver.flush().then(() => {
      if (saver.state !== "error") onClose();
    });
  return (
    <DockPanel title={wire.rear ? tr("Cable behind the rack") : c.b_item ? tr("Patch cable") : c.b_room ? tr("Cable to a room") : tr("Cable leaving the rack")} onClose={close}>
      <form onSubmit={save}>
        <div className="cable-ends" style={{ ["--cc" as string]: cableHex[color] ?? color }}>
          <span className="end">{ends[0]}</span>
          <span className="via">
            {wire.speed ? speedText(wire.speed) : tr("speed unknown")} · {mediaNames[(media || wire.media || "copper") as Exclude<Media, "">]}
          </span>
          <span className="end">{ends[1]}</span>
        </div>
        {wire.link && <p className="muted small">{tr("Carries the discovered link {link}.", { link: wire.title.split(" · ")[0]! })}</p>}
        <div className="form-grid">
          {aChoices.length > 0 && <EndPort text={(x) => portText(c.a_item, x)} label={tr("First end, port")} choices={aChoices} value={aPort} onChange={setAPort} saved={c.a_port !== aPort && c.a_port === wire.a.port ? undefined : c.a_port} />}
          {suggest && bItem !== suggest.item && (
            <div className="wide replug-hint">
              <span>
                {suggest.why}{" "}
                {tr("Plug this end into {name}, {port}?", { name: itemName(allGear(racks, rooms).find((it) => it.id === suggest.item), byId), port: portText(suggest.item, suggest.port) })}
              </span>
              <button type="button" className="primary small" onClick={() => (setBItem(suggest.item), setBPort(suggest.port))}>
                {tr("Plug it in there")}
              </button>
            </div>
          )}
          <label className="wide">
            {tr("Other end")}
            <select value={bItem} onChange={(e) => pickItem(Number(e.target.value))}>
              <option value={0}>{tr("Leaves the rack")}</option>
              <GearOptions racks={racks} rooms={rooms} byId={byId} places />
            </select>
          </label>
          {bItem > 0 && bChoices.length > 0 && (
            <EndPort text={(x) => portText(bItem, x)} label={tr("Other end, port")} choices={bChoices} value={bPort} onChange={setBPort} saved={bItem === c.b_item ? c.b_port : undefined} />
          )}
          {bItem > 0 && bChoices.length === 0 && (
            <label className="wide">
              {tr("Other end, port")}
              <input value={bPort} maxLength={64} required onChange={(e) => setBPort(e.target.value)} placeholder={tr("port name")} />
            </label>
          )}
          <Swatches colors={colors} color={color} setColor={setColor} />
          <MediaSpeed media={media} setMedia={setMedia} speed={speed} setSpeed={setSpeed} autoNote={wire.speed && !c.speed_mbps ? speedText(wire.speed) : undefined} />
          {!bItem && (
            <label className="wide">
              {tr("Goes to")}
              <input value={exit} maxLength={80} required placeholder={tr("e.g. office wall jack 12, upstairs AP, rack 2")} onChange={(e) => setExit(e.target.value)} />
            </label>
          )}
          {named && (
            <div className="wide replug-hint">
              <span>{tr("There is a room called {room}. Should this cable end there?", { room: roomLabel(named, rooms) })}</span>
              <button type="button" className="primary small" onClick={() => setBItem(-named.id)}>
                {tr("Yes, link it")}
              </button>
            </div>
          )}
          <label className="wide">
            <span>
              {tr("Label")} <span className="muted">{tr("(optional)")}</span>
            </span>
            <input value={label} maxLength={80} placeholder={tr("e.g. uplink, camera 3")} onChange={(e) => setLabel(e.target.value)} />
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
                onDone(wire.link?.source === "manual" ? tr("Cable removed from the rack. The connection stays on the map: remove it there.") : tr("Cable removed."));
              })
            }
          >
            <Icon name="trash" size={15} /> {tr("Remove cable")}
          </button>
          {c.link_id && (
            <button
              type="button"
              disabled={busy}
              title={tr("Remove every cable of this route and show the discovered link again")}
              onClick={() =>
                void run(async () => {
                  await api.unroute(c.link_id!);
                  onDone(tr("Back to the discovered link."));
                })
              }
            >
              {tr("Back to discovered")}
            </button>
          )}
          <span className="spacer" />
          <SaveStatus state={saver.state} error={saver.error} />
          <button type="submit" className="primary" disabled={busy}>
            {tc("button", "Done")}
          </button>
        </div>
      </form>
    </DockPanel>
  );
}

/** Route a discovered link the way it really runs: through a patch panel, to
 * a device in a rack or out of the rack. Saved as cables tied to the link, all
 * at once. */
export function RouteForm({ wire, via, racks, rooms, cables, byId, colors, portChoices, portText, onClose, onDone }: {
  wire: Wire;
  via?: { panel: number; port: number }; // the patch panel port it was plugged into
  racks: Rack[];
  rooms: HomeRoom[];
  cables: RackCable[];
  byId: Map<string, TopoNode>;
  colors: string[];
  portChoices: PortChoices;
  portText: PortText;
  onClose: () => void;
  onDone: (msg: string) => void;
}) {
  const link = wire.link!;
  const all = holders(racks, rooms);
  const items = new Map(allGear(racks, rooms).map((it) => [it.id, it]));
  const placeBy = holderOf(all); // its rack or room
  const panels = all.flatMap((h) => h.items.filter((it) => it.kind === "patch").map((it) => ({ it, h })));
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
  const nearest = panels.find((p) => placeBy.get(wire.a.item)?.key === p.h.key) ?? panels[0];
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
      onDone(tr("Route saved."));
    });
  };

  const from = `${itemName(items.get(wire.a.item), byId)} ${portText(wire.a.item, wire.a.port)}`;
  return (
    <DockPanel title={tr("Route this cable")} onClose={onClose}>
      <form onSubmit={save}>
        <p className="muted small">
          {tr("Discovered: {link}. Say how it really runs; the rack then draws your route instead.", { link: wire.about })}
        </p>
        <ol className="route">
          <li>
            <strong>{from}</strong>
          </li>
          <li>
            <span className="field-label">{tr("Through a patch panel")}</span>
            <span className="row" style={{ margin: 0 }}>
              <select value={panel} onChange={(e) => pickPanel(Number(e.target.value))}>
                <option value={0}>{tr("No — straight to the other end")}</option>
                {panels.map(({ it, h }) => (
                  <option key={it.id} value={it.id}>
                    {tr("{name} ({rack}, {n} ports)", { name: itemName(it, byId), rack: h.name, n: portsOf(it) })}
                  </option>
                ))}
              </select>
              {panelItem && (
                <select value={port} onChange={(e) => setPort(Number(e.target.value))} aria-label={tr("Patch panel port")}>
                  {free.length === 0 && <option value={0}>{tr("No free port")}</option>}
                  {free.map((n) => {
                    const number = (panelItem.panel_id ?? "") + n;
                    const dest = behindPort(panelItem, n);
                    return (
                      <option key={n} value={n}>
                        {dest ? tr("port {n} (runs to {port})", { n: number, port: dest }) : tr("port {n}", { n: number })}
                      </option>
                    );
                  })}
                </select>
              )}
            </span>
            {panelItem && <span className="muted small">{tr("A patch cord to its front; the back of the same port carries on.")}</span>}
          </li>
          {wired ? (
            <li>
              <span className="field-label">{tr("From the back of the panel, it already goes to {port}", { port: wired })}</span>
            </li>
          ) : (
          <li>
              <span className="field-label">{panelItem ? tr("From the back of the panel, it goes") : tr("It goes")}</span>
            {wire.b && (
              <label className="radio">
                  <input type="radio" checked={dest === "device"} onChange={() => setDest("device")} />{" "}
                  {placeBy.get(wire.b.item)?.key !== placeBy.get(wire.a.item)?.key ? tr("to {name} in {rack}", { name: otherDevice, rack: placeBy.get(wire.b.item)?.name ?? "" }) : tr("to {name}", { name: otherDevice })}
                {bChoices.length > 0 ? (
                    <select value={bPort} onChange={(e) => (setBPort(e.target.value), setDest("device"))} aria-label={tr("Port on the other end")} style={{ marginLeft: 6 }}>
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
                <input type="radio" checked={dest === "leaves"} onChange={() => setDest("leaves")} /> {tr("out of the rack, to")}
            </label>
              {dest === "leaves" && <input value={exit} maxLength={80} onChange={(e) => setExit(e.target.value)} placeholder={tr("e.g. office wall jack 12")} />}
          </li>
          )}
        </ol>
        <div className="form-grid">
          <Swatches colors={colors} color={color} setColor={setColor} />
          <label>
            {tr("Type")}
            <select value={media} onChange={(e) => setMedia(e.target.value as Media)}>
              {(Object.keys(mediaNames) as Exclude<Media, "">[]).map((m) => (
                <option key={m} value={m}>
                  {mediaNames[m]}
                </option>
              ))}
            </select>
          </label>
          <span className="muted small" style={{ alignSelf: "end" }}>
            {tr("Speed comes from the link ({speed}).", { speed: wire.speed ? speedText(wire.speed) : tr("unknown") })}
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
            {tr("Cancel")}
          </button>
          <button type="submit" className="primary" disabled={busy || (!!panelItem && !port) || (!wired && dest === "leaves" && !exit.trim() && !otherDevice)}>
            {tr("Save route")}
          </button>
        </div>
      </form>
    </DockPanel>
  );
}

/** Where a cable that leaves the rack goes: a device that isn't in one, or else words. */
export interface Exit {
  text: string;
  device?: string;
  port?: string;
}
export const exitReady = (x: Exit) => x.text.trim() !== "";

/** Asks where a cable leaving the rack goes. A device can be chosen only when the cable starts at one (near): then
 * the connection goes on the map too (decision 0172). */
export function ExitTo({ value, onChange, near, nodes, mounted }: {
  value: Exit;
  onChange: (x: Exit) => void;
  near?: CableEnd;
  nodes: TopoNode[];
  mounted: ReadonlySet<string>;
}) {
  const to = near ? (value.device ?? "") : "";
  return (
    <span className="exit-to">
      {near ? (
        <label htmlFor="exit-dev">
          {tr("To a device outside the racks")}
          <DevicePick optional id="exit-dev" nodes={nodes} exclude={mounted} value={to} onChange={(device, name) => onChange(device ? { device, text: name.slice(0, 80) } : { text: "" })} />
        </label>
      ) : (
        <span className="muted small">{tr("To choose a device here, the hardware this cable starts at must be on the map: click it in View, then Add to map.")}</span>
      )}
      {to ? (
        <label htmlFor="exit-port">
          {tr("Its port")}
          <PortPick id="exit-port" deviceID={to} value={value.port ?? ""} onChange={(port) => onChange({ ...value, port })} />
        </label>
      ) : (
        <label htmlFor="exit-text">
          {near ? tr("Or somewhere else") : tr("Where does it go?")}
          <input id="exit-text" value={value.text} maxLength={80} placeholder={tr("e.g. office wall jack 12, upstairs")} onChange={(e) => onChange({ text: e.target.value })} />
        </label>
      )}
      {to && <span className="muted small">{tr("This connection also goes on the map.")}</span>}
    </span>
  );
}

export type PickInRack = (cb: ((item: number, port: string) => void) | null) => void;

type Hop = { panel: number; port: number; enter: "front" | "back" };

/** Build a cable route by hand (no discovered link needed, e.g. cables plugged
 * in with no link yet): a start port, any patch panels it passes through, and
 * where it ends (a port, or out of the rack). Saved as its cables, all at once. */
export function RouteBuilder({ start: start0, racks, rooms, cables, byId, colors, portChoices, portText, nearOf, linkTo, mounted, onPick, armed, onClose, onDone }: {
  start?: WireEnd;
  /** The device and port a cable starting here comes from, if it is one. */
  nearOf: (e: WireEnd) => CableEnd | undefined;
  /** The link to a device outside the racks: the known one, else added by hand. */
  linkTo: (near: CableEnd, x: Exit, speed?: number) => Promise<string>;
  mounted: ReadonlySet<string>;
  racks: Rack[];
  rooms: HomeRoom[];
  cables: RackCable[];
  byId: Map<string, TopoNode>;
  colors: string[];
  portChoices: PortChoices;
  portText: PortText;
  onPick: PickInRack; // ask the rack to hand over the next clicked port (null: stop)
  armed: boolean; // the rack is waiting for a port click (Esc can disarm it)
  onClose: () => void;
  onDone: (msg: string) => void;
}) {
  const items = allGear(racks, rooms).map((it) => ({ it }));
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
  const [leaves, setLeaves] = useState<Exit>({ text: "" });
  const exit = leaves.text;
  const near = start.item && start.port ? nearOf(start) : undefined;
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
  const roomAt = (e: WireEnd) => rooms.find((r) => r.id === -e.item);
  const name = (e: WireEnd) => `${itemName(byItem.get(e.item)?.it, byId)} ${portText(e.item, e.port)}`;
  const problems: string[] = [];
  const used = new Set<string>();
  for (const e of [...points, ...(toItem ? [end] : [])]) {
    if (!e.item || !e.port) continue;
    const k = `${e.item}:${e.port}`;
    if (taken.has(k)) problems.push(tr("{port} already has a cable", { port: name(e) }));
    if (used.has(k)) problems.push(tr("{port} is used twice", { port: name(e) }));
    used.add(k);
  }
  const ready = !!start.item && !!start.port && (toItem ? end.item < 0 || (!!end.item && !!end.port) : exit.trim() !== "") && problems.length === 0 && segs.length <= 8;

  const save = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      const link = !toItem && near && leaves.device ? await linkTo(near, leaves, speed) : undefined;
      const base = { color, media, speed_mbps: speed, label: label.trim(), link_id: link };
      await api.route(
        segs.map((s) => ({ ...base, a_item: s.a.item, a_port: s.a.port, ...(!s.b ? { exit: exit.trim() } : s.b.item < 0 ? { b_room: -s.b.item } : { b_item: s.b.item, b_port: s.b.port }) })),
      );
      onDone(link ? tn(segs.length, "Cable added, and the connection is on the map.", "Route added: {n} cables, and the connection is on the map.") : tn(segs.length, "Cable added.", "Route added: {n} cables."));
    });
  };

  const itemSelect = (value: number, onChange: (id: number) => void, filter?: (it: RackItem) => boolean, aria?: string, places = false) => (
    <select value={value} onChange={(e) => onChange(Number(e.target.value))} aria-label={aria}>
      {!value && <option value={0}>{tr("Choose…")}</option>}
      <GearOptions racks={racks} rooms={rooms} byId={byId} filter={filter} places={places} />
    </select>
  );
  const portSelect = (item: number, value: string, onChange: (p: string) => void, aria: string) => {
    const ch = item ? portChoices(item) : [];
    if (item && ch.length === 0)
      return <input value={value} onChange={(e) => onChange(e.target.value)} placeholder={tr("port name")} aria-label={aria} maxLength={64} />;
    return (
      <select value={value} onChange={(e) => onChange(e.target.value)} aria-label={aria} disabled={!item}>
        {!ch.some((c) => c.name === value) && <option value={value}>{value ? portText(item, value) : tr("Choose…")}</option>}
        {ch.map((c) => (
          <option key={c.name} value={c.name} disabled={taken.has(`${item}:${c.name}`)}>
            {c.label}
            {taken.has(`${item}:${c.name}`) ? ` — ${tr("has a cable")}` : ""}
          </option>
        ))}
      </select>
    );
  };
  const pickBtn = (field: string, set: (item: number, port: string) => void) => (
    <button type="button" className={`pick-btn ${picking === field ? "on" : ""}`} onClick={() => pick(field, set)} title={tr("Click a port in the rack to fill this in")}>
      {picking === field ? tr("Click a port…") : tr("Pick in rack")}
    </button>
  );

  return (
    <DockPanel title={tr("New cable route")} onClose={onClose}>
      <form onSubmit={save} className="route-build">
        <p className="muted small">
          {tr("For cables that are plugged in but have no link yet, or that discovery can't see. Choose each end and the patch panels in between, or use “Pick in rack” and click the port.")}
        </p>
        <ol className="rb-steps">
          <li>
            <span className="field-label">{tr("From")}</span>
            <span className="rb-row">
              {itemSelect(start.item, (id) => setStart({ item: id, port: firstPort(id) }), undefined, tr("Start item"))}
              {portSelect(start.item, start.port, (p) => setStart({ ...start, port: p }), tr("Start port"))}
            </span>
            {pickBtn("start", (item, port) => setStart({ item, port }))}
          </li>
          {hops.map((h, i) => (
            <li key={i} className="hop">
              <span className="field-label">
                {tr("Through a patch panel")}
                <button type="button" className="linklike small" onClick={() => setHops(hops.filter((_, j) => j !== i))}>
                  {tr("remove")}
                </button>
              </span>
              <span className="rb-row">
                {itemSelect(h.panel, (id) => setHop(i, { panel: id }), (it) => it.kind === "patch", tr("Patch panel"))}
                <select value={h.port} onChange={(e) => setHop(i, { port: Number(e.target.value) })} aria-label={tr("Patch panel port")}>
                  {Array.from({ length: portsOf(byItem.get(h.panel)?.it ?? ({ kind: "patch", ports: 24, height: 1 } as RackItem)) }, (_, k) => k + 1).map((n) => {
                    const number = (byItem.get(h.panel)?.it.panel_id ?? "") + n;
                    const busyHere = taken.has(`${h.panel}:${n}`) || taken.has(`${h.panel}:r${n}`);
                    return (
                      <option key={n} value={n} disabled={busyHere}>
                        {busyHere ? tr("port {n} — has a cable", { n: number }) : tr("port {n}", { n: number })}
                      </option>
                    );
                  })}
                </select>
              </span>
              <span className="seg small-seg" role="group" aria-label={tr("Which side it comes in")}>
                <button type="button" aria-pressed={h.enter === "front"} onClick={() => setHop(i, { enter: "front" })}>
                  {tr("In the front, out the back")}
                </button>
                <button type="button" aria-pressed={h.enter === "back"} onClick={() => setHop(i, { enter: "back" })}>
                  {tr("In the back, out the front")}
                </button>
              </span>
            </li>
          ))}
          <li className="add">
            <button type="button" onClick={addHop} disabled={panels.length === 0 || hops.length >= 7} title={panels.length ? "" : tr("Add a patch panel to a rack first")}>
              {tr("+ Through a patch panel")}
            </button>
          </li>
          <li>
            <span className="field-label">{tr("To")}</span>
            <span className="seg small-seg" role="group" aria-label={tr("Where it ends")}>
              <button type="button" aria-pressed={toItem} onClick={() => setToItem(true)}>
                {rooms.length ? tr("A port or a room") : tr("A port in a rack")}
              </button>
              <button type="button" aria-pressed={!toItem} onClick={() => setToItem(false)}>
                {tr("Out of the rack")}
              </button>
            </span>
            {toItem ? (
              <>
                <span className="rb-row">
                  {itemSelect(end.item, (id) => setEnd({ item: id, port: id > 0 ? firstPort(id) : "" }), undefined, tr("End item"), true)}
                  {end.item >= 0 && portSelect(end.item, end.port, (p) => setEnd({ ...end, port: p }), tr("End port"))}
                </span>
                {pickBtn("end", (item, port) => setEnd({ item, port }))}
              </>
            ) : (
              <ExitTo value={leaves} onChange={setLeaves} near={near} nodes={[...byId.values()]} mounted={mounted} />
            )}
          </li>
        </ol>

        <div className="form-grid">
          <Swatches colors={colors} color={color} setColor={setColor} />
          <MediaSpeed media={media} setMedia={setMedia} speed={speed} setSpeed={setSpeed} autoNote={tr("from the ports when they link")} />
          <label className="wide">
            <span>
              {tr("Label")} <span className="muted">{tr("(optional, on every cable of the route)")}</span>
            </span>
            <input value={label} maxLength={80} placeholder={tr("e.g. truenas LAN 1")} onChange={(e) => setLabel(e.target.value)} />
          </label>
        </div>

        <div className="rb-preview" style={{ ["--cc" as string]: cableHex[color] }}>
          <span className="field-label">
            {tn(segs.length, "{n} cable", "{n} cables")}
          </span>
          <ol>
            {segs.map((s, i) => (
              <li key={i}>
                {start.item ? name(s.a) : "…"} → {s.b ? (s.b.item < 0 ? roomAt(s.b)?.name : s.b.item && s.b.port ? name(s.b) : "…") : exit.trim() ? tr("out of the rack: {where}", { where: exit.trim() }) : tr("out of the rack")}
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
            {tr("Cancel")}
          </button>
          <button type="submit" className="primary" disabled={busy || !ready}>
            {tr("Save route")}
          </button>
        </div>
      </form>
    </DockPanel>
  );
}
