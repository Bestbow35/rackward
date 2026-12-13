// Media page (M6b, decision 0012): the media stack as a pipeline. Each app is
// a stage with its health and key figures; the links between stages come from
// the apps' own settings. Below, recent requests followed through every stage
// until they're playable. Refetches after every media round (SSE "media").
// A second view, #/media/library, counts, sizes and compares what the apps
// hold (decision 0046, MediaLibrary.tsx).
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ActionsCard } from "./ActionsCard";
import { api, HttpError, type MediaAppDTO, type MediaDTO, type MediaRequestDTO } from "./api";
import { PageBar, PageHeader } from "./Shell";
import { MediaLibrary, size } from "./MediaLibrary";
import { MediaSetup } from "./MediaSetup";
import { href, navigate } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

const ROLES: { role: MediaAppDTO["role"]; label: string }[] = [
  { role: "requests", label: "Requests" },
  { role: "manage", label: "Sonarr / Radarr" },
  { role: "indexers", label: "Indexers" },
  { role: "proxy", label: "Challenge solvers" },
  { role: "download", label: "Download" },
  { role: "process", label: "Processing" },
  { role: "library", label: "Library" },
];

// The stages a request moves through on its way to Plex (shown as a tracker).
const TRACK = ["pending", "sending", "searching", "downloading", "importing", "processing", "adding", "available"];

const STAGE_TEXT: Record<string, string> = {
  pending: "waiting for approval",
  declined: "declined",
  sending: "sending to Sonarr/Radarr",
  unreleased: "not released yet",
  searching: "searching",
  downloading: "downloading",
  importing: "importing",
  processing: "processing",
  adding: "adding to Plex",
  available: "playable",
};

function dur(fromIso?: string, toIso?: string): string {
  if (!fromIso) return "";
  const s = ((toIso ? new Date(toIso).getTime() : Date.now()) - new Date(fromIso).getTime()) / 1000;
  if (s < 90) return `${Math.max(0, Math.round(s))} s`;
  if (s < 5400) return `${Math.round(s / 60)} min`;
  if (s < 172800) return `${Math.round(s / 3600)} h`;
  return `${Math.round(s / 86400)} d`;
}

type Filter = "active" | "stuck" | "all";

