// Logs page (decision 0021): one catalog of everything that happened — sign-ins
// (Rackward's own and every source's), SSH and sudo, ports, devices, clients,
// services, health, tasks, changes and security events — with a timeline,
// filters kept in the URL, a detail panel, export, and the "send logs here"
// guide for the syslog listener. New entries arrive over SSE.
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  api,
  HttpError,
  type DeviceDTO,
  type LogCategory,
  type LogEntryDTO,
  type LogFilter,
  type LogRecurring,
  type LogSender,
  type LogSetup,
  type LogSummary,
  type Severity,
} from "./api";
import { CodeBlock, CopyButton } from "./CopyButton";
import { Icon } from "./Icons";
import { Modal } from "./ManualTools";
import { Menu } from "./Menu";
import { PageBar, PageHeader } from "./Shell";
import { href, navigate } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { forAdmins } from "./role";

export const categoryLabel: Record<LogCategory, string> = {
  login: "Sign-ins",
  access: "SSH & shell",
  port: "Ports",
  network: "Network",
  device: "Devices",
  client: "Clients",
  service: "Services",
  health: "Health",
  task: "Tasks",
  config: "Changes",
  security: "Security",
  system: "System",
};
const categoryHelp: Record<LogCategory, string> = {
  login: "Sign-ins and sign-outs to Rackward and to your sources' web UIs and APIs, failed ones too",
  access: "SSH logins, web shells and consoles, sudo and su, VPN sessions",
  port: "Ports going up or down, changing speed or flapping; cables moved",
  network: "Internet / WAN, STP, DHCP and other network-wide events",
  device: "Devices and guests appearing, disappearing, going down, starting and stopping",
  client: "Clients joining, leaving and roaming",
  service: "Service checks and media apps going down and up",
  health: "Disks, pools, storage and backups",
  task: "Jobs a source ran: backups, VM start/stop, migrations, scans",
  config: "Settings changed, in Rackward or on a source",
  security: "Firewall blocks and refused actions",
  system: "Everything else a host logs; sources failing",
};
const categories = Object.keys(categoryLabel) as LogCategory[];

const sevLabel: Record<Severity, string> = {
  debug: "Debug",
  info: "Info",
  notice: "Notice",
  warning: "Warning",
  error: "Error",
  critical: "Critical",
};
const ranges = ["1h", "24h", "7d", "30d"] as const;
const rangeLabel: Record<string, string> = { "15m": "15 min", "1h": "1 hour", "6h": "6 hours", "24h": "24 hours", "7d": "7 days", "30d": "30 days", "90d": "90 days" };

const originLabel = (o: string) => (o === "rackward" ? "Rackward" : o === "syslog" ? "Syslog" : o.charAt(0).toUpperCase() + o.slice(1));

// --- filters <-> the URL ------------------------------------------------------

function parseFilter(q?: string): LogFilter {
  const p = new URLSearchParams(q ?? "");
  const f: LogFilter = { range: p.get("range") || "24h" };
  const cats = (p.get("category") ?? "").split(",").filter((c): c is LogCategory => categories.includes(c as LogCategory));
  if (cats.length) f.category = cats;
  for (const k of ["from", "to", "device", "origin", "source", "actor", "remote", "host", "q"] as const) {
    const v = p.get(k);
    if (v) f[k] = v;
  }
  const sev = p.get("severity");
  if (sev && sev in sevLabel) f.severity = sev as Severity;
  const out = p.get("outcome");
  if (out === "failure" || out === "success") f.outcome = out;
  return f;
}

function filterQuery(f: LogFilter): string {
  const p = new URLSearchParams();
  if (f.from && f.to) {
    p.set("from", f.from);
    p.set("to", f.to);
  }
  if (f.range && f.range !== "24h") p.set("range", f.range);
  if (f.category?.length) p.set("category", f.category.join(","));
  for (const k of ["severity", "device", "origin", "source", "actor", "remote", "host", "outcome", "q"] as const) {
    const v = f[k];
    if (v) p.set(k, v);
  }
  return p.toString();
}

// --- small pieces ---------------------------------------------------------------

export function SevDot({ s }: { s: Severity }) {
  return <span className={`sev sev-${s}`} role="img" aria-label={sevLabel[s]} title={sevLabel[s]} />;
}

