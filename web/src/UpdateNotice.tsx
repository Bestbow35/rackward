// How people hear that Rackward has an update (decision 0047): the question,
// asked once and answered before anything else; and a banner on every page
// while a newer release is out.
import { useEffect, useState } from "react";
import { refreshAbout, useAbout, versionLabel } from "./AboutPage";
import { api, HttpError } from "./api";
import { CopyButton } from "./CopyButton";
import { Icon } from "./Icons";
import { href } from "./route";

/** The installer, run again, is the upgrade. */
export const UPGRADE_COMMAND = "curl -fsSL https://github.com/Bestbow35/rackward/releases/latest/download/install.sh | bash";

export function UpgradeCommand() {
  return (
    <div className="up-cmd">
      <code>{UPGRADE_COMMAND}</code>
      <CopyButton text={UPGRADE_COMMAND} />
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
    <aside className="up-banner" aria-label="Rackward update">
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
          <p>
            Run this on the machine Rackward is installed on, as root (in its container, if the Proxmox script made one). It keeps your
            settings and data, and goes back to this version by itself if the new one doesn't start.
          </p>
          <UpgradeCommand />
          <p className="muted">
            Installed another way, or want the details? <a href={href({ page: "about" })}>About Rackward</a>
          </p>
        </div>
      )}
    </aside>
  );
}
