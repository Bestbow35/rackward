// Cluster (decisions 0139, 0143): the apps of a Kubernetes cluster and what uses what, as the last scan read them, drawn like the
// Media page: figures on top, cards with their app's icon, one cable for everything that uses the same thing. Point at a card
// to see its own cables, click it for its details. Too narrow for the drawing: the same cards as lists.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { api, HttpError, type ClusterDTO, type ClusterNode } from "./api";
import { clusterView, edgeText, inkOf, type ClusterView, type Placed } from "./clusterGraph";
import { Icon } from "./Icons";
import { iconVars } from "./mediaIcons";
import { LIGHT } from "./MediaNode";
import { href, navigate, useViewState } from "./route";
import { PageBar, PageHeader } from "./Shell";
import { timeAgo } from "./time";
import { uiScale } from "./uiSize";
import { useStream } from "./useStream";
import { useCanEdit } from "./role";

// What stands on a card whose app has no icon.
const MARKS: Record<string, string> = {
  domain: "globe", db: "sources", cache: "sources", storage: "box", mail: "note", secrets: "lock", observability: "health", ci: "code", agent: "user", app: "box", infra: "settings",
};
const ROLES: Record<string, string> = {
  domain: "Name", app: "App", agent: "Agent", db: "Database", cache: "Cache", storage: "Storage", mail: "Mail", secrets: "Secrets", observability: "Monitoring", ci: "CI", infra: "Part of Kubernetes",
};
const SCALE_MIN = 0.72; // smaller can't be read

const dot = (n: ClusterNode) => (n.status === "down" ? "down" : n.status === "warning" ? "warn" : n.status === "off" || !n.status ? "gone" : "up");
const tone = (n: ClusterNode) => (n.status === "down" ? "bad" : n.status === "warning" ? "warn" : "quiet");
function stat(n: ClusterNode): string {
  if (n.kind === "domain") {
    if (n.status === "down") return "doesn't answer";
    return n.status === "up" ? (n.latency_ms !== undefined ? `answers in ${Math.max(1, Math.round(n.latency_ms))} ms` : "answers") : "not checked";
  }
  if (n.status === "off") return "scaled to 0";
  return n.want > 0 ? `${n.ready} of ${n.want} ready` : n.ready > 0 ? `${n.ready} running` : "asleep until asked";
}
/** What is wrong, short enough for a badge: "main: CrashLoopBackOff" is CrashLoopBackOff. */
function badge(n: ClusterNode): string {
  if (n.kind === "domain") return n.reasons.length ? "certificate" : "";
  const last = n.status === "down" || n.status === "warning" ? n.reasons.at(-1) : undefined;
  const short = last?.split(": ").at(-1) ?? "";
  return short.length <= 24 && !/ of \d+ ready$/.test(short) ? short : "";
}

