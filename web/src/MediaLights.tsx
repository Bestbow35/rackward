// The Media diagram as the map with every line (decisions 0087, 0094, 0102): the lines rest in grey, and one light for
// each kind of title runs its whole route in the order things happen (asked for, searched, sent, saved, copied, processed,
// played), lighting the line it is on and that line's words as it passes. A line something is moving on now keeps its
// colour and its dots. Pointing at a card lights its lines; a traced title lights its route.
import { useEffect, useRef, useState } from "react";
import { BRAND, laneOf, routeEdges, traceStates, type NodeId } from "./mediaFlow";
import { ARR, COLUMNS, NODE, OWN, type Edge, type Lane } from "./mediaLayout";
import { LineDots, Node, type BoardProps } from "./MediaNode";

type P = [number, number];
const SPEED = 230; // a light's pixels a second
const TAILS = [84, 48, 12]; // its three tails, faint to bright
const len = (p: P[]) => p.reduce((n, q, i) => (i ? n + Math.hypot(q[0] - p[i - 1]![0], q[1] - p[i - 1]![1]) : 0), 0);
const pathOf = (p: P[]) => "M " + p.map((q) => q.join(" ")).join(" L ");

/** The part of a line between two distances along it. */
function cut(p: P[], a: number, b: number): P[] {
  const out: P[] = [];
  let n = 0;
  for (let i = 1; i < p.length; i++) {
    const [u, v] = [p[i - 1]!, p[i]!];
    const d = Math.hypot(v[0] - u[0], v[1] - u[1]);
    const at = (s: number): P => [u[0] + ((v[0] - u[0]) * (s - n)) / d, u[1] + ((v[1] - u[1]) * (s - n)) / d];
    if (d > 0 && n + d >= a && n <= b) {
      if (out.length === 0) out.push(at(Math.max(a, n)));
      out.push(at(Math.min(b, n + d)));
    }
    n += d;
  }
  return out;
}

/** The lines a kind's light runs along, in the order things happen; a search goes out and comes back. */
function route(l: Lane): [string, boolean?][] {
  const a = ARR[l];
  const player = OWN[l]?.node ?? "plex";
  return [["ask-seerr"], ["seerr-" + a], [`${a}-prowlarr`], [`${a}-prowlarr`, true], [`${a}-qbit`], ["qbit-dl"], [`dl-${a}`], [`${a}-${l}`], [`${l}-ff`], [`ff-${l}`], [`subs-${l}`], [`${l}-${player}`]];
}

