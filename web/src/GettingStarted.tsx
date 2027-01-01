// Get started (decision 0027): the setup checklist a new install opens on.
// Each step ticks itself off from what's really set up (sources, a finished
// scan, alert targets and rules), so it doubles as "what's left to do".
import { sourceDiagnostic } from "./sourceDiagnostic";
import { useEffect, useState } from "react";
import { api, type GatewaySeen } from "./api";
import { errText } from "./HomeDrawer";
import { tn, tr } from "./i18n";
import { Icon } from "./Icons";
import { rich } from "./rich";
import { progressOf, stepCategory, useSetupState, type SkippableStep } from "./setup";
import { PageHeader, PageBar } from "./Shell";
import { href } from "./route";
import { timeAgo } from "./time";
import { useUI } from "./uiSettings";

function Step({
  n,
  done,
  title,
  children,
  action,
  current,
  skipped = false,
  onSkip,
}: {
  n: number;
  done: boolean;
  title: string;
  children: React.ReactNode;
  action?: React.ReactNode;
  current?: boolean;
  skipped?: boolean;
  /** Skip the step, or put it back; none for a step that can't be skipped. */
  onSkip?: (on: boolean) => void;
}) {
  if (skipped)
    return (
      <li className="gs-step gs-skipped">
        <span className="gs-num" aria-hidden="true">
          –
        </span>
        <div className="gs-body">
          <h3>{title}</h3>
          <p className="muted small">
            {tr("Skipped.")}{" "}
            <button type="button" className="linklike" onClick={() => onSkip?.(false)}>
              {tr("Put this step back")}
            </button>
          </p>
        </div>
      </li>
    );
  return (
    <li className={`gs-step ${done ? "gs-done" : ""} ${current ? "gs-current" : ""}`}>
      <span className="gs-num" aria-hidden="true">
        {done ? <Icon name="check" size={16} /> : n}
      </span>
      <div className="gs-body">
        <h3>
          {title}
          {done && <span className="sr-only"> {tr("(done)")}</span>}
        </h3>
        <div className="gs-text">{children}</div>
        {action && <div className="svc-actions">{action}</div>}
        {!done && onSkip && (
          <p className="gs-skip small">
            <button type="button" className="linklike" onClick={() => onSkip(true)}>
              {tr("Skip this step")}
            </button>
          </p>
        )}
      </div>
    </li>
  );
}

/** "a UniFi", "an OPNsense": a U said "you" takes "a". */
export function withArticle(name: string): string {
  return /^[aeio]/i.test(name) ? tr("an {name}", { name }) : tr("a {name}", { name });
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
      setErr(errText(x, tr("Could not check the gateway.")));
    } finally {
      setBusy(false);
    }
  };
  const url = seen?.url?.replace(/\/+$/, "");
  return (
    <div className="gs-find" aria-live="polite">
      {!seen && (
        <button type="button" onClick={() => void run()} disabled={busy}>
          <Icon name="search" size={14} /> {busy ? tr("Looking at your gateway…") : tr("Find my router")}
        </button>
      )}
      {!seen && !busy && (
        <p className="muted small">
          {tr("Reads the web page of this machine's gateway, without logging in, and suggests the source for it.")}
        </p>
      )}
      {err && <p className="error small">{err}</p>}
      {seen?.sure && seen.kind && (
        <div className="callout gs-found">
          <Icon name="wifi" size={18} />
          <div>
            <p>
              {rich("{found} at {address}. Connect it?", {
                found: <strong>{tr("This looks like {app} gateway", { app: withArticle(seen.app_name ?? seen.app ?? "") })}</strong>,
                address: seen.address,
              })}
            </p>
            {seen.self_signed && (
              <p className="small muted">
                {tr("Its HTTPS certificate is self-signed; the form allows that for you when you save.")}
              </p>
            )}
            <p className="svc-actions">
              <a className="button primary" href={href({ page: "sources", add: seen.kind, url })}>
                {tr("Connect {app}", { app: seen.app_name ?? "" })}
              </a>
              <button type="button" onClick={() => setSeen(null)}>
                {tr("Not this")}
              </button>
            </p>
          </div>
        </div>
      )}
      {seen && !(seen.sure && seen.kind) && (
        <p className="small">
          {seen.address ? tr("Rackward isn't sure what your gateway at {address} is", { address: seen.address }) : tr("Rackward couldn't find your gateway")}
          {seen.title && <> {tr("(its page is called “{title}”)", { title: seen.title })}</>}
          {seen.app_name && !seen.kind && <>: {tr("it looks like {app}, which Rackward has no source for", { app: seen.app_name })}</>}
          {seen.app_name && seen.kind && <>: {tr("it may be {app}", { app: seen.app_name })}</>}
          {seen.error && <>: {sourceDiagnostic(seen.error)}</>}.{" "}
          {rich("Pick it from {list}.", { list: <a href={href({ page: "sources", add: "network" })}>{tr("the list of network sources")}</a> })}
        </p>
      )}
    </div>
  );
}

