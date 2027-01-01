// The Wi-Fi coverage estimate drawn on a floor plan (M23, decision 0038).
// The same formula as internal/floorplan/coverage.go; keep the two in step:
//
//   signal(d) = ref − 10·n·log10(max(d, 1 m)) − Σ walls crossed
//
// ref (per AP radio) and n (per band, fitted from placed clients) come from
// the server; this file only evaluates the field and paints it.
import { t } from "./i18n";
import type { Band, Floor, FloorCoverage, FloorsReport, Wall } from "./api";

/** Whether segments p1p2 and p3p4 cross (touching ends don't count). */
export function crosses(x1: number, y1: number, x2: number, y2: number, x3: number, y3: number, x4: number, y4: number): boolean {
  const d = (x2 - x1) * (y4 - y3) - (y2 - y1) * (x4 - x3);
  if (d === 0) return false;
  const t = ((x3 - x1) * (y4 - y3) - (y3 - y1) * (x4 - x3)) / d;
  const u = ((x3 - x1) * (y2 - y1) - (y3 - y1) * (x2 - x1)) / d;
  const e = 1e-9;
  return t > e && t < 1 - e && u > e && u < 1 - e;
}

/** The loss of every wall the straight line from a to b crosses. */
export function wallsDB(walls: Wall[], loss: FloorsReport["wall_loss_db"], band: Band, ax: number, ay: number, bx: number, by: number): number {
  let sum = 0;
  for (const w of walls) {
    if (crosses(ax, ay, bx, by, w.x1, w.y1, w.x2, w.y2)) sum += loss[w.material]?.[band] ?? 0;
  }
  return sum;
}

export function signalAt(ref: number, n: number, d: number, walls: number): number {
  return ref - 10 * n * Math.log10(Math.max(d, 1)) - walls;
}

export interface Field {
  cols: number;
  rows: number;
  cell: number; // metres per cell
  dbm: Float32Array; // best signal per cell, -Infinity = no AP on the band
}

/** The best signal from any AP on the floor, per cell. */
export function field(floor: Floor, cov: FloorCoverage, band: Band, loss: FloorsReport["wall_loss_db"]): Field {
  // At most ~40 000 cells, at least 10 cm each.
  const cell = Math.max(0.1, Math.sqrt((floor.width_m * floor.height_m) / 40000));
  const cols = Math.max(1, Math.ceil(floor.width_m / cell));
  const rows = Math.max(1, Math.ceil(floor.height_m / cell));
  const dbm = new Float32Array(cols * rows).fill(-Infinity);
  const n = cov.fits.find((f) => f.band === band)?.exponent ?? 3;
  const walls = floor.drawing.walls;
  for (const ap of cov.aps) {
    const r = ap.radios.find((x) => x.band === band);
    if (!r || !ap.up) continue;
    for (let j = 0; j < rows; j++) {
      const y = (j + 0.5) * cell;
      for (let i = 0; i < cols; i++) {
        const x = (i + 0.5) * cell;
        const s = signalAt(r.ref_dbm, n, Math.hypot(x - ap.x, y - ap.y), walls.length ? wallsDB(walls, loss, band, ap.x, ap.y, x, y) : 0);
        const k = j * cols + i;
        if (s > (dbm[k] ?? -Infinity)) dbm[k] = s;
      }
    }
  }
  return { cols, rows, cell, dbm };
}

/** The level a signal falls in (its index in levels), or -1 below the last. */
export function levelOf(dbm: number, levels: FloorsReport["levels"]): number {
  for (let i = 0; i < levels.length; i++) if (dbm >= (levels[i]?.min_dbm ?? Infinity)) return i;
  return -1;
}

function rgb(css: string): [number, number, number] {
  const m = css.trim().match(/^#([0-9a-f]{6})$/i);
  if (!m) return [128, 128, 128];
  const v = parseInt(m[1] ?? "808080", 16);
  return [(v >> 16) & 255, (v >> 8) & 255, v & 255];
}

/** The heatmap colours, from the theme's tokens (excellent … weak, then none). */
export function heatColors(): [number, number, number][] {
  const cs = getComputedStyle(document.documentElement);
  return ["--heat-excellent", "--heat-good", "--heat-fair", "--heat-weak", "--heat-none"].map((t) => rgb(cs.getPropertyValue(t)));
}

/** Paints a field as a PNG data URL (one pixel per cell; the SVG scales it smoothly). */
export function paint(f: Field, levels: FloorsReport["levels"], colors: [number, number, number][], alpha = 0.5): string {
  const c = document.createElement("canvas");
  c.width = f.cols;
  c.height = f.rows;
  const ctx = c.getContext("2d");
  if (!ctx) return "";
  const img = ctx.createImageData(f.cols, f.rows);
  for (let k = 0; k < f.dbm.length; k++) {
    const v = f.dbm[k] ?? -Infinity;
    if (v === -Infinity) continue;
    const l = levelOf(v, levels);
    const [r, g, b] = colors[l === -1 ? colors.length - 1 : l] ?? [128, 128, 128];
    img.data[k * 4] = r;
    img.data[k * 4 + 1] = g;
    img.data[k * 4 + 2] = b;
    img.data[k * 4 + 3] = Math.round(255 * (l === -1 ? alpha * 0.6 : alpha));
  }
  ctx.putImageData(img, 0, 0);
  return c.toDataURL("image/png");
}

export const bandName: Record<Band, string> = { "2.4": t("2.4 GHz"), "5": "5 GHz", "6": "6 GHz" };
