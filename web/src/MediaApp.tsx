// One app of the media stack in full (decision 0087): shown under the diagram when its card is clicked. What it
// holds, what is wrong in its own words, and what it is connected to.
import { language, tc, tr, tn } from "./i18n";
import { rich } from "./rich";
import type { MediaAppDTO, MediaEdgeDTO } from "./api";
import { ActionsCard } from "./ActionsCard";
import { Icon } from "./Icons";
import { iconVars, type AppIcon } from "./mediaIcons";
import { ago, appName, bytes, initials, KINDS, nameIn, scanText, sentence } from "./mediaNames";
import { MediaFolders } from "./MediaFoldersView";
import { FOLDER_ISSUE } from "./mediaFolders";
import { href } from "./route";

// Translate the displayed stats here. The diagram still looks up the original API labels.
const LABEL: Record<string, string> = {
  down: tr("download speed"), up: tr("upload speed"), queue: tr("in the queue"), playing: tr("streaming now"),
  "failed today": tr("failed in 24 h"), providers: tr("subtitle providers"), "providers waiting": tr("of them waiting"),
  downloading: tr("downloading"), stalled: tr("stalled"), completed: tr("completed"), errored: tr("errored"),
  libraries: tr("libraries"), requests: tr("requests"), "waiting for approval": tr("waiting for approval"),
  unpacking: tr("unpacking"), failed: tr("failed"),
  movies: tc("media stat", "movies"),
  series: tc("media stat", "series"),
  shows: tc("media stat", "shows"),
  artists: tc("media stat", "artists"),
  authors: tc("media stat", "authors"),
  books: tc("media stat", "books"),
  tracks: tc("media stat", "tracks"),
  songs: tc("media stat", "songs"),
  podcasts: tc("media stat", "podcasts"),
  hours: tc("media stat", "hours"),
  "on disk": tc("media stat", "on disk"),
  "missing files": tc("media stat", "missing files"),
  "movies missing subtitles": tc("media stat", "movies missing subtitles"),
  "episodes missing subtitles": tc("media stat", "episodes missing subtitles"),
  indexers: tc("media stat", "indexers"),
  "indexers failing": tc("media stat", "indexers failing"),
  "queue problems": tc("media stat", "queue problems"),
  "movies in queue": tc("media stat", "movies in queue"),
  "shows in queue": tc("media stat", "shows in queue"),
  "music in queue": tc("media stat", "music in queue"),
  "movies needing a decision": tc("media stat", "movies needing a decision"),
  "shows needing a decision": tc("media stat", "shows needing a decision"),
  "music needing a decision": tc("media stat", "music needing a decision"),
  "getting details": tc("media stat", "getting details"),
  processed: tc("media stat", "processed"),
  processing: tc("media stat", "processing"),
  "out of schedule": tc("media stat", "out of schedule"),
  saved: tc("media stat", "saved"),
  state: tc("media stat", "state"),
};