function fmtTime(iso: string) {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function dayLabel(d: Date): string {
  const today = new Date();
  const y = new Date();
  y.setDate(today.getDate() - 1);
  const same = (a: Date, b: Date) => a.toDateString() === b.toDateString();
  const date = d.toLocaleDateString([], { weekday: "long", month: "short", day: "numeric" });
  if (same(d, today)) return `Today · ${date}`;
  if (same(d, y)) return `Yesterday · ${date}`;
  return d.toLocaleDateString([], { weekday: "long", year: "numeric", month: "short", day: "numeric" });
}

function who(e: LogEntryDTO): ReactNode {
  if (!e.actor && !e.remote) return <span className="muted">—</span>;
  return (
    <>
      {e.actor && <span className="lg-actor">{e.actor}</span>}
      {e.remote && (
        <span className="muted">
          {e.actor ? " from " : ""}
          <span className="mono">{e.remote}</span>
        </span>
      )}
    </>
  );
}

// Consecutive entries that say the same thing (a dashboard signing in every
// minute, a scanner trying passwords) fold into one row with a count.
function sameKey(e: LogEntryDTO) {
  return [e.category, e.action, e.device_id ?? e.host, e.actor, e.remote, e.outcome, e.message.replace(/\d+/g, "#")].join("|");
}

interface Row {
  e: LogEntryDTO;
  repeats: LogEntryDTO[]; // the older ones folded into it
}

function fold(entries: LogEntryDTO[]): Row[] {
  const out: Row[] = [];
  for (const e of entries) {
    const last = out[out.length - 1];
    if (last && sameKey(last.e) === sameKey(e) && new Date(last.e.ts).toDateString() === new Date(e.ts).toDateString()) {
      last.repeats.push(e);
    } else out.push({ e, repeats: [] });
  }
  return out;
}

// --- timeline -------------------------------------------------------------------

function Timeline({ sum, onPick }: { sum: LogSummary; onPick: (from: string, to: string) => void }) {
  const [hover, setHover] = useState<number | null>(null);
  const b = sum.buckets;
  if (b.length === 0) return null;
  const max = Math.max(1, ...b.map((x) => x.info + x.warning + x.error));
  const W = 1000;
  const H = 120;
  const pad = 2; // surface gap between bars
  const bw = W / b.length;
  const y = (n: number) => (n / max) * (H - 4);
  const span = sum.bucket_s * 1000;
  const fmt = (t: string) => {
    const d = new Date(t);
    return span >= 86400000
      ? d.toLocaleDateString([], { month: "short", day: "numeric" })
      : span >= 3600000
        ? d.toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })
        : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  };
  const ticks = [0, Math.floor(b.length / 2), b.length - 1];
  const h = hover !== null ? b[hover] : null;
  return (
    <div className="lg-timeline">
      <div className="lg-legend" aria-hidden="true">
        <span>
          <i className="sw sw-info" /> Info
        </span>
        <span>
          <i className="sw sw-warning" /> Warnings
        </span>
        <span>
          <i className="sw sw-error" /> Errors
        </span>
        <span className="muted small">Click a bar to zoom in</span>
      </div>
      <div className="lg-plot" onMouseLeave={() => setHover(null)}>
        <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={`Entries over time, ${sum.total} in all`}>
          <line x1="0" x2={W} y1={H - 0.5} y2={H - 0.5} className="lg-axis" />
          {b.map((x, i) => {
            const segs: { k: "error" | "warning" | "info"; n: number }[] = [
              { k: "error", n: x.error },
              { k: "warning", n: x.warning },
              { k: "info", n: x.info },
            ];
            let base = H;
            const total = x.info + x.warning + x.error;
            return (
              <g key={x.t} className={hover === i ? "on" : ""}>
                {total > 0 &&
                  segs.map((s, j) => {
                    if (s.n === 0) return null;
                    const hgt = Math.max(1.5, y(s.n));
                    const top = base - hgt;
                    const isTop = segs.slice(j + 1).every((r) => r.n === 0);
                    base = top - (isTop ? 0 : pad);
                    return (
                      <rect
                        key={s.k}
                        className={`seg-${s.k}`}
                        x={i * bw + pad / 2}
                        width={Math.max(1, bw - pad)}
                        y={top}
                        height={hgt}
                        rx={isTop ? Math.min(4, (bw - pad) / 2) : 0}
                      />
                    );
                  })}
                <rect
                  className="hit"
                  x={i * bw}
                  width={bw}
                  y={0}
                  height={H}
                  onMouseEnter={() => setHover(i)}
                  onClick={() => total > 0 && onPick(x.t, new Date(new Date(x.t).getTime() + span).toISOString())}
                />
              </g>
            );
          })}
        </svg>
        {h && hover !== null && (
          <div className="lg-tip" style={{ left: `${Math.min(88, Math.max(12, ((hover + 0.5) / b.length) * 100))}%` }} role="status">
            <strong>{fmt(h.t)}</strong>
            <div>
              <i className="sw sw-error" /> {h.error} errors
            </div>
            <div>
              <i className="sw sw-warning" /> {h.warning} warnings
            </div>
            <div>
              <i className="sw sw-info" /> {h.info} info
            </div>
          </div>
        )}
      </div>
      <div className="lg-ticks muted small">
        {ticks.map((i) => (
          <span key={i}>{fmt(b[i]?.t ?? "")}</span>
        ))}
      </div>
    </div>
  );
}

// --- detail panel -----------------------------------------------------------------

function Field({ k, children }: { k: string; children: ReactNode }) {
  return (
    <>
      <dt>{k}</dt>
      <dd>{children}</dd>
    </>
  );
}

