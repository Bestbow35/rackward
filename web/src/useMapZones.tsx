import { useMemo, useRef, useState } from "react";
import { useReactFlow, type Viewport } from "@xyflow/react";
import type { MapZone, Point, Topology } from "./api";
import type { DeviceNode } from "./DeviceNodeView";
import type { InTurn } from "./turns";
import type { MapEdge } from "./edges";
import { Icon } from "./Icons";
import { t, tn } from "./i18n";
import { NODE_H, NODE_W, PILL, PILL_W } from "./layout";
import { CablePorts } from "./LinkEdgeView";
import { ancestors, around, assignZone, byCable, editZone, fitting, insertZone, moveZone, plugged, removeZone, seat, seated, spotInZone, unseat, withPlugged, zoneConnections, zoneFrames, zoneFromEditor, zoneNodeID, zonePath, zoneTree, zoneWithLock, type ZoneMotion } from "./mapZones";
import { useCanEdit } from "./role";
import type { Box } from "./snap";
import { ZoneEditor } from "./ZoneEditor";
import type { DeviceZone } from "./ZoneField";
import type { ZoneActions, ZoneNode } from "./ZoneNodeView";

const EMPTY: MapZone[] = [];

/** These zones with the frames of those. */
const framed = (zones: MapZone[], as: MapZone[]) => zones.map((z) => {
  const f = as.find((p) => p.id === z.id);
  return f ? { ...z, x: f.x, y: f.y, w: f.w, h: f.h } : z;
});

/** What was done, with who came along with a switch, and who couldn't. */
const withClients = (done: string, came: number, stay: number) => (came + stay === 0 ? done : [`${done}.`,
  came > 0 && tn(came, "{n} device followed its switch.", "{n} devices followed their switch."),
  stay > 0 && tn(stay, "{n} device stays where it is, because there's no room for it in the zone without covering another card.",
    "{n} devices stay where they are, because there's no room for them in the zone without covering another card."),
].filter(Boolean).join(" "));

interface Inspection {
  edge: string;
  ends: string[];
  viewport: Viewport;
}

/** Wi-Fi devices the map doesn't show now: their access point and where they will be when it does. */
export type HiddenWiFi = ReadonlyMap<string, { ap: string; box: Box }>;

interface Options {
  topo: Topology | null;
  cards: DeviceNode[];
  collapsed: ReadonlySet<string>;
  onFold: (next: Set<string>) => void;
  stand: (id: string) => string;
  selected: string | null;
  problem?: string[];
  issues: ReadonlySet<string>;
  clearSelection: () => void;
  boxOf: (n: DeviceNode) => Box;
  fullBoxOf: (n: DeviceNode) => Box; // with all the room it wants, for a real front that is small now
  hiddenWiFi: () => Promise<HiddenWiFi>;
  onUnread: (e: unknown, what: string) => void; // those couldn't be read, so this wasn't done
  onOutdated: () => void; // what was changed in the editor doesn't fit the zones any more
  inTurn: InTurn;
  /** Whether it was saved. If not, the map is back to what the server has. `who` says which devices are in no zone by hand, and which for want of room, when that changed. */
  commit: (zones: MapZone[], moved: Map<string, Point>, label: string, followers?: Map<string, Point>, who?: Pick<Topology, "no_zone" | "no_room">) => Promise<boolean>;
  onCleared: (what: string) => void; // cards made way for a new zone, or came along with their switch
}

