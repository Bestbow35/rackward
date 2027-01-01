// Services page (plan §11 screen 4): every service, its status, uptime bars
// for 24 h / 7 d / 30 d, and its check. Click a row for recent results and to
// edit or disable the check. Refetches on every live message (checks, events).
import { connectionText } from "./sourceDiagnostic";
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
import { language, tc, tn, tr } from "./i18n";
import { rich } from "./rich";
import { SaveStatus, useSavedValue } from "./autosave";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, href, navigate } from "./route";
import { timeAgo } from "./time";
import { RemovedServices, Unchecked, useLooking } from "./UncheckedList";
import { useStream } from "./useStream";
import { RoutesCard } from "./DomainsPage";
import { useCanEdit } from "./role";
import { clockTime, dateTime } from "./timeFormat";

const WINDOWS: UptimeWindow[] = ["24h", "7d", "30d"];

// Window keys go to the server unchanged. Only the labels are translated.
function windowLabel(w: UptimeWindow): string {
  return w === "24h" ? tr("24h") : w === "7d" ? tr("7d") : tr("30d");
}

// Keep the original rounding, including values right on the edge of a percentage band.
const fixed = (digits: number) => {
  const format = new Intl.NumberFormat(language, { minimumFractionDigits: digits, maximumFractionDigits: digits, useGrouping: false });
  return (value: number) => format.format(Number(value.toFixed(digits)));
};
const tenths = fixed(1);
const hundredths = fixed(2);

export function fmtPct(p: number | null | undefined): string {
  if (p === null || p === undefined) return "—";
  if (p === 100) return tr("{value}%", { value: 100 });
  if (p >= 99.95) return tr("{value}+%", { value: tenths(99.9) });
  return tr("{value}%", { value: p >= 99 ? hundredths(p) : tenths(p) });
}

// Known results from internal/checks/probe.go. Keep status codes and any
// additional diagnostic from the system or the remote service verbatim.
export function checkDetail(detail?: string): string {
  if (!detail) return "";
  switch (detail) {
    case "connected": return tr("connected");
    case "echo reply": return tr("echo reply");
    case "connection refused": return tr("connection refused");
    case "host unreachable": return tr("host unreachable");
    case "network unreachable": return tr("network unreachable");
    case "connection reset": return tr("connection reset");
    case "unknown target": return tr("unknown target");
    case "ICMP not permitted: allow unprivileged ping (net.ipv4.ping_group_range) or grant CAP_NET_RAW":
      return tr("ICMP not permitted: allow unprivileged ping (net.ipv4.ping_group_range) or grant CAP_NET_RAW");
  }
  const http = /^(HTTP \d{3}) \(expected (.+)\)$/.exec(detail);
  if (http) return tr("{status} (expected {expected})", { status: http[1]!, expected: http[2]! });
  if (detail.startsWith("timeout after ")) return tr("timeout after {time}", { time: detail.slice("timeout after ".length) });
  if (detail.startsWith("no echo reply within ")) return tr("no echo reply within {time}", { time: detail.slice("no echo reply within ".length) });
  if (detail.startsWith("TLS certificate not trusted: ")) return tr("TLS certificate not trusted: {reason}", { reason: connectionText(detail.slice("TLS certificate not trusted: ".length)) });
  if (detail.startsWith("bad URL ")) return tr("bad URL {url}", { url: detail.slice("bad URL ".length) });
  return connectionText(detail);
}

export function statusText(c: CheckDTO, present = true): string {
  if (!present) return tr("paused (device gone)");
  switch (c.status) {
    case "up":
      return c.fails > 0 ? tn(c.fails, "up, {n} failed", "up, {n} failed") : tc("status", "up");
    case "down":
      return tc("status", "down");
    case "paused":
      return tr("paused");
    default:
      return c.fails > 0 ? tn(c.fails, "checking ({n} failed)", "checking ({n} failed)") : tr("not checked yet");
  }
}

/** services.checks: false in the config (M30): said on Services and on device pages. */
export function ChecksOffNote() {
  return (
    <p className="callout" role="note">
      <Icon name="info" size={16} />
      <span>
        {rich("Service checks are off in the config ({setting}): Rackward doesn't probe or check anything here and raises no service alerts, for labs where another tool does the monitoring. Services found before are kept, paused. Remove the line (or set it to {enabled}) and restart to turn checks on.", {
          setting: <code>services.checks: false</code>, enabled: <code>true</code>,
        })}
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
      ? clockTime(start, { hour: "2-digit", minute: "2-digit" }, language === "en" ? undefined : language)
      : dateTime(start, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }, language === "en" ? undefined : language);
  if (b.pct === null) return tr("{when}: no checks", { when });
  return tr("{when}: {pct} ({ok}, {failed})", {
    when, pct: fmtPct(b.pct),
    ok: tn(b.ok, "{n} ok", "{n} ok"),
    failed: tn(b.fail, "{n} failed", "{n} failed"),
  });
}

