// Updates (M19, decision 0034): what every device, container and app runs,
// the newer version known (the system's own update check, or with online
// lookups on: release feeds, image registries), known CVEs for that version,
// and the latest version changes.
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type UpdateItem, type UpdateStatus, type UpdatesReport, type Vuln } from "./api";
import { PageBar } from "./Shell";
import { href } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

const statusText: Record<UpdateStatus, string> = { outdated: "Update available", current: "Up to date", unknown: "Not known" };
const statusLevel: Record<UpdateStatus, "ok" | "warning" | "danger"> = { outdated: "warning", current: "ok", unknown: "warning" };
const fromText: Record<string, string> = {
  device: "its own update check",
  release: "the release feed",
  registry: "the image's registry",
};
const kindText: Record<string, string> = {
  os: "OS",
  firmware: "firmware",
  container: "container",
  app: "app",
  media: "app",
};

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
      {x.host_name && <span className="muted"> on {x.host_name}</span>}
    </>
  );
}

export function UpdatesPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [rep, setRep] = useState<UpdatesReport | null>(null);
  const [err, setErr] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const [show, setShow] = useState<"problems" | "all">("problems");
  const [busy, setBusy] = useState(false);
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
      .catch((x) => fail(x, "Could not load the versions."));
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
    () => (rep?.items ?? []).filter((x) => show === "all" || x.status === "outdated" || (x.cves?.length ?? 0) > 0),
    [rep, show],
  );
  const setOnline = (on: boolean) => {
    setBusy(true);
    api
      .updateSettings({ online: on })
      .then(load)
      .catch((x) => fail(x, "Could not save the setting."))
      .finally(() => setBusy(false));
  };
  const checkNow = () => {
    setBusy(true);
    api
      .checkUpdates()
      .then(() => setTimeout(load, 1500))
      .catch((x) => fail(x, "Could not start the lookup."))
      .finally(() => setBusy(false));
  };

  return (
    <div className="page">
      <PageBar stream={stream} current="updates" />
      <main className="page-body">
        <header className="dev-head">
          <div className="dev-head-text">
            <h1>Updates</h1>
            {rep && rep.items.length > 0 && (
              <div className="muted dev-head-sub">
                {rep.summary.outdated > 0 ? (
                  <span className="warn-text">
                    {rep.summary.outdated} need{rep.summary.outdated === 1 ? "s" : ""} updating
                  </span>
                ) : (
                  "Nothing known to need updating"
                )}
                {rep.summary.vulnerable > 0 && (
                  <>
                    {" · "}
                    <span className="bad">{rep.summary.vulnerable} with known CVEs</span>
                  </>
                )}
                {rep.summary.unknown > 0 && <> · {rep.summary.unknown} not known</>}
                {rep.online && rep.last_checked && <> · looked up {timeAgo(rep.last_checked)}</>}
              </div>
            )}
          </div>
          <div className="dev-head-actions">
            {rep?.online && rep.can_check && (
              <button onClick={checkNow} disabled={busy || rep.checking}>
                {rep.checking ? "Looking up…" : "Check now"}
              </button>
            )}
            <span className="seg" role="group" aria-label="Show">
              <button aria-pressed={show === "problems"} onClick={() => setShow("problems")}>
                Needs a look
              </button>
              <button aria-pressed={show === "all"} onClick={() => setShow("all")}>
                All
              </button>
            </span>
          </div>
        </header>
        {err && <p className="error">{err}</p>}

        {rep && (
          <section className={`card up-online ${rep.online ? "up-online-on" : ""}`}>
            <label className="ab-switch">
              <input type="checkbox" checked={rep.online} disabled={busy} onChange={(e) => setOnline(e.target.checked)} />
              <span>
                <strong>Look up newer versions online</strong>
                <span className="muted small">
                  {" "}
                  — once a day, Rackward asks GitHub, MikroTik, OpenWrt, the registries your container images come from
                  {rep.cves ? " and NVD (known CVEs)" : ""}. It sends the product and image names (and the image tags) it looks up,
                  never the versions you run or anything else about your lab. Proxmox, TrueNAS, UniFi and RouterOS report their own
                  updates without this.
                </span>
              </span>
            </label>
            {rep.online && rep.errors.length > 0 && (
              <details className="small up-errors">
                <summary className="bad">
                  {rep.errors.length} lookup{rep.errors.length === 1 ? "" : "s"} failed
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
            <h3>No versions read yet</h3>
            <p className="muted">
              Versions come from your sources: each device's OS or firmware, containers' images, media apps and DNS servers. Add sources on
              the <a href={href({ page: "sources" })}>Sources</a> page.
            </p>
          </section>
        )}

        {rep && rep.items.length > 0 && (
          <section className="card ip-card">
            <h3>Devices, containers and apps</h3>
            {items.length === 0 ? (
              <p className="muted bk-empty">
                Nothing known to need updating.{" "}
                {rep.summary.unknown > 0 && !rep.online && "Turn on online lookups to compare the rest with their newest releases."}
              </p>
            ) : (
              <table className="tbl ex-tbl">
                <thead>
                  <tr>
                    <th></th>
                    <th>What</th>
                    <th>Runs</th>
                    <th>Newest</th>
                    <th>CVEs</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((x) => {
                    const cves = x.cves ?? [];
                    const worst = cves[0];
                    const more = cves.length > 0 || !!x.notes || (x.packages ?? 0) > 0;
                    return (
                      <Fragment key={x.key}>
                        <tr
                          className={`${more ? "clickable" : ""} ${open === x.key ? "row-sel" : ""} ${x.status === "outdated" ? "row-warn" : ""}`}
                          onClick={() => more && setOpen(open === x.key ? null : x.key)}
                          aria-expanded={more ? open === x.key : undefined}
                        >
                          <td>
                            <span className={`ex-level ex-${statusLevel[x.status]}`}>{statusText[x.status]}</span>
                          </td>
                          <td>
                            <div>
                              {x.name} <span className="muted small">{kindText[x.kind] ?? x.kind}</span>
                            </div>
                            <div className="small">{where(x)}</div>
                          </td>
                          <td>
                            <span className="mono">{x.kind === "container" ? x.version.replace(/^.*:/, "") : x.version}</span>
                            {x.since && <div className="muted small">since {timeAgo(x.since)}</div>}
                          </td>
                          <td>
                            {x.latest ? (
                              <span className="mono up-latest">{x.latest}</span>
                            ) : x.status === "current" ? (
                              <span className="muted">same</span>
                            ) : (
                              <span className="muted">—</span>
                            )}
                            {x.from && (
                              <div className="muted small">
                                from {fromText[x.from] ?? x.from}
                                {(x.packages ?? 0) > 0 && ` · ${x.packages} packages waiting`}
                              </div>
                            )}
                          </td>
                          <td>
                            {worst ? (
                              <span className={`ex-level ex-${sevLevel(worst)}`}>
                                {cves.length} · {worst.severity?.toLowerCase() || worst.score}
                              </span>
                            ) : (
                              <span className="muted">—</span>
                            )}
                          </td>
                        </tr>
                        {open === x.key && (
                          <tr className="row-detail">
                            <td colSpan={5}>
                              {x.notes && <p className="small">{x.notes}</p>}
                              {x.url && (
                                <p className="small">
                                  <a href={x.url} target="_blank" rel="noreferrer">
                                    Release notes
                                  </a>
                                </p>
                              )}
                              {cves.length > 0 && (
                                <table className="tbl bk-copies">
                                  <thead>
                                    <tr>
                                      <th>CVE</th>
                                      <th>Score</th>
                                      <th>Fixed in</th>
                                      <th>What</th>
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
                                            {v.score ?? ""} {v.severity?.toLowerCase()}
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
                                  From NVD, matched on the version that runs. NVD lists versions loosely; check the vendor's advisory.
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

        {rep && rep.recent.length > 0 && (
          <section className="card ip-card">
            <h3>Latest version changes</h3>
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