export function AppPanel({ a, apps, edges, icon, link, here, onShow, onClose }: {
  a: MediaAppDTO;
  apps: MediaAppDTO[];
  edges: MediaEdgeDTO[];
  icon?: AppIcon;
  link: string;
  /** Requests at its card now. */
  here: number;
  onShow: () => void;
  onClose?: () => void;
}) {
  const k = KINDS[a.kind];
  const name = appName(a.name, a.kind);
  const own = a.kind === "custom"; // it says nothing itself (decision 0134)
  const problems = a.issues.filter((x) => x.level !== "info");
  const notes = a.issues.filter((x) => x.level === "info");
  const scan = a.status === "up" ? scanText(a.scan, Date.now()) : "";
  const out = edges.filter((e) => e.from === a.name);
  return (
    <section className={`card ma ma-${a.health}`} aria-label={tr("{name} details", { name })} style={{ ["--brand" as string]: k?.color ?? "var(--accent)" }}>
      <header>
        <span className={`mf-mark ${icon ? "has-icon" : ""}`} aria-hidden="true">
          {icon ? <span className="tile-icon tile-icon-themed" style={iconVars(icon)} /> : (own ? initials(name) : (k?.mark ?? a.kind.slice(0, 2)))}
        </span>
        <span className="ma-name">
          <h3>{name}</h3>
          <span className="small muted">
            <i className={`ma-light ${a.unchecked ? "" : a.health}`} aria-hidden="true" />
            {a.status === "down" ? (
              <span className="bad">{tr("down")}{a.since && tr(" for {ago}", { ago: ago(a.since, Date.now()) })}</span>
            ) : (
              <>
                {a.unchecked ? tr("not checked") : own ? tr("up") : a.health === "degraded" ? tr("running, with problems") : tr("running")}
                {a.version && tr(" · version {version}", { version: a.version })}
              </>
            )}
          </span>
        </span>
        <span className="ma-links">
          {link && (
            <a className="button small" href={link} target="_blank" rel="noopener noreferrer">
              {tr("Open {name}", { name })} <Icon name="external" size={12} />
            </a>
          )}
          {a.device_id && (
            <a className="button small" href={href({ page: "device", id: a.device_id })}>
              {tr("The machine it runs on")}
            </a>
          )}
          {onClose && (
            <button type="button" className="icon-btn ghost" onClick={onClose} aria-label={tr("Close the details")}>
              <Icon name="close" size={16} />
            </button>
          )}
        </span>
      </header>
      {a.status === "down" && (
        <p className="ma-down">
          {sentence(a.error || tr("it doesn't answer."))}
          {a.requests > 0 && tn(a.requests, " {n} request can't move until it's back.", " {n} requests can't move until it's back.")}
        </p>
      )}
      <div className="ma-cols">
        {!own && <div className="ma-col">
          {a.stats.length > 0 && (
            <div className="mp-figs">
              {a.stats.map((s) => (
                <div key={s.label} className={`mp-fig ${s.bad ? "bad" : ""}`}>
                  <span className="v">{/^\d+$/.test(s.value) ? Number(s.value).toLocaleString(language) : s.label === "state" && s.value === "paused" ? tr("paused") : s.value}</span>
                  <span className="l">{LABEL[s.label] ?? s.label}</span>
                </div>
              ))}
            </div>
          )}
          {scan && <p className={`small ${!a.scan?.running && a.scan?.result === "failed" ? "bad" : "muted"}`}>{scan}</p>}
          {a.nas && <DownloadsOnNAS nas={a.nas} />}
          {here > 0 && (
            <button type="button" className="linklike" onClick={onShow}>
              {tn(here, "Show the {n} request here", "Show the {n} requests here")}
            </button>
          )}
          {a.kind === "qbittorrent" && <ActionsCard subject={`app:${a.name}`} bare />}
        </div>}
        {(a.issues.length > 0 || a.health === "ok") && (
          <div className="ma-col">
            {problems.length > 0 && (
              <>
                <span className="mf-lbl">{own ? tr("Needs a look") : tr("What it reports")}</span>
                <ul className="plain ma-issues">
                  {problems.map((x, i) => (
                    <li key={i} className={x.level}>
                      {x.message}
                    </li>
                  ))}
                </ul>
              </>
            )}
            {notes.map((x, i) => (
              <p key={i} className="small muted">
                {x.message}
              </p>
            ))}
            {a.issues.length === 0 && a.status === "up" && <p className="small muted">{own ? tr("Its address answers.") : tr("It reports no problems.")}</p>}
          </div>
        )}
        {out.length > 0 && (
          <div className="ma-col">
            <span className="mf-lbl">{tr("Connected to")}</span>
            <ul className="plain ma-edges">
              {out.map((e) => (
                <li key={e.to + e.role}>
                  <b className={apps.some((x) => x.name === e.to && x.status === "down") ? "bad" : ""}>{nameIn(apps, e.to)}</b>
                  <span className="muted small">{e.detail}</span>
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>
      <MediaFolders kind={a.kind} device={a.device_id} said={problems.some((x) => FOLDER_ISSUE.test(x.message))} tick={a.checked_at} />
    </section>
  );
}

// A download client's card: what the downloads take on the NAS.
function DownloadsOnNAS({ nas }: { nas: NonNullable<MediaAppDTO["nas"]> }) {
  const lib = href({ page: "media", id: "library" });
  if (nas.areas.length === 0) {
    return (
      <a className="small" href={lib}>
        {nas.within.length > 0
          ? tr("Downloads are inside {within} on the NAS, with no size of their own", { within: nas.within.join(", ") })
          : tr("Downloads not found on the NAS: choose where they are")}
      </a>
    );
  }
  return (
    <p className="small muted">
      {rich("Its downloads take {label} on the NAS ({areas})", { label: <b>{bytes(nas.used)}</b>, areas: nas.areas.join(", ") })}
      {nas.snapshots > 0 && tr(", {bytes} of it snapshots", { bytes: bytes(nas.snapshots) })}. <a href={lib}>{tr("Library & storage")}</a>
    </p>
  );
}
