// About (M19, decision 0034): Rackward's own version, commit, build date and
// database schema; the opt-in check for a newer release; how to upgrade and
// roll back; the release notes the binary carries. Also the "What's new"
// panel shown once after an upgrade, and the shared about data the sidebar
// reads its version line from.
import { t, tc, tn } from "./i18n";
import { rich } from "./rich";
import { Fragment, useCallback, useEffect, useState, type ReactNode } from "react";
import { api, HttpError, type AboutReport, type ChangelogSection } from "./api";
import { Modal } from "./ManualTools";
import { href } from "./route";
import { refreshAbout, useAbout } from "./aboutData";
import { PageBar, PageHeader } from "./Shell";
import { timeAgo } from "./time";
import { ButtonIsOn, UpdateButton, UpdateSteps } from "./UpdateNotice";
import { useCanEdit } from "./role";

// The project's Discord server and Telegram chat: questions, problems and ideas. Only links; Rackward sends nothing there.
const DISCORD_URL = "https://discord.gg/JwuEU7hmTB";
const CHAT_URL = "https://t.me/+BjS_6yiBFb45Yjhh";

/** "v1.2.0" for a release, the short build string otherwise. */
export function versionLabel(v: string): string {
  return /^v?\d+\.\d+\.\d+$/.test(v) ? (v.startsWith("v") ? v : `v${v}`) : v;
}

