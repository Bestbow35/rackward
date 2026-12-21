// Home's edits as data (decision 0073): a change to a card is a patch, drawn on
// the page at once and sent a moment later as the whole TileEdit the API takes.
import type { CardColorStyle, HomeTile, TileEdit } from "./api";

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
  /** A picked bundled icon's addresses, drawn before the page reloads (not sent). */
  iconURL?: string;
  iconDark?: string;
}

/** Added by hand: a link, or a card that only holds widgets (decision 0101). */
export const ownCard = (t: Pick<HomeTile, "kind">) => t.kind === "link" || t.kind === "card";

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
