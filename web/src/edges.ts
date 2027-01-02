// Turns API links into map edges.
//
// Members of one bond/LAG are drawn as a single edge ("×2"), since that is
// one logical connection; the side panel lists every member cable.
// Other parallel cables between the same two devices get side-by-side offsets.

import type { Edge } from "@xyflow/react";
import type { AttachedLink, End, LinkSource, NoData, TopoLink, WirelessLink } from "./api";
import type { BundleRoute, Route } from "./cableRoutes";
import { t, tc, tn } from "./i18n";
import type { Tone } from "./mapLens";
import type { Fold } from "./fold";

export interface LinkEdgeData extends Record<string, unknown> {
  /** Actual endpoint names when one or both ends are hidden by a zone. */
  zoneEnds?: [string, string];
  links: TopoLink[];
  source: LinkSource; // the weakest evidence among members sets the style
  down: boolean; // every member is down
  downs: number; // how many of its links are down
  noData?: NoData; // nothing has reported it since
  partial: boolean; // some members are down
  speedMbps: number; // aggregate
  aLabel: string;
  bLabel: string;
  offset: number; // px, perpendicular, for parallel edges
  crowded?: boolean; // one of many lit at once: only the labels that fit
  highlight?: boolean; // an end device is selected
  pointed?: boolean; // under the pointer, or clicked
  tip?: boolean; // under the pointer: show both ends in front
  faint?: boolean; // the map is pointing out something else
  tone?: Tone; // it is part of what the map points out (mapLens.ts)
  fold?: string; // every cable to the clients in this card (fold.ts)
  route?: Route; // where it's drawn, set once its devices are placed
}

export type LinkEdge = Edge<LinkEdgeData, "link">;

/** A management controller tied to its server (not a cable). */
export interface MgmtEdgeData extends Record<string, unknown> {
  faint?: boolean;
  kind: string; // "iDRAC", "iLO"…
  down: boolean;
  highlight?: boolean;
}
export type MgmtEdge = Edge<MgmtEdgeData, "mgmt">;

/** A device on Wi-Fi, joined to its access point (not a cable). */
export interface WifiEdgeData extends Record<string, unknown> {
  wifi: WirelessLink;
  quiet?: boolean; // one of the many shown by "all Wi-Fi devices": no label until lit
  highlight?: boolean; // an end device is selected
  pointed?: boolean; // under the pointer, or tapped
  faint?: boolean;
}
export type WifiEdge = Edge<WifiEdgeData, "wifi">;

/** A device plugged into its machine over USB (not a cable). */
export interface UsbEdgeData extends Record<string, unknown> {
  highlight?: boolean; // an end device is selected
  pointed?: boolean; // under the pointer, or tapped
  faint?: boolean;
}
export type UsbEdge = Edge<UsbEdgeData, "usb">;

/** Cables that run together (decision 0130): drawn over them, so each shows only where it is on its own. */
export interface BundleEdgeData extends Record<string, unknown> {
  route: BundleRoute;
  faint?: boolean; // all of its cables are
  lit: LinkEdge[]; // the ones that stand out: drawn over the bundle, all the way
  rows?: { port: string; name: string; down: boolean; color: string }[]; // under the pointer: what is in it
}
export type BundleEdge = Edge<BundleEdgeData, "bundle">;
/** What joins two devices; a bundle is only how some of them are drawn. */
export type JoinEdge = LinkEdge | MgmtEdge | WifiEdge | UsbEdge;
export type MapEdge = JoinEdge | BundleEdge;

export function wifiEdges(wireless: WirelessLink[], quiet: ReadonlySet<string>): WifiEdge[] {
  return wireless.map((w) => ({
    id: `w:${w.device_id}`,
    type: "wifi",
    source: w.ap_id,
    target: w.device_id,
    selectable: false,
    data: { wifi: w, quiet: quiet.has(w.device_id) },
  }));
}

export function usbEdges(attached: AttachedLink[]): UsbEdge[] {
  return attached.map((a) => ({ id: `u:${a.device_id}`, type: "usb", source: a.host_id, target: a.device_id, selectable: false, data: {} }));
}

const strength: Record<LinkSource, number> = { manual: 4, lldp: 3, lacp: 2, fdb: 1 };

