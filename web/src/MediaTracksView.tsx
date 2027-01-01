// The Media diagram as straight tracks (decision 0102): one straight track for each kind of title, and an app several kinds
// share as one tall card the tracks run through. Lights run along the tracks while their apps answer, and the points where a
// track meets a card glow as one passes. The titles on their way are named in the card that has them, on their track, with
// a dot that shows how far they are. Geometry in mediaTracks.ts.
import { tr } from "./i18n";
import { Fragment, useState, type CSSProperties } from "react";
import type { MediaRequestDTO } from "./api";
import { laneOf, routeEdges, traceStates, type NodeId } from "./mediaFlow";
import type { Lane } from "./mediaLayout";
import type { Stop, Stretch } from "./mediaTracks";
import { AskLink, heldAt, Node, saysAt, type BoardProps } from "./MediaNode";

/** The stages a title moves in, and so has a dot on its track. */
const MOVING = new Set(["searching", "downloading", "importing", "processing", "adding"]);
const SPEED = 105; // a light's pixels a second
const TAIL = 90; // a light's length, past the end before it starts again

/** How many lights a stretch has and how long one run along it takes. */
const beat = (w: number) => ({ n: Math.max(1, Math.round(w / 640)), t: (w + TAIL) / SPEED });

export function TrackBoard({ view, requests, traced, paused, icons, open, onPick, onTrace }: BoardProps) {
  const t = view.tracks;
  const on = view.layout.on;
  const [over, setOver] = useState<Lane[] | null>(null);
  const states = traced ? traceStates(traced, on) : null;
  const lit = traced ? [laneOf(traced)] : over;
  const fade = (l: Lane) => (lit && !lit.includes(l) ? "fade" : "");
  const one = lit?.length === 1 ? lit[0] : undefined;
  const down = (id: NodeId) => view.nodes[id].down;
  const stretches = t.stretches(down);
  const phase = (l: Lane) => t.rows.indexOf(l) * 0.17;
  // A point glows as a light passes it: its delay follows from where it is on its stretch.
  const glow = (l: Lane, x: number): CSSProperties | undefined => {
    const s = stretches.find((q) => q.lane === l && q.state === "ok" && x >= q.x - 1 && x <= q.x + q.w + 1);
    if (!s) return undefined;
    const { n, t: secs } = beat(s.w);
    const every = secs / n;
    const at = (((((x - s.x + 6) / (s.w + TAIL) - phase(l)) * secs) % every) + every) % every;
    return { animationDuration: `${every}s`, animationDelay: `${at - every}s` };
  };
  const listed = requests.filter((r) => heldAt(r, on));
  const here = (s: Stop, l: Lane) => listed.filter((r) => laneOf(r) === l && heldAt(r, on) === s.id);
  const node = (s: Stop) => (
    <Node
      key={s.id}
      n={view.nodes[s.id]}
      trace={states?.[s.id]}
      icon={view.nodes[s.id].apps.map((a) => icons[a.name]).find(Boolean)}
      open={open === s.id}
      placed={s}
      head={s.tall ? s.head! - s.y : undefined}
      // A tall card's badge would cover the titles named at its top.
      badge={!s.tall || (s.id !== "dl" && !here(s, s.lanes[0]!).length && one !== s.lanes[0])}
      cls={`${s.tall ? "tk-tall" : s.id === "ask" ? "cb-node mini" : "tk-node"} ${!traced && s.lanes.length > 0 && s.lanes.every((l) => fade(l)) ? "fade" : ""}`}
      onPick={onPick}
      onOver={() => setOver(s.lanes.length ? s.lanes : null)}
    />
  );
  const track = (s: Stretch, i: number) => {
    const { n, t: secs } = beat(s.w);
    return (
      <div key={`${s.lane}${i}`} className={`tk-track ink-${s.lane} ${fade(s.lane)} ${s.state}`} style={{ left: s.x, top: t.y[s.lane] - 9, width: s.w }}>
        {s.state === "ok" &&
          Array.from({ length: n }, (_, j) => (
            <i key={j} className="tk-comet" style={{ ["--w" as string]: `${s.w}px`, animationDuration: `${secs}s`, animationDelay: `${-((secs * (j / n + phase(s.lane))) % secs)}s` }} />
          ))}
      </div>
    );
  };
  const tracedAt = traced ? t.stops.find((s) => s.id === heldAt(traced, on)) : undefined;
  const lane = traced ? laneOf(traced) : undefined;
  const lineLit = traced ? routeEdges(traced, view.layout).size > 0 : false;
  return (
    <div className={`mf-canvas tk ${paused ? "paused" : ""}`} style={{ width: t.w, height: t.h }} onMouseLeave={() => setOver(null)}>
      {t.stops.filter((s) => s.tall).map(node)}
      {t.link && <AskLink at={t.link} view={view} dim={!!traced} />}
      {stretches.map(track)}
      {stretches.filter((s) => s.note).map((s) => (
        <span key={`${s.lane}-note`} className={`cb-note tk-note ${fade(s.lane)}`} style={{ left: s.noteAt!.x, top: t.y[s.lane], maxWidth: s.noteAt!.w }}>
          {s.note}
        </span>
      ))}
      {/* where a track enters and leaves a card */}
      {t.rows.flatMap((l) =>
        t.of[l].flatMap((s, i, a) =>
          [i > 0 && s.x, i < a.length - 1 && s.x + s.w]
            .filter((x): x is number => x !== false)
            .map((x) => (
              <span key={`${l}${s.id}${x}`} className={`tk-port ink-${l} ${fade(l)} ${down(s.id) ? "down" : ""}`} style={{ left: x, top: t.y[l] }}>
                <i style={glow(l, x)} />
              </span>
            )),
        ),
      )}
      {t.stops.filter((s) => !s.tall).map(node)}
      {traced && lane && lineLit && (
        <span
          className={`tk-way ink-${lane}`}
          style={{ left: t.from[lane], width: Math.max(0, (traced.stage === "available" ? t.to[lane] : tracedAt ? tracedAt.x + 4 : t.from[lane]) - t.from[lane]), top: t.y[lane] - 2 }}
        />
      )}
      {/* what is on its way: named in the card that has it, on its own track */}
      {t.stops.filter((s) => s.tall).flatMap((s) =>
        s.lanes.map((l) => {
          const list = here(s, l);
          const word = one === l ? saysAt(view, s.id, l) : "";
          if (!list.length && !word) return null;
          const up = t.above(s, l);
          const edge = l === t.rows[0] || l === t.rows.at(-1); // less room: the card ends there
          const show = list.length > 2 || (word && edge && list.length > 1) ? list.slice(0, 1) : list;
          const cap = word && <span key="w" className="tk-cap">{word}</span>;
          return (
            <span key={s.id + l} className={`tk-list ink-${l} ${traced ? "" : fade(l)} ${up ? "up" : ""}`} style={{ left: s.x + 11, width: s.w - 22, top: t.y[l] + (up ? -11 : 11) }}>
              {up && cap}
              {show.map((r) => (
                <button
                  key={r.key}
                  type="button"
                  className={`tk-title ${r.stuck ? "stuck" : r.blocked ? "held" : ""} ${traced?.key === r.key ? "on" : ""}`}
                  title={tr("{title}: show its route", { title: r.title })}
                  aria-pressed={traced?.key === r.key}
                  onClick={() => onTrace(traced?.key === r.key ? undefined : r)}
                >
                  <span>{r.title}</span>
                  <b>{r.stuck ? "stuck" : r.progress !== undefined ? `${Math.round(r.progress * 100)}%` : ""}</b>
                </button>
              ))}
              {list.length > show.length && <span className="tk-more">+{tr("{list} more", { list: list.length - show.length })}</span>}
              {!up && cap}
            </span>
          );
        }),
      )}
      {listed.filter((r) => MOVING.has(r.stage)).map(dot)}
    </div>
  );

  // A plain function, not a component: a dot isn't made anew, and its movement restarted, each time the board is drawn.
  function dot(r: MediaRequestDTO, i: number) {
    const l = laneOf(r);
    const of = t.of[l] ?? [];
    const k = of.findIndex((s) => s.id === heldAt(r, on));
    const s = of[k];
    // On a card of its own a dot would cover its words: there it only runs between cards.
    if (!s || down(s.id) || (!s.tall && (r.stuck || r.blocked || (r.stage !== "importing" && r.stage !== "adding")))) return null;
    const y = t.y[l];
    const cls = `tk-dot ink-${l} ${fade(l)} ${traced && traced.key !== r.key ? "fade" : ""}`;
    if (r.stuck || r.blocked) return <span key={r.key} className={`${cls} stuck`} style={{ left: s.x + s.w / 2, top: y }} />;
    if (r.progress !== undefined && s.tall) {
      const x = s.x + 12 + r.progress * (s.w - 24);
      return (
        <Fragment key={r.key}>
          <span className={`tk-fill ink-${l} ${fade(l)}`} style={{ left: s.x + 6, width: x - s.x - 6, top: y - 2 }}>
            <i />
          </span>
          <span className={`${cls} at`} style={{ left: x, top: y }} />
        </Fragment>
      );
    }
    // There and back for a search; from this card to the next for a file being moved in; up to the player for one being
    // added; inside the card while it's processed.
    const prev = of[k - 1];
    const next = of[k + 1];
    const [a, b] =
      r.stage === "searching" && prev ? [prev.x + prev.w + 4, s.x + s.w - 14]
      : r.stage === "importing" && next ? [s.tall ? s.x + 12 : s.x + s.w, next.x - 2]
      : r.stage === "adding" && prev ? [prev.x + prev.w, s.x]
      : [s.x + 12, s.x + s.w - 12];
    return (
      <span
        key={r.key}
        className={`${cls} go ${r.stage === "searching" ? "both" : ""}`}
        style={{ left: a, top: y, ["--d" as string]: `${b - a}px`, animationDuration: `${Math.max(0.8, (b - a) / 62)}s`, animationDelay: `${-i * 0.6}s` }}
      />
    );
  }
}