export function GettingStarted({ demo, onLoggedOut }: { demo: boolean; onLoggedOut: () => void }) {
  const { state, reload } = useSetupState(onLoggedOut, demo);
  const ui = useUI();
  useEffect(() => {
    const t = window.setInterval(reload, 15000); // a scan finishing ticks step 3
    return () => window.clearInterval(t);
  }, [reload]);

  if (!state) {
    return (
      <div className="page">
        <PageBar />
        <main className="page-body">
          <p className="muted">{tr("Loading…")}</p>
        </main>
      </div>
    );
  }
  const p = progressOf(state, ui.skipped);
  const skipped = (step: SkippableStep) => !p[step] && ui.skipped.includes(step);
  const skip = (step: SkippableStep) => (state.demo ? undefined : (on: boolean) => ui.skipStep(step, on));
  const open = (step: SkippableStep) => !p[step] && !skipped(step);
  const failing = state.sources.filter((s) => s.enabled && s.last_run && !s.last_run.ok);
  const devices = state.sources.reduce((n, s) => n + (s.last_run?.ok ? (s.last_run.counts?.devices ?? 0) : 0), 0);
  const lastScan = state.sources
    .map((s) => s.last_run?.finished)
    .filter((x): x is string => !!x)
    .sort()
    .pop();
  const current = open("network") ? 1 : open("servers") ? 2 : !p.scanned ? 3 : open("alerts") ? 4 : 0;
  const has = (category: string) => state.sources.some((x) => stepCategory(state, x) === category);
  // Every source was tried and none could be read: it isn't "reading now".
  const allFailed = failing.length > 0 && state.sources.every((s) => !s.enabled || s.last_run);
  // Pi-hole and the like are connected, but nothing that draws the map is.
  const namesOnly = p.network ? undefined : state.sources.find((x) => x.last_run?.ok && state.kinds.find((k) => k.kind === x.kind)?.category === "network");

  return (
    <div className="page">
      <PageBar />
      <main className="page-body gs">
        <PageHeader
          title={tr("Get started")}
          sub={
            state.demo
              ? tr("This is the built-in demo lab: its sources are built in, so there's nothing to set up.")
              : p.done === p.total
                ? tr("All set. Rackward keeps everything below up to date by itself.")
                : tr("{done} of {total} done · each step ticks itself off once it works", { done: p.done, total: p.total })}
        />
        {ui.error && (
          <p className="error" role="alert">
            {ui.error}
          </p>
        )}
        <section className="card gs-intro">
          <p>
            {rich("Rackward learns your network from a few {readOnly} connections, called {sources}: your router or switches, your servers, your NAS. Everything else (the map, cables, VMs, web apps, health, the start page and media) is discovered from them, so the order below matters: the network first, then what runs on it.", {
              readOnly: <strong>{tr("read-only")}</strong>,
              sources: <em>{tr("sources")}</em>,
            })}
          </p>
          <p className="muted small">
            {tr("Each source has a step-by-step guide next to its form that shows how to create read-only access on that device. Rackward never changes anything on your network.")}
          </p>
        </section>

        <ol className="gs-steps plain">
          <Step
            n={1}
            done={p.network}
            current={current === 1}
            skipped={skipped("network")}
            onSkip={skip("network")}
            title={tr("Connect your network")}
            action={
              !p.network && (
                <a className="button primary" href={href({ page: "sources", add: "network" })}>
                  {tr("Add a router, switch or Wi-Fi controller")}
                </a>
              )
            }
          >
            <p>
              {rich("Add your router, your switches or your Wi-Fi controller: {brands} and more, or any switch that speaks {snmp}. This draws the map: your devices, their ports and which cable goes where. Switches know the most about cables, so add those too.", {
                brands: <strong>UniFi, Omada, MikroTik, Cisco, OpenWrt, OPNsense, pfSense, FRITZ!Box</strong>,
                snmp: <strong>SNMP</strong>,
              })}
            </p>
            {namesOnly && (
              <p className="muted small">
                {tr("{name} is connected, but it can't draw the map by itself. Add a router or a switch too.", { name: namesOnly.name })}
              </p>
            )}
            {(!p.network || state.demo) && <FindRouter />}
          </Step>
          <Step
            n={2}
            done={p.servers}
            current={current === 2}
            skipped={skipped("servers")}
            onSkip={skip("servers")}
            title={tr("Add your servers and storage")}
            action={
              !p.servers && (
                <a className="button primary" href={href({ page: "sources", add: "servers" })}>
                  {tr("Add a server or NAS")}
                </a>
              )
            }
          >
            <p>
              {rich("Add what your apps run on: {servers} or any Linux machine, and your NAS ({nas}). One is enough to begin. Rackward then finds your VMs, containers and web apps, checks those apps (Services), fills your start page (Home) and watches your disks (Health).", {
                servers: <strong>Docker, Proxmox, VMware ESXi, Kubernetes</strong>,
                nas: "TrueNAS, Unraid, Synology, QNAP, UniFi NAS",
              })}
            </p>
          </Step>
          <Step
            n={3}
            done={p.scanned}
            current={current === 3}
            title={tr("Let the first scan finish")}
            action={
              p.scanned ? (
                <a className="button" href={href({ page: "map" })}>
                  {tr("Open the map")}
                </a>
              ) : undefined
            }
          >
            {state.demo ? (
              <p>{tr("The demo lab is scanned every half minute.")}</p>
            ) : p.scanned ? (
              <p>
                {tn(devices, "Found {n} device", "Found {n} devices")}
                {lastScan && <> · {tr("last read {when}", { when: timeAgo(lastScan) })}</>}. {tr("Scans repeat by themselves every few minutes.")}
              </p>
            ) : state.sources.length === 0 ? (
              <p className="muted">{tr("Starts as soon as you save your first source; it takes about a minute.")}</p>
            ) : allFailed ? (
              <p>{tr("Rackward tried, but couldn't read anything yet. It tries again by itself every few minutes, so once you've fixed the problem below, this step ticks itself off.")}</p>
            ) : (
              <p>{tr("Reading your sources now. This takes about a minute; this page updates by itself.")}</p>
            )}
            {failing.length > 0 && (
              <div className="gs-problem" role="alert">
                <strong>{tn(failing.length, "A source can't be read:", "{n} sources can't be read:")}</strong>
                <ul className="plain small">
                  {failing.map((s) => (
                    <li key={s.name}>
                      <strong>{s.name}</strong>: <span className="bad">{s.last_run?.error ? sourceDiagnostic(s.last_run.error) : tr("failed")}</span>
                    </li>
                  ))}
                </ul>
                {rich("{fix} (open its guide for common causes).", { fix: <a href={href({ page: "sources" })}>{tr("Fix it on the Sources page")}</a> })}
              </div>
            )}
          </Step>
          <Step
            n={4}
            done={p.alerts}
            current={current === 4}
            skipped={skipped("alerts")}
            onSkip={skip("alerts")}
            title={tr("Get told when something breaks")}
            action={
              !p.alerts && (
                <a className="button primary" href={href({ page: "alerts" })}>
                  {tr("Set up alerts")}
                </a>
              )
            }
          >
            <p>
              {tr("Pick where messages go (your phone through ntfy, Discord, Telegram, email…) and what you want to hear about. You get one message per real problem, not one per thing it took down, and one when it's fixed.")}
            </p>
            {state.alerts && state.alerts.targets.length > 0 && state.alerts.rules.length === 0 && !state.alerts.chosen && (
              <p className="small bad">{tr("You have a place to send alerts. One step left: choose what you want to hear about.")}</p>
            )}
          </Step>
        </ol>

        <section className="card">
          <h3>{tr("When you're ready")}</h3>
          <ul className="plain gs-extras">
            <li>
              <span className={`dot dot-${state.mediaApps > 0 ? "up" : "gone"}`} />{" "}
              {rich("{media}: follow a request from Seerr or Tofa through Sonarr/Radarr (or HolyArrs, which is all of them) and your download client to your media server (Plex, Emby, Jellyfin or Tofa).", { media: <a href={href({ page: "media" })}>{tr("Media")}</a> })}{" "}
              <span className="muted">{tr("Needs step 2 first: the apps are found on your servers.")}</span>
            </li>
            <li>
              <span className={`dot dot-${has("proxies") ? "up" : "gone"}`} />{" "}
              {rich("{domains}: add your reverse proxy (Nginx Proxy Manager, Caddy, Traefik), Cloudflare Tunnel or Pangolin to see every name and when its certificate expires.", { domains: <a href={href({ page: "sources", add: "proxies" })}>{tr("Domains and certificates")}</a> })}
            </li>
            <li>
              <span className={`dot dot-${has("backups") ? "up" : "gone"}`} />{" "}
              {rich("{backups}: see what has no recent copy. Proxmox and TrueNAS backups show up by themselves; add Proxmox Backup Server, Duplicati, Kopia, Backrest, UrBackup, Zerobyte or Healthchecks if you use them.", { backups: <a href={href({ page: "sources", add: "backups" })}>{tr("Backups")}</a> })}
            </li>
            <li>
              <span className={`dot dot-${has("power") ? "up" : "gone"}`} />{" "}
              {rich("{power}: add a UPS, a smart plug or a server's controller to see what your gear draws, what it costs and what happens in a power cut.", { power: <a href={href({ page: "sources", add: "power" })}>{tr("Power")}</a> })}
            </li>
            <li>
              <span className="dot dot-gone" />{" "}
              {rich("{logs}: sign-ins, SSH, port changes. Sources already send theirs; other devices can send syslog (see {where} on the Logs page).", { logs: <a href={href({ page: "logs" })}>{tr("Logs")}</a>, where: <em>{tr("Where logs come from")}</em> })}
            </li>
            <li>
              <span className="dot dot-gone" />{" "}
              {rich("{racks}: draw your rack and put each device in its slot.", { racks: <a href={href({ page: "racks" })}>{tr("Racks")}</a> })}
            </li>
          </ul>
        </section>
      </main>
    </div>
  );
}
