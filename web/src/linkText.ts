// How a cable was found, in words: the side panel, the port panel and the device page say it the same way.
import type { LinkSource } from "./api";
import { t } from "./i18n";

export const sourceName: Record<LinkSource, string> = { lldp: "LLDP", lacp: "LACP", fdb: t("MAC table"), manual: t("added by hand") };
export const sourceHelp: Record<LinkSource, string> = {
  lldp: t("Found by LLDP: the devices announce themselves to each other"),
  lacp: t("Worked out from a LACP bond"),
  fdb: t("Worked out from a switch's MAC address table"),
  manual: t("Added by hand"),
};
