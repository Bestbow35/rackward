// The Media page's flow diagram (decisions 0086, 0087, 0102), drawn one of three ways, picked above it: as cables (here),
// as straight tracks (MediaTracksView.tsx) or with every line (MediaLights.tsx). In this one each kind of title has one
// cable, from Seerr and its app (Radarr, Sonarr, Lidarr, Chaptarr) through the apps they share (Prowlarr, the download
// client, Downloads) to their folder and where they are played, with FileFlows and Bazarr hanging off the cables they
// work on. Lights run along a cable while its apps answer; a dot runs on the stretch something is on right now, and the
// titles the shared apps hold are listed beside them. Pointing at a card lights its cables and says what each app does;
// a title shows its route. Pause stops the movement and prefers-reduced-motion turns it off. Too narrow for the diagram:
// the same cards as steps. What is connected is in mediaLayout.ts, the cards' words in mediaFlow.ts, the geometry in
// mediaCables.ts and mediaTracks.ts.
import { language, tr } from "./i18n";
import { useLayoutEffect, useRef, useState } from "react";
import type { MediaRequestDTO } from "./api";
import { Icon } from "./Icons";
import type { AppIcon } from "./mediaIcons";
import { STEPS, laneOf, routeEdges, traceStates, traceStatus, type FlowView, type NodeId, type Tile } from "./mediaFlow";
import { CORE, runs, type Box, type Part } from "./mediaCables";
import type { Lane } from "./mediaLayout";
import { AskLink, heldAt, LIGHT, LineDots, Node, PLAYERS, saysAt, TAG, type BoardProps } from "./MediaNode";
import { LightBoard } from "./MediaLights";
import { TrackBoard } from "./MediaTracksView";
import { uiScale } from "./uiSize";

/** The three ways to draw it (decision 0102); each browser remembers the one picked. */
type Look = "cables" | "tracks" | "lights";
const LOOKS: { id: Look; name: string; title: string; says: string }[] = [
  {
    id: "cables",
    name: tr("Cables"),
    title: tr("One cable for each kind of title, through the apps it uses"),
    says: tr("Each cable is the way one kind of title travels. Point at a card to see what its apps do, click it for its app, or click a title to see its route."),
  },
  {
    id: "tracks",
    name: tr("Tracks"),
    title: tr("One straight track for each kind of title; shared apps are tall cards"),
    says: tr("Each track is the way one kind of title travels; the tall cards are apps they share. Point at a card to see what its apps do, or click a title to see its route."),
  },
  {
    id: "lights",
    name: tr("Every line"),
    title: tr("Every connection as its own line, with a light running each route"),
    says: tr("Every connection is a line; a light runs each kind's route in turn. Dots are things on their way. Click a card for its app, or a request below to see its route."),
  },
];
const LOOK_KEY = "rackward.mediaLook";
function loadLook(): Look {
  try {
    const v = localStorage.getItem(LOOK_KEY);
    return LOOKS.some((l) => l.id === v) ? (v as Look) : "cables";
  } catch {
    return "cables";
  }
}
function saveLook(l: Look) {
  try {
    localStorage.setItem(LOOK_KEY, l);
  } catch {
    /* storage blocked: lasts for this page only */
  }
}

// Smaller than this the cards' text can't be read: the steps are shown instead.
const SCALE_MIN = 0.68;
const SCALE_MAX = 1.25;

/** The width there is, and the scale at which a canvas this wide fits in it: 0 when that is too narrow for it, null before
 * it is known. */
function useFit() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState<number | null>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const fit = () => setWidth(el.clientWidth);
    fit();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const scaleOf = (w: number) => (width === null ? null : width / w < SCALE_MIN ? 0 : Math.min(SCALE_MAX * uiScale(), width / w));
  return { ref, scaleOf };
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
          title={t.show ? tr("Show these in the list") : tr("Show the app's details")}
          onClick={() => onPick(t)}
        >
          <span className="mf-lbl">{t.label}</span>
          <span className="mf-tile-row">
            <span className="mf-tile-value">{t.value.toLocaleString(language)}</span>
            <span className="mf-tile-sub">{t.sub}</span>
          </span>
        </button>
      ))}
    </div>
  );
}

