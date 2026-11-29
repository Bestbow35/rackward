// Snapping for devices dragged on the map. A device that comes close to lining
// up with another (edges or middles, across or down) jumps into line, and a
// guide shows what it lined up with; otherwise it lands on a grid. Across and
// down are decided separately.

/** Half the spacing of the map's background dots. */
export const GRID = 13;

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** A line through devices that line up: vertical for "x", horizontal for "y". */
export interface Guide {
  axis: "x" | "y";
  at: number;
  from: number;
  to: number;
}

// Middle first: it wins a tie, and lined-up middles give a straight cable.
const ANCHORS = [0.5, 0, 1];

type Axis = "x" | "y";
const size = (b: Box, a: Axis) => (a === "x" ? b.w : b.h);

function snapAxis(moving: Box, others: Box[], reach: number, a: Axis): { pos: number; line?: { k: number; at: number } } {
  let best: { d: number; k: number; at: number } | undefined;
  for (const k of ANCHORS)
    for (const o of others) {
      const at = o[a] + size(o, a) * k;
      const d = at - (moving[a] + size(moving, a) * k);
      if (Math.abs(d) <= reach && (!best || Math.abs(d) < Math.abs(best.d))) best = { d, k, at };
    }
  if (!best) return { pos: Math.round(moving[a] / GRID) * GRID };
  return { pos: moving[a] + best.d, line: best };
}

/** Where `moving` should land; `reach` is how close counts as lining up. */
export function snap(moving: Box, others: Box[], reach: number): { x: number; y: number; guides: Guide[] } {
  const sx = snapAxis(moving, others, reach, "x");
  const sy = snapAxis(moving, others, reach, "y");
  const landed = { ...moving, x: sx.pos, y: sy.pos };
  const guides: Guide[] = [];
  for (const [axis, across, line] of [
    ["x", "y", sx.line],
    ["y", "x", sy.line],
  ] as const) {
    if (!line) continue;
    // Positions are saved as whole numbers, so allow a pixel.
    const inLine = [landed, ...others.filter((o) => Math.abs(o[axis] + size(o, axis) * line.k - line.at) <= 1)];
    guides.push({
      axis,
      at: line.at,
      from: Math.min(...inLine.map((b) => b[across])),
      to: Math.max(...inLine.map((b) => b[across] + size(b, across))),
    });
  }
  return { x: sx.pos, y: sy.pos, guides };
}
