// Turns API links into map edges.
//
// Members of one bond/LAG are drawn as a single edge ("×2"), since that is
// one logical connection; the side panel lists every member cable.
// Other parallel cables between the same two devices get side-by-side offsets.

import type { Edge } from "@xyflow/react";
import type { End, LinkSource, TopoLink, WirelessLink } from "./api";
import type { Route } from "./cableRoutes";
import type { Tone } from "./mapLens";

export interface LinkEdgeData extends Record<string, unknown> {
  links: TopoLink[];
  source: LinkSource; // the weakest evidence among members sets the style
  down: boolean; // every member is down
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
export type MapEdge = LinkEdge | MgmtEdge | WifiEdge;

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

const strength: Record<LinkSource, number> = { manual: 4, lldp: 3, lacp: 2, fdb: 1 };

function endKey(e: End, other: End): string {
  if (e.bond) return `bond:${e.bond}`;
  if (other.bond) return e.interface ? `bondpeer` : "";
  return e.interface;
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
    if (names.length === 1) return names[0]!;
    return `${names.length} ports`;
  }
  return first.label || first.interface || "";
}

export function buildEdges(links: TopoLink[]): LinkEdge[] {
  // Orient every link the same way per device pair (lower id = source).
  const oriented = links.map((l) => (l.a.device_id <= l.b.device_id ? l : { ...l, a: l.b, b: l.a }));
  const groups = new Map<string, TopoLink[]>();
  for (const l of oriented) {
    const bonded = !!(l.a.bond || l.b.bond);
    const key = bonded
      ? `${l.a.device_id}|${l.b.device_id}|${endKey(l.a, l.b)}|${endKey(l.b, l.a)}`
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
        partial: down > 0 && down < ls.length,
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
  if (d.down) return "down";
  const count = d.links.length;
  if (!(count > 1 || d.speedMbps >= 10000 || lit)) return "";
  return [count > 1 ? `×${count}` : "", formatSpeed(d.speedMbps)].filter(Boolean).join(" · ");
}

export function formatSpeed(mbps: number): string {
  if (!mbps) return "";
  if (mbps >= 1000) return `${+(mbps / 1000).toFixed(1)}G`;
  return `${mbps}M`;
}
