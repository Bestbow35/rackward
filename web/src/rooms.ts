// Rooms (decision 0210): gear outside the racks, and the cables that go there. Pure: no React, no I/O.
import type { DeviceDTO, HomeRoom, Rack, RackCable, RackItem, RackItemInput, TopoNode } from "./api";
import { spot } from "./boxView";
import { t, tn } from "./i18n";
import type { Wire } from "./RackCables";
import { runOf, wiresFrom, type Run } from "./rackView";

/** What holds gear: a rack, or a room. */
export interface Holder {
  key: string;
  name: string;
  rack?: Rack;
  room?: HomeRoom;
  items: RackItem[]; // as they are listed: a rack from the top down
}

const byName = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true, sensitivity: "base" });

/** Rooms under their group, as the page shows them: those with no group first, then the groups by name. */
export function roomGroups(rooms: HomeRoom[]): { group: string; rooms: HomeRoom[] }[] {
  const groups = new Map<string, { group: string; rooms: HomeRoom[] }>();
  for (const r of rooms) {
    const key = (r.group ?? "").toLowerCase(); // "upstairs" and "Upstairs" are one group
    const g = groups.get(key);
    if (g) g.rooms.push(r);
    else groups.set(key, { group: r.group ?? "", rooms: [r] });
  }
  return [...groups.entries()].sort(([a], [b]) => (a && b ? byName(a, b) : a ? 1 : b ? -1 : 0)).map(([, g]) => ({ ...g, rooms: g.rooms.sort((a, b) => byName(a.name, b.name)) }));
}

/** A room's name where its group isn't in sight. The group is added only when another group has that name too. */
export function roomLabel(room: HomeRoom, rooms: HomeRoom[]): string {
  const twin = rooms.some((r) => r.id !== room.id && r.name.toLowerCase() === room.name.toLowerCase());
  return twin && room.group ? `${room.name} (${room.group})` : room.name;
}

/** Every rack, then every room. */
export function holders(racks: Rack[], rooms: HomeRoom[]): Holder[] {
  return [
    ...racks.map((r) => ({ key: `r${r.id}`, name: r.name, rack: r, items: [...r.items].sort((a, b) => b.position - a.position) })),
    ...roomGroups(rooms).flatMap((g) => g.rooms.map((r) => ({ key: `m${r.id}`, name: roomLabel(r, rooms), room: r, items: r.items }))),
  ];
}

export const allGear = (racks: Rack[], rooms: HomeRoom[]): RackItem[] => [...racks, ...rooms].flatMap((h) => h.items);

/** Where in its rack or room something is: "U4", "TV stand", or "" when a room's note says nothing. */
export const placeIn = (h: Holder, it: RackItem): string => (h.rack ? spot(h.rack, it.position, it.height, it) : (it.spot ?? ""));

/** "rack-01 · U4–U5", "Living room · TV stand". */
export const placeOf = (h: Holder, it: RackItem): string => [h.name, placeIn(h, it)].filter(Boolean).join(" · ");

/** Where each piece of gear is. */
export const holderOf = (all: Holder[]): Map<number, Holder> => new Map(all.flatMap((h) => h.items.map((it) => [it.id, h] as const)));

const inside = (room: HomeRoom) => new Set(room.items.map((it) => it.id));
const endsIn = (w: Wire, room: HomeRoom, here: Set<number>) => w.room === room.id || here.has(w.a.item) || (!!w.b && here.has(w.b.item));

/** The wires of every run that reaches a room, followed through patch panels. */
export function wiresOfRoom(wires: Wire[], room: HomeRoom, panels: Set<number>): Set<string> {
  const here = inside(room);
  return wiresFrom(wires, (w) => endsIn(w, room, here), panels);
}

/** The runs that reach a room, each once. They are told toward the room. */
export function runsOfRoom(wires: Wire[], room: HomeRoom, panels: Set<number>): Run[] {
  const here = inside(room);
  const told = new Set<string>();
  const out: Run[] = [];
  for (const w of wires) {
    if (told.has(w.key) || !endsIn(w, room, here)) continue;
    const run = runOf(wires, w, panels);
    for (const l of run.legs) told.add(l.key);
    const first = run.stops[0]!;
    const last = run.stops[run.stops.length - 1]!;
    const at = (s: Run["stops"][number]) => s.room === room.id || (s.item !== undefined && here.has(s.item));
    out.push(at(first) && !at(last) ? { stops: run.stops.map((s) => ({ ...s, in: s.out, out: s.in })).reverse(), legs: [...run.legs].reverse() } : run);
  }
  return out;
}