export function UptimeBars({ bars, window: w }: { bars?: UptimeBar[]; window: UptimeWindow }) {
  if (!bars?.length) return null;
  return (
    <span className="ubars" role="img" aria-label={tr("uptime over {window}", { window: windowLabel(w) })}>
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
          title={tr("Services")}
          sub={
            list && (
              <>
                {list.checks_off ? tr("checks off") : list.services.length === 0 && !onlyDown ? tr("none found yet") : tr("{n} up", { n: list.summary.up })}
                {list.summary.down > 0 && (
                  <>
                    {" · "}
                    <span className="bad">{tr("{n} down", { n: list.summary.down })}</span>
                  </>
                )}
                {list.summary.unknown > 0 && <> · {tn(list.summary.unknown, "{n} not checked yet", "{n} not checked yet")}</>}
                {list.summary.paused > 0 && <> · {tr("{n} paused", { n: list.summary.paused })}</>}
                {filling > 0 && (
                  <>
                    {" · "}
                    <a href={href({ page: "health", tab: "space" })}>{tn(filling, "{n} disk is filling up", "{n} disks are filling up")}</a>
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
            <span className="seg" role="group" aria-label={tr("Uptime window")}>
              {WINDOWS.map((w) => (
                <button key={w} aria-pressed={w === win} onClick={() => setWin(w)}>
                  {windowLabel(w)}
                </button>
              ))}
            </span>
            <input
              type="search"
              placeholder={tr("Filter by device, service or target")}
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              aria-label={tr("Filter services")}
            />
            <label className="small">
              <input type="checkbox" checked={onlyDown} onChange={(e) => setOnlyDown(e.target.checked)} /> {tr("only down")}
            </label>
          </div>
          {list && list.services.length === 0 && !list.checks_off && (
            <p className="muted">
              {rich("No services yet. Rackward looks for them on running VMs and containers with a known IP address (it tries common service ports), and at the ports Docker containers publish. The first scan runs a minute or so after start-up. Services you add under {setting} in the config show up here too.", {
                setting: <code>services.manual</code>,
              })}
            </p>
          )}
          {rows.length > 0 && (
            <table className="tbl svc-tbl">
              <thead>
                <tr>
                  <th>{tr("Status")}</th>
                  <th>{tr("Device")}</th>
                  <th>{tr("Service")}</th>
                  <th>{tr("Check")}</th>
                  <th>{tr("Last result")}</th>
                  <th>{tr("Disk")}</th>
                  <th className="num">{tr("Uptime {window}", { window: windowLabel(win) })}</th>
                  <th>{win === "24h" ? tr("Last 24 hours") : tn(parseInt(win, 10), "Last {n} day", "Last {n} days")}</th>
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

function diskTitle(disk: HealthDTO): string {
  const values = { name: disk.name, device: disk.device_name };
  if (disk.kind === "filesystem") return tr("Disk space on {name} of {device}", values);
  if (disk.kind === "pool") return tr("Pool {name} of {device}", values);
  return tr("Storage {name} of {device}", values);
}

function ServiceRow({ s, disk, win, open, onToggle }: { s: ServiceDTO; disk?: HealthDTO; win: UptimeWindow; open: boolean; onToggle: () => void }) {
  const c = s.check;
  return (
    <>
      <tr className={`clickable ${open ? "row-sel" : ""} ${c.status === "down" ? "row-down" : ""}`} onClick={onToggle}>
        <td>
          <StatusDot c={c} /> {statusText(c, s.device_present)}
          {c.status === "down" && c.since && <div className="muted small">{tr("since {when}", { when: timeAgo(c.since) })}</div>}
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
          {s.source === "manual" && <span className="badge">{tr("config")}</span>}
          {c.manual && s.source !== "manual" && <span className="badge">{tr("edited")}</span>}
        </td>
        <td className="mono small">
          {checkText(c)}
          {c.insecure && (
            <span className="badge badge-warn" title={tr("The TLS certificate isn't verified (self-signed, or not issued for this address)")}>
              {tr("cert not verified")}
            </span>
          )}
        </td>
        <td className="small">
          {c.last_ts ? (
            <>
              <span className={c.last_ok ? "" : "bad"}>{checkDetail(c.last_detail)}</span>
              {c.last_latency_ms !== null && c.last_ok && <span className="muted nowrap"> · {tr("{value} ms", { value: tenths(c.last_latency_ms) })}</span>}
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
              title={diskTitle(disk)}
            >
              <UsedBar pct={disk.used_pct} status={disk.status} reasons={disk.reasons} /> {tr("{value}%", { value: Math.round(disk.used_pct!) })}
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
  const edits = useCanEdit();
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
  if (!d) return <p className="muted">{tr("Loading…")}</p>;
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
              <dt>{tr("Uptime")}</dt>
              <dd>
                {tr("24 h {day} · 7 d {week} · 30 d {month}", {
                  day: fmtPct(d.uptime["24h"]), week: fmtPct(d.uptime["7d"]), month: fmtPct(d.uptime["30d"]),
                })}
              </dd>
            </div>
            {d.p95_ms !== null && (
              <div>
                <dt>{tr("p95 latency (24 h)")}</dt>
                <dd>{tr("{value} ms", { value: tenths(d.p95_ms) })}</dd>
              </div>
            )}
            <div>
              <dt>{tr("Check")}</dt>
              <dd className="mono">
                {tr("{check} every {interval}s, timeout {timeout}s", { check: checkText(c), interval: c.interval_s, timeout: c.timeout_s })}
                {c.kind === "http" && <> · {tr("expects {status}", { status: c.expect || "200-499" })}</>}
              </dd>
            </div>
            <div>
              <dt>{tr("Found by")}</dt>
              <dd>
                {d.source === "manual" ? tr("config file ({setting})", { setting: "services.manual" }) : tr("port probe of the guest")}
                {d.first_seen && <> · {tr("first {when}", { when: timeAgo(d.first_seen) })}</>}
                {d.last_seen && d.source !== "manual" && <> · {tr("last seen open {when}", { when: timeAgo(d.last_seen) })}</>}
              </dd>
            </div>
            {c.since && (
              <div>
                <dt>{tr("Status since")}</dt>
                <dd>{dateTime(new Date(c.since), undefined, language === "en" ? undefined : language)}</dd>
              </div>
            )}
          </dl>
          <div className="svc-actions">
            {edits && <button onClick={() => save({ enabled: !c.enabled })}>{c.enabled ? tr("Disable check") : tr("Enable check")}</button>}
            {edits && d.source !== "manual" && <button onClick={() => setEditing((x) => !x)}>{editing ? tr("Close the editor") : tr("Edit check")}</button>}
            {edits && c.manual && d.source !== "manual" && (
              <button onClick={() => save({ reset: true })} title={tr("Discovery updates the target again (e.g. a new IP)")}>
                {tr("Hand back to discovery")}
              </button>
            )}
            <a className="button" href={href({ page: "services", id })} onClick={(e) => e.stopPropagation()}>
              {tr("Link")}
            </a>
            {edits && d.source !== "manual" && (
              <button
                onClick={async () => {
                  const question = d.device_name
                    ? tr('Remove "{name}" on {device} and its history? Rackward won\'t look for it again. You can bring it back under the list.', { name: d.name, device: d.device_name })
                    : tr('Remove "{name}" and its history? Rackward won\'t look for it again. You can bring it back under the list.', { name: d.name });
                  if (!window.confirm(question)) return;
                  try {
                    await api.removeService(id);
                    onChanged?.();
                    closeTo({ page: "services" });
                  } catch (e) {
                    setErr(e instanceof Error ? e.message : String(e));
                  }
                }}
                title={tr("For a service you don't want checked. It stays removed until you bring it back.")}
              >
                {tr("Remove")}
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
          <h4>{tr("Recent results")}</h4>
          <ul className="results">
            {d.results.slice(0, 20).map((r) => (
              <li key={r.ts + r.detail}>
                <span className={`dot dot-${r.ok ? "up" : "down"}`} />
                <time className="mono small">{clockTime(new Date(r.ts), undefined, language === "en" ? undefined : language)}</time>
                <span className={r.ok ? "" : "bad"}>{checkDetail(r.detail)}</span>
                {r.ok && r.latency_ms !== null && <span className="muted small">{tr("{value} ms", { value: tenths(r.latency_ms) })}</span>}
              </li>
            ))}
            {d.results.length === 0 && <li className="muted">{tr("No results yet.")}</li>}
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
        {tr("Kind")}
        <select value={kind} onChange={(e) => setKind(e.target.value as CheckDTO["kind"])}>
          <option value="http">HTTP(S)</option>
          <option value="tcp">{tr("TCP connect")}</option>
          <option value="icmp">{tr("ICMP ping")}</option>
        </select>
      </label>
      <label className="grow">
        {tr("Target")}
        <input value={target} onChange={(e) => setTarget(e.target.value)} className="mono" />
      </label>
      {kind === "http" && (
        <label>
          {tr("Expected status")}
          <input value={expect} placeholder="200-499" onChange={(e) => setExpect(e.target.value)} />
        </label>
      )}
      <label>
        {tr("Every (s)")}
        <input type="number" min={5} value={intervalS} onChange={(e) => setIntervalS(e.target.value)} />
      </label>
      <label>
        {tr("Timeout (s)")}
        <input type="number" min={1} value={timeoutS} onChange={(e) => setTimeoutS(e.target.value)} />
      </label>
      {kind === "http" && (
        <label className="small">
          <input type="checkbox" checked={insecure} onChange={(e) => setInsecure(e.target.checked)} /> {tr("don't verify the certificate")}
        </label>
      )}
      <button type="button" className="primary" onClick={() => void saver.flush().then(onDone)}>
        {tc("button", "Done")}
      </button>
      <SaveStatus state={saver.state} error={saver.error} />
      {saver.invalid && <span className="warn-text small">{tr("Not saved until it has a target, runs every 5 s or more and waits 1 s or more.")}</span>}
      <p className="muted small">
        {tr("Changes save by themselves. An edited check keeps its settings: discovery won't change its target any more.")}
      </p>
    </form>
  );
}
