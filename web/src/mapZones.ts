// Zones describe a layout. Membership is independent of discovered cabling.
import type { MapZone, Point } from "./api";
import type { Box } from "./snap";

export const zoneNodeID = (id: string) => `zone:${id}`;
export const MIN_ZONE = { w: 200, h: 96 };
// Leave space for the port label just above a card, below the zone controls.
const PAD = 18, HEADER = 68;

export function ancestors(zones: MapZone[], id: string): MapZone[] {
  const by = new Map(zones.map((z) => [z.id, z]));
  const parents: MapZone[] = [];
  let at = by.get(id);
  while (at?.parent) {
    at = by.get(at.parent);
    if (!at || at.id === id || parents.includes(at)) break;
    parents.push(at);
  }
  return parents;
}

/** One direct owner per device. A nested zone carries all of its descendants. */
export function editZone(zones: MapZone[], next: MapZone): MapZone[] {
  const take = new Set(next.members);
  const updated = zones.map((z) => z.id === next.id ? next : { ...z, members: z.members.filter((id) => !take.has(id)) });
  return zones.some((z) => z.id === next.id) ? updated : [...updated, next];
}

/** Removing a frame promotes its contents one level. No card moves or disappears. */
export function removeZone(zones: MapZone[], gone: MapZone): MapZone[] {
  return zones.filter((z) => z.id !== gone.id).map((z) => {
    if (z.parent === gone.id) return { ...z, parent: gone.parent };
    if (z.id === gone.parent) return { ...z, members: [...z.members, ...gone.members] };
    return z;
  });
}

/** Wi-Fi-only clients follow their current AP even if they used to be
 * wired. Derive their placement afresh without editing saved memberships. */
export function zoneTree(zones: MapZone[], wifi?: ReadonlyMap<string, string>) {
  const owner = new Map<string, MapZone>();
  const direct = new Map<string, string[]>();
  const children = new Map<string, MapZone[]>();
  for (const z of zones) {
    const ids = z.members.filter((id) => !wifi?.has(id));
    direct.set(z.id, ids);
    for (const id of ids) owner.set(id, z);
    if (z.parent) {
      const siblings = children.get(z.parent);
      if (siblings) siblings.push(z);
      else children.set(z.parent, [z]);
    }
  }
  if (wifi) for (const [id, ap] of wifi) {
    const zone = owner.get(ap);
    if (!zone) continue;
    direct.get(zone.id)!.push(id);
    owner.set(id, zone);
  }

  const roots = zones.filter((z) => !z.parent);
  const contents = new Map<string, string[]>();
  const visit = (z: MapZone): string[] => {
    const ids = [...direct.get(z.id)!, ...(children.get(z.id) ?? []).flatMap(visit)];
    contents.set(z.id, ids);
    return ids;
  };
  roots.forEach(visit);
  return { roots, owner, direct, children, contents };
}

export type ZoneTree = ReturnType<typeof zoneTree>;

/** Move only new automatic positions clear of the zones, keeping their column order. */
export function avoidZones(positions: Map<string, Point>, zones: MapZone[] | undefined,
  at: Map<string, Point>, size: (id: string) => { w: number; h: number }, wifi?: ReadonlyMap<string, string>) {
  if (!zones?.length || !positions.size) return;
  const tree = zoneTree(zones, wifi);
  const cards = new Map<string, Box>();
  for (const id of tree.owner.keys()) {
    const p = at.get(id) ?? positions.get(id);
    if (p) cards.set(id, { ...p, ...size(id) });
  }
  const frames = zoneFrames(tree, cards);
  const fixed = tree.roots.map((z) => frames.get(z.id)!);
  const shifted: Box[] = [];
  for (const [id, p] of [...positions].sort((a, b) => a[1].y - b[1].y)) {
    if (tree.owner.has(id)) continue;
    const b = { ...p, ...size(id) };
    const crosses = (o: Box) => b.x < o.x + o.w + 16 && o.x < b.x + b.w + 16;
    const hits = (o: Box) => crosses(o) && b.y < o.y + o.h + 16 && o.y < b.y + b.h + 16;
    if (!fixed.some(hits) && !shifted.some(hits)) continue;
    for (const o of [...fixed, ...shifted].filter(crosses).sort((a, b) => a.y - b.y)) {
      if (hits(o)) b.y = o.y + o.h + 24;
    }
    positions.set(id, { x: b.x, y: b.y });
    shifted.push(b);
  }
}

/** Fit around contents on creation. Later a hand-sized frame can grow to
 * accommodate new card sizes without overriding the saved dimensions. */
export function around(boxes: Box[], fallback: Box): Box {
  if (!boxes.length) return fallback;
  const x = Math.floor(Math.min(...boxes.map((b) => b.x)) - PAD);
  const y = Math.floor(Math.min(...boxes.map((b) => b.y)) - HEADER);
  const w = Math.ceil(Math.max(...boxes.map((b) => b.x + b.w)) + PAD - x);
  const h = Math.ceil(Math.max(...boxes.map((b) => b.y + b.h)) + PAD - y);
  return { x, y, w: Math.max(MIN_ZONE.w, w), h: Math.max(MIN_ZONE.h, h) };
}

export function zoneFrames(tree: ZoneTree, cards: Map<string, Box>) {
  const frames = new Map<string, Box>();
  function visit(z: MapZone): Box {
    const area = around([
      ...tree.direct.get(z.id)!.flatMap((id) => cards.get(id) ?? []),
      ...(tree.children.get(z.id) ?? []).map(visit),
    ], z);
    const x = Math.min(z.x, area.x), y = Math.min(z.y, area.y);
    const box = { x, y, w: Math.max(z.x + z.w, area.x + area.w) - x, h: Math.max(z.y + z.h, area.y + area.h) - y };
    frames.set(z.id, box);
    return box;
  }
  tree.roots.forEach(visit);
  return frames;
}

export interface ZoneMotion {
  id: string;
  resize: boolean;
  start?: Box;
  dx: number;
  dy: number;
}

export function moveZone(zones: MapZone[], motion: ZoneMotion, positions: Map<string, Point>) {
  const { id, dx, dy, resize } = motion;
  const moved = new Map<string, Point>();
  if (!zones.find((z) => z.id === id && !z.locked)) return { zones, moved };
  const moving = new Set<string>();
  if (!resize) {
    const tree = zoneTree(zones);
    const collect = (at: string) => {
      moving.add(at);
      for (const child of tree.children.get(at) ?? []) collect(child.id);
    };
    collect(id);
    for (const key of tree.contents.get(id) ?? []) {
      const p = positions.get(key);
      if (p) moved.set(key, { x: p.x + dx, y: p.y + dy });
    }
  }
  const next = zones.map((z) => {
    if (resize && z.id === id) {
      // A child may have extended the frame past its saved rectangle.
      const { x, y, w, h } = motion.start ?? z;
      return { ...z, x, y, w: Math.max(MIN_ZONE.w, w + dx), h: Math.max(MIN_ZONE.h, h + dy) };
    }
    return moving.has(z.id) ? { ...z, x: z.x + dx, y: z.y + dy } : z;
  });
  return { zones: next, moved };
}
