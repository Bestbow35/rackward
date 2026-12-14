import { describe, expect, it } from "vitest";
import { flowRows, rowTemplate, snapWidth, widthLabel, type FlowItem } from "./homeFlow";

const g = (id: string, width = 0, stacked = false): FlowItem => ({ id, width, stacked });
const shape = (rows: ReturnType<typeof flowRows>) => rows.map((r) => r.map((c) => `${c.id}:${Math.round(c.frac * 100) / 100}`).join(" "));

describe("flowRows", () => {
  it("gives a group whose cards sit side by side a row of its own", () => {
    expect(shape(flowRows([g("a"), g("b")], 4))).toEqual(["a:12", "b:12"]);
  });

  it("puts stacked groups side by side, at most maxCols to a row, the last row as wide as the one above", () => {
    const rows = flowRows(["a", "b", "c", "d", "e", "f"].map((id) => g(id, 0, true)), 4);
    expect(shape(rows)).toEqual(["a:3 b:3 c:3 d:3", "e:3 f:3"]);
  });

  it("shares a row among few stacked groups", () => {
    expect(shape(flowRows([g("a", 0, true), g("b", 0, true), g("c", 0, true)], 4))).toEqual(["a:4 b:4 c:4"]);
  });

  it("lays groups with a width left to right and wraps", () => {
    const rows = flowRows([g("a", 6), g("b", 3), g("c", 3), g("d", 8), g("e", 6)], 4);
    expect(shape(rows)).toEqual(["a:6 b:3 c:3", "d:8", "e:6"]);
  });

  it("lets stacked groups share what a row has left", () => {
    expect(shape(flowRows([g("a", 6), g("b", 0, true), g("c", 0, true)], 4))).toEqual(["a:6 b:3 c:3"]);
  });

  it("starts a new row for a group that no longer fits beside automatic ones", () => {
    expect(shape(flowRows([g("a", 0, true), g("b", 0, true), g("c", 0, true), g("d", 12)], 4))).toEqual(["a:4 b:4 c:4", "d:12"]);
  });

  it("treats a width it doesn't know as automatic", () => {
    expect(shape(flowRows([g("a", 5, true)], 4))).toEqual(["a:12"]);
  });

  it("keeps maxCols in bounds", () => {
    expect(shape(flowRows([g("a", 0, true), g("b", 0, true)], 0))).toEqual(["a:6 b:6"]);
    expect(shape(flowRows([g("a", 0, true), g("b", 0, true)], 1))).toEqual(["a:12", "b:12"]);
  });
});

describe("rowTemplate", () => {
  it("leaves what a row doesn't use as an empty column", () => {
    expect(rowTemplate([{ id: "a", frac: 6 }])).toBe("minmax(0, 6fr) minmax(0, 6fr)");
    expect(rowTemplate([{ id: "a", frac: 4 }, { id: "b", frac: 8 }])).toBe("minmax(0, 4fr) minmax(0, 8fr)");
  });
});

describe("widths", () => {
  it("snaps to the nearest width and names it", () => {
    expect(snapWidth(5)).toBe(4);
    expect(snapWidth(7.4)).toBe(8);
    expect(snapWidth(20)).toBe(12);
    expect(widthLabel(6)).toBe("½");
    expect(widthLabel(0)).toBe("Auto");
  });
});
