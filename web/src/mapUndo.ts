// Undo for the map's layout (decision 0112): what the layout was before each
// change, and what to save to get back to it. Kept while the page is open, also
// when another page is looked at in between.

import type { MapCard, Point, WiFiGroup } from "./api";

/** Where everything stood: null is a Wi-Fi device without a place of its own (it follows its access point). */
export interface Snapshot {
  at: Map<string, Point | null>;
  groups: WiFiGroup[];
  cards?: Map<string, MapCard>; // those that don't look as usual
}

export interface Step {
  label: string; // "Tidy up", "Moved nas-01"
  before: Snapshot;
  key?: string; // changes with the same key, one after another, are undone in one go
}

const MOST = 30;

export const history: Step[] = [];

export function remember(steps: Step[], step: Step) {
  if (step.key && steps[steps.length - 1]?.key === step.key) return;
  steps.push(step);
  if (steps.length > MOST) steps.shift();
}

export interface Changes {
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

const sameCard = (a: MapCard = {}, b: MapCard = {}) =>
  a.w === b.w && a.h === b.h && [...(a.look ?? [])].sort().join() === [...(b.look ?? [])].sort().join();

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
  return { save, clear, setGroups, dropGroups, out, cards };
}