/** The cables (decision 0102): one for each kind of title, lit by lights that run along it while its apps answer. */
function CableBoard({ view, requests, traced, paused, icons, open, onPick, onTrace }: BoardProps) {
  const c = view.cables;
  const on = view.layout.on;
  const [over, setOver] = useState<Lane[] | null>(null);
  const states = traced ? traceStates(traced, on) : null;
  const way = traced ? routeEdges(traced, view.layout) : null;
  const lit = traced ? [laneOf(traced)] : over;
  const fade = (l: Lane) => (lit && !lit.includes(l) ? "fade" : "");
  const one = lit?.length === 1 ? lit[0] : undefined;
  const down = (p: Part) => view.nodes[p.from].down || view.nodes[p.to].down;
  const works = (p: Part) => !p.off && !down(p);
  const look = (p: Part) => (p.off ? "broken" : down(p) ? "cut" : way && p.edges.some((e) => way.has(e)) ? "way" : "");
  const d = (p: Part) => `M ${p.a.join(" ")} ${p.body}`;
  const says = (id: NodeId, l: Lane) => saysAt(view, id, l);
  const held = new Map<NodeId, MediaRequestDTO[]>();
  for (const r of requests) {
    const id = heldAt(r, on);
    if (id && CORE.includes(id)) held.set(id, [...(held.get(id) ?? []), r]);
  }
  const node = (b: Box) => {
    const id = b.id;
    // Its badge would be under what is listed above it.
    const up = (held.get(id) ?? []).some((r) => c.above(laneOf(r))) || (CORE.includes(id) && !!one && c.above(one) && b.lanes.includes(one));
    return (
      <Node
        key={id}
        n={view.nodes[id]}
        trace={states?.[id]}
        icon={view.nodes[id].apps.map((a) => icons[a.name]).find(Boolean)}
        open={open === id}
        placed={b}
        cls={`cb-node ${b.mini ? "mini" : ""} ${!traced && b.lanes.length > 0 && b.lanes.every((l) => fade(l)) ? "fade" : ""}`}
        badge={!up}
        onPick={onPick}
        onOver={() => setOver(b.lanes.length ? b.lanes : null)}
      />
    );
  };
  const main = c.parts.filter((p) => !p.tap);
  return (
    <div className={`mf-canvas cb ${paused ? "paused" : ""}`} style={{ width: c.w, height: c.h }} onMouseLeave={() => setOver(null)}>
      <svg className="mf-edges" width={c.w} height={c.h} viewBox={`0 0 ${c.w} ${c.h}`} aria-hidden="true">
        {main.map((p) => <path key={p.id} d={d(p)} className={`cb-sheath ink-${p.lane} ${look(p)} ${fade(p.lane)}`} />)}
        {main.map((p) => <path key={p.id} d={d(p)} className={`cb-wire ink-${p.lane} ${look(p)} ${fade(p.lane)}`} />)}
        {c.parts.filter((p) => p.tap).map((p) => (
          <g key={p.id} className={`ink-${p.to} ${fade(p.lane)} ${look(p)}`}>
            <path className="cb-tap" d={d(p)} />
            <circle className="cb-join" cx={p.a[0]} cy={p.a[1]} r={5} />
          </g>
        ))}
        {c.rows.flatMap((l, i) =>
          [...runs(c.parts, l, works), ...main.filter((p) => p.lane === l && p.branch && works(p)).map(d)].flatMap((q, j) =>
            LIGHT.map(([t, n]) => (
              <path
                key={`${l}${j}${t}`}
                d={q}
                className={`cb-run ${t} ink-${l} ${fade(l)}`}
                style={{ strokeDasharray: `${n} ${560 - n}`, ["--o" as string]: `${n}px`, animationDelay: `${-i * 1.37}s` }}
              />
            )),
          ),
        )}
      </svg>
      {c.parts.filter((p) => p.off).map((p) => (
        <span key={p.id} className={`cb-note ${fade(p.lane)}`} style={{ left: p.mid[0], top: p.mid[1] }}>
          {p.off}
        </span>
      ))}
      {one &&
        main.filter((p) => p.lane === one && PLAYERS.includes(p.to) && !p.off).map((p) => {
          const e = view.layout.edges.find((x) => p.edges.includes(x.id));
          return e?.label ? (
            <span key={p.id} className={`cb-cap ink-${one} ${c.above(one) ? "up" : ""}`} style={{ left: p.mid[0], top: p.a[1] }}>
              {e.label}
            </span>
          ) : null;
        })}
      {c.link && <AskLink at={c.link} view={view} dim={!!traced} />}
      {c.boxes.map(node)}
      {/* What each shared app has in hand: the upper kinds' titles above it, the others below. */}
      {c.boxes.filter((b) => CORE.includes(b.id)).flatMap((b) =>
        [true, false].map((up) => {
          const list = (held.get(b.id) ?? []).filter((r) => c.above(laneOf(r)) === up);
          const word = one && c.above(one) === up && b.lanes.includes(one) ? says(b.id, one) : "";
          if (!list.length && !word) return null;
          const room = Math.max(1, Math.floor((up ? b.y - 13 : c.h - b.y - b.h - 13) / TAG) - (word ? 1 : 0));
          const shown = list.length > room ? list.slice(0, room - 1) : list;
          const more = list.length - shown.length;
          const cap = word && <span key="w" className={`cb-cap ink-${one}`}>{word}</span>;
          return (
            <span key={b.id + up} className={`cb-list ${up ? "up" : ""}`} style={{ left: b.x + 4, width: b.w - 8, top: up ? b.y - 9 : b.y + b.h + 9 }}>
              {up && cap}
              {shown.map((r) => {
                const l = laneOf(r);
                const p = r.progress;
                return (
                  <button
                    key={r.key}
                    type="button"
                    className={`cb-tag ink-${l} ${traced ? "" : fade(l)} ${r.stuck ? "stuck" : r.blocked ? "held" : ""} ${traced?.key === r.key ? "on" : ""}`}
                    style={{ ["--p" as string]: `${(p ?? 0) * 100}%` }}
                    title={tr("{title}: show its route", { title: r.title })}
                    aria-pressed={traced?.key === r.key}
                    onClick={() => onTrace(traced?.key === r.key ? undefined : r)}
                  >
                    <span>{r.title}</span>
                    <b>{r.stuck ? "stuck" : p !== undefined ? `${Math.round(p * 100)}%` : ""}</b>
                  </button>
                );
              })}
              {more > 0 && <span className="cb-more">+{tr("{more} more", { more })}</span>}
              {!up && cap}
            </span>
          );
        }),
      )}
      {view.moving.map((m) => (
        <LineDots key={m.id} d={m} dim={!!lit && !lit.includes(m.lane)} />
      ))}
    </div>
  );
}


