// Configs (M20, decision 0035): every device configuration Rackward reads
// with its read-only access (SwitchOS backups, RouterOS, UniFi settings,
// OPNsense config.xml, OpenWrt UCI, Proxmox guest configs), every version
// kept, side-by-side diffs, and any version to download. Secrets are masked
// before anything is stored.
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import {
  api,
  configTextURL,
  HttpError,
  type ConfigDiff,
  type ConfigInfo,
  type ConfigsReport,
  type ConfigVersion,
  type DiffRow,
  type EventDTO,
} from "./api";
import { PageBar } from "./Shell";
import { href } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

export function when(iso: string): string {
  const d = new Date(iso);
  return Number.isFinite(d.getTime())
    ? d.toLocaleString(undefined, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })
    : "";
}

function bytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

/** The link from a config_changed event to its diff. */
export function changeHref(e: EventDTO): string | null {
  const key = e.after?.config;
  const to = e.after?.hash;
  if (typeof key !== "string" || typeof to !== "string") return null;
  const from = typeof e.before?.hash === "string" ? (e.before.hash as string) : undefined;
  return href({ page: "configs", key, to, from });
}

export function lineStat(added: number, removed: number) {
  return (
    <span className="cf-stat">
      {added > 0 && <span className="cf-add">+{added}</span>}
      {removed > 0 && <span className="cf-rm">−{removed}</span>}
      {added === 0 && removed === 0 && <span className="muted">first</span>}
    </span>
  );
}

export function ConfigsPage({ onLoggedOut, cfgKey, to, from }: { onLoggedOut: () => void; cfgKey?: string; to?: string; from?: string }) {
  const [rep, setRep] = useState<ConfigsReport | null>(null);
  const [err, setErr] = useState("");
  const fail = useCallback(
    (x: unknown, what: string) => {
      if (x instanceof HttpError && x.status === 401) onLoggedOut();
      else setErr(x instanceof HttpError ? x.message : what);
    },
    [onLoggedOut],
  );
  const load = useCallback(() => {
    api
      .configs()
      .then((r) => (setRep(r), setErr("")))
      .catch((x) => fail(x, "Could not load the configs."));
  }, [fail]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: load, onCycle: load, onError: () => undefined });

  return (
    <div className="page">
      <PageBar stream={stream} current="configs" />
      <main className="page-body">
        {err && <p className="error">{err}</p>}
        {cfgKey ? (
          <ConfigView cfgKey={cfgKey} to={to} from={from} fail={fail} refresh={rep} />
        ) : (
          <ConfigList rep={rep} />
        )}
      </main>
    </div>
  );
}

