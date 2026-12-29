// "Fine as it is" on a health problem (decision 0190), with a comment: a share on a NAS that is on once a week. It counts
// again when something else goes wrong with it, or it gets worse.
import { useState } from "react";
import { api, HttpError, type HealthDTO } from "./api";
import { forAdmins } from "./role";
import { timeAgo } from "./time";

const inTrouble = (h: Pick<HealthDTO, "status">) => h.status === "warning" || h.status === "degraded";
/** Backups have an ignore of their own, and a UPS on battery is never meant to be (diff.CanAccept). */
export const canAccept = (h: Pick<HealthDTO, "status" | "kind">) => inTrouble(h) && !["backup", "ups", "battery"].includes(h.kind);

/** What was said about it, for everyone. */
export function AcceptedNote({ h }: { h: HealthDTO }) {
  const a = h.accepted;
  if (!a) return null;
  return (
    <div className={a.lapsed ? "warn-text" : "muted"}>
      {a.lapsed ? "Said to be fine as it was, but this is something else, or worse. " : h.was ? "Fine as it is. " : "Well now. When it is as before again, that is fine. "}
      {a.note && <>“{a.note}” </>}
      <span className="muted">
        {timeAgo(a.at)}
        {a.by && ` by ${a.by}`}
      </span>
    </div>
  );
}

export const AcceptHealth = forAdmins(Accept);
function Accept({ h, onChanged }: { h: HealthDTO; onChanged: () => void }) {
  const [open, setOpen] = useState(false);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const said = !!h.accepted && !h.accepted.lapsed;
  if (!said && !canAccept(h)) return null;
  if (!open)
    return (
      <button type="button" className="linklike small" aria-label={`${said ? "Change what you said about" : "Fine as it is"}: ${h.name}`} onClick={() => (setNote(h.accepted?.note ?? ""), setErr(""), setOpen(true))}>
        {said ? "Change" : "Fine as it is…"}
      </button>
    );
  const save = (on: boolean) => {
    setBusy(true);
    api
      .acceptHealth(h, on, on ? note.trim() : "")
      .then(() => (setOpen(false), setBusy(false), onChanged()))
      .catch((e) => (setErr(e instanceof HttpError ? e.message : "Could not save it."), setBusy(false)));
  };
  return (
    <form className="ex-accept" onSubmit={(e) => (e.preventDefault(), save(true))}>
      <label className="grow">
        <span>
          Why is it fine? <span className="muted">(optional)</span>
        </span>
        <input value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} autoFocus placeholder="The backup NAS is on once a week" />
      </label>
      <button className="primary" disabled={busy}>
        {said ? "Save" : "Fine as it is"}
      </button>
      {said && (
        <button type="button" disabled={busy} onClick={() => save(false)}>
          Not fine any more
        </button>
      )}
      <button type="button" disabled={busy} onClick={() => setOpen(false)}>
        Cancel
      </button>
      <p className="muted small">It isn't counted as a problem and sends no alert, also when it comes and goes. If something else goes wrong with it, or it gets worse, it counts again.</p>
      {err && <p className="error small">{err}</p>}
    </form>
  );
}

/** The same in an open alert about health items. */
export const AcceptHealthAlert = forAdmins(InAlert);
function InAlert({ keys, health, onChanged }: { keys: string[]; health?: HealthDTO[]; onChanged: () => void }) {
  const [saved, setSaved] = useState(false);
  const items = (health ?? []).filter((h) => canAccept(h) && keys.includes(`health:${h.device_id}/${h.kind}/${h.name}`));
  if (items.length === 0 && !saved) return null;
  return (
    <section className="al-fix">
      <h4>Meant to be like this?</h4>
      {saved && <p className="small">Saved. This alert closes by itself in a moment.</p>}
      {!saved &&
        items.map((h) => (
          <div key={`${h.device_id}/${h.kind}/${h.name}`} className="small">
            <strong>{h.name}</strong> on {h.device_name}: <AcceptHealth h={h} onChanged={() => (setSaved(true), onChanged())} />
          </div>
        ))}
    </section>
  );
}