export function FlowBoard({ view, requests, traced, paused, icons, open, onPause, onPick, onTrace, onDetails, onClear }: {
  view: FlowView;
  requests: MediaRequestDTO[];
  traced?: MediaRequestDTO;
  paused: boolean;
  /** Each app's icon from its Home card, by app name. */
  icons: Record<string, AppIcon>;
  /** The card whose details are shown. */
  open: NodeId | null;
  onPause: () => void;
  onPick: (id: NodeId) => void;
  /** Show a title's route (one listed on the diagram), or none. */
  onTrace: (r: MediaRequestDTO | undefined) => void;
  /** Go to the traced request in the list. */
  onDetails: () => void;
  onClear: () => void;
}) {
  const plan = view.layout;
  const [picked, setLook] = useState<Look>(loadLook);
  const pick = (l: Look) => {
    setLook(l);
    saveLook(l);
  };
  const { ref, scaleOf } = useFit();
  const sizes: Record<Look, { w: number; h: number }> = { cables: view.cables, tracks: view.tracks, lights: plan };
  // One that is too wide for the window makes way for one that isn't; the steps are for when none fits.
  const fits = (l: Look) => scaleOf(sizes[l].w) !== 0;
  const look = fits(picked) ? picked : (LOOKS.find((l) => fits(l.id))?.id ?? picked);
  const size = sizes[look];
  const scale = scaleOf(size.w);
  const Board = look === "tracks" ? TrackBoard : look === "lights" ? LightBoard : CableBoard;
  const node = (id: NodeId) => (
    <Node key={id} n={view.nodes[id]} icon={view.nodes[id].apps.map((a) => icons[a.name]).find(Boolean)} open={open === id} onPick={onPick} />
  );
  const status = traced && traceStatus(traced);
  return (
    <section className="mf-board card" aria-label={tr("The route a request takes")}>
      <div className="mf-board-bar">
        {traced && status ? (
          <>
            <span className="mf-lbl">{tr("Route of")}</span>
            <button type="button" className="linklike mf-traced" onClick={onDetails} title={tr("Go to it in the list")}>
              {traced.title}
              {traced.year ? ` (${traced.year})` : ""}
            </button>
            <span className={`mf-pill tone-${status.tone}`}>{status.text}</span>
            <button type="button" className="small" onClick={onClear}>
              <Icon name="close" size={13} /> {tr("Clear")}
            </button>
          </>
        ) : (
          <span className="muted small">
            {scale === 0
              ? tr("Tap a card for its app, or a request below to see its route.")
              : LOOKS.find((l) => l.id === look)!.says}
          </span>
        )}
        {scale !== 0 && (
          <span className="seg mf-looks" role="group" aria-label={tr("Draw it as")}>
            {LOOKS.map((l) => (
              <button key={l.id} type="button" aria-pressed={look === l.id} disabled={!fits(l.id)} title={fits(l.id) ? l.title : tr("Too wide for this window")} onClick={() => pick(l.id)}>
                {l.name}
              </button>
            ))}
          </span>
        )}
        {scale !== 0 && (
          <button type="button" className="ghost small mf-pause" onClick={onPause}>
            {paused ? tr("Resume motion") : tr("Pause motion")}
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
          <div className="mf-fit" style={{ width: size.w * scale, height: size.h * scale }}>
            <div style={{ width: size.w, height: size.h, transform: `scale(${scale})`, transformOrigin: "0 0" }}>
              <Board key={look} view={view} requests={requests} traced={traced} paused={paused} icons={icons} open={open} onPick={onPick} onTrace={onTrace} />
            </div>
          </div>
        )}
      </div>
    </section>
  );
}
