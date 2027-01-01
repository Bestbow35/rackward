// The lines cables are drawn along in the racks (decisions 0019, 0113, 0154).
// Pure geometry: RackCables measures the ports and draws what comes out here.
import type { Edge } from "./boxView";

export type P = { x: number; y: number; over?: boolean }; // over: the back of a panel seen from the front, at its top edge
/** A measured box. A bay also keeps its cabinet's top and bottom. */
export type Box = { l: number; r: number; t: number; b: number; top?: number; bottom?: number };
/** An end of a cable as drawn: the port, its item's box, whether it's a patch panel's back and, in a media box,
 * the side of the item the port faces. */
export type End = { p: P; box: Box; rear: boolean; edge?: Edge };

/** A run through the points with rounded corners (cable-manager style). */
function ortho(pts: P[], radius = 7): string {
  const ps: P[] = [];
  for (const p of pts) {
    const q = ps[ps.length - 1];
    if (!q || Math.abs(p.x - q.x) > 0.5 || Math.abs(p.y - q.y) > 0.5) ps.push(p);
  }
  if (ps.length < 2) return "";
  let d = `M${ps[0]!.x},${ps[0]!.y}`;
  for (let i = 1; i < ps.length - 1; i++) {
    const a = ps[i - 1]!;
    const p = ps[i]!;
    const b = ps[i + 1]!;
    const la = Math.hypot(p.x - a.x, p.y - a.y);
    const lb = Math.hypot(b.x - p.x, b.y - p.y);
    const r = Math.min(radius, la / 2, lb / 2);
    d += ` L${p.x - ((p.x - a.x) / la) * r},${p.y - ((p.y - a.y) / la) * r} Q${p.x},${p.y} ${p.x + ((b.x - p.x) / lb) * r},${p.y + ((b.y - p.y) / lb) * r}`;
  }
  const z = ps[ps.length - 1]!;
  return `${d} L${z.x},${z.y}`;
}

/** Where a cable leaves its item toward dir (-1 up, +1 down): the item's edge (a panel's back is already there). */
const edgeY = (e: End, dir: number) => (e.rear ? e.p.y : dir > 0 ? e.box.b - 1 : e.box.t + 1);

/** How far out of an item's side a cable goes before it turns. */
const STUB = 6;

/** From a port to the point where the run turns toward the channel at cx. In a rack it leaves toward dir. In a media
 * box it leaves by the side the port faces, and goes round the item when the channel is behind it. */
function lead(e: End, cx: number, dir: number): P[] {
  const { p, box, edge } = e;
  if (!edge) return [p, { x: p.x, y: edgeY(e, dir) }];
  if (edge === "top" || edge === "bottom") return [p, { x: p.x, y: edge === "top" ? box.t - STUB : box.b + STUB }];
  const x = edge === "left" ? box.l - STUB : box.r + STUB;
  const out = { x, y: p.y };
  if ((edge === "left") === cx < p.x) return [p, out];
  return [p, out, { x, y: dir > 0 ? box.b + STUB : box.t - STUB }];
}

/** The run from a lead to the channel at cx. */
function toChannel(e: End, cx: number, dir: number): P[] {
  const l = lead(e, cx, dir);
  return [...l, { x: cx, y: l[l.length - 1]!.y }];
}

/** The cable channels start this far out on the rails, so the cables in them don't cover status lights and names. */
export const CHANNEL = 5;

/** Short hops hang between the ports; longer runs go out along the item's
 * edge, down the nearer cable channel and back in. */
