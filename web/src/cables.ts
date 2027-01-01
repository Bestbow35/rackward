// Rack cable looks (decision 0019): the physical colors a patch cord can
// have, and the "speed & type" scheme: color by link speed, line by medium.

import { t } from "./i18n";

export type Media = "" | "copper" | "fiber" | "dac";

/** Patch cord colors (the server's list) as drawn. */
export const cableHex: Record<string, string> = {
  blue: "#2f7de1",
  yellow: "#f2c230",
  green: "#2fa84f",
  red: "#d93a3a",
  orange: "#f07f1d",
  purple: "#8a4fd6",
  pink: "#ef6fb0",
  aqua: "#2bc3c9",
  white: "#e9ecef",
  grey: "#8a929c",
  black: "#25282d",
};

/** The same colors in words. */
export const colorNames: Record<string, string> = {
  blue: t("blue"), yellow: t("yellow"), green: t("green"), red: t("red"), orange: t("orange"), purple: t("purple"),
  pink: t("pink"), aqua: t("aqua"), white: t("white"), grey: t("grey"), black: t("black"),
};

export const UNKNOWN_SPEED = "#8a929c";

/** Speed bands, slowest first: the color for "up to max Mbit/s". */
export const speedBands: { max: number; label: string; color: string }[] = [
  { max: 100, label: "≤ 100M", color: "#b39a6b" },
  { max: 1000, label: "1G", color: "#2f7de1" },
  { max: 2500, label: "2.5G", color: "#22b8c4" },
  { max: 5000, label: "5G", color: "#2fa84f" },
  { max: 10000, label: "10G", color: "#f07f1d" },
  { max: Infinity, label: "25G+", color: "#b05ce8" },
];

export function speedColor(mbps: number): string {
  if (!mbps) return UNKNOWN_SPEED;
  return speedBands.find((b) => mbps <= b.max)!.color;
}

export const mediaNames: Record<Exclude<Media, "">, string> = { copper: t("Copper (RJ45)"), fiber: t("Fiber"), dac: "DAC / twinax" };
/** In a line about a cable: "1G copper". */
export const mediaWords: Record<string, string> = { copper: t("copper"), fiber: t("fiber"), dac: "DAC" };

/** Speeds offered when describing a cable by hand (0 = from the live link). */
export const speedChoices = [0, 100, 1000, 2500, 5000, 10000, 25000, 40000, 100000];

export function speedText(mbps: number): string {
  if (!mbps) return t("auto");
  return mbps >= 1000 ? `${mbps / 1000}G` : `${mbps}M`;
}

/** A cable's medium when nobody said: SFP ports carry fiber, the rest copper. */
export function guessMedia(portKind: string | undefined, key: string): Media {
  if (/^s\d+$/.test(key)) return "fiber";
  if (portKind && !/rj45|ethernet|^$/i.test(portKind)) return "fiber";
  return "copper";
}
