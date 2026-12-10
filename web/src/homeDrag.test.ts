import { describe, expect, it } from "vitest";
import { arrange, beforeOrAfter, placeAmong } from "./homeDrag";

describe("arrange", () => {
  it("draws the dragged item where it would land", () => {
    expect(arrange("a", ["1", "2", "3"], null)).toEqual(["1", "2", "3"]);
    expect(arrange("a", ["1", "2", "3"], { id: "1", over: { list: "a", index: 2 } })).toEqual(["2", "3", "1"]);
    expect(arrange("a", ["1", "2", "3"], { id: "3", over: { list: "a", index: 0 } })).toEqual(["3", "1", "2"]);
    // Taken out of its own list, put in another.
    expect(arrange("a", ["1", "2"], { id: "2", over: { list: "b", index: 0 } })).toEqual(["1"]);
    expect(arrange("b", ["x"], { id: "2", over: { list: "b", index: 1 } })).toEqual(["x", "2"]);
    // An index past the end goes last.
    expect(arrange("b", [], { id: "2", over: { list: "b", index: 9 } })).toEqual(["2"]);
  });
});

describe("placeAmong", () => {
  it("moves one item next to its new neighbours and leaves the rest", () => {
    const order = ["a", "b", "hidden", "c", "d"];
    expect(placeAmong(order, "d", ["a", "d", "b"])).toEqual(["a", "d", "b", "hidden", "c"]);
    expect(placeAmong(order, "a", ["b", "c", "a"])).toEqual(["b", "hidden", "c", "a", "d"]);
    // Alone in its new list: it goes last.
    expect(placeAmong(order, "b", ["b"])).toEqual(["a", "hidden", "c", "d", "b"]);
    // Neighbours that aren't in the order (a new group) are skipped.
    expect(placeAmong(order, "c", ["zz", "c"])).toEqual(["a", "b", "hidden", "d", "c"]);
    expect(placeAmong(order, "x", ["a"])).toEqual(order);
  });
});

describe("beforeOrAfter", () => {
  const r = { left: 100, top: 100, width: 100, height: 50 };
  it("uses the middle along the list's axis", () => {
    expect(beforeOrAfter(r, 120, 120, "x")).toBe("before");
    expect(beforeOrAfter(r, 180, 120, "x")).toBe("after");
    expect(beforeOrAfter(r, 180, 90, "x")).toBe("before"); // above the row
    expect(beforeOrAfter(r, 120, 160, "x")).toBe("after"); // below the row
    expect(beforeOrAfter(r, 180, 110, "y")).toBe("before");
    expect(beforeOrAfter(r, 120, 140, "y")).toBe("after");
  });
});