function ConfigList({ rep }: { rep: ConfigsReport | null }) {
  const devices = useMemo(() => new Set((rep?.configs ?? []).map((c) => c.device_id || c.source)).size, [rep]);
  const last = useMemo(() => {
    let t = "";
    for (const c of rep?.configs ?? []) if (c.versions > 1 && c.since > t) t = c.since;
    return t;
  }, [rep]);
  return (
    <>
      <header className="dev-head">
        <div className="dev-head-text">
          <h1>Configs</h1>
          {rep && rep.configs.length > 0 && (
            <div className="muted dev-head-sub">
              {rep.configs.length} config{rep.configs.length === 1 ? "" : "s"} from {devices} device{devices === 1 ? "" : "s"}
              {last && <> · last change {timeAgo(last)}</>}
            </div>
          )}
        </div>
      </header>

      {rep && rep.configs.length === 0 && (
        <section className="card">
          <h3>No configs read yet</h3>
          <p className="muted">
            Configs come from your sources, read with the access they already have: SwitchOS backups, RouterOS, UniFi device and site
            settings, OPNsense's config.xml, OpenWrt's UCI files and Proxmox guest configs. Add one on the{" "}
            <a href={href({ page: "sources" })}>Sources</a> page; its config shows here after the next cycle.
          </p>
        </section>
      )}

      {rep && rep.recent.length > 0 && (
        <section className="card ip-card">
          <h3>Latest changes</h3>
          <table className="tbl">
            <tbody>
              {rep.recent.slice(0, 12).map((e) => {
                const h = changeHref(e);
                return (
                  <tr key={e.id}>
                    <td className="muted small nowrap" title={when(e.ts)}>
                      {timeAgo(e.ts)}
                    </td>
                    <td>{h ? <a href={h}>{e.summary}</a> : e.summary}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </section>
      )}

      {rep && rep.configs.length > 0 && (
        <section className="card ip-card">
          <h3>Every config</h3>
          <table className="tbl ex-tbl">
            <thead>
              <tr>
                <th>Device</th>
                <th>Config</th>
                <th>Versions</th>
                <th>This version since</th>
                <th>Size</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {rep.configs.map((c) => (
                <tr key={c.key}>
                  <td>
                    {c.device_id ? <a href={href({ page: "device", id: c.device_id })}>{c.device_name || c.device_id}</a> : c.source}
                  </td>
                  <td>
                    <a href={href({ page: "configs", key: c.key })}>{c.name}</a>
                    {c.masked > 0 && <span className="muted small"> · {c.masked} secret{c.masked === 1 ? "" : "s"} masked</span>}
                  </td>
                  <td>{c.versions}</td>
                  <td className="muted small" title={when(c.since)}>
                    {timeAgo(c.since)}
                  </td>
                  <td className="muted small">{bytes(c.size)}</td>
                  <td className="nowrap">
                    <a className="small" href={configTextURL(c.key, undefined, true)} download>
                      Download
                    </a>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
    </>
  );
}

function ConfigView({
  cfgKey,
  to,
  from,
  fail,
  refresh,
}: {
  cfgKey: string;
  to?: string;
  from?: string;
  fail: (x: unknown, what: string) => void;
  refresh: unknown;
}) {
  const [info, setInfo] = useState<ConfigInfo | null>(null);
  const [versions, setVersions] = useState<ConfigVersion[]>([]);
  const [diff, setDiff] = useState<ConfigDiff | null>(null);
  const [whole, setWhole] = useState(false);
  const [missing, setMissing] = useState(false);

  useEffect(() => {
    api
      .configVersions(cfgKey)
      .then((r) => (setInfo(r.config), setVersions(r.versions), setMissing(false)))
      .catch((x) => (x instanceof HttpError && x.status === 404 ? setMissing(true) : fail(x, "Could not load the config.")));
  }, [cfgKey, fail, refresh]);

  const target = to || info?.hash;
  useEffect(() => {
    if (!target) return;
    api
      .configDiff(cfgKey, target, from, whole ? "all" : 3)
      .then(setDiff)
      .catch((x) => fail(x, "Could not load the diff."));
  }, [cfgKey, target, from, whole, fail]);

  if (missing)
    return (
      <section className="card">
        <h3>No such config</h3>
        <p className="muted">
          It may belong to a device that was removed. <a href={href({ page: "configs" })}>All configs</a>
        </p>
      </section>
    );
  if (!info) return null;
  const idx = versions.findIndex((v) => v.hash === target);
  const selected = idx >= 0 ? versions[idx] : undefined;
  const fromVersion = diff?.from ? versions.find((v) => v.hash === diff.from) : undefined;
  const pick = (v: ConfigVersion) => {
    location.hash = href({ page: "configs", key: cfgKey, to: v.hash });
  };
  const compareWith = (hash: string) => {
    location.hash = href({ page: "configs", key: cfgKey, to: target, from: hash });
  };

  return (
    <>
      <header className="dev-head">
        <div className="dev-head-text">
          <div className="small">
            <a href={href({ page: "configs" })}>Configs</a>
          </div>
          <h1>
            {info.device_id ? (
              <a href={href({ page: "device", id: info.device_id })}>{info.device_name || info.device_id}</a>
            ) : (
              info.source
            )}{" "}
            · {info.name}
          </h1>
          <div className="muted dev-head-sub">
            {info.versions} version{info.versions === 1 ? "" : "s"} · read {timeAgo(info.checked)}
            {info.masked > 0 && (
              <>
                {" "}
                · {info.masked} secret{info.masked === 1 ? "" : "s"} masked
              </>
            )}
          </div>
        </div>
        <div className="dev-head-actions">
          <a className="button" href={configTextURL(cfgKey, target, true)} download>
            Download this version
          </a>
        </div>
      </header>

      <div className="cf-layout">
        <section className="card cf-versions">
          <h3>Versions</h3>
          <ul className="plain">
            {versions.map((v, i) => (
              <li key={v.id}>
                <button className={`cf-version ${v.hash === target ? "cf-version-on" : ""}`} onClick={() => pick(v)} aria-current={v.hash === target ? "true" : undefined}>
                  <span>{when(v.at)}</span>
                  <span className="small">
                    {i === versions.length - 1 ? <span className="muted">first read</span> : lineStat(v.added, v.removed)}
                    {i === 0 && <span className="muted"> · current</span>}
                  </span>
                </button>
              </li>
            ))}
          </ul>
          {versions.length >= 500 && <p className="muted small">The 500 newest versions are kept.</p>}
        </section>

        <section className="card cf-diff-card">
          <div className="cf-diff-head">
            <div>
              <h3>
                {diff && diff.from
                  ? `Changes since ${fromVersion ? when(fromVersion.at) : "the version compared"}`
                  : selected && idx === versions.length - 1
                    ? "First version read"
                    : "Whole file"}
              </h3>
              {diff && (diff.added > 0 || diff.removed > 0) && diff.from && (
                <div className="small">
                  {lineStat(diff.added, diff.removed)}
                  {diff.sections.length > 0 && <span className="muted"> in {diff.sections.slice(0, 8).join(", ")}</span>}
                  {diff.sections.length > 8 && <span className="muted"> and {diff.sections.length - 8} more</span>}
                </div>
              )}
            </div>
            <div className="cf-diff-tools">
              {versions.length > 1 && (
                <label className="small">
                  Compare with{" "}
                  <select value={diff?.from ?? ""} onChange={(e) => compareWith(e.target.value)}>
                    <option value="">nothing (show the file)</option>
                    {versions
                      .filter((v) => v.hash !== target)
                      .map((v) => (
                        <option key={v.id} value={v.hash}>
                          {when(v.at)}
                        </option>
                      ))}
                  </select>
                </label>
              )}
              {diff?.from && (
                <span className="seg" role="group" aria-label="Show">
                  <button aria-pressed={!whole} onClick={() => setWhole(false)}>
                    Changes
                  </button>
                  <button aria-pressed={whole} onClick={() => setWhole(true)}>
                    Whole file
                  </button>
                </span>
              )}
            </div>
          </div>
          {diff && <DiffTable diff={diff} onExpand={() => setWhole(true)} />}
          {info.masked > 0 && (
            <p className="muted small">
              Secrets are masked before anything is stored: <span className="mono">[masked 3fa1]</span>. The four characters change when the
              secret does, so a new password shows as a changed line without being readable. Downloads are masked too: put the secrets back
              before restoring one.
            </p>
          )}
        </section>
      </div>
    </>
  );
}

function DiffTable({ diff, onExpand }: { diff: ConfigDiff; onExpand: () => void }) {
  const single = !diff.from;
  if (diff.from && diff.added === 0 && diff.removed === 0) return <p className="muted">The two versions are the same.</p>;
  return (
    <div className="cf-scroll">
      <table className={`cf-diff ${single ? "cf-single" : ""}`}>
        <colgroup>
          <col className="cf-ncol" />
          <col />
          {!single && (
            <>
              <col className="cf-ncol" />
              <col />
            </>
          )}
        </colgroup>
        <tbody>
          {diff.rows.map((r, i) => (
            <Fragment key={i}>{single ? <SingleRow r={r} /> : <PairRow r={r} onExpand={onExpand} />}</Fragment>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function SingleRow({ r }: { r: DiffRow }) {
  const c = r.right ?? r.left;
  if (!c) return null;
  return (
    <tr>
      <td className="cf-n">{c.n}</td>
      <td className="cf-t">{c.text}</td>
    </tr>
  );
}

function PairRow({ r, onExpand }: { r: DiffRow; onExpand: () => void }) {
  if (r.kind === "skip")
    return (
      <tr className="cf-skip">
        <td colSpan={4}>
          <button className="linklike small" onClick={onExpand}>
            ⋯ {r.skip} unchanged line{r.skip === 1 ? "" : "s"}
          </button>
        </td>
      </tr>
    );
  const left = r.kind === "removed" || r.kind === "changed" ? "cf-del" : r.kind === "added" ? "cf-none" : "";
  const right = r.kind === "added" || r.kind === "changed" ? "cf-ins" : r.kind === "removed" ? "cf-none" : "";
  return (
    <tr>
      <td className={`cf-n ${left}`}>{r.left?.n ?? ""}</td>
      <td className={`cf-t ${left}`}>{r.left?.text ?? ""}</td>
      <td className={`cf-n ${right}`}>{r.right?.n ?? ""}</td>
      <td className={`cf-t ${right}`}>{r.right?.text ?? ""}</td>
    </tr>
  );
}
