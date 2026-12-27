// "Fine when it's off" (decision 0141): a VM or container that may be off. On its own page a switch, on the alert about
// guests that stopped a button for all of them.
import { useState } from "react";
import { api, HttpError, type AlertDTO, type DeviceDTO } from "./api";
import { Toggle } from "./HomeDrawer";
import { forAdmins } from "./role";

const why = "No alert when it stops, and its checks rest until it runs again.";

export const FineOffSwitch = forAdmins(Switch);
function Switch({ d, onChanged }: { d: DeviceDTO; onChanged: () => void }) {
  const [err, setErr] = useState("");
  if (!d.guest_kind) return null;
  return (
    <div className="fine-off">
      <Toggle
        checked={!!d.fine_off}
        onChange={(v) => {
          setErr("");
          api
            .fineOff([d.id], v)
            .then(onChanged)
            .catch((e) => setErr(e instanceof HttpError ? e.message : "Could not save it."));
        }}
      >
        Fine when it's off
      </Toggle>
      <p className="muted small">{why}</p>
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
function ForAll({ alerts }: { alerts: AlertDTO[] }) {
  const [state, setState] = useState<"" | "busy" | "done">("");
  const [err, setErr] = useState("");
  const ids = stoppedGuests(alerts);
  if (ids.length === 0 && state !== "done") return null;
  const them = ids.length === 1;
  return (
    <section className="al-fix">
      <h4>Off on purpose?</h4>
      {state === "done" ? (
        <p className="small">Saved. This alert closes by itself in a moment.</p>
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
                .catch((e) => (setErr(e instanceof HttpError ? e.message : "Could not save it."), setState("")));
            }}
          >
            {them ? "Fine when it's off" : `Fine when these ${ids.length} are off`}
          </button>{" "}
          <span className="muted">
            No more alerts about {them ? "it" : "them"} for being off. You can change it on {them ? "its page" : "each one's page"}.
          </span>
        </p>
      )}
      {err && <p className="error small">{err}</p>}
    </section>
  );
}
