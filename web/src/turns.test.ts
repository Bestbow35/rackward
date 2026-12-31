import { describe, expect, it } from "vitest";

import type { MapZone, TopoNode, Topology } from "./api";
import { refuse } from "./mapUndo";
import { takeTurns, twice, undoInTurn } from "./turns";

/** A map that is drawn a while after it changes, and a server that refuses some saves. */
function map() {
  let zones = ["saved"];
  let shown = zones;
  const set = (z: string[]) => {
    zones = z;
    setTimeout(() => (shown = zones), 5);
  };
  const drawn = () => new Promise<boolean>((go) => setTimeout(() => go(true), 6));
  const sent: string[][] = [];
  const add = async (z: string, ok = true) => {
    const was = zones;
    const next = [...shown, z];
    sent.push(next);
    set(next);
    await new Promise((r) => setTimeout(r, 10));
    if (!ok) set(was);
    return ok;
  };
  return { drawn, add, sent };
}

describe("edits that take turns", () => {
  it("sends nothing of an edit that was refused with the next one", async () => {
    const m = map();
    const inTurn = takeTurns(m.drawn);
    await Promise.all([inTurn(() => m.add("a", false)), inTurn(() => m.add("b"))]);
    expect(m.sent).toEqual([["saved", "a"], ["saved", "b"]]);
    const wrong = map(); // what went wrong before: not waiting until the map is back
    const early = takeTurns(async () => true);
    await Promise.all([early(() => wrong.add("a", false)), early(() => wrong.add("b"))]);
    expect(wrong.sent[1]).toContain("a");
  });
  it("tells an edit whether the one it waited for was done, and goes on after an error", async () => {
    const inTurn = takeTurns(async () => true);
    const told: unknown[] = [];
    const ask = () => inTurn(async (_, before) => void told.push(before));
    await ask();
    await Promise.all([inTurn(async () => "Moved"), ask()]);
    await Promise.all([inTurn(async () => undefined), ask()]);
    await Promise.all([inTurn(async () => Promise.reject(new Error("no"))).catch(() => undefined), ask()]);
    await ask();
    expect(told).toEqual([undefined, { done: true }, { done: false }, { done: false }, undefined]);
  });
  it.each([[false, true], [true, false], [true, true], [false, false]])(
    "undo waits for the last queued edit (first saved: %s, second saved: %s)", async (first, second) => {
      const inTurn = takeTurns(async () => true);
      const history = ["older", "a"]; // A is on screen while B and Undo are queued.
      const a = inTurn(async () => {
        if (!first) history.pop();
        return first;
      });
      const b = inTurn(async () => {
        if (second) history.push("b");
        return second;
      });
      const undone = undoInTurn(inTurn, async () => !!history.pop());
      await Promise.all([a, b]);
      expect(await undone).toBe(second);
      expect(history).toEqual(first ? ["older", "a"] : ["older"]);
    },
  );
  it("undoes what was changed after a refused edit without a turn", async () => {
    const inTurn = takeTurns(async () => true);
    const history = ["older", "dragged a card"];
    void inTurn(async () => false);
    expect(await undoInTurn(inTurn, async () => !!history.pop(), true)).toBe(true);
    expect(history).toEqual(["older"]);
  });
  it("does nothing once the map is gone", async () => {
    let ran = false;
    await takeTurns(async () => false)(async () => (ran = true));
    expect(ran).toBe(false);
  });
});

describe("reading once more", () => {
  const read = (fails: number) => {
    const r = async () => {
      if (r.times++ < fails) throw new Error(`failed ${r.times}`);
      return "read";
    };
    r.times = 0;
    return r;
  };
  it("gets past one failure, and passes on the second", async () => {
    expect(await twice(read(1), undefined, 0)).toBe("read");
    await expect(twice(read(2), undefined, 0)).rejects.toThrow("failed 2");
  });
  it("doesn't ask again when that can't help", async () => {
    const r = read(1);
    await expect(twice(r, () => true, 0)).rejects.toThrow("failed 1");
    expect(r.times).toBe(1);
  });
});

describe("a refused change of the layout", () => {
  const node = (id: string, x: number) => ({ id, position: { x, y: 0 } }) as TopoNode;
  const zones = (...members: string[]) => [{ id: "rack", members }] as MapZone[];
  const topo = (nodes: TopoNode[], z: MapZone[], zone_positions = {}) => ({ nodes, zones: z, zone_positions }) as Topology;
  it("takes back its own zones and places, and keeps what came after", () => {
    const [ups, nas] = [node("ups", 0), node("nas", 0)];
    const saved = zones();
    const was = topo([ups, nas], saved, { gone: { x: 1, y: 1 } });
    const made = topo([node("ups", 500), nas], zones("ups"), { gone: { x: 9, y: 9 } });
    const dragged = node("nas", 70);
    expect(refuse({ ...made, nodes: [made.nodes[0]!, dragged] }, made, was, { zones: saved })).toEqual({ ...was, nodes: [ups, dragged] });
    const later = zones("nas");
    expect(refuse({ ...made, zones: later }, made, was, { zones: saved }).zones).toBe(later);
  });
  it("goes back to the zones the server has when the change before it was refused as well", () => {
    const saved = zones();
    const first = topo([], zones("ups"));
    const second = topo([], zones("ups", "pdu"));
    expect(refuse(second, second, first, { zones: saved }).zones).toBe(saved);
    expect(refuse({ ...second, no_zone: ["ups"] }, second, first, { zones: saved, no_zone: ["nas"] }).no_zone).toEqual(["nas"]);
  });
});
