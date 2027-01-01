import { Artwork } from "./faces/SocketArt";
// The hardware front of a router or switch on the map (front.ts, decision
// 0120), as one SVG: sharp at any zoom. The cables' last stretch into their
// sockets is drawn by the cables (LinkEdgeView.tsx).
import { createContext, memo, useContext, useMemo } from "react";
import type { Front, FrontPort } from "./front";
import { GearPanel } from "./GearPanel";
import { plugColors } from "./panelFront";
import { t } from "./i18n";

/** The sockets whose number a cable from above covers ("device port", one to a line): the cable says it below instead. */
export const CoveredPorts = createContext("");

/** Shared by every front on the map; drawn once. */
export function FrontDefs() {
  return (
    <svg width="0" height="0" style={{ position: "absolute" }} aria-hidden="true">
      <defs>
        <linearGradient id="hw-glass" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#0b1a33" />
          <stop offset="1" stopColor="#12386e" />
        </linearGradient>
      </defs>
    </svg>
  );
}

const n1 = (n: number) => Math.round(n * 10) / 10;
const rect = (x: number, y: number, w: number, h: number) => `M${n1(x)},${n1(y)}h${n1(w)}v${n1(h)}h${n1(-w)}z`;

/** All sockets of a front as a few shapes, one to a color: a map can have many hundred sockets. */
function socketPaths(ports: FrontPort[]) {
  let [frames, holes, pins, cages, shine, off, on, act, poe] = ["", "", "", "", "", "", "", "", ""];
  const plugs = new Map<string, string>();
  for (const p of ports) {
    const { x, w, h } = p;
    const i = Math.min(1.2, w * 0.11); // the metal around the opening
    const X = (k: number) => n1(x + w * k);
    const Y = (n: number) => n1(p.y + (p.flip ? h - n : n)); // upside down in a lower row
    frames += rect(x, p.y, w, h);
    let plug = "";
    if (p.sfp) {
      holes += rect(x + i, p.y + i, w - 2 * i, h - 2 * i);
      if (p.color) {
        cages += rect(x + i + 0.8, p.y + i + 0.8, w - 2 * i - 1.6, h - 2 * i - 1.6);
        plug = rect(x + w * 0.24, p.y + h * 0.26, w * 0.52, h * 0.48);
      }
    } else {
      holes += `M${n1(x + i)},${Y(i)}H${n1(x + w - i)}V${Y(h * 0.68)}H${X(0.74)}V${Y(h - i)}H${X(0.26)}V${Y(h * 0.68)}H${n1(x + i)}Z`;
      if (p.color) plug = `M${X(0.17)},${Y(h * 0.24)}H${X(0.83)}V${Y(h * 0.72)}H${X(0.7)}V${Y(h - i)}H${X(0.3)}V${Y(h * 0.72)}H${X(0.17)}Z`;
      else if (w > 8) for (const k of [0.32, 0.41, 0.5, 0.59, 0.68]) pins += `M${X(k)},${Y(i + 0.4)}V${Y(h * 0.36)}`;
    }
    if (p.color) {
      plugs.set(p.color, (plugs.get(p.color) ?? "") + plug);
      shine += rect(x + w * 0.27, p.y + h * 0.3, w * 0.1, h * 0.38);
    }
    const led = Math.max(1.6, w * 0.17);
    const ly = p.flip ? p.y + h - 0.5 - led * 0.75 : p.y + 0.5;
    const left = rect(x + 0.5, ly, led, led * 0.75);
    const right = rect(x + w - 0.5 - led, ly, led, led * 0.75);
    if (p.color) on += left;
    else off += left;
    if (p.sfp) continue;
    if (p.poe) poe += right;
    else if (p.color) act += right;
    else off += right;
  }
  return { frames, holes, pins, cages, shine, off, on, act, poe, plugs: [...plugs] };
}

const Sockets = memo(function Sockets({ ports }: { ports: FrontPort[] }) {
  const s = useMemo(() => socketPaths(ports), [ports]);
  return (
    <>
      <path d={s.frames} fill="#a9b1bb" stroke="#20262e" strokeWidth={0.45} />
      <path d={s.holes} fill="#07090c" />
      <path d={s.pins} stroke="#d2ab4e" strokeWidth={0.6} />
      <path d={s.cages} fill="#8d96a1" />
      {s.plugs.map(([color, d]) => (
        <path key={color} d={d} style={{ fill: color }} />
      ))}
      <path d={s.shine} fill="#fff" opacity={0.4} />
      <path d={s.off} fill="#3a424d" />
      <path d={s.on} fill="#35e07f" />
      <path d={s.act} fill="#f2b13c" />
      <path d={s.poe} fill="#ff9a2e" />
      {ports.map((p, i) => (
        <rect key={i} x={p.x} y={p.y} width={p.w} height={p.h} fill="none" pointerEvents="all">
          <title>{p.title}</title>
        </rect>
      ))}
    </>
  );
});

