// Layout presets for Home (decision 0104). A preset only sets existing page settings at once: the card size, the
// lines under a card's name, live figures, and latency and uptime. It isn't a mode: nothing remembers it, Home as
// YAML holds only the settings it set, and it never moves, hides or removes cards or groups. A card that chose its
// own lines keeps them.
import type { HomeLook } from "./api";
import { t } from "./i18n";

/** The settings a preset sets; every other one stays as it is. */
export const PRESET_KEYS = ["card_size", "show_address", "show_device", "show_guest", "show_description", "live", "stats"] as const;
type PresetKey = (typeof PRESET_KEYS)[number];

export interface Preset {
  name: "compact" | "comfortable" | "wall";
  label: string;
  about: string;
  look: Pick<HomeLook, PresetKey>;
}

export const PRESETS: Preset[] = [
  {
    name: "compact",
    label: t("Compact"),
    about: t("Small cards with just their names and status: as much as possible on one screen"),
    look: { card_size: "sm", show_address: false, show_device: false, show_guest: false, show_description: false, live: false, stats: false },
  },
  {
    name: "comfortable",
    label: t("Comfortable"),
    about: t("Rackward's usual cards, with every line and figure"),
    look: { card_size: "", show_address: true, show_device: true, show_guest: true, show_description: true, live: true, stats: true },
  },
  {
    name: "wall",
    label: t("Wall display"),
    about: t("Large cards with descriptions and live figures, readable from across a room; no addresses or latency"),
    look: { card_size: "lg", show_address: false, show_device: false, show_guest: false, show_description: true, live: true, stats: false },
  },
];

/** The look with a preset's settings laid over it. */
export function applyPreset(l: HomeLook, name: Preset["name"]): HomeLook {
  const p = PRESETS.find((x) => x.name === name);
  return p ? { ...l, ...p.look } : l;
}

/** The preset the look matches, or null when its settings are a mix of their own. */
export function presetOf(l: HomeLook): Preset["name"] | null {
  return PRESETS.find((p) => PRESET_KEYS.every((k) => (l[k] ?? "") === p.look[k]))?.name ?? null;
}
