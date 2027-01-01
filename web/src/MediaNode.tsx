// What the three drawings of the Media diagram share (decision 0102): a card, the dots on a line, where a request is
// listed and what an app does with it, in words.
import { tr } from "./i18n";
import type { MediaRequestDTO } from "./api";
import { iconVars, type AppIcon } from "./mediaIcons";
import { at, inFlight, type FlowView, type NodeId, type NodeView } from "./mediaFlow";
import type { Link } from "./mediaCables";
import { ARR, type Lane } from "./mediaLayout";

/** What each drawing is given. */
export interface BoardProps {
  view: FlowView;
  requests: MediaRequestDTO[];
  traced?: MediaRequestDTO;
  paused: boolean;
  icons: Record<string, AppIcon>;
  open: NodeId | null;
  onPick: (id: NodeId) => void;
  onTrace: (r: MediaRequestDTO | undefined) => void;
}

export const PLAYERS: NodeId[] = ["plex", "navi", "abs"];

/** What a kind's app does at a card, said while its way is pointed at: "Radarr searches", "Radarr copies it". */
export function saysAt(view: FlowView, id: NodeId, l: Lane): string {
  const arr = view.nodes[ARR[l]].name;
  const line = (eid: string) => view.layout.edges.find((e) => e.id === eid && !e.off)?.label;
  if (id === "seerr") return tr("asks {arr}", { arr });
  if (id === "prowlarr") return tr("{arr} searches", { arr });
  if (id === "qbit") return tr("{arr} sends it", { arr });
  if (id === "dl") {
    const verb = line(`${ARR[l]}-${l}`);
    return verb ? tr("{arr} {verb} it", { arr, verb }) : "";
  }
  if (id === "ff") return tr("processes it");
  if (id === "subs") return tr("adds subtitles");
  if (PLAYERS.includes(id)) return line(`${l}-${id}`) ?? "";
  return "";
}

/** The line from a custom app down to the app it sends requests to (decision 0134). */
export function AskLink({ at, view, dim }: { at: Link; view: FlowView; dim: boolean }) {
  const down = view.nodes.ask.down || view.nodes.seerr.down;
  return <span className={`mf-asks ${down ? "down" : ""} ${dim ? "dim" : ""}`} style={{ left: at.x, top: at.y, height: at.h }} aria-hidden="true" />;
}

/** Things on their way along one stretch: a dot each, spread out, at most three. */
export function LineDots({ d, dim }: { d: { d: string; ink: string; n: number; seconds: number; both?: boolean }; dim: boolean }) {
  return (
    <>
      {Array.from({ length: d.n }, (_, i) => {
        const at = (i + 0.5) / d.n;
        return (
          <span
            key={i}
            className={`mf-dot ink-${d.ink} ${d.both ? "both" : ""} ${dim ? "dim" : ""}`}
            style={{
              offsetPath: `path('${d.d}')`,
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

export function Node({ n, trace, icon, open, placed, cls, head, badge = true, onPick, onOver }: {
  n: NodeView;
  trace?: string;
  icon?: AppIcon;
  /** Its details are shown. */
  open: boolean;
  /** Its place and size on the canvas; otherwise it flows in the steps. */
  placed?: { x: number; y: number; w: number; h: number };
  cls?: string;
  /** A tall card: its name sits this far down, between two of the tracks running through it. */
  head?: number;
  badge?: boolean;
  onPick: (id: NodeId) => void;
  /** Pointed at or focused. */
  onOver?: () => void;
}) {
  const face = (
    <>
      <span className={`mf-mark ${icon ? "has-icon" : ""}`} aria-hidden="true">
        {icon ? <span className="tile-icon tile-icon-themed" style={iconVars(icon)} /> : n.mark}
      </span>
      <span className="mf-node-text">
        <b className={n.name.length > 13 ? "long" : undefined}>{n.name}</b>
        <span className="mf-role">{n.role}</span>
        <span className={`mf-stat tone-${n.tone}`}>{n.stat}</span>
      </span>
    </>
  );
  return (
    <button
      type="button"
      className={`mf-node ${n.down ? "down" : ""} ${open ? "open" : ""} ${trace ? "t-" + trace : ""} ${cls ?? ""}`}
      style={{ ...(placed ? { left: placed.x, top: placed.y, width: placed.w, height: placed.h } : {}), ["--brand" as string]: n.color }}
      onClick={() => onPick(n.id)}
      onMouseEnter={onOver}
      onFocus={onOver}
      title={n.title}
      aria-label={n.title}
      aria-expanded={n.apps.length > 0 ? open : undefined}
    >
      {head === undefined ? face : (
        <span className="tk-head" style={{ top: head }}>
          {face}
        </span>
      )}
      {badge && n.badge && <span className={`mf-badge tone-${n.badge.tone}`}>{n.badge.text}</span>}
    </button>
  );
}

export const TAG = 25; // a title's height in a list, with the gap
// The dash pattern of a cable's light: a long faint tail, a shorter brighter one and the head, every 560 pixels.
export const LIGHT: [string, number][] = [["t3", 74], ["t2", 46], ["t1", 14]];

/** The card a request is listed at: what is searched for at Prowlarr (where the indexers are asked), a download at the
 * download client, what waits to be picked up at Downloads, and so on. */
export function heldAt(r: MediaRequestDTO, on: ReadonlySet<NodeId>): NodeId | undefined {
  if (!inFlight(r)) return undefined;
  return r.stage === "searching" && on.has("prowlarr") ? "prowlarr" : at(r, on);
}

