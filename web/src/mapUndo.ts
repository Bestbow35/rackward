// Undo for the map's layout (decision 0112): what the layout was before each
// change, and what to save to get back to it. Kept while the page is open, also
// when another page is looked at in between.

import type { MapCard, MapZone, Point, Topology, WiFiGroup } from "./api";

/** Where everything stood: null means the card had no position of its own to restore. */
export interface Snapshot {
  zones?: MapZone[];
  none?: string[]; // set to "No zone" by hand
  at: Map<string, Point | null>;
  groups: WiFiGroup[];
  cards?: Map<string, MapCard>; // those that don't look as usual
}

export interface Step {
  label: string; // "Tidy up", "Moved nas-01"
  before: Snapshot;
  zoneEdit?: { after: MapZone[]; none?: string[]; moved: string[] };
  key?: string; // changes with the same key, one after another, are undone in one go
}

const MOST = 30;

export const history: Step[] = [];

export function remember(steps: Step[], step: Step) {
  if (step.key && steps[steps.length - 1]?.key === step.key) return;
  steps.push(step);
  if (steps.length > MOST) steps.shift();
}

/** Takes one step out. The others stay. */
export function forget(steps: Step[], step: Step) {
  const at = steps.indexOf(step);
  if (at >= 0) steps.splice(at, 1);
}

/** Takes back what was remembered of a change that was refused. What came after it was remembered with the places it gave
 * the cards (`moved`): undoing that mustn't put them there. */
export function neverMade(steps: Step[], step: Step, moved: Map<string, Point>) {
  for (const { before } of steps.slice(steps.indexOf(step) + 1)) for (const [id, p] of moved) {
    const at = before.at.get(id);
    if (at && samePoint(at, p)) before.at.set(id, step.before.at.get(id) ?? null);
  }
  forget(steps, step);
}

/** The map after a change of the layout was refused: `was` before it, `made` with it, `now` with what came after. Only what
 * the change did itself goes back. The zones go back to `saved`, those the server is known to have: `was` can have some
 * of another change that was refused too. */
export function refuse(now: Topology, made: Topology, was: Topology, saved: Pick<Topology, "zones" | "no_zone">): Topology {
  const before = new Map(was.nodes.map((n) => [n.id, n]));
  const mine = new Map(made.nodes.map((n) => [n.id, n]));
  const nodes = now.nodes.map((n) => {
    const b = before.get(n.id);
    return b && b !== n && mine.get(n.id) === n ? b : n;
  });
  const absent = { ...now.zone_positions };
  for (const [id, p] of Object.entries(was.zone_positions ?? {})) if (absent[id] === made.zone_positions?.[id]) absent[id] = p;
  return { ...now, nodes, zone_positions: absent, ...(now.zones === made.zones ? { zones: saved.zones, no_zone: saved.no_zone, no_room: was.no_room } : {}) };
}

export interface Changes {
  zones?: MapZone[];
  none?: string[]; // with the zones
  save: Map<string, Point>;
  clear: string[]; // devices that lose their own place
  setGroups: WiFiGroup[];
  dropGroups: string[]; // by access point
  out: { ap: string; id: string; out: boolean }[]; // taken out of, or back in, a Wi-Fi group
  cards: ({ device_id: string } & MapCard)[];
}

const samePoint = (a: Point, b: Point) => Math.round(a.x) === Math.round(b.x) && Math.round(a.y) === Math.round(b.y);
const sameGrid = (a: WiFiGroup, b: WiFiGroup) =>
  a.by === b.by && a.count === b.count && a.gap_x === b.gap_x && a.gap_y === b.gap_y && a.dx === b.dx && a.dy === b.dy;

const sameIDs = (a: readonly string[] = [], b: readonly string[] = []) => a.length === b.length && a.every((id) => b.includes(id));

const sameCard = (a: MapCard = {}, b: MapCard = {}) =>
  a.w === b.w && a.h === b.h && [...(a.look ?? [])].sort().join() === [...(b.look ?? [])].sort().join();

// SQL orders members by ID whereas the picker keeps checkbox order.
function sameZones(a: MapZone[] = [], b: MapZone[] = []) {
  return a === b || (a.length === b.length && a.every((z, i) => {
    const other = b[i]!;
    const members = new Set(other.members);
    return z.id === other.id && z.parent === other.parent && z.name === other.name && z.color === other.color &&
      z.locked === other.locked && !!z.follow === !!other.follow && samePoint(z, other) && z.w === other.w && z.h === other.h &&
      members.size === z.members.length && z.members.every((id) => members.has(id));
  }));
}

/** Zone edits only restore cards carried by that edit. If another edit has
 * arrived in a refresh, never replace it with an older tree. */
export function undoStep(step: Step, now: Snapshot): Changes | null {
  const { before, zoneEdit } = step;
  if (!zoneEdit) return back({ ...before, zones: now.zones, none: now.none }, now);
  if (!sameZones(zoneEdit.after, now.zones) || !sameIDs(zoneEdit.none, now.none)) return null;
  const moved = new Set(zoneEdit.moved);
  const at = new Map([...before.at].filter(([id]) => moved.has(id)));
  return back({ ...now, at, zones: before.zones, none: before.none }, now);
}

/** What to save to go from `now` back to `before`. Devices that joined the map since stay where they are. */
export function back(before: Snapshot, now: Snapshot): Changes {
  const save = new Map<string, Point>();
  const clear: string[] = [];
  for (const [id, was] of before.at) {
    const is = now.at.get(id);
    if (was && !(is && samePoint(was, is))) save.set(id, was);
    if (!was && is) clear.push(id);
  }
  const here = new Map(now.groups.map((g) => [g.ap_id, g]));
  const setGroups = before.groups.filter((g) => {
    const is = here.get(g.ap_id);
    return !is || !sameGrid(g, is);
  });
  const dropGroups = now.groups.filter((g) => !before.groups.some((x) => x.ap_id === g.ap_id)).map((g) => g.ap_id);
  const out: Changes["out"] = [];
  for (const g of before.groups) {
    const is = here.get(g.ap_id)?.out ?? [];
    for (const id of g.out) if (!is.includes(id)) out.push({ ap: g.ap_id, id, out: true });
    for (const id of is) if (!g.out.includes(id)) out.push({ ap: g.ap_id, id, out: false });
  }
  const cards: Changes["cards"] = [];
  for (const id of new Set([...(before.cards?.keys() ?? []), ...(now.cards?.keys() ?? [])])) {
    const [was, is] = [before.cards?.get(id), now.cards?.get(id)];
    if (!sameCard(was, is)) cards.push({ device_id: id, ...was });
  }
  const same = sameZones(before.zones, now.zones) && sameIDs(before.none, now.none);
  return { save, clear, setGroups, dropGroups, out, cards, ...(same ? {} : { zones: before.zones ?? [], none: before.none ?? [] }) };
}
