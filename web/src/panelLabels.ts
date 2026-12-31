// What a drawn panel (decision 0195) shows on the map. A cabinet is for
// matching the hardware, a map for finding a port and following its cable: so
// here the same panel leaves out what is too small to read or never lit, and
// its numbers have a size of their own instead of the one they are printed in.
import type { Panel, PanelMark, Socket } from "./gear";
import type { Box } from "./snap";

/** A socket on the map, in px. */
export interface Spot extends Box {
  plate: number; // which plate it is on
  frame: number; // and which frame of it
  socket?: Socket;
  iface?: string; // the live port in it
  cabled: boolean;
  away: -1 | 1; // the side its cable doesn't go
  printed?: number; // where its number is on the real one, px from the left
}
export interface Label extends Box {
  text: string;
  size: number;
  look: "num" | "in" | "tag" | "head" | "mgmt"; // beside the socket, in an empty one, of one with a cable, above a bank, a management port
  turn?: boolean; // read from the top down
  spot?: Spot;
}

export const LARGE = 8; // as the numbers on the other fronts, or a little more
export const SMALL = 4.8;
const WIDE = 0.62; // a bold digit, in its height
const GAP = 1.5;
const PAD = 1.2; // around the number in a tag

export const wide = (text: string, size: number) => text.length * size * WIDE;
export const meet = (a: Box, b: Box, by = 0) => a.x < b.x + b.w + by && b.x < a.x + a.w + by && a.y < b.y + b.h + by && b.y < a.y + a.h + by;
const inside = (a: Box, b: Box) => a.x >= b.x && a.y >= b.y && a.x + a.w <= b.x + b.w && a.y + a.h <= b.y + b.h;

/** "Gi1" of GigabitEthernet1/6: what two ports with the same number differ in. */
export const bankOf = (iface = "") => /^([a-z]{2})[a-z-]*(\d+(?:\/\d+)*)\/\d+$/i.exec(iface)?.slice(1).join("") ?? "";

/** The numbers of the sockets, the names of their banks and of a management port, clear of the sockets, of `solid` things
 *  on the plates and, where there is room, of `cables`. An empty socket whose number would be under a cable has it inside. */
export function panelLabels(spots: Spot[], plates: Box[], solid: Box[], cables: Box[]): Label[] {
  const out: Label[] = [];
  const free = (b: Box, plate: number) => inside(b, plates[plate]!) && !spots.some((s) => meet(b, s)) && !solid.some((s) => meet(b, s)) && !out.some((o) => meet(b, o));
  // Nothing between a socket and its number, and no other socket as near to it.
  const near = (l: Label) => {
    const s = l.spot!;
    const left = l.x < s.x;
    const off = left ? s.x - l.x - l.w : l.x - s.x - s.w;
    const all = left ? { x: l.x - off, w: s.x - l.x + off } : { x: s.x + s.w, w: l.x + l.w + off - s.x - s.w };
    const way = { ...all, y: l.y, h: l.h };
    return !spots.some((o) => o !== s && meet(way, o)) && !solid.some((o) => meet(way, o));
  };
  const crossed = (b: Box) => cables.some((c) => meet(b, c));

  for (const s of spots.filter((x) => x.socket?.role === "mgmt")) {
    const text = s.socket!.label;
    const at = (size: number, turn: boolean, dx: number, dy: number): Label => {
      const [w, h] = turn ? [size, wide(text, size)] : [wide(text, size), size];
      return { text, size, look: "mgmt", turn, spot: s, w, h, x: s.x + s.w / 2 - w / 2 + dx * (s.w / 2 + w / 2 + 2), y: s.y + s.h / 2 - h / 2 + dy * (s.h / 2 + h / 2 + 2) };
    };
    const tries = [LARGE, 7, 6, 5].flatMap((size) => [at(size, false, 0, -1), at(size, false, 0, 1), at(size, true, s.away, 0), at(size, false, s.away, 0), at(size, true, -s.away, 0)]).filter((l) => free(l, s.plate));
    const best = tries.find((l) => !crossed(l)) ?? tries[0];
    out.push(best ?? { ...at(SMALL, false, 0, 0), text: "", w: 0, h: 0 }); // at least its surround
  }

  // One column of sockets at a time: its numbers stand in line.
  const columns: Spot[][] = [];
  for (const s of spots.filter((x) => x.socket && x.socket.role !== "mgmt")) {
    const c = columns.find(([o]) => o!.plate === s.plate && Math.abs(o!.x - s.x) < 1 && Math.abs(o!.w - s.w) < 2);
    if (c) c.push(s);
    else columns.push([s]);
  }
  // Every plate has its numbers in one size: the one that leaves the fewest under a cable or without a place.
  for (const plate of plates.keys()) {
    const own = columns.filter(([s]) => s!.plate === plate);
    const had = out.length;
    let best: { cost: number; labels: Label[] } | undefined;
    for (const size of [LARGE, 7, 6, 5.4, SMALL]) {
      let cost = 0;
      for (const col of own) {
        const got = beside(col, size, free, crossed, near);
        cost += got.cost + (LARGE - size) * 2;
        out.push(...got.labels);
      }
      if (!best || cost < best.cost) best = { cost, labels: out.slice(had) };
      out.length = had;
    }
    out.push(...(best?.labels ?? []));
  }

  // The bank's name above its first sockets, and again where another one starts below them.
  const frames = new Map<string, Spot[]>();
  for (const s of spots) if (s.socket && s.socket.role !== "mgmt" && bankOf(s.iface)) frames.set(`${s.plate}.${s.frame}`, [...(frames.get(`${s.plate}.${s.frame}`) ?? []), s]);
  const banks = [...frames.values()].map((of) => ({ text: bankOf(of[0]!.iface), plate: of[0]!.plate, l: Math.min(...of.map((s) => s.x)), r: Math.max(...of.map((s) => s.x + s.w)), y: Math.min(...of.map((s) => s.y)) }));
  banks.sort((a, b) => a.y - b.y || a.l - b.l);
  for (const [i, b] of banks.entries()) {
    const above = banks.slice(0, i).filter((o) => o.plate === b.plate && o.l < b.r && b.l < o.r).pop();
    if (above?.text === b.text) continue;
    for (const size of [LARGE, 7, 6, 5.4]) {
      const w = wide(b.text, size);
      const l: Label = { text: b.text, size, look: "head", x: (b.l + b.r - w) / 2, y: b.y - size - GAP, w, h: size };
      if (!free(l, b.plate) || crossed(l)) continue;
      out.push(l);
      break;
    }
  }
  return out;
}

