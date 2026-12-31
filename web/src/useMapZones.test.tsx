import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ReactFlowProvider } from "@xyflow/react";
import { describe, expect, it, vi } from "vitest";

import type { MapZone, TopoNode, Topology } from "./api";
import type { DeviceNode } from "./DeviceNodeView";
import { useMapZones } from "./useMapZones";

const room = (patch: Partial<MapZone> = {}): MapZone => ({ id: "a", name: "Room A", color: "blue", x: 0, y: 0, w: 440, h: 650, locked: false, members: [], ...patch });

/** The map as it was at the click, and as it is when the edit's turn comes: the change before it was refused. */
function map(seen: MapZone[], now: MapZone[], act: (zones: ReturnType<typeof useMapZones>) => void,
  after?: (zones: ReturnType<typeof useMapZones>) => void, cards: DeviceNode[] = []) {
  const saved: MapZone[][] = [];
  const moved: string[] = [];
  const boxOf = (n: DeviceNode) => ({ ...n.position, w: 230, h: 100 });
  const onOutdated = vi.fn();
  const turns: (() => Promise<unknown>)[] = [];
  let zones = seen;
  const nodes = ["ups", "pdu"].map((id) => ({ id, name: id, position: { x: 0, y: 900 } }) as TopoNode);
  const none = new Set<string>();
  const Map_ = () => {
    const topo = { nodes, wireless: [], zones } as unknown as Topology;
    const it = useMapZones({ topo, cards, collapsed: none, issues: none, selected: null, onFold: vi.fn(), stand: (id) => id, clearSelection: vi.fn(),
      boxOf, fullBoxOf: boxOf, hiddenWiFi: async () => new Map(), onUnread: vi.fn(), onOutdated, onCleared: vi.fn(),
      inTurn: async (edit) => void turns.push(() => edit(async () => true)),
      commit: async (next, places) => (moved.push(...places.keys()), !!saved.push(next)) });
    if (!turns.length) act(it);
    else after?.(it);
    if (turns.length) zones = now;
    return null;
  };
  renderToStaticMarkup(<ReactFlowProvider><Map_ /></ReactFlowProvider>);
  return { saved, moved, onOutdated, turn: () => turns[0]!() };
}

describe("a zone change after one that was refused", () => {
  const drawn = (zones: ReturnType<typeof useMapZones>) => zones.render([])[0]!.data;
  // Static rendering has no second render of the same map, so the click gets the zone as it was drawn at the time.
  const lock = async (seen: boolean, now: boolean) => {
    const m = map([room({ locked: now })], [room({ locked: now })], (zones) => drawn(zones).actions.toggle(room({ locked: seen })));
    await m.turn();
    return m.saved.map((z) => z[0]!.locked);
  };
  it("locks or unlocks a zone as it was asked at the click", async () => {
    expect(await lock(false, false)).toEqual([true]);
    expect(await lock(true, true)).toEqual([false]);
  });
  it("saves nothing when the zone is already as it was asked", async () => {
    expect(await lock(false, true)).toEqual([]); // Unlock was refused, then Lock
    expect(await lock(true, false)).toEqual([]); // the other way round
  });

  const edit = async (seen: MapZone, now: MapZone, change: Partial<MapZone>, cards?: DeviceNode[]) => {
    const m = map([seen], [now], (zones) => {
      const editor = zones.editor as ReactElement<{ draft: MapZone; onSave: (z: MapZone) => void }> | false | null;
      if (editor) editor.props.onSave({ ...editor.props.draft, ...change });
      else drawn(zones).actions.edit(seen); // draws again, with the editor
    }, undefined, cards);
    await m.turn();
    return { saved: m.saved.map((z) => z[0]), told: m.onOutdated.mock.calls.length, moved: m.moved };
  };
  it("saves only what was changed in the editor", async () => {
    expect(await edit(room({ members: ["ups"] }), room(), { name: "New name" })).toEqual({ saved: [room({ name: "New name" })], told: 0, moved: [] });
    expect(await edit(room({ members: ["ups"] }), room({ members: ["ups"] }), { name: "New name" })).toEqual({ saved: [room({ name: "New name", members: ["ups"] })], told: 0, moved: [] });
  });
  it("moves no card for another name of an empty zone, but makes room for its first device", async () => {
    const card = (id: string, x: number) => ({ id, position: { x, y: 100 }, data: { device: { id } } }) as unknown as DeviceNode;
    const cards = [card("ups", 20), card("pdu", 120)]; // both stand on it
    expect((await edit(room(), room(), { name: "New name" }, cards)).moved).toEqual([]);
    expect((await edit(room(), room(), { members: ["ups"] }, cards)).moved).toEqual(["ups", "pdu"]);
  });
  it("doesn't edit a zone that is still locked, and says so", async () => {
    expect(await edit(room(), room({ locked: true }), { name: "New name" })).toEqual({ saved: [], told: 1, moved: [] });
  });

  it("leaves a zone where it was put while it waits for its turn", async () => {
    let frame: unknown;
    const m = map([room()], [room()], (zones) => {
      drawn(zones).actions.move({ id: "a", start: drawn(zones).frame, resize: false, dx: 30, dy: 40 }, true);
    }, (zones) => (frame = drawn(zones).frame));
    expect(frame).toMatchObject({ x: 30, y: 40 });
    await m.turn();
    expect(m.saved).toEqual([[room({ x: 30, y: 40 })]]);
  });
});
