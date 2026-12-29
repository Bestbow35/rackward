// One app of the media stack in full (decision 0087): shown under the diagram when its card is clicked. What it
// holds, what is wrong in its own words, and what it is connected to.
import type { MediaAppDTO, MediaEdgeDTO } from "./api";
import { ActionsCard } from "./ActionsCard";
import { Icon } from "./Icons";
import { iconVars, type AppIcon } from "./mediaIcons";
import { ago, appName, bytes, initials, KINDS, nameIn, plural, scanText, sentence } from "./mediaNames";
import { MediaFolders } from "./MediaFoldersView";
import { FOLDER_ISSUE } from "./mediaFolders";
import { href } from "./route";

// Stat labels that read badly beside their number.
const LABEL: Record<string, string> = { down: "download speed", up: "upload speed", queue: "in the queue", playing: "streaming now", "failed today": "failed in 24 h", providers: "subtitle providers", "providers waiting": "of them waiting" };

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
    <section className={`card ma ma-${a.health}`} aria-label={`${name} details`} style={{ ["--brand" as string]: k?.color ?? "var(--accent)" }}>
      <header>
        <span className={`mf-mark ${icon ? "has-icon" : ""}`} aria-hidden="true">
          {icon ? <span className="tile-icon tile-icon-themed" style={iconVars(icon)} /> : (own ? initials(name) : (k?.mark ?? a.kind.slice(0, 2)))}
        </span>
        <span className="ma-name">
          <h3>{name}</h3>
          <span className="small muted">
            <i className={`ma-light ${a.unchecked ? "" : a.health}`} aria-hidden="true" />
            {a.status === "down" ? (
              <span className="bad">down{a.since && ` for ${ago(a.since, Date.now())}`}</span>
            ) : (
              <>
                {a.unchecked ? "not checked" : own ? "up" : a.health === "degraded" ? "running, with problems" : "running"}
                {a.version && ` · version ${a.version}`}
              </>
            )}
          </span>
        </span>
        <span className="ma-links">
          {link && (
            <a className="button small" href={link} target="_blank" rel="noopener noreferrer">
              Open {name} <Icon name="external" size={12} />
            </a>
          )}
          {a.device_id && (
            <a className="button small" href={href({ page: "device", id: a.device_id })}>
              The machine it runs on
            </a>
          )}
          {onClose && (
            <button type="button" className="icon-btn ghost" onClick={onClose} aria-label="Close the details">
              <Icon name="close" size={16} />
            </button>
          )}
        </span>
      </header>
      {a.status === "down" && (
        <p className="ma-down">
          {sentence(a.error || "it doesn't answer.")}
          {a.requests > 0 && ` ${plural(a.requests, "request")} can't move until it's back.`}
        </p>
      )}
      <div className="ma-cols">
        {!own && <div className="ma-col">
          {a.stats.length > 0 && (
            <div className="mp-figs">
              {a.stats.map((s) => (
                <div key={s.label} className={`mp-fig ${s.bad ? "bad" : ""}`}>
                  <span className="v">{/^\d+$/.test(s.value) ? Number(s.value).toLocaleString() : s.value}</span>
                  <span className="l">{LABEL[s.label] ?? s.label}</span>
                </div>
              ))}
            </div>
          )}
          {scan && <p className={`small ${!a.scan?.running && a.scan?.result === "failed" ? "bad" : "muted"}`}>{scan}</p>}
          {a.nas && <DownloadsOnNAS nas={a.nas} />}
          {here > 0 && (
            <button type="button" className="linklike" onClick={onShow}>
              Show the {plural(here, "request")} here
            </button>
          )}
          {a.kind === "qbittorrent" && <ActionsCard subject={`app:${a.name}`} bare />}
        </div>}
        {(a.issues.length > 0 || a.health === "ok") && (
          <div className="ma-col">
            {problems.length > 0 && (
              <>
                <span className="mf-lbl">{own ? "Needs a look" : "What it reports"}</span>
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
            {a.issues.length === 0 && a.status === "up" && <p className="small muted">{own ? "Its address answers." : "It reports no problems."}</p>}
          </div>
        )}
        {out.length > 0 && (
          <div className="ma-col">
            <span className="mf-lbl">Connected to</span>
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
          ? `Downloads are inside ${nas.within.join(", ")} on the NAS, with no size of their own`
          : "Downloads not found on the NAS: choose where they are"}
      </a>
    );
  }
  return (
    <p className="small muted">
      Its downloads take <b>{bytes(nas.used)}</b> on the NAS ({nas.areas.join(", ")})
      {nas.snapshots > 0 && `, ${bytes(nas.snapshots)} of it snapshots`}. <a href={lib}>Library &amp; storage</a>
    </p>
  );
}
