// What is plugged in over USB, in the side panel and on the device page. Like Wi-Fi it isn't a cable.
import type { AttachedLink, HealthDTO } from "./api";
import { t } from "./i18n";
import { rich } from "./rich";
import { href } from "./route";

const printer = (health: HealthDTO[]) => health.find((h) => h.kind === "printer");

/** A USB printer: it is on a machine, or its machine isn't known yet (only a USB printer has printer health). */
export const usbPrinter = (id: string, attached: AttachedLink[] | undefined, health: HealthDTO[]) =>
  !!attached?.some((a) => a.device_id === id) || !!printer(health);

/** Whether something is known of this device over USB: it is a USB printer, or has one plugged into it. */
export const usbKnown = (id: string, attached: AttachedLink[] | undefined, health: HealthDTO[]) =>
  usbPrinter(id, attached, health) || !!attached?.some((a) => a.host_id === id);

/** onSelect: in the map's side panel a name selects that device; elsewhere it links to its page. */
export function Usb({ id, attached = [], health, onSelect }: { id: string; attached?: AttachedLink[]; health: HealthDTO[]; onSelect?: (id: string) => void }) {
  const name = (to: string, label: string) =>
    onSelect ? (
      <button className="linklike" onClick={() => onSelect(to)}>
        {label}
      </button>
    ) : (
      <a href={href({ page: "device", id: to })}>{label}</a>
    );
  const mine = attached.find((a) => a.device_id === id);
  const on = attached.filter((a) => a.host_id === id);
  const lost = mine ? undefined : printer(health);
  const server = typeof lost?.detail?.server === "string" ? lost.detail.server : "";
  return (
    <>
      {mine && <p>{rich("USB, on {name}", { name: name(mine.host_id, mine.host_name) })}</p>}
      {lost && <p>{server ? t("On USB, but its machine isn't known yet ({address})", { address: server }) : t("On USB, but its machine isn't known yet")}</p>}
      {on.length > 0 && (
        <>
          <h4>{t("USB devices")}</h4>
          <ul className="plain">
            {on.map((a) => (
              <li key={a.device_id}>{name(a.device_id, a.device_name)}</li>
            ))}
          </ul>
        </>
      )}
    </>
  );
}
