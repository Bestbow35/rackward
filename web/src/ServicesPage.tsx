// Services page (plan §11 screen 4): every service, its status, uptime bars
// for 24 h / 7 d / 30 d, and its check. Click a row for recent results and to
// edit or disable the check. Refetches on every live message (checks, events).
import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  api,
  HttpError,
  type CheckDTO,
  type HealthDTO,
  type ServiceDetail,
  type ServiceDTO,
  type ServiceEdit,
  type ServiceList,
  type UptimeBar,
  type UptimeWindow,
} from "./api";
import { diskSpace, fullest, runsFull } from "./fix";
import { UsedBar } from "./HealthPage";
import { Icon } from "./Icons";
import { SaveStatus, useSavedValue } from "./autosave";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, href, navigate } from "./route";
import { timeAgo } from "./time";
import { RemovedServices, Unchecked, useLooking } from "./UncheckedList";
import { useStream } from "./useStream";
import { RoutesCard } from "./DomainsPage";

const WINDOWS: UptimeWindow[] = ["24h", "7d", "30d"];

export function fmtPct(p: number | null | undefined): string {
  if (p === null || p === undefined) return "—";
  if (p === 100) return "100%";
  if (p >= 99.95) return "99.9+%";
  return `${p.toFixed(p >= 99 ? 2 : 1)}%`;
}

export function statusText(c: CheckDTO, present = true): string {
  if (!present) return "paused (device gone)";
  switch (c.status) {
    case "up":
      return c.fails > 0 ? `up, ${c.fails} failed` : "up";
    case "down":
      return "down";
    case "paused":
      return "paused";
    default:
      return c.fails > 0 ? `checking (${c.fails} failed)` : "not checked yet";
  }
}

/** services.checks: false in the config (M30): said on Services and on device pages. */
export function ChecksOffNote() {
  return (
    <p className="callout" role="note">
      <Icon name="info" size={16} />
      <span>
        Service checks are off in the config (<code>services.checks: false</code>): Rackward doesn't probe or check
        anything here and raises no service alerts, for labs where another tool does the monitoring. Services found
        before are kept, paused. Remove the line (or set it to <code>true</code>) and restart to turn checks on.
      </span>
    </p>
  );
}

export function StatusDot({ c }: { c: CheckDTO }) {
  const cls = c.status === "up" ? (c.fails > 0 ? "warn" : "up") : c.status === "down" ? "down" : "gone";
  return <span className={`dot dot-${cls}`} />;
}

function barClass(b: UptimeBar): string {
  if (b.pct === null) return "bar-none";
  if (b.pct >= 99.9) return "bar-up";
  if (b.pct >= 90) return "bar-part";
  return "bar-down";
}

function barTitle(b: UptimeBar, w: UptimeWindow): string {
  const start = new Date(b.start);
  const when =
    w === "24h"
      ? start.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
      : start.toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
  if (b.pct === null) return `${when}: no checks`;
  return `${when}: ${fmtPct(b.pct)} (${b.ok} ok, ${b.fail} failed)`;
}

export function UptimeBars({ bars, window: w }: { bars?: UptimeBar[]; window: UptimeWindow }) {
  if (!bars?.length) return null;
  return (
    <span className="ubars" role="img" aria-label={`uptime over ${w}`}>
      {bars.map((b) => (
        <span key={b.start} className={`ubar ${barClass(b)}`} title={barTitle(b, w)} />
      ))}
    </span>
  );
}

function checkText(c: CheckDTO): string {
  const kind = c.kind === "http" ? (c.target.startsWith("https") ? "HTTPS" : "HTTP") : c.kind.toUpperCase();
  return `${kind} ${c.target}`;
}

