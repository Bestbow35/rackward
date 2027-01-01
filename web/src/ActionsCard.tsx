// Opt-in actions (M26, decisions 0023, 0042): nothing shows unless config.yaml
// turns an action on for this target. Every one is confirmed, with what will
// happen and what goes down with it; a dangerous one needs the target's name.
import { t } from "./i18n";
import { rich } from "./rich";
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { api, type Action } from "./api";
import { useImpact } from "./ImpactCard";
import { Modal } from "./ManualTools";
import { href } from "./route";
import { forAdmins } from "./role";

const keyOf = (a: Action) => `${a.kind}/${a.verb}/${a.arg ?? ""}`;

/** Kinds with one action per port or unit are picked from a list. */
const picked: Record<string, string> = { port_cycle: t("Power-cycle a port"), service_restart: t("Restart a service") };

export const ActionsCard = forAdmins(Actions);
function Actions({ subject, refresh, bare }: { subject: string; refresh?: string; bare?: boolean }) {
  const [list, setList] = useState<Action[]>([]);
  const [open, setOpen] = useState<Action | null>(null);
  const [done, setDone] = useState("");
  const [choice, setChoice] = useState<Record<string, string>>({});

  const load = useCallback(() => {
    api.actions(subject).then(setList, () => setList([]));
  }, [subject]);
  useEffect(load, [load, refresh]);
  useEffect(() => {
    setDone("");
    setOpen(null);
  }, [subject]);

  if (list.length === 0 && !done && !open) return null;
  const single = list.filter((a) => !(a.kind in picked));
  const groups = Object.keys(picked)
    .map((kind) => ({ kind, items: list.filter((a) => a.kind === kind) }))
    .filter((g) => g.items.length > 0);

  const body = (
    <>
      {single.length > 0 && (
        <div className="act-buttons">
          {single.map((a) => (
            <button key={keyOf(a)} className={a.dangerous ? "danger" : ""} onClick={() => setOpen(a)} title={a.via}>
              {a.label}
            </button>
          ))}
        </div>
      )}
      {groups.map((g) => {
        const sel = g.items.find((a) => keyOf(a) === choice[g.kind]) ?? g.items[0]!;
        return (
          <div className="act-pick" key={g.kind}>
            <select aria-label={picked[g.kind]} value={keyOf(sel)} onChange={(e) => setChoice({ ...choice, [g.kind]: e.target.value })}>
              {g.items.map((a) => (
                <option key={keyOf(a)} value={keyOf(a)}>
                  {a.label}
                </option>
              ))}
            </select>
            <button className={sel.dangerous ? "danger" : ""} onClick={() => setOpen(sel)}>
              {g.kind === "port_cycle" ? t("Power-cycle") : t("Restart")}
            </button>
          </div>
        );
      })}
      {done && (
        <p className="ok small" role="status">
          {done}{" "}
          <a href={href({ page: "logs" })}>
            {t("Logs")}
          </a>
        </p>
      )}
      {open && (
        <Confirm
          subject={subject}
          a={open}
          onClose={() => setOpen(null)}
          onDone={(msg) => {
            setOpen(null);
            setDone(msg);
            window.setTimeout(load, 3000);
          }}
        />
      )}
    </>
  );
  if (bare) return <div className="act-bare">{body}</div>;
  return (
    <section className="card act-card">
      <h3>{t("Actions")}</h3>
      {body}
    </section>
  );
}

export function Confirm({ subject, a, onClose, onDone, children }: {
  subject: string;
  a: Action;
  onClose: () => void;
  onDone: (msg: string) => void;
  children?: ReactNode; // what to know first
}) {
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const ready = !busy && (!a.dangerous || typed.trim() === a.target);
  // Closing while it runs would hide the outcome (the server runs it to the end either way).
  const close = useCallback(() => {
    if (!busy) onClose();
  }, [busy, onClose]);

  const run = (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    setBusy(true);
    setErr("");
    api.runAction({ subject, kind: a.kind, verb: a.verb, arg: a.arg, confirm: typed.trim() }).then(
      (r) => onDone(`${a.label}: ${r.message}.`),
      (x: Error) => {
        setBusy(false);
        setErr(x.message);
      },
    );
  };

  return (
    <Modal title={subject === "rackward" ? `${a.label}?` : `${a.label} — ${a.target}?`} onClose={close}>
      <form className="act-confirm" onSubmit={run}>
        {children}
        <p>{a.detail}</p>
        <p className="muted small">{t("Through {via}. Who did it is logged.", { via: a.via })}</p>
        {a.affects && a.affects.length > 0 && (
          <div className="act-blast">
            <h4>{t("What goes down with it")}</h4>
            {a.affects.map((id) => (
              <Blast key={id} id={id} />
            ))}
          </div>
        )}
        {a.dangerous && (
          <label className="field">
            <span className="field-label">
              {rich("Type {target} to confirm", { target: <strong>{a.target}</strong> })}
            </span>
            <input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} autoFocus />
          </label>
        )}
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <div className="form-actions">
          <button type="button" onClick={close} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="submit" className={a.dangerous ? "danger" : "primary"} disabled={!ready} autoFocus={!a.dangerous}>
            {busy ? t("Working…") : a.label}
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** One affected device's blast radius (M22), in a line or two. */
function Blast({ id }: { id: string }) {
  const im = useImpact(`device:${id}`);
  if (!im) return <p className="muted small">{t("Working it out…")}</p>;
  const names = (xs: string[]) => (xs.length > 8 ? t("{names} and {n} more", { names: xs.slice(0, 8).join(", "), n: xs.length - 8 }) : xs.join(", "));
  const devices = im.devices.map((d) => d.name);
  const services = im.services.map((v) => (v.device_name && v.device_name !== im.name ? `${v.name} (${v.device_name})` : v.name));
  return (
    <ul className="plain small">
      <li>
        <strong>{im.name}</strong>
        {devices.length + services.length + im.apps.length + im.domains.length === 0 && (
          <span className="muted"> — {t("nothing else depends on it, as far as Rackward can see")}</span>
        )}
      </li>
      {devices.length > 0 && <li>{t("Devices: {names}", { names: names(devices) })}</li>}
      {services.length > 0 && <li>{t("Services: {names}", { names: names(services) })}</li>}
      {im.apps.length > 0 && <li>{t("Media apps: {names}", { names: names(im.apps) })}</li>}
      {im.domains.length > 0 && <li>{t("Domains: {names}", { names: names(im.domains.map((d) => d.host)) })}</li>}
    </ul>
  );
}