export function MediaPage({ open, add, url, demo, onLoggedOut }: {
  open?: string;
  /** Open setup with this app's form, at url (from a Home card; decision 0079). */
  add?: string;
  url?: string;
  demo: boolean;
  onLoggedOut: () => void;
}) {
  const [m, setM] = useState<MediaDTO | null>(null);
  const [err, setErr] = useState("");
  const [filter, setFilter] = useState<Filter>("active");
  const [setup, setSetup] = useState(!!add);
  useEffect(() => {
    if (add) setSetup(true);
  }, [add]);
  const library = open === "library";
  const [tick, setTick] = useState(0); // the library view reads again
  const load = useCallback(() => {
    api
      .media()
      .then((x) => (setM(x), setErr("")))
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(e instanceof Error ? e.message : String(e));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const again = useCallback(() => (load(), setTick((n) => n + 1)), [load]);
  // A cycle brings new NAS sizes.
  const stream = useStream({ onEvents: load, onCycle: () => setTick((n) => n + 1), onMedia: again, onError: () => undefined });

  const apps = m?.apps ?? [];
  const down = apps.filter((a) => a.status === "down");
  const reqs = useMemo(() => {
    const all = m?.requests ?? [];
    if (filter === "stuck") return all.filter((r) => r.stuck || r.blocked);
    if (filter === "active") return all.filter((r) => r.stage !== "available" && r.stage !== "declined");
    return all;
  }, [m, filter]);
  // A link to a request shows it, whatever the filter.
  useEffect(() => {
    if (open && m && !reqs.some((r) => r.key === open) && m.requests.some((r) => r.key === open)) setFilter("all");
  }, [open, m, reqs]);
  const stuck = (m?.requests ?? []).filter((r) => r.stuck).length;
  const blocked = (m?.requests ?? []).filter((r) => r.blocked).length;

  return (
    <div className="page">
      <PageBar stream={stream} current="media" />
      <main className="page-body">
        <PageHeader
          title="Media"
          sub={
            m && apps.length > 0 ? (
              <>
                {apps.length} stages
                {down.length > 0 ? (
                  <>
                    {" · "}
                    <span className="bad">{down.map((a) => a.name).join(", ")} down</span>
                  </>
                ) : (
                  " · all answering"
                )}
                {blocked > 0 && <span className="bad"> · {blocked} requests blocked</span>}
                {stuck > 0 && ` · ${stuck} stuck`}
                {m.at && ` · read ${timeAgo(m.at)}`}
              </>
            ) : (
              "Follow a request from your request app to the screen."
            )
          }
        >
          <button onClick={() => setSetup((x) => !x)} aria-expanded={setup}>
            {setup ? "Close setup" : "Set up apps"}
          </button>
        </PageHeader>
        {(setup || (m !== null && apps.length === 0)) && <MediaSetup demo={demo} prefill={add ? { kind: add, url: url ?? "" } : undefined} onChanged={again} />}
        {err && <p className="error">{err}</p>}
        {apps.length > 0 && (
          <span className="seg ml-views" role="group" aria-label="Which view">
            <button aria-pressed={!library} onClick={() => navigate({ page: "media" }, true)}>
              Pipeline
            </button>
            <button aria-pressed={library} onClick={() => navigate({ page: "media", id: "library" }, true)}>
              Library &amp; storage
            </button>
          </span>
        )}
        {library && apps.length > 0 && <MediaLibrary tick={tick} onChanged={load} onLoggedOut={onLoggedOut} />}
        {!library && apps.length > 0 && m && <Pipeline m={m} />}
        {!library && m && m.requests.length > 0 && (
          <section className="card">
            <div className="svc-tools">
              <h3 style={{ margin: 0 }}>Requests</h3>
              <span className="seg" role="group" aria-label="Which requests">
                {(["active", "stuck", "all"] as Filter[]).map((f) => (
                  <button key={f} aria-pressed={f === filter} onClick={() => setFilter(f)}>
                    {f === "active" ? "in progress" : f === "stuck" ? "stuck or blocked" : "all"}
                  </button>
                ))}
              </span>
              <span className="muted small">newest first · the {m.requests.length} most recent requests</span>
            </div>
            {reqs.length === 0 ? (
              <p className="muted">Nothing here.</p>
            ) : (
              <table className="tbl">
                <thead>
                  <tr>
                    <th>Request</th>
                    <th>Where it is</th>
                    <th>Progress</th>
                    <th>For</th>
                  </tr>
                </thead>
                <tbody>
                  {reqs.map((r) => (
                    <RequestRow
                      key={r.key}
                      r={r}
                      open={open === r.key}
                      onToggle={() => navigate(open === r.key ? { page: "media" } : { page: "media", id: r.key }, true)}
                    />
                  ))}
                </tbody>
              </table>
            )}
          </section>
        )}
      </main>
    </div>
  );
}

// Each app's colors and a short mark for its tile.
const BRAND: Record<string, { color: string; mark: string }> = {
  seerr: { color: "#8b5cf6", mark: "Se" },
  sonarr: { color: "#35c5f4", mark: "So" },
  radarr: { color: "#ffc230", mark: "Ra" },
  prowlarr: { color: "#f06a2c", mark: "Pr" },
  flaresolverr: { color: "#a78bfa", mark: "FS" },
  qbittorrent: { color: "#3b82f6", mark: "qB" },
  fileflows: { color: "#22c55e", mark: "FF" },
  plex: { color: "#e5a00d", mark: "Px" },
};
const brand = (kind: string) => BRAND[kind] ?? { color: "#64748b", mark: kind.slice(0, 2) };

// A line icon per stage (24×24, stroke = currentColor).
const STAGE_ICON: Record<MediaAppDTO["role"], ReactNode> = {
  requests: <path d="M4 5h16v11H8l-4 4zM8 9h8M8 12h5" />,
  manage: <path d="M4 6h16M4 12h16M4 18h10M18 16l2 2-2 2" />,
  indexers: (
    <>
      <circle cx="11" cy="11" r="6" />
      <path d="M20 20l-4.5-4.5" />
    </>
  ),
  proxy: <path d="M12 3l8 3v6c0 4.5-3.4 8-8 9-4.6-1-8-4.5-8-9V6zM9 12l2 2 4-4" />,
  download: <path d="M12 4v11M7 10l5 5 5-5M5 20h14" />,
  process: (
    <>
      <circle cx="12" cy="12" r="3" />
      <path d="M12 3v3M12 18v3M3 12h3M18 12h3M5.6 5.6l2.1 2.1M16.3 16.3l2.1 2.1M5.6 18.4l2.1-2.1M16.3 7.7l2.1-2.1" />
    </>
  ),
  library: <path d="M4 6l8-3 8 3v12l-8 3-8-3zM10 9.5v5l4-2.5z" />,
};

function StageIcon({ role }: { role: MediaAppDTO["role"] }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {STAGE_ICON[role]}
    </svg>
  );
}

/** A number that counts up to its value when it appears or changes. */
function CountUp({ value }: { value: string }) {
  const m = /^(\d+)$/.exec(value.trim());
  const target = m ? Number(m[1]) : NaN;
  const [shown, setShown] = useState(Number.isNaN(target) ? 0 : 0);
  const from = useRef(0);
  useEffect(() => {
    if (Number.isNaN(target)) return;
    if (window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) {
      setShown(target);
      return;
    }
    const start = performance.now();
    const a = from.current;
    let raf = 0;
    const step = (t: number) => {
      const k = Math.min(1, (t - start) / 700);
      const eased = 1 - Math.pow(1 - k, 3);
      setShown(Math.round(a + (target - a) * eased));
      if (k < 1) raf = requestAnimationFrame(step);
      else from.current = target;
    };
    raf = requestAnimationFrame(step);
    return () => cancelAnimationFrame(raf);
  }, [target]);
  return <>{Number.isNaN(target) ? value : shown}</>;
}

/** Headline figures over the pipeline. */
function Summary({ m }: { m: MediaDTO }) {
  const inFlight = m.requests.filter((r) => r.stage !== "available" && r.stage !== "declined").length;
  const stuck = m.requests.filter((r) => r.stuck || r.blocked).length;
  const up = m.apps.filter((a) => a.status === "up").length;
  const playing = m.apps
    .filter((a) => a.role === "library")
    .reduce((n, a) => n + Number(a.stats.find((s) => s.label === "playing")?.value ?? 0), 0);
  const tiles: { label: string; value: number; tone: string; sub: string }[] = [
    { label: "in flight", value: inFlight, tone: "accent", sub: "requests on their way" },
    { label: "stuck", value: stuck, tone: stuck ? "bad" : "ok", sub: stuck ? "need a look" : "nothing stuck" },
    { label: "apps answering", value: up, tone: up === m.apps.length ? "ok" : "bad", sub: `of ${m.apps.length}` },
    { label: "playing now", value: playing, tone: playing ? "play" : "quiet", sub: playing ? "on Plex" : "nothing playing" },
  ];
  return (
    <div className="mp-summary">
      {tiles.map((t, i) => (
        <div key={t.label} className={`mp-kpi t-${t.tone}`} style={{ animationDelay: `${i * 60}ms` }}>
          <span className="mp-kpi-value">
            <CountUp value={String(t.value)} />
          </span>
          <span className="mp-kpi-label">{t.label}</span>
          <span className="mp-kpi-sub">{t.sub}</span>
        </div>
      ))}
    </div>
  );
}

function Pipeline({ m }: { m: MediaDTO }) {
  const byRole = ROLES.map((r) => ({ ...r, apps: m.apps.filter((a) => a.role === r.role) })).filter((c) => c.apps.length > 0);
  const downNames = new Set(m.apps.filter((a) => a.status === "down").map((a) => a.name));
  const inFlight = m.requests.filter((r) => r.stage !== "available" && r.stage !== "declined").length;
  return (
    <section className="card mp-board">
      <Summary m={m} />
      <div className="mp-flow" style={{ ["--cols" as string]: byRole.length }}>
        {byRole.map((col, i) => {
          const health = col.apps.some((a) => a.health === "down") ? "down" : col.apps.some((a) => a.health === "degraded") ? "degraded" : "ok";
          const here = col.apps.reduce((n, a) => n + a.requests, 0);
          const next = byRole[i + 1];
          const blocked = health === "down" || (next?.apps.every((a) => a.status === "down") ?? false);
          return (
            <div className="mp-col" key={col.role} style={{ ["--i" as string]: i }}>
              <div className={`mp-node h-${health}`}>
                <span className="mp-node-dot">
                  <StageIcon role={col.role} />
                  <b>{i + 1}</b>
                </span>
                {next && (
                  <span className={`mp-pipe ${blocked ? "blocked" : inFlight > 0 ? "flowing" : ""}`} aria-hidden="true">
                    {!blocked && inFlight > 0 && Array.from({ length: Math.min(3, 1 + Math.floor(inFlight / 20)) }, (_, k) => <i key={k} style={{ animationDelay: `${k * 0.6 + i * 0.25}s` }} />)}
                  </span>
                )}
              </div>
              <div className="mp-col-head">
                <span>{col.label}</span>
                {here > 0 && <span className="mp-here">{here}</span>}
              </div>
              {col.apps.map((a, k) => (
                <Stage key={a.name} a={a} out={m.edges.filter((e) => e.from === a.name)} downNames={downNames} delay={(i * 2 + k) * 55} />
              ))}
            </div>
          );
        })}
      </div>
    </section>
  );
}

function Stage({ a, out, downNames, delay }: { a: MediaAppDTO; out: MediaDTO["edges"]; downNames: Set<string>; delay: number }) {
  const [more, setMore] = useState(false);
  const problems = a.issues.filter((x) => x.level !== "info");
  const notes = a.issues.filter((x) => x.level === "info");
  const errors = problems.filter((x) => x.level === "error").length;
  const b = brand(a.kind);
  const speed = (label: string) => (label === "down" ? "↓ down" : label === "up" ? "↑ up" : label);
  return (
    <div className={`mp-stage mp-${a.health}`} style={{ ["--brand" as string]: b.color, animationDelay: `${delay}ms` }}>
      <div className="mp-stage-head">
        <span className="mp-logo" aria-hidden="true">
          {b.mark}
        </span>
        <span className="mp-title">
          <strong>
            <span className={`mp-live p-${a.health}`} title={a.health === "ok" ? "up, no problems" : a.health === "degraded" ? "up, with issues" : "down"}>
              <i />
            </span>
            <span className="mp-name" title={a.name}>
              {a.name}
            </span>
          </strong>
          <span className="mp-ver">
            {a.status === "down" ? <span className="bad">down {a.since && `for ${dur(a.since)}`}</span> : a.version ? `v${a.version}` : "answering"}
            {a.device_id && (
              <>
                {" · "}
                <a className="linklike" href={href({ page: "device", id: a.device_id })}>
                  its guest
                </a>
              </>
            )}
          </span>
        </span>
      </div>
      {a.status === "down" && a.error && <div className="small bad mp-err">{a.error}</div>}
      {a.status === "down" && a.requests > 0 && (
        <div className="mp-blocked">
          pipeline blocked here: {a.requests} request{a.requests === 1 ? "" : "s"} waiting
        </div>
      )}
      {a.stats.length > 0 && (
        <div className="mp-figs">
          {a.stats.map((s) => (
            <div key={s.label} className={`mp-fig ${s.bad ? "bad" : ""} ${a.kind === "qbittorrent" && (s.label === "down" || s.label === "up") ? "speed" : ""}`}>
              <span className="v">
                <CountUp value={s.value} />
              </span>
              <span className="l">{speed(s.label)}</span>
            </div>
          ))}
        </div>
      )}
      {a.nas && <DownloadsOnNAS nas={a.nas} />}
      {a.status === "up" && a.requests > 0 && (
        <div className={`mp-reqs ${a.stuck > 0 ? "has-stuck" : ""}`}>
          <span className="mp-reqs-bar" aria-hidden="true">
            <i />
          </span>
          <span>
            <strong>{a.requests}</strong> request{a.requests === 1 ? "" : "s"} here
            {a.stuck > 0 && <span className="bad"> · {a.stuck} stuck</span>}
          </span>
        </div>
      )}
      {notes.length > 0 && <p className="mp-note">{notes[0]!.message}</p>}
      {problems.length > 0 && (
        <div className="mp-issue-wrap">
          <button className={`mp-issue-btn ${errors ? "err" : ""}`} onClick={() => setMore(!more)} aria-expanded={more}>
            <span aria-hidden="true">{errors ? "⚠" : "!"}</span>
            {problems.length} {problems.length === 1 ? "issue" : "issues"}
            <span className={`chev ${more ? "open" : ""}`} aria-hidden="true">
              ▾
            </span>
          </button>
          <div className={`mp-issues ${more ? "open" : ""}`}>
            <ul className="plain">
              {problems.map((x, i) => (
                <li key={i} className={x.level === "error" ? "bad" : ""}>
                  {x.message}
                </li>
              ))}
            </ul>
          </div>
        </div>
      )}
      {a.kind === "qbittorrent" && <ActionsCard subject={`app:${a.name}`} bare />}
      {out.length > 0 && (
        <div className="mp-edges">
          {out.map((e) => (
            <span key={e.to + e.role} title={e.detail} className={`mp-edge ${downNames.has(e.to) ? "bad" : ""}`}>
              <span aria-hidden="true">→</span> {e.to}
              <small>{e.role}</small>
            </span>
          ))}
        </div>
      )}
    </div>
  );
}

// A download client's card: what the downloads take on the NAS.
function DownloadsOnNAS({ nas }: { nas: NonNullable<MediaAppDTO["nas"]> }) {
  if (nas.areas.length === 0) {
    return (
      <a className="mp-note" href={href({ page: "media", id: "library" })}>
        {nas.within.length > 0
          ? `Downloads are inside ${nas.within.join(", ")} on the NAS, with no size of their own`
          : "Downloads not found on the NAS: choose where they are"}
      </a>
    );
  }
  return (
    <div className="mp-nas">
      <div className="ml-nas-head">
        <span>Downloads on the NAS</span>
        <span className="ml-size">{size(nas.used)}</span>
      </div>
      <span className="mono">{nas.areas.join(", ")}</span>
      {nas.snapshots > 0 && <span>{size(nas.snapshots)} of it is snapshots</span>}
    </div>
  );
}

function Tracker({ r }: { r: MediaRequestDTO }) {
  const at = TRACK.indexOf(r.stage);
  if (at < 0) return <span className="muted">{STAGE_TEXT[r.stage] ?? r.stage}</span>;
  return (
    <span className="mp-track" aria-label={`stage ${at + 1} of ${TRACK.length}: ${STAGE_TEXT[r.stage]}`}>
      {TRACK.map((s, i) => (
        <span
          key={s}
          title={STAGE_TEXT[s]}
          className={`mp-step ${i < at ? "done" : i === at ? (r.stuck || r.blocked ? "bad" : r.stage === "available" ? "done" : "now") : ""}`}
        />
      ))}
    </span>
  );
}

function RequestRow({ r, open, onToggle }: { r: MediaRequestDTO; open: boolean; onToggle: () => void }) {
  return (
    <>
      <tr className={`clickable ${open ? "row-sel" : ""} ${r.stuck || r.blocked ? "row-down" : ""}`} onClick={onToggle}>
        <td>
          {r.title}
          {r.year ? ` (${r.year})` : ""} <span className="badge">{r.type === "tv" ? "series" : "movie"}</span>
          {r.requested_at && <div className="muted small">requested {timeAgo(r.requested_at)}</div>}
        </td>
        <td>
          <strong>{STAGE_TEXT[r.stage] ?? r.stage}</strong>
          {r.stage_app && r.stage !== "available" && <span className="muted"> · {r.stage_app}</span>}
          {r.stage === "available" && r.stage_app && <span className="muted"> in {r.stage_app}</span>}
          {r.blocked && <div className="small bad">blocked: {r.blocked} is down</div>}
          {r.stuck && r.reason && <div className="small bad">stuck: {r.reason}</div>}
          {!r.stuck && !r.blocked && r.detail && <div className="small muted">{r.detail}</div>}
        </td>
        <td>
          <Tracker r={r} />
          {r.progress !== undefined && r.stage === "downloading" && (
            <div className="small muted">{Math.round(r.progress * 100)}%</div>
          )}
        </td>
        <td className="small">{r.stage === "available" ? (r.available_at ? `since ${timeAgo(r.available_at)}` : "") : dur(r.since)}</td>
      </tr>
      {open && (
        <tr className="row-detail">
          <td colSpan={4}>
            <h4>Stages seen</h4>
            <ol className="mp-steps small">
              {r.steps.map((s, i) => (
                <li key={i}>
                  <strong>{STAGE_TEXT[s.stage] ?? s.stage}</strong>
                  {s.app && <span className="muted"> · {s.app}</span>}
                  <span className="muted">
                    {" "}
                    · {new Date(s.at).toLocaleString()}
                    {r.steps[i + 1] ? ` · ${dur(s.at, r.steps[i + 1]?.at)}` : ""}
                  </span>
                </li>
              ))}
            </ol>
            <p className="muted small">
              Seerr request {r.id} ({r.app}). Stages are read every round from Seerr, {r.type === "tv" ? "Sonarr" : "Radarr"}, the
              download client, FileFlows and Plex, matched by the IDs and file paths they share.
            </p>
          </td>
        </tr>
      )}
    </>
  );
}
