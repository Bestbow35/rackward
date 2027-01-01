// "Fine when it's off" (decisions 0141, 0190): a VM, container or machine that may be off, such as a NAS for backups. On its
// own page a switch, on the alert about it a button (for all the guests that stopped).
import { useState } from "react";
import { t, tn } from "./i18n";
import { api, HttpError, type AlertDTO, type DeviceDTO } from "./api";
import { Toggle } from "./HomeDrawer";
import { forAdmins } from "./role";

const why = t("No alert when it stops, and its checks rest until it runs again.");
const whyMachine = t("No alert when it's switched off, for it, what runs on it or its cable. Rackward keeps looking, so it notices when it's back. A share of it on another server has its own \"Fine as it is\" under Health.");

/** Not what the network hangs on (diff.CanBeOff). */
export const canBeOff = (d: Pick<DeviceDTO, "kind" | "guest_kind">) => !!d.guest_kind || !["router", "switch", "ap", "unmanaged"].includes(d.kind);

export const FineOffSwitch = forAdmins(Switch);
function Switch({ d, onChanged }: { d: DeviceDTO; onChanged: () => void }) {
  const [err, setErr] = useState("");
  if (!canBeOff(d)) return null;
  return (
    <div className="fine-off">
      <Toggle
        checked={!!d.fine_off}
        onChange={(v) => {
          setErr("");
          api
            .fineOff([d.id], v)
            .then(onChanged)
            .catch((e) => setErr(e instanceof HttpError ? e.message : t("Could not save it.")));
        }}
      >
        {t("Fine when it's off")}
      </Toggle>
      <p className="muted small">{d.guest_kind ? why : whyMachine}</p>
      {err && <p className="error small">{err}</p>}
    </div>
  );
}

/** The guests an open alert says stopped. */
export function stoppedGuests(alerts: AlertDTO[]): string[] {
  const ids = alerts.filter((a) => a.kind === "guest_stopped" && !a.recovered_at && a.state !== "dropped" && a.subject.startsWith("device:"));
  return [...new Set(ids.map((a) => a.subject.slice(7)))];
}

export const FineOffButton = forAdmins(ForAll);
function ForAll({ alerts, about }: { alerts: AlertDTO[]; about?: DeviceDTO }) {
  const [state, setState] = useState<"" | "busy" | "done">("");
  const [err, setErr] = useState("");
  const ids = [...new Set([...stoppedGuests(alerts), ...(about && !about.guest_kind && canBeOff(about) ? [about.id] : [])])];
  if (ids.length === 0 && state !== "done") return null;
  const them = ids.length === 1;
  return (
    <section className="al-fix">
      <h4>{t("Off on purpose?")}</h4>
      {state === "done" ? (
        <p className="small">{t("Saved. This alert closes by itself in a moment.")}</p>
      ) : (
        <p className="small">
          <button
            type="button"
            disabled={state === "busy"}
            onClick={() => {
              setState("busy");
              setErr("");
              api
                .fineOff(ids, true)
                .then(() => setState("done"))
                .catch((e) => (setErr(e instanceof HttpError ? e.message : t("Could not save it.")), setState("")));
            }}
          >
            {tn(ids.length, "Fine when it's off", "Fine when these {n} are off")}
          </button>{" "}
          <span className="muted">
            {them ? t("No more alerts about it for being off. You can change it on its page.") : t("No more alerts about them for being off. You can change it on each one's page.")}
          </span>
        </p>
      )}
      {err && <p className="error small">{err}</p>}
    </section>
  );
}
