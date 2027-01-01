// A cable on the map; cableRoutes.ts says where it runs. Color by speed (the
// same bands as the rack view), width by speed. Red and dashed when down; how
// it was found is said when it is pointed at (decision 0130). Only a lit cable
// moves (decision 0112). Port labels show when the port is known and there's
// room. Pointing at a cable puts a card with both ends in front of everything;
// clicking it opens the full card (MapTools.tsx).

import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { BaseEdge, EdgeLabelRenderer, useInternalNode, useStore, type EdgeProps, type InternalNode } from "@xyflow/react";
import { tc, tn, tr } from "./i18n";
import { noDataText } from "./status";
import { cablePorts, formatSpeed, midText, portText, type BundleEdge, type LinkEdge, type LinkEdgeData, type MgmtEdge, type UsbEdge, type WifiEdge } from "./edges";
import { bandText, originText, qualityText, rateText, signalColor, signalText } from "./wifi";
import { PortTag } from "./FrontView";
import { Icon } from "./Icons";
import { speedColor, UNKNOWN_SPEED } from "./cables";
import { anchor, exit } from "./cableRoutes";
import type { Box } from "./snap";
import type { DeviceNodeData } from "./DeviceNodeView";

/** A cable's color and width, by speed and state. */
export function look(data: LinkEdgeData) {
  const mbps = data.speedMbps;
  return {
    color: data.down || data.tone === "bad" ? "var(--down)" : data.tone === "warn" || data.partial ? "var(--warn)" : mbps ? speedColor(mbps) : UNKNOWN_SPEED,
    base: mbps >= 25000 ? 5 : mbps >= 10000 ? 4 : mbps >= 2500 ? 3 : mbps >= 1000 ? 2.2 : 1.6,
  };
}

/** What a cable that stands out has around it and running along it. */
const Glow = ({ path, color, width }: { path: string; color: string; width: number }) => <path d={path} className="link-glow" style={{ stroke: color, strokeWidth: width + 7 }} />;
const Flow = ({ path, width }: { path: string; width: number }) => <path d={path} className="link-flow" style={{ strokeWidth: Math.max(1.2, width - 1.4) }} />;
const LIT = 1.2; // wider by this
const DOWN = "6 5";