// A small Markdown subset for the changelog: ### headings, - lists, `code`,
// **bold**, *italics*, [links](url), paragraphs. Text only: React escapes it. A link to a file in
// the repository (docs/…) shows as its text: there's nothing here to open.
function inline(s: string): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /`([^`]+)`|\[([^\]]+)\]\(([^)\s]+)\)|\*\*((?:[^*]|\*[^*\s][^*]*\*)+)\*\*|\*([^*\s](?:[^*]*[^*\s])?)\*/g;
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(s))) {
    if (m.index > last) out.push(s.slice(last, m.index));
    if (m[1] !== undefined) out.push(<code key={m.index}>{m[1]}</code>);
    else if (m[2] !== undefined && !/^https?:\/\//i.test(m[3]!)) out.push(m[2]);
    else if (m[2] !== undefined)
      out.push(
        <a key={m.index} href={m[3]} target="_blank" rel="noreferrer">
          {m[2]}
        </a>,
      );
    else if (m[4] !== undefined) out.push(<strong key={m.index}>{inline(m[4])}</strong>);
    else out.push(<em key={m.index}>{m[5]}</em>);
    last = m.index + m[0].length;
  }
  if (last < s.length) out.push(s.slice(last));
  return out;
}

export function Markdown({ text }: { text: string }) {
  const blocks: ReactNode[] = [];
  let list: string[] = [];
  let para: string[] = [];
  const flush = () => {
    if (para.length) blocks.push(<p key={blocks.length}>{inline(para.join(" "))}</p>);
    if (list.length)
      blocks.push(
        <ul key={blocks.length}>
          {list.map((x, i) => (
            <li key={i}>{inline(x)}</li>
          ))}
        </ul>,
      );
    para = [];
    list = [];
  };
  for (const raw of text.split("\n")) {
    const line = raw.trimEnd();
    if (/^#{3,6}\s/.test(line)) {
      flush();
      blocks.push(<h4 key={blocks.length}>{inline(line.replace(/^#+\s*/, ""))}</h4>);
    } else if (/^\s*[-*]\s/.test(line)) {
      if (para.length) flush();
      list.push(line.replace(/^\s*[-*]\s/, ""));
    } else if (/^\s{2,}\S/.test(line) && list.length) {
      list[list.length - 1] += " " + line.trim(); // a list item's next line
    } else if (line.trim() === "") {
      flush();
    } else {
      if (list.length) flush();
      para.push(line.trim());
    }
  }
  flush();
  return <div className="md">{blocks}</div>;
}

function Sections({ sections }: { sections: ChangelogSection[] }) {
  return (
    <>
      {sections.map((s) => (
        <Fragment key={s.version || "unreleased"}>
          <h3 className="ab-rel">
            {s.version ? `v${s.version}` : tc("software version", "Not released yet")}
            {s.date && <span className="muted small"> · {s.date}</span>}
          </h3>
          <Markdown text={s.body} />
        </Fragment>
      ))}
    </>
  );
}

/** Shown once after an upgrade: the releases since the version seen last. */
export function WhatsNew() {
  const a = useAbout();
  const [closed, setClosed] = useState(false);
  const done = useCallback(() => {
    setClosed(true);
    api.aboutSeen().catch(() => undefined);
  }, []);
  // The update question comes first (UpdateNotice.tsx).
  if (!a?.whats_new || a.ask_releases || closed) return null;
  return (
    <Modal title={t("What's new in Rackward {version}", { version: versionLabel(a.whats_new.to) })} onClose={done}>
      <p className="muted">{t("Updated from {version}.", { version: versionLabel(a.whats_new.from) })}</p>
      <div className="ab-whatsnew">
        <Sections sections={a.whats_new.sections} />
      </div>
      <div className="form-actions">
        <button className="primary" onClick={done}>
          {t("Got it")}
        </button>
      </div>
    </Modal>
  );
}

export function AboutPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const shared = useAbout();
  const [a, setA] = useState<AboutReport | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const edits = useCanEdit();
  useEffect(() => setA(shared), [shared]);
  // What the app read when it was opened can be hours old: ask again on this page.
  useEffect(() => void refreshAbout().catch(() => undefined), []);
  const save = (b: { rackward_releases?: boolean; release_alerts?: boolean }) => {
    setBusy(true);
    api
      .updateSettings(b)
      .then(() => new Promise((r) => setTimeout(r, b.rackward_releases ? 2500 : 0))) // the check runs right away
      .then(refreshAbout)
      .then((x) => (setA(x), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : t("Could not save the setting."));
      })
      .finally(() => setBusy(false));
  };
  const unreleased = a?.changelog.find((s) => !s.version);
  const released = a?.changelog.filter((s) => s.version) ?? [];

  return (
    <div className="page">
      <PageBar current="about" />
      <main className="page-body">
        <PageHeader
          title={t("About Rackward")}
          sub={a && versionLabel(a.version)}
        />
        {err && <p className="error">{err}</p>}
        {a && (
          <>
            <section className="card ab-card">
              <h3>{t("This installation")}</h3>
              <dl className="ab-facts">
                <dt>{t("Version")}</dt>
                <dd className="mono">{a.version}</dd>
                <dt>{t("Commit")}</dt>
                <dd className="mono">{a.commit}</dd>
                <dt>{t("Built")}</dt>
                <dd>{a.date}</dd>
                <dt>{t("Database schema")}</dt>
                <dd>{a.schema}</dd>
                {a.last_upgrade && (
                  <>
                    <dt>{t("Last upgrade")}</dt>
                    <dd>
                      {rich("{when}: schema {from} → {to}{by}. A copy of the database from before it is kept for {restore}.", {
                        when: timeAgo(a.last_upgrade.at), from: a.last_upgrade.from_schema, to: a.last_upgrade.to_schema,
                        by: a.last_upgrade.by && <span className="muted"> {t("(by {version})", { version: versionLabel(a.last_upgrade.by) })}</span>,
                        restore: <code>{a.container ? "rackward container restore" : "rackward rollback"}</code>,
                      })}
                    </dd>
                  </>
                )}
                {a.container?.image && (
                  <>
                    <dt>{t("Container image")}</dt>
                    <dd>
                      {t("{version}. The newer version was installed over it from the app. Once the container gets another image, that image's version runs.", { version: versionLabel(a.container.image) })}
                    </dd>
                  </>
                )}
                {a.container?.not_kept && (
                  <>
                    <dt>{t("Undoing an update")}</dt>
                    <dd>
                      {t("Not possible by itself: this version couldn't be kept in the data folder ({reason}). Copy the volume before you update.", { reason: a.container.not_kept })}
                    </dd>
                  </>
                )}
              </dl>
              {!a.release && (
                <p className="muted small">
                  {t("This is a development build, not a release: there's no newer release to compare it with, and What's new isn't shown.")}
                </p>
              )}
            </section>

            {edits && <section className="card ab-card">
              <h3>{t("How to update")}</h3>
              {a.one_click && a.one_click.state !== "off" ? (
                <div className="small">
                  <ButtonIsOn newest={!!a.latest?.version && !a.latest.newer} checks={a.rackward_releases} docker={!!a.container} />
                  <p>{t("Updating by hand works too:")}</p>
                </div>
              ) : (
                <p className="small">{t("Rackward doesn't update itself. How was it installed?")}</p>
              )}
              <div className="small">
                <UpdateSteps />
              </div>
            </section>}

            {edits && <section className="card ab-card">
              <h3>{t("New releases")}</h3>
              <label className="ab-switch">
                <input type="checkbox" checked={a.rackward_releases} disabled={busy} onChange={(e) => save({ rackward_releases: e.target.checked })} />
                <span>
                  {t("Tell me when a new Rackward is released")}
                  <span className="muted small">
                    {" "}
                    — {t("asks GitHub once an hour. Nothing is sent but the request itself: not your version, not anything about your lab.")}
                  </span>
                </span>
              </label>
              <label className="ab-switch">
                <input
                  type="checkbox"
                  checked={a.release_alerts}
                  disabled={busy || !a.rackward_releases}
                  onChange={(e) => save({ release_alerts: e.target.checked })}
                />
                <span>
                  {t("Also send a message to my alert targets")}
                  <span className="muted small">
                    {" "}
                    — {t("once per release.")}{" "}
                    {a.alert_targets === 0 ? (
                      <>
                        {rich("No target yet: {link}.", { link: <a href={href({ page: "alerts" })}>{t("add one on the Alerts page")}</a> })}
                      </>
                    ) : (
                      tn(a.alert_targets, "{n} target.", "{n} targets.")
                    )}
                  </span>
                </span>
              </label>
              {a.rackward_releases && a.latest?.error && (
                <p className="small bad">{t("Couldn't check {when}: {error}", { when: timeAgo(a.latest.checked), error: a.latest.error })}</p>
              )}
              {a.rackward_releases && a.latest?.version && (
                <p className={a.latest.newer ? "ab-newer" : "muted"}>
                  {a.latest.newer ? (
                    <>
                      <strong>{t("Rackward {version} is available", { version: versionLabel(a.latest.version) })}</strong>
                      {a.latest.published && <> {t("(released {when})", { when: timeAgo(a.latest.published) })}</>}.{" "}
                    </>
                  ) : (
                    <>{t("The newest release is {version}.", { version: versionLabel(a.latest.version) })} </>
                  )}
                  {a.latest.url && (
                    <a href={a.latest.url} target="_blank" rel="noreferrer">
                      {t("Release notes")}
                    </a>
                  )}
                  <span className="muted small"> · {t("checked {when}", { when: timeAgo(a.latest.checked) })}</span>
                </p>
              )}
              {a.rackward_releases && a.latest?.newer && (a.one_click?.state === "ready" || a.one_click?.state === "failed") && (
                <UpdateButton label={t("Update to {version}", { version: versionLabel(a.latest.version ?? "") })} />
              )}
              {a.rackward_releases && !a.latest && <p className="muted small">{t("Checking…")}</p>}
            </section>}

            <section className="card ab-card ab-chat">
              <div className="ab-chat-text">
                <h3>{t("Join the chat")}</h3>
                <p className="small">
                  {t("Ask a question, report a problem, or tell us what you'd like Rackward to do next. It helps to say what gear you run, so we know which sources matter most.")}
                </p>
              </div>
              <div className="ab-chat-links">
                <a className="button primary" href={DISCORD_URL} target="_blank" rel="noreferrer">
                  {t("Join the Discord server")}
                </a>
                <a className="button" href={CHAT_URL} target="_blank" rel="noreferrer">
                  {t("Open the Telegram chat")}
                </a>
              </div>
            </section>

            <section className="card ab-card">
              <h3>{t("Built with")}</h3>
              <p className="small">
                {rich("Home's widgets are ported from {homepage} (GPL-3.0), rewritten in Go to only read. Its app icons come from {icons} (Apache-2.0); the logos belong to their owners. Port layouts come from the NetBox devicetype-library (CC0). Every license is in THIRD_PARTY_NOTICES.txt, or run {command}.", {
                  homepage: <a href="https://github.com/gethomepage/homepage" target="_blank" rel="noreferrer">Homepage</a>,
                  icons: <a href="https://github.com/homarr-labs/dashboard-icons" target="_blank" rel="noreferrer">dashboard-icons</a>,
                  command: <code>rackward licenses</code>,
                })}
              </p>
            </section>

            <section className="card ab-card">
              <h3>{t("Release notes")}</h3>
              {released.length > 0 && <Sections sections={released} />}
              {unreleased && released.length === 0 && (
                <>
                  <p className="muted small">{t("No release has been made yet. This build carries:")}</p>
                  <Markdown text={unreleased.body} />
                </>
              )}
            </section>
          </>
        )}
      </main>
    </div>
  );
}
