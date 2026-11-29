// A straight "floating" edge: it runs between the two node boxes' borders
// (whatever side faces the other node); cableRoutes.ts says exactly where.
// Color by speed (the same bands as the rack view), width by speed, line by
// evidence: solid = LLDP, dashed = inferred (LACP / MAC table), dotted =
// manual. Red, dashed and still when down. Every other link moves: a "traffic"
// dash runs along solid ones, and dashed and dotted ones march, so the style
// still shows. Port labels show only when the port is known. Pointing at a
// cable (or clicking or tapping it) puts a card with both ends in front of
// everything.

import { useLayoutEffect, useRef, useState } from "react";
import { BaseEdge, EdgeLabelRenderer, useInternalNode, useStore, type EdgeProps } from "@xyflow/react";
import { formatSpeed, midText, type LinkEdge, type LinkEdgeData, type MgmtEdge } from "./edges";
import { speedColor, UNKNOWN_SPEED } from "./cables";
import { anchor, exit } from "./cableRoutes";
import type { Box } from "./snap";
import type { DeviceNodeData } from "./DeviceNodeView";

const dash: Record<string, string | undefined> = {
  lldp: undefined,
  lacp: "8 5",
  fdb: "8 5",
  manual: "1.5 5",
};

export function LinkEdgeView({ id, source, target, data, selected }: EdgeProps<LinkEdge>) {
  const s = useInternalNode(source);
  const t = useInternalNode(target);
  if (!s || !t || !data?.route) return null;

  const { a, b, la, lb } = data.route;
  const path = `M ${a.x},${a.y} L ${b.x},${b.y}`;

  const fast = data.speedMbps >= 10000;
  const mbps = data.speedMbps;
  const base = mbps >= 25000 ? 5 : mbps >= 10000 ? 4 : mbps >= 2500 ? 3 : mbps >= 1000 ? 2.2 : 1.6;
  const pointed = !!data.pointed;
  const lit = selected || !!data.highlight || pointed;
  const width = base + (lit ? 1.2 : 0);
  const color = data.down ? "var(--down)" : data.partial ? "var(--warn)" : mbps ? speedColor(mbps) : UNKNOWN_SPEED;
  const march = !data.down && !!dash[data.source];
  const cls = ["link", `link-${data.source}`, march ? "link-march" : "", data.down ? "link-down" : "", data.partial ? "link-partial" : "", lit ? "link-hl" : ""]
    .filter(Boolean)
    .join(" ");

  const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
  const onMiddle = midText(data, lit);

  return (
    <>
      {lit && !data.down && <path d={path} className="link-glow" style={{ stroke: color, strokeWidth: width + 7 }} />}
      <BaseEdge
        id={id}
        path={path}
        className={cls}
        interactionWidth={18}
        style={{
          stroke: color,
          strokeWidth: width,
          strokeDasharray: data.down ? "6 5" : dash[data.source],
          strokeLinecap: data.source === "manual" ? "round" : "butt",
        }}
      />
      {!data.down && (lit || !march) && <path d={path} className={`link-flow ${lit ? "lit" : ""}`} style={{ strokeWidth: Math.max(1.2, width - 1.4) }} />}
      <EdgeLabelRenderer>
        {pointed && (
          <LinkTip data={data} at={mid} color={color} from={(s.data as DeviceNodeData).device.name} to={(t.data as DeviceNodeData).device.name} />
        )}
        {!pointed && data.aLabel && (lit || Math.hypot(b.x - a.x, b.y - a.y) > 70) && (
          <div className={`edge-port ${lit ? "show" : ""}`} style={{ transform: `translate(-50%, -50%) translate(${la.x}px, ${la.y}px)` }}>
            {data.aLabel}
          </div>
        )}
        {!pointed && data.bLabel && (lit || Math.hypot(b.x - a.x, b.y - a.y) > 70) && (
          <div className={`edge-port ${lit ? "show" : ""}`} style={{ transform: `translate(-50%, -50%) translate(${lb.x}px, ${lb.y}px)` }}>
            {data.bLabel}
          </div>
        )}
        {!pointed && onMiddle && (lit || data.down || Math.hypot(b.x - a.x, b.y - a.y) > 150) && (
          <div
            className={`edge-mid ${data.down ? "down" : ""} ${fast ? "fast" : ""}`}
            style={{ transform: `translate(-50%, -50%) translate(${mid.x}px, ${mid.y}px)`, ["--sc" as string]: color }}
          >
            {onMiddle}
          </div>
        )}
      </EdgeLabelRenderer>
    </>
  );
}

