// The disaster-recovery plan (M22, decision 0037): generated from the
// dependencies, power feeds, configs and backups Rackward knows, plus the
// notes, runbooks and credentials locations typed in. Exported as Markdown or
// PDF (or printed) to keep somewhere that doesn't depend on the lab.
import { dateLocale, t, tn } from "./i18n";
import { rich } from "./rich";
import { useCallback, useEffect, useState } from "react";
import { api, HttpError, type DRDoc, type DRGap } from "./api";
import { Icon } from "./Icons";
import { Markdown } from "./markdown";
import { PageBar, PageHeader } from "./Shell";
import { href } from "./route";
import { dateTime } from "./timeFormat";

const gapText: Record<DRGap["kind"], string> = {
  credentials: t("No credentials location"),
  runbook: t("No runbook"),
  backup: t("No recent backup"),
};

export function RecoveryPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [doc, setDoc] = useState<DRDoc | null>(null);
  const [err, setErr] = useState("");
  const load = useCallback(() => {
    api
      .dr()
      .then((d) => (setDoc(d), setErr("")))
      .catch((x: unknown) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : t("Could not build the plan."));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);

  const gaps = doc?.gaps ?? [];
  const byKind = (k: DRGap["kind"]) => gaps.filter((g) => g.kind === k);
  return (
    <div className="page">
      <PageBar current="recovery" />
      <main className="page-body">
        <PageHeader
          title={t("Recovery plan")}
          sub={
            doc
              ? t("{devices}, {guests}, {services} · {documented} · built {when}", {
                  devices: tn(doc.devices, "{n} device", "{n} devices"),
                  guests: tn(doc.guests, "{n} guest", "{n} guests"),
                  services: tn(doc.services, "{n} service", "{n} services"),
                  documented: tn(doc.devices, "{done} of {n} device documented", "{done} of {n} devices documented", { done: doc.documented }),
                  when: dateTime(new Date(doc.generated_at), undefined, dateLocale),
                })
              : t("Boot order, credentials locations, runbooks and backups for when the lab is down.")
          }
          className="no-print"
        >
          <button onClick={load}>
            <Icon name="refresh" size={16} /> {t("Rebuild")}
          </button>
          <a className="button" href="/api/dr.md" download>
            <Icon name="download" size={16} /> Markdown
          </a>
          <a className="button primary" href="/api/dr.pdf" download>
            <Icon name="download" size={16} /> PDF
          </a>
          <button onClick={() => window.print()}>{t("Print")}</button>
        </PageHeader>
        {err && <p className="error">{err}</p>}
        <div className="callout no-print">
          <Icon name="lifebuoy" />
          <div>
            <p>
              {rich("Rackward may run on the lab it documents. {export}: printed, on a laptop, in your password manager. Without the web UI, {command} writes it from the database.", {
                export: <strong>{t("Export this plan and keep a copy elsewhere")}</strong>, command: <code>rackward dr -pdf -o plan.pdf</code>,
              })}
            </p>
            <p className="small muted">{t("Credentials are listed by where they're kept, never with a password. Notes are as you wrote them.")}</p>
          </div>
        </div>
        {gaps.length > 0 && (
          <section className="card no-print dr-gaps">
            <h3>{t("What's missing")}</h3>
            {(["credentials", "runbook", "backup"] as const).map((k) =>
              byKind(k).length > 0 ? (
                <p key={k} className="small">
                  <strong>
                    {gapText[k]} ({byKind(k).length}):
                  </strong>{" "}
                  {byKind(k).map((g, i) => (
                    <span key={g.device_id ?? g.name}>
                      {i > 0 && ", "}
                      {g.device_id ? <a href={href({ page: "device", id: g.device_id })}>{g.name}</a> : g.name}
                    </span>
                  ))}
                </p>
              ) : null,
            )}
            <p className="small muted">
              {rich("Add credentials locations and runbooks on each device's page ({notes}), or {write}.", {
                notes: <em>{t("Notes & runbooks")}</em>,
                write: <a href={href({ page: "notes", subject: "" })}>{t("write a runbook for the whole lab")}</a>,
              })}
            </p>
          </section>
        )}
        {!doc && !err && <p className="muted">{t("Building…")}</p>}
        {doc && (
          <article className="card dr-doc">
            <Markdown text={doc.markdown} />
          </article>
        )}
      </main>
    </div>
  );
}