/** The width an element has, null before it is known. */
function useRoom(): [(el: HTMLDivElement | null) => void, number | null] {
  const [el, ref] = useState<HTMLDivElement | null>(null);
  const [room, setRoom] = useState<number | null>(null);
  useLayoutEffect(() => {
    if (!el) return;
    const fit = () => setRoom(el.clientWidth);
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, [el]);
  return [ref, room];
}

function Mark({ n }: { n: ClusterNode }) {
  return (
    <span className={`mf-mark ${n.icon ? "has-icon" : ""}`} aria-hidden="true">
      {n.icon ? <span className="tile-icon tile-icon-themed" style={iconVars({ icon: n.icon, dark: n.icon_dark })} /> : <Icon name={MARKS[n.role] ?? "box"} size={20} />}
    </span>
  );
}

function Card({ n, placed, open, fade, onPick, onOver }: { n: ClusterNode; placed?: Placed; open: boolean; fade?: boolean; onPick: (id: string) => void; onOver?: (id: string) => void }) {
  const b = badge(n);
  return (
    <button
      type="button"
      className={`mf-node cb-node kc-node ink-${inkOf(n)} ${n.kind === "domain" ? "kc-domain" : ""} ${n.status === "down" ? "down" : ""} ${open ? "open" : ""} ${fade ? "fade" : ""}`}
      style={placed && { left: placed.x, top: placed.y, width: placed.w, height: placed.h }}
      onClick={() => onPick(n.id)}
      onMouseEnter={onOver && (() => onOver(n.id))}
      onFocus={onOver && (() => onOver(n.id))}
      aria-expanded={open}
      title={[n.name, ...n.reasons].join("\n")}
    >
      <Mark n={n} />
      <span className="mf-node-text">
        <b>{n.name}</b>
        <span className="mf-role">
          {n.namespace && `${n.namespace} · `}
          <span className={`kc-stat tone-${tone(n)}`}>{stat(n)}</span>
        </span>
      </span>
      <span className={`dot dot-${dot(n)}`} />
      {b && <span className={`mf-badge tone-${n.status === "down" ? "bad" : "warn"}`}>{b}</span>}
    </button>
  );
}

function Board({ v, scale, picked, onPick }: { v: ClusterView; scale: number; picked: string; onPick: (id: string) => void }) {
  const [over, setOver] = useState("");
  const here = useMemo(() => new Set(v.placed.map((p) => p.node.id)), [v]);
  const lit = here.has(over) ? over : here.has(picked) ? picked : "";
  const touches = (e: { from: string; to: string }) => e.from === lit || e.to === lit;
  const near = new Set([lit, ...v.edges.filter(touches).flatMap((e) => [e.from, e.to])]);
  const mine = lit ? v.cables.flatMap((c) => c.parts.filter((p) => touches(p.edge)).map((p) => ({ ...p, c }))) : [];
  const fade = lit ? "fade" : "";
  return (
    <div className="mf-fit" style={{ width: v.w * scale, height: v.h * scale }}>
      <div className="mf-canvas" style={{ width: v.w, height: v.h, transform: `scale(${scale})` }} onMouseLeave={() => setOver("")}>
        {v.cols.map((c) => (
          <span key={c.title} className="mf-lbl kc-col" style={{ left: c.x }}>
            {c.title}
          </span>
        ))}
        <svg className="mf-edges" width={v.w} height={v.h} aria-hidden="true">
          {v.cables.map((c, i) => <path key={i} d={c.d} className={`cb-sheath ink-${c.ink} ${c.cut ? "cut" : ""} ${fade}`} />)}
          {v.cables.map((c, i) => <path key={i} d={c.d} className={`cb-wire ink-${c.ink} ${c.cut ? "cut" : ""} ${fade}`} />)}
          {mine.map((p) => (
            <g key={`${p.edge.from}|${p.edge.to}`} className={`ink-${p.c.ink}`}>
              <path d={p.d} className={`cb-sheath way ${p.c.cut ? "cut" : ""}`} />
              <path d={p.d} className={`cb-wire way ${p.c.cut ? "cut" : ""}`} />
              {!p.c.cut && LIGHT.map(([t, n]) => <path key={t} d={p.d} className={`cb-run ${t}`} style={{ strokeDasharray: `${n} ${560 - n}`, ["--o" as string]: `${n}px` }} />)}
            </g>
          ))}
        </svg>
        {v.placed.map((p) => (
          <Card key={p.node.id} n={p.node} placed={p} open={picked === p.node.id} fade={!!lit && !near.has(p.node.id)} onPick={onPick} onOver={setOver} />
        ))}
        {v.cables.flatMap((c) => c.parts).filter((p) => p.edge.errors && (!lit || touches(p.edge))).map((p) => (
          <span key={`${p.edge.from}|${p.edge.to}`} className="kc-err tone-bad" style={{ left: p.x + 7, top: p.y }} title={edgeText(p.edge)}>
            {p.edge.errors!.toLocaleString()} failed
          </span>
        ))}
      </div>
    </div>
  );
}

interface Fig {
  label: string;
  value: number;
  sub: string;
  tone: string;
  title: string;
  pressed?: boolean;
  go: () => void;
}

export function ClusterGraphPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const edits = useCanEdit();
  const [list, setList] = useState<ClusterDTO[] | null>(null);
  const [err, setErr] = useState("");
  const [source, setSource] = useViewState("cluster", "");
  const [picked, pick, unpick] = useViewState("app", "");
  const [ns, setNs] = useState("");
  const [q, setQ] = useState("");
  const [system, setSystem] = useState(false);
  const [alone, setAlone] = useState(false);
  const [only, setOnly] = useState<"down" | "warning" | undefined>();
  const [ref, room] = useRoom();
  const load = useCallback(() => {
    api
      .clusterGraph()
      .then((r) => (setList(r.clusters), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : "Could not load the cluster.");
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: () => undefined, onCycle: load, onError: () => undefined });

  const c = list?.find((x) => x.source === source) ?? list?.[0];
  const ui = uiScale();
  const space = c?.namespaces.includes(ns) ? ns : "";
  const view = useMemo(() => (c ? clusterView(c, { ns: space, q, system, alone, only }, (room ?? 0) / ui) : null), [c, space, q, system, alone, only, room, ui]);
  const scale = view && room ? Math.min(ui, room / view.w) : null;
  const steps = scale !== null && scale < SCALE_MIN * Math.min(1, ui);
  const node = c?.nodes.find((n) => n.id === picked);
  const toggle = (id: string) => (picked === id ? unpick() : pick(id));
  // Below the cards on a narrow screen: go to them.
  const details = useRef<HTMLDivElement>(null);
  const shown = node?.id;
  useEffect(() => {
    const top = details.current?.getBoundingClientRect().top ?? 0;
    if (shown && top > window.innerHeight - 120) details.current?.scrollIntoView({ block: "start" });
  }, [shown]);

  const mine = c?.nodes.filter((n) => n.kind !== "domain" && !n.system) ?? [];
  const names = c?.nodes.filter((n) => n.kind === "domain") ?? [];
  const down = mine.filter((n) => n.status === "down");
  const part = mine.filter((n) => n.status === "warning");
  const machines = [...new Set(c?.nodes.flatMap((n) => n.hosts.map((h) => h.name)) ?? [])].sort();
  const silent = names.filter((n) => n.status === "down").length;
  const checked = names.filter((n) => n.status).length;
  const say = (l: ClusterNode[], none: string) => (l.length === 0 ? none : l.length <= 2 ? l.map((n) => n.name).join(", ") : `${l[0]!.name} and ${l.length - 1} more`);
  const figs: Fig[] = !c ? [] : [
    { label: "Apps", value: mine.length, sub: `in ${new Set(mine.map((n) => n.namespace)).size} namespaces`, tone: "info", title: "Show all of them", pressed: !only, go: () => setOnly(undefined) },
    { label: "Down", value: down.length, sub: say(down, "everything runs"), tone: down.length ? "bad" : "ok", title: "Show these and what they are linked to", pressed: only === "down", go: () => setOnly(only === "down" ? undefined : "down") },
    { label: "Not all ready", value: part.length, sub: say(part, "every copy is up"), tone: part.length ? "warn" : "ok", title: "Show these and what they are linked to", pressed: only === "warning", go: () => setOnly(only === "warning" ? undefined : "warning") },
    { label: "Names", value: names.length, sub: silent ? `${silent} not answering` : checked ? `${checked} answer` : "lead to an app", tone: silent ? "bad" : "info", title: "Open Domains", go: () => navigate({ page: "domains" }) },
    { label: "Machines", value: machines.length, sub: machines.length <= 3 ? machines.join(", ") : `${machines[0]} and ${machines.length - 1} more`, tone: "info", title: "Open the cluster's page", go: () => c.device_id && navigate({ page: "device", id: c.device_id }) },
  ];
  const card = (n: ClusterNode) => <Card key={n.id} n={n} open={picked === n.id} onPick={toggle} />;

  return (
    <div className="page">
      <PageBar stream={stream} current="cluster" />
      <main className="page-body">
        <PageHeader
          title="Cluster"
          sub={
            c && (
              <>
                {c.source} · {down.length > 0 ? <span className="bad">{down.length} down</span> : "none down"} · read {timeAgo(c.read_at)}
              </>
            )
          }
        >
          {list && list.length > 1 && (
            <span className="seg" role="group" aria-label="Cluster">
              {list.map((x) => (
                <button key={x.source} aria-pressed={x === c} onClick={() => (setSource(x.source), setNs(""))}>
                  {x.source}
                </button>
              ))}
            </span>
          )}
        </PageHeader>
        {err && <p className="error">{err}</p>}
        {!list && !err && <p className="muted">Loading…</p>}
        {list && !c && (
          <section className="card empty">
            <Icon name="services" size={36} className="icon" />
            <h3>No Kubernetes cluster yet</h3>
            {edits && (
              <>
                <p>Add your Kubernetes or K3s cluster as a source, and this page shows its apps and what each of them uses.</p>
                <a className="button primary" href={href({ page: "sources" })}>
                  Open Sources
                </a>
              </>
            )}
          </section>
        )}
        {c && view && (
          <>
            <div className="mf-tiles">
              {figs.map((f) => (
                <button key={f.label} type="button" className={`mf-tile tone-${f.tone}`} aria-pressed={f.pressed} title={f.title} onClick={f.go}>
                  <span className="mf-lbl">{f.label}</span>
                  <span className="mf-tile-row">
                    <span className="mf-tile-value">{f.value.toLocaleString()}</span>
                    <span className="mf-tile-sub">{f.sub}</span>
                  </span>
                </button>
              ))}
            </div>
            <div className={node ? "dev-cols" : ""}>
              <section className="mf-board card" aria-label="What uses what">
                <div className="mf-board-bar kc-bar">
                  <span className="muted small">
                    {steps ? "Tap a card to see what it uses." : "Each cable leads to something the apps use. Point at a card to see its own, click it for its details."}
                  </span>
                  <span className="kc-tools">
                    <label className="small">
                      <input type="checkbox" checked={system} onChange={(e) => setSystem(e.target.checked)} /> Kubernetes' own parts
                    </label>
                    {(view.alone > 0 || alone) && (
                      <label className="small">
                        <input type="checkbox" checked={alone} onChange={(e) => setAlone(e.target.checked)} /> Without a link{view.alone > 0 ? ` (${view.alone})` : ""}
                      </label>
                    )}
                    <select aria-label="Namespace" value={space} onChange={(e) => setNs(e.target.value)}>
                      <option value="">All namespaces</option>
                      {c.namespaces.map((x) => (
                        <option key={x}>{x}</option>
                      ))}
                    </select>
                    <input type="search" aria-label="Find an app" placeholder="Find an app" value={q} onChange={(e) => setQ(e.target.value)} />
                  </span>
                </div>
                <div ref={ref}>
                  {view.placed.length + view.loose.length === 0 && (
                    <p className="muted">{q || space ? "Nothing matches." : only ? "None right now." : "No links between the apps are known yet."}</p>
                  )}
                  {!steps && scale !== null && view.placed.length > 0 && <Board v={view} scale={scale} picked={picked} onPick={toggle} />}
                  {steps && (
                    <ol className="mf-stages">
                      {view.cols.map((col) => (
                        <li key={col.title}>
                          <span className="mf-lbl">{col.title}</span>
                          <div className="mf-stage-cards">{view.placed.filter((p) => p.x === col.x).map((p) => card(p.node))}</div>
                        </li>
                      ))}
                    </ol>
                  )}
                  {view.loose.length > 0 && (
                    <div className="mf-stages kc-loose">
                      <div>
                        <span className="mf-lbl">Without a known link</span>
                        <div className="mf-stage-cards">{view.loose.map(card)}</div>
                      </div>
                    </div>
                  )}
                </div>
                <p className="muted small kc-note">
                  Known from Ingresses and HTTPRoutes, from addresses like <code>db.apps.svc</code> in an app's settings, and from Istio's count of requests. An app that names another one in a
                  different way has no cable.
                </p>
              </section>
              {node && (
                <div ref={details} className="kc-side">
                  <Details c={c} n={node} onPick={pick} onClose={unpick} />
                </div>
              )}
            </div>
          </>
        )}
      </main>
    </div>
  );
}

function Details({ c, n, onPick, onClose }: { c: ClusterDTO; n: ClusterNode; onPick: (id: string) => void; onClose: () => void }) {
  const lists = [
    { title: n.kind === "domain" ? "Leads to" : "Uses", list: c.edges.filter((e) => e.from === n.id).map((e) => ({ id: e.to, e })) },
    { title: "Opened by", list: c.edges.filter((e) => e.to === n.id && e.via === "ingress").map((e) => ({ id: e.from, e })) },
    { title: "Used by", list: c.edges.filter((e) => e.to === n.id && e.via !== "ingress").map((e) => ({ id: e.from, e })) },
  ];
  const byId = new Map(c.nodes.map((x) => [x.id, x]));
  return (
    <aside className={`card kc-details ink-${inkOf(n)}`} aria-label={n.name}>
      <header>
        <Mark n={n} />
        <span className="kc-title">
          <h3>{n.name}</h3>
          <span className="small muted">
            <span className={`dot dot-${dot(n)}`} /> {stat(n)}
          </span>
        </span>
        <button type="button" className="icon-btn ghost" onClick={onClose} aria-label="Close the details">
          <Icon name="close" size={16} />
        </button>
      </header>
      {n.reasons.length > 0 && <p className={n.status === "down" ? "bad small" : "warn-text small"}>{n.reasons.join(" · ")}</p>}
      {n.kind !== "domain" && (
        <dl className="facts">
          <div>
            <dt>What</dt>
            <dd>
              {ROLES[n.role] ?? n.role}, {n.kind} in {n.namespace}
            </dd>
          </div>
          {n.image && (
            <div>
              <dt>Image</dt>
              <dd className="mono small">{n.image}</dd>
            </div>
          )}
          {n.hosts.length > 0 && (
            <div>
              <dt>Runs on</dt>
              <dd>
                {n.hosts.map((h, i) => (
                  <span key={h.name}>
                    {i > 0 && ", "}
                    {h.device_id ? <a href={href({ page: "device", id: h.device_id })}>{h.name}</a> : h.name}
                  </span>
                ))}
              </dd>
            </div>
          )}
        </dl>
      )}
      {lists.map(
        (x) =>
          x.list.length > 0 && (
            <div key={x.title}>
              <span className="mf-lbl">{x.title}</span>
              <ul className="kc-list">
                {x.list.map(({ id, e }) => {
                  const o = byId.get(id);
                  return (
                    <li key={id}>
                      <button type="button" className="ghost" onClick={() => onPick(id)}>
                        {o && <Mark n={o} />}
                        <span>
                          <b>{o?.name ?? id}</b>
                          <span className={`small ${e.errors ? "bad" : "muted"}`}>{edgeText(e)}</span>
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
            </div>
          ),
      )}
      <p className="kc-links">
        {n.url && (
          <a className="button small" href={n.url} target="_blank" rel="noopener noreferrer">
            Open it <Icon name="external" size={12} />
          </a>
        )}
        {n.device_id && (
          <a className="button small" href={href({ page: "device", id: n.device_id })}>
            Changes, updates and alerts
          </a>
        )}
      </p>
    </aside>
  );
}
