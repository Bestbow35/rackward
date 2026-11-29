// A straight "floating" edge: it runs between the two node boxes' borders
// (whatever side faces the other node); cableRoutes.ts says exactly where.
// Color by speed (the same bands as the rack view), width by speed, line by
// evidence: solid = LLDP, dashed = inferred (LACP / MAC table), dotted =
// manual. Red, dashed and still when down. Every other link moves: a "traffic"
// dash runs along solid ones, and dashed and dotted ones march, so the style
// still shows. Port labels show only when the port is known. Pointing at a
// cable (or clicking or tapping it) puts a card with both ends in front of
// everything.

import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { BaseEdge, EdgeLabelRenderer, useInternalNode, useStore, type EdgeProps, type InternalNode } from "@xyflow/react";
import { formatSpeed, midText, type LinkEdge, type LinkEdgeData, type MgmtEdge, type WifiEdge } from "./edges";
import { bandText, rateText, signalColor } from "./wifi";
import { Icon } from "./Icons";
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
  const state = data.down ? "down" : [formatSpeed(data.speedMbps), data.partial ? "some members down" : ""].filter(Boolean).join(" · ");
  return (
    <Tip at={at} color={color} changed={data}>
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
    </Tip>
  );
}

function Tip({ at, color, changed, children }: { at: { x: number; y: number }; color: string; changed: unknown; children: ReactNode }) {
  const [tx, ty, zoom] = useStore((s) => s.transform);
  const mapW = useStore((s) => s.width);
  const mapH = useStore((s) => s.height);
  const ref = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  useLayoutEffect(() => {
    const el = ref.current;
    if (el && (el.offsetWidth !== size.w || el.offsetHeight !== size.h)) setSize({ w: el.offsetWidth, h: el.offsetHeight });
  }, [changed, size]);
  // In screen pixels from the map's corner.
  const x = at.x * zoom + tx;
  const y = at.y * zoom + ty;
  const above = y - size.h - 14;
  const within = (v: number, max: number) => Math.max(8, Math.min(v, max - 8));
  const left = within(x - size.w / 2, mapW - size.w);
  const top = within(above < 80 ? y + 14 : above, mapH - size.h);
  return (
    <div
      ref={ref}
      className="link-tip"
      style={{ transform: `translate(${at.x}px, ${at.y}px) scale(${1 / zoom}) translate(${left - x}px, ${top - y}px)`, ["--sc" as string]: color }}
    >
      {children}
    </div>
  );
}

/** Where an edge between two nodes leaves each one's border. */
function ends(s: InternalNode, t: InternalNode) {
  const box = (n: InternalNode): Box => ({
    x: n.internals.positionAbsolute.x,
    y: n.internals.positionAbsolute.y,
    w: n.measured.width ?? 160,
    h: n.measured.height ?? 36,
  });
  const sb = box(s);
  const tb = box(t);
  const sc = anchor(sb);
  const tc = anchor(tb);
  return { a: exit(sb, sc, tc), b: exit(tb, tc, sc) };
}

/** A Wi-Fi connection: a dotted arc, so it's never mistaken for a cable, in
 * the color of its signal, with the band on it. */
export function WifiEdgeView({ id, source, target, data }: EdgeProps<WifiEdge>) {
  const s = useInternalNode(source);
  const t = useInternalNode(target);
  if (!s || !t || !data || s.hidden || t.hidden) return null;
  const { a, b } = ends(s, t);
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  const long = Math.hypot(dx, dy) || 1;
  const bow = Math.min(60, long * 0.14);
  // The arc bows upwards (to one side when it runs straight up or down).
  const side = dx > 0 ? -1 : 1;
  const c = { x: (a.x + b.x) / 2 - (dy / long) * bow * side, y: (a.y + b.y) / 2 + (dx / long) * bow * side };
  const mid = { x: (a.x + 2 * c.x + b.x) / 4, y: (a.y + 2 * c.y + b.y) / 4 };
  const w = data.wifi;
  const color = signalColor(w.quality);
  const lit = !!data.highlight || !!data.pointed;
  return (
    <>
      <BaseEdge
        id={id}
        path={`M ${a.x},${a.y} Q ${c.x},${c.y} ${b.x},${b.y}`}
        className={`wifi ${lit ? "hl" : ""} ${data.quiet ? "quiet" : ""}`}
        interactionWidth={data.quiet ? 8 : 18}
        style={{ stroke: color, strokeWidth: lit ? 3.6 : data.quiet ? 1.8 : 2.6 }}
      />
      <EdgeLabelRenderer>
        {data.pointed ? (
          <Tip at={mid} color={color} changed={w}>
            <div className="lt-ends">
              <span className="lt-dev">{w.ap_name}</span>
              <span />
              <span className="lt-dev">{w.device_name}</span>
            </div>
            <div className="lt-foot">
              {["Wi-Fi", bandText(w), w.channel ? `channel ${w.channel}` : ""].filter((x, i) => x && !(i === 1 && x === "Wi-Fi")).join(" · ")}
            </div>
            <div className="lt-foot">
              {w.signal_dbm} dBm ({w.quality}){rateText(w) && ` · ${rateText(w)}`}
            </div>
          </Tip>
        ) : data.quiet && !lit ? null : (
          <div className={`edge-wifi ${lit ? "show" : ""}`} style={{ transform: `translate(-50%, -50%) translate(${mid.x}px, ${mid.y}px)`, ["--sc" as string]: color }}>
            <Icon name="wifi" size={11} />
            {bandText(w)}
            {lit && ` · ${w.signal_dbm} dBm`}
          </div>
        )}
      </EdgeLabelRenderer>
    </>
  );
}

/** A dotted tether from a management controller to its server. */
export function MgmtEdgeView({ id, source, target, data }: EdgeProps<MgmtEdge>) {
  const s = useInternalNode(source);
  const t = useInternalNode(target);
  if (!s || !t || !data) return null;
  const { a, b } = ends(s, t);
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
