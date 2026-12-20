// The Media page's flow diagram (decisions 0086, 0087): Seerr → Radarr / Sonarr → Prowlarr and the download client (qBittorrent, SABnzbd) → the
// Downloads folder → the Movies / TV folders, FileFlows beside them and Bazarr after them, and the media server (Plex, Emby or Jellyfin). Data and geometry are in
// mediaFlow.ts. A dot runs on the line its item is on right now; Pause stops them and prefers-reduced-motion turns
// the movement off. Tracing a request lights its route. Too narrow for the diagram: the same cards as steps.
import { useLayoutEffect, useRef, useState } from "react";
import type { MediaRequestDTO } from "./api";
import { Icon } from "./Icons";
import { iconVars, type AppIcon } from "./mediaIcons";
import {
  STEPS,
  routeEdges,
  traceStates,
  traceStatus,
  type Dots,
  type FlowView,
  type NodeId,
  type NodeView,
  type Tile,
} from "./mediaFlow";
import { COLUMNS, NODE, type Edge, type Ink, type Layout } from "./mediaLayout";
import { uiScale } from "./uiSize";

const INKS: Ink[] = ["movies", "tv", "music", "ff", "subs", "plex", "grey"];
// Smaller than this the cards' text can't be read: the steps are shown instead.
const SCALE_MIN = 0.68;
const SCALE_MAX = 1.25;

/** Fits a canvas this wide to the width it has; 0 when that is too narrow for it. */
function useFit(w: number) {
  const ref = useRef<HTMLDivElement>(null);
  const [scale, setScale] = useState<number | null>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const fit = () => {
      const k = el.clientWidth / w;
      setScale(k < SCALE_MIN ? 0 : Math.min(SCALE_MAX * uiScale(), k));
    };
    fit();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, [w]);
  return { ref, scale };
}

export function MediaTiles({ tiles, show, onPick }: { tiles: Tile[]; show: string; onPick: (t: Tile) => void }) {
  return (
    <div className="mf-tiles">
      {tiles.map((t) => (
        <button
          key={t.label}
          type="button"
          className={`mf-tile tone-${t.tone}`}
          aria-pressed={t.show ? t.show === show : undefined}
          title={t.show ? "Show these in the list" : "Show the app's details"}
          onClick={() => onPick(t)}
        >
          <span className="mf-lbl">{t.label}</span>
          <span className="mf-tile-row">
            <span className="mf-tile-value">{t.value.toLocaleString()}</span>
            <span className="mf-tile-sub">{t.sub}</span>
          </span>
        </button>
      ))}
    </div>
  );
}

/** The lines, and a pulse along each one that is live: both its apps answer (and, with a route lit, it's on it). */
function Edges({ plan, lit, live }: { plan: Layout; lit: Set<string> | null; live: (e: Edge) => boolean }) {
  return (
    <svg className="mf-edges" width={plan.w} height={plan.h} viewBox={`0 0 ${plan.w} ${plan.h}`} aria-hidden="true">
      <defs>
        {INKS.map((c) => (
          <marker key={c} id={`mf-arrow-${c}`} className={`ink-${c}`} orient="auto-start-reverse" markerWidth="5" markerHeight="5" refX="2" refY="2" overflow="visible">
            <path d="M0 0 L4 2 L0 4 Z" />
          </marker>
        ))}
      </defs>
      {plan.edges.map((e) => (
        <path
          key={e.id}
          className={`mf-edge ink-${e.ink} ${lit ? (lit.has(e.id) ? "lit" : "dim") : ""} ${e.off ? "off" : ""}`}
          d={"M " + e.pts.map((p) => p.join(" ")).join(" L ")}
          strokeDasharray={e.off ? "2 7" : e.dashed ? "6 6" : undefined}
          markerEnd={`url(#mf-arrow-${e.ink})`}
          markerStart={e.both ? `url(#mf-arrow-${e.ink})` : undefined}
        />
      ))}
      {plan.edges.filter((e) => live(e) && !e.off && (!lit || lit.has(e.id))).map((e) => (
        <path key={e.id} className={`mf-run ink-${e.ink} ${e.both ? "both" : ""}`} d={"M " + e.pts.map((p) => p.join(" ")).join(" L ")} />
      ))}
    </svg>
  );
}

function LineDots({ d, dim }: { d: Dots; dim: boolean }) {
  return (
    <>
      {Array.from({ length: d.n }, (_, i) => {
        const at = (i + 0.5) / d.n;
        return (
          <span
            key={i}
            className={`mf-dot ink-${d.ink} ${dim ? "dim" : ""}`}
            style={{
              offsetPath: `path('${d.path}')`,
              offsetDistance: `${Math.round(at * 100)}%`,
              animationDuration: `${d.seconds.toFixed(2)}s`,
              animationDelay: `${-(at * d.seconds).toFixed(2)}s`,
            }}
          />
        );
      })}
    </>
  );
}