/** The numbers of a column beside its sockets, on the side and at the distance where most of them are free. */
function beside(col: Spot[], most: number, free: (b: Box, plate: number) => boolean, crossed: (b: Box) => boolean, near: (l: Label) => boolean): { cost: number; labels: Label[] } {
  const size = Math.max(SMALL, Math.min(most, Math.min(...col.map((s) => s.h)) * 0.88)); // one above the other
  const w = Math.max(...col.map((s) => wide(s.socket!.label, size)));
  const good = (l: Label) => free(l, l.spot!.plate) && near(l) && !crossed(l);
  let best: { cost: number; labels: Label[] } | undefined;
  for (const side of [-1, 1] as const)
    for (let off = GAP; off <= 14; off += 1) {
      const mid = (s: Spot) => (side < 0 ? s.x - off - w / 2 - PAD : s.x + s.w + off + w / 2 + PAD);
      const labels = col.map((s) => numberAt(s, size, mid(s)));
      const bad = labels.filter((l) => !good(l));
      // Empty ones all beside their sockets or all inside, not some of each.
      const some = bad.some((l) => l.look === "num");
      const other = labels.filter((l) => l.spot!.printed !== undefined && Math.sign(l.spot!.printed - l.spot!.x - l.spot!.w / 2) !== side).length;
      const cost = off * 0.7 + other * 0.2 + labels.filter((l) => (l.look === "num" ? some : bad.includes(l))).length * 8;
      if (!best || cost < best.cost) best = { cost, labels: labels.filter((l) => (l.look === "num" ? !some : !bad.includes(l))) };
    }
  const placed = new Set(best!.labels.map((l) => l.spot));
  const rest = col.filter((s) => !placed.has(s));
  const empty = rest.filter((s) => !s.cabled).map((s) => inSocket(s, size));
  // Too small for some of them: only those with a cable have one.
  const fit = empty.every((l) => l) ? (empty as Label[]) : [];
  const missing = empty.length - fit.length;
  return { cost: best!.cost + missing * 20, labels: [...best!.labels, ...fit, ...rest.filter((s) => s.cabled).map((s) => onPlug(s, size))] };
}

const numberAt = (s: Spot, size: number, mid: number): Label => {
  const text = s.socket!.label;
  const [pad, w] = [s.cabled ? PAD : 0, wide(text, size)];
  return { text, size, look: s.cabled ? "tag" : "num", spot: s, x: mid - w / 2 - pad, y: s.y + s.h / 2 - size / 2 - pad / 2, w: w + 2 * pad, h: size + pad };
};

/** A number in an empty socket. */
function inSocket(s: Spot, most: number): Label | null {
  const text = s.socket!.label;
  const size = Math.min(most, s.h * 0.75, (s.w * 0.85) / (text.length * WIDE));
  return size < SMALL ? null : { ...numberAt(s, size, s.x + s.w / 2), look: "in" };
}

/** A number on the plug, on the side its cable doesn't come from. */
function onPlug(s: Spot, most: number): Label {
  const size = Math.max(SMALL, Math.min(most, s.h - PAD, (s.w * 0.75) / (s.socket!.label.length * WIDE)));
  const l = numberAt(s, size, 0);
  return { ...l, x: s.away > 0 ? s.x + s.w - l.w : s.x };
}

const SHAPES = new Set(["cover", "terminal", "badge", "slot", "strip", "cap"]);

/** What is left of the panel's marks: the shapes that make a model recognizable and its name, where a label doesn't need the
 *  place (`taken`, mm from the plate's corner) and it can be read at `k` px a mm. */
export function plainMarks(panel: Panel, k: number, taken: Box[]): PanelMark[] {
  return (panel.marks ?? []).flatMap((m): PanelMark[] => {
    if (SHAPES.has(m.draw)) return [{ ...m, points: undefined }];
    if (m.draw !== "text") return [];
    const [len, size] = m.size ?? [0, 0];
    if (!(size >= 3 || (m.bold && size >= 2.5)) || size * k < 2.4) return [];
    const [a, b] = [len || wide(m.text!, size), size];
    const [w, h] = m.turn ? [b, a] : [a, b];
    const box = { x: m.at![0] - w / 2, y: m.at![1] - h / 2, w, h };
    return taken.some((t) => meet(box, t, 0.4)) ? [] : [m];
  });
}
