// How people hear that Rackward has an update (decision 0047): the question,
// asked once and answered before anything else; and a banner on every page
// while a newer release is out, with a button that installs it where root
// allowed that (decision 0164).
import { useEffect, useState, useSyncExternalStore } from "react";
import { versionLabel } from "./AboutPage";
import { refreshAbout, useAbout } from "./aboutData";
import { Confirm } from "./ActionsCard";
import { api, HttpError, type AboutReport, type Action } from "./api";
import { loadNewBuild, useNewBuild } from "./build";
import { CopyButton } from "./CopyButton";
import { HeldBanner } from "./HeldVersion";
import { Icon } from "./Icons";
import { href } from "./route";
import { timeAgo } from "./time";
import { failedUpdate, updatingTo, type Asked } from "./updateState";

/**
 * The top of every page: Rackward was updated while this page was open and
 * something typed here isn't saved, so it asks before loading the new version
 * (decision 0061); an update that didn't start (decision 0150); otherwise the release banner.
 */
/** edits: false for a view-only user, who can't update and would hide the notice for everyone. */
export function TopBanner({ edits }: { edits: boolean }) {
  const a = useAbout();
  const to = useUpdating();
  if (useNewBuild()) return <NewBuildBar />;
  if (!edits) return null;
  if (a?.container?.failed) return <HeldBanner />;
  return to ? <UpdatingBar to={to} /> : <UpdateBanner />;
}

// --- updating from the app (decision 0164) ---
let asked: Asked | null = null;
const listeners = new Set<() => void>();
function setAsked(x: Asked | null) {
  asked = x;
  listeners.forEach((f) => f());
}

/** The release being installed now, "" for none. */
function useUpdating(): string {
  const mine = useSyncExternalStore(
    (f) => (listeners.add(f), () => listeners.delete(f)),
    () => asked,
  );
  const a = useAbout();
  return a ? updatingTo(a, mine, Date.now()) : "";
}

function UpdatingBar({ to }: { to: string }) {
  // Rackward goes away for a moment and comes back as the new version (the page
  // then loads itself again, build.ts) or as the one that ran.
  const [, again] = useState(0);
  useEffect(() => {
    const t = window.setInterval(() => {
      refreshAbout().catch(() => undefined);
      again((n) => n + 1);
    }, 3000);
    return () => window.clearInterval(t);
  }, []);
  return (
    <aside className="up-banner" aria-label="Updating Rackward">
      <div className="up-line">
        <Icon name="update" />
        <p role="status">
          <strong>Installing Rackward {versionLabel(to)}…</strong> It's downloaded and checked, then Rackward restarts. This usually takes a minute
          or two, and you can leave this page open.
        </p>
      </div>
    </aside>
  );
}

