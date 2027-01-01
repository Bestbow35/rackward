// The time of day: as this browser's language writes it, or 24-hour or 12-hour
// in every language. Kept in this browser. Every time of day the UI shows goes
// through clockTime or dateTime, so none is missed.
import { useState } from "react";

export type TimeFormat = "auto" | "24" | "12";
export const timeFormats: TimeFormat[] = ["auto", "24", "12"];

const KEY = "rackward.time";

export function savedTimeFormat(from: () => string | null = () => localStorage.getItem(KEY)): TimeFormat {
  try {
    const f = from() as TimeFormat | null;
    return f && timeFormats.includes(f) ? f : "auto";
  } catch {
    return "auto"; // no storage, or no browser (tests)
  }
}

let current = savedTimeFormat();

/** What the choice adds to a time's format. h23, not hour12: false, which writes midnight as 24:00 in some languages. */
export function hourOptions(f: TimeFormat = current): Intl.DateTimeFormatOptions {
  return f === "24" ? { hour12: undefined, hourCycle: "h23" } : f === "12" ? { hour12: true } : {};
}

type Locale = string | undefined;

/** A time of day: toLocaleTimeString in the chosen format. */
export function clockTime(d: Date, options?: Intl.DateTimeFormatOptions, locale?: Locale, f: TimeFormat = current): string {
  return d.toLocaleTimeString(locale, { ...options, ...hourOptions(f) });
}

/** A date with its time: toLocaleString in the chosen format. */
export function dateTime(d: Date, options?: Intl.DateTimeFormatOptions, locale?: Locale, f: TimeFormat = current): string {
  return d.toLocaleString(locale, { ...options, ...hourOptions(f) });
}

export function useTimeFormat(): [TimeFormat, (f: TimeFormat) => void] {
  const [now, setNow] = useState(current);
  const pick = (f: TimeFormat) => {
    current = f;
    setNow(f);
    try {
      localStorage.setItem(KEY, f);
    } catch {
      /* storage blocked: the setting lasts for this page only */
    }
  };
  return [now, pick];
}
