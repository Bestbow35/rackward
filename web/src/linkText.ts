// How a cable was found, in words: the side panel, the port panel and the device page say it the same way.
import type { LinkSource } from "./api";

export const sourceName: Record<LinkSource, string> = { lldp: "LLDP", lacp: "LACP", fdb: "MAC table", manual: "added by hand" };
export const sourceHelp: Record<LinkSource, string> = {
  lldp: "Found by LLDP: the devices announce themselves to each other",
  lacp: "Worked out from a LACP bond",
  fdb: "Worked out from a switch's MAC address table",
  manual: "Added by hand",
};