/** The rooms that wires end in, to mark them while something is picked. */
export function roomsOfWires(wires: Wire[], where: Map<number, Holder>): Set<number> {
  const out = new Set<number>();
  for (const w of wires) {
    if (w.room) out.add(w.room);
    for (const e of [w.a, w.b]) {
      const room = e && where.get(e.item)?.room;
      if (room) out.add(room.id);
    }
  }
  return out;
}

/** The one room with this name, for a cable whose end was typed as text. Two rooms with that name: nobody can tell. */
export function roomNamed(rooms: HomeRoom[], text: string): HomeRoom | undefined {
  const name = text.trim().toLowerCase();
  const same = name ? rooms.filter((r) => r.name.toLowerCase() === name) : [];
  return same.length === 1 ? same[0] : undefined;
}

/** Cables that only say a room's name, and could end at the room itself. One at a wall jack already goes somewhere. */
export const textCables = (room: HomeRoom, rooms: HomeRoom[], cables: RackCable[]): RackCable[] =>
  cables.filter((c) => !c.b_item && !c.b_room && !c.jack_id && roomNamed(rooms, c.exit ?? "")?.id === room.id);

/** "a, b and c". */
function listed(parts: string[]): string {
  const xs = parts.filter(Boolean);
  return xs.length < 2 ? (xs[0] ?? "") : t("{a} and {b}", { a: xs.slice(0, -1).join(", "), b: xs[xs.length - 1]! });
}

/** The question before a room is removed: what goes, and what stays. */
export function removeRoomQuestion(room: HomeRoom, racks: Rack[], cables: RackCable[]): string {
  const here = inside(room);
  const linked = room.items.filter((it) => it.device_id).length;
  const typed = room.items.length - linked;
  const ends = cables.map((c) => [here.has(c.a_item), !!c.b_item && here.has(c.b_item), c.b_room === room.id] as const);
  const within = ends.filter(([a, b, r]) => a && (b || r)).length;
  // A cable from gear in the room that leaves to somewhere typed has no other end to keep it.
  const gone = within + cables.filter((c) => here.has(c.a_item) && !c.b_item && c.b_room !== room.id).length;
  const kept = ends.filter(([a, b, r]) => a !== (b || r)).length - (gone - within);
  const standing = racks.filter((r) => r.room_id === room.id);
  const lost = listed([
    typed ? tn(typed, "{n} item that isn't linked to a device", "{n} items that aren't linked to a device") : "",
    gone ? tn(gone, "{n} cable", "{n} cables") : "",
  ]);
  return [
    t("Remove {name}?", { name: room.name }),
    linked ? tn(linked, "{n} linked device goes back to the list.", "{n} linked devices go back to the list.") : "",
    lost ? tn(typed + gone, "{what} is deleted.", "{what} are deleted.", { what: lost }) : "",
    typed ? tn(typed, "Move it first to keep it.", "Move them first to keep them.") : "",
    kept ? tn(kept, "{n} cable from elsewhere stays, and then goes to “{name}” as text.", "{n} cables from elsewhere stay, and then go to “{name}” as text.", { name: room.name }) : "",
    standing.length ? tn(standing.length, "{racks} stays, in no room.", "{racks} stay, in no room.", { racks: listed(standing.map((r) => r.name)) }) : "",
    t("You can undo it."),
  ]
    .filter(Boolean)
    .join(" ");
}

/** What a search finds in the rooms: gear as its id, and a room whose own name matches as its id below zero. */
export function findInRooms(q: string, rooms: HomeRoom[], textOf: (it: RackItem) => string): number[] {
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return [];
  const has = (text: string) => words.every((w) => text.toLowerCase().includes(w));
  return roomGroups(rooms).flatMap((g) =>
    g.rooms.flatMap((r) => {
      const own = `${r.name} ${r.group ?? ""}`;
      return [...(has(own) ? [-r.id] : []), ...r.items.filter((it) => has(`${textOf(it)} ${it.spot ?? ""} ${own}`)).map((it) => it.id)];
    }),
  );
}

/** Devices the map leaves out, as it would have them. Guests stay out: they aren't placed anywhere. */
export function offMap(devices: DeviceDTO[], nodes: TopoNode[]): TopoNode[] {
  const there = new Set(nodes.map((n) => n.id));
  return devices.filter((d) => !there.has(d.id) && !d.parent_id && !d.guest_kind).map((d) => ({ ...d, position: null, ports: 0 }));
}

/** Gear as it goes into a room: nothing of a rack's place is kept. Its height stays, for when it goes back in a rack. */
export const intoRoom = <T extends Omit<RackItemInput, "rack_id" | "position">>(it: T, room: number, where = ""): T & RackItemInput => ({
  ...it, rack_id: 0, room_id: room, spot: where, position: 0, shelf_id: 0, slot: 0, side: "front", mount: "", across: "", cols: 0, edge: "",
});