function Node({ n, trace, icon, open, placed, onPick }: {
  n: NodeView;
  trace?: string;
  icon?: AppIcon;
  /** Its details are shown. */
  open: boolean;
  /** Its place on the canvas; otherwise it flows in the steps. */
  placed?: { x: number; y: number };
  onPick: (id: NodeId) => void;
}) {
  return (
    <button
      type="button"
      className={`mf-node ${n.down ? "down" : ""} ${open ? "open" : ""} ${trace ? "t-" + trace : ""}`}
      style={{ ...(placed ? { left: placed.x, top: placed.y, width: NODE.w, height: NODE.h } : {}), ["--brand" as string]: n.color }}
      onClick={() => onPick(n.id)}
      title={n.title}
      aria-label={n.title}
      aria-expanded={n.apps.length > 0 ? open : undefined}
    >
      <span className={`mf-mark ${icon ? "has-icon" : ""}`} aria-hidden="true">
        {icon ? <span className="tile-icon tile-icon-themed" style={iconVars(icon)} /> : n.mark}
      </span>
      <span className="mf-node-text">
        <b>{n.name}</b>
        <span className="mf-role">{n.role}</span>
        <span className={`mf-stat tone-${n.tone}`}>{n.stat}</span>
      </span>
      {n.badge && <span className={`mf-badge tone-${n.badge.tone}`}>{n.badge.text}</span>}
    </button>
  );
}

export function FlowBoard({ view, traced, paused, icons, open, onPause, onPick, onDetails, onClear }: {
  view: FlowView;
  traced?: MediaRequestDTO;
  paused: boolean;
  /** Each app's icon from its Home card, by app name. */
  icons: Record<string, AppIcon>;
  /** The card whose details are shown. */
  open: NodeId | null;
  onPause: () => void;
  onPick: (id: NodeId) => void;
  /** Go to the traced request in the list. */
  onDetails: () => void;
  onClear: () => void;
}) {
  const plan = view.layout;
  const { ref, scale } = useFit(plan.w);
  const states = traced ? traceStates(traced, plan.on) : null;
  const lit = traced ? routeEdges(traced, plan) : null;
  const live = (e: Edge) => [e.from, e.to].every((id) => !view.nodes[id].down);
  const node = (id: NodeId, placed?: { x: number; y: number }) => (
    <Node
      key={id}
      n={view.nodes[id]}
      trace={states?.[id]}
      icon={view.nodes[id].apps.map((a) => icons[a.name]).find(Boolean)}
      open={open === id}
      placed={placed}
      onPick={onPick}
    />
  );
  const status = traced && traceStatus(traced);
  return (
    <section className="mf-board card" aria-label="The route a request takes">
      <div className="mf-board-bar">
        {traced && status ? (
          <>
            <span className="mf-lbl">Route of</span>
            <button type="button" className="linklike mf-traced" onClick={onDetails} title="Go to it in the list">
              {traced.title}
              {traced.year ? ` (${traced.year})` : ""}
            </button>
            <span className={`mf-pill tone-${status.tone}`}>{status.text}</span>
            <button type="button" className="small" onClick={onClear}>
              <Icon name="close" size={13} /> Clear
            </button>
          </>
        ) : (
          <span className="muted small">
            {scale === 0
              ? "Tap a card for its app, or a request below to see its route."
              : view.dots.length > 0
                ? "Each dot is something on its way, on the step it's at now. Click a card for its app, or a request below to see its route."
                : "None of these requests is moving right now; the lines pulse while their apps answer. Click a card for its app, or a request below to see its route."}
          </span>
        )}
        {scale !== 0 && (
          <button type="button" className="ghost small mf-pause" onClick={onPause}>
            {paused ? "Resume motion" : "Pause motion"}
          </button>
        )}
      </div>
      <div ref={ref}>
        {scale === 0 && (
          <ol className="mf-stages">
            {STEPS.map((s) => ({ ...s, nodes: s.nodes.filter((id) => plan.on.has(id)) })).filter((s) => s.nodes.length > 0).map((s) => (
              <li key={s.title}>
                <span className="mf-lbl">{s.title}</span>
                <div className="mf-stage-cards">{s.nodes.map((id) => node(id))}</div>
              </li>
            ))}
          </ol>
        )}
        {!!scale && (
          <div className="mf-fit" style={{ width: plan.w * scale, height: plan.h * scale }}>
            <div className={`mf-canvas ${paused ? "paused" : ""}`} style={{ width: plan.w, height: plan.h, transform: `scale(${scale})` }}>
              {plan.lanes.map((l) => (
                <div key={l.id} className={`mf-lane ink-${l.id}`} style={{ left: l.x, top: l.y, width: l.w, height: l.h }}>
                  <span style={{ left: l.title.x - l.x, top: l.title.y - l.y }}>{l.id === "movies" ? "Movies" : l.id === "tv" ? "TV shows" : "Music"}</span>
                </div>
              ))}
              <Edges plan={plan} lit={lit} live={live} />
              {plan.edges.map((e) => (
                <span
                  key={e.id}
                  className={`mf-elabel ink-${e.ink} ${lit && !lit.has(e.id) ? "dim" : ""}`}
                  style={{ left: e.at.x, top: e.at.y, width: e.at.w, textAlign: e.at.align ?? "left" }}
                >
                  {e.label}
                </span>
              ))}
              {view.dots.map((d) => (
                <LineDots key={d.id} d={d} dim={!!traced} />
              ))}
              {COLUMNS.flat().map((id) => plan.pos[id] && node(id, plan.pos[id]))}
            </div>
          </div>
        )}
      </div>
    </section>
  );
}
