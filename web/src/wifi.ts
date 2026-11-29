// How a Wi-Fi connection reads (decision 0045), the same on the map, its side
// panel and a device's page.
import type { WirelessLink } from "./api";

export const bandText = (w: WirelessLink) => (w.band ? `${w.band} GHz` : "Wi-Fi");

/** The floor plan's heat colors, by how well the access point hears the device. */
export function signalColor(quality: string): string {
  const level = { excellent: "excellent", good: "good", fair: "fair", weak: "weak" }[quality] ?? "none";
  return `var(--heat-${level})`;
}

/** "5 GHz · channel 40 · -58 dBm (good)" */
export function wifiText(w: WirelessLink): string {
  return [bandText(w), w.channel ? `channel ${w.channel}` : "", `${w.signal_dbm} dBm (${w.quality})`].filter(Boolean).join(" · ");
}

/** The controller's rates to and from the device, "" when it gives none. */
export function rateText(w: WirelessLink): string {
  const m = (v?: number) => (v ? `${Math.round(v)}` : "?");
  return w.tx_mbps || w.rx_mbps ? `${m(w.tx_mbps)} / ${m(w.rx_mbps)} Mbit/s to / from it` : "";
}
