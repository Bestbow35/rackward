// Home's edits as data (decision 0073): a change to a card is a patch, drawn on
// the page at once and sent a moment later as the whole TileEdit the API takes.
import { CARD_LINES, type CardColorStyle, type CardLine, type CardShow, type HomeLook, type HomeTile, type TileEdit } from "./api";

export interface TilePatch {
  name?: string;
  category?: string;
  url?: string;
  hidden?: boolean;
  pinned?: boolean;
  description?: string;
  icon?: string;
  span?: number;
  color?: string;
  color_style?: CardColorStyle;
  show?: CardShow;
  /** A picked bundled icon's addresses, drawn before the page reloads (not sent). */
  iconURL?: string;
  iconDark?: string;
}

/** Added by hand: a link, or a card that only holds widgets (decision 0101). */
export const ownCard = (t: Pick<HomeTile, "kind">) => t.kind === "link" || t.kind === "card";

/** What *Remove card* does (decision 0129). A card added by hand goes. A found one whose app doesn't answer goes with
 * its checks; one that does would only be found again, so it is hidden. undefined: hidden already, nothing to do. */
export function removal(t: Pick<HomeTile, "kind" | "status" | "hidden" | "service_id">): "own" | "check" | "hide" | undefined {
  if (ownCard(t)) return "own";
  if (t.kind === "service" && t.status === "down" && t.service_id) return "check";
  return t.hidden ? undefined : "hide";
}

/** The services folded into a card, its own first. */
export function serviceIDs(t: Pick<HomeTile, "service_id" | "members">): number[] {
  const more = (t.members ?? []).filter((k) => k.startsWith("service:")).map((k) => Number(k.slice(8)));
  return [...new Set([t.service_id ?? 0, ...more])].filter((n) => n > 0);
}

/** The API's body for a card: what the patch changes, the rest as it is. A
 * discovered card's name and group stay "" (the discovered ones) unless the
 * user set them; description, icon and span go only when changed. */
export function tileEdit(t: HomeTile, p: TilePatch): TileEdit {
  const link = ownCard(t);
  let name = p.name !== undefined ? p.name.trim() : t.renamed || link ? t.name : "";
  if (link && !name) name = t.name;
  const category = p.category !== undefined ? p.category.trim() : t.custom_category || link ? t.category : "";
  const hidden = p.hidden ?? t.hidden;
  return {
    name,
    category,
    url: link ? (p.url ?? t.url) : undefined,
    hidden: !link && hidden === !!t.auto_hidden ? null : hidden,
    pinned: p.pinned ?? t.pinned,
    description: p.description,
    icon: p.icon,
    span: p.span,
    color: p.color,
    color_style: p.color_style,
    show: p.show,
  };
}

/** The card as the page draws it with the patch applied. */
export function applyTilePatch(t: HomeTile, p: TilePatch): HomeTile {
  const n: HomeTile = { ...t };
  if (p.name !== undefined) {
    if (p.name.trim()) (n.name = p.name.trim()), (n.renamed = true);
    else if (!ownCard(t)) (n.name = t.app_name || t.name), (n.renamed = false);
  }
  if (p.category !== undefined && p.category.trim()) (n.category = p.category.trim()), (n.custom_category = true);
  if (p.url !== undefined) n.url = p.url;
  if (p.hidden !== undefined) n.hidden = p.hidden;
  if (p.pinned !== undefined) n.pinned = p.pinned;
  if (p.description !== undefined) n.description = p.description;
  if (p.span !== undefined) n.span = p.span;
  if (p.color !== undefined) n.color = p.color;
  if (p.color_style !== undefined) n.color_style = p.color_style;
  if (p.show !== undefined) n.show = Object.keys(p.show).length ? p.show : undefined;
  if (p.icon !== undefined) {
    n.icon_choice = p.icon;
    if (p.iconURL) (n.icon = p.iconURL), (n.icon_dark = p.iconDark || p.iconURL);
  }
  return n;
}

/** Strips the patch's draw-only parts. */
export function sentPatch(p: TilePatch): TilePatch {
  const { iconURL: _u, iconDark: _d, ...rest } = p;
  void _u;
  void _d;
  return rest;
}

/** This browser's own choice for the addresses (the Hide IPs button), over the page's (decision 0104). */
export type AddressPref = "hidden" | "shown" | null;

/** Which lines a card shows (decision 0104): the card's own choice, else the page's. This browser's
 * Hide IPs hides every address, for a screenshot; its Show IPs reads the page as showing them, and a
 * card that hides its own address still does. */
export function cardLines(
  t: Pick<HomeTile, "show">,
  look: Pick<HomeLook, "show_address" | "show_device" | "show_guest" | "show_description">,
  addresses: AddressPref = null,
): Record<CardLine, boolean> {
  const page: Record<CardLine, boolean> = {
    address: addresses === null ? look.show_address : addresses === "shown",
    device: look.show_device,
    guest: look.show_guest,
    description: look.show_description,
  };
  const out = { ...page };
  for (const k of CARD_LINES) out[k] = t.show?.[k] ?? page[k];
  if (addresses === "hidden") out.address = false;
  return out;
}

/** The line under a card's name: its description, or its device's name in its place, each only when shown. */
export function cardSub(t: Pick<HomeTile, "description" | "device_name" | "name">, lines: Record<CardLine, boolean>): string {
  const device = t.device_name && t.device_name.toLowerCase() !== t.name.toLowerCase() ? t.device_name : "";
  return (lines.description && t.description) || (lines.device && device) || "";
}

/** A card's choice for one line set to v (undefined: back to the page's), as the whole choice the API takes. */
export function withLine(show: CardShow | undefined, k: CardLine, v: boolean | undefined): CardShow {
  const n: CardShow = { ...show };
  if (v === undefined) delete n[k];
  else n[k] = v;
  return n;
}

/** Whether this browser shows the addresses: its own choice, else the page's (decision 0104). */
export const addressesShown = (pref: AddressPref, page: boolean): boolean => (pref === null ? page : pref === "shown");

/** This browser's choice after Hide IPs / Show IPs. A click that brings it back to the page's setting
 * drops the choice, so the page decides again: the override lasts only while it differs. */
export function toggleAddresses(pref: AddressPref, page: boolean): AddressPref {
  const next = !addressesShown(pref, page);
  return next === page ? null : next ? "shown" : "hidden";
}

/** A saved choice the page already makes is forgotten: a browser that saved "hidden" before the page
 * setting existed keeps hiding them; one that saved "shown" had the default, and follows the page. */
export const settleAddresses = (pref: AddressPref, page: boolean): AddressPref =>
  pref !== null && (pref === "shown") === page ? null : pref;

/** A stored Hide IPs choice, read from what a browser holds. */
export const addressPref = (v: string | null): AddressPref => (v === "hidden" || v === "shown" ? v : null);