export function ServicesPage({ open, onLoggedOut }: { open?: number; onLoggedOut: () => void }) {
  const [win, setWin] = useState<UptimeWindow>("24h");
  const [list, setList] = useState<ServiceList | null>(null);
  const [health, setHealth] = useState<HealthDTO[]>([]);
  const [filter, setFilter] = useState("");
  const [onlyDown, setOnlyDown] = useState(false);
  const [err, setErr] = useState("");
  const [tick, setTick] = useState(0);

  const fail = useCallback(
    (e: unknown) => {
      if (e instanceof HttpError && e.status === 401) onLoggedOut();
      else setErr(e instanceof Error ? e.message : String(e));
    },
    [onLoggedOut],
  );
  const load = useCallback(() => {
    api
      .services(win)
      .then((l) => (setList(l), setErr("")))
      .catch(fail);
  }, [win, fail]);
  useEffect(load, [load]);
  useLooking(!!list?.unchecked?.some((u) => u.reason === "looking"), load);
  // How full the disks are. The page works without it.
  const loadHealth = useCallback(() => void api.health().then((r) => setHealth(r.items)).catch(() => undefined), []);
  useEffect(loadHealth, [loadHealth]);
  const reload = useCallback(() => (load(), setTick((t) => t + 1)), [load]);
  const stream = useStream({ onEvents: reload, onCycle: () => (reload(), loadHealth()), onChecks: reload, onError: () => undefined });

  const q = filter.trim().toLowerCase();
  const rows = (list?.services ?? []).filter(
    (s) =>
      (!onlyDown || s.check.status === "down") &&
      (q === "" || [s.device_name, s.name, s.check.target].some((x) => x?.toLowerCase().includes(q))),
  );
  const filling = diskSpace(health).filter((h) => runsFull(h.reasons)).length;
  const toggle = (id: number) => (open === id ? closeTo({ page: "services" }) : navigate({ page: "services", id }));

  return (
    <div className="page">
      <PageBar stream={stream} current="services" />
      <main className="page-body">
        <PageHeader
          title="Services"
          sub={
            list && (
              <>
                {list.checks_off ? "checks off" : list.services.length === 0 && !onlyDown ? "none found yet" : `${list.summary.up} up`}
                {list.summary.down > 0 && (
                  <>
                    {" · "}
                    <span className="bad">{list.summary.down} down</span>
                  </>
                )}
                {list.summary.unknown > 0 && ` · ${list.summary.unknown} not checked yet`}
                {list.summary.paused > 0 && ` · ${list.summary.paused} paused`}
                {filling > 0 && (
                  <>
                    {" · "}
                    <a href={href({ page: "health", tab: "space" })}>{filling === 1 ? "1 disk is filling up" : `${filling} disks are filling up`}</a>
                  </>
                )}
              </>
            )
          }
        />
        {err && <p className="error">{err}</p>}
        {list?.checks_off && <ChecksOffNote />}
        <section className="card">
          <div className="svc-tools">
            <span className="seg" role="group" aria-label="Uptime window">
              {WINDOWS.map((w) => (
                <button key={w} aria-pressed={w === win} onClick={() => setWin(w)}>
                  {w}
                </button>
              ))}
            </span>
            <input
              type="search"
              placeholder="Filter by device, service or target"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              aria-label="Filter services"
            />
            <label className="small">
              <input type="checkbox" checked={onlyDown} onChange={(e) => setOnlyDown(e.target.checked)} /> only down
            </label>
          </div>
          {list && list.services.length === 0 && !list.checks_off && (
            <p className="muted">
              No services yet. Rackward looks for them on running VMs and containers with a known IP address (it tries common
              service ports), and at the ports Docker containers publish. The first scan runs a minute or so after start-up.
              Services you add under{" "}
              <code>services.manual</code> in the config show up here too.
            </p>
          )}
          {rows.length > 0 && (
            <table className="tbl svc-tbl">
              <thead>
                <tr>
                  <th>Status</th>
                  <th>Device</th>
                  <th>Service</th>
                  <th>Check</th>
                  <th>Last result</th>
                  <th>Disk</th>
                  <th className="num">Uptime {win}</th>
                  <th>{win === "24h" ? "Last 24 hours" : `Last ${win.replace("d", " days")}`}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((s) => (
                  <ServiceRow key={s.id} s={s} disk={fullest(s.device_id, health)} win={win} open={open === s.id} onToggle={() => toggle(s.id)} />
                ))}
              </tbody>
            </table>
          )}
          {open !== undefined && !rows.some((s) => s.id === open) && list && (
            <ServicePanel id={open} win={win} tick={tick} onChanged={load} onError={fail} />
          )}
          {!onlyDown && list?.unchecked && (
            <Unchecked list={list.unchecked} filter={filter} canAdd={!!list.can_add_port} onChanged={load} />
          )}
          {!onlyDown && list?.removed && <RemovedServices list={list.removed} filter={filter} onChanged={load} />}
        </section>
      </main>
    </div>
  );
}

