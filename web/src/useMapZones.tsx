import { useMemo, useState } from "react";
import { useReactFlow } from "@xyflow/react";
import type { MapZone, Point, Topology } from "./api";
import type { DeviceNode } from "./DeviceNodeView";
import { t } from "./i18n";
import { NODE_H, NODE_W } from "./layout";
import { around, editZone, moveZone, removeZone, zoneFrames, zoneNodeID, zoneTree, type ZoneMotion } from "./mapZones";
import { useCanEdit } from "./role";
import type { Box } from "./snap";
import { ZoneEditor } from "./ZoneEditor";
import type { ZoneActions, ZoneNode } from "./ZoneNodeView";

const EMPTY: MapZone[] = [];

interface Options {
  topo: Topology | null;
  cards: DeviceNode[];
  clearSelection: () => void;
  commit: (zones: MapZone[], moved: Map<string, Point>, label: string, followers?: Map<string, Point>) => void;
}

/** Frames are a projection of the device layout. Only a completed edit reaches the store. */
export function useMapZones({ topo, cards, clearSelection, commit }: Options) {
  const flow = useReactFlow();
  const edits = useCanEdit();
  const zones = topo?.zones ?? EMPTY;
  const [draft, setDraft] = useState<MapZone | null>(null);
  const [motion, setMotion] = useState<ZoneMotion | null>(null);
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
  const tree = useMemo(() => zoneTree(visible, wifi), [visible, wifi]);
  const shown = useMemo(() => {
    if (!zones.length) return cards;
    return cards.map((n) => {
      const position = preview?.moved.get(n.id) ?? preview?.followers.get(n.id) ?? n.position;
      const draggable = tree.owner.get(n.id)?.locked ? false : n.draggable;
      return draggable === n.draggable && position === n.position ? n : { ...n, position, draggable };
    });
  }, [cards, zones, preview, tree]);
  const boxes = useMemo(() => {
    const out = new Map<string, Box>();
    if (zones.length || draft) for (const n of shown) {
      if (n.hidden) continue;
      out.set(n.id, {
        x: n.position.x + (n.data.frontX ?? 0), y: n.position.y,
        w: n.data.front?.w ?? n.measured?.width ?? NODE_W, h: n.measured?.height ?? NODE_H,
      });
    }
    return out;
  }, [shown, zones, draft]);
  const bounds = useMemo(() => zoneFrames(tree, boxes), [tree, boxes]);

  const save = (next: MapZone[], label: string, moved = new Map<string, Point>(), followers?: Map<string, Point>) => {
    setDraft(null);
    clearSelection();
    if (edits) commit(next, moved, label, followers);
  };
  const create = (ids: string[]) => {
    const map = document.querySelector(".map .react-flow")?.getBoundingClientRect();
    if (!map || !edits) return;
    const p = flow.screenToFlowPosition({ x: map.x + map.width / 2, y: map.y + map.height / 2 });
    // getRandomValues is available even on a LAN without HTTPS.
    const id = Array.from(crypto.getRandomValues(new Uint32Array(4)), (n) => n.toString(16).padStart(8, "0")).join("");
    setDraft({ id, name: "", members: ids, color: "blue", x: Math.round(p.x - 180), y: Math.round(p.y - 100),
      w: 360, h: 200, locked: false });
  };
  const apply = (z: MapZone) => {
    const old = zones.find((p) => p.id === z.id);
    // Initial placement encloses the assigned cards wherever they already are.
    if (!old || !old.members.length) z = { ...z, ...around(z.members.flatMap((id) => boxes.get(id) ?? []), z) };
    const pins = new Map<string, Point>();
    let row = 0;
    for (const id of z.members) {
      if (old?.members.includes(id)) continue;
      const n = topo?.nodes.find((n) => n.id === id);
      if (!n || n.wifi_only) continue;
      // Pin the current automatic position in the same edit. A folded client
      // with no place of its own gets one in the zone when it unfolds.
      pins.set(id, positions.get(id) ?? n.position ?? { x: z.x + 18, y: z.y + 68 + row++ * (NODE_H + 16) });
    }
    save(editZone(zones, z), old ? t("Edited {name}", { name: z.name }) : t("Created {name}", { name: z.name }), pins);
  };
  const remove = () => {
    const current = zones.find((z) => z.id === draft?.id);
    if (current && !current.locked) save(removeZone(zones, current), t("Removed {name}", { name: current.name }));
  };
  const actions: ZoneActions = {
    edit: (zone) => setDraft(zones.find((z) => z.id === zone.id) ?? null),
    toggle: (zone) => save(zones.map((z) => z.id === zone.id ? { ...z, locked: !z.locked } : z), t("Changed {name}", { name: zone.name })),
    move: (m, done) => {
      setMotion(done ? null : m);
      if (!done || !m || (!m.dx && !m.dy)) return;
      const next = project(m);
      save(next.zones, m.resize ? t("Resized zone") : t("Moved zone"), next.moved, next.followers);
    },
  };
  const frames: ZoneNode[] = visible.map((zone) => {
    const frame = bounds.get(zone.id)!;
    return {
      type: "zone", id: zoneNodeID(zone.id), position: { x: frame.x, y: frame.y }, width: frame.w, height: frame.h,
      selectable: false, draggable: false, focusable: false,
      data: { zone, frame, actions, count: tree.contents.get(zone.id)!.length },
    };
  });
  return {
    create, tree, wifi, shown, frames,
    editor: edits && draft && <ZoneEditor draft={draft} zones={zones} devices={topo?.nodes.filter((n) => !n.wifi_only) ?? []}
      onSave={apply} onClose={() => setDraft(null)} onRemove={remove} />,
  };
}
