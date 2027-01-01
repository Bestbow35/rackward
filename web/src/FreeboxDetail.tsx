import type { ReactNode } from "react";
import { tr } from "./i18n";

// Original Freebox Server Pop (FBXGW8-R1), viewed level with the shelf.
// The display is on top. Rear elevations measured from the 2020 model:
// https://www.01net.com/app/uploads/2020/08/Freebox-pop-server-connect.jpg
export const popSize = { width: 161, height: 40 };
export const popEthernet = [
  { key: "Port1", x: 73, label: "1G+POWER" },
  { key: "Port2", x: 90.5, label: "1G" },
  { key: "Port3", x: 108, label: "2.5G" },
];
export const popJack = { width: 14.8, height: 11.6, top: 23.6 };

function Shell({ rear }: { rear: boolean }) {
  return <>
    <path d="M2 32H159Q155 39.7 116 39.7H45Q6 39.7 2 32Z" fill="#22252a" stroke="#11141a" strokeWidth=".45" />
    <path d="M.8 1.1Q.8.4 1.6.4H159.4Q160.2.4 160.2 1.1L160.7 32.4Q159.8 35 135 37H26Q1.2 35 .3 32.4Z"
      fill="#f3f4f6" stroke="#9fa5ad" strokeWidth=".55" />
    <path d="M1.3 1H159.7" stroke="#fff" strokeWidth=".5" />
    <path d="M.8 32.4Q3 34.8 26 36.3H135Q158 34.8 160.2 32.4" fill="none" stroke="#d3d7dd" strokeWidth=".85" />
    {!rear && <circle cx="80.5" cy="19.7" r="1.45" fill="#fff" stroke="#c0c6ce" strokeWidth=".38" />}
  </>;
}

function PhoneJack({ x, dsl }: { x: number; dsl?: boolean }) {
  return <g transform={`translate(${x} 23.1)`}>
    {dsl && <rect x="-6.6" y="-3.3" width="13.2" height="3" rx=".35" fill="#dfaba6" />}
    <text y="-.98" fill={dsl ? "#311f21" : "#f4f6fb"}>{dsl ? "DSL" : "TEL"}</text>
    <rect x="-6.4" width="12.8" height="14.6" rx=".65" fill="#16181d" stroke="#666b74" strokeWidth=".32" />
    <path d="M-5.8.4H5.8V8.6H3.2V11.9H-3.2V8.6H-5.8Z" fill="#07090c" />
    {[-2.25, -.75, .75, 2.25].map(a =>
      <path key={a} d={`M${a} .8l.35 3.8`} stroke="#b09a73" strokeWidth=".52" />
    )}
    <path d="M-5.9 12H5.9V14H-5.9Z" fill="#36393f" />
  </g>;
}

function Ethernet() {
  return <>
    <text x="99.4" y="19.6">ETHERNET</text>
    <path d="M81 21.3H87.9M93 21.3H104.1M99.4 21.3V20" fill="none" stroke="#cdd2db" strokeWidth=".28" />
    {popEthernet.map(({ key, x, label }, i) =>
      <g key={key} transform={`translate(${x} ${popJack.top})`}>
        {i === 0 && <rect x="-7.4" y="-3.8" width="14.8" height="3.1" rx=".25" fill="#c6cf82" />}
        <text y="-1.45" fill={i ? "#f5f6fa" : "#22251b"} fontSize={i ? 2.55 : 2.24}>{label}</text>
        <rect x={-popJack.width / 2} width={popJack.width} height={popJack.height} rx=".3" fill="#292c32" stroke="#101115" strokeWidth=".55" />
        <path d="M-7 .2H7V7.9H4.4V9.8H3V11.4H-3V9.8H-4.4V7.9H-7Z" fill="#080a0d" />
        {Array.from({ length: 8 }, (_, j) =>
          <path key={j} d={`M${j * 1.12 - 4.12} .6l.42 2.3`} stroke="#cab787" strokeWidth=".48" />
        )}
        <rect x="4.25" y="8.75" width="3" height="2.55" rx=".35" fill="#33423b" stroke="#14181c" strokeWidth=".35" />
      </g>
    )}
  </>;
}

function Rear() {
  return <g textAnchor="middle" fill="#f4f6fb" fontFamily="Arial, sans-serif" fontSize="2.55" fontWeight="500">
    <path d="M22 36.8Q24 36.8 24.2 34L25.3 14Q25.8 7.3 32.2 7.3H128.8Q135.2 7.3 135.7 14L136.8 34Q137 36.8 139 36.8"
      fill="#ced1d6" />
    <path d="M24 37Q25.6 37 25.8 34.7L27 14Q27.4 8.7 32.6 8.7H128.4Q133.6 8.7 134 14L135.2 34.7Q135.4 37 137 37L126 39.3H35Z"
      fill="#2c2e34" stroke="#141519" strokeWidth=".48" />
    {Array.from({ length: 10 }, (_, j) => [33.7 + 4.22 * j, 127.3 - 4.22 * j].map(x =>
      <rect key={x} x={x - 1} y="9.5" width="2" height="7.5" rx=".86" fill="#101217" stroke="#464950" strokeWidth=".22" />
    ))}
    <rect x="75.55" y="13.3" width="9.9" height="3.8" rx="1.7" fill="#0c0d10" stroke="#d1d1c9" strokeWidth=".42" />
    <path d="M76.8 15.2H84.2" stroke="#bdbbbc" strokeWidth=".65" />
    <text x="80.5" y="19.6">ALIM</text>
    <PhoneJack x={35.1} dsl />
    <text x="53" y="19.6">FIBRE</text>
    <rect x="44.6" y="21.4" width="16.8" height="11.6" rx=".6" fill="#a2a7af" stroke="#15161b" strokeWidth=".55" />
    <path d="M45.4 22.2H60.6V32H45.4Z" fill="#14171a" />
    <path d="M45.4 28H60.6V32H45.4Z" fill="#626975" />
    <path d="M45.3 25V31.5H60.7V25M48 30H58M50 21.4V20.8H56V21.4" fill="none" stroke="#e1e3e7" strokeWidth=".6" />
    <path d="M48 23H58V24H48Z" fill="#757b84" />
    <Ethernet />
    <PhoneJack x={126.3} />
    <path d="M149.1 22.4L154.5 22V28.5L149.1 29.1Z" fill="#161b21" stroke="#aab1b9" strokeWidth=".4" />
    <path d="M149.2 26.9L153.7 26.5" stroke="#3667ac" strokeWidth="1.25" />
  </g>;
}

export function FreeboxArt({ rear }: { rear: boolean }) {
  return <><Shell rear={rear} />{rear && <Rear />}</>;
}

type Props = { rear: boolean; socket: (key: string) => ReactNode };

export function FreeboxDetail({ rear, socket }: Props) {
  const { width, height } = popSize;
  return <span className="pop-detail">
    <svg viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" role="img"
      aria-label={`Freebox Server Pop · ${rear ? tr("Rear") : tr("Front")} · Ø ${width} × ${height} mm`}>
      <FreeboxArt rear={rear} />
    </svg>
    {rear && popEthernet.map(({ key, x }) =>
      <span className="pop-detail-port" key={key} style={{
        left: `${100 * (x - popJack.width / 2) / width}%`, top: `${100 * popJack.top / height}%`,
        width: `${100 * popJack.width / width}%`, height: `${100 * popJack.height / height}%`,
      }}>
        {socket(key)}
      </span>
    )}
  </span>;
}