/** Frames are a projection of the device layout. Only a completed edit reaches the store. */
export function useMapZones({ topo, cards, collapsed, onFold, stand, selected, problem, issues, clearSelection, boxOf, fullBoxOf, hiddenWiFi, onUnread, onOutdated, inTurn, commit, onCleared }: Options) {
  const flow = useReactFlow();
  const edits = useCanEdit();
  const own = topo?.zones ?? EMPTY; // as they are saved, with the devices put in them by hand
  const cable = useMemo(() => (topo ? byCable(topo, own) : new Map<string, string>()), [topo, own]);
  const coming = useMemo(() => (topo ? plugged(topo, own, topo.no_zone) : new Map<string, string>()), [topo, own]);
  const follows = useMemo(() => (topo ? seated(topo) : new Map<string, string>()), [topo]); // those of them that the zone has room for
  const zones = useMemo(() => withPlugged(own, follows), [own, follows]); // with everyone in them
  // `opened` as it was, when `zone` is what was filled in. `out` are devices that followed their switch and were unchecked.
  const [draft, setDraft] = useState<{ zone: MapZone; creating?: boolean; opened?: MapZone; out?: string[] } | null>(null);
  const [failed, setFailed] = useState<{ id: string; why: string } | null>(null); // the zone that couldn't be saved
  const [motion, setMotion] = useState<ZoneMotion | null>(null);
  const [inspection, inspect] = useState<Inspection | null>(null);
  const noRoom = Object.keys(topo?.no_room ?? {}); // these get a place only when it's known what is free
  const wifi = useMemo(() => {
    const clients = new Set(topo?.nodes.filter((n) => n.wifi_only).map((n) => n.id));
    return new Map(topo?.wireless.filter((w) => clients.has(w.device_id)).map((w) => [w.device_id, w.ap_id]));
  }, [topo]);
  const positions = useMemo(() => {
    const out = new Map(Object.entries(topo?.zone_positions ?? {}));
    for (const n of cards) if (!n.data.device.wifi_only) out.set(n.id, n.position);
    return out;
  }, [cards, topo]);
  // Clients inherit the AP's movement. Their group offsets stay intact, and
  // the store translates existing pins, even with Wi-Fi turned off on the map.
  const project = (m: ZoneMotion) => {
    const next = moveZone(zones, m, positions);
    const followers = new Map<string, Point>();
    for (const { id, position } of cards) {
      const ap = wifi.get(id);
      if (ap && next.moved.has(ap)) followers.set(id, { x: position.x + m.dx, y: position.y + m.dy });
    }
    return { ...next, followers };
  };
  const preview = motion && project(motion);
  const visible = preview?.zones ?? zones;
  // Reveal only the branches needed for a trace, a search hit or a problem.
  // The reader's own folds stay unchanged throughout this detour.
  const tree = useMemo(() => {
    const base = zoneTree(visible, wifi, collapsed);
    if (!collapsed.size) return base;
    const open = base.reveal([...(inspection?.ends ?? []), ...(problem ?? []), ...(selected ? [selected] : [])]);
    if (!open.size) return base;
    return zoneTree(visible, wifi, new Set([...collapsed].filter((id) => !open.has(id))));
  }, [visible, wifi, collapsed, inspection, selected, problem]);
  const shown = useMemo(() => {
    if (!zones.length) return cards;
    const targets = inspection?.ends.map(stand);
    return cards.map((n) => {
      const hidden = tree.hidden.has(n.id) || (!!n.hidden && !targets?.includes(n.id));
      const position = preview?.moved.get(n.id) ?? preview?.followers.get(n.id) ?? n.position;
      const draggable = tree.owner.get(n.id)?.locked ? false : n.draggable;
      return hidden === !!n.hidden && draggable === n.draggable && position === n.position ? n : { ...n, hidden, position, draggable };
    });
  }, [cards, zones, preview, tree, inspection, stand]);
  const boxes = useMemo(() => {
    const out = new Map<string, Box>();
    if (zones.length || draft) for (const n of shown) {
      if (!n.hidden) out.set(n.id, boxOf(n));
    }
    return out;
  }, [shown, zones, draft, boxOf]);
  const bounds = useMemo(() => zoneFrames(tree, boxes), [tree, boxes]);

  const save = async (next: MapZone[], label: string, moved = new Map<string, Point>(), followers?: Map<string, Point>, who?: Pick<Topology, "no_zone" | "no_room">) => {
    inspect(null);
    clearSelection();
    return edits && commit(next, moved, label, followers, who);
  };
  // Clients that followed their switch into a zone and are off the map now go where its frame goes, as its members do.
  const takeAway = (next: MapZone[], moved: Map<string, Point>) => {
    for (const [id, p] of Object.entries(topo?.zone_positions ?? {})) {
      const from = own.find((z) => z.id === p.anchor), to = next.find((z) => z.id === p.anchor);
      if (from && to && (from.x !== to.x || from.y !== to.y)) moved.set(id, { x: p.x + to.x - from.x, y: p.y + to.y - from.y });
    }
  };
  /** Who follows their switch (decision 0205) after an edit: those that did already, and those that join a zone with it,
   * but for the ones that stay `out`. One there was no room for before joins if there is now. */
  const after = (next: MapZone[], none: string[] | undefined, out?: ReadonlySet<string>) => {
    const all = new Map([...plugged(topo!, next, none)].filter(([id]) => !out?.has(id)));
    const kept = new Map([...all].filter(([id, z]) => follows.get(id) === z));
    return { all, kept, joined: new Map([...all].filter(([id]) => !kept.has(id))) };
  };
  /** Those that stay out, with the zone. And how many of them weren't out of it before. */
  const outside = (next: MapZone[], none: string[], out: ReadonlySet<string>) => {
    const to = new Map([...plugged(topo!, next, none)].filter(([id]) => out.has(id)));
    return { no_room: Object.fromEntries(to), more: [...to].filter(([id, z]) => topo?.no_room?.[id] !== z).length };
  };
  const cardSize = (id: string) => {
    const c = cards.find((c) => c.id === id);
    return c ? now(c) : { w: NODE_W, h: PILL.h }; // a client that leaves its fold
  };
  // Of those that join, the ones that need another place. They leave theirs first, and so does the card of a fold that goes as a whole.
  const leave = (next: MapZone[], joined: Map<string, string>, at: Map<string, Box>, aps: Map<string, string>) => {
    for (const c of cards) if (c.data.fold?.ids.every((id) => joined.has(id))) at.delete(c.id);
    for (const n of topo!.nodes) if (joined.has(n.id) && !at.has(n.id) && n.position) at.set(n.id, { ...cardSize(n.id), ...n.position });
    return unseat(next, joined, at, aps, (id) => stand(id) === id);
  };
  const create = (ids: string[]) => {
    const map = document.querySelector(".map .react-flow")?.getBoundingClientRect();
    if (!map || !edits) return;
    const p = flow.screenToFlowPosition({ x: map.x + map.width / 2, y: map.y + map.height / 2 });
    // getRandomValues is available even on a LAN without HTTPS.
    const id = Array.from(crypto.getRandomValues(new Uint32Array(4)), (n) => n.toString(16).padStart(8, "0")).join("");
    setDraft({ creating: true, zone: { id, name: "", members: ids, color: "blue", x: Math.round(p.x - 180),
      y: Math.round(p.y - 100), w: 360, h: 200, locked: false } });
  };
  // What was measured before a card was hidden can be out of date: lists or real fronts turned on since, more room for one.
  const now = (c: DeviceNode) => boxOf(c.hidden || tree.hidden.has(c.id) ? { ...c, measured: undefined } : c);
  // Every card counts for what is free, also what this browser hides now: the View menu's choices, collapsed zones,
  // Wi-Fi devices. Not those drawn in another card, such as a controller in its server's.
  const everyCard = (unseen: HiddenWiFi | null) => {
    const at = new Map(cards.filter((c) => stand(c.id) === c.id).map((c) => [c.id, now(c)]));
    const aps = new Map(wifi);
    for (const [k, { ap, box }] of unseen ?? []) if (!at.has(k)) (at.set(k, box), aps.set(k, ap));
    return { at, aps };
  };
  /** Where everything goes with this zone as it was filled in. */
  const arrange = (z: MapZone, old: MapZone | undefined, byHand: MapZone[], { all, kept, joined }: ReturnType<typeof after>, { at, aps }: ReturnType<typeof everyCard>) => {
    const waiting = leave(withPlugged(byHand, all), joined, at, aps);
    const here = new Map([...all].filter(([id]) => kept.has(id) || !waiting.has(id)));
    const base = withPlugged(own, here);
    const made = withPlugged([z], here)[0]!;
    const pins = new Map<string, Point>();
    const isIn = made.members.filter((id) => at.has(id));
    // For a client's place in a zone with a new frame only what is in it counts: the rest makes way for it below.
    const there = old?.members.length ? base : base.filter((q) => ancestors(base, q.id).some((p) => p.id === made.id));
    const inside = new Set(old && tree.contents.get(z.id));
    const counts = (k: string) => !!old?.members.length || inside.has(k) || isIn.includes(k) || isIn.includes(aps.get(k) ?? "");
    for (const id of z.members) {
      if (old?.members.includes(id)) continue;
      const n = topo?.nodes.find((n) => n.id === id);
      if (!n || n.wifi_only) continue;
      let p = positions.get(id) ?? n.position;
      // A client that leaves its fold gets a card of its own, in a free place in the zone.
      if (stand(id).startsWith("fold:")) {
        const size = { w: NODE_W, h: NODE_H };
        if (n.position) at.set(id, { ...n.position, ...size });
        p = spotInZone(editZone(there, { ...made, members: isIn, parent: old?.members.length ? z.parent : undefined }), z.id, id,
          new Map([...at].filter(([k]) => k === id || counts(k))), size, aps, false) ?? n.position;
        if (p) at.set(id, { ...p, ...size });
        isIn.push(id);
      }
      // Pin the current automatic position in the same edit.
      pins.set(id, p ?? { x: z.x + 18, y: z.y + 68 });
    }
    // `moved` made way.
    const seating = (zoned: MapZone[], moved = new Map<string, Point>(), followers?: Map<string, Point>) => {
      const next = framed(byHand, zoned);
      return { next, pins, moved, followers, joined, places: seat(withPlugged(next, all), waiting, at, cardSize, aps) };
    };
    if (old && (old.members.length || !made.members.length)) return seating(editZone(base, made));

    // Its frame is new, so whatever stands there without belonging to it makes way, in the same edit.
    // A card of folded clients gets wider when one of them leaves it: "10 clients", "9 more clients".
    for (const c of cards) if (c.data.fold && at.has(c.id)) at.set(c.id, { ...at.get(c.id)!, w: Math.max(PILL_W, boxOf(c).w) });
    let { zones: next, by } = insertZone(base, made, at, aps);
    // A real front grows when it moves, or what was below it does. That can push out more, and free the next front.
    const grown = new Set<string>();
    for (;;) {
      const grows = cards.filter((c) => {
        const me = at.get(c.id), full = fullBoxOf(c);
        return me && full.h > me.h && !grown.has(c.id) && (by.has(c.id) || [...by.keys()].some((k) => {
          const b = at.get(k); // none for a device of a zone that isn't on the map now
          return b && b.y > me.y && b.y < me.y + full.h + 44 && b.x < full.x + full.w && full.x < b.x + b.w;
        }));
      });
      if (!grows.length) break;
      for (const c of grows) (grown.add(c.id), at.set(c.id, fullBoxOf(c)));
      ({ zones: next, by } = insertZone(base, made, at, aps));
    }
    const followers = new Map<string, Point>();
    const to = (p: Point, d: Point) => ({ x: p.x + d.x, y: p.y + d.y });
    for (const [id, d] of by) {
      // A card of folded clients is saved as one of them: not one that has just joined the zone.
      const fold = cards.find((c) => c.id === id)?.data.fold;
      const rest = fold?.ids.filter((k) => !z.members.includes(k) && !joined.has(k)).map((k) => topo!.nodes.find((n) => n.id === k)!);
      const key = rest ? (rest.find((n) => n.position) ?? rest[0])?.id : id;
      const p = positions.get(id);
      if (!key || !p || wifi.has(id)) continue;
      pins.set(key, to(p, d));
      if (key !== id) followers.set(id, to(p, d));
    }
    for (const c of cards) {
      const d = by.get(wifi.get(c.id) ?? "");
      if (d) followers.set(c.id, to(c.position, d));
    }
    takeAway(next.filter((p) => p.id !== z.id), pins);
    // Those that come along with their switch find everything where it went.
    for (const [k, b] of at) {
      const d = by.get(k) ?? by.get(aps.get(k) ?? "");
      if (d) at.set(k, { ...b, ...to(b, d) });
    }
    return seating(next, by, followers);
  };
  /** Undefined when the zones have changed in a way that what was filled in doesn't fit any more. */
  const put = async (submitted: MapZone, unseen: HiddenWiFi | null, opened?: MapZone, out: string[] = []): Promise<boolean | undefined> => {
    let z = zoneFromEditor(own, submitted, opened);
    if (!z) return void onOutdated();
    const old = zones.find((p) => p.id === submitted.id);
    // Initial placement encloses the assigned cards wherever they already are.
    if (!old?.members.length) {
      const { at } = everyCard(unseen);
      z = { ...z, ...around(z.members.flatMap((id) => at.get(id) ?? []), z) };
    }
    const made = z;
    const byHand = editZone(own, made);
    // One that is unchecked is in no zone by hand, so its switch doesn't bring it back.
    const unchecked = [...(opened?.members ?? []).filter((id) => !submitted.members.includes(id)), ...out];
    const assigned = new Set(byHand.flatMap((p) => p.members));
    const none = [...new Set([...(topo?.no_zone ?? []), ...unchecked])].filter((id) => !assigned.has(id));
    const { next, pins, followers, moved, joined, places, out: stay } = fitting((out) => arrange(made, old, byHand, after(byHand, none, out), everyCard(unseen)), unseen ? [] : noRoom);
    for (const [id, p] of places) pins.set(id, p);
    const label = old ? t("Edited {name}", { name: z.name }) : t("Created {name}", { name: z.name });
    const { no_room, more } = outside(byHand, none, stay);
    if (!(await save(next, label, pins, followers, { no_zone: none, no_room }))) return false;
    const n = cards.filter((c) => !c.hidden && (moved.has(c.id) || followers?.has(c.id))).length;
    const told = !n ? label : old
      ? tn(n, "Moved {n} card out of the way of {zone}", "Moved {n} cards out of the way of {zone}", { zone: z.name })
      : tn(n, "Created {zone} and moved {n} card out of its way", "Created {zone} and moved {n} cards out of its way", { zone: z.name });
    if (n || joined.size || more) onCleared(withClients(told, joined.size, more));
    return true;
  };
  const drop = async (id?: string) => {
    const current = own.find((z) => z.id === id);
    if (!current || current.locked) return false;
    let next = removeZone(own, current);
    // Its devices move up a level, also those that followed their switch into it, unless they now follow it into a zone around it.
    const { all } = after(next, topo?.no_zone);
    const up = [...follows].filter(([k, z]) => z === current.id && !all.has(k)).map(([k]) => k);
    if (up.length) next = next.map((z) => (z.id === current.parent ? { ...z, members: [...z.members, ...up] } : z));
    return save(next, t("Removed {name}", { name: current.name }));
  };
  const lock = async (id: string, locked: boolean) => {
    const next = zoneWithLock(own, id, locked);
    return !!next && save(own.map((z) => z.id === id ? next : z), t("Changed {name}", { name: next.name }));
  };
  /** Puts devices in a zone, or in none, as one edit. A card moves only when it isn't in the zone's frame yet. What was
   * done, once it is saved. Devices that can't change now, such as those of a locked zone, stay as they are. With `follow`
   * they go where their switch is again, instead of where they were put by hand. */
  const place = async (ids: string[], to: string | undefined, unseen: HiddenWiFi | null, follow = false): Promise<string | undefined> => {
    const target = zones.find((z) => z.id === to);
    if (!edits || (to && (!target || target.locked))) return;
    const going = topo?.nodes.flatMap((n) => {
      const from = zones.find((z) => z.members.includes(n.id));
      if (!ids.includes(n.id) || n.wifi_only || from?.locked) return [];
      if (follow) return !cable.has(n.id) || coming.has(n.id) || own.find((z) => z.id === cable.get(n.id))?.locked ? [] : [{ n, from }];
      // One that follows its switch can be kept where it is by hand, chosen for itself, or out of a zone that has no room for it yet.
      return from?.id === to && !(coming.has(n.id) && ids.length === 1) ? [] : [{ n, from }];
    });
    if (!going?.length) return;
    const gone = new Set(going.map(({ n }) => n.id));
    const byHand = going.reduce((zs, { n }) => assignZone(zs, n.id, to), own);
    const rest = (topo!.no_zone ?? []).filter((id) => !gone.has(id));
    const none = target || follow ? rest : [...rest, ...gone];
    const { moved, followers, joined, places, out: stay } = fitting((out) => {
      const { all, kept, joined } = after(byHand, none, out);
      const moved = new Map<string, Point>();
      const followers = new Map<string, Point>();
      const { at, aps } = everyCard(unseen);
      // Folded clients that all go leave the room of their card.
      if (target) for (const c of cards) if (c.data.fold?.ids.every((id) => gone.has(id))) at.delete(c.id);
      let there = withPlugged(own, kept);
      for (const { n } of going) {
        const { id } = n;
        const card = cards.find((c) => c.id === id);
        const was = card?.position ?? n.position ?? undefined;
        if (was) moved.set(id, was);
        if (target) {
          const size = card ? now(card) : { w: NODE_W, h: NODE_H };
          if (was) at.set(id, { ...was, ...size }); // also when it was drawn in its server's card, or folded into a client card
          const full = card && fullBoxOf(card);
          const spot = spotInZone(there, target.id, id, at, size, aps, !!card && stand(id) === id, full);
          if (spot) {
            const place = { x: spot.x - (card?.data.frontX ?? 0), y: spot.y };
            moved.set(id, place);
            const by = { x: place.x - (was?.x ?? place.x), y: place.y - (was?.y ?? place.y) };
            for (const c of cards) if (wifi.get(c.id) === id) followers.set(c.id, { x: c.position.x + by.x, y: c.position.y + by.y });
            // The next one, and its clients, find it there, with its Wi-Fi devices and the room that a real front grows into.
            for (const [k, b] of at) if (aps.get(k) === id) at.set(k, { ...b, x: b.x + by.x, y: b.y + by.y });
            at.set(id, full && full.h > size.h ? { ...full, x: full.x + by.x, y: full.y + by.y } : { ...size, ...spot });
          }
        }
        there = assignZone(there, id, to);
      }
      const next = withPlugged(byHand, all);
      return { moved, followers, joined, places: seat(next, leave(next, joined, at, aps), at, cardSize, aps) };
    }, unseen ? [] : noRoom);
    for (const [k, p] of places) moved.set(k, p);
    const { no_room, more } = outside(byHand, none, stay);
    const { n, from } = going[0]!;
    const name = n.name || n.mgmt_ip || t("a device");
    const label = follow ? t("{name} follows its switch", { name })
      : going.length > 1 && target ? tn(going.length, "Added {n} device to {zone}", "Added {n} devices to {zone}", { zone: target.name })
      : target ? t("Moved {name} to {zone}", { name, zone: target.name })
      : from ? t("Took {name} out of {zone}", { name, zone: from.name }) : t("{name} doesn't follow its switch any more", { name });
    inspect(null);
    if (!(await commit(byHand, moved, label, followers, { no_zone: none, no_room }))) return;
    return withClients(label, [...joined.keys()].filter((id) => !gone.has(id)).length, more);
  };
  const settle = (m: ZoneMotion) => setMotion((now) => (now === m ? null : now)); // another drag can have begun
  const move = async (m: ZoneMotion) => {
    settle(m); // from here on the zone itself is there
    // The preview may have started on a frame that has since been rolled back.
    let frame = bounds.get(m.id);
    if (!frame || (m.resize && tree.collapsed.has(m.id))) return false;
    // Another drag may already be in progress. Never save its preview with this resize.
    if (m.resize && preview) {
      const at = new Map(cards.filter((n) => boxes.has(n.id)).map((n) => [n.id, boxOf(n)]));
      frame = zoneFrames(zoneTree(zones, wifi, tree.collapsed), at).get(m.id);
    }
    const next = project(m.resize ? { ...m, start: frame } : m);
    if (next.zones === zones) return false;
    if (!m.resize) takeAway(next.zones, next.moved);
    return save(framed(own, next.zones), m.resize ? t("Resized zone") : t("Moved zone"), next.moved, next.followers);
  };
  // The latest ones: the zones can change while an edit waits for its turn, and while the hidden Wi-Fi devices are read.
  const latest = useRef({ own, place, put, drop, lock, move });
  latest.current = { own, place, put, drop, lock, move };
  const remove = () => {
    const id = draft?.zone.id;
    setDraft(null);
    void inTurn(() => latest.current.drop(id));
  };
  /** Where the hidden Wi-Fi devices are. Undefined when that can't be read: a card could land on one of them, unseen, so
   * the edit isn't made and `sorry` says so. */
  const look = async (ready: () => Promise<boolean>, sorry: string): Promise<HiddenWiFi | undefined> => {
    try {
      const unseen = await hiddenWiFi();
      return (await ready()) ? unseen : undefined;
    } catch (e) {
      onUnread(e, sorry);
      return undefined;
    }
  };
  const unread = (zone: string) => t("Rackward couldn't check where the hidden Wi-Fi devices are, so {zone} wasn't saved. Try again, or reload the page if it keeps failing.", { zone });
  const apply = (z: MapZone, out: string[] = []) => {
    const creating = draft?.creating;
    const opened = creating ? undefined : (draft?.opened ?? draft?.zone);
    setDraft(null);
    setFailed(null);
    void inTurn(async (ready) => {
      const old = latest.current.own.find((p) => p.id === z.id);
      const was = opened ?? old;
      // Not for another name or color.
      const places = !was || z.members.some((id) => !was.members.includes(id)) || !!z.follow !== !!was.follow || z.parent !== was.parent;
      const unseen = places ? await look(ready, unread(z.name)) : null;
      const done = unseen !== undefined && (await latest.current.put(z, unseen, opened, out));
      if (done) return true;
      // Open again, to try once more with what was filled in.
      setFailed({ id: z.id, why: unseen === undefined ? unread(z.name) : done === undefined ? t("Zones have changed since this edit. Kept the current layout.")
        : t("Rackward couldn't save {zone}. Try again, or reload the page if it keeps failing.", { zone: z.name }) });
      setDraft((d) => d ?? { zone: z, creating, opened, out });
      return false;
    });
  };
  /** Assigns one device from its panel, which stays open. Its card moves only when it isn't in the zone yet. One after
   * another, each from where the one before left the map. What was done, once it is saved. With `follow` it goes with its
   * switch again (decision 0205). */
  const assign = (id: string, to?: string, follow = false) => inTurn(async (ready) => {
    const n = topo?.nodes.find((n) => n.id === id);
    const unseen = to || follow ? await look(ready, t("Rackward couldn't check where the hidden Wi-Fi devices are, so {name} wasn't moved. Try again, or reload the page if it keeps failing.",
      { name: n?.name || n?.mgmt_ip || t("a device") })) : null;
    return unseen === undefined ? undefined : latest.current.place([id], to, unseen, follow);
  });
  /** The same for several devices at once, into one zone. */
  const assignAll = (ids: string[], to: string) => inTurn(async (ready) => {
    const unseen = await look(ready, unread(zones.find((z) => z.id === to)?.name ?? ""));
    return unseen && latest.current.place(ids, to, unseen);
  });
  /** The zones to choose from, by their whole path. */
  const choices = useMemo(() => zones.map((z) => ({ id: z.id, name: z.name, path: zonePath(zones, z), color: z.color, locked: z.locked }))
    .sort((a, b) => a.path.localeCompare(b.path, undefined, { numeric: true })), [zones]);
  /** What a device's panel shows. Undefined when there is nothing to say: it isn't on the map, or a viewer's map has no zones. */
  const zoneOf = (id: string): Omit<DeviceZone, "onSet" | "onFollow" | "onNew"> | undefined => {
    const n = topo?.nodes.find((n) => n.id === id);
    if (!n || (!zones.length && (!edits || n.wifi_only))) return;
    const zone = tree.owner.get(id);
    const by = zones.find((z) => z.id === cable.get(id));
    return {
      zone: zone && { id: zone.id, path: zonePath(zones, zone), color: zone.color, locked: zone.locked },
      follows: !!n.wifi_only,
      cable: by && { id: by.id, path: zonePath(zones, by), color: by.color, locked: by.locked },
      auto: coming.has(id),
      choices,
    };
  };
  const actions: ZoneActions = {
    edit: (zone) => setDraft({ zone: own.find((z) => z.id === zone.id) ?? zone }),
    toggle: (zone) => void inTurn(() => latest.current.lock(zone.id, !zone.locked)),
    fold: (zone) => {
      const next = new Set(zones.filter((z) => collapsed.has(z.id)).map((z) => z.id));
      if (tree.collapsed.has(zone.id)) next.delete(zone.id);
      else next.add(zone.id);
      inspect(null);
      clearSelection();
      onFold(next);
    },
    move: (m, done) => {
      if (!done || !m || (!m.dx && !m.dy)) return setMotion(done ? null : m);
      setMotion(m); // it stays where it was put while it waits for its turn
      void inTurn(() => latest.current.move(m)).finally(() => settle(m));
    },
  };
  const render = (edges: MapEdge[]): ZoneNode[] => {
    if (!visible.length) return [];
    const counts = zoneConnections(edges);
    return visible.flatMap((zone): ZoneNode[] => {
      const frame = bounds.get(zone.id);
      if (!frame) return [];
      const id = zoneNodeID(zone.id);
      const members = tree.contents.get(zone.id)!;
      return [{
        type: "zone", id, position: { x: frame.x, y: frame.y }, width: frame.w, height: frame.h,
        measured: { width: frame.w, height: frame.h },
        selectable: false, draggable: false, focusable: false,
        data: { zone, frame, actions, collapsed: tree.collapsed.has(zone.id), count: members.length,
          issues: members.filter((member) => issues.has(member)).length, ...(counts.get(id) ?? { links: 0, cables: 0 }) },
      }];
    });
  };
  const follow = (e: MapEdge) => {
    if (e.type !== "link" || !e.data?.zoneEnds) return false;
    const { a, b } = e.data.links[0]!;
    clearSelection();
    inspect({ edge: e.id, ends: [a.device_id, b.device_id], viewport: inspection?.viewport ?? flow.getViewport() });
    return true;
  };
  const restore = () => {
    if (!inspection) return;
    clearSelection();
    inspect(null);
    void flow.setViewport(inspection.viewport, { duration: 250 });
  };
  const banner = (edges: MapEdge[]) => {
    if (!inspection) return null;
    const e = edges.find((edge) => edge.id === inspection.edge);
    const name = (id: string) => {
      const n = topo?.nodes.find((n) => n.id === id);
      return n?.name || n?.mgmt_ip || t("Device");
    };
    const link = e?.type === "link" && e.data?.links[0];
    return (
      <div className="zone-trace floating" role="status">
        <Icon name="cable" size={16} />
        {link ? (
          <div className="lt-ends">
            <span className="lt-dev">{name(link.a.device_id)}</span><span /><span className="lt-dev">{name(link.b.device_id)}</span>
            <CablePorts links={e.data!.links} />
          </div>
        ) : <span>{t("This link is no longer on the map.")}</span>}
        <button className="ghost" onClick={restore}><Icon name="undo" size={14} />{t("Previous view")}</button>
      </div>
    );
  };
  return {
    create, assign, assignAll, choices, zoneOf, tree, wifi, shown, boxes, bounds, render, inspection, follow, restore, banner,
    editor: edits && draft && <ZoneEditor draft={draft.zone} out={draft.out} zones={zones} follows={coming} devices={topo?.nodes.filter((n) => !n.wifi_only) ?? []}
      error={failed?.id === draft.zone.id ? failed.why : undefined} onSave={apply} onClose={() => (setDraft(null), setFailed(null))} onRemove={remove} />,
  };
}
