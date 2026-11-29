// Light, dark or the system's: kept in this browser.
import { useState } from "react";

export type Theme = "auto" | "light" | "dark";

function saved(): Theme {
  try {
    const t = localStorage.getItem("rackward.theme");
    return t === "light" || t === "dark" ? t : "auto";
  } catch {
    return "auto";
  }
}

function apply(t: Theme) {
  const el = document.documentElement;
  if (t === "auto") delete el.dataset.theme;
  else el.dataset.theme = t;
}

// Before first paint, so a saved theme doesn't flash.
apply(saved());

export function useTheme(): [Theme, (t: Theme) => void] {
  const [theme, setTheme] = useState(saved);
  const pick = (t: Theme) => {
    setTheme(t);
    apply(t);
    try {
      localStorage.setItem("rackward.theme", t);
    } catch {
      /* storage blocked: the setting lasts for this page only */
    }
  };
  return [theme, pick];
}
