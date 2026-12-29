// Get started (decision 0027): the setup checklist a new install opens on.
// Each step ticks itself off from what's really set up (sources, a finished
// scan, alert targets and rules), so it doubles as "what's left to do".
import { useEffect, useState } from "react";
import { api, type GatewaySeen } from "./api";
import { errText } from "./HomeDrawer";
import { Icon } from "./Icons";
import { progressOf, useSetupState } from "./setup";
import { PageHeader, PageBar } from "./Shell";
import { href } from "./route";
import { timeAgo } from "./time";

function Step({
  n,
  done,
  title,
  children,
  action,
  current,
}: {
  n: number;
  done: boolean;
  title: string;
  children: React.ReactNode;
  action?: React.ReactNode;
  current?: boolean;
}) {
  return (
    <li className={`gs-step ${done ? "gs-done" : ""} ${current ? "gs-current" : ""}`}>
      <span className="gs-num" aria-hidden="true">
        {done ? <Icon name="check" size={16} /> : n}
      </span>
      <div className="gs-body">
        <h3>
          {title}
          {done && <span className="sr-only"> (done)</span>}
        </h3>
        <div className="gs-text">{children}</div>
        {action && <div className="svc-actions">{action}</div>}
      </div>
    </li>
  );
}

/** "a UniFi", "an OPNsense": a U said "you" takes "a". */
export function withArticle(name: string): string {
  return (/^[aeio]/i.test(name) ? "an " : "a ") + name;
}

/** "Find my router" (decision 0107): only on a click, the server reads its default gateway's page and names the
 * source that reads it; sure, it opens that source's form with the address filled in. */
function FindRouter() {
  const [busy, setBusy] = useState(false);
  const [seen, setSeen] = useState<GatewaySeen | null>(null);
  const [err, setErr] = useState("");
  const run = async () => {
    setBusy(true);
    setErr("");
    try {
      setSeen(await api.seeGateway());
    } catch (x) {
      setErr(errText(x, "Could not check the gateway."));
    } finally {
      setBusy(false);
    }
  };
  const url = seen?.url?.replace(/\/+$/, "");
  return (
    <div className="gs-find" aria-live="polite">
      {!seen && (
        <button type="button" onClick={() => void run()} disabled={busy}>
          <Icon name="search" size={14} /> {busy ? "Looking at your gateway…" : "Find my router"}
        </button>
      )}
      {!seen && !busy && (
        <p className="muted small">
          Reads the web page of this machine's gateway, without logging in, and suggests the source for it.
        </p>
      )}
      {err && <p className="error small">{err}</p>}
      {seen?.sure && seen.kind && (
        <div className="callout gs-found">
          <Icon name="wifi" size={18} />
          <div>
            <p>
              <strong>This looks like {withArticle(seen.app_name ?? seen.app ?? "")} gateway</strong> at {seen.address}.
              Connect it?
            </p>
            {seen.self_signed && (
              <p className="small muted">
                Its HTTPS certificate is self-signed; the form allows that for you when you save.
              </p>
            )}
            <p className="svc-actions">
              <a className="button primary" href={href({ page: "sources", add: seen.kind, url })}>
                Connect {seen.app_name}
              </a>
              <button type="button" onClick={() => setSeen(null)}>
                Not this
              </button>
            </p>
          </div>
        </div>
      )}
      {seen && !(seen.sure && seen.kind) && (
        <p className="small">
          {seen.address ? <>Rackward isn't sure what your gateway at {seen.address} is</> : <>Rackward couldn't find your gateway</>}
          {seen.title && <> (its page is called “{seen.title}”)</>}
          {seen.app_name && !seen.kind && <>: it looks like {seen.app_name}, which Rackward has no source for</>}
          {seen.app_name && seen.kind && <>: it may be {seen.app_name}</>}
          {seen.error && <>: {seen.error}</>}. Pick it from{" "}
          <a href={href({ page: "sources", add: "network" })}>the list of network sources</a>.
        </p>
      )}
    </div>
  );
}

