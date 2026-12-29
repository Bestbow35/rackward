// A device's status as the map, the racks and the panels show it. No React here: mapLens.ts and its tests use it.
import type { NoData, TopoNode } from "./api";
import { t, tc } from "./i18n";
import { sinceText } from "./time";

export type NodeStatus = "up" | "down" | "unknown" | "nodata" | "gone";

/** How a device is drawn. nodata: its source stopped answering, so what it said last may be wrong (decision 0115). */
export function statusOf(d: Pick<TopoNode, "present" | "status" | "no_data">): NodeStatus {
  if (!d.present) return "gone";
  if (d.status === "down") return "down";
  return d.no_data ? "nodata" : d.status;
}

export const statusText: Record<NodeStatus, string> = { up: tc("status", "up"), down: tc("status", "down"), unknown: t("status unknown"), nodata: t("no data"), gone: tc("status", "gone") };

/** One word for a status, where the line already says whose: "up", "down", "unknown". */
export const statusWord = (s: string): string => (s === "unknown" ? tc("status", "unknown") : (statusText[s as NodeStatus] ?? s));

const healthWords: Record<string, string> = { ok: tc("health", "ok"), warning: tc("health", "warning"), degraded: tc("health", "degraded"), unknown: tc("health", "unknown") };
/** "ok", "warning" or "degraded", as a health source says it. */
export const healthWord = (s: string): string => healthWords[s] ?? s;

/** "no data since 14:05: unifi doesn't answer", "" while its source answers. */
export function noDataText(n: { no_data?: NoData }): string {
  return n.no_data ? t("no data since {when}: {name} doesn't answer", { when: sinceText(n.no_data.since), name: n.no_data.source }) : "";
}
