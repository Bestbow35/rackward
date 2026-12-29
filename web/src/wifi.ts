// How a Wi-Fi connection reads (decision 0045), the same on the map, its side
// panel and a device's page.
import type { WirelessLink } from "./api";
import { t, tc } from "./i18n";

export const bandText = (w: WirelessLink) => (w.band ? `${w.band} GHz` : t("Wi-Fi"));

/** The floor plan's heat colors, by how well the access point hears the device; plain when nothing measured it. */
export function signalColor(quality?: string): string {
  if (!quality) return "var(--muted)";
  const level = { excellent: "excellent", good: "good", fair: "fair", weak: "weak" }[quality] ?? "none";
  return `var(--heat-${level})`;
}

const qualityWords: Record<string, string> = {
  excellent: tc("signal", "excellent"), good: tc("signal", "good"), fair: tc("signal", "fair"), weak: tc("signal", "weak"), "very weak": tc("signal", "very weak"),
};
/** How good a signal is, in a word; "" when nothing measured it. */
export const qualityText = (quality?: string): string => (quality ? (qualityWords[quality] ?? quality) : "");

/** "-58 dBm", "" when nothing measured it (said by hand, or a source that doesn't tell). */
export const signalText = (w: WirelessLink) => (w.signal_dbm ? `${w.signal_dbm} dBm` : "");

/** Where it comes from, for a connection without a signal. */
export const originText = (w: WirelessLink) => (w.by_hand ? t("added by hand") : "");

/** "5 GHz · channel 40 · -58 dBm (good)" */
export function wifiText(w: WirelessLink): string {
  return [w.band ? bandText(w) : "", w.channel ? t("channel {n}", { n: w.channel }) : "", w.signal_dbm ? `${signalText(w)} (${qualityText(w.quality)})` : "", originText(w)].filter(Boolean).join(" · ") || t("signal not reported");
}

/** The controller's rates to and from the device, "" when it gives none. */
export function rateText(w: WirelessLink): string {
  const m = (v?: number) => (v ? `${Math.round(v)}` : "?");
  return w.tx_mbps || w.rx_mbps ? t("{down} / {up} Mbit/s to / from it", { down: m(w.tx_mbps), up: m(w.rx_mbps) }) : "";
}
