// Media boxes (decision 0154): a rack whose positions are the numbered holes of
// its backboard, hole 1 lowest. Gear lies flat or stands upright, at the left,
// middle or right, and takes one to three thirds of the width. Pure: no React,
// no I/O.
import type { Rack, RackItem, RackItemInput } from "./api";
import { presetFor } from "./hardware";
import { t, tn } from "./i18n";

export type Mount = NonNullable<RackItem["mount"]>;
export type Across = NonNullable<RackItem["across"]>;
export type Edge = Exclude<NonNullable<RackItem["edge"]>, "">;
/** Where and how something sits on the backboard. */
export type Sits = Partial<Pick<RackItem, "mount" | "across" | "cols" | "kind" | "shelf_id">>;

/** Holes in one column of a 28" enclosure. */
export const DEFAULT_HOLES = 52;
/** The holes of a 28" enclosure are about this far apart, and the box this wide (14.25"). */
export const HOLE_MM = 11.6;
export const BOX_MM = 362;
/** Drawn to scale: px per hole, and so per millimetre. */
export const HOLE_PX = 13;
export const PX_MM = HOLE_PX / HOLE_MM;
export const BOX_W = Math.round(BOX_MM * PX_MM);
/** Gap between an item and the side of the box. */
const SIDE_GAP = 4;

export const isBox = (r: Pick<Rack, "form">) => r.form === "box";

/** Holes covered by something this long on the backboard. */
export const holesFor = (mm: number) => Math.max(1, Math.ceil(mm / HOLE_MM));

/** Holes something covers: a known size (width, depth, height in mm) lying flat shows its depth, upright its width. */
export function boxHoles(mm: readonly number[] | undefined, mount: Mount, kind?: RackItem["kind"]): number {
  const along = mm?.[mount ? 0 : 1];
  if (along) return holesFor(along);
  if (kind === "shelf") return 6;
  return mount ? 16 : 9;
}

/** The thirds of the width something needs: its size across when known, else two lying flat and one upright. */
export function colsFor(mm: readonly number[] | undefined, mount: Mount, kind?: RackItem["kind"]): number {
  if (kind === "shelf") return 3;
  // Seen on the backboard: its width lying flat, its depth standing upright.
  const size = mm?.[mount ? 1 : 0];
  if (size) return Math.min(3, Math.max(1, Math.ceil(size / (BOX_MM / 3))));
  return mount ? 1 : 2;
}

const colsOf = (it: Sits) => (it.kind === "shelf" ? 3 : it.cols || (it.mount ? 1 : 2));

/** The thirds an item takes, as bits from the left. Two thirds in the middle reach into all three. */
export function columns(it: Sits): number {
  const n = colsOf(it);
  const at = it.across ?? "";
  if (n >= 3 || (n === 2 && !at)) return 0b111;
  if (n === 2) return at === "left" ? 0b011 : 0b110;
  return at === "left" ? 0b001 : at === "right" ? 0b100 : 0b010;
}

/** Do two items in a box take some of the same width? */
export const sameColumn = (a: Sits, b: Sits) => (columns(a) & columns(b)) !== 0;

/** The third of the box at a fraction of its width. */
export const thirdAt = (fraction: number): Across => (fraction < 1 / 3 ? "left" : fraction < 2 / 3 ? "" : "right");

/** Where an item is drawn across the box, px from its left. */
export function boxDraw(it: Sits, mm: readonly number[] | undefined): { left: number; width: number } {
  if (it.kind === "shelf") return { left: 1, width: BOX_W - 2 };
  const n = colsOf(it);
  const most = Math.round((n * BOX_W) / 3) - 2 * SIDE_GAP;
  const size = mm?.[it.mount ? 1 : 0];
  const width = Math.round(Math.min(most, Math.max(60, size ? size * PX_MM : most - (n === 1 ? 8 : 20))));
  const left = it.across === "left" ? SIDE_GAP : it.across === "right" ? BOX_W - SIDE_GAP - width : Math.round((BOX_W - width) / 2);
  return { left, width };
}

/** The side of an item its ports face. */
export const edgeOf = (it: Pick<RackItem, "mount" | "across" | "edge">): Edge => it.edge || (!it.mount ? "top" : it.across === "right" ? "left" : "right");

