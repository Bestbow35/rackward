// Phone-size and touch screens. The widths match styles.css.
import { useCallback, useSyncExternalStore } from "react";

export const PHONE = "(max-width: 700px)";
export const TOUCH = "(pointer: coarse)";
/** A phone either way up: short and touched counts too (the map uses this). */
export const HANDHELD = "(max-width: 700px), (max-height: 500px) and (pointer: coarse)";

/** The map's controls are around it: the search on top, the buttons along the bottom (styles.css, "phones"). */
export const STACKED = "(max-width: 860px), (max-height: 500px) and (pointer: coarse)";

export function matches(query: string): boolean {
  return typeof window !== "undefined" && !!window.matchMedia?.(query).matches;
}

/** Whether a media query matches now; re-renders when that changes. */
export function useMedia(query: string): boolean {
  const subscribe = useCallback(
    (f: () => void) => {
      const m = window.matchMedia(query);
      m.addEventListener("change", f);
      return () => m.removeEventListener("change", f);
    },
    [query],
  );
  return useSyncExternalStore(subscribe, () => matches(query));
}

/** On a phone, bring what was just opened into view: it sits below the list it was picked from. */
export function revealOnPhone(el: Element | null) {
  if (el && matches(PHONE)) el.scrollIntoView({ block: "start", behavior: "smooth" });
}
