// Zones describe a layout. Membership is independent of discovered cabling.
import type { MapZone, Point, TopoNode, Topology } from "./api";
import { buildEdges, isBond, type JoinEdge, type LinkEdge, type MapEdge } from "./edges";
import { t } from "./i18n";
import { PILL } from "./layout";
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

/** A failed write may have already restored the state requested at click time. */
export function zoneWithLock(zones: MapZone[], id: string, locked: boolean): MapZone | undefined {
  const current = zones.find((z) => z.id === id);
  if (current && !!current.locked !== locked) return { ...current, locked };
}

/** Reapply only the fields and checkboxes changed since opening the editor.
 * The original selection may include an optimistic assignment that failed. */
export function zoneFromEditor(zones: MapZone[], submitted: MapZone, opened?: MapZone): MapZone | undefined {
  const current = zones.find((z) => z.id === submitted.id);
  if (current?.locked || !!current !== !!opened) return; // don't recreate a missing zone
  if (submitted.parent && submitted.parent !== opened?.parent && !zones.some((z) => z.id === submitted.parent && !z.locked)) return;
  const before = new Set(opened?.members);
  const checked = new Set(submitted.members);
  const members = new Set(current?.members);
  for (const id of before) if (!checked.has(id)) members.delete(id);
  for (const id of checked) if (!before.has(id)) members.add(id);
  if (zones.some((z) => z.locked && z.members.some((id) => members.has(id)))) return;
  if (!opened || !current) return submitted;
  return {
    ...current,
    name: submitted.name === opened.name ? current.name : submitted.name,
    color: submitted.color === opened.color ? current.color : submitted.color,
    parent: submitted.parent === opened.parent ? current.parent : submitted.parent,
    follow: !!submitted.follow === !!opened.follow ? current.follow : submitted.follow,
    members: [...members],
  };
}

/** One direct owner per device. A nested zone carries all of its descendants. */
export function editZone(zones: MapZone[], next: MapZone): MapZone[] {
  const take = new Set(next.members);
  const updated = zones.map((z) => z.id === next.id ? next : { ...z, members: z.members.filter((id) => !take.has(id)) });
  return zones.some((z) => z.id === next.id) ? updated : [...updated, next];
}

/** Puts one device directly in a zone, or in none. */
export function assignZone(zones: MapZone[], id: string, to?: string): MapZone[] {
  return zones.map((z) => {
    const members = z.members.filter((m) => m !== id);
    if (z.id === to) return { ...z, members: [...members, id] };
    return members.length === z.members.length ? z : { ...z, members };
  });
}

/** "Equipment room › Rack 01" */
export const zonePath = (zones: MapZone[], z: MapZone) =>
  [z, ...ancestors(zones, z.id)].reverse().map((p) => p.name).join(" › ");

/** Removing a frame promotes its contents one level. No card moves or disappears. */
export function removeZone(zones: MapZone[], gone: MapZone): MapZone[] {
  return zones.filter((z) => z.id !== gone.id).map((z) => {
    if (z.parent === gone.id) return { ...z, parent: gone.parent };
    if (z.id === gone.parent) return { ...z, members: [...z.members, ...gone.members] };
    return z;
  });
}

/** The zone each client would be in by its cable (decision 0205): the innermost one around the switch it is plugged into
 * that takes in such clients. Not when it is plugged into switches of different zones. A management controller goes with
 * its server. In the order of the ports, for places in the same order. */
