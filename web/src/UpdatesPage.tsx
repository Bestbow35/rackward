// Updates (M19, decision 0034): what every device, container and app runs,
// the newer version known (the system's own update check, or with online
// lookups on: release feeds, image registries), known CVEs for that version,
// and the latest version changes.
import { tr, tc, tn } from "./i18n";
import { rich } from "./rich";
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type UpdateIgnore, type UpdateItem, type UpdateStatus, type UpdatesReport, type Vuln } from "./api";
import { FixSteps, ONLY_SHOWN } from "./HowToFix";
import { PageBar, PageHeader } from "./Shell";
import { updateSteps } from "./updateFix";
import { href } from "./route";
import { ShowSeg, type Shown } from "./ShowSeg";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { AdminLink, forAdmins, useCanEdit } from "./role";

const statusText: Record<UpdateStatus, string> = { outdated: tr("Update available"), current: tr("Up to date"), unknown: tr("Not known") };
const statusLevel: Record<UpdateStatus, "ok" | "warning" | "danger"> = { outdated: "warning", current: "ok", unknown: "warning" };
const fromText: Record<string, string> = {
  device: tr("its own update check"),
  release: tr("the release feed"),
  registry: tr("the image's registry"),
};
const kindText: Record<string, string> = {
  os: tr("OS"),
  firmware: tr("firmware"),
  container: tr("container"),
  app: tr("app"),
  media: tr("app"),
};

const severities: Record<string, string> = {
  critical: tc("severity", "critical"), high: tc("severity", "high"), medium: tc("severity", "medium"), low: tc("severity", "low"), none: tc("severity", "none"),
};
function severity(v: Vuln) {
  const level = v.severity?.toLowerCase();
  return level && (severities[level] ?? level);
}

function sevLevel(v: Vuln): "danger" | "warning" | "ok" {
  const s = (v.severity ?? "").toUpperCase();
  return s === "CRITICAL" || s === "HIGH" ? "danger" : s === "MEDIUM" ? "warning" : "ok";
}

function where(x: UpdateItem) {
  const name = x.device_name || "";
  if (!name) return null;
  return (
    <>
      {x.device_id ? (
        <a href={href({ page: "device", id: x.device_id })} onClick={(e) => e.stopPropagation()}>
          {name}
        </a>
      ) : (
        name
      )}
      {x.host_name && <span className="muted"> {tr("on {host}", { host: x.host_name })}</span>}
    </>
  );
}

const updateName = (x: UpdateItem) => x.device_name ? tr("{name} on {device}", { name: x.name, device: x.device_name }) : x.name;

/** Ignore asks for how long; an ignored one says so and can be shown again (decision 0135). */
const IgnoreUpdate = forAdmins(Ignore);
function Ignore({ x, onIgnore }: { x: UpdateItem; onIgnore: (how: UpdateIgnore | "") => void }) {
  const [asking, setAsking] = useState(false);
  const name = updateName(x);
  const pick = (how: UpdateIgnore | "") => (setAsking(false), onIgnore(how));
  if (x.ignored) {
    return (
      <>
        <button type="button" className="linklike small" aria-label={tr("Show updates of {name} again", { name })} onClick={() => pick("")}>
          {tr("Show again")}
        </button>
        <div className="muted small">{x.ignored === "always" ? tr("always ignored") : tr("until something newer")}</div>
      </>
    );
  }
  if (x.status !== "outdated" && !x.cves?.length) return null;
  if (!asking) {
    return (
      <button type="button" className="linklike small" aria-label={tr("Ignore updates of {name}", { name })} onClick={() => setAsking(true)}>
        {tr("Ignore")}
      </button>
    );
  }
  return (
    <span className="up-ask" role="group" aria-label={tr("Ignore updates of {name}", { name })} onKeyDown={(e) => e.key === "Escape" && setAsking(false)}>
      <button type="button" className="linklike small" autoFocus title={tr("It shows again when a newer version or another CVE is known")} onClick={() => pick("version")}>
        {tr("Until something newer")}
      </button>
      <button type="button" className="linklike small" title={tr("No updates, CVEs or alerts for this one, whatever comes")} onClick={() => pick("always")}>
        {tr("Always")}
      </button>
      <button type="button" className="linklike small muted" onClick={() => setAsking(false)}>
        {tr("Cancel")}
      </button>
    </span>
  );
}