/** The sides ports can face, for how it is mounted. */
export const edgesFor = (mount: Mount): Edge[] => (mount ? ["left", "right"] : ["top", "bottom"]);

// --- DIN rails (decision 0195): a rack whose units are the rails on a wall or in a control panel, rail 1 lowest. ---

export const isDin = (r: Pick<Rack, "form">) => r.form === "din";
/** One face and things that aren't counted in U: a media box or DIN rails. */
export const oneFaced = (r: Pick<Rack, "form">) => isBox(r) || isDin(r);
export const MAX_RAILS = 12;
/** "1 DIN rail", "2 DIN rails". */
export const rails = (n: number) => tn(n, "{n} DIN rail", "{n} DIN rails");
/** How many things the rails hold. */
export const thingsOn = (r: Pick<Rack, "items">) => r.items.filter((it) => it.shelf_id).length;
/** Drawn to scale: px per millimetre, and the height a rail with its gear gets. */
export const DIN_PX_MM = 1.8;
export const RAIL_PX = 324;
const DIN_GAP = 10;
const DIN_SIDE = 12;

/** The size on screen of something on a rail: from its size in mm, else from the ports it has. */
function dinSize(t: { mm?: readonly number[]; ports?: number }): { width: number; height: number } {
  const w = t.mm?.[0] || (t.ports && t.ports > 2 ? 26 + 17 * Math.ceil(t.ports / 8) : 45);
  const h = t.mm?.[2] || (t.ports && t.ports > 2 ? 130 : 100);
  return { width: Math.round(Math.min(250, Math.max(34, w)) * DIN_PX_MM), height: Math.round(Math.min(168, Math.max(45, h)) * DIN_PX_MM) };
}

/** The width everything on a rail takes, px. */
export const dinNeeds = (things: { mm?: readonly number[]; ports?: number }[]) =>
  things.reduce((n, t) => n + dinSize(t).width, 0) + DIN_GAP * Math.max(0, things.length - 1) + 2 * DIN_SIDE;

/** Where each thing on a rail is drawn, from the left; a rail that is too full is drawn narrower. `bottom` is from the rail's own. */
export function dinDraw(things: { mm?: readonly number[]; ports?: number }[], width: number): { left: number; width: number; height: number; bottom: number }[] {
  const over = 2 * DIN_SIDE + DIN_GAP * Math.max(0, things.length - 1);
  const scale = Math.min(1, (width - over) / Math.max(1, dinNeeds(things) - over));
  let left = DIN_SIDE;
  return things.map((t) => {
    const size = dinSize(t);
    const w = Math.floor(size.width * scale);
    const at = { left, width: w, height: size.height, bottom: Math.round((RAIL_PX - size.height) / 2) };
    left += w + DIN_GAP;
    return at;
  });
}

/** "U4", "U4–U5", in a box "holes 1–9, left side" (a shelf goes from side to side), or "rail 2". */
export function spot(r: Pick<Rack, "form"> | undefined, position: number, height: number, at?: Sits): string {
  if (r && isDin(r)) return t("rail {n}", { n: position });
  const top = position + height - 1;
  if (!r || !isBox(r)) return height === 1 ? t("U{n}", { n: position }) : t("U{from}–U{to}", { from: position, to: top });
  const holes = height === 1 ? t("hole {n}", { n: position }) : t("holes {from}–{to}", { from: position, to: top });
  if (at?.kind === "shelf") return holes;
  const side = at?.across === "left" ? t("left side") : at?.across === "right" ? t("right side") : at?.cols === 1 ? t("middle") : "";
  return side ? `${holes}, ${side}` : holes;
}

/** The item as it goes into a rack of this kind: the other kind's words are dropped. In a box the holes say
 * nothing about the look (they aren't U), so an item with no look or exact model keeps its type's usual one. */
export function fitTo<T extends RackItemInput>(r: Pick<Rack, "form">, it: T): T {
  if (isBox(r)) return { ...it, orientation: undefined, side: "front", depth: "", preset: it.preset || (it.gear ? "" : presetFor(it.kind, "", 1).id) };
  if (isDin(r)) return { ...it, orientation: undefined, side: "front", depth: "", mount: "", across: "", cols: 0, edge: "" };
  return { ...it, mount: "", across: "", cols: 0, edge: "" };
}