export function inRack(a: End, b: End, bay: Box, lane: number): string {
  const dx = b.p.x - a.p.x;
  const dy = b.p.y - a.p.y;
  // Ports facing down or a side don't take a loop that hangs below or across them.
  const loose = (e: End) => !e.rear && (!e.edge || e.edge === "top");
  if (loose(a) && loose(b) && Math.abs(dy) < 6 && Math.abs(dx) < 160) {
    const sag = (10 + Math.min(26, Math.abs(dx) * 0.12)) * (a.edge ? -1 : 1); // above a box's top ports
    return `M${a.p.x},${a.p.y} C${a.p.x},${a.p.y + sag} ${b.p.x},${b.p.y + sag} ${b.p.x},${b.p.y}`;
  }
  // Two things side by side on a DIN rail: down, along under both, and up.
  if (a.edge === "bottom" && b.edge === "bottom" && a.box.t < b.box.b && b.box.t < a.box.b) {
    const y = Math.max(a.box.b, b.box.b) + STUB + Math.abs(lane);
    return ortho([a.p, { x: a.p.x, y }, { x: b.p.x, y }, b.p]);
  }
  if (!a.edge && !b.edge && !a.rear && !b.rear && Math.abs(dy) < 75 && Math.abs(dx) < 150) {
    const s = Math.sign(dy) || 1;
    const k = Math.min(24, Math.abs(dy) / 2 + 8);
    return `M${a.p.x},${a.p.y} C${a.p.x},${a.p.y + s * k} ${b.p.x},${b.p.y - s * k} ${b.p.x},${b.p.y}`;
  }
  const dir = Math.sign(dy) || 1;
  const left = (a.p.x + b.p.x) / 2 < (bay.l + bay.r) / 2;
  const cx = left ? bay.l - CHANNEL + lane : bay.r + CHANNEL - lane;
  return ortho([...toChannel(a, cx, dir), ...toChannel(b, cx, -dir).reverse()]);
}

/** A cable leaves a rack over its top; a media box by whichever end is nearer. */
export const leavesUp = (a: End, bay: Box) => !a.edge || a.p.y - bay.t <= bay.b - a.p.y;

/** Where cables leaving a rack end: just past its cabinet. */
export const exitY = (bay: Box, up = true) => (up ? (bay.top ?? bay.t - 12) - 4 : (bay.bottom ?? bay.b + 12) + 4);

/** Along the channel at cx and out of the rack. */
export function exitPath(a: End, bay: Box, cx: number): string {
  const up = leavesUp(a, bay);
  return ortho([...toChannel(a, cx, up ? -1 : 1), { x: cx, y: exitY(bay, up) }]);
}

/** From a rack to a room beside the racks (decision 0210): out along the item's edge to the gap before the rooms, which
 * start at `rooms`, and in at the left of the room's tile, behind any tile before it. With another rack in between it
 * goes over the tops, at `over`. */
export function toRoomPath(a: End, bay: Box, tile: P, rooms: number, lane: number, over?: number): string {
  const gap = rooms - 12 - lane;
  const end = [{ x: gap, y: tile.y }, tile];
  if (over === undefined) return ortho([...toChannel(a, gap, tile.y < a.p.y ? -1 : 1), ...end]);
  const cx = bay.r + CHANNEL - (lane % 10);
  return ortho([...toChannel(a, cx, -1), { x: cx, y: over - lane }, { x: gap, y: over - lane }, ...end]);
}

/** Between racks: up and over the tops when side by side; through the gap
 * between them when one is above the other. */
export function betweenRacks(a: End, b: End, A: Box, B: Box, lane: number): string {
  const below = B.t > A.b;
  const above = A.t > B.b;
  if (below || above) {
    const [u, l, U, L] = below ? [a, b, A, B] : [b, a, B, A];
    const toRight = (L.l + L.r) / 2 > (U.l + U.r) / 2;
    const ux = toRight ? U.r + CHANNEL - lane : U.l - CHANNEL + lane;
    const lx = toRight ? L.l - CHANNEL + lane : L.r + CHANNEL - lane;
    const gap = U.b + 14 + lane;
    return ortho([...toChannel(u, ux, 1), { x: ux, y: gap }, { x: lx, y: gap }, ...toChannel(l, lx, -1).reverse()]);
  }
  const toRight = (B.l + B.r) / 2 > (A.l + A.r) / 2;
  const ax = toRight ? A.r + CHANNEL - lane : A.l - CHANNEL + lane;
  const bx = toRight ? B.l - CHANNEL + lane : B.r + CHANNEL - lane;
  const top = Math.min(A.t, B.t) - 12 - lane;
  return ortho([...toChannel(a, ax, -1), { x: ax, y: top }, { x: bx, y: top }, ...toChannel(b, bx, -1).reverse()]);
}