export function LinkEdgeView({ id, source, target, data, selected }: EdgeProps<LinkEdge>) {
  const s = useInternalNode(source);
  const t = useInternalNode(target);
  if (!s || !t || !data?.route) return null;

  const { path, mid, long, la, lb, tightA, tightB, tightMid, miniMid, pa, pb } = data.route;

  const endpoint = (node: InternalNode, id?: string) => {
    const { device, server } = node.data as DeviceNodeData;
    return server?.controller && server.controller.id === id ? server.controller.name : device.name;
  };
  const fast = data.speedMbps >= 10000;
  const { color, base } = look(data);
  const pointed = !!data.pointed;
  const lit = selected || !!data.highlight || pointed;
  const width = base + (lit ? LIT : 0);
  const alone = lit && !data.down && !data.route.bundle; // else its bundle draws it, over itself
  const faint = !!data.faint && !lit;
  const cls = ["link", `link-${data.source}`, faint ? "faint" : "", data.down ? "link-down" : "", data.partial ? "link-partial" : "", data.noData ? "link-nodata" : "", lit ? "link-hl" : ""]
    .filter(Boolean)
    .join(" ");

  const told = selected || pointed || (lit && !data.crowded); // its labels show whatever is near them
  const onMiddle = midText(data, told);
  const label = (text: string, p: { x: number; y: number }, tight?: boolean) =>
    !data.tip && !faint && text && (told || (!tight && long > 70)) ? (
      <div className={`edge-port ${told ? "show" : ""}`} style={{ transform: `translate(-50%, -50%) translate(${p.x}px, ${p.y}px)` }}>
        {text}
      </div>
    ) : null;

  return (
    <>
      {alone && <Glow path={path} color={color} width={width} />}
      <BaseEdge
        id={id}
        path={path}
        className={cls}
        interactionWidth={18}
        style={{ stroke: color, strokeWidth: width, strokeDasharray: data.down ? DOWN : undefined }}
      />
      {alone && <Flow path={path} width={width} />}
      <EdgeLabelRenderer>
        {(pa || pb) && (
          // Over the device, into its sockets.
          <svg className={`edge-plug ${lit ? "lit" : ""} ${faint ? "faint" : ""}`} width="1" height="1" aria-hidden="true">
            {[pa, pb].map((plug, i) => {
              if (!plug) return null;
              // Stroke all branches together so the outline never cuts across their junction.
              const d = plug.lines.map((ps) => `M${ps.map((p) => `${p.x},${p.y}`).join(" L")}`).join(" ");
              const w = Math.min(width, 4.4);
              return (
                <g key={i}>
                  <path d={d} stroke="#0b0f16" strokeOpacity={0.55} strokeWidth={w + 1.4} />
                  <path d={d} style={{ stroke: color }} strokeWidth={w} />
                  <path d={d} stroke="#fff" strokeOpacity={0.35} strokeWidth={w * 0.28} />
                </g>
              );
            })}
            {[pa?.num, pb?.num].map((n, i) => n && !n.tag && (
              <text key={`n${i}`} x={n.x} y={n.y} textAnchor="middle" fontSize={7} fill={n.light ? "#1d232b" : "#e8edf3"}>
                {n.text}
              </text>
            ))}
          </svg>
        )}
        {(pa?.num?.tag || pb?.num?.tag) && (
          <svg className={`edge-plug tags ${lit ? "lit" : ""} ${faint ? "faint" : ""}`} width="1" height="1" aria-hidden="true">
            {[pa?.num, pb?.num].map((n, i) => n?.tag && <PortTag key={i} x={n.x} y={n.y} text={n.text} {...n.tag} />)}
          </svg>
        )}
        {data.tip && (
          <LinkTip data={data} at={mid} color={color} from={data.zoneEnds?.[0] ?? endpoint(s, data.links[0]?.a.device_id)} to={data.zoneEnds?.[1] ?? endpoint(t, data.links[0]?.b.device_id)} />
        )}
        {label(data.aLabel, la, tightA)}
        {label(data.bLabel, lb, tightB)}
        {!data.tip && !faint && onMiddle && (told || (!tightMid && (data.down || data.partial || long > 150))) && (
          <div
            className={`edge-mid ${told ? "show" : ""} ${data.down ? "down" : ""} ${fast ? "fast" : ""} ${miniMid && !told ? "mini" : ""}`}
            style={{ transform: `translate(-50%, -50%) translate(${mid.x}px, ${mid.y}px)`, ["--sc" as string]: color }}
          >
            {miniMid && !told ? "✕" : onMiddle}
          </div>
        )}
      </EdgeLabelRenderer>
    </>
  );
}

const foundBy: Record<string, string> = { lldp: "LLDP", lacp: tr("inferred"), fdb: tr("inferred"), manual: tr("added by hand") };

/** Shared by hover, the cable card and a trace through a collapsed zone. */
export function CablePorts({ links }: Pick<LinkEdgeData, "links">) {
  const { pairs, a, b, unknown } = cablePorts(links);
  const members = (side: typeof a) => (
    <div className="lt-members">
      {side.members.map((m, i) => <div key={i} className={`lt-port${m.down ? " stat-bad" : ""}`}>{m.label}</div>)}
    </div>
  );
  return (
    <>
      {(a.bond || b.bond) && <>
        <span className="lt-dev">{a.bond}</span><span /><span className="lt-dev">{b.bond}</span>
      </>}
      {pairs.map((l) => (
        <div key={l.id} className={`lt-row ${l.status === "down" ? "down" : ""}`}>
          <span className="lt-port">{portText(l.a) || "—"}</span>
          <span className={l.a.interface && l.b.interface ? "lt-join" : undefined} />
          <span className="lt-port">{portText(l.b) || "—"}</span>
        </div>
      ))}
      {unknown && <>
        <span className="lt-foot" style={{ gridColumn: "1 / -1" }}>{tr("Port pairing unknown")}</span>
        {(a.members.length > 0 || b.members.length > 0) && <>{members(a)}<span />{members(b)}</>}
      </>}
    </>
  );
}

/** Both ends of a cable: above the devices, the same size at any zoom, and
 * kept inside the map. It sits above the cable's middle, or below it when
 * there's no room (the search box and buttons float over the top). */