function Detail({ e, repeats, onClose, onFilter }: {
  e: LogEntryDTO;
  repeats: LogEntryDTO[];
  onClose: () => void;
  onFilter: (f: Partial<LogFilter>) => void;
}) {
  useEffect(() => {
    const k = (ev: KeyboardEvent) => ev.key === "Escape" && onClose();
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [onClose]);
  const around = () => {
    const t = new Date(e.ts).getTime();
    onFilter({
      from: new Date(t - 10 * 60000).toISOString(),
      to: new Date(t + 10 * 60000).toISOString(),
      category: undefined,
      device: e.device_id,
      host: e.device_id ? undefined : e.host,
    });
  };
  return (
    <aside className="lg-detail card" aria-label="Log entry">
      <button className="close" onClick={onClose} aria-label="Close">
        ×
      </button>
      <div className="lg-detail-head">
        <SevDot s={e.severity} />
        <span className="muted small">
          {categoryLabel[e.category]} · {sevLabel[e.severity]}
          {e.outcome === "failure" && <span className="badge badge-bad">failed</span>}
        </span>
      </div>
      <h3>{e.message}</h3>
      <dl className="lg-fields">
        <Field k="When">
          {new Date(e.ts).toLocaleString()} <span className="muted">({timeAgo(e.ts)})</span>
          <div className="muted small mono">{e.ts}</div>
        </Field>
        {(e.device_id || e.host) && (
          <Field k="Device">
            {e.device_id ? <a href={href({ page: "device", id: e.device_id })}>{e.device_name || e.device_id}</a> : e.host}
            {e.device_id && e.host && e.host !== e.device_name && <span className="muted"> (logged as {e.host})</span>}
            {e.host_ip && <div className="muted small mono">{e.host_ip}</div>}
          </Field>
        )}
        {e.actor && <Field k="Who">{e.actor}</Field>}
        {e.remote && (
          <Field k="From">
            <span className="mono">{e.remote}</span>
          </Field>
        )}
        {e.subject && (
          <Field k="About">
            <span className="mono">{e.subject}</span>
          </Field>
        )}
        {e.app && <Field k="Program">{e.app}</Field>}
        {e.action && (
          <Field k="Action">
            <span className="mono">{e.action}</span>
          </Field>
        )}
        <Field k="Recorded by">
          {originLabel(e.origin)}
          {e.source && <span className="muted"> · {e.source}</span>}
        </Field>
      </dl>
      {repeats.length > 0 && (
        <p className="muted small">
          The same thing happened {repeats.length} more time{repeats.length > 1 ? "s" : ""} before this, back to{" "}
          {new Date(repeats[repeats.length - 1]?.ts ?? e.ts).toLocaleString()}.
        </p>
      )}
      {e.attrs && Object.keys(e.attrs).length > 0 && (
        <>
          <h4>Details</h4>
          <pre className="lg-attrs">{JSON.stringify(e.attrs, null, 2)}</pre>
        </>
      )}
      <div className="lg-detail-actions">
        <button onClick={around}>
          <Icon name="search" size={15} /> What happened around then
        </button>
        {e.actor && <button onClick={() => onFilter({ actor: e.actor })}>Only {e.actor}</button>}
        {e.remote && <button onClick={() => onFilter({ remote: e.remote })}>Only from {e.remote}</button>}
        {e.device_id && <button onClick={() => onFilter({ device: e.device_id })}>Only this device</button>}
        <CopyButton text={JSON.stringify(e, null, 2)} label="Copy as JSON" title="Copy this entry as JSON" />
      </div>
    </aside>
  );
}

// --- "send logs here" ------------------------------------------------------------

function Snippet({ title, children, code }: { title: string; children?: ReactNode; code?: string }) {
  return (
    <div className="lg-snippet">
      <h4>{title}</h4>
      {children}
      {code && <CodeBlock code={code} />}
    </div>
  );
}

const kindName: Record<string, string> = {
  proxmox: "Proxmox VE",
  truenas: "TrueNAS",
  unifi: "UniFi",
  mikrotik: "RouterOS",
  swos: "SwitchOS",
  snmp: "SNMP",
  docker: "Docker",
  demo: "Demo",
};
const readsWhat: Record<string, string> = {
  proxmox: "tasks, web shells and consoles; with Sys.Syslog also SSH, sudo and link changes",
  truenas: "sign-ins, sudo, admin changes, SMB sign-ins",
  unifi: "admin sign-ins and changes, clients, VPN, firewall, port and WAN events",
  mikrotik: "logins, failed logins, link changes, config changes",
  demo: "a scripted day of activity",
};

// --- bulk forwarding for Proxmox guests (same steps as deploy/forward-guest-logs.sh) ---

/** What runs inside each guest: OpenWrt's own remote log (uci), else rsyslog (installed if missing). */
function guestSteps(host: string, port: number, vm: boolean): string {
  return `if command -v uci >/dev/null; then
      uci set system.@system[0].log_ip='${host}'; uci set system.@system[0].log_port='${port}'; uci set system.@system[0].log_proto='udp'
      uci commit system && /etc/init.d/log restart >/dev/null 2>&1 && echo 'forwarding (OpenWrt)'; exit 0
    fi
    command -v apt-get >/dev/null || { echo 'not Debian/Ubuntu/OpenWrt: skipped'; exit 0; }
    export DEBIAN_FRONTEND=noninteractive
    if ! command -v rsyslogd >/dev/null; then
      apt-get update -qq >/dev/null 2>&1 || { echo 'FAILED: apt-get update (no internet in the guest?)'; exit 0; }
      apt-get install -y -qq rsyslog >/dev/null 2>&1 || { echo 'FAILED: apt-get install rsyslog'; exit 0; }
    fi
    mkdir -p /etc/rsyslog.d
    echo '*.info;auth,authpriv.*  @@${host}:${port}' > /etc/rsyslog.d/90-rackward.conf${
      vm ? "\n    systemctl enable qemu-guest-agent >/dev/null 2>&1" : ""
    }
    systemctl restart rsyslog && echo forwarding`;
}

function containersScript(host: string, port: number): string {
  return `# Every running Debian/Ubuntu/OpenWrt container sends its syslog to Rackward.
# Run as root on the Proxmox host. Safe to run again.
for id in $(pct list | awk 'NR>1 && $2=="running" {print $1}'); do
  printf 'CT %s: ' "$id"
  if pct exec "$id" -- hostname -I 2>/dev/null | grep -qwF '${host}'; then echo 'Rackward itself: skipped'; continue; fi
  pct exec "$id" -- sh -c "${guestSteps(host, port, false)}" 2>&1 | tail -n 1
done`;
}

function vmsScript(host: string, port: number): string {
  return `# Every running Debian/Ubuntu/OpenWrt VM with the QEMU guest agent sends its syslog to Rackward.
# Run as root on the Proxmox host. Safe to run again; no VM is restarted.
out() { perl -MJSON::PP=decode_json -0e 'my $r = eval { decode_json(<STDIN>) } or exit; print $r->{"out-data"} // "", $r->{"err-data"} // ""'; }
for id in $(qm list | awk 'NR>1 && $3=="running" {print $1}'); do
  printf 'VM %s: ' "$id"
  if ! qm agent "$id" ping >/dev/null 2>&1; then
    case "$(qm config "$id" | sed -n 's/^agent: //p')" in
      1*|*enabled=1*) echo 'guest agent not answering: install it in the VM (Debian/Ubuntu: apt install qemu-guest-agent; OpenWrt: opkg install qemu-ga or apk add qemu-ga), shut it down and start it, run this again' ;;
      *) qm set "$id" --agent enabled=1 >/dev/null 2>&1; echo 'guest agent turned on in Proxmox: install it in the VM (Debian/Ubuntu: apt install qemu-guest-agent; OpenWrt: opkg install qemu-ga or apk add qemu-ga), shut it down and start it, run this again' ;;
    esac
    continue
  fi
  if qm guest cmd "$id" get-osinfo 2>/dev/null | grep -q mswindows; then echo 'Windows: skipped'; continue; fi
  if qm guest cmd "$id" network-get-interfaces 2>/dev/null | grep -qF '"${host}"'; then echo 'Rackward itself: skipped'; continue; fi
  qm guest exec "$id" --timeout 300 -- sh -c "${guestSteps(host, port, true)}" | out | tail -n 1
done`;
}

function SetupModal({ onClose }: { onClose: () => void }) {
  const [data, setData] = useState<{ setup: LogSetup; senders: LogSender[] } | null>(null);
  const [err, setErr] = useState("");
  const [tab, setTab] = useState<"linux" | "proxmox" | "truenas" | "unifi" | "routeros">("linux");
  useEffect(() => {
    api
      .logSetup()
      .then(setData)
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  }, []);
  const s = data?.setup;
  // Guests can't send to "localhost": the address they need is this server's LAN address.
  const seen = window.location.hostname || "rackward";
  const local = /^(localhost|127\.|\[?::1\]?$)/.test(seen);
  const host = local ? "RACKWARD_IP" : seen;
  // A name (not an IP) may lead to a reverse proxy or tunnel, which syslog doesn't go through.
  const named = !local && !/^(\d{1,3}(\.\d{1,3}){3}|\[?[0-9a-f]*:[0-9a-f:.]*\]?)$/i.test(seen);
  const port = s?.syslog.port || 5514;
  const addr = `${host}:${port}`;
  return (
    <Modal title="Where logs come from" onClose={onClose}>
      {err && <p className="error">{err}</p>}
      {s && (
        <div className="lg-setup">
          <p className="muted small">
            Rackward records its own sign-ins and every change made in it, every event it sees (ports, devices, services,
            health), and reads each source's own log. Kept {s.retention_days} days
            {s.max_entries > 0 ? `, at most ${s.max_entries.toLocaleString()} entries` : ""}.
          </p>
          <h4>Sources</h4>
          <table className="tbl small">
            <tbody>
              {s.sources.map((x) => (
                <tr key={x.name}>
                  <td>
                    <strong>{x.name}</strong> <span className="muted">{kindName[x.kind] ?? x.kind}</span>
                  </td>
                  <td>
                    {x.reads ? (
                      <>
                        <span className={`dot ${x.problem ? "dot-warn" : "dot-up"}`} /> {readsWhat[x.kind] ?? "its own log"}
                        {x.problem && <div className="warn-text small">{x.problem}</div>}
                      </>
                    ) : (
                      <span className="muted">no log to read: send its syslog here if it has one</span>
                    )}
                  </td>
                  <td className="muted nowrap">{x.last_read ? `newest ${timeAgo(x.last_read)}` : ""}</td>
                </tr>
              ))}
              {s.sources.length === 0 && (
                <tr>
                  <td className="muted">
                    No sources yet: add one on the <a href={href({ page: "sources" })}>Sources</a> page.
                  </td>
                </tr>
              )}
            </tbody>
          </table>

          <h4>Syslog: SSH logins and everything else your servers log</h4>
          {!s.syslog.on ? (
            <p className="muted small">
              {s.sources.some((x) => x.kind === "demo")
                ? "The demo doesn't listen for syslog. On a real install, devices send it to port 5514."
                : "The syslog listener is off (logs.syslog_listen: off in the config)."}
            </p>
          ) : s.syslog.error ? (
            <p className="error small">The listener couldn't start on {s.syslog.listen}: {s.syslog.error}</p>
          ) : (
            <>
              <p className="small">
                Send syslog to <strong className="mono">{addr}</strong> over UDP or TCP. Accepted from{" "}
                <span className="mono">{s.syslog.allow.join(", ")}</span>; at most {s.syslog.rate} messages a second per sender.
              </p>
              {local && (
                <p className="warn-text small">
                  You opened Rackward as {seen}, which your devices can't reach: replace RACKWARD_IP below with this server's
                  address on your network.
                </p>
              )}
              {named && (
                <p className="warn-text small">
                  You opened Rackward as {seen}, a name. Syslog goes straight to this server on port {port}, never through a
                  reverse proxy or tunnel: if that name leads to a proxy, use this server&apos;s own IP address below instead.
                </p>
              )}
              <span className="seg" role="group" aria-label="Device type">
                {(["linux", "proxmox", "truenas", "unifi", "routeros"] as const).map((t) => (
                  <button key={t} aria-pressed={tab === t} onClick={() => setTab(t)}>
                    {{ linux: "Linux", proxmox: "Proxmox", truenas: "TrueNAS", unifi: "UniFi", routeros: "RouterOS" }[t]}
                  </button>
                ))}
              </span>
              {tab === "linux" && (
                <Snippet
                  title="Any Linux server or VM (rsyslog)"
                  code={`sudo apt install -y rsyslog
echo '*.info;auth,authpriv.*  @@${addr}' | sudo tee /etc/rsyslog.d/90-rackward.conf
sudo systemctl restart rsyslog
logger -p user.notice "hello from $(hostname)"`}
                >
                  <p className="small">
                    <strong>Needs root:</strong> run it as root or with <span className="mono">sudo</span> as shown. As a regular
                    user every step fails with &ldquo;Permission denied&rdquo; or &ldquo;are you root?&rdquo; and nothing is
                    sent. Already root, or no <span className="mono">sudo</span> on the machine (many Proxmox containers)? Leave
                    out <span className="mono">sudo</span>.
                  </p>
                  <p className="muted small">
                    The last line sends a test message: it shows on this page within seconds. After that a quiet machine
                    stays quiet here: SSH logins, sudo, failed services and notices are kept, everyday info lines aren&apos;t.{" "}
                    <span className="mono">@@</span> sends over TCP; use a single <span className="mono">@</span> for UDP.
                  </p>
                </Snippet>
              )}
              {tab === "proxmox" && (
                <>
                  <Snippet
                    title="Read the journal through the API (no change on the node)"
                    code={`pveum role add RackwardLogs -privs "Sys.Syslog"
pveum acl modify / --users rackward@pve --roles RackwardLogs
pveum acl modify / --tokens 'rackward@pve!rackward' --roles RackwardLogs`}
                  >
                    <p className="muted small">
                      One extra read-only privilege on the token Rackward already uses (change the user and token names to
                      yours). Grant it on <span className="mono">/</span>, next to PVEAuditor: a role given on a deeper path
                      such as <span className="mono">/nodes</span> replaces the inherited ones there, and the token would lose
                      read access to the nodes. Rackward then reads each node's journal every minute: SSH logins and
                      attempts, sudo, console logins, failed web logins, NIC link changes.
                    </p>
                  </Snippet>
                  <Snippet title="Every container at once" code={containersScript(host, port)}>
                    <p className="muted small">
                      Paste into the Proxmox host's shell. Each running Debian or Ubuntu container gets rsyslog (installed if
                      it's missing), and OpenWrt its built-in remote log, sending its logs here: SSH logins and failures, sudo, failed services. The container
                      Rackward runs in is skipped. Each line ends in <span className="mono">forwarding</span>, or says why not.
                    </p>
                  </Snippet>
                  <Snippet title="Every VM at once" code={vmsScript(host, port)}>
                    <p className="muted small">
                      Same for VMs, through the QEMU guest agent; Windows and other systems are skipped and no VM is
                      restarted. A VM whose agent doesn't answer can't be reached from the host: its agent option is turned
                      on and the line says what's left (install the agent inside it: <span className="mono">apt install qemu-guest-agent</span>,
                      or on OpenWrt <span className="mono">opkg install qemu-ga</span> / <span className="mono">apk add qemu-ga</span>;
                      then shut it down and start it from Proxmox, and run this again).
                    </p>
                  </Snippet>
                  <Snippet title="Or one host by hand, like any Linux machine" code={`sudo apt install -y rsyslog
echo '*.info;auth,authpriv.*  @@${addr}' | sudo tee /etc/rsyslog.d/90-rackward.conf
sudo systemctl restart rsyslog`}>
                    <p className="muted small">
                      Needs root: run it as root or with <span className="mono">sudo</span>, as shown. Already root, or no{" "}
                      <span className="mono">sudo</span> in the container? Leave out <span className="mono">sudo</span>.
                    </p>
                  </Snippet>
                </>
              )}
              {tab === "truenas" && (
                <Snippet title="TrueNAS">
                  <p className="small">
                    <strong>System → Advanced Settings → Syslog → Configure</strong>: Syslog Server{" "}
                    <span className="mono">{addr}</span>, transport TCP or UDP, level Info. Sign-ins, sudo and admin changes are
                    already read from TrueNAS's audit log.
                  </p>
                </Snippet>
              )}
              {tab === "unifi" && (
                <Snippet title="UniFi">
                  <p className="small">
                    In UniFi Network, open <strong>Settings</strong> and search for <strong>Syslog</strong> (Activity Logging /
                    SIEM server). Enter <span className="mono">{host}</span>, port <span className="mono">{port}</span>. The
                    system log (admin sign-ins, clients, firewall, ports) is already read through the API.
                  </p>
                </Snippet>
              )}
              {tab === "proxmox" && (
                <Snippet
                  title="One OpenWrt router by hand"
                  code={`uci set system.@system[0].log_ip='${host}'
uci set system.@system[0].log_port='${port}'
uci set system.@system[0].log_proto='udp'
uci commit system && /etc/init.d/log restart`}
                >
                  <p className="muted small">OpenWrt sends its own log; nothing to install. SSH (dropbear) and LuCI logins show up as sign-ins.</p>
                </Snippet>
              )}
              {tab === "routeros" && (
                <Snippet
                  title="RouterOS (terminal)"
                  code={`/system logging action add name=rackward target=remote remote=${host} remote-port=${port}
/system logging add topics=info action=rackward
/system logging add topics=warning action=rackward
/system logging add topics=error action=rackward
/system logging add topics=account action=rackward`}
                >
                  <p className="muted small">Use an IP address for remote= if the name doesn't resolve on the router.</p>
                </Snippet>
              )}
            </>
          )}
          {data.senders.length > 0 && (
            <>
              <h4>Sending syslog (last 7 days)</h4>
              <table className="tbl small">
                <tbody>
                  {data.senders.map((x) => (
                    <tr key={x.addr}>
                      <td className="mono">{x.addr}</td>
                      <td>
                        {x.device_id ? <a href={href({ page: "device", id: x.device_id })}>{x.device_name || x.host}</a> : x.host}
                      </td>
                      <td className="num">{x.count.toLocaleString()}</td>
                      <td className="muted nowrap">{timeAgo(x.last)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </>
          )}
        </div>
      )}
    </Modal>
  );
}

// --- the page ---------------------------------------------------------------------

export function LogsPage({ query, onLoggedOut }: { query?: string; onLoggedOut: () => void }) {
  const f = useMemo(() => parseFilter(query), [query]);
  const [entries, setEntries] = useState<LogEntryDTO[] | null>(null);
  const [next, setNext] = useState<string | undefined>();
  const [sum, setSum] = useState<LogSummary | null>(null);
  const [recurring, setRecurring] = useState<LogRecurring[]>([]);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const [sel, setSel] = useState<Row | null>(null);
  const [open, setOpen] = useState<Set<number>>(new Set());
  const [setup, setSetup] = useState(false);
  const [devices, setDevices] = useState<DeviceDTO[]>([]);
  const [search, setSearch] = useState(f.q ?? "");
  const [fresh, setFresh] = useState(0); // entries that arrived while paused
  const fixed = !!(f.from && f.to); // a zoomed-in window: no live updates

  const fail = useCallback(
    (e: unknown) => {
      if (e instanceof HttpError && e.status === 401) onLoggedOut();
      else setErr(e instanceof Error ? e.message : String(e));
    },
    [onLoggedOut],
  );

  const set = useCallback(
    (patch: Partial<LogFilter>) => {
      const n: LogFilter = { ...f, ...patch };
      if (patch.range) {
        n.from = undefined;
        n.to = undefined;
      }
      navigate({ page: "logs", q: filterQuery(n) || undefined }, true);
    },
    [f],
  );

  const load = useCallback(() => {
    setBusy(true);
    setFresh(0);
    Promise.all([api.logs(f), api.logSummary(f)])
      .then(([l, s]) => {
        setEntries(l.entries);
        setNext(l.next);
        setSum(s.summary);
        setRecurring(s.recurring ?? []);
        setErr("");
      })
      .catch(fail)
      .finally(() => setBusy(false));
  }, [f, fail]);
  useEffect(load, [load]);
  useEffect(() => setSearch(f.q ?? ""), [f.q]);
  useEffect(() => {
    api.deviceList().then(setDevices).catch(() => undefined);
  }, []);

  // Search as you type, a moment after the last key.
  useEffect(() => {
    if ((f.q ?? "") === search) return;
    const t = setTimeout(() => set({ q: search || undefined }), 350);
    return () => clearTimeout(t);
  }, [search, f.q, set]);

  const older = () => {
    if (!next || busy) return;
    setBusy(true);
    api
      .logs(f, next)
      .then((l) => {
        setEntries((cur) => [...(cur ?? []), ...l.entries]);
        setNext(l.next);
      })
      .catch(fail)
      .finally(() => setBusy(false));
  };

  // Load older entries when the end of the list scrolls into view.
  const endRef = useRef<HTMLDivElement>(null);
  const olderRef = useRef(older);
  olderRef.current = older;
  useEffect(() => {
    const el = endRef.current;
    if (!el || !("IntersectionObserver" in window)) return;
    const io = new IntersectionObserver((xs) => xs.some((x) => x.isIntersecting) && olderRef.current());
    io.observe(el);
    return () => io.disconnect();
  }, [entries === null]);

  // Live: new entries refresh the first page (merged, so older pages stay).
  const refresh = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const scrolled = () => window.scrollY > 300 || (document.querySelector(".main")?.scrollTop ?? 0) > 300;
  const onLogs = useCallback(
    (es: LogEntryDTO[], more: number) => {
      if (fixed) return;
      if (scrolled()) {
        setFresh((n) => n + es.length + more);
        return;
      }
      clearTimeout(refresh.current);
      refresh.current = setTimeout(() => {
        Promise.all([api.logs(f), api.logSummary(f)])
          .then(([l, s]) => {
            setEntries((cur) => {
              const seen = new Set(l.entries.map((e) => e.id));
              const oldest = l.entries[l.entries.length - 1]?.ts;
              const rest = (cur ?? []).filter((e) => !seen.has(e.id) && oldest !== undefined && e.ts <= oldest);
              return [...l.entries, ...rest];
            });
            setSum(s.summary);
            setRecurring(s.recurring ?? []);
          })
          .catch(() => undefined);
      }, 1200);
    },
    [f, fixed],
  );
  useEffect(() => () => clearTimeout(refresh.current), []);
  const stream = useStream({ onEvents: () => undefined, onCycle: () => undefined, onLogs, onError: () => undefined });

  const rows = useMemo(() => fold(entries ?? []), [entries]);
  const days = useMemo(() => {
    const out: { day: string; rows: Row[] }[] = [];
    for (const r of rows) {
      const d = new Date(r.e.ts).toDateString();
      const last = out[out.length - 1];
      if (last && last.day === d) last.rows.push(r);
      else out.push({ day: d, rows: [r] });
    }
    return out;
  }, [rows]);

  const toggleCat = (c: LogCategory | null) => {
    if (c === null) return set({ category: undefined });
    const cur = new Set(f.category ?? []);
    if (cur.has(c)) cur.delete(c);
    else cur.add(c);
    set({ category: cur.size ? categories.filter((x) => cur.has(x)) : undefined });
  };

  const facets: { k: keyof LogFilter; label: string }[] = [];
  if (f.device) facets.push({ k: "device", label: `Device: ${devices.find((d) => d.id === f.device)?.name ?? f.device}` });
  if (f.host) facets.push({ k: "host", label: `Host: ${f.host}` });
  if (f.actor) facets.push({ k: "actor", label: `Who: ${f.actor}` });
  if (f.remote) facets.push({ k: "remote", label: `From: ${f.remote}` });
  if (f.origin) facets.push({ k: "origin", label: `Recorded by: ${originLabel(f.origin)}` });
  if (f.source) facets.push({ k: "source", label: `Source: ${f.source}` });
  const filtered = facets.length > 0 || !!f.category?.length || !!f.severity || !!f.outcome || !!f.q || fixed;
  const totalAll = sum ? Object.values(sum.categories).reduce((a, b) => a + (b ?? 0), 0) : 0;
  const sortedDevices = useMemo(
    () => [...devices].sort((a, b) => a.name.localeCompare(b.name)),
    [devices],
  );
  const failedLogins = sum?.failed_logins ?? [];

  return (
    <div className="page">
      <PageBar stream={fixed ? undefined : stream} current="logs" />
      <main className="page-body lg-page">
        <PageHeader
          title="Logs"
          sub={
            sum && (
              <>
                {sum.total.toLocaleString()} {sum.total === 1 ? "entry" : "entries"}
                {fixed ? "" : ` in the last ${rangeLabel[f.range ?? "24h"] ?? f.range}`}
              </>
            )
          }
        >
          <span className="seg" role="group" aria-label="Time range">
            {ranges.map((r) => (
              <button key={r} aria-pressed={!fixed && (f.range ?? "24h") === r} onClick={() => set({ range: r })}>
                {r}
              </button>
            ))}
          </span>
          <Menu
            title="Export these log entries"
            label={
              <>
                <Icon name="download" size={16} /> Export <Icon name="chevronDown" size={14} />
              </>
            }
          >
            <div className="dropdown-title">What's filtered now, up to 50,000 entries</div>
            <a role="menuitem" href={api.logExportURL(f, "csv")} download>
              <Icon name="list" size={16} />
              <span>
                CSV<small>For spreadsheets</small>
              </span>
            </a>
            <a role="menuitem" href={api.logExportURL(f, "json")} download>
              <Icon name="config" size={16} />
              <span>
                JSON<small>For scripts</small>
              </span>
            </a>
          </Menu>
          <button onClick={() => setSetup(true)}>
            <Icon name="sources" size={16} /> Where logs come from
          </button>
        </PageHeader>

        <section className="card lg-filters" aria-label="Filters">
          <div className="lg-filter-row">
            <label className="lg-search">
              <Icon name="search" size={16} />
              <input
                type="search"
                placeholder="Search messages, users, addresses, hosts…"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                aria-label="Search logs"
              />
            </label>
            <select value={f.severity ?? ""} onChange={(e) => set({ severity: (e.target.value || undefined) as Severity | undefined })} aria-label="Severity">
              <option value="">Any severity</option>
              <option value="notice">Notice and up</option>
              <option value="warning">Warnings and errors</option>
              <option value="error">Errors only</option>
              <option value="debug">Everything, with debug</option>
            </select>
            <select value={f.device ?? ""} onChange={(e) => set({ device: e.target.value || undefined })} aria-label="Device">
              <option value="">All devices</option>
              {sortedDevices.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                </option>
              ))}
            </select>
            <label className="lg-check">
              <input type="checkbox" checked={f.outcome === "failure"} onChange={(e) => set({ outcome: e.target.checked ? "failure" : undefined })} />
              Failures only
            </label>
            {filtered && (
              <button className="linklike" onClick={() => navigate({ page: "logs", q: f.range && f.range !== "24h" ? `range=${f.range}` : undefined }, true)}>
                Clear filters
              </button>
            )}
          </div>
          <div className="chips lg-cats" role="group" aria-label="Categories">
            <button aria-pressed={!f.category?.length} onClick={() => toggleCat(null)}>
              All <span className="lg-n">{totalAll.toLocaleString()}</span>
            </button>
            {categories.map((c) => {
              const n = sum?.categories[c] ?? 0;
              const on = !!f.category?.includes(c);
              if (n === 0 && !on) return null;
              return (
                <button key={c} aria-pressed={on} onClick={() => toggleCat(c)} title={categoryHelp[c]}>
                  {categoryLabel[c]} <span className="lg-n">{n.toLocaleString()}</span>
                </button>
              );
            })}
          </div>
          {(facets.length > 0 || fixed) && (
            <div className="lg-facets">
              {fixed && (
                <span className="lg-facet">
                  {new Date(f.from!).toLocaleString()} – {new Date(f.to!).toLocaleTimeString()}
                  <button aria-label="Back to the time range" onClick={() => set({ from: undefined, to: undefined, range: f.range ?? "24h" })}>
                    ×
                  </button>
                </span>
              )}
              {facets.map((x) => (
                <span className="lg-facet" key={x.k}>
                  {x.label}
                  <button aria-label={`Remove ${x.label}`} onClick={() => set({ [x.k]: undefined })}>
                    ×
                  </button>
                </span>
              ))}
            </div>
          )}
        </section>

        {err && <p className="error">{err}</p>}

        {sum && sum.total > 0 && (
          <section className="card lg-chart">
            {failedLogins.length > 0 && !f.outcome && (
              <div className="lg-insight" role="note">
                <Icon name="alerts" size={16} />
                <span>
                  <strong>{failedLogins.reduce((a, b) => a + b.n, 0).toLocaleString()} failed sign-ins</strong> from{" "}
                  {failedLogins.map((x, i) => (
                    <span key={x.value}>
                      {i > 0 && ", "}
                      <button className="linklike mono" onClick={() => set({ remote: x.value, outcome: "failure" })}>
                        {x.value}
                      </button>{" "}
                      <span className="muted">({x.n})</span>
                    </span>
                  ))}
                </span>
              </div>
            )}
            <Timeline sum={sum} onPick={(from, to) => set({ from, to })} />
          </section>
        )}

        {recurring.length > 0 && (
          <section className="card lg-recurring" aria-label="Recurring problems">
            <h3>Recurring problems</h3>
            <p className="muted small">Warnings and errors that keep coming back in this range, most frequent first.</p>
            <ul>
              {recurring.map((r) => {
                const where = [...r.device_names, ...r.hosts];
                return (
                  <li key={`${r.app}|${r.subject}|${r.message}`}>
                    <button
                      className="lg-rec"
                      onClick={() => {
                        // Known entries: by what they are; unknown lines: by their text.
                        const known = !!r.action && r.action !== "kernel";
                        set({
                          category: [r.category],
                          severity: "warning",
                          actor: r.actor || undefined,
                          remote: r.remote || undefined,
                          q: r.subject ? r.subject.slice(0, 80) : known ? undefined : r.message.slice(0, 80),
                          device: undefined,
                        });
                      }}
                      title="Show these entries"
                    >
                      <SevDot s={r.severity} />
                      <span className="lg-rec-msg">
                        {r.message}
                        <span className="muted small">
                          {where.length > 0 && <> · on {where.slice(0, 3).join(", ")}{where.length > 3 ? ` +${where.length - 3}` : ""}</>}
                          {" "}· last {timeAgo(r.last)}
                        </span>
                      </span>
                      <span className="lg-rec-n">×{r.n.toLocaleString()}</span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </section>
        )}

        {fresh > 0 && (
          <button className="lg-fresh primary" onClick={() => (window.scrollTo({ top: 0, behavior: "smooth" }), load())}>
            {fresh} new {fresh === 1 ? "entry" : "entries"} — show
          </button>
        )}

        <section className={`card lg-list ${sel ? "with-detail" : ""}`}>
          {entries === null && !err && <p className="muted">Loading…</p>}
          {entries && entries.length === 0 && (
            <div className="empty">
              <Icon name="logs" size={36} className="icon" />
              <h3>{filtered ? "Nothing matches these filters" : "No log entries yet"}</h3>
              <p>
                {filtered
                  ? "Try a longer time range or clear a filter."
                  : "Sign-ins, changes and events show up here as they happen. Sources' own logs are read every minute."}
              </p>
              {!filtered && <button onClick={() => setSetup(true)}>Where logs come from</button>}
            </div>
          )}
          {entries && entries.length > 0 && (
            <table className="tbl lg-tbl no-stack">
              <thead>
                <tr>
                  <th className="lg-c-time">Time</th>
                  <th className="lg-c-cat">Category</th>
                  <th className="lg-c-dev">Device</th>
                  <th className="lg-c-who">Who</th>
                  <th>What happened</th>
                </tr>
              </thead>
              {days.map((d) => (
                <tbody key={d.day}>
                  <tr className="lg-day">
                    <th colSpan={5} scope="rowgroup">
                      {dayLabel(new Date(d.day))}
                    </th>
                  </tr>
                  {d.rows.map((r) => {
                    const e = r.e;
                    const expanded = open.has(e.id);
                    const list = expanded ? [r, ...r.repeats.map((x) => ({ e: x, repeats: [] }))] : [r];
                    return list.map((x, i) => (
                      <tr
                        key={x.e.id}
                        className={`clickable lg-row sev-row-${x.e.severity} ${sel?.e.id === x.e.id ? "row-sel" : ""} ${i > 0 ? "lg-repeat" : ""}`}
                        tabIndex={0}
                        onClick={() => setSel(x)}
                        onKeyDown={(ev) => (ev.key === "Enter" || ev.key === " ") && (ev.preventDefault(), setSel(x))}
                        aria-label={`${sevLabel[x.e.severity]}: ${x.e.message}`}
                      >
                        <td className="lg-c-time nowrap mono" title={new Date(x.e.ts).toLocaleString()}>
                          <SevDot s={x.e.severity} /> {fmtTime(x.e.ts)}
                        </td>
                        <td className="lg-c-cat">
                          <span className={`lg-cat lg-cat-${x.e.category}`}>{categoryLabel[x.e.category]}</span>
                        </td>
                        <td className="lg-c-dev">
                          {x.e.device_id ? (
                            <a href={href({ page: "device", id: x.e.device_id })} onClick={(ev) => ev.stopPropagation()}>
                              {x.e.device_name || x.e.host || x.e.device_id}
                            </a>
                          ) : (
                            <span className="muted">{x.e.host || x.e.source || (x.e.origin === "rackward" ? "Rackward" : "—")}</span>
                          )}
                        </td>
                        <td className="lg-c-who">{who(x.e)}</td>
                        <td className="lg-c-msg">
                          {x.e.outcome === "failure" && <span className="badge badge-bad lg-fail">failed</span>}
                          <span className="lg-msg">{x.e.message}</span>
                          {i === 0 && r.repeats.length > 0 && (
                            <button
                              className="lg-count"
                              aria-expanded={expanded}
                              title={expanded ? "Fold the repeats" : `Happened ${r.repeats.length + 1} times in a row: show them`}
                              onClick={(ev) => {
                                ev.stopPropagation();
                                setOpen((s) => {
                                  const n = new Set(s);
                                  if (n.has(e.id)) n.delete(e.id);
                                  else n.add(e.id);
                                  return n;
                                });
                              }}
                            >
                              ×{r.repeats.length + 1}
                            </button>
                          )}
                        </td>
                      </tr>
                    ));
                  })}
                </tbody>
              ))}
            </table>
          )}
          <div ref={endRef} className="lg-end">
            {next ? (
              <button onClick={older} disabled={busy}>
                {busy ? "Loading…" : "Load older"}
              </button>
            ) : (
              entries && entries.length > 0 && <span className="muted small">That's everything in this range.</span>
            )}
          </div>
        </section>

        {sel && <Detail e={sel.e} repeats={sel.repeats} onClose={() => setSel(null)} onFilter={(p) => (setSel(null), set(p))} />}
        {setup && <SetupModal onClose={() => setSetup(false)} />}
      </main>
    </div>
  );
}

/** A device's latest entries, for its page. */
export const DeviceActivity = forAdmins(Activity);
function Activity({ id }: { id: string }) {
  const [es, setEs] = useState<LogEntryDTO[] | null>(null);
  useEffect(() => {
    api
      .logs({ range: "7d", device: id }, "", 12)
      .then((r) => setEs(r.entries))
      .catch(() => setEs([]));
  }, [id]);
  if (!es || es.length === 0) return null;
  return (
    <section className="card">
      <h3>Activity</h3>
      <ul className="lg-mini">
        {es.map((e) => (
          <li key={e.id}>
            <SevDot s={e.severity} />
            <span className="lg-mini-msg">
              {e.outcome === "failure" && <span className="badge badge-bad lg-fail">failed</span>}
              {e.message}
              {(e.actor || e.remote) && <span className="muted"> · {[e.actor, e.remote].filter(Boolean).join(" from ")}</span>}
            </span>
            <time className="muted" dateTime={e.ts} title={new Date(e.ts).toLocaleString()}>
              {timeAgo(e.ts)}
            </time>
          </li>
        ))}
      </ul>
      <a className="small" href={href({ page: "logs", q: `device=${encodeURIComponent(id)}&range=7d` })}>
        All activity on this device →
      </a>
    </section>
  );
}
