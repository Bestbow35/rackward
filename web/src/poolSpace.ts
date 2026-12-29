// A pool's space as its NAS shows it. TrueNAS gives what can be used, parity left out, in TiB (decision 0123).
import { t } from "./i18n";

const UNITS = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];

function scaled(n: number, i: number): string {
  return `${Number((n / 1024 ** i).toFixed(2))}`; // 76.19, 28.5, as TrueNAS writes them
}
const unitOf = (n: number) => Math.min(UNITS.length - 1, Math.max(0, Math.floor(Math.log2(Math.max(1, n)) / 10)));

/** "76.19 TiB" */
export function binary(n: number): string {
  const i = unitOf(n);
  return `${scaled(n, i)} ${UNITS[i]}`;
}

export interface PoolSpace {
  used: string; // "28.5 of 76.19 TiB"
  free: string; // "47.69 TiB free"
  total: string;
}

/** What a pool's detail says about its usable space; undefined where the NAS gives only the pool's raw size. */
export function poolSpace(detail: Record<string, unknown> | undefined): PoolSpace | undefined {
  const { usable, used, available } = detail ?? {};
  if (typeof usable !== "number" || typeof used !== "number" || typeof available !== "number" || !(usable > 0)) return undefined;
  const [i, j] = [unitOf(used), unitOf(usable)];
  return { used: i === j ? t("{used} of {total}", { used: scaled(used, i), total: binary(usable) }) : t("{used} of {total}", { used: binary(used), total: binary(usable) }), free: t("{size} free", { size: binary(available) }), total: binary(usable) };
}
