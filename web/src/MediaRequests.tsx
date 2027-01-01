// The Media page's requests (decision 0087): grouped by what each waits for, what needs a hand first, with where to
// deal with it. A row opens on what happened to it, what comes next, and links to it in its apps.
import { tc, tr } from "./i18n";
import { useEffect, useState } from "react";
import type { MediaAppDTO, MediaRequestDTO } from "./api";
import { Icon } from "./Icons";
import { at, cardName, isStuck, laneOf, traceSteps, why, type NodeId } from "./mediaFlow";
import { cut, groupRequests, pick, shown, type Group, type Show } from "./mediaList";
import type { Lane } from "./mediaLayout";
import { ago, appName, day, nameIn, sentence, takesRequests } from "./mediaNames";

export type AppLinks = Record<string, (path?: string) => string>;

const SHOWS: { id: Show; label: string }[] = [
  { id: "open", label: tr("In flight") },
  { id: "stuck", label: tr("Stuck") },
  { id: "done", label: tr("Ready") },
  { id: "all", label: tc("media requests", "All") },
];

const EMPTY: Record<Show, string> = {
  open: tr("Nothing is on its way. New requests show up here by themselves."),
  stuck: tr("Nothing is stuck."),
  done: tr("None of the latest requests is ready yet."),
  all: tr("No requests yet."),
};

function Ext({ to, children }: { to: string; children: React.ReactNode }) {
  return (
    <a className="button small" href={to} target="_blank" rel="noopener noreferrer">
      {children} <Icon name="external" size={12} />
    </a>
  );
}

export function MediaRequests({ reqs, apps, on, links, show, node, open, onShow, onNode, onOpen, onDiagram }: {
  reqs: MediaRequestDTO[];
  apps: MediaAppDTO[];
  /** The cards of the diagram. */
  on: ReadonlySet<NodeId>;
  links: AppLinks;
  show: Show;
  /** Only what is at this card of the diagram. */
  node?: NodeId;
  open?: string;
  onShow: (s: Show) => void;
  onNode: (n: NodeId | undefined) => void;
  onOpen: (key: string | undefined) => void;
  /** Scroll to the diagram, where the open request's route is lit. */
  onDiagram: () => void;
}) {
  const [query, setQuery] = useState("");
  const found = pick(reqs, show, node, query, on);
  const groups = groupRequests(found, apps);
  const askers = apps.filter(takesRequests).map((a) => appName(a.name, a.kind)).join(tr(" and "));
  const finders = (["sonarr", "radarr", "lidarr", "chaptarr"] as const).filter((id) => on.has(id));
  const arrs = [...new Set(finders.map((id) => cardName(id, apps)))].join(", ").replace(/, ([^,]+)$/, tr(" and ") + "$1");
  return (
    <section className="card mr" id="media-requests" aria-label={tr("Requests")}>
      <div className="mr-bar">
        <h3>{tr("Requests")}</h3>
        <span className="seg" role="group" aria-label={tr("Which requests")}>
          {SHOWS.map((s) => (
            <button key={s.id} type="button" aria-pressed={!node && s.id === show} onClick={() => (onNode(undefined), onShow(s.id))}>
              {s.label} <span className="mr-n">{reqs.filter(shown[s.id]).length}</span>
            </button>
          ))}
        </span>
        {node && (
          <button type="button" className="small mr-at" onClick={() => onNode(undefined)} title={tr("Show the rest again")}>
            {tr("At {cardName}", { cardName: cardName(node, apps) })} <Icon name="close" size={12} />
          </button>
        )}
        <label className="search-box mr-search">
          <Icon name="search" size={15} />
          <input type="search" value={query} placeholder={tr("Find a title")} aria-label={tr("Find a title")} onChange={(e) => setQuery(e.target.value)} />
        </label>
      </div>
      {groups.length === 0 && (
        <p className="muted mr-none">{query ? tr("Nothing here matches “{query}”.", { query }) : node ? tr("Nothing is at {cardName} now.", { cardName: cardName(node, apps) }) : EMPTY[show]}</p>
      )}
      {groups.map((g) => (
        <GroupList key={g.id} g={g} apps={apps} links={links} open={open} all={!!query} onOpen={onOpen} onDiagram={onDiagram} />
      ))}
      {reqs.length > 0 && (
        <p className="muted small mr-foot">
          {[askers && tr("the latest requests in {askers}", { askers }), arrs && tr("the downloads {arrs} found", { arrs })].filter(Boolean).map((s, i) => (i ? s : sentence(String(s)))).join(tr(", and "))}.
        </p>
      )}
    </section>
  );
}

function GroupList({ g, apps, links, open, all, onOpen, onDiagram }: {
  g: Group;
  apps: MediaAppDTO[];
  links: AppLinks;
  open?: string;
  all: boolean; // searching: hide nothing
  onOpen: (key: string | undefined) => void;
  onDiagram: () => void;
}) {
  const [more, setMore] = useState(false);
  const n = all || more ? g.items.length : cut(g.items.length);
  const rows = g.items.slice(0, n);
  // The open one is always there, wherever it is in the group.
  const chosen = g.items.find((r) => r.key === open);
  if (chosen && !rows.includes(chosen)) rows.push(chosen);
  return (
    <section className={`mr-group tone-${g.tone}`} aria-label={g.title}>
      <header>
        <h4>
          <i aria-hidden="true" />
          {g.title} <span className="mr-count">{g.items.length}</span>
        </h4>
        {g.links.length > 0 && (
          <span className="mr-links">
            {g.links.map((l) => links[l.app] && (
              <Ext key={l.app} to={links[l.app]!(l.path)}>
                {l.label}
              </Ext>
            ))}
          </span>
        )}
        {g.hint && <p className="muted small">{g.hint}</p>}
      </header>
      <ul className="plain">
        {rows.map((r) => (
          <Row key={r.key} r={r} apps={apps} links={links} open={open === r.key} onOpen={onOpen} onDiagram={onDiagram} />
        ))}
      </ul>
      {g.items.length > rows.length && (
        <button type="button" className="linklike small mr-more" onClick={() => setMore(true)}>
          {tr("Show all {items}", { items: g.items.length })}
        </button>
      )}
      {more && !all && (
        <button type="button" className="linklike small mr-more" onClick={() => setMore(false)}>
          {tr("Show fewer")}
        </button>
      )}
    </section>
  );
}

