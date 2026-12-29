// Export the port map (decision 0044): what is plugged in where, where each
// cable goes and how many there are.
import { t } from "./i18n";
import { api, type PortMapFormat } from "./api";
import { Icon, type IconName } from "./Icons";
import { Menu } from "./Menu";
import { useCanEdit } from "./role";

export const portMapFormats: { format: PortMapFormat; icon: IconName; title: string; about: string }[] = [
  { format: "pdf", icon: "printer", title: t("Document (PDF)"), about: t("Totals, every cable, then port by port") },
  { format: "csv", icon: "list", title: t("Spreadsheet, a row per port"), about: t("CSV for Excel, Numbers or LibreOffice") },
  { format: "cables", icon: "cable", title: t("Spreadsheet, a row per cable"), about: t("CSV: both ends, color, label, speed") },
];

/** The device inventory (M30): one row per device, where it is and what it's plugged into. */
export const deviceExportFormats: { format: "csv" | "md"; icon: IconName; title: string; about: string }[] = [
  { format: "csv", icon: "list", title: t("Devices, a row each (CSV)"), about: t("Name, model, serial, addresses, rack, floor, switch port") },
  { format: "md", icon: "book", title: t("Devices as Markdown"), about: t("The same table, for notes or a wiki") },
];

/** The export button and its three formats. device: that device's ports only.
 *  inventory: the device inventory too (the map's button). */
export function PortMapMenu({ device, iconOnly = false, inventory = false, label = t("Export port map") }: {
  device?: string;
  iconOnly?: boolean;
  inventory?: boolean;
  label?: string;
}) {
  const edits = useCanEdit(); // the inventory is open to a view-only user, the port map isn't
  if (!edits && !inventory) return null;
  return (
    <Menu
      title={!edits ? t("Export the device inventory") : device ? t("Export this device's port map") : inventory ? t("Export the port map or the device inventory") : t("Export the port map: what is plugged in where")}
      className={iconOnly ? "icon-btn ghost" : ""}
      label={
        iconOnly ? (
          <Icon name="download" />
        ) : (
          <>
            <Icon name="download" size={16} /> {label} <Icon name="chevronDown" size={14} />
          </>
        )
      }
    >
      {edits && <div className="dropdown-title">{device ? t("This device's port map") : t("Port map: the whole lab")}</div>}
      {edits && portMapFormats.map((f) => (
        <a key={f.format} role="menuitem" href={api.portMapURL(f.format, device)} download>
          <Icon name={f.icon} size={16} />
          <span>
            {f.title}
            <small>{f.about}</small>
          </span>
        </a>
      ))}
      {inventory && (
        <>
          <div className="dropdown-title">{t("Device inventory")}</div>
          {deviceExportFormats.map((f) => (
            <a key={f.format} role="menuitem" href={api.deviceExportURL(f.format)} download>
              <Icon name={f.icon} size={16} />
              <span>
                {f.title}
                <small>{f.about}</small>
              </span>
            </a>
          ))}
        </>
      )}
    </Menu>
  );
}
