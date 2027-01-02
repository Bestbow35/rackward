import { dateLocale, tr } from "./i18n";
import { clockTime } from "./timeFormat";

/** When something was: "14:05" today, else "Dec 19, 14:05". */
export function sinceText(iso: string, now = new Date()): string {
  const t = new Date(iso);
  if (!Number.isFinite(t.getTime())) return "";
  const time = clockTime(t, { hour: "2-digit", minute: "2-digit" }, dateLocale);
  return t.toDateString() === now.toDateString() ? time : `${t.toLocaleDateString(dateLocale, { month: "short", day: "numeric" })}, ${time}`;
}

export function timeAgo(iso: string, now = Date.now()): string {
  const t = new Date(iso).getTime();
  if (!Number.isFinite(t)) return "";
  const s = Math.round((now - t) / 1000);
  if (s < 5) return tr("just now");
  if (s < 60) return tr("{n}s ago", { n: s });
  const m = Math.round(s / 60);
  if (m < 60) return tr("{n} min ago", { n: m });
  const h = Math.round(m / 60);
  if (h < 48) return tr("{n} h ago", { n: h });
  return new Date(iso).toLocaleDateString(dateLocale);
}

/** Something read every so many seconds is late: three reads have been missed (at least two minutes, for a slow one). */
export const readLate = (at: string, everySeconds: number, now = Date.now()): boolean =>
  now - new Date(at).getTime() > Math.max(3 * everySeconds, 120) * 1000;