const LANE: Record<Lane, string> = { movies: tr("Movie"), tv: tc("media type", "TV"), music: tr("Music"), books: tr("Book") };

// Stages whose group already says all there is to say about a request.
const QUIET = ["pending", "declined", "sending", "unreleased", "available"];

function Row({ r, apps, links, open, onOpen, onDiagram }: {
  r: MediaRequestDTO;
  apps: MediaAppDTO[];
  links: AppLinks;
  open: boolean;
  onOpen: (key: string | undefined) => void;
  onDiagram: () => void;
}) {
  const lane = laneOf(r);
  const now = Date.now();
  // Tofa says why it couldn't pass a request on, and why one has to be added by hand (decision 0127).
  const said = r.stage === "sending" && (r.waits || r.held || r.stuck) && apps.some((a) => a.name === r.app && a.kind !== "seerr");
  const note = (QUIET.includes(r.stage) && !said) || r.blocked ? "" : why(r);
  const pct = r.stage === "downloading" && r.progress !== undefined ? Math.round(r.progress * 100) : undefined;
  const from = r.requested_at ? `${r.monitored ? tr("found by {nameIn}", { nameIn: nameIn(apps, r.app) }) : tr("requested")} ${day(r.requested_at, now)}` : "";
  return (
    <li className={open ? "open" : ""} id={`mr-${r.key}`}>
      <button type="button" className="mr-row" aria-expanded={open} onClick={() => onOpen(open ? undefined : r.key)}>
        <span className={`mr-kind ink-${lane}`} aria-hidden="true">
          {LANE[lane]}
        </span>
        <span className="mr-title">
          <b>
            {r.title}
            {r.year ? <span className="muted"> ({r.year})</span> : null}
          </b>
          <small>
            <span className={`mr-kind-s ink-${lane}`}>{LANE[lane]}</span>
            {from}
          </small>
        </span>
        <span className={`mr-note ${isStuck(r) ? "stuck" : ""}`}>
          {pct !== undefined && (
            <span className="mr-prog" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={tr("Downloaded")}>
              <span>
                <i style={{ width: `${pct}%` }} />
              </span>
              {pct}%
            </span>
          )}
          {note && <span className="mr-why">{note}</span>}
        </span>
        <span className="mr-time" title={r.stage === "available" ? tr("Ready since") : tr("At this stage for")}>
          {r.stage === "available" ? (r.available_at ? day(r.available_at, now) : "") : ago(r.since, now)}
        </span>
        <span className={`chev ${open ? "open" : ""}`} aria-hidden="true">
          ▾
        </span>
      </button>
      {open && <Detail r={r} apps={apps} links={links} onDiagram={onDiagram} />}
    </li>
  );
}

function Detail({ r, apps, links, onDiagram }: { r: MediaRequestDTO; apps: MediaAppDTO[]; links: AppLinks; onDiagram: () => void }) {
  const steps = traceSteps(r, apps);
  const here = apps.find((a) => a.name === r.stage_app && a.name !== r.manager && a.kind !== "seerr");
  const asker = r.monitored || r.manager === r.app ? undefined : apps.find((a) => a.name === r.app && a !== here);
  return (
    <div className="mr-detail">
      <ol className="mf-steps">
        {steps.map((s, i) => (
          <li key={i} className={`s-${s.state}`}>
            <span className="mf-step-t">{s.t === "now" ? tr("now") : s.t === "next" ? tr("next") : s.t}</span>
            <span className="mf-step-dot" aria-hidden="true" />
            <span className="mf-step-body">
              <b>{s.app}</b> · {s.text}
            </span>
          </li>
        ))}
      </ol>
      <div className="mr-side">
        <div className="mr-links">
          {r.manager && links[r.manager] && <Ext to={links[r.manager]!(r.manager_path)}>{tr("Open in {nameIn}", { nameIn: nameIn(apps, r.manager) })}</Ext>}
          {here && links[here.name] && <Ext to={links[here.name]!()}>{nameIn(apps, here.name)}</Ext>}
          {asker && links[asker.name] && (at(r) === "seerr" || !r.manager_path) && (
            <Ext to={links[asker.name]!(asker.kind === "seerr" ? "/requests" : "")}>{tr("{nameIn} requests", { nameIn: nameIn(apps, asker.name) })}</Ext>
          )}
          <button type="button" className="small" onClick={onDiagram}>
            {tr("See its route")}
          </button>
        </div>
        {r.download_path && <Path label={tc("download path", "Download")} path={r.download_path} />}
        {r.path && <Path label={tr("In the library")} path={r.path} />}
      </div>
    </div>
  );
}

function Path({ label, path }: { label: string; path: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = window.setTimeout(() => setCopied(false), 1500);
    return () => window.clearTimeout(t);
  }, [copied]);
  return (
    <div className="mr-path">
      <span className="mf-lbl">{label}</span>
      <code>{path}</code>
      {navigator.clipboard && (
        <button type="button" className="linklike small" onClick={() => void navigator.clipboard.writeText(path).then(() => setCopied(true), () => undefined)}>
          {copied ? tr("copied") : tr("copy")}
        </button>
      )}
    </div>
  );
}
