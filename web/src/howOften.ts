// How often to be told again about a problem that is still there (decision 0173): the texts and the bounds.
import { language, t, tn } from "./i18n";

const HOUR = 3600;
const DAY = 24 * HOUR;

export const EVERY = [0, 6 * HOUR, DAY, 7 * DAY];

/** "never", "every 6 hours", "every day", "every 3 days". */
export function every(s: number): string {
  if (s <= 0) return t("never");
  if (s === 7 * DAY) return t("every week");
  if (s % DAY === 0) return tn(s / DAY, "every day", "every {n} days");
  const hours = Math.round((s / HOUR) * 10) / 10;
  if (hours === 1) return t("every hour");
  return tn(hours, "every {n} hour", "every {n} hours", { n: hours.toLocaleString(language) });
}

/** Hours typed by hand as seconds; undefined when the server would refuse them (1 hour to 30 days). */
export function fromHours(text: string): number | undefined {
  const h = Number(text.trim().replace(",", "."));
  return text.trim() !== "" && Number.isFinite(h) && h >= 1 && h <= 720 ? Math.round(h * HOUR) : undefined;
}
