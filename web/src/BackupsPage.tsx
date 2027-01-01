// Backups (M18, decision 0033): every guest and dataset with its newest good
// copy (from any system: Proxmox vzdump, PBS, TrueNAS replication / cloud
// sync, Synology Hyper Backup, restic / Borg status files), the jobs and
// their last runs, PBS datastores, and copies nothing claims. Backup programs'
// jobs, scripts with a check-in link and tried restores: decision 0157.
import { sourceDiagnostic } from "./sourceDiagnostic";
import { healthText } from "./healthText";
import { dateLocale, tc, tr, tn } from "./i18n";
import { rich } from "./rich";
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type BackupItem, type BackupJob, type BackupStatus, type BackupsReport, type RunStatus } from "./api";
import { CheckInsCard, RestoresCard } from "./BackupScripts";
import { PageBar, PageHeader } from "./Shell";
import { href } from "./route";
import { ShowSeg, type Shown } from "./ShowSeg";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { AdminLink, useCanEdit } from "./role";
import { dateTime } from "./timeFormat";

const statusText: Record<BackupStatus, string> = {
  ok: tr("Backed up"),
  pending: tr("Not yet"),
  local: tr("Snapshots only"),
  stale: tr("Too old"),
  failed: tr("Failed"),
  missing: tr("No backup"),
};
const statusLevel: Record<BackupStatus, "ok" | "warning" | "danger"> = {
  ok: "ok",
  pending: "warning",
  local: "warning",
  stale: "danger",
  failed: "danger",
  missing: "danger",
};
const runText: Record<string, string> = { ok: tr("OK"), warning: tr("Warnings"), failed: tr("Failed"), running: tr("Running"), "": tr("Never ran") };
const runLevel = (s: RunStatus | undefined) => (s === "failed" ? "danger" : s === "warning" || !s ? "warning" : "ok");
const jobType: Record<BackupJob["type"], string> = {
  backup: tr("Backup"),
  replication: tr("Replication"),
  cloudsync: tr("Cloud sync"),
  snapshot: tr("Snapshots"),
  verify: tr("Verify"),
  prune: tr("Prune"),
  gc: tr("Garbage collection"),
  sync: tr("Sync"),
};
const systemText: Record<string, string> = {
  proxmox: "Proxmox",
  pbs: "Proxmox Backup Server",
  truenas: "TrueNAS",
  synology: "Synology",
  restic: "restic",
  borg: "Borg",
  status: tr("status file"),
  duplicati: "Duplicati",
  kopia: "Kopia",
  backrest: "Backrest",
  urbackup: "UrBackup",
  zerobyte: "Zerobyte",
  healthchecks: "Healthchecks",
  checkin: tr("your script"),
};

