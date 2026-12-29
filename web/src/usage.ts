// What a machine uses now (decision 0156), in words: processor, memory, since when it runs.
import type { UsageDTO } from "./api";
import { t, tn } from "./i18n";
import { bytes } from "./mediaNames";

const pct = (n: number) => (n > 0 && n < 1 ? "<1%" : `${Math.round(n)}%`);
const cores = (n: number) => tn(n, "{n} core", "{n} cores");

/** "12% of 8 cores", "8 cores" when only the size is known. */
export function cpuText(u?: UsageDTO): string {
  if (!u) return "";
  if (u.cpu_pct === undefined) return u.cpus ? cores(u.cpus) : "";
  return u.cpus ? t("{used} of {total}", { used: pct(u.cpu_pct), total: cores(u.cpus) }) : pct(u.cpu_pct);
}

/** "3.1 GiB of 8.0 GiB", "42%" or only its size. */
export function memText(u?: UsageDTO): string {
  if (!u) return "";
  if (u.mem_used !== undefined && u.mem_total) return t("{used} of {total}", { used: bytes(u.mem_used), total: bytes(u.mem_total) });
  if (u.mem_pct !== undefined) return u.mem_total ? t("{used} of {total}", { used: pct(u.mem_pct), total: bytes(u.mem_total) }) : pct(u.mem_pct);
  return u.mem_total ? bytes(u.mem_total) : "";
}

/** How long it has been running: "4 min", "7 h", "12 days". */
export function upText(started: string | undefined, now = Date.now()): string {
  const s = started ? (now - new Date(started).getTime()) / 1000 : NaN;
  if (!(s >= 0)) return "";
  if (s < 3600) return `${Math.max(1, Math.floor(s / 60))} min`;
  if (s < 48 * 3600) return `${Math.floor(s / 3600)} h`;
  return tn(Math.floor(s / 86400), "{n} day", "{n} days");
}

/** The reading is this old when its source has stopped answering. */
export const isOld = (u: UsageDTO, now = Date.now()) => now - new Date(u.read_at).getTime() > 15 * 60_000;

/** Everything in one line, for the map's side panel. */
export function usageLine(u?: UsageDTO, now = Date.now()): string {
  if (!u) return "";
  const cpu = cpuText(u);
  const mem = memText(u);
  const up = upText(u.started, now);
  return [cpu && (u.cpu_pct === undefined ? cpu : t("processor {used}", { used: cpu })), mem && t("memory {used}", { used: mem }), up && t("running for {time}", { time: up })].filter(Boolean).join(" · ").replace(/^./, (c) => c.toUpperCase());
}