/** Several releases behind: that the update skips to the newest, and what it brings (decision 0177). */
export function SeveralReleases({ a }: { a: Pick<AboutReport, "version" | "latest"> }) {
  const all = a.latest?.newer ? (a.latest.releases ?? []) : [];
  if (all.length < 2) return null;
  return (
    <div className="up-several">
      <p>
        <strong>
          Heads up: {all.length} releases have come out since {versionLabel(a.version)}.
        </strong>{" "}
        This update goes straight to the newest, {versionLabel(all[0]!.version)}, and includes everything from the ones in between.
      </p>
      <ul className="plain small">
        {all.map((r, i) => (
          <li key={r.version}>
            <strong>{versionLabel(r.version)}</strong>
            {i === 0 && " (the one you get)"}
            {r.published && <span className="muted"> · {timeAgo(r.published)}</span>}
            {r.url && (
              <>
                {" · "}
                <a href={r.url} target="_blank" rel="noreferrer">
                  What's new
                </a>
              </>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}

/** The button that installs the newest release, after asking. */
export function UpdateButton({ label }: { label: string }) {
  const [action, setAction] = useState<Action | null>(null);
  const [err, setErr] = useState("");
  const [looking, setLooking] = useState(false);
  const about = useAbout();
  const ask = async () => {
    setErr("");
    setLooking(true);
    // One may have come out since the last look. GitHub not answering is no reason to stop: the known one is offered.
    await api.checkRelease().catch(() => undefined);
    await refreshAbout().catch(() => undefined);
    await api.actions("rackward").then(
      (l) => {
        const x = l.find((v) => v.kind === "rackward_upgrade");
        if (x) setAction(x);
        else setErr("The update isn't available any more. Reload the page.");
      },
      (e: Error) => setErr(e.message),
    );
    setLooking(false);
  };
  return (
    <>
      <button className="primary" onClick={() => void ask()} disabled={looking}>
        {looking ? "Checking…" : label}
      </button>
      {err && (
        <span className="error" role="alert">
          {err}
        </span>
      )}
      {action && (
        <Confirm
          subject="rackward"
          a={action}
          onClose={() => setAction(null)}
          onDone={() => {
            setAction(null);
            setAsked({ to: action.arg ?? "", at: Date.now() });
            refreshAbout().catch(() => undefined);
          }}
        >
          {about && <SeveralReleases a={about} />}
        </Confirm>
      )}
    </>
  );
}

function NewBuildBar() {
  return (
    <aside className="up-banner" aria-label="Rackward was updated">
      <div className="up-line">
        <Icon name="update" />
        <p role="status">
          <strong>Rackward was updated.</strong> Save what you're typing, then reload to use the new version.
        </p>
        <button className="primary" onClick={loadNewBuild}>
          Reload
        </button>
      </div>
    </aside>
  );
}

/** The installer, run again, is the upgrade. */
export const UPGRADE_COMMAND = "curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash";

/** The same, once, to get the Update button. */
export const ONE_CLICK_COMMAND = `${UPGRADE_COMMAND} -s -- --allow-upgrades`;

/** What lets a container update itself (decision 0168). */
export const DOCKER_ONE_CLICK = `    environment:
      RACKWARD_CONTAINER_UPDATES: "true"`;

function Command({ text, lines }: { text: string; lines?: boolean }) {
  return (
    <div className="up-cmd">
      <code className={lines ? "up-lines" : undefined}>{text}</code>
      <CopyButton text={text} />
    </div>
  );
}

/** The same instructions as the README's "Updating" section: keep them in step. */
const README_UPDATING = "https://github.com/Bestbow35/rackward#updating";

type Way = "installer" | "proxmox" | "docker" | "source";

const WAYS: { id: Way; label: string }[] = [
  { id: "installer", label: "Installer (Linux or LXC)" },
  { id: "proxmox", label: "Proxmox script" },
  { id: "docker", label: "Docker" },
  { id: "source", label: "Built from source" },
];

/** Where the button is on: that it is, why there may be nothing to press now, and how it was set up. The guide to turn it
 * on (UpdateSteps) is gone by then, and people go looking for it. */
export function ButtonIsOn({ newest, checks, docker }: { newest: boolean; checks: boolean; docker: boolean }) {
  return (
    <>
      <p>
        <Icon name="check" size={14} /> <strong>The Update button is on.</strong>{" "}
        {!checks ? (
          <>
            To see it, also turn on the check under <em>New releases</em>.
          </>
        ) : newest ? (
          "You have the newest version, so there is nothing to press now."
        ) : null}{" "}
        When a new release is out, the button is at the top of every page. Rackward never updates without you.
      </p>
      <details>
        <summary>How it was turned on, and how to turn it off</summary>
        {docker ? (
          <>
            <p>
              On: this is set for <code>rackward</code> in <code>compose.yaml</code>, or as <code>-e</code> without Compose.
            </p>
            <Command text={DOCKER_ONE_CLICK} lines />
            <p>Off: take the line out and make the container again.</p>
          </>
        ) : (
          <>
            <p>On: the installer was run once like this, as root on the machine or in the container Rackward runs on.</p>
            <Command text={ONE_CLICK_COMMAND} />
            <p>Off: run it with this instead.</p>
            <Command text={ONE_CLICK_COMMAND.replace("--allow-upgrades", "--no-allow-upgrades")} />
          </>
        )}
      </details>
    </>
  );
}

/** How to update, for each way of installing. */
export function UpdateSteps() {
  const about = useAbout();
  const inContainer = !!about?.container;
  const [chosen, setWay] = useState<Way>();
  const way = chosen ?? (inContainer ? "docker" : "installer");
  return (
    <div className="up-steps">
      <span className="seg" role="group" aria-label="How was Rackward installed?">
        {WAYS.map((w) => (
          <button key={w.id} type="button" aria-pressed={way === w.id} onClick={() => setWay(w.id)}>
            {w.label}
          </button>
        ))}
      </span>
      {way === "installer" && (
        <ol>
          <li>
            Open a terminal on the machine Rackward runs on, as root.
          </li>
          <li>
            Run the installer again:
            <Command text={UPGRADE_COMMAND} />
            <span className="muted">
              “curl: command not found”? Run <code>apt-get update && apt-get install -y curl</code> first.
            </span>
          </li>
        </ol>
      )}
      {way === "proxmox" && (
        <ol>
          <li>
            In the Proxmox host's shell, find the Rackward container's number:
            <Command text="pct list" />
          </li>
          <li>
            Go into it (replace 100 with your number):
            <Command text="pct enter 100" />
          </li>
          <li>
            Inside the container, run:
            <Command text={`apt-get update && apt-get install -y curl && ${UPGRADE_COMMAND}`} />
          </li>
          <li>
            Type <code>exit</code> to leave the container.
          </li>
        </ol>
      )}
      {way === "docker" && (
        <ol>
          <li>
            With Compose, in the folder of your <code>compose.yaml</code>:
            <Command text="docker compose pull && docker compose up -d" />
          </li>
          <li>
            Without it, get the new image:
            <Command text="docker pull ghcr.io/bestbow35/rackward:latest" />
            then remove the container and make it again with the same options and volume.
          </li>
        </ol>
      )}
      {way === "source" && (
        <ol>
          <li>
            In the folder you built it from:
            <Command text="git pull && make build && sudo bash deploy/install.sh --binary ./rackward" />
          </li>
        </ol>
      )}
      {(way === "installer" || way === "proxmox") && about?.one_click?.state === "off" && (
        <div className="up-once">
          <p>
            <strong>Rather press a button?</strong> Run it like this once{way === "proxmox" && ", inside the container"}. It updates Rackward too, and from
            then on there is an <em>Update</em> button here when a new release is out:
          </p>
          <Command text={way === "proxmox" ? `apt-get update && apt-get install -y curl && ${ONE_CLICK_COMMAND}` : ONE_CLICK_COMMAND} />
          <p className="muted">
            Any admin can then install a newer official release, and nothing else. <code>--no-allow-upgrades</code> turns it off again.
          </p>
        </div>
      )}
      {way === "docker" && inContainer && about?.one_click?.state === "off" && (
        <div className="up-once">
          <p>
            <strong>Rather press a button?</strong> Add this to <code>rackward</code> in your <code>compose.yaml</code>, then run{" "}
            <code>docker compose up -d</code>:
          </p>
          <Command text={DOCKER_ONE_CLICK} lines />
          <p>
            Without Compose, make the container again with <code>-e RACKWARD_CONTAINER_UPDATES=true</code>. From then on there is an <em>Update</em> button here
            when a new release is out.
          </p>
          <p className="muted">
            Any admin can then install a newer official release, and nothing else. It goes into the volume, so Docker keeps showing the image's version. Rackward gets no
            access to Docker.
          </p>
        </div>
      )}
      <p>
        <strong>Your settings, passwords and data are kept.</strong>{" "}
        {way === "docker" && "They are in the volume. "}The database is copied before the new version changes it, and if the new version doesn't start, the
        previous one is put back by itself.
      </p>
      <p>
        <strong>Check it worked:</strong> reload this page; the version is shown on the About page.{" "}
        {way !== "docker" && (
          <>
            <strong>To go back</strong>, run <code>rackward rollback</code> as root on the same machine (it asks first; anything recorded
            since the update is lost).{" "}
          </>
        )}
        <a href={README_UPDATING} target="_blank" rel="noreferrer">
          These steps on GitHub
        </a>
      </p>
    </div>
  );
}

// The check runs as soon as it's switched on: look again for what it found.
function lookAgain() {
  for (const ms of [0, 3000, 15000]) window.setTimeout(() => refreshAbout().catch(() => undefined), ms);
}

/** Asked until answered: it covers the app and can't be closed any other way. */
export function ReleaseQuestion() {
  const a = useAbout();
  const [alerts, setAlerts] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [done, setDone] = useState(false);
  if (!a?.ask_releases || done) return null;
  const answer = (yes: boolean) => {
    setBusy(true);
    setErr("");
    api
      .updateSettings(yes ? { rackward_releases: true, release_alerts: alerts } : { rackward_releases: false })
      .then(() => {
        setDone(true);
        lookAgain();
      })
      .catch((e) => setErr(e instanceof HttpError ? e.message : "Could not save your answer."))
      .finally(() => setBusy(false));
  };
  return (
    <div className="modal-back up-ask">
      <div className="modal card" role="alertdialog" aria-modal="true" aria-labelledby="up-ask-title" aria-describedby="up-ask-text">
        <h3 id="up-ask-title">
          <Icon name="update" /> Want to know when Rackward has an update?
        </h3>
        <div id="up-ask-text">
          <p>
            <strong>Rackward doesn't update itself.</strong> Say yes and it asks GitHub once an hour for the newest release. When there is
            one, a banner appears on every page with how to update.
          </p>
          <p className="muted small">Nothing about you, your lab or your version is sent: only the request itself.</p>
        </div>
        <label className="up-check">
          <input type="checkbox" checked={alerts} disabled={busy} onChange={(e) => setAlerts(e.target.checked)} />
          <span>
            Also send a message to my alert targets (ntfy, Discord, email…), once per release
            {a.alert_targets === 0 && <span className="muted small"> · none yet: it's sent once you add one on the Alerts page</span>}
          </span>
        </label>
        {err && <p className="error">{err}</p>}
        <div className="form-actions up-answers">
          <button className="primary" autoFocus disabled={busy} onClick={() => answer(true)}>
            Yes, tell me about updates
          </button>
          <button disabled={busy} onClick={() => answer(false)}>
            No, don't check
          </button>
        </div>
        <p className="muted small up-foot">
          If you say no, you won't hear about new versions here, including security fixes. You can change this on the About page.
        </p>
      </div>
    </div>
  );
}

/** On every page while a newer release is out, until closed for that release. */
export function UpdateBanner() {
  const a = useAbout();
  const [how, setHow] = useState(false);
  const [closed, setClosed] = useState("");
  // A release found while the app is open shows up by itself.
  useEffect(() => {
    const again = () => document.visibilityState === "visible" && refreshAbout().catch(() => undefined);
    const t = window.setInterval(again, 2 * 60 * 1000); // for pages without the live stream
    document.addEventListener("visibilitychange", again);
    return () => {
      window.clearInterval(t);
      document.removeEventListener("visibilitychange", again);
    };
  }, []);
  const l = a?.latest;
  const failed = a && failedUpdate(a);
  const button = a?.one_click?.state === "ready" || a?.one_click?.state === "failed";
  if (a && failed) {
    return (
      <aside className={`up-banner ${how ? "open" : ""}`} aria-label="The update didn't work">
        <div className="up-line">
          <Icon name="update" />
          <p role="alert">
            <strong>The update to Rackward {versionLabel(failed.to)} didn't work.</strong> You're still on {versionLabel(a.version)}.
            {failed.reason && <> What went wrong: {failed.reason}.</>} <a href={href({ page: "logs" })}>Logs</a>
          </p>
          <UpdateButton label="Try again" />
          <button onClick={() => setHow((x) => !x)} aria-expanded={how}>
            Update by hand
          </button>
        </div>
        {how && (
          <div className="up-how small">
            <UpdateSteps />
          </div>
        )}
      </aside>
    );
  }
  if (!a?.rackward_releases || !l?.newer || !l.version || l.dismissed || closed === l.version) return null;
  const version = l.version;
  return (
    <aside className={`up-banner ${how ? "open" : ""}`} aria-label="Rackward update">
      <div className="up-line">
        <Icon name="update" />
        <p role="status">
          <strong>Rackward {versionLabel(version)} is available.</strong> You're on {versionLabel(a.version)}
          {l.releases && `, ${l.releases.length} releases behind`}.
        </p>
        {button ? (
          <UpdateButton label="Update" />
        ) : (
          <button className="primary" onClick={() => setHow((x) => !x)} aria-expanded={how}>
            How to update
          </button>
        )}
        {l.url && (
          <a href={l.url} target="_blank" rel="noreferrer">
            What's new
          </a>
        )}
        <button
          className="linklike up-hide"
          onClick={() => {
            setClosed(version);
            api.dismissRelease(version).then(refreshAbout).catch(() => undefined);
          }}
        >
          Hide until the next release
        </button>
      </div>
      {how && (
        <div className="up-how small">
          <UpdateSteps />
        </div>
      )}
    </aside>
  );
}