const foundBy: Record<string, string> = { lldp: "LLDP", lacp: "inferred", fdb: "inferred", manual: "added by hand" };

/** Both ends of a cable: above the devices, the same size at any zoom, and
 * kept inside the map. It sits above the cable's middle, or below it when
 * there's no room (the search box and buttons float over the top). */
function LinkTip({ data, at, color, from, to }: { data: LinkEdgeData; at: { x: number; y: number }; color: string; from: string; to: string }) {
  const [tx, ty, zoom] = useStore((s) => s.transform);
  const mapW = useStore((s) => s.width);
  const mapH = useStore((s) => s.height);
  const ref = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  useLayoutEffect(() => {
    const el = ref.current;
    if (el && (el.offsetWidth !== size.w || el.offsetHeight !== size.h)) setSize({ w: el.offsetWidth, h: el.offsetHeight });
  }, [data, size]);
  // In screen pixels from the map's corner.
  const x = at.x * zoom + tx;
  const y = at.y * zoom + ty;
  const above = y - size.h - 14;
  const within = (v: number, max: number) => Math.max(8, Math.min(v, max - 8));
  const left = within(x - size.w / 2, mapW - size.w);
  const top = within(above < 80 ? y + 14 : above, mapH - size.h);
  const state = data.down ? "down" : [formatSpeed(data.speedMbps), data.partial ? "some members down" : ""].filter(Boolean).join(" · ");
  return (
    <div
      ref={ref}
      className="link-tip"
      style={{ transform: `translate(${at.x}px, ${at.y}px) scale(${1 / zoom}) translate(${left - x}px, ${top - y}px)`, ["--sc" as string]: color }}
    >
      <div className="lt-ends">
        <span className="lt-dev">{from}</span>
        <span />
        <span className="lt-dev">{to}</span>
        {data.links.map((l) => (
          <div key={l.id} className="lt-row">
            <span className="lt-port">{l.a.label || l.a.interface || "—"}</span>
            <span className="lt-join" />
            <span className="lt-port">{l.b.label || l.b.interface || "—"}</span>
          </div>
        ))}
      </div>
      <div className="lt-foot">{[state, foundBy[data.source]].filter(Boolean).join(" · ")}</div>
    </div>
  );
}

/** A dotted tether from a management controller to its server. */
export function MgmtEdgeView({ id, source, target, data }: EdgeProps<MgmtEdge>) {
  const s = useInternalNode(source);
  const t = useInternalNode(target);
  if (!s || !t || !data) return null;
  const box = (n: NonNullable<typeof s>): Box => ({
    x: n.internals.positionAbsolute.x,
    y: n.internals.positionAbsolute.y,
    w: n.measured.width ?? 160,
    h: n.measured.height ?? 36,
  });
  const sb = box(s);
  const tb = box(t);
  const sc = anchor(sb);
  const tc = anchor(tb);
  const a = exit(sb, sc, tc);
  const b = exit(tb, tc, sc);
  const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
  return (
    <>
      <BaseEdge id={id} path={`M ${a.x},${a.y} L ${b.x},${b.y}`} className={`mgmt ${data.down ? "down" : ""} ${data.highlight ? "hl" : ""}`} interactionWidth={10} />
      <EdgeLabelRenderer>
        <div className="edge-mgmt" style={{ transform: `translate(-50%, -50%) translate(${mid.x}px, ${mid.y}px)` }}>
          {data.kind}
        </div>
      </EdgeLabelRenderer>
    </>
  );
}
