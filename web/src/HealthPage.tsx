// Health page (M7): every disk, ZFS pool, storage and backup job the sources
// report, worst first, grouped by device. Statuses come from the sources'
// own verdicts (pool state, SMART, backup results) plus the thresholds in
// config `health:` (full, worn, scrub or backup overdue). Refetches after
// every cycle (health is re-read every schedule.health).
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type HealthBadge, type HealthDTO, type HealthStatus } from "./api";
import { diskSpace, isFullIn, runsFull } from "./fix";
import { tr } from "./i18n";
import { poolSpace } from "./poolSpace";
import { AcceptedNote, AcceptHealth } from "./AcceptHealth";
import { HowToFix } from "./HowToFix";
import { PageBar, PageHeader } from "./Shell";
import { href, navigate } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { t } from "./i18n";
import { AdminLink } from "./role";
import { dateTime } from "./timeFormat";

const statusWord: Record<HealthStatus, string> = { ok: "ok", warning: "needs a look", degraded: "degraded", unknown: "unknown" };
const kindWord: Record<string, string> = { pool: "Pool", disk: "Disk", storage: "Storage", filesystem: "Disk space", backup: "Backups", cert: "Certificate", gateway: "Gateway", vpn: "VPN tunnel", container: "App or container", dns: "DNS / DHCP", ups: "UPS", battery: "UPS battery", sensor: "Sensor", psu: "Power supply", restart: "Updates", printer: t("Printer") };

export function HealthDot({ s }: { s: HealthStatus }) {
  const cls = s === "ok" ? "up" : s === "degraded" ? "down" : s === "warning" ? "warn" : "gone";
  return <span className={`dot dot-${cls}`} aria-label={statusWord[s]} />;
}

export function HealthSummary({ b }: { b: HealthBadge }) {
  return (
    <span className="health-sum">
      {b.degraded > 0 && <span className="badge badge-bad">{b.degraded} degraded</span>}
      {b.warning > 0 && <span className="badge badge-warn">{b.warning} need a look</span>}
      <span className="badge">{b.ok} ok</span>
      {b.unknown > 0 && <span className="badge">{b.unknown} unknown</span>}
    </span>
  );
}

