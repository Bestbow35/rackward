// The end of life of what the lab owns, and "it is fine as it is" for one that is used past it on purpose (decision 0163).
import { t } from "./i18n";
import { useState, type ReactNode } from "react";
import { api, HttpError, type Asset } from "./api";
import { daysText, WarrantyPill } from "./AssetsPage";
import { useCanEdit } from "./role";
import { timeAgo } from "./time";

/** The user accepted it, and that still holds. */
export const eolAccepted = (a: Pick<Asset, "eol_accepted" | "eol_lapsed">) => !!a.eol_accepted && !a.eol_lapsed;

const local = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

/** The day n months from now, as the date field has it; a day the month doesn't have is its last. */
export function inMonths(n: number, from = new Date()): string {
  const d = new Date(from.getFullYear(), from.getMonth() + n, 1);
  d.setDate(Math.min(from.getDate(), new Date(d.getFullYear(), d.getMonth() + 1, 0).getDate()));
  return local(d);
}

export function EolPill({ a }: { a: Asset }) {
  if (!eolAccepted(a) || a.eol_state === "ok") return <WarrantyPill state={a.eol_state} days={a.eol_days} date={a.eol} what="end-of-life" />;
  return (
    <span className="pill s-up" title={a.eol}>
      {a.eol_state === "ended" ? t("accepted · past {when}", { when: daysText(a.eol_days) }) : t("accepted · soon {when}", { when: daysText(a.eol_days) })}
    </span>
  );
}

/** Who said it is fine and why, or why that doesn't hold any more. */
export function EolNote({ a }: { a: Asset }) {
  const x = a.eol_accepted;
  if (!x) return null;
  return (
    <p className={`ex-note small ${a.eol_lapsed ? "warn-text" : ""}`}>
      {a.eol_lapsed === "date" && t("You accepted this for another end-of-life date ({date}).", { date: x.for }) + " "}
      {a.eol_lapsed === "review" && t("You wanted to look at this again by now.") + " "}
      {x.note && <>“{x.note}” </>}
      <span className="muted">
        {x.by ? t("accepted {when} by {user}", { when: timeAgo(x.at), user: x.by }) : t("accepted {when}", { when: timeAgo(x.at) })}
        {x.review && !a.eol_lapsed && " · " + t("again on {date}", { date: x.review })}
      </span>
    </p>
  );
}

function AcceptForm({ a, onDone, onClose }: { a: Asset; onDone: () => void; onClose: () => void }) {
  const on = eolAccepted(a);
  const [note, setNote] = useState(a.eol_accepted?.note ?? "");
  const [review, setReview] = useState(on ? (a.eol_accepted?.review ?? "") : "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const save = (accept: boolean) => {
    setBusy(true);
    api
      .acceptEol(a.id, accept, accept ? note.trim() : "", accept ? review : "")
      .then(onDone)
      .catch((e) => (setErr(e instanceof HttpError ? e.message : t("Could not save it.")), setBusy(false)));
  };
  return (
    <form
      className="ex-accept"
      onSubmit={(e) => {
        e.preventDefault();
        save(true);
      }}
    >
      <label className="grow">
        <span>
          {t("Why is it fine?")} <span className="muted">{t("(optional)")}</span>
        </span>
        <input value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} autoFocus placeholder={t("Isolated VLAN, no internet access")} />
      </label>
      <label>
        <span>
          {t("Ask me again on")} <span className="muted">{t("(optional)")}</span>
        </span>
        <span className="row">
          <input type="date" value={review} min={local(new Date(Date.now() + 86400000))} onChange={(e) => setReview(e.target.value)} />
          <button type="button" onClick={() => setReview(inMonths(12))}>
            {t("In 12 months")}
          </button>
        </span>
      </label>
      <button className="primary" disabled={busy}>
        {on ? t("Save") : t("Accept")}
      </button>
      {on && (
        <button type="button" disabled={busy} onClick={() => save(false)}>
          {t("Stop accepting")}
        </button>
      )}
      <button type="button" disabled={busy} onClick={onClose}>
        {t("Cancel")}
      </button>
      <p className="muted small">{t("It isn't counted any more, here and on Home. The date stays, and if you change it, it comes back.")}</p>
      {err && <p className="error small">{err}</p>}
    </form>
  );
}

/** Everything with an end-of-life date, the soonest first. */
export function EndOfLifeCard({ items, name, onChanged }: { items: Asset[]; name: (a: Asset) => ReactNode; onChanged: () => void }) {
  const [accepting, setAccepting] = useState<number | null>(null);
  const edits = useCanEdit();
  if (items.length === 0) return null;
  return (
    <section className="card ip-card">
      <h3>{t("End of life")}</h3>
      <p className="small muted">{t("When a maker stops updates or support, soonest first. Retired things are left out.")}</p>
      <table className="tbl">
        <thead>
          <tr>
            <th>{t("Asset")}</th>
            <th>{t("End of life")}</th>
            <th>{t("Date")}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {items.map((a) => {
            const due = a.eol_state === "ending" || a.eol_state === "ended";
            const fine = eolAccepted(a);
            return [
              <tr key={a.id} className={fine || !due ? "" : a.eol_state === "ended" ? "row-down" : "row-warn"}>
                <td>
                  {name(a)}
                  {due && <EolNote a={a} />}
                </td>
                <td>
                  <EolPill a={a} />
                </td>
                <td className="mono small">{a.eol}</td>
                <td className="num">
                  {edits && due && accepting !== a.id && (
                    <button
                      aria-label={fine ? t("Change what you accepted: {name}", { name: a.name }) : t("Accept: {name}", { name: a.name })}
                      title={fine ? undefined : t("You know about it and keep using it on purpose")}
                      onClick={() => setAccepting(a.id)}
                    >
                      {fine ? t("Change") : t("Accept…")}
                    </button>
                  )}
                </td>
              </tr>,
              accepting === a.id && (
                <tr key={`${a.id}-form`} className="row-detail">
                  <td colSpan={4}>
                    <AcceptForm a={a} onDone={() => (setAccepting(null), onChanged())} onClose={() => setAccepting(null)} />
                  </td>
                </tr>
              ),
            ];
          })}
        </tbody>
      </table>
    </section>
  );
}