function ServiceRow({ s, disk, win, open, onToggle }: { s: ServiceDTO; disk?: HealthDTO; win: UptimeWindow; open: boolean; onToggle: () => void }) {
  const c = s.check;
  return (
    <>
      <tr className={`clickable ${open ? "row-sel" : ""} ${c.status === "down" ? "row-down" : ""}`} onClick={onToggle}>
        <td>
          <StatusDot c={c} /> {statusText(c, s.device_present)}
          {c.status === "down" && c.since && <div className="muted small">since {timeAgo(c.since)}</div>}
        </td>
        <td>
          {s.device_id ? (
            <a className="linklike" href={href({ page: "device", id: s.device_id })} onClick={(e) => e.stopPropagation()}>
              {s.device_name || s.device_id}
            </a>
          ) : (
            <span className="muted">—</span>
          )}
        </td>
        <td>
          {s.name}
          {s.source === "manual" && <span className="badge">config</span>}
          {c.manual && s.source !== "manual" && <span className="badge">edited</span>}
        </td>
        <td className="mono small">
          {s.open_url ? (
            <a className="linklike" href={s.open_url} target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()} title={s.open_url}>
              {s.open_url}
            </a>
          ) : (
            checkText(c)
          )}
          {c.insecure && (
            <span className="badge badge-warn" title="The TLS certificate isn't verified (self-signed, or not issued for this address)">
              cert not verified
            </span>
          )}
        </td>
        <td className="small">
          {c.last_ts ? (
            <>
              <span className={c.last_ok ? "" : "bad"}>{c.last_detail}</span>
              {c.last_latency_ms !== null && c.last_ok && <span className="muted nowrap"> · {c.last_latency_ms.toFixed(1)} ms</span>}
              <div className="muted">{timeAgo(c.last_ts)}</div>
            </>
          ) : (
            <span className="muted">—</span>
          )}
        </td>
        <td className="small">
          {disk ? (
            <a
              className="svc-disk"
              href={href({ page: "health", tab: "space" })}
              onClick={(e) => e.stopPropagation()}
              title={`${disk.kind === "filesystem" ? "Disk space on" : disk.kind === "pool" ? "Pool" : "Storage"} ${disk.name} of ${disk.device_name}`}
            >
              <UsedBar pct={disk.used_pct} status={disk.status} reasons={disk.reasons} /> {Math.round(disk.used_pct!)}%
            </a>
          ) : (
            <span className="muted">—</span>
          )}
        </td>
        <td className="num">{fmtPct(s.uptime[win])}</td>
        <td>
          <UptimeBars bars={s.bars} window={win} />
        </td>
      </tr>
      {open && (
        <tr className="row-detail">
          <td colSpan={8}>
            <ServicePanel id={s.id} win={win} tick={0} />
          </td>
        </tr>
      )}
    </>
  );
}