/** A trunk itself, as distinct from one of its identified member ports. */
export function isBond(e: End): boolean {
  return !!e.is_bond || !!e.ports?.length;
}
/** A learned link between aggregates identifies no individual cable. */
export function isAggregateLink(l: TopoLink): boolean {
  return !!l.aggregate_only && l.source === "fdb" && isBond(l.a) && isBond(l.b);
}
const bondOf = (e: End) => isBond(e) ? e.interface : e.bond;

/** Display the pairs the report actually identifies. LLDP can name a whole
 * aggregate at one end (0185). Neither a LACP partner nor a MAC table
 * establishes the wiring of a bond. List those members independently. */
export function cablePorts(links: TopoLink[]) {
  const pairs: TopoLink[] = [];
  const unpaired: TopoLink[] = [];
  const bonded = links.some((l) => bondOf(l.a) || bondOf(l.b) || l.source === "lacp");
  for (const l of links) {
    const known = (side: "a" | "b") => {
      const end = l[side];
      return end.interface && !isBond(end) && !links.some((other) => other !== l && other[side].interface === end.interface);
    };
    const direct = l.source === "lldp" || l.source === "manual";
    if (bonded && (!direct || !known("a") || !known("b"))) unpaired.push(l);
    else pairs.push(l);
  }
  const group = links.length === 1 && isAggregateLink(links[0]!) ? links[0] : undefined;
  const listed = group && (group.a.bond_members?.length ?? 0) >= 2 &&
    group.a.bond_members?.length === group.b.bond_members?.length;
  const side = (key: "a" | "b") => {
    const bond = links.map((l) => l[key]).find((e) => bondOf(e));
    const members = new Map<string, { label: string; down: boolean }>();
    for (const l of unpaired) {
      const e = l[key];
      // Candidates belong to the trunk as a whole. A failed cable says
      // nothing about which of these ports is down.
      if (listed && e.bond_members) members.set(e.interface, { label: e.bond_members.join(" + "), down: false });
      else if (e.ports?.length) members.set(e.interface, { label: e.ports.join(` ${t("or")} `), down: false });
      else if (!isBond(e) && e.interface) members.set(e.interface, { label: portText(e), down: l.status === "down" });
    }
    return { bond: bond && (isBond(bond) ? bond.label || bond.interface : bond.bond), members: [...members.values()] };
  };
  return { pairs, unknown: unpaired.length > 0 && !listed, a: side("a"), b: side("b") };
}

const FEW = 3; // more ports than this say less than the bond's name

/** An end's port, "" when it isn't known. Heard on a bond, the cable is in one of its ports: "port25 or port26". */
export function portText(e: End): string {
  const n = e.ports?.length ?? 0;
  if (n > 1 && n <= FEW) return e.ports!.join(` ${t("or")} `);
  return e.label || e.interface || "";
}

/** A side's port label; "" when the port isn't known (e.g. a client seen in a
 * switch's MAC table, or a cable added by hand without a port). */
function sideLabel(ends: End[]): string {
  const first = ends[0]!;
  if (ends.length > 1) {
    const bond = ends.find((e) => e.bond)?.bond;
    if (bond) return `${bond} (${ends.length}×)`;
    const names = [...new Set(ends.map((e) => e.interface).filter(Boolean))];
    if (names.length === 0) return "";
    if (names.length === 1) return first.ports?.length === ends.length && ends.length <= FEW ? first.ports.join(", ") : names[0]!;
    return tn(names.length, "{n} port", "{n} ports");
  }
  return portText(first);
}

/** The cables to a fold's clients, as one line to its card: end a is the device they are plugged into. */
export function foldEdge(f: Fold, links: TopoLink[]): LinkEdge {
  const mine = new Set(f.ids);
  const ls = links.filter((l) => mine.has(l.a.device_id) || mine.has(l.b.device_id)).map((l) => (l.a.device_id === f.on ? l : { ...l, a: l.b, b: l.a }));
  return {
    id: `e:${f.id}`, type: "link", source: f.on, target: f.id,
    data: { links: ls, source: ls.some((l) => l.source === "fdb") ? "fdb" : ls[0]!.source, down: false, downs: 0, partial: false, fold: f.id,
      speedMbps: Math.max(...ls.map((l) => l.speed_mbps ?? 0)), aLabel: "", bLabel: "", offset: 0 },
  };
}