function LinkTip({ data, at, color, from, to }: { data: LinkEdgeData; at: { x: number; y: number }; color: string; from: string; to: string }) {
  if (data.fold) return null;
  const state = data.down ? tc("status", "down") : [formatSpeed(data.speedMbps), data.partial ? tr("{n} of {all} cables down", { n: data.downs, all: data.links.length }) : "", noDataText({ no_data: data.noData })].filter(Boolean).join(" · ");
  return (
    <Tip at={at} color={color}>
      <div className="lt-ends">
        <span className="lt-dev">{from}</span>
        <span />
        <span className="lt-dev">{to}</span>
        <CablePorts links={data.links} />
      </div>
      <div className="lt-foot">{[state, foundBy[data.source]].filter(Boolean).join(" · ")}</div>
    </Tip>
  );
}

/** Cables that run together, as one with a branch to each device. It lies over them; the ones that stand out are drawn
 * over it again, all the way from the port to the device. */
export function BundleEdgeView({ data }: EdgeProps<BundleEdge>) {
  if (!data) return null;
  const { route, lit, faint, rows } = data;
  return (
    <>
      <g className={`bundle ${lit.length === 0 ? (faint ? "faint" : "") : lit.length < route.ids.length ? "part" : ""}`}>
        <path d={route.path} className="bundle-rim" />
        <path d={route.path} className="bundle-fill" />
        <path d={route.path} className="bundle-core" />
      </g>
      <path d={route.path} className="react-flow__edge-interaction" fill="none" strokeOpacity={0} strokeWidth={18} />
      {lit.map((e) => {
        const { color, base } = look(e.data!);
        const on = !!e.data!.highlight || !!e.data!.pointed; // else only part of what the map points out
        const d = e.data!.route!.path;
        const width = base + (on ? LIT : 0);
        return (
          <g key={e.id} className="bundle-lit">
            {on && !e.data!.down && <Glow path={d} color={color} width={width} />}
            <path d={d} fill="none" style={{ stroke: color, strokeWidth: width, strokeDasharray: e.data!.down ? DOWN : undefined }} />
            {on && !e.data!.down && <Flow path={d} width={width} />}
          </g>
        );
      })}
      <EdgeLabelRenderer>
        {route.chip && !rows && !faint && lit.length === 0 && (
          <div className="edge-chip" style={{ transform: `translate(-50%, -50%) translate(${route.chip.x}px, ${route.chip.y}px)` }}>
            {tn(route.ids.length, "{n} cable", "{n} cables")}
          </div>
        )}
        {rows && route.at && (
          <Tip at={route.at} color="var(--bundle-core)">
            <div className="lt-list">
              {rows.map((r, i) => (
                <div key={i} className={r.down ? "down" : ""} style={{ ["--sc" as string]: r.color }}>
                  <span className="lt-port">{r.port || "—"}</span>
                  <span className="lt-join" />
                  <span>{r.name}</span>
                </div>
              ))}
            </div>
          </Tip>
        )}
      </EdgeLabelRenderer>
    </>
  );
}

/** open: it can be used (a clicked cable's card), not only read. */
export function Tip({ at, color, open, children }: { at: { x: number; y: number }; color: string; open?: boolean; children: ReactNode }) {
  const [tx, ty, zoom] = useStore((s) => s.transform);
  const mapW = useStore((s) => s.width);
  const mapH = useStore((s) => s.height);
  const ref = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  useLayoutEffect(() => {
    const el = ref.current;
    if (el && (el.offsetWidth !== size.w || el.offsetHeight !== size.h)) setSize({ w: el.offsetWidth, h: el.offsetHeight });
  }); // measured after every draw: what is in it can unfold
  // In screen pixels from the map's corner.
  const x = at.x * zoom + tx;
  const y = at.y * zoom + ty;
  const above = y - size.h - 14;
  // Clear of what is over the top and the bottom of the map, for one that has to be used.
  const map = open ? ref.current?.closest(".map") : undefined;
  const mapTop = map?.getBoundingClientRect().top ?? 0;
  const bar = map?.querySelector(".map-title")?.getBoundingClientRect();
  const feed = map?.querySelector(".feed.closed")?.getBoundingClientRect();
  const roof = bar ? bar.bottom - mapTop + 10 : 80;
  const floor = feed ? feed.top - mapTop : mapH;
  const within = (v: number, max: number) => Math.max(8, Math.min(v, max - 8));
  const left = within(x - size.w / 2, mapW - size.w);
  const top = Math.max(open ? roof : 8, within(above < roof ? y + 14 : above, floor - size.h));
  return (
    <div
      ref={ref}
      className={`link-tip ${open ? "open nopan nodrag nowheel" : ""}`}
      style={{ transform: `translate(${at.x}px, ${at.y}px) scale(${1 / zoom}) translate(${left - x}px, ${top - y}px)`, ["--sc" as string]: color }}
    >
      {children}
    </div>
  );
}