// ServicePanel: recent results and the check editor for one service.
function ServicePanel({
  id,
  win,
  tick,
  onChanged,
  onError,
}: {
  id: number;
  win: UptimeWindow;
  tick: number;
  onChanged?: () => void;
  onError?: (e: unknown) => void;
}) {
  const [d, setD] = useState<ServiceDetail | null>(null);
  const [err, setErr] = useState("");
  const [editing, setEditing] = useState(false);
  const load = useCallback(() => {
    api
      .service(id, win)
      .then((x) => (setD(x), setErr("")))
      .catch((e: unknown) => {
        setErr(e instanceof Error ? e.message : String(e));
        onError?.(e);
      });
  }, [id, win, onError]);
  useEffect(load, [load, tick]);
  // Keep the open panel fresh while the list refetches.
  useEffect(() => {
    const t = window.setInterval(load, 15000);
    return () => window.clearInterval(t);
  }, [load]);

  if (err) return <p className="error">{err}</p>;
  if (!d) return <p className="muted">Loading…</p>;
  const c = d.check;
  const save = async (edit: ServiceEdit) => {
    try {
      setD(await api.editService(id, edit));
      setEditing(false);
      onChanged?.();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };
  return (
    <div className="svc-panel">
      <div className="svc-panel-cols">
        <div>
          <dl className="facts">
            <div>
              <dt>Uptime</dt>
              <dd>
                24 h {fmtPct(d.uptime["24h"])} · 7 d {fmtPct(d.uptime["7d"])} · 30 d {fmtPct(d.uptime["30d"])}
              </dd>
            </div>
            {d.p95_ms !== null && (
              <div>
                <dt>p95 latency (24 h)</dt>
                <dd>{d.p95_ms.toFixed(1)} ms</dd>
              </div>
            )}
            <div>
              <dt>Check</dt>
              <dd className="mono">
                {checkText(c)} every {c.interval_s}s, timeout {c.timeout_s}s
                {c.kind === "http" && ` · expects ${c.expect || "200-499"}`}
              </dd>
            </div>
            <div>
              <dt>Found by</dt>
              <dd>
                {d.source === "manual" ? "config file (services.manual)" : "port probe of the guest"}
                {d.first_seen && ` · first ${timeAgo(d.first_seen)}`}
                {d.last_seen && d.source !== "manual" && ` · last seen open ${timeAgo(d.last_seen)}`}
              </dd>
            </div>
            {c.since && (
              <div>
                <dt>Status since</dt>
                <dd>{new Date(c.since).toLocaleString()}</dd>
              </div>
            )}
          </dl>
          <div className="svc-actions">
            <button onClick={() => save({ enabled: !c.enabled })}>{c.enabled ? "Disable check" : "Enable check"}</button>
            {d.source !== "manual" && <button onClick={() => setEditing((x) => !x)}>{editing ? "Close the editor" : "Edit check"}</button>}
            {c.manual && d.source !== "manual" && (
              <button onClick={() => save({ reset: true })} title="Discovery updates the target again (e.g. a new IP)">
                Hand back to discovery
              </button>
            )}
            <a className="button" href={href({ page: "services", id })} onClick={(e) => e.stopPropagation()}>
              Link
            </a>
            {d.source !== "manual" && (
              <button
                onClick={async () => {
                  const where = d.device_name ? ` on ${d.device_name}` : "";
                  if (!window.confirm(`Remove "${d.name}"${where} and its history? Rackward won't look for it again. You can bring it back under the list.`))
                    return;
                  try {
                    await api.removeService(id);
                    onChanged?.();
                    closeTo({ page: "services" });
                  } catch (e) {
                    setErr(e instanceof Error ? e.message : String(e));
                  }
                }}
                title="For a service you don't want checked. It stays removed until you bring it back."
              >
                Remove
              </button>
            )}
          </div>
          {editing && (
            <CheckEditor c={c} onDone={() => setEditing(false)}
              onSave={async (e) => {
                setD(await api.editService(id, e));
                onChanged?.();
              }} />
          )}
          <RoutesCard serviceId={d.id} />
        </div>
        <div>
          <h4>Recent results</h4>
          <ul className="results">
            {d.results.slice(0, 20).map((r) => (
              <li key={r.ts + r.detail}>
                <span className={`dot dot-${r.ok ? "up" : "down"}`} />
                <time className="mono small">{new Date(r.ts).toLocaleTimeString()}</time>
                <span className={r.ok ? "" : "bad"}>{r.detail}</span>
                {r.ok && r.latency_ms !== null && <span className="muted small">{r.latency_ms.toFixed(1)} ms</span>}
              </li>
            ))}
            {d.results.length === 0 && <li className="muted">No results yet.</li>}
          </ul>
        </div>
      </div>
    </div>
  );
}

/** A check's settings; they save by themselves (decision 0075). */
function CheckEditor({ c, onSave, onDone }: { c: CheckDTO; onSave: (e: ServiceEdit) => Promise<void>; onDone: () => void }) {
  const [kind, setKind] = useState(c.kind);
  const [target, setTarget] = useState(c.target);
  const [expect, setExpect] = useState(c.expect ?? "");
  const [intervalS, setIntervalS] = useState(String(c.interval_s));
  const [timeoutS, setTimeoutS] = useState(String(c.timeout_s));
  const [insecure, setInsecure] = useState(c.insecure);
  const edit: ServiceEdit = {
    kind,
    target,
    expect: kind === "http" ? expect : "",
    interval_s: Number(intervalS),
    timeout_s: Number(timeoutS),
    insecure: kind === "http" ? insecure : false,
  };
  const saver = useSavedValue(edit, onSave, {
    delay: 900,
    valid: (x) => x.target!.trim() !== "" && x.interval_s! >= 5 && x.timeout_s! >= 1,
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void saver.flush();
  };
  return (
    <form className="svc-edit" onSubmit={submit}>
      <label>
        Kind
        <select value={kind} onChange={(e) => setKind(e.target.value as CheckDTO["kind"])}>
          <option value="http">HTTP(S)</option>
          <option value="tcp">TCP connect</option>
          <option value="icmp">ICMP ping</option>
        </select>
      </label>
      <label className="grow">
        Target
        <input value={target} onChange={(e) => setTarget(e.target.value)} className="mono" />
      </label>
      {kind === "http" && (
        <label>
          Expected status
          <input value={expect} placeholder="200-499" onChange={(e) => setExpect(e.target.value)} />
        </label>
      )}
      <label>
        Every (s)
        <input type="number" min={5} value={intervalS} onChange={(e) => setIntervalS(e.target.value)} />
      </label>
      <label>
        Timeout (s)
        <input type="number" min={1} value={timeoutS} onChange={(e) => setTimeoutS(e.target.value)} />
      </label>
      {kind === "http" && (
        <label className="small">
          <input type="checkbox" checked={insecure} onChange={(e) => setInsecure(e.target.checked)} /> don't verify the
          certificate
        </label>
      )}
      <button type="button" className="primary" onClick={() => void saver.flush().then(onDone)}>
        Done
      </button>
      <SaveStatus state={saver.state} error={saver.error} />
      {saver.invalid && <span className="warn-text small">Not saved until it has a target, runs every 5 s or more and waits 1 s or more.</span>}
      <p className="muted small">
        Changes save by themselves. An edited check keeps its settings: discovery won't change its target any more.
      </p>
    </form>
  );
}
