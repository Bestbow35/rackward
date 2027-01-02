import type { DeviceDetail } from "./api";
import { hostName } from "./bmc";
import { href } from "./route";
import { t } from "./i18n";

// Keep a legacy rack item reachable for inspection and removal. A controller
// or guest without an item leads to its host, never to the mounting form.
export function RackPlacement({ device: d, where, edits }: {
  device: Pick<DeviceDetail, "id" | "bmc_of" | "guest_kind" | "parent_id" | "parent_name">;
  where: string | null;
  edits: boolean;
}) {
  if (where) return <a href={href({ page: "racks", device: d.id })}>{where}</a>;
  const host = d.bmc_of;
  if (host?.item_id) return <a href={href({ page: "racks", item: host.item_id })}>{hostName(host)}</a>;
  if (host || d.guest_kind) {
    const id = host?.device_id ?? d.parent_id;
    const label = host ? hostName(host) : d.parent_name || t("Server");
    return id ? <a href={href({ page: "device", id })}>{label}</a> : d.parent_name || "—";
  }
  return edits ? <a href={href({ page: "racks", mount: d.id })}>{t("Not in a rack or a room — place it")}</a> : <>{t("Not in a rack or a room")}</>;
}

// Rack edits, autosave and the controller picker can all surface placement errors.
// Keep any other message from the server intact.
export function placementMessage(message: string): string {
  const clash = /^panel ID ([A-Z]{1,2}) is already in use in this rack$/.exec(message);
  if (clash) return panelConflict(clash[1]!);
  switch (message) {
    case "panel ID must be one or two letters (A-Z)":
      return t("Use one or two letters (A–Z) or leave the panel ID blank.");
    case "only patch panels can have a panel ID":
      return t("Only patch panels can have a panel ID.");
    case "mount the host instead of its guest":
      return t("mount the host instead of its guest");
    case "mount the server instead of its management controller":
      return t("mount the server instead of its management controller");
    case "unlink this device from its rack item before making it a management controller":
      return t("unlink this device from its rack item before making it a management controller");
    default:
      return message;
  }
}

export function panelConflict(id: string): string {
  return t("Panel ID {id} is already in use in this rack. Choose another or leave it blank.", { id });
}