export function bytes(n: unknown): string {
  if (typeof n !== "number" || !(n > 0)) return "";
  const u = ["B", "KB", "MB", "GB", "TB", "PB"];
  let i = 0;
  let v = n;
  while (v >= 1000 && i < u.length - 1) (v /= 1000), i++;
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`;
}

// facts: the short numbers shown after the status.
function facts(h: HealthDTO): string[] {
  const out: string[] = [];
  const d = h.detail ?? {};
  if (h.kind === "disk") {
    const model = typeof d.model === "string" ? d.model : "";
    if (model) out.push(model);
    if (bytes(d.size)) out.push(bytes(d.size));
    if (typeof d.pool === "string" && d.pool) out.push(`in ${d.pool}`);
  }
  if (h.used_pct !== undefined) out.push(`${h.used_pct.toFixed(h.used_pct < 10 ? 1 : 0)}% used`);
  const space = h.kind === "pool" ? poolSpace(d) : undefined;
  const total = space?.total || bytes(h.kind === "pool" ? d.size : d.total);
  if (total) out.push(`of ${total}`);
  if (space) out.push(space.free);
  // A NAS's volume gives its size and what is used, not a total.
  if (h.kind === "storage" && !total && typeof d.size === "number" && typeof d.used === "number") {
    out.push(`of ${bytes(d.size)}`, `${bytes(d.size - d.used) || "0 B"} free`);
  }
  if (h.life_left_pct !== undefined) out.push(`${h.life_left_pct}% endurance left`);
  if (h.temp_c !== undefined) out.push(`${h.temp_c} °C`);
  if (h.last_scrub) out.push(`scrubbed ${timeAgo(h.last_scrub)}`);
  if (d.scrubbing) out.push("scrubbing now");
  if (h.kind === "backup") {
    if (typeof d.last_run === "string") out.push(`last run ${timeAgo(d.last_run)}${typeof d.last_status === "string" ? ` (${d.last_status})` : ""}`);
    if (h.last_success) out.push(`last good ${timeAgo(h.last_success)}`);
  }
  if (h.kind === "storage" && typeof d.type === "string") out.push(d.type);
  if (h.kind === "filesystem" && bytes(d.avail)) out.push(`${bytes(d.avail)} free`);
  if (h.kind === "gateway") {
    if (typeof d.address === "string") out.push(`via ${d.address}`);
    if (typeof d.interface === "string") out.push(`on ${d.interface}`);
    if (typeof d.loss_pct === "number") out.push(`${d.loss_pct.toFixed(0)}% loss`);
    if (typeof d.delay_ms === "number") out.push(`${d.delay_ms.toFixed(1)} ms`);
  }
  if (h.kind === "vpn") {
    if (typeof d.interface === "string") out.push(`on ${d.interface}`);
    if (typeof d.address === "string") out.push(d.address);
  }
  if (h.kind === "vpn_key" && h.not_after) out.push(`until ${new Date(h.not_after).toLocaleDateString([], { year: "numeric", month: "short", day: "numeric" })}`);
  if (h.kind === "ups") {
    const state: Record<string, string> = { online: "on mains", on_battery: "on battery", bypass: "bypass", off: "output off" };
    if (typeof d.state === "string" && state[d.state]) out.push(state[d.state] ?? "");
    if (typeof d.load_pct === "number") out.push(`${d.load_pct.toFixed(0)}% load`);
  }
  if (h.kind === "battery") {
    if (typeof d.charge_pct === "number") out.push(`${d.charge_pct.toFixed(0)}% charged`);
    if (typeof d.runtime_s === "number") out.push(`${Math.round(d.runtime_s / 60)} min runtime`);
    if (typeof d.replaced === "string") out.push(`replaced ${d.replaced}`);
  }
  if (h.kind === "sensor" && d.type === "fan" && typeof d.reading === "number") out.push(`${d.reading} ${typeof d.unit === "string" ? d.unit : "RPM"}`);
  if (h.kind === "sensor" && d.type === "part" && typeof d.model === "string") out.push(d.model);
  if (h.kind === "psu") {
    if (typeof d.input_w === "number") out.push(`${d.input_w} W in`);
    if (typeof d.capacity_w === "number") out.push(`${d.capacity_w} W`);
  }
  if (h.kind === "printer") {
    const state: Record<string, string> = { idle: t("idle"), printing: t("printing"), stopped: t("stopped") };
    if (typeof d.state === "string" && state[d.state]) out.push(state[d.state] ?? "");
    // A level below zero is one the printer doesn't know.
    const supplies = Array.isArray(d.supplies) ? (d.supplies as { name: string; level: number }[]) : [];
    for (const s of supplies) if (s.level >= 0) out.push(`${s.name} ${s.level}%`);
    if (typeof d.location === "string" && d.location) out.push(d.location);
  }
  if (h.kind === "cert") {
    if (h.not_after) out.push(`expires ${new Date(h.not_after).toLocaleDateString([], { year: "numeric", month: "short", day: "numeric" })}`);
    if (typeof d.issuer === "string" && d.issuer) out.push(d.issuer);
    if (d.trusted === false) out.push("not publicly trusted");
  }
  return out;
}

// UsedBar is coloured by how full it is: the item's status only when being
// full is (one of) the reasons for it, so a degraded pool at 17% isn't red.
export function UsedBar({ pct, status, reasons }: { pct?: number; status: HealthStatus; reasons: string[] }) {
  if (pct === undefined) return null;
  if (!runsFull(reasons)) status = "ok";
  return (
    <span className="hbar" role="img" aria-label={tr("{value}% used", { value: pct.toFixed(0) })}>
      <span className={`hbar-fill hbar-${status}`} style={{ width: `${Math.min(100, Math.max(1, pct))}%` }} />
    </span>
  );
}

/** When it will be full (decision 0133), under its bar. */
function FullIn({ h }: { h: HealthDTO }) {
  if (!h.full_in) return null;
  const soon = h.reasons.some(isFullIn);
  return (
    <div className={`small nowrap ${soon ? "warn-text" : "muted"}`} title={h.full_why && `${h.full_why}, in a straight line`}>
      {h.full_in.charAt(0).toUpperCase() + h.full_in.slice(1)}
    </div>
  );
}

/** Why it isn't ok, without what its bar already says. */
const why = (h: HealthDTO) => (h.full_in && h.reasons.some(isFullIn) ? h.reasons.filter((r) => !isFullIn(r)).join("; ") : h.summary);

export function HealthTable({ items, showDevice = false, onChanged }: { items: HealthDTO[]; showDevice?: boolean; onChanged: () => void }) {
  return (
    <table className="tbl health-tbl">
      <thead>
        <tr>
          <th>Status</th>
          {showDevice && <th>Device</th>}
          <th>What</th>
          <th>Why / facts</th>
          <th className="num">Used</th>
          <th>Since</th>
        </tr>
      </thead>
      <tbody>
        {items.map((h) => (
          <tr key={`${h.device_id}/${h.kind}/${h.name}`} className={`h-${h.status}`}>
            <td className="nowrap">
              <HealthDot s={h.status} /> {h.was ? <span title={`It is ${statusWord[h.was]}`}>fine as it is</span> : statusWord[h.status]}
            </td>
            {showDevice && (
              <td>
                <a href={href({ page: "device", id: h.device_id })}>{h.device_name}</a>
              </td>
            )}
            <td>
              <span className="muted small">{h.kind === "sensor" && h.detail?.type === "part" ? "Part" : (kindWord[h.kind] ?? h.kind)}</span> {h.kind !== "printer" && <strong className="mono">{h.name}</strong>}
            </td>
            <td className="small">
              {h.reasons.length > 0 && why(h) && <div className={h.status === "degraded" ? "bad" : h.status === "warning" ? "warn-text" : "muted"}>{why(h)}</div>}
              <div className="muted">{facts(h).join(" · ")}</div>
              <AcceptedNote h={h} />
              <HowToFix h={h} />
              <AcceptHealth h={h} onChanged={onChanged} />
            </td>
            <td className="num">
              <UsedBar pct={h.used_pct} status={h.status} reasons={h.reasons} />
              <FullIn h={h} />
            </td>
            <td className="small muted nowrap" title={`read ${dateTime(new Date(h.read_at))} from ${h.source}`}>
              {timeAgo(h.since)}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function HealthPage({ tab, onLoggedOut }: { tab?: "space"; onLoggedOut: () => void }) {
  const [items, setItems] = useState<HealthDTO[] | null>(null);
  const [counts, setCounts] = useState<HealthBadge | null>(null);
  const [problems, setProblems] = useState(false);
  const [err, setErr] = useState("");
  const load = useCallback(() => {
    api
      .health()
      .then((r) => (setItems(r.items), setCounts(r.counts), setErr("")))
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(e instanceof Error ? e.message : String(e));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: load, onCycle: load, onError: () => undefined });

  const groups = useMemo(() => {
    const out = new Map<string, { name: string; items: HealthDTO[] }>();
    for (const h of items ?? []) {
      if (problems && h.status !== "degraded" && h.status !== "warning") continue;
      const g = out.get(h.device_id) ?? { name: h.device_name, items: [] };
      g.items.push(h);
      out.set(h.device_id, g);
    }
    return [...out.entries()];
  }, [items, problems]);

  const space = tab === "space";
  const disks = useMemo(() => diskSpace(items ?? []), [items]);
  const show = (only: boolean) => (setProblems(only), space && navigate({ page: "health" }));

  return (
    <div className="page">
      <PageBar stream={stream} current="health" />
      <main className="page-body">
        <PageHeader title="Health" sub={counts ? <HealthSummary b={counts} /> : "Disks, pools, storage, backups and certificates."}>
          <span className="seg" role="group" aria-label="Show">
            <button aria-pressed={!space && !problems} onClick={() => show(false)}>
              All
            </button>
            <button aria-pressed={!space && problems} onClick={() => show(true)}>
              Problems only
            </button>
            <button aria-pressed={space} onClick={() => navigate({ page: "health", tab: "space" })}>
              Disk space
            </button>
          </span>
        </PageHeader>
        {err && <p className="error">{err}</p>}
        {items && items.length === 0 && (
          <section className="card">
            <p className="muted">
              Nothing yet. Health comes from Proxmox (disks, SMART, ZFS pools, storage, backups) and TrueNAS (pools, disks): add
              one on the <AdminLink to={{ page: "sources" }}>Sources</AdminLink> page. It's read every few minutes (schedule.health).
            </p>
          </section>
        )}
        {space && items && items.length > 0 && (
          <section className="card">
            <p className="muted small">
              Every disk, pool and storage with a fill level. What will be full soon comes first, then the fullest. From 70% on, it says how to make room.
              {disks.length > 0 && !disks.some((h) => h.full_in) && " A forecast of when something will be full needs about a week of readings, and only shows for what is growing."}
            </p>
            {disks.length > 0 ? <HealthTable items={disks} showDevice onChanged={load} /> : <p className="muted">No source reports how full anything is yet.</p>}
          </section>
        )}
        {!space && items && items.length > 0 && groups.length === 0 && (
          <section className="card">
            <p className="muted">No problems: every disk, pool, storage and backup is ok.</p>
          </section>
        )}
        {!space && groups.map(([id, g]) => (
          <section className="card" key={id}>
            <h3>
              <a href={href({ page: "device", id })}>{g.name}</a>
            </h3>
            <HealthTable items={g.items} onChanged={load} />
          </section>
        ))}
      </main>
    </div>
  );
}