export function LightBoard({ view, traced, paused, icons, open, onPick }: BoardProps) {
  const plan = view.layout;
  const svg = useRef<SVGSVGElement>(null);
  const still = useRef(paused);
  still.current = paused;
  const [over, setOver] = useState<NodeId | null>(null);
  const down = (e: Edge) => view.nodes[e.from].down || view.nodes[e.to].down;
  useEffect(() => {
    if (typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const el = svg.current;
    const root = el?.parentElement;
    if (!el || !root) return;
    const by = new Map(plan.edges.map((e) => [e.id, e]));
    const runs = plan.lanes.map(({ id: l }, i) => {
      const steps = route(l).flatMap(([id, back]) => {
        const e = by.get(id);
        return e && !e.off && !down(e) ? [{ id, pts: back ? [...e.pts].reverse() : e.pts, n: len(e.pts) }] : [];
      });
      // The lights start spread out along their routes, not all at the start.
      return { l, steps, k: Math.floor((i * steps.length) / 3.3) % Math.max(1, steps.length), s: 0, tails: [...el.querySelectorAll<SVGPathElement>(`[data-run="${l}"]`)] };
    });
    const mark = (id: string, l: Lane, on: boolean) => {
      for (const x of root.querySelectorAll<HTMLElement>(`[data-e="${id}"]`)) {
        x.classList.toggle("hot", on);
        if (on) x.style.setProperty("--c", `var(--ink-${l})`);
        else x.style.removeProperty("--c");
      }
    };
    let raf = 0;
    let last = performance.now();
    const tick = (now: number) => {
      const dt = Math.min(50, now - last) / 1000;
      last = now;
      if (!still.current)
        for (const r of runs) {
          const st = r.steps[r.k];
          if (!st) continue;
          if (r.s === 0) mark(st.id, r.l, true);
          r.s += dt * SPEED;
          r.tails.forEach((t, i) => {
            const part = cut(st.pts, Math.max(0, r.s - TAILS[i]!), Math.min(st.n, r.s));
            t.setAttribute("d", part.length > 1 ? pathOf(part) : "");
          });
          if (r.s > st.n + TAILS[0]!) {
            const next = (r.k + 1) % r.steps.length;
            if (r.steps[next]!.id !== st.id) mark(st.id, r.l, false);
            r.k = next;
            r.s = 0;
          }
        }
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => {
      cancelAnimationFrame(raf);
      root.querySelectorAll<HTMLElement>(".hot").forEach((x) => {
        x.classList.remove("hot");
        x.style.removeProperty("--c");
      });
    };
  }, [view]); // eslint-disable-line react-hooks/exhaustive-deps
  const states = traced ? traceStates(traced, plan.on) : null;
  const way = traced ? routeEdges(traced, plan) : null;
  const busy = new Map(view.dots.map((d) => [d.id.split("/")[0]!, d.ink]));
  // Its colour while pointed at, on a traced title's route, or with something moving on it.
  const ink = (e: Edge) => (way?.has(e.id) && traced ? laneOf(traced) : over && (e.from === over || e.to === over) ? e.ink : busy.get(e.id));
  const look = (e: Edge) => (e.off ? "off" : down(e) ? "cut" : way ? (way.has(e.id) ? "lit" : "") : over ? (e.from === over || e.to === over ? "lit" : "") : busy.has(e.id) ? "busy" : "");
  return (
    <div className={`mf-canvas rl ${paused ? "paused" : ""}`} style={{ width: plan.w, height: plan.h }} onMouseLeave={() => setOver(null)}>
      {plan.lanes.map((l) => (
        <div key={l.id} className={`mf-lane ink-${l.id}`} style={{ left: l.x, top: l.y, width: l.w, height: l.h }}>
          <span style={{ left: l.title.x - l.x, top: l.title.y - l.y }}>{BRAND[l.id].name}</span>
        </div>
      ))}
      <svg ref={svg} className="mf-edges" width={plan.w} height={plan.h} viewBox={`0 0 ${plan.w} ${plan.h}`} aria-hidden="true">
        {plan.edges.map((e) => {
          const c = ink(e);
          return <path key={e.id} data-e={e.id} d={pathOf(e.pts)} className={`rl-line ${look(e)} ${c ? "ink-" + c : ""}`} />;
        })}
        {plan.lanes.flatMap((l) => ["t3", "t2", "t1"].map((t) => <path key={l.id + t} data-run={l.id} className={`rl-run ${t} ink-${l.id}`} />))}
      </svg>
      {plan.edges.map((e) => {
        const c = ink(e);
        return (
          <span
            key={e.id}
            data-e={e.id}
            className={`mf-elabel rl-label ${look(e)} ${c ? "ink-" + c : ""}`}
            style={{ left: e.at.x, top: e.at.y, width: e.at.w, textAlign: e.at.align ?? "left" }}
          >
            {e.label}
          </span>
        );
      })}
      {view.dots.map((d) => (
        <LineDots key={d.id} d={{ ...d, d: d.path, both: d.id.includes("-prowlarr/") }} dim={!!traced} />
      ))}
      {COLUMNS.flat().map((id) => {
        const q = plan.pos[id];
        return (
          q && (
            <Node
              key={id}
              n={view.nodes[id]}
              trace={states?.[id]}
              icon={view.nodes[id].apps.map((a) => icons[a.name]).find(Boolean)}
              open={open === id}
              placed={{ ...q, ...NODE }}
              onPick={onPick}
              onOver={() => setOver(id)}
            />
          )
        );
      })}
    </div>
  );
}