/** Apps Rackward knows but whose version it couldn't read, and what to do about it (decision 0147). */
function Unread({ apps }: { apps: UpdatesReport["unread"] }) {
  const edits = useCanEdit();
  const login = apps.filter((a) => a.login);
  return (
    <details className="card up-errors">
      <summary>
        {tn(apps.length, "{n} app doesn't say its version", "{n} apps don't say their version")}
      </summary>
      {login.length > 0 && (
        <p className="muted small">
          {rich("An app that wants a login can still be read: give its card on {home} its widget{admin}, and Rackward uses that login.", {
            home: <a href={href({ page: "home" })}>{tr("Home")}</a>, admin: edits ? "" : tr(" (an admin can)"),
          })}
        </p>
      )}
      <ul className="small">
        {apps.map((a) => (
          <li key={`${a.device_id}/${a.name}`}>
            {a.name}
            {a.device_name && (
              <>
                {" "}{tc("host", "on")}{" "}
                {a.device_id ? <a href={href({ page: "device", id: a.device_id })}>{a.device_name}</a> : a.device_name}
              </>
            )}
            <span className="muted">: {a.login ? tr("wants a login, add its widget on Home") : a.error}</span>
          </li>
        ))}
      </ul>
    </details>
  );
}

export function UpdatesPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [rep, setRep] = useState<UpdatesReport | null>(null);
  const [err, setErr] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const [show, setShow] = useState<Shown>("problems");
  const [busy, setBusy] = useState(false);
  const edits = useCanEdit();
  const fail = useCallback(
    (x: unknown, what: string) => {
      if (x instanceof HttpError && x.status === 401) onLoggedOut();
      else setErr(x instanceof HttpError ? x.message : what);
    },
    [onLoggedOut],
  );
  const load = useCallback(() => {
    api
      .updates()
      .then((r) => (setRep(r), setErr("")))
      .catch((x) => fail(x, tr("Could not load the versions.")));
  }, [fail]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: load, onCycle: load, onUpdates: load, onError: () => undefined });
  // A lookup is running: look again shortly.
  useEffect(() => {
    if (!rep?.checking) return;
    const t = setTimeout(load, 4000);
    return () => clearTimeout(t);
  }, [rep, load]);

  const items = useMemo(
    () =>
      (rep?.items ?? []).filter((x) =>
        show === "all" ? true : show === "ignored" ? !!x.ignored : !x.ignored && (x.status === "outdated" || (x.cves?.length ?? 0) > 0),
      ),
    [rep, show],
  );
  const ignore = (x: UpdateItem, how: UpdateIgnore | "") => {
    api
      .ignoreUpdate(x.key, how)
      .then(load)
      .catch((e) => fail(e, tr("Could not save that.")));
  };
  const setOnline = (on: boolean) => {
    setBusy(true);
    api
      .updateSettings({ online: on })
      .then(load)
      .catch((x) => fail(x, tr("Could not save the setting.")))
      .finally(() => setBusy(false));
  };
  const checkNow = () => {
    setBusy(true);
    api
      .checkUpdates()
      .then(() => setTimeout(load, 1500))
      .catch((x) => fail(x, tr("Could not start the lookup.")))
      .finally(() => setBusy(false));
  };

  return (
    <div className="page">
      <PageBar stream={stream} current="updates" />
      <main className="page-body">
        <PageHeader
          title={tr("Updates")}
          sub={
            rep && rep.items.length > 0 && (
              <>
                {rep.summary.outdated > 0 ? (
                  <span className="warn-text">
                    {tn(rep.summary.outdated, "{n} needs updating", "{n} need updating")}
                  </span>
                ) : (
                  tr("Nothing known to need updating")
                )}
                {rep.summary.vulnerable > 0 && (
                  <>
                    {" · "}
                    <span className="bad">{tr("{n} with known CVEs", { n: rep.summary.vulnerable })}</span>
                  </>
                )}
                {rep.summary.unknown > 0 && <> · {tn(rep.summary.unknown, "{n} not known", "{n} not known")}</>}
                {rep.summary.ignored > 0 && <> · {tn(rep.summary.ignored, "{n} ignored", "{n} ignored")}</>}
                {rep.online && rep.last_checked && <> · {tr("looked up {when}", { when: timeAgo(rep.last_checked) })}</>}
              </>
            )
          }
        >
          {edits && rep?.can_check && (
            <button onClick={checkNow} disabled={busy || rep.checking}>
              {rep.checking ? tr("Looking up…") : tr("Check now")}
            </button>
          )}
          <ShowSeg show={show} setShow={setShow} ignored={rep?.summary.ignored ?? 0} />
        </PageHeader>
        {err && <p className="error">{err}</p>}

        {rep && edits && (
          <section className={`card up-online ${rep.online ? "up-online-on" : ""}`}>
            <label className="ab-switch">
              <input type="checkbox" checked={rep.online} disabled={busy} onChange={(e) => setOnline(e.target.checked)} />
              <span>
                <strong>{tr("Look up newer versions online")}</strong>
                <span className="muted small">
                  {" "}
                  {tr("— once a day, Rackward asks GitHub, Codeberg, MikroTik, OpenWrt, Plex, the registries your container images come from{nvd}. It sends the product and image names (and the image tags) it looks up, never the versions you run or anything else about your lab. Proxmox, TrueNAS, UniFi and RouterOS report their own updates without this.", {
                    nvd: rep.cves ? tr(" and NVD (known CVEs)") : "",
                  })}
                </span>
              </span>
            </label>
            {rep.online && rep.errors.length > 0 && (
              <details className="small up-errors">
                <summary className="bad">
                  {tn(rep.errors.length, "{n} lookup failed", "{n} lookups failed")}
                </summary>
                <ul>
                  {rep.errors.map((e) => (
                    <li key={e} className="mono">
                      {e}
                    </li>
                  ))}
                </ul>
              </details>
            )}
          </section>
        )}

        {rep && rep.items.length === 0 && (
          <section className="card">
            <h3>{tr("No versions read yet")}</h3>
            <p className="muted">
              {rich("Versions come from your sources: each device's OS or firmware, containers' images, media apps, DNS servers and the web apps Rackward finds. Add sources on the {sources} page.", { sources: <AdminLink to={{ page: "sources" }}>{tr("Sources")}</AdminLink> })}
            </p>
          </section>
        )}

        {rep && rep.items.length > 0 && (
          <section className="card ip-card">
            <h3>{tr("Devices, containers and apps")}</h3>
            {items.length === 0 ? (
              <p className="muted bk-empty">
                {show === "ignored" ? tr("Nothing is ignored.") : tr("Nothing known to need updating.")}{" "}
                {show !== "ignored" && rep.summary.unknown > 0 && !rep.online && edits && tr("Turn on online lookups to compare the rest with their newest releases.")}
              </p>
            ) : (
              <table className="tbl ex-tbl">
                <thead>
                  <tr>
                    <th></th>
                    <th>{tc("software", "What")}</th>
                    <th>{tc("installed version", "Runs")}</th>
                    <th>{tr("Newest")}</th>
                    <th>{tr("CVEs")}</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((x) => {
                    const cves = x.cves ?? [];
                    const worst = cves[0];
                    const steps = updateSteps(x);
                    const more = cves.length > 0 || !!x.notes || (x.packages ?? 0) > 0 || steps.length > 0;
                    return (
                      <Fragment key={x.key}>
                        <tr
                          className={`${more ? "clickable" : ""} ${open === x.key ? "row-sel" : ""} ${x.status === "outdated" && !x.ignored ? "row-warn" : ""}`}
                          onClick={() => more && setOpen(open === x.key ? null : x.key)}
                          aria-expanded={more ? open === x.key : undefined}
                        >
                          <td>
                            {x.ignored ? (
                              <span className="ex-level muted">{tr("Ignored")}</span>
                            ) : (
                              <span className={`ex-level ex-${statusLevel[x.status]}`}>{statusText[x.status]}</span>
                            )}
                          </td>
                          <td>
                            <div>
                              {x.name} <span className="muted small">{kindText[x.kind] ?? x.kind}</span>
                            </div>
                            <div className="small">{where(x)}</div>
                          </td>
                          <td>
                            {x.version ? <span className="mono">{x.kind === "container" ? x.version.replace(/^.*:/, "") : x.version}</span> : <span className="muted">{tr("not said")}</span>}
                            {x.since && <div className="muted small">{tc("software version", "since {when}", { when: timeAgo(x.since) })}</div>}
                          </td>
                          <td>
                            {x.latest ? (
                              <span className="mono up-latest">{x.latest}</span>
                            ) : x.status === "current" ? (
                              <span className="muted">{tc("version", "same")}</span>
                            ) : (
                              <span className="muted">—</span>
                            )}
                            {x.from && (
                              <div className="muted small">
                                {tr("from {source}", { source: fromText[x.from] ?? x.from })}
                                {!!x.packages && x.packages > 0 && <> · {tn(x.packages, "{n} package waiting", "{n} packages waiting")}</>}
                              </div>
                            )}
                          </td>
                          <td>
                            {worst ? (
                              <span className={`ex-level ex-${sevLevel(worst)}`}>
                                {cves.length} · {severity(worst) || worst.score}
                              </span>
                            ) : (
                              <span className="muted">—</span>
                            )}
                          </td>
                          <td className="up-ignore" onClick={(e) => e.stopPropagation()}>
                            {steps.length > 0 && (
                              <button
                                type="button"
                                className="linklike small"
                                aria-expanded={open === x.key}
                                aria-label={tr("How to update {name}", { name: updateName(x) })}
                                onClick={() => setOpen(open === x.key ? null : x.key)}
                              >
                                {open === x.key ? tr("Close") : tr("How to update")}
                              </button>
                            )}
                            <IgnoreUpdate x={x} onIgnore={(how) => ignore(x, how)} />
                          </td>
                        </tr>
                        {open === x.key && (
                          <tr className="row-detail">
                            <td colSpan={6}>
                              {x.notes && <p className="small">{x.notes}</p>}
                              {steps.length > 0 && (
                                <div className="up-do">
                                  <h4>{tr("How to update")}</h4>
                                  <FixSteps steps={steps} />
                                  <p className="muted small">{ONLY_SHOWN} {tr("The row goes away once Rackward has read the new version.")}</p>
                                </div>
                              )}
                              {x.url && steps.length === 0 && (
                                <p className="small">
                                  <a href={x.url} target="_blank" rel="noreferrer">
                                    {tr("Release notes")}
                                  </a>
                                </p>
                              )}
                              {cves.length > 0 && (
                                <table className="tbl bk-copies">
                                  <thead>
                                    <tr>
                                      <th>CVE</th>
                                      <th>{tr("Score")}</th>
                                      <th>{tr("Fixed in")}</th>
                                      <th>{tc("vulnerability", "What")}</th>
                                    </tr>
                                  </thead>
                                  <tbody>
                                    {cves.map((v) => (
                                      <tr key={v.id}>
                                        <td className="mono">
                                          <a href={`https://nvd.nist.gov/vuln/detail/${v.id}`} target="_blank" rel="noreferrer">
                                            {v.id}
                                          </a>
                                        </td>
                                        <td>
                                          <span className={`ex-level ex-${sevLevel(v)}`}>
                                            {v.score ?? ""} {severity(v)}
                                          </span>
                                        </td>
                                        <td className="mono">{v.fixed || "—"}</td>
                                        <td className="small">{v.summary}</td>
                                      </tr>
                                    ))}
                                  </tbody>
                                </table>
                              )}
                              {cves.length > 0 && (
                                <p className="muted small">
                                  {tr("From NVD, matched on the version that runs. NVD lists versions loosely; check the vendor's advisory.")}
                                </p>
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

        {rep && rep.unread.length > 0 && show !== "ignored" && <Unread apps={rep.unread} />}

        {rep && rep.recent.length > 0 && (
          <section className="card ip-card">
            <h3>{tr("Latest version changes")}</h3>
            <table className="tbl">
              <tbody>
                {rep.recent.map((e) => (
                  <tr key={e.id}>
                    <td className="muted small nowrap">{timeAgo(e.ts)}</td>
                    <td>
                      {e.device_id ? <a href={href({ page: "device", id: e.device_id })}>{e.summary}</a> : e.summary}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}
      </main>
    </div>
  );
}
