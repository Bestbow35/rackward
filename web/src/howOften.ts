// How often to be told again about a problem that is still there (decision 0173): the texts and the bounds.
const HOUR = 3600;
const DAY = 24 * HOUR;

export const EVERY = [0, 6 * HOUR, DAY, 7 * DAY];

/** "never", "every 6 hours", "every day", "every 3 days". */
export function every(s: number): string {
  if (s <= 0) return "never";
  const [n, unit] = s % DAY === 0 ? [s / DAY, "day"] : [Math.round((s / HOUR) * 10) / 10, "hour"];
  if (n === 7 && unit === "day") return "every week";
  return n === 1 ? `every ${unit}` : `every ${n} ${unit}s`;
}

/** Hours typed by hand as seconds; undefined when the server would refuse them (1 hour to 30 days). */
export function fromHours(text: string): number | undefined {
  const h = Number(text.trim().replace(",", "."));
  return text.trim() !== "" && Number.isFinite(h) && h >= 1 && h <= 720 ? Math.round(h * HOUR) : undefined;
}
