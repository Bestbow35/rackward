// UI size (decision 0064): automatic, or a size chosen for this browser. The
// stylesheet does the scaling (--px, see src/pxscale.ts); this sets --px on the
// page root. Drawings laid out in JS (racks, the map's fit) read the factor
// with uiScale().
import { useState } from "react";

export type UISize = "auto" | "100" | "125" | "150" | "175" | "200";
export const uiSizes: UISize[] = ["auto", "100", "125", "150", "175", "200"];

const KEY = "rackward.size";

function saved(): UISize {
  try {
    const s = localStorage.getItem(KEY) as UISize | null;
    return s && uiSizes.includes(s) ? s : "auto";
  } catch {
    return "auto";
  }
}

/**
 * Auto: draw any screen about as a 1440p one is drawn. From the screen's size in
 * CSS px (the OS's display scaling already counted), not the window's, so
 * resizing the window or opening the developer tools doesn't change it. The
 * shorter side counts too, so an ultrawide (3440 × 1440) stays at 1; a phone or
 * a 1080p screen is 1. Rounded to eighths.
 */
export function autoFactor(width: number, height: number): number {
  const long = Math.max(width, height);
  const short = Math.min(width, height);
  if (!(long > 0 && short > 0)) return 1;
  const f = Math.min(long / 2560, short / 1440);
  return Math.min(3, Math.max(1, Math.round(f * 8) / 8));
}

function factorOf(s: UISize): number {
  return s === "auto" ? autoFactor(window.screen?.width ?? 0, window.screen?.height ?? 0) : Number(s) / 100;
}

let current = 0;
function apply(s: UISize) {
  const f = factorOf(s);
  if (f === current) return;
  current = f;
  document.documentElement.style.setProperty("--px", `${f}px`);
  window.dispatchEvent(new Event("rackward:uisize"));
}

// Before first paint, so the page doesn't jump. A window moved to another
// screen gets a resize, so Auto follows it there.
if (typeof window !== "undefined" && typeof document !== "undefined") {
  apply(saved());
  window.addEventListener("resize", () => apply(saved()));
}

/** The factor the UI is drawn at now: 1 on ordinary screens, 1.5 at 150 %. */
export function uiScale(): number {
  return current || 1;
}

export function useUISize(): [UISize, (s: UISize) => void] {
  const [size, setSize] = useState(saved);
  const pick = (s: UISize) => {
    setSize(s);
    try {
      localStorage.setItem(KEY, s);
    } catch {
      /* storage blocked: the setting lasts for this page only */
    }
    apply(s);
  };
  return [size, pick];
}
