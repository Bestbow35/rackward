// The disaster-recovery plan (M22, decision 0037): generated from the
// dependencies, power feeds, configs and backups Rackward knows, plus the
// notes, runbooks and credentials locations typed in. Exported as Markdown or
// PDF (or printed) to keep somewhere that doesn't depend on the lab.
import { useCallback, useEffect, useState } from "react";
import { api, HttpError, type DRDoc, type DRGap } from "./api";
import { Icon } from "./Icons";
import { Markdown } from "./markdown";
import { PageBar } from "./Shell";
import { href } from "./route";

const gapText: Record<DRGap["kind"], string> = {
  credentials: "No credentials location",
  runbook: "No runbook",
  backup: "No recent backup",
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
        else setErr(x instanceof HttpError ? x.message : "Could not build the plan.");
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);

  const gaps = doc?.gaps ?? [];
  const byKind = (k: DRGap["kind"]) => gaps.filter((g) => g.kind === k);
  return (
    <div className="page">
      <PageBar current="recovery" />
      <main className="page-body">
        <header className="dev-head no-print">
          <div className="dev-head-text">
            <h1>Recovery plan</h1>
            <div className="muted dev-head-sub">
              {doc
                ? `${doc.devices} devices, ${doc.guests} guests, ${doc.services} services · ${doc.documented} of ${doc.devices} devices documented · built ${new Date(doc.generated_at).toLocaleString()}`
                : "Boot order, credentials locations, runbooks and backups for when the lab is down."}
            </div>
          </div>
          <div className="dev-head-actions">
            <button onClick={load}>
              <Icon name="refresh" size={16} /> Rebuild
            </button>
            <a className="button" href="/api/dr.md" download>
              <Icon name="download" size={16} /> Markdown
            </a>
            <a className="button primary" href="/api/dr.pdf" download>
              <Icon name="download" size={16} /> PDF
            </a>
            <button onClick={() => window.print()}>Print</button>
          </div>
        </header>
        {err && <p className="error">{err}</p>}
        <div className="callout no-print">
          <Icon name="lifebuoy" />
          <div>
            <p>
              Rackward may run on the lab it documents. <strong>Export this plan and keep a copy elsewhere</strong>: printed, on a laptop, in your
              password manager. Without the web UI, <code>rackward dr -pdf -o plan.pdf</code> writes it from the database.
            </p>
            <p className="small muted">It never holds a password: credentials are listed by where they're kept.</p>
          </div>
        </div>
        {gaps.length > 0 && (
          <section className="card no-print dr-gaps">
            <h3>What's missing</h3>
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
              Add credentials locations and runbooks on each device's page (<em>Notes &amp; runbooks</em>), or{" "}
              <a href={href({ page: "notes", subject: "" })}>write a runbook for the whole lab</a>.
            </p>
          </section>
        )}
        {!doc && !err && <p className="muted">Building…</p>}
        {doc && (
          <article className="card dr-doc">
            <Markdown text={doc.markdown} />
          </article>
        )}
      </main>
    </div>
  );
}