/** Where an edge between two nodes leaves each one's border. */
function ends(s: InternalNode, t: InternalNode) {
  const box = (n: InternalNode): Box => ({
    x: n.internals.positionAbsolute.x + ((n.data as DeviceNodeData).frontX ?? 0),
    y: n.internals.positionAbsolute.y,
    w: (n.data as DeviceNodeData).front?.w ?? n.measured.width ?? 160,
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
        className={`wifi ${lit ? "hl" : ""} ${data.quiet ? "quiet" : ""} ${data.faint && !lit ? "faint" : ""}`}
        interactionWidth={data.quiet ? 8 : 18}
        style={{ stroke: color, strokeWidth: lit ? 3.6 : data.quiet ? 1.8 : 2.6 }}
      />
      <EdgeLabelRenderer>
        {data.pointed ? (
          <Tip at={mid} color={color}>
            <div className="lt-ends">
              <span className="lt-dev">{w.ap_name}</span>
              <span />
              <span className="lt-dev">{w.device_name}</span>
            </div>
            <div className="lt-foot">
              {[tr("Wi-Fi"), bandText(w), w.channel ? tr("channel {n}", { n: w.channel }) : ""].filter((x, i) => x && !(i === 1 && x === tr("Wi-Fi"))).join(" · ")}
            </div>
            <div className="lt-foot">
              {[w.signal_dbm ? `${signalText(w)} (${qualityText(w.quality)})` : "", originText(w), rateText(w)].filter(Boolean).join(" · ") || tr("signal not reported")}
            </div>
          </Tip>
        ) : (data.quiet || data.faint) && !lit ? null : (
          <div className={`edge-wifi ${lit ? "show" : ""}`} style={{ transform: `translate(-50%, -50%) translate(${mid.x}px, ${mid.y}px)`, ["--sc" as string]: color }}>
            <Icon name="wifi" size={11} />
            {bandText(w)}
            {lit && w.signal_dbm ? ` · ${signalText(w)}` : ""}
          </div>
        )}
      </EdgeLabelRenderer>
    </>
  );
}

/** A device plugged in over USB: a straight dashed line that says so. */
export function UsbEdgeView({ id, source, target, data }: EdgeProps<UsbEdge>) {
  const s = useInternalNode(source);
  const t = useInternalNode(target);
  if (!s || !t || !data || s.hidden || t.hidden) return null;
  const { a, b } = ends(s, t);
  const lit = !!data.highlight || !!data.pointed;
  return (
    <>
      <BaseEdge id={id} path={`M ${a.x},${a.y} L ${b.x},${b.y}`} className={`usb ${lit ? "hl" : ""} ${data.faint && !lit ? "faint" : ""}`} interactionWidth={14} />
      {(!data.faint || lit) && (
        <EdgeLabelRenderer>
          <div className={`edge-usb ${lit ? "show" : ""}`} style={{ transform: `translate(-50%, -50%) translate(${(a.x + b.x) / 2}px, ${(a.y + b.y) / 2}px)` }}>
            {tr("USB")}
          </div>
        </EdgeLabelRenderer>
      )}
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
      <BaseEdge id={id} path={`M ${a.x},${a.y} L ${b.x},${b.y}`} className={`mgmt ${data.down ? "down" : ""} ${data.highlight ? "hl" : ""} ${data.faint ? "faint" : ""}`} interactionWidth={10} />
      <EdgeLabelRenderer>
        <div className="edge-mgmt" style={{ transform: `translate(-50%, -50%) translate(${mid.x}px, ${mid.y}px)` }}>
          {data.kind}
        </div>
      </EdgeLabelRenderer>
    </>
  );
}