const TagShape = ({ x, y, w, h, size, text }: { x: number; y: number; w: number; h: number; size: number; text: string }) => (
  <g className="np-tag">
    <rect x={n1(x - w / 2)} y={n1(y - h / 2)} width={n1(w)} height={n1(h)} rx={1.6} />
    <text x={n1(x)} y={n1(y)} fontSize={n1(size)}>
      {text}
    </text>
  </g>
);

/** The number of a port with a cable on a drawn panel, here and once more over its cable (LinkEdgeView.tsx). */
export const PortTag = memo(TagShape);

/** A model's real front, less what a map has no use for. */
const PanelView = memo(function PanelView({ front: f }: { front: Front }) {
  const { face, k, x, y, labels, plain } = f.panel!;
  const plugs = useMemo(() => plugColors(face.live), [face]);
  const [w, h] = [face.size[0] * k, face.size[1] * k];
  return (
    <div className="node-front node-panel" style={{ height: f.h }} role="img" aria-label={t("Its front: {n} of {all} ports in use", { n: f.up, all: f.ports.length })}>
      <div className="np-at" style={{ left: x - 1, top: y }}>
        <GearPanel gear={face.gear} lib={face.lib} parts={face.parts} live={face.live} plugs={plugs} itemId={0} w={w} h={h} plain={plain} />
      </div>
      <svg className="np-labels" width={f.w} height={f.h} aria-hidden="true">
        {labels.map((l, i) => {
          const [cx, cy] = [n1(l.x + l.w / 2), n1(l.y + l.h / 2)];
          if (l.look === "tag") return <PortTag key={i} x={cx} y={cy} w={l.w} h={l.h} size={l.size} text={l.text} />;
          const dark = l.look === "in" || !f.light;
          return (
            <g key={i} className={`np-${l.look} ${dark ? "on-dark" : ""}`}>
              {l.look === "mgmt" && <rect x={n1(l.spot!.x - 1)} y={n1(l.spot!.y - 1)} width={n1(l.spot!.w + 2)} height={n1(l.spot!.h + 2)} rx={2} />}
              <text x={cx} y={cy} fontSize={n1(l.size)} transform={l.turn ? `rotate(90 ${cx} ${cy})` : undefined}>
                {l.text}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
});

export function FrontView(p: { id: string; front: Front }) {
  const { artwork, w, h } = p.front;
  if (artwork) return <div className="node-front node-artwork" style={{width:w,height:h}}><Artwork {...artwork} compact={!artwork.plan.showContacts} /></div>;
  return p.front.panel ? <PanelView front={p.front} /> : <SimpleFront {...p} />;
}

function SimpleFront({ id, front: f }: { id: string; front: Front }) {
  const covered = useContext(CoveredPorts).split("\n");
  const ink = f.light ? "#1d232b" : "#e8edf3";
  return (
    <div className={`node-front fin-${f.finish} ${f.rack ? "rack" : "desk"}`} style={{ height: f.h }}>
      <svg width={f.w} height={f.h} viewBox={`0 0 ${f.w} ${f.h}`} role="img" aria-label={t("Its front: {n} of {all} ports in use", { n: f.up, all: f.ports.length })}>
        {f.rack &&
          [0, f.w - 14].map((x) => (
            <g key={x}>
              <rect x={x} width={14} height={f.h} fill="#000" opacity={0.14} />
              <path d={x === 0 ? `M14,0 V${f.h}` : `M${x},0 V${f.h}`} stroke="#000" strokeOpacity={0.3} strokeWidth={0.8} />
              {[10, f.h - 10].map((y) => (
                <g key={y}>
                  <circle cx={x + 7} cy={y} r={3} fill="#59616b" stroke="#23282f" strokeWidth={0.6} />
                  <path d={`M${x + 5.2},${y} h3.6 M${x + 7},${y - 1.8} v3.6`} stroke="#1c2026" strokeWidth={0.8} />
                </g>
              ))}
            </g>
          ))}
        {f.screen && (
          <g transform={`translate(${(f.rack ? 14 : 0) + 8} ${f.h / 2 - 12})`}>
            <rect width={24} height={24} rx={3.5} fill="url(#hw-glass)" stroke="#05080d" />
            <circle cx={12} cy={12} r={5.5} fill="#4da3ff" opacity={0.25} />
            <circle cx={12} cy={12} r={2.6} fill="#5fb0ff" />
          </g>
        )}
        <Sockets ports={f.ports} />
        {/* Zoomed out they can't be read, and aren't drawn (styles.css). */}
        <g className="nums" textAnchor="middle" fill={ink}>
          {f.ports.map(
            (p, i) =>
              p.num &&
              !covered.includes(`${id} ${p.name}`) && (
                <text key={i} x={n1(p.x + p.w / 2)} y={n1(p.y - 1.6)} fontSize={Math.min(7, (p.w * 1.75) / p.num.length)}>
                  {p.num}
                </text>
              ),
          )}
        </g>
      </svg>
    </div>
  );
}
