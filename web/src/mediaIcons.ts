import type React from "react";
// The Media page borrows each app's icon from its Home card (decision 0086), so an app looks the same on both
// pages: the card Home identified as that app, preferring the one at the same address.
import type { HomeTile, MediaAppDTO } from "./api";

export interface AppIcon {
  icon: string;
  dark?: string;
}

// Home may know the request app as any of the three.
const SLUGS: Record<string, string[]> = { seerr: ["seerr", "overseerr", "jellyseerr"] };

const hostOf = (u: string | undefined): string => {
  try {
    return u ? new URL(u).host.toLowerCase() : "";
  } catch {
    return "";
  }
};

/** Does this card open the app at that address (itself, or one of the other addresses it folds in)? */
const opens = (t: HomeTile, host: string) => !!host && [t.url, ...(t.also ?? []).map((x) => x.url)].some((u) => hostOf(u) === host);

/** Each app's icon by its name; a custom app's own one comes first (decision 0138); an app with no Home card (or one with no icon) is left out. */
export function appIcons(apps: MediaAppDTO[], tiles: HomeTile[]): Record<string, AppIcon> {
  const withIcon = tiles.filter((t) => t.icon);
  const out: Record<string, AppIcon> = {};
  for (const a of apps) {
    if (a.icon) {
      out[a.name] = { icon: a.icon, dark: a.icon_dark };
      continue;
    }
    const slugs = SLUGS[a.kind] ?? [a.kind];
    const host = hostOf(a.url);
    const same = withIcon.filter((t) => t.app && slugs.includes(t.app));
    const t = same.find((x) => opens(x, host)) ?? same[0] ?? withIcon.find((x) => opens(x, host));
    if (t?.icon) out[a.name] = { icon: t.icon, dark: t.icon_dark };
  }
  return out;
}

/** The address to open a page of each app at, by its name: the one its Home card uses when that card is this app
 * (a name behind a proxy, say), else the one Rackward reads it at. */
export function appLinks(apps: MediaAppDTO[], tiles: HomeTile[]): Record<string, (path?: string) => string> {
  const out: Record<string, (path?: string) => string> = {};
  for (const a of apps) {
    const slugs = SLUGS[a.kind] ?? [a.kind];
    const cards = tiles.filter((t) => t.app && slugs.includes(t.app) && /^https?:/.test(t.url));
    const alone = apps.filter((x) => x.kind === a.kind).length === 1 && cards.length === 1;
    const card = cards.find((t) => opens(t, hostOf(a.url))) ?? (alone ? cards[0] : undefined);
    let base = a.url.replace(/\/+$/, "");
    if (card) {
      try {
        // The card's host with the app's own base path: a card may open a page inside the app.
        base = new URL(card.url).origin + new URL(a.url).pathname.replace(/\/+$/, "");
      } catch {
        /* an address that doesn't parse: the app's own */
      }
    }
    out[a.name] = (path = "") => (path || !card ? base + path : card.url);
  }
  return out;
}

/** The CSS variables CardIcon-style backgrounds read (both themes, so a switch swaps them at once). */
export const iconVars = (i: AppIcon) => ({ "--icon-light": `url("${i.icon}")`, "--icon-dark": `url("${i.dark || i.icon}")` }) as React.CSSProperties;