export function GettingStarted({ demo, onLoggedOut }: { demo: boolean; onLoggedOut: () => void }) {
  const { state, reload } = useSetupState(onLoggedOut, demo);
  useEffect(() => {
    const t = window.setInterval(reload, 15000); // a scan finishing ticks step 3
    return () => window.clearInterval(t);
  }, [reload]);

  if (!state) {
    return (
      <div className="page">
        <PageBar />
        <main className="page-body">
          <p className="muted">Loading…</p>
        </main>
      </div>
    );
  }
  const p = progressOf(state);
  const failing = state.sources.filter((s) => s.enabled && s.last_run && !s.last_run.ok);
  const devices = state.sources.reduce((n, s) => n + (s.last_run?.ok ? (s.last_run.counts?.devices ?? 0) : 0), 0);
  const lastScan = state.sources
    .map((s) => s.last_run?.finished)
    .filter((x): x is string => !!x)
    .sort()
    .pop();
  const current = !p.network ? 1 : !p.servers ? 2 : !p.scanned ? 3 : !p.alerts ? 4 : 0;
  const hasProxy = state.sources.some((x) => state.kinds.find((k) => k.kind === x.kind)?.category === "proxies");

  return (
    <div className="page">
      <PageBar />
      <main className="page-body gs">
        <PageHeader
          title="Get started"
          sub={
            state.demo
              ? "This is the built-in demo lab: its sources are built in, so there's nothing to set up."
              : p.done === p.total
                ? "All set. Rackward keeps everything below up to date by itself."
                : `${p.done} of ${p.total} done · each step ticks itself off once it works`}
        />
        <section className="card gs-intro">
          <p>
            Rackward learns your network from a few <strong>read-only</strong> connections, called <em>sources</em>: your
            router or switches, your servers, your NAS. Everything else (the map, cables, VMs, web apps, health, the
            start page and media) is discovered from them, so the order below matters: the network first, then what
            runs on it.
          </p>
          <p className="muted small">
            Each source has a step-by-step guide next to its form that shows how to create read-only access on that
            device. Rackward never changes anything on your network.
          </p>
        </section>

        <ol className="gs-steps plain">
          <Step
            n={1}
            done={p.network}
            current={current === 1}
            title="Connect your network"
            action={
              !p.network && (
                <a className="button primary" href={href({ page: "sources", add: "network" })}>
                  Add a router, switch or Wi-Fi controller
                </a>
              )
            }
          >
            <p>
              Add the device that knows your cables: a <strong>UniFi</strong> controller, a <strong>MikroTik</strong>{" "}
              router or switch, or any switch that speaks <strong>SNMP</strong>. This draws the map: every device, every
              port and which cable goes where.
            </p>
            {(!p.network || state.demo) && <FindRouter />}
          </Step>
          <Step
            n={2}
            done={p.servers}
            current={current === 2}
            title="Add your servers and storage"
            action={
              !p.servers && (
                <a className="button primary" href={href({ page: "sources", add: "servers" })}>
                  Add Proxmox, TrueNAS, Unraid, Synology, QNAP or UniFi NAS
                </a>
              )
            }
          >
            <p>
              Add your <strong>Proxmox</strong> hosts and your NAS. Rackward then finds every VM and container, their
              addresses and the web apps on them, and starts checking those apps (Services), filling your start page
              (Home) and watching disks and pools (Health).
            </p>
          </Step>
          <Step
            n={3}
            done={p.scanned}
            current={current === 3}
            title="Let the first scan finish"
            action={
              p.scanned ? (
                <a className="button" href={href({ page: "map" })}>
                  Open the map
                </a>
              ) : undefined
            }
          >
            {state.demo ? (
              <p>The demo lab is scanned every half minute.</p>
            ) : p.scanned ? (
              <p>
                Found {devices} {devices === 1 ? "device" : "devices"}
                {lastScan && <> · last read {timeAgo(lastScan)}</>}. Scans repeat by themselves every few minutes.
              </p>
            ) : state.sources.length === 0 ? (
              <p className="muted">Starts as soon as you save your first source; it takes about a minute.</p>
            ) : (
              <p>Reading your sources now. This takes about a minute; this page updates by itself.</p>
            )}
            {failing.length > 0 && (
              <div className="gs-problem" role="alert">
                <strong>
                  {failing.length === 1 ? "A source can't be read:" : `${failing.length} sources can't be read:`}
                </strong>
                <ul className="plain small">
                  {failing.map((s) => (
                    <li key={s.name}>
                      <strong>{s.name}</strong>: <span className="bad">{s.last_run?.error ?? "failed"}</span>
                    </li>
                  ))}
                </ul>
                <a href={href({ page: "sources" })}>Fix it on the Sources page</a> (open its guide for common causes).
              </div>
            )}
          </Step>
          <Step
            n={4}
            done={p.alerts}
            current={current === 4}
            title="Get told when something breaks"
            action={
              !p.alerts && (
                <a className="button primary" href={href({ page: "alerts" })}>
                  Set up alerts
                </a>
              )
            }
          >
            <p>
              Pick where messages go (your phone through ntfy, Discord, Telegram, email…) and what you want to hear
              about. You get one message per real problem, not one per thing it took down, and one when it's fixed.
            </p>
            {state.alerts && state.alerts.targets.length > 0 && state.alerts.rules.length === 0 && !state.alerts.chosen && (
              <p className="small bad">You have a place to send alerts. One step left: choose what you want to hear about.</p>
            )}
          </Step>
        </ol>

        <section className="card">
          <h3>When you're ready</h3>
          <ul className="plain gs-extras">
            <li>
              <span className={`dot dot-${state.mediaApps > 0 ? "up" : "gone"}`} />{" "}
              <a href={href({ page: "media" })}>Media</a>: follow a request from Seerr or Tofa through Sonarr/Radarr (or HolyArrs, which is all of them) and your
              download client to your media server (Plex, Emby, Jellyfin or Tofa). <span className="muted">Needs step 2 first: the apps are found on your servers.</span>
            </li>
            <li>
              <span className={`dot dot-${hasProxy ? "up" : "gone"}`} />{" "}
              <a href={href({ page: "sources", add: "proxies" })}>Domains and certificates</a>: add your reverse proxy
              (Nginx Proxy Manager, Caddy, Traefik), Cloudflare Tunnel or Pangolin to see every name and when its certificate
              expires.
            </li>
            <li>
              <span className="dot dot-gone" /> <a href={href({ page: "logs" })}>Logs</a>: sign-ins, SSH, port changes.
              Sources already send theirs; other devices can send syslog (see <em>Where logs come from</em> on the Logs page).
            </li>
            <li>
              <span className="dot dot-gone" /> <a href={href({ page: "racks" })}>Racks</a>: draw your rack and put each
              device in its slot.
            </li>
          </ul>
        </section>
      </main>
    </div>
  );
}
