// A device's status as the map, the racks and the panels show it. No React here: mapLens.ts and its tests use it.
import type { NoData, TopoNode } from "./api";
import { sinceText } from "./time";

export type NodeStatus = "up" | "down" | "unknown" | "nodata" | "gone";

/** How a device is drawn. nodata: its source stopped answering, so what it said last may be wrong (decision 0115). */
export function statusOf(d: Pick<TopoNode, "present" | "status" | "no_data">): NodeStatus {
  if (!d.present) return "gone";
  if (d.status === "down") return "down";
  return d.no_data ? "nodata" : d.status;
}

export const statusText: Record<NodeStatus, string> = { up: "up", down: "down", unknown: "status unknown", nodata: "no data", gone: "gone" };

/** "no data since 14:05: unifi doesn't answer", "" while its source answers. */
export function noDataText(n: { no_data?: NoData }): string {
  return n.no_data ? `no data since ${sinceText(n.no_data.since)}: ${n.no_data.source} doesn't answer` : "";
}