export function byCable(t: Pick<Topology, "nodes" | "links">, zones: MapZone[] | undefined): Map<string, string> {
  const out = new Map<string, string>();
  if (!zones?.some((z) => z.follow)) return out;
  const home = new Map<string, string>();
  for (const z of zones) {
    const to = [z, ...ancestors(zones, z.id)].find((p) => p.follow);
    if (to) for (const id of z.members) home.set(id, to.id);
  }
  const nodes = new Map(t.nodes.map((n) => [n.id, n]));
  const on = new Map<string, { zones: Set<string | undefined>; port: string }>();
  for (const l of t.links) for (const [me, it] of [[l.a, l.b], [l.b, l.a]] as const) {
    const n = nodes.get(me.device_id), sw = nodes.get(it.device_id);
    if (n?.kind !== "client" || n.wifi_only || n.bmc_of || !sw || !["switch", "unmanaged"].includes(sw.kind)) continue;
    const at = on.get(n.id) ?? { zones: new Set(), port: `${sw.name} ${it.label || it.interface}` };
    at.zones.add(home.get(sw.id));
    on.set(n.id, at);
  }
  for (const [id, at] of [...on].sort(([, a], [, b]) => a.port.localeCompare(b.port, undefined, { numeric: true }))) {
    const [to] = at.zones;
    if (to && at.zones.size === 1) out.set(id, to);
  }
  return out;
}

/** The clients that follow their switch into a zone. One whose zone was chosen by hand doesn't, also when that is none. */
export function plugged(t: Pick<Topology, "nodes" | "links">, zones: MapZone[] | undefined, none: readonly string[] | undefined): Map<string, string> {
  const chosen = new Set([...(zones ?? []).flatMap((z) => z.members), ...(none ?? [])]);
  return new Map([...byCable(t, zones)].filter(([id]) => !chosen.has(id)));
}

/** The zones with these devices among their members: for who is in a zone, not to be saved. */
export function withPlugged(zones: MapZone[], follows: ReadonlyMap<string, string>): MapZone[] {
  if (!follows.size) return zones;
  return zones.map((z) => {
    const more = [...follows].filter(([, to]) => to === z.id).map(([id]) => id);
    return more.length ? { ...z, members: [...z.members, ...more] } : z;
  });
}

type Wired = Pick<Topology, "nodes" | "links" | "zones" | "no_zone" | "no_room">;

/** Those of them that are in that zone: not while it has no room for them. */
export const seated = (t: Wired) => new Map([...plugged(t, t.zones, t.no_zone)].filter(([id, z]) => t.no_room?.[id] !== z));

/** Everyone in the zones of this map, by hand or by cable. */
export const zonesOf = (t: Wired) => t.zones && withPlugged(t.zones, seated(t));

/** The zone a client has its place in because it followed its switch there: its anchor, unless that is an access point. */
export const zoneAnchor = (n: Pick<TopoNode, "anchor">, zones: MapZone[] | undefined) => (zones?.some((z) => z.id === n.anchor) ? n.anchor : undefined);

/** Whose cable brought them to a zone since they got their place on the map (`joined`, with the zone), or out of one (`left`). */
export function replugged(t: Wired) {
  const follows = plugged(t, t.zones, t.no_zone);
  const nodes = new Map(t.nodes.map((n) => [n.id, n]));
  const chosen = new Set([...(t.zones ?? []).flatMap((z) => z.members), ...(t.no_zone ?? [])]);
  return {
    joined: new Map([...follows].filter(([id, z]) => nodes.get(id)!.anchor !== z)),
    left: new Set(t.nodes.filter((n) => !n.wifi_only && zoneAnchor(n, t.zones) && !follows.has(n.id) && !chosen.has(n.id)).map((n) => n.id)),
  };
}

/** Wi-Fi-only clients follow their current AP even if they used to be
 * wired. Derive their placement afresh without editing saved memberships. */
export function zoneTree(zones: MapZone[], wifi?: ReadonlyMap<string, string>, collapsed: ReadonlySet<string> = new Set()) {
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
  const hidden = new Map<string, string>(); // device → outermost closed frame on the map
  const visit = (z: MapZone, cover?: string): string[] => {
    const frame = cover ?? (collapsed.has(z.id) ? zoneNodeID(z.id) : undefined);
    const members = direct.get(z.id)!;
    if (frame) for (const id of members) hidden.set(id, frame);
    const ids = [...members, ...(children.get(z.id) ?? []).flatMap((child) => visit(child, frame))];
    contents.set(z.id, ids);
    return ids;
  };
  for (const root of roots) visit(root);

  // Return just the frames on the requested paths. Their previous state
  // stays intact so a trace can be dismissed without changing the map.
  const byID = new Map(zones.map((z) => [z.id, z]));
  const reveal = (ids: readonly string[]) => {
    const open = new Set<string>();
    for (const id of ids) {
      let at = owner.get(id);
      while (at) {
        if (collapsed.has(at.id)) open.add(at.id);
        at = at.parent ? byID.get(at.parent) : undefined;
      }
    }
    return open;
  };
  return { roots, owner, direct, children, contents, collapsed, hidden, reveal };
}

