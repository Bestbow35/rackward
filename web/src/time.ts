/** When something was: "14:05" today, else "Dec 19, 14:05". */
export function sinceText(iso: string, now = new Date()): string {
  const t = new Date(iso);
  if (!Number.isFinite(t.getTime())) return "";
  const time = t.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  return t.toDateString() === now.toDateString() ? time : `${t.toLocaleDateString([], { month: "short", day: "numeric" })}, ${time}`;
}

export function timeAgo(iso: string, now = Date.now()): string {
  const t = new Date(iso).getTime();
  if (!Number.isFinite(t)) return "";
  const s = Math.round((now - t) / 1000);
  if (s < 5) return "just now";
  if (s < 60) return `${s}s ago`;
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 48) return `${h} h ago`;
  return new Date(iso).toLocaleDateString();
}

/** Something read every so many seconds is late: three reads have been missed (at least two minutes, for a slow one). */
export const readLate = (at: string, everySeconds: number, now = Date.now()): boolean =>
  now - new Date(at).getTime() > Math.max(3 * everySeconds, 120) * 1000;
