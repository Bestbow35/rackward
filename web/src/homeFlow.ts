// Home's groups in rows (decision 0082). A group takes a width of its row in
// twelfths: ¼ (3), ⅓ (4), ½ (6), ⅔ (8), ¾ (9) or all of it (12). Groups go
// left to right and a row ends when the next one doesn't fit. A group left
// on automatic (0) takes the whole row when its cards sit side by side, and
// when they're stacked it shares what its row has left with the other
// automatic ones, at most `maxCols` groups to a row (M36's rule, kept). The
// same rows are drawn inside a section, measured against the section.
import { t } from "./i18n";

/** The widths a group can take, in twelfths of its row. */
export const WIDTHS = [3, 4, 6, 8, 9, 12] as const;

/** How a width reads. */
export function widthLabel(w: number): string {
  return ({ 3: "¼", 4: "⅓", 6: "½", 8: "⅔", 9: "¾", 12: t("Full") } as Record<number, string>)[w] ?? t("Auto");
}

/** The nearest width a group can take to `twelfths`. */
export function snapWidth(twelfths: number): number {
  return WIDTHS.reduce((best, w) => (Math.abs(w - twelfths) < Math.abs(best - twelfths) ? w : best), WIDTHS[0] as number);
}

export interface FlowItem {
  id: string;
  /** Twelfths (one of WIDTHS), or 0 for automatic. */
  width: number;
  /** Its cards are stacked (Homepage's "column" style). */
  stacked: boolean;
}

/** A group in its row and the twelfths of the row it takes (not whole for automatic ones). */
export interface FlowCell {
  id: string;
  frac: number;
}

const EPS = 1e-6;

/** The groups in rows, in their order. */
export function flowRows(items: FlowItem[], maxCols: number): FlowCell[][] {
  const most = Math.max(1, Math.min(8, Math.round(maxCols) || 4));
  const least = 12 / most; // the narrowest an automatic group gets
  const rows: FlowCell[][] = [];
  let row: { id: string; w: number }[] = []; // w 0 = automatic
  let carry: number | null = null; // the share of a row of automatic groups that ran over into this one
  const fixed = () => row.reduce((s, c) => s + c.w, 0);
  const autos = () => row.filter((c) => c.w === 0).length;
  const close = (overflow: boolean) => {
    if (row.length === 0) return;
    const n = autos();
    const left = 12 - fixed();
    let share = n > 0 ? left / n : 0;
    // The last of a run of automatic groups that wrapped keeps the width of the row above.
    if (carry !== null && n === row.length && carry * n <= 12 + EPS) share = Math.min(share, carry);
    carry = overflow && n === row.length ? share : null;
    rows.push(row.map((c) => ({ id: c.id, frac: c.w || share })));
    row = [];
  };
  for (const it of items) {
    const w = (WIDTHS as readonly number[]).includes(it.width) ? it.width : 0;
    if (w === 0 && !it.stacked) {
      close(false);
      carry = null;
      rows.push([{ id: it.id, frac: 12 }]);
      continue;
    }
    if (w > 0) {
      if (row.length > 0 && fixed() + w + autos() * least > 12 + EPS) close(false);
      carry = null;
      row.push({ id: it.id, w });
      continue;
    }
    const n = autos() + 1;
    if (row.length > 0 && (row.length >= most || (12 - fixed()) / n < least - EPS)) close(true);
    row.push({ id: it.id, w: 0 });
  }
  close(false);
  return rows;
}

/** A row's CSS grid columns: each group's share, and what's left over as an empty column. */
export function rowTemplate(row: FlowCell[]): string {
  const used = row.reduce((s, c) => s + c.frac, 0);
  const cols = row.map((c) => `minmax(0, ${round(c.frac)}fr)`);
  if (used < 12 - 0.01) cols.push(`minmax(0, ${round(12 - used)}fr)`);
  return cols.join(" ");
}

const round = (n: number) => Math.round(n * 1000) / 1000;