function bytes(n?: number): string {
  if (!n || n <= 0) return "";
  const u = ["B", "KB", "MB", "GB", "TB", "PB"];
  let i = 0;
  let v = n;
  while (v >= 1000 && i < u.length - 1) (v /= 1000), i++;
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`;
}

function when(iso?: string): string {
  return iso ? timeAgo(iso) : "";
}

function what(x: BackupItem): string {
  if (x.target.startsWith("dataset/")) return x.target.slice("dataset/".length);
  return x.device_name || x.name || x.target;
}

const isGuest = (x: BackupItem) => /^(vm|ct)\//.test(x.target);
const isDataset = (x: BackupItem) => x.target.startsWith("dataset/");

/** The server's "8 days" in the chosen language. "36 h" reads the same in all of them. */
export function ageText(age: string): string {
  const days = /^(\d+) days?$/.exec(age);
  return days ? tn(Number(days[1]), "{n} day", "{n} days") : age;
}

export function BackupsPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const edits = useCanEdit();
  const [rep, setRep] = useState<BackupsReport | null>(null);
  const [err, setErr] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const [show, setShow] = useState<Shown>("problems");
  const load = useCallback(() => {
    api
      .backups()
      .then((r) => (setRep(r), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : tr("Could not load the backups."));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const ignore = (x: BackupItem) => {
    api
      .ignoreBackup(x.key, !x.ignored)
      .then(load)
      .catch((e) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(e instanceof HttpError ? e.message : tr("Could not save that."));
      });
  };
  const stream = useStream({ onEvents: load, onCycle: load, onError: () => undefined });
  const items = useMemo(() => (rep?.items ?? []).filter((x) => (show === "all" ? true : show === "ignored" ? x.ignored : x.flagged)), [rep, show]);
  const wanted = rep?.items.filter((x) => !x.ignored).length ?? 0;
  const flagged = rep?.items.filter((x) => x.flagged).length ?? 0;
  const none = rep && Object.keys(rep.have).length === 0;
  const badScripts = rep?.check_ins.filter((c) => c.state === "late" || c.state === "failed").length ?? 0;
  const badJobs = rep?.jobs.filter((j) => j.last_status === "failed").length ?? 0;

  return (
    <div className="page">
      <PageBar stream={stream} current="backups" />
      <main className="page-body">
        <PageHeader
          title={tr("Backups")}
          sub={
            rep && !none && (
              <>
                {tr("{ok} of {total} backed up in the last {age}", { ok: wanted - flagged, total: wanted, age: ageText(rep.max_age) })}
                {(rep.counts.missing ?? 0) + (rep.counts.stale ?? 0) + (rep.counts.failed ?? 0) > 0 && (
                  <>
                    {" · "}
                    <span className="bad">{tr("{n} not protected", { n: (rep.counts.missing ?? 0) + (rep.counts.stale ?? 0) + (rep.counts.failed ?? 0) })}</span>
                  </>
                )}
                {rep.ignored > 0 && <> · {tn(rep.ignored, "{n} ignored", "{n} ignored")}</>}
                {badScripts > 0 && (
                  <>
                    {" · "}
                    <span className="bad">
                      {tn(badScripts, "{n} script failed or silent", "{n} scripts failed or silent")}
                    </span>
                  </>
                )}
                {badJobs > 0 && (
                  <>
                    {" · "}
                    <span className="bad">
                      {tn(badJobs, "{n} failed job", "{n} failed jobs")}
                    </span>
                  </>
                )}
              </>
            )
          }
        >
          <ShowSeg show={show} setShow={setShow} ignored={rep?.ignored ?? 0} />
        </PageHeader>
        {err && <p className="error">{err}</p>}

        {none && (
          <section className="card">
            <h3>{tr("Rackward doesn't read any backups yet")}</h3>
            <p className="muted">
              {rich("Proxmox VE backups (vzdump) and TrueNAS replication and cloud sync are read with those sources; Synology Hyper Backup with the Synology source. Add a Proxmox Backup Server, Duplicati, Kopia, Backrest, UrBackup, Zerobyte or Healthchecks on the {link} page. Anything else: give your script a link to call.", { link: <AdminLink to={{ page: "sources" }}>{tr("Sources")}</AdminLink> })}
            </p>
          </section>
        )}

        {rep && rep.items.length > 0 && (
          <section className="card ip-card">
            <h3>{rep.items.every((x) => isGuest(x) || isDataset(x)) ? tr("VMs, containers and datasets") : tr("VMs, containers, datasets and backup jobs")}</h3>
            {items.length === 0 ? (
              <p className="muted bk-empty">
                {show === "ignored" ? tr("Nothing is ignored.") : tr("Every one has a good copy from the last {maxAge}.", { maxAge: ageText(rep.max_age) })}
              </p>
            ) : (
              <table className="tbl ex-tbl">
                <thead>
                  <tr>
                    <th></th>
                    <th>{tr("What")}</th>
                    <th>{tr("Last good copy")}</th>
                    <th>{tc("backup reason", "Why")}</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((x) => {
                    const best = x.copies.find((c) => c.last_success && c.last_success === x.last_success);
                    return (
                      <Fragment key={x.key}>
                        <tr
                          className={`clickable ${open === x.key ? "row-sel" : ""} ${x.ignored ? "" : statusLevel[x.status] === "danger" ? "row-down" : statusLevel[x.status] === "warning" ? "row-warn" : ""}`}
                          onClick={() => setOpen(open === x.key ? null : x.key)}
                          aria-expanded={open === x.key}
                        >
                          <td>
                            {x.ignored ? (
                              <span className="ex-level muted">{tr("Ignored")}</span>
                            ) : (
                              <span className={`ex-level ex-${statusLevel[x.status]}`}>{statusText[x.status]}</span>
                            )}
                          </td>
                          <td>
                            {x.device_id ? (
                              <a href={href({ page: "device", id: x.device_id })} onClick={(e) => e.stopPropagation()}>
                                {what(x)}
                              </a>
                            ) : (
                              <span className={isDataset(x) ? "mono" : ""}>{what(x)}</span>
                            )}
                            <div className="muted small">
                              {rich("{item} on {host}", { item: isDataset(x) ? tr("dataset") : isGuest(x) ? <span className="mono">{x.target}</span> : tr("{value} job", { value: systemText[x.system] ?? x.system }), host: x.host_name || x.origin })}
                            </div>
                          </td>
                          <td>
                            {x.last_success ? (
                              <>
                                {when(x.last_success)}
                                {best && <div className="muted small">{[systemText[best.kind] ?? best.kind, best.dest].filter(Boolean).join(" · ")}</div>}
                              </>
                            ) : (
                              <span className="muted">{tc("backup copy", "none")}</span>
                            )}
                          </td>
                          <td className="small">
                            {x.reasons.length > 0 ? (
                              <ul className="ex-why">
                                {x.reasons.map((r) => (
                                  <li key={r}>{healthText(r)}</li>
                                ))}
                              </ul>
                            ) : (
                              <span className="muted">{x.covered ? tr("in a backup job") : ""}</span>
                            )}
                          </td>
                          <td className="up-ignore" onClick={(e) => e.stopPropagation()}>
                            {edits && (x.ignored || x.flagged) && (
                              <button
                                type="button"
                                className="linklike small"
                                aria-label={x.ignored ? tr("Watch the backups of {what} again", { what: what(x) }) : tr("Ignore: {what} needs no backup", { what: what(x) })}
                                title={x.ignored ? undefined : tr("It needs no backup: it isn't counted, and there are no alerts about it")}
                                onClick={() => ignore(x)}
                              >
                                {x.ignored ? tr("Show again") : tr("Ignore")}
                              </button>
                            )}
                          </td>
                        </tr>
                        {open === x.key && (
                          <tr className="row-detail">
                            <td colSpan={5}>
                              {x.copies.length === 0 ? (
                                <p className="muted small">{tr("No copy of it anywhere Rackward reads.")}</p>
                              ) : (
                                <table className="tbl bk-copies">
                                  <thead>
                                    <tr>
                                      <th>{tr("Where")}</th>
                                      <th>{tr("Last try")}</th>
                                      <th>{tr("Last good")}</th>
                                      <th>{tr("Size")}</th>
                                      <th>{tr("Copies")}</th>
                                    </tr>
                                  </thead>
                                  <tbody>
                                    {x.copies.map((c, i) => (
                                      <tr key={i}>
                                        <td>
                                          {systemText[c.kind] ?? c.kind} <span className="muted">{c.source}</span>
                                          {c.dest && <div className="muted small">{c.dest}</div>}
                                        </td>
                                        <td>
                                          <span className={`ex-level ex-${runLevel(c.last_status)}`}>{runText[c.last_status ?? ""]}</span> {when(c.last_run)}
                                          {c.last_error && <div className="small bad">{sourceDiagnostic(c.last_error)}</div>}
                                        </td>
                                        <td>
                                          {when(c.last_success) || "—"}
                                          {c.verified === "failed" && <div className="small bad">{tr("failed verification")}</div>}
                                          {c.verified === "ok" && <div className="small muted">{tr("verified")}</div>}
                                        </td>
                                        <td>{bytes(c.size)}</td>
                                        <td>{c.count ?? ""}</td>
                                      </tr>
                                    ))}
                                  </tbody>
                                </table>
                              )}
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            )}
          </section>
        )}

        {rep && <CheckInsCard list={rep.check_ins} reload={load} />}

        {rep && rep.jobs.length > 0 && (
          <section className="card ip-card">
            <h3>{tr("Jobs")}</h3>
            <table className="tbl">
              <thead>
                <tr>
                  <th></th>
                  <th>{tr("Job")}</th>
                  <th>{tr("Runs")}</th>
                  <th>{tr("Last run")}</th>
                  <th>{tc("backup run", "Next")}</th>
                </tr>
              </thead>
              <tbody>
                {rep.jobs.map((j) => (
                  <tr key={j.source + j.id} className={j.last_status === "failed" ? "row-down" : ""}>
                    <td>
                      {j.enabled ? (
                        <span className={`ex-level ex-${runLevel(j.last_status)}`}>{runText[j.last_status ?? ""]}</span>
                      ) : (
                        <span className="ex-level muted">{tr("Off")}</span>
                      )}
                    </td>
                    <td>
                      {j.name || j.id}
                      <div className="muted small">
                        {jobType[j.type]} · {j.device_id ? <a href={href({ page: "device", id: j.device_id })}>{j.system_name}</a> : j.system_name}
                        {j.dest && <> → {j.dest}</>}
                        {j.all && <> {tr("· every guest{exclude}", { exclude: j.exclude?.length ? tr(" except {exclude}", { exclude: j.exclude.join(", ") }) : "" })}</>}
                        {!j.all && j.targets && j.targets.length > 0 && <> · {j.targets.map((t) => t.replace(/^dataset\//, "")).join(", ")}</>}
                      </div>
                    </td>
                    <td className="small mono">{j.schedule ?? ""}</td>
                    <td>
                      {when(j.last_run) || <span className="muted">—</span>}
                      {j.last_error && <div className="small bad">{sourceDiagnostic(j.last_error)}</div>}
                      {j.failed && j.failed.length > 0 && <div className="small bad">{j.failed.join(", ")}</div>}
                      {j.last_status === "failed" && j.last_success && <div className="small muted">{tr("last OK {when}", { when: when(j.last_success) })}</div>}
                    </td>
                    <td className="small">{j.next_run ? dateTime(new Date(j.next_run), undefined, dateLocale) : ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {rep && rep.stores.length > 0 && (
          <section className="card ip-card">
            <h3>{tr("Datastores")}</h3>
            <table className="tbl">
              <thead>
                <tr>
                  <th>{tc("backup", "Store")}</th>
                  <th>{tr("Used")}</th>
                  <th>{tr("Backups")}</th>
                  <th>{tr("Garbage collection")}</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {rep.stores.map((s) => (
                  <tr key={s.source + s.name} className={s.level === "degraded" ? "row-down" : s.level === "warning" ? "row-warn" : ""}>
                    <td>
                      {s.name} <span className="muted small">{s.source}</span>
                    </td>
                    <td>
                      {s.used_pct !== undefined && (
                        <span className="ip-usage">
                          <span className={`ip-bar ${s.level === "degraded" ? "bad" : s.level === "warning" ? "warn" : ""}`}>
                            <span style={{ width: `${Math.min(100, s.used_pct)}%` }} />
                          </span>
                          <span className="small">
                            {tr("{bytes} of {bytes2}", { bytes: bytes(s.used), bytes2: bytes(s.total) })}
                            {s.full_in && !s.reasons.includes(s.full_in) && <span className="muted"> · {healthText(s.full_in)}</span>}
                          </span>
                        </span>
                      )}
                    </td>
                    <td className="small">
                      {tr("{n} guests / hosts, {copies}", { n: s.groups ?? 0, copies: tn(s.snapshots ?? 0, "{n} copy", "{n} copies") })}
                      {(s.unverified ?? 0) > 0 && <div className="muted">{tr("{unverified} newest never verified", { unverified: s.unverified! })}</div>}
                    </td>
                    <td className="small">
                      {s.last_gc ? when(s.last_gc) : "—"} {s.gc_status === "failed" && <span className="bad">{tr("failed")}</span>}
                    </td>
                    <td className="small">
                      {s.reasons.map((r) => (
                        <div key={r} className={s.level === "degraded" ? "bad" : "warn-text"}>
                          {healthText(r)}
                        </div>
                      ))}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {rep && rep.others.length > 0 && (
          <section className="card ip-card">
            <h3>{tr("Other copies")}</h3>
            <p className="muted small">{tr("Hosts backed up by a script or PBS, and copies of guests Rackward doesn't list (deleted, or on a host it doesn't read).")}</p>
            <table className="tbl">
              <thead>
                <tr>
                  <th>{tr("What")}</th>
                  <th>{tr("Where")}</th>
                  <th>{tr("Last good copy")}</th>
                  <th>{tr("Copies")}</th>
                </tr>
              </thead>
              <tbody>
                {rep.others.map((o, i) => (
                  <tr key={i} className={o.stale ? "row-warn" : ""}>
                    <td>
                      {o.device_id ? <a href={href({ page: "device", id: o.device_id })}>{o.name || o.target}</a> : o.name || o.target}
                      <div className="muted small mono">{o.target}</div>
                    </td>
                    <td className="small">
                      {systemText[o.kind] ?? o.kind} · {o.system_name}
                      {o.dest && o.dest !== o.system_name && <div className="muted">{o.dest}</div>}
                    </td>
                    <td>
                      {when(o.last_success) || "—"}
                      {o.last_status === "failed" && o.last_error && <div className="small bad">{sourceDiagnostic(o.last_error)}</div>}
                    </td>
                    <td>{o.count ?? ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {rep && <RestoresCard rep={rep} system={(k) => systemText[k] ?? k} reload={load} />}

        {rep && rep.missing.length > 0 && (
          <p className="muted small">
            {tr("Not read: {missing}.", { missing: rep.missing.join("; ") })}
          </p>
        )}
        {rep && !none && (
          <p className="muted small">
            {rich("A copy counts when its last good run is less than {maxAge} old ({health}). Local snapshots don't count: they're lost with the pool.", { maxAge: ageText(rep.max_age), health: <span className="mono">health.backup_max_age</span> })}
          </p>
        )}
      </main>
    </div>
  );
}
