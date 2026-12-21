// The background image behind the whole app (decision 0074). Home's page
// settings choose it; the app frame draws it behind the sidebar and every
// page (or Home only). Home reports what it shows, drafts included, so a
// change shows everywhere as it is made.
import { createContext, useCallback, useContext, useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { api, WALLPAPERS, type Backdrop } from "./api";

const SetContext = createContext<(b: Backdrop) => void>(() => undefined);

/** Home tells the frame what it shows. */
export function useReportBackdrop(b: Backdrop | undefined) {
  const set = useContext(SetContext);
  const has = !!b;
  const background = b?.background;
  const look = b ? JSON.stringify(b.look) : "";
  useEffect(() => {
    if (has) set({ background, look: JSON.parse(look) });
  }, [has, background, look, set]);
}

/** The frame's backdrop: the saved one from the server, or Home's latest. */
export function useBackdrop(): [Backdrop | undefined, (b: Backdrop) => void] {
  const [b, setB] = useState<Backdrop>();
  useEffect(() => {
    let live = true;
    api.homeBackdrop().then((x) => live && setB((cur) => cur ?? x), () => undefined);
    return () => {
      live = false;
    };
  }, []);
  const set = useCallback((x: Backdrop) => setB(x), []);
  return [b, set];
}

export function BackdropProvider({ set, children }: { set: (b: Backdrop) => void; children: ReactNode }) {
  return <SetContext.Provider value={set}>{children}</SetContext.Provider>;
}

/** The built-in wallpaper a look draws, if any (decision 0108): a known name only. */
export function wallpaperOf(name: string | undefined): string | undefined {
  return name && (WALLPAPERS as readonly string[]).includes(name) ? `var(--wp-${name})` : undefined;
}

/** The image layer's style, or undefined when nothing is drawn on this page. A wallpaper is drawn in place of the
 * uploaded image (decision 0108). */
export function backdropStyle(b: Backdrop | undefined, page: string): CSSProperties | undefined {
  const wp = wallpaperOf(b?.look.wallpaper);
  if (!b || (!b.background && !wp) || (b.look.bg_scope === "home" && page !== "home")) return undefined;
  const l = b.look;
  return {
    backgroundImage: wp ?? `url("${b.background}")`,
    filter: `blur(${l.bg_blur}px) saturate(${l.bg_saturate}%) brightness(${l.bg_brightness}%)`,
    opacity: l.bg_opacity / 100,
  };
}

/** Black or white text, whichever reads better on a #rrggbb colour. */
export function inkOn(hex: string): string {
  const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex);
  if (!m) return "";
  const lin = (h: string) => {
    const c = parseInt(h, 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  const L = 0.2126 * lin(m[1]!) + 0.7152 * lin(m[2]!) + 0.0722 * lin(m[3]!);
  // Contrast with white vs with near-black (#111827, L≈0.012).
  return (1.05) / (L + 0.05) >= (L + 0.05) / 0.062 ? "#ffffff" : "#111827";
}