export function buildEdges(links: TopoLink[]): LinkEdge[] {
  // Orient every link the same way per device pair (lower id = source).
  const oriented = links.map((l) => (l.a.device_id <= l.b.device_id ? l : { ...l, a: l.b, b: l.a }));
  // A member can be missing its peer while another reports the far bond.
  // Reuse a unique group key only. Never fill in either end of the cable.
  const peer = new Map<string, string | null>();
  const side = (e: End, other: End) => `${e.device_id}|${other.device_id}|${bondOf(e)}`;
  for (const { a, b } of oriented) {
    if (!bondOf(a) || !bondOf(b)) continue;
    for (const [here, far] of [[a, b], [b, a]] as const) {
      const key = side(here, far);
      const name = bondOf(far)!;
      peer.set(key, peer.has(key) && peer.get(key) !== name ? null : name);
    }
  }
  const groups = new Map<string, TopoLink[]>();
  for (const l of oriented) {
    const a = bondOf(l.a) || (bondOf(l.b) && peer.get(side(l.b, l.a)));
    const b = bondOf(l.b) || (bondOf(l.a) && peer.get(side(l.a, l.b)));
    const key = a || b
      ? `${l.a.device_id}|${l.b.device_id}|bond:${a ?? ""}|bond:${b ?? ""}`
      : `${l.a.device_id}|${l.b.device_id}|link:${l.id}`;
    const g = groups.get(key);
    if (g) g.push(l);
    else groups.set(key, [l]);
  }

  const edges: LinkEdge[] = [];
  for (const [key, ls] of groups) {
    ls.sort((x, y) => x.a.interface.localeCompare(y.a.interface, undefined, { numeric: true }));
    const first = ls[0]!;
    const weakest = ls.reduce((w, l) => (strength[l.source] < strength[w] ? l.source : w), first.source);
    const down = ls.filter((l) => l.status === "down").length;
    edges.push({
      id: `e:${key}`,
      type: "link",
      source: first.a.device_id,
      target: first.b.device_id,
      data: {
        links: ls,
        source: weakest,
        down: down === ls.length,
        downs: down,
        partial: down > 0 && down < ls.length,
        noData: ls.every((l) => l.status === "up" && l.no_data) ? first.no_data : undefined,
        speedMbps: ls.reduce((s, l) => s + (l.status === "up" ? (l.speed_mbps ?? 0) : 0), 0),
        aLabel: sideLabel(ls.map((l) => l.a)),
        bLabel: sideLabel(ls.map((l) => l.b)),
        offset: 0,
      },
    });
  }

  // Parallel edges between the same pair: spread them out.
  const pairs = new Map<string, LinkEdge[]>();
  for (const e of edges) {
    const k = `${e.source}|${e.target}`;
    const p = pairs.get(k);
    if (p) p.push(e);
    else pairs.set(k, [e]);
  }
  for (const p of pairs.values()) {
    p.forEach((e, i) => {
      e.data!.offset = (i - (p.length - 1) / 2) * 16;
    });
  }
  return edges;
}

/** What's written on a cable's middle ("×2 · 20G"), "" for nothing. A lit
 * cable shows its speed even when it's an ordinary one. */
export function midText(d: LinkEdgeData, lit: boolean): string {
  if (d.fold) return "";
  if (d.down) return tc("status", "down");
  const count = d.links.length;
  if (d.partial) return t("{n} of {all} down", { n: d.downs, all: count });
  if (count === 1 && isAggregateLink(d.links[0]!)) return [t("Bond"), formatSpeed(d.speedMbps)].filter(Boolean).join(" · ");
  if (!(count > 1 || d.speedMbps >= 10000 || lit)) return "";
  return [count > 1 ? `×${count}` : "", formatSpeed(d.speedMbps)].filter(Boolean).join(" · ");
}

export function formatSpeed(mbps: number): string {
  if (!mbps) return "";
  if (mbps >= 1000) return `${+(mbps / 1000).toFixed(1)}G`;
  return `${mbps}M`;
}
