// Being told again about a problem that is still there, and saying that you know about it (decision 0173).
import { useEffect, useRef, useState } from "react";
import { api, HttpError, type IncidentDTO } from "./api";
import { language, t } from "./i18n";
import { rich } from "./rich";
import { Icon } from "./Icons";
import { every, EVERY, fromHours } from "./howOften";
import { forAdmins } from "./role";
import { timeAgo } from "./time";

/** How often, as a list with room for any other number of hours. onChange only gets what the server takes. */
export function RemindPick({ value, label, onChange }: { value?: number; label: string; onChange: (s: number) => void }) {
  const own = value !== undefined && !EVERY.includes(value);
  const [custom, setCustom] = useState(own);
  const [hours, setHours] = useState(own ? String(value / 3600) : "12");
  const typed = fromHours(hours);
  return (
    <span className="rm-pick">
      <select
        aria-label={label}
        value={custom ? "custom" : (value ?? "")}
        onChange={(e) => {
          const c = e.target.value === "custom";
          setCustom(c);
          if (!c) onChange(Number(e.target.value));
        }}
      >
        {value === undefined && <option value="">{t("different for each")}</option>}
        {EVERY.map((s) => {
          const label = every(s);
          return <option key={s} value={s}>{label.charAt(0).toLocaleUpperCase(language) + label.slice(1)}</option>;
        })}
        <option value="custom">{t("Other…")}</option>
      </select>
      {custom && (
        <span className="rm-own">
          {rich("every {hours} hours", {
            hours: <input inputMode="decimal" size={4} value={hours} aria-label={t("Hours between reminders")} aria-invalid={typed === undefined} onChange={(e) => setHours(e.target.value)} />,
          })}
          <button type="button" disabled={typed === undefined || typed === value} onClick={() => typed !== undefined && onChange(typed)}>
            {t("Set")}
          </button>
          {typed === undefined && <span className="warn-text small">{t("1 to 720 hours")}</span>}
        </span>
      )}
    </span>
  );
}

/** The small clock beside a switch or a category: says how often it reminds, and changes it. value undefined: they differ. */
export function RemindMenu({ value, what, onChange }: { value?: number; what: string; onChange: (s: number) => void }) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);
  const quiet = value === 0;
  return (
    <span className="ac-to" ref={box}>
      <button
        type="button"
        className={quiet ? "ac-to-quiet" : "linklike small"}
        aria-expanded={open}
        aria-label={value === undefined
          ? t("Reminders for {what}: they differ", { what })
          : t("Reminders for {what}: {frequency}", { what, frequency: every(value) })}
        title={quiet ? t("Remind me while it lasts") : t("Reminders while it lasts")}
        onClick={() => setOpen(!open)}
      >
        <Icon name="clock" size={quiet ? 14 : 12} />
        {!quiet && <span className="rm-say"> {value === undefined ? t("reminders differ") : every(value)}</span>}
      </button>
      {open && (
        <span className="ac-to-menu rm-menu" role="group" aria-label={t("Reminders: {what}", { what })}>
          <strong>{t("Remind me while it lasts")}</strong>
          <RemindPick value={value} label={t("How often")} onChange={onChange} />
          <span className="muted small">{t("Until it is over, or somebody acknowledges the alert.")}</span>
        </span>
      )}
    </span>
  );
}

export function ackText(i: IncidentDTO): string {
  if (!i.acked_at) return "";
  const when = timeAgo(i.acked_at);
  return i.acked_by ? t("acknowledged by {name} {when}", { name: i.acked_by, when }) : t("acknowledged {when}", { when });
}

/** "I know about it": no more reminders, nothing else changes. */
export const AckButton = forAdmins(Ack);
function Ack({ i, onChanged, explain }: { i: IncidentDTO; onChanged: () => void; explain?: boolean }) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  if (i.notice || i.state === "resolved") return null;
  const acked = !!i.acked_at;
  return (
    <span className={explain ? "rm-ack rm-explain" : "rm-ack"}>
      <button
        type="button"
        className="al-fix-btn"
        disabled={busy}
        title={acked ? t("Remind me about it again") : t("I know about it: no more reminders")}
        onClick={() => {
          setBusy(true);
          setErr("");
          api
            .ackAlert(i.id, !acked)
            .then(onChanged)
            .catch((e) => setErr(e instanceof HttpError ? e.message : t("Could not save it.")))
            .finally(() => setBusy(false));
        }}
      >
        {acked ? t("Undo acknowledge") : t("Acknowledge")}
      </button>
      {explain && (
        <span className="muted small">
          {" "}
          {acked
            ? t("No reminders. It stays here, and you still hear when it gets worse or is over.")
            : t("Stops the reminders about it. It stays here, and you still hear when it gets worse or is over.")}
        </span>
      )}
      {err && <span className="error small"> {err}</span>}
    </span>
  );
}
