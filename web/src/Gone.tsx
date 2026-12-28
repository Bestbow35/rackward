// "I removed it" (decision 0162): a device no source sees any more leaves the inventory when the user says so. On its own page, and on
// the alert about what disappeared.
import { useState } from "react";
import { api, HttpError, type AlertDTO, type DeviceDTO } from "./api";
import { Confirm } from "./ManualTools";
import { forAdmins } from "./role";

const GOES = "Its services with their checks, its cables and its place in a rack go too. Its history, notes and asset record stay. If a source sees it again, it comes back.";

/** The devices an open alert says are gone. */
export function goneDevices(alerts: AlertDTO[]): string[] {
  const ids = alerts.filter((a) => a.kind === "device_gone" && !a.recovered_at && a.state !== "dropped" && a.subject.startsWith("device:"));
  return [...new Set(ids.map((a) => a.subject.slice(7)))];
}

/** On the page of a device that is gone. */
export const RemoveGone = forAdmins(function RemoveGone({ d, onRemoved }: { d: DeviceDTO; onRemoved: () => void }) {
  const [asking, setAsking] = useState(false);
  if (d.present || d.source === "manual") return null;
  return (
    <div className="fine-off">
      <p className="muted small">No source sees it any more. If you removed it, take it out of Rackward too.</p>
      <button type="button" onClick={() => setAsking(true)}>
        I removed it…
      </button>
      {asking && <Confirm title={`Remove ${d.name}?`} text={GOES} action="Remove" onYes={() => api.removeDevice(d.id).then(onRemoved)} onClose={() => setAsking(false)} />}
    </div>
  );
});

const SHOWN = 8;

/** On the alert: for everything in it that is still gone. */
export const GoneButton = forAdmins(function GoneButton({ alerts, devices }: { alerts: AlertDTO[]; devices?: DeviceDTO[] }) {
  const [asking, setAsking] = useState(false);
  const [done, setDone] = useState(false);
  const ids = goneDevices(alerts);
  const gone = (devices ?? []).filter((d) => ids.includes(d.id) && !d.present && d.source !== "manual");
  if (done)
    return (
      <section className="al-fix">
        <h4>Removed on purpose?</h4>
        <p className="small">Removed. This alert closes by itself in a moment.</p>
      </section>
    );
  if (gone.length === 0) return null;
  const one = gone.length === 1;
  const names = gone.slice(0, SHOWN).map((d) => d.name).join(", ") + (gone.length > SHOWN ? ` and ${gone.length - SHOWN} more` : "");
  const removeAll = async () => {
    for (const d of gone)
      await api.removeDevice(d.id).catch((e: unknown) => {
        if (!(e instanceof HttpError && e.status === 404)) throw e; // removed already
      });
    setDone(true);
  };
  return (
    <section className="al-fix">
      <h4>Removed on purpose?</h4>
      <p className="small">
        <button type="button" onClick={() => setAsking(true)}>
          {one ? "I removed it…" : `I removed these ${gone.length}…`}
        </button>{" "}
        <span className="muted">Takes {one ? "it" : "them"} out of Rackward and closes this alert.</span>
      </p>
      {asking && (
        <Confirm
          title={one ? `Remove ${names}?` : `Remove ${gone.length} devices?`}
          text={one ? GOES : `${names}. ${GOES.replaceAll("Its", "Their").replaceAll("its", "their").replace("sees it again", "sees one again")}`}
          action="Remove"
          onYes={removeAll}
          onClose={() => setAsking(false)}
        />
      )}
    </section>
  );
});
