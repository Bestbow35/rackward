// Export the port map (decision 0044): what is plugged in where, where each
// cable goes and how many there are.
import { api, type PortMapFormat } from "./api";
import { Icon, type IconName } from "./Icons";
import { Menu } from "./Menu";

export const portMapFormats: { format: PortMapFormat; icon: IconName; title: string; about: string }[] = [
  { format: "pdf", icon: "printer", title: "Document (PDF)", about: "Totals, every cable, then port by port" },
  { format: "csv", icon: "list", title: "Spreadsheet, a row per port", about: "CSV for Excel, Numbers or LibreOffice" },
  { format: "cables", icon: "cable", title: "Spreadsheet, a row per cable", about: "CSV: both ends, color, label, speed" },
];

/** The export button and its three formats. device: that device's ports only. */
export function PortMapMenu({ device, iconOnly = false, label = "Export port map" }: {
  device?: string;
  iconOnly?: boolean;
  label?: string;
}) {
  return (
    <Menu
      title={device ? "Export this device's port map" : "Export the port map: what is plugged in where"}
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
      <div className="dropdown-title">{device ? "This device's port map" : "Port map: the whole lab"}</div>
      {portMapFormats.map((f) => (
        <a key={f.format} role="menuitem" href={api.portMapURL(f.format, device)} download>
          <Icon name={f.icon} size={16} />
          <span>
            {f.title}
            <small>{f.about}</small>
          </span>
        </a>
      ))}
    </Menu>
  );
}