export type ZoneTree = ReturnType<typeof zoneTree>;

/** Keep automatic positions clear of the expanded zones, even when folded locally. */
export function avoidZones(positions: Map<string, Point>, zones: MapZone[] | undefined,
  at: Map<string, Point>, size: (id: string) => { w: number; h: number }, wifi?: ReadonlyMap<string, string>,
  parents?: ReadonlyMap<string, string>) {
  if (!zones?.length || !positions.size) return;
  const tree = zoneTree(zones, wifi);
  const cards = new Map<string, Box>();
  for (const id of tree.owner.keys()) {
    const p = at.get(id) ?? positions.get(id);
    if (p) cards.set(id, { ...p, ...size(id) });
  }
  const frames = zoneFrames(tree, cards);
  const taken = tree.roots.map((z) => frames.get(z.id)!);
  const order = [...positions].filter(([id]) => !tree.owner.has(id)).sort((a, b) => a[1].y - b[1].y);
  // Tidy up: leave a cable lane above the outer frame, even when the
  // switch feeds devices in nested racks. Its uplink may need room too.
  const cableGap = 40;
  const ceiling = new Map<string, number>();
  const keepParentAbove = (child: string, top: number) => {
    const parent = parents?.get(child);
    if (parent) ceiling.set(parent, Math.min(ceiling.get(parent) ?? Infinity, top));
  };
  const place = (id: string, p: Point, limit?: number) => {
    const b = { ...p, ...size(id) };
    const up = limit !== undefined;
    if (up) b.y = Math.min(b.y, limit - b.h - cableGap);
    const crosses = (o: Box) => b.x < o.x + o.w + 16 && o.x < b.x + b.w + 16;
    const hits = (o: Box) => crosses(o) && b.y < o.y + o.h + 16 && o.y < b.y + b.h + 16;
    if (taken.some(hits)) {
      const obstacles = taken.filter(crosses).sort((a, b) => up ? b.y + b.h - (a.y + a.h) : a.y - b.y);
      for (const o of obstacles) if (hits(o)) b.y = up ? o.y - b.h - 24 : o.y + o.h + 24;
    }
    if (up) keepParentAbove(id, b.y);
    if (up || b.y !== p.y) taken.push(b);
    if (b.y !== p.y) positions.set(id, { x: b.x, y: b.y });
  };
  if (parents) {
    for (const z of tree.roots) {
      for (const id of tree.contents.get(z.id)!) keepParentAbove(id, frames.get(z.id)!.y);
    }
    // The automatic layout puts each child below its parent, so lifting
    // a child first gives its parent the new limit before we reach it.
    for (const [id, p] of [...order].reverse()) if (ceiling.has(id)) place(id, p, ceiling.get(id));
  }
  // Other branches and newly discovered devices still fill downwards.
  for (const [id, p] of order) if (!ceiling.has(id)) place(id, p);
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
    if (tree.collapsed.has(z.id)) {
      const box = { x: z.x, y: z.y, w: 260, h: 100 };
      frames.set(z.id, box);
      return box;
    }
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

/** The frames of the zones a card isn't in, for each card. Worked out with the cards at their usual size, so what is
 * sized by a frame never changes that frame. A collapsed zone counts as when it is open. */
export function otherFrames(zones: MapZone[] | undefined, cards: Map<string, Box>, wifi?: ReadonlyMap<string, string>): (id: string) => Box[] {
  if (!zones?.length) return () => [];
  const tree = zoneTree(zones, wifi);
  const frames = [...zoneFrames(tree, cards)];
  return (id) => frames.filter(([z]) => !tree.contents.get(z)!.includes(id)).map(([, b]) => b);
}

/** The zone a card stands on, as drawn: the innermost when they are nested. */
export function zoneUnder(card: Box, frames: ReadonlyMap<string, Box>): string | undefined {
  let found: { id: string; area: number } | undefined;
  for (const [id, f] of frames) {
    if (card.x >= f.x + f.w || f.x >= card.x + card.w || card.y >= f.y + f.h || f.y >= card.y + card.h) continue;
    if (!found || f.w * f.h < found.area) found = { id, area: f.w * f.h };
  }
  return found?.id;
}

/** Between a card put in a zone and what is there already. Below a card there is a port label to read. */
const BESIDE = 24, BELOW = 40;

const hits = (a: Box, b: Box, dx = 0, dy = 0) =>
  a.x < b.x + b.w + dx && b.x < a.x + a.w + dx && a.y < b.y + b.h + dy && b.y < a.y + a.h + dy;

/** Where a card goes when its device is assigned to a zone: undefined when it already stands there. */
export function spotInZone(...args: Parameters<typeof bestSpot>): Point | undefined {
  const p = bestSpot(...args);
  return p && { x: p.x, y: p.y };
}

/** That place, and how much the zone's frame and those around it would cover by growing for it. A frame
 * nested in the zone is another place, so a card in one of those moves out of it. `cards` has every card at
 * its full size, also those that aren't shown now. An access point brings the Wi-Fi cards around it. A device
 * that had no card of its own (`shown` false: in a fold, or in its server's card) only keeps an earlier place that
 * is still free. `full` is the box of a card that is small now for want of room, and grows where it has more. */
function bestSpot(zones: MapZone[], to: string, id: string, cards: ReadonlyMap<string, Box>,
  size: { w: number; h: number }, wifi?: ReadonlyMap<string, string>, shown = true, full?: Box): (Point & { over: number }) | undefined {
  const own = (k: string) => k === id || wifi?.get(k) === id;
  const tree = zoneTree(assignZone(zones, id, to), wifi);
  // A Wi-Fi pill can grow with the zoom. Reserve the same space whether measured or hidden.
  const boxes = [...cards].map(([k, b]) => [k, wifi?.has(k) ? { ...b, ...PILL } : b] as const);
  const others = new Map(boxes.filter(([k]) => !own(k)));
  const frames = zoneFrames(tree, others);
  const frame = frames.get(to);
  if (!frame) return;
  const nested = (tree.children.get(to) ?? []).map((z) => frames.get(z.id)!);
  const at = cards.get(id);
  if (at && at.x >= frame.x && at.y >= frame.y && at.x + at.w <= frame.x + frame.w && at.y + at.h <= frame.y + frame.h
    && !nested.some((b) => hits(at, b)) && (shown || ![...others.values()].some((b) => hits(at, b)))) return;

  const above = new Set([to, ...ancestors(zones, to).map((z) => z.id)]);
  const inner = new Set((tree.children.get(to) ?? []).flatMap((z) => tree.contents.get(z.id)!));
  const all = [...[...others].filter(([k]) => !inner.has(k)).map(([, b]) => b),
    ...[...frames].filter(([k]) => !above.has(k)).map(([, b]) => b)];
  const here = all.filter((b) => hits(b, frame)), outside = all.filter((b) => !hits(b, frame));
  const left = frame.x + PAD, top = frame.y + HEADER;
  // The frames around this one grow with it.
  const rings = ancestors(zones, to).map((z) => {
    const f = frames.get(z.id)!, mine = new Set(tree.contents.get(z.id));
    return { f, beyond: [...[...others].filter(([k]) => !mine.has(k)), ...[...frames].filter(([k]) => !above.has(k) && !ancestors(zones, k).some((p) => p.id === z.id))]
      .flatMap(([, b]) => (hits(b, f) ? [] : [b])) };
  });
  const covers = (grown: Box) => {
    let n = outside.filter((o) => hits(grown, o)).length, g = grown;
    for (const { f, beyond } of rings) {
      const x = Math.min(f.x, g.x - PAD), y = Math.min(f.y, g.y - HEADER);
      g = { x, y, w: Math.max(f.x + f.w, g.x + g.w + PAD) - x, h: Math.max(f.y + f.h, g.y + g.h + PAD) - y };
      n += beyond.filter((o) => hits(g, o)).length;
    }
    return n;
  };
  // The best free place right of or below any of these. Growing least comes first, but better further than over something.
  const beside = (boxes: Box[], w: number, h: number) => {
    const xs = new Set([left, ...boxes.map((b) => Math.max(left, b.x + b.w + BESIDE))]);
    const ys = new Set([top, ...boxes.map((b) => Math.max(top, b.y + b.h + BELOW))]);
    const places = [...ys].flatMap((y) => [...xs].map((x) => {
      const grown = { ...frame, w: Math.max(frame.w, x + w + PAD - frame.x), h: Math.max(frame.h, y + h + PAD - frame.y) };
      return { x, y, grown, area: grown.w * grown.h };
    })).sort((a, b) => a.area - b.area || a.y - b.y || a.x - b.x);
    const room = frame.w * frame.h;
    let best: { x: number; y: number; over: number } | undefined;
    let tries = 0;
    for (const { x, y, grown, area } of places) {
      const b = { x, y, w, h };
      // In the frame as it is nothing outside is in the way, however near.
      if ((area > room ? all : here).some((o) => hits(b, o, BESIDE, BELOW))) continue;
      const over = covers(grown);
      if (!best || over < best.over) best = { x, y, over };
      if (!over || ++tries > 500) break;
    }
    return best;
  };
  const spot = (me: Box) => {
    const block = at ? boxes.filter(([k]) => own(k)).map(([k, b]) => (k === id ? me : b)) : [me];
    const x0 = Math.min(...block.map((b) => b.x)), y0 = Math.min(...block.map((b) => b.y));
    const w = Math.max(...block.map((b) => b.x + b.w)) - x0, h = Math.max(...block.map((b) => b.y + b.h)) - y0;
    const near = beside(here, w, h);
    const p = near && !near.over ? near : beside(all, w, h)!; // past everything there is always room
    return { over: p.over, x: Math.round(p.x + (at ? at.x - x0 : 0)), y: Math.round(p.y + (at ? at.y - y0 : 0)) };
  };
  const me = at ?? { x: 0, y: 0, ...size };
  // Best with room for all of it. If that covers something, as it is now may cover less.
  const roomy = full && spot(full);
  const p = roomy && !roomy.over ? roomy : spot(me);
  return roomy && roomy.over <= p.over ? roomy : p;
}

/** Of the devices that come to a zone by their cable (`joined`, already in `zones`), those that need another place: not
 * the ones that stand in its frame as the rest makes it. Those had a card there (`shown`), or their place is still free.
 * The others are taken off `cards`, so that none of them is in the way of the next. */
export function unseat(zones: MapZone[], joined: ReadonlyMap<string, string>, cards: Map<string, Box>, wifi?: ReadonlyMap<string, string>,
  shown: (id: string) => boolean = () => true): Map<string, string> {
  const were = new Map([...joined.keys()].flatMap((id) => (cards.has(id) ? [[id, cards.get(id)!] as const] : [])));
  for (const id of joined.keys()) cards.delete(id);
  const tree = zoneTree(zones, wifi);
  const frames = zoneFrames(tree, new Map(cards));
  const stay = [...were].filter(([id, b]) => {
    const to = joined.get(id)!, f = frames.get(to);
    return f && b.x >= f.x && b.y >= f.y && b.x + b.w <= f.x + f.w && b.y + b.h <= f.y + f.h
      && !(tree.children.get(to) ?? []).some((z) => hits(b, frames.get(z.id)!)) && (shown(id) || ![...cards.values()].some((c) => hits(c, b)));
  });
  for (const [id, b] of stay) cards.set(id, b);
  return new Map([...joined].filter(([id]) => !cards.has(id)));
}

/** A free place in their zone for each of those, one after another. Null for one that has none without a frame growing over
 * something else: nobody asked for that, so it stays out. */
export function seat(zones: MapZone[], waiting: ReadonlyMap<string, string>, cards: Map<string, Box>, size: (id: string) => { w: number; h: number },
  wifi?: ReadonlyMap<string, string>): Map<string, Point | null> {
  const out = new Map<string, Point | null>();
  const tooBig = new Set<string>(); // for the zones as they are now
  for (const [id, to] of waiting) {
    const { w, h } = size(id), key = `${to} ${w} ${h}`;
    const p = tooBig.has(key) ? undefined : bestSpot(zones, to, id, cards, { w, h }, wifi);
    if (!p || p.over) {
      tooBig.add(key);
      out.set(id, null);
      continue;
    }
    tooBig.clear();
    out.set(id, { x: p.x, y: p.y });
    cards.set(id, { x: p.x, y: p.y, w, h });
  }
  return out;
}

/** Works out who gets which place, and again without those that have none until everyone else has theirs: one that stays
 * where it is can be in the way. `out` are the ones that stay. */
export function fitting<T extends { places: ReadonlyMap<string, Point | null> }>(plan: (out: ReadonlySet<string>) => T,
  stay: Iterable<string> = []): Omit<T, "places"> & { places: ReadonlyMap<string, Point>; out: ReadonlySet<string> } {
  const out = new Set(stay);
  for (;;) {
    const made = plan(out);
    const none = [...made.places].flatMap(([id, p]) => (p ? [] : [id]));
    if (!none.length) return { ...made, places: made.places as ReadonlyMap<string, Point>, out };
    for (const id of none) out.add(id);
  }
}

/** The shortest way for these boxes, moved together, to a place clear of all others: from what is in the way, on
 * past each of its four sides. With `within` only places in that zone's frame count, and there may be none. */
function wayOut(boxes: Box[], taken: Box[], within?: Box): Point | undefined {
  const fits = (d: Point) => !within || boxes.every((b) => b.x + d.x >= within.x + PAD && b.x + d.x + b.w <= within.x + within.w - PAD
    && b.y + d.y >= within.y + HEADER && b.y + d.y + b.h <= within.y + within.h - PAD);
  const open: Point[] = [{ x: 0, y: 0 }];
  const seen = new Set<string>();
  while (open.length) {
    let i = 0;
    for (let k = 1; k < open.length; k++) if (Math.hypot(open[k]!.x, open[k]!.y) < Math.hypot(open[i]!.x, open[i]!.y)) i = k;
    const d = open.splice(i, 1)[0]!;
    let hit: { b: Box; o: Box } | undefined;
    for (const b of boxes) {
      const at = { ...b, x: b.x + d.x, y: b.y + d.y };
      // Past the largest first: from the middle of a frame that is one step.
      for (const o of taken) if (hits(at, o, BESIDE, BELOW) && (!hit || o.w * o.h > hit.o.w * hit.o.h)) hit = { b, o };
    }
    if (!hit) return d;
    const { b, o } = hit;
    for (const to of [
      { x: Math.floor(o.x - BESIDE - b.w - b.x), y: d.y }, { x: Math.ceil(o.x + o.w + BESIDE - b.x), y: d.y },
      { x: d.x, y: Math.floor(o.y - BELOW - b.h - b.y) }, { x: d.x, y: Math.ceil(o.y + o.h + BELOW - b.y) },
    ]) {
      const key = `${to.x},${to.y}`;
      if (seen.has(key) || !fits(to)) continue;
      seen.add(key);
      open.push(to);
    }
  }
}

/** Clears a zone's frame: what stands in it without belonging to it moves to the nearest free place outside.
 * Another zone moves as a whole, an access point takes its Wi-Fi cards along, and what a lock holds stays. */
function clearFrame(zones: MapZone[], id: string, cards: ReadonlyMap<string, Box>, wifi?: ReadonlyMap<string, string>, was?: Box) {
  const by = new Map<string, Point>();
  const tree = zoneTree(zones, wifi);
  const frames = zoneFrames(tree, new Map(cards));
  const frame = frames.get(id);
  if (!frame) return { zones, by };
  const above = new Set(ancestors(zones, id).map((z) => z.id));
  const inside = new Set(tree.contents.get(id)); // what is in the new zone, then in any of the others

  interface Unit { boxes: Box[]; ids: string[]; zone?: string; parent?: string; locked: boolean }
  const units: Unit[] = [];
  for (const z of zones) {
    // The outermost zones that don't hold the new one. The zones in them come along.
    if (z.id === id || above.has(z.id) || (z.parent && !above.has(z.parent))) continue;
    const ids = tree.contents.get(z.id)!;
    for (const k of ids) inside.add(k);
    units.push({ boxes: [frames.get(z.id)!], ids, zone: z.id, parent: z.parent, locked: z.locked });
  }
  const withAP = new Map<string, Box[]>();
  for (const [k, b] of cards) {
    const ap = wifi?.get(k);
    if (ap && cards.has(ap)) withAP.set(ap, [...(withAP.get(ap) ?? []), b]);
  }
  for (const [k, b] of cards) {
    if (inside.has(k) || cards.has(wifi?.get(k) ?? "")) continue;
    const owner = tree.owner.get(k);
    units.push({ boxes: [b, ...(withAP.get(k) ?? [])], ids: [k], parent: owner?.id, locked: !!owner?.locked || !!wifi?.has(k) });
  }

  const inWay = units.filter((u) => !u.locked && u.boxes.some((b) => hits(b, frame) && !(was && hits(b, was))));
  const taken = [frame, ...units.filter((u) => !inWay.includes(u)).flatMap((u) => u.boxes)];
  const shifted = new Map<string, Point>();
  // Those near the edge first: they have the shortest way, and leave the places further out to the others.
  const depth = (u: Unit) => { const d = wayOut(u.boxes, [frame])!; return Math.hypot(d.x, d.y); };
  for (const { u } of inWay.map((u) => ({ u, d: depth(u) })).sort((a, b) => a.d - b.d)) {
    // One that belongs to the zone around the new one stays in that if there is room, and clear of it if it doesn't.
    const home = new Set(u.parent ? [u.parent, ...ancestors(zones, u.parent).map((z) => z.id)] : []);
    const blocked = [...taken, ...[...above].filter((z) => !home.has(z)).map((z) => frames.get(z)!)];
    const d = (u.parent && wayOut(u.boxes, blocked, frames.get(u.parent))) || wayOut(u.boxes, blocked)!;
    taken.push(...u.boxes.map((b) => ({ ...b, x: b.x + d.x, y: b.y + d.y })));
    for (const k of u.ids) by.set(k, d);
    if (u.zone) shifted.set(u.zone, d);
  }
  if (!shifted.size) return { zones, by };
  return {
    by,
    zones: zones.map((z) => {
      const d = [z, ...ancestors(zones, z.id)].map((p) => shifted.get(p.id)).find(Boolean);
      return d ? { ...z, x: z.x + d.x, y: z.y + d.y } : z;
    }),
  };
}

/** Adds a zone and clears its frame, or that of an empty zone getting its first devices. A zone around it can grow
 * with it, and is then cleared of what it didn't cover before. `cards` has every card at its full size, also those in
 * collapsed zones. Returns how far each device moves. */
export function insertZone(zones: MapZone[], made: MapZone, cards: ReadonlyMap<string, Box>, wifi?: ReadonlyMap<string, string>) {
  const before = zoneFrames(zoneTree(zones, wifi), new Map(cards));
  const by = new Map<string, Point>();
  let next = editZone(zones, made), at = cards;
  for (const id of [made.id, ...ancestors(next, made.id).map((z) => z.id)]) {
    const step = clearFrame(next, id, at, wifi, id === made.id ? undefined : before.get(id));
    if (!step.by.size) continue;
    next = step.zones;
    at = new Map([...at].map(([k, b]) => {
      const d = step.by.get(k) ?? step.by.get(wifi?.get(k) ?? "");
      return [k, d ? { ...b, x: b.x + d.x, y: b.y + d.y } : b];
    }));
    for (const [k, d] of step.by) by.set(k, { x: d.x + (by.get(k)?.x ?? 0), y: d.y + (by.get(k)?.y ?? 0) });
  }
  return { zones: next, by };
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

/** The map draws each bond once. A member reported at either end counts
 * as one cable. If only the aggregate is known, omit the cable total. */
export function zoneConnections(edges: readonly MapEdge[]) {
  const counts = new Map<string, { links: number; cables: number }>();
  for (const e of edges) {
    if (e.type !== "link" || !e.data?.zoneEnds) continue;
    const known = e.data.links.every(({ a, b }) => {
      if (isBond(a)) return !!b.interface && !isBond(b);
      if (isBond(b)) return !!a.interface;
      return true;
    });
    for (const id of [e.source, e.target]) {
      if (!id.startsWith("zone:")) continue;
      const count = counts.get(id) ?? { links: 0, cables: 0 };
      count.cables = known && (!count.links || count.cables) ? count.cables + e.data.links.length : 0;
      count.links++;
      counts.set(id, count);
    }
  }
  return counts;
}

/** Draw external cables at the visible frame without changing their real
 * endpoints. A fold keeps its card, but each link to it can be followed. */
export function zoneEdges(edges: JoinEdge[], hidden: ReadonlyMap<string, string>, names: ReadonlyMap<string, string>,
  square = false, traced?: string): JoinEdge[] {
  if (!hidden.size && !traced) return edges;
  const lanes = new Map<string, LinkEdge[]>();
  const result: JoinEdge[] = [];
  const add = (edge: LinkEdge, source: string, target: string) => {
    const data = edge.data!;
    const link = data.links[0]!;
    const ends: [string, string] = [names.get(link.a.device_id) ?? link.a.device_id, names.get(link.b.device_id) ?? link.b.device_id];
    const ariaLabel = edge.ariaLabel ?? t("Cable between {a} and {b}", { a: ends[0], b: ends[1] });
    const shown: LinkEdge = { ...edge, source, target, ariaLabel, data: { ...data, zoneEnds: ends } };
    result.push(shown);
    const key = JSON.stringify([source, target].sort());
    const group = lanes.get(key) ?? [];
    group.push(shown);
    lanes.set(key, group);
  };
  for (const e of edges) {
    const source = hidden.get(e.source) ?? e.source;
    const target = hidden.get(e.target) ?? e.target;
    const crosses = source !== e.source || target !== e.target;
    if (crosses && source === target) continue;
    if (e.type === "link" && e.data?.fold && (crosses || traced)) {
      const cables = buildEdges(e.data.links);
      if (crosses || cables.some((c) => c.id === traced)) {
        // foldEdge puts the switch first. buildEdges orients by real ID.
        const hub = e.data.links[0]!.a.device_id;
        for (const cable of cables) {
          const flip = cable.source !== hub;
          add(cable, flip ? target : source, flip ? source : target);
        }
        continue;
      }
    }
    if (!crosses) result.push(e);
    else if (e.type === "link") add(e, source, target);
    else result.push({ ...e, source, target });
  }
  for (const group of lanes.values()) {
    // Straight cables offset along their normal, square ones in map coordinates.
    // A square run beside a card aims 30px below its top, leaving 22px above.
    const span = Math.min(square ? 72 : 80, (group.length - 1) * 20);
    const gap = span / Math.max(1, group.length - 1);
    const first = square ? -Math.min(20, span / 2) : -span / 2;
    group.forEach((e, i) => {
      e.data!.offset = (square || e.source < e.target ? 1 : -1) * (first + i * gap);
    });
  }
  return result;
}
