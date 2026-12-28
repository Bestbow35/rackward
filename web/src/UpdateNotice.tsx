// How people hear that Rackward has an update (decision 0047): the question,
// asked once and answered before anything else; and a banner on every page
// while a newer release is out.
import { useEffect, useState } from "react";
import { refreshAbout, useAbout, versionLabel } from "./AboutPage";
import { api, HttpError } from "./api";
import { loadNewBuild, useNewBuild } from "./build";
import { CopyButton } from "./CopyButton";
import { HeldBanner } from "./HeldVersion";
import { Icon } from "./Icons";

/**
 * The top of every page: Rackward was updated while this page was open and
 * something typed here isn't saved, so it asks before loading the new version
 * (decision 0061); an update that didn't start (decision 0150); otherwise the release banner.
 */
/** edits: false for a view-only user, who can't update and would hide the notice for everyone. */
export function TopBanner({ edits }: { edits: boolean }) {
  const held = !!useAbout()?.container?.failed;
  return useNewBuild() ? <NewBuildBar /> : !edits ? null : held ? <HeldBanner /> : <UpdateBanner />;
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

function Command({ text }: { text: string }) {
  return (
    <div className="up-cmd">
      <code>{text}</code>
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

/** How to update, for each way of installing. */
export function UpdateSteps() {
  const inContainer = !!useAbout()?.container;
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
            <strong>Rackward doesn't update itself.</strong> Say yes and it asks GitHub once a day for the newest release. When there is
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
    const t = window.setInterval(again, 10 * 60 * 1000);
    document.addEventListener("visibilitychange", again);
    return () => {
      window.clearInterval(t);
      document.removeEventListener("visibilitychange", again);
    };
  }, []);
  const l = a?.latest;
  if (!a?.rackward_releases || !l?.newer || !l.version || l.dismissed || closed === l.version) return null;
  const version = l.version;
  return (
    <aside className={`up-banner ${how ? "open" : ""}`} aria-label="Rackward update">
      <div className="up-line">
        <Icon name="update" />
        <p role="status">
          <strong>Rackward {versionLabel(version)} is available.</strong> You're on {versionLabel(a.version)}.
        </p>
        <button className="primary" onClick={() => setHow((x) => !x)} aria-expanded={how}>
          How to update
        </button>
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
