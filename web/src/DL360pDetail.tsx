import { useId, type ReactNode } from "react";

// HPE c03231393, pp. 7–11. The front is the 8 SFF chassis. Its bays are
// physical landmarks, not a count of the drives present or their health.
const width = 445;
export const gen8Ports = [
  { key: "eno4", x: 45 }, { key: "eno3", x: 68 },
  { key: "eno2", x: 91 }, { key: "eno1", x: 114 },
  { key: "bmc", x: 210 },
] as const;

function Tray({ x, y, number }: { x: number; y: number; number: number }) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <rect width="72" height="15.8" rx="1.5" fill="#141b21" stroke="#74818a" strokeWidth=".6" />
      <rect x="1.5" y="1.5" width="54" height="12.8" rx="1" fill="#45505b" />
      <path d="M3 3h37l4 4.9-4 4.9H3l3-4.9Z" fill="#262f39" stroke="#84909a" strokeWidth=".6" />
      <path d="M9 5h25m-25 3h25m-25 3h25" stroke="#10171e" strokeWidth="1.7" strokeDasharray="2.6 1.4" />
      <circle cx="49" cy="7.9" r="4.3" stroke="#818d96" fill="#222b33" />
      <circle cx="49" cy="7.9" r="1.9" fill="#52616e" />
      <rect x="57" y="1.5" width="13.5" height="12.8" rx="1.2" fill="#353f48" />
      <path d="M68.3 3v9.8" stroke="#9e5341" strokeWidth="1.7" />
      <text x="62" y="10.8" fontSize="8.5" fill="#dbe2e8">{number}</text>
    </g>
  );
}

function Front() {
  return (
    <>
      <rect x=".5" y=".5" width="444" height="43" rx="2.5" fill="#8e9ba5" stroke="#424c55" />
      <rect x="23" y="2" width="399" height="40" rx="1" fill="#1e252c" />
      <path d="M27 5h218" stroke="#65707b" strokeWidth="2.5" strokeDasharray="4.4 1.7" />
      {[26, 100, 174].map((x, i) => <g key={x}>
        <Tray x={x} y={7.8} number={i * 2 + 1} />
        <Tray x={x} y={25} number={i * 2 + 2} />
      </g>)}
      <Tray x={248} y={25} number={7} />
      <Tray x={322} y={25} number={8} />
      <rect x="248" y="3.3" width="145" height="19.9" rx="1.5" fill="#414c56" />
      <rect x="250" y="5" width="126" height="8" rx="1" fill="#232b33" />
      <text x="312" y="11.1" fontSize="6.5" fill="#d9e3ea" letterSpacing=".4">HP ProLiant DL360p Gen8</text>
      <rect x="250" y="14.8" width="126" height="6.6" rx=".8" fill="#2d3740" />
      <path d="M255 18h116" stroke="#64717b" strokeWidth="2.3" strokeDasharray="3.5 1.3" />
      <path d="M381 6h9m-9 5h9m-9 5h9" stroke="#202832" strokeWidth="2.2" />
      <rect x="395" y="2.9" width="25.7" height="37.9" rx=".8" fill="#98a4ad" />
      {[401, 411].map(x => <rect key={x} x={x} y="4" width="6.7" height="12" rx=".6" fill="#17212c" />)}
      <path d="M403 6v8m10-8v8" stroke="#a9b5bd" strokeWidth="1.5" />
      <path d="M399 19h18l-2 7h-14Z" fill="#2d4868" stroke="#d7dee2" />
      {[401, 408, 415].map(x => <circle key={x} cx={x} cy="33" r="2.7" fill="#283540" stroke="#65717c" />)}
      {[2, 423].map(x => <g key={x} transform={`translate(${x} 2)`}>
        <rect width="20" height="40" rx="1.8" fill="#394550" />
        <path d="M2 5h16M2 35h16" stroke="#64727c" />
      </g>)}
      <text x="12" y="25" fill="#e1e9ed" fontSize="8.5">HP</text>
      <text x="433" y="26" fill="#e1e9ed" fontSize="7.4">Gen8</text>
    </>
  );
}

function Supply({ x, number, grille }: { x: number; number: number; grille: string }) {
  return (
    <g transform={`translate(${x} 2.5)`}>
      <rect width="80" height="39" rx="1.7" fill="#87949d" stroke="#46525c" />
      <rect x="2" y="2" width="76" height="35" rx="1.5" fill={`url(#${grille})`} />
      <rect x="3" y="3" width="12" height="11" fill="#d3dde3" />
      <text x="9" y="11.5" fontSize="9">{number}</text>
      <path d="M5 19.5h31" stroke="#c7d0d5" strokeWidth="3" />
      <rect x="35" y="5" width="27" height="29" rx="2" fill="#4a5862" stroke="#bbc7cf" />
      <path d="M38 27V15l4-4h13l4 4v12Z" fill="#101921" stroke="#b6c3cb" strokeWidth="1.2" />
      <path d="M43 19v5m5.5-9v5m5.5-1v5" stroke="#deded7" strokeWidth="2" />
      <path d="M62 4h9q5 0 5 5v21q0 5-5 5h-9" fill="none" stroke="#e0e5e6" strokeWidth="2.2" />
      <rect x="64" y="10" width="8" height="19" rx="1" fill="#aa4d32" />
      <path d="M65 14h6m-6 4h6m-6 4h6m-6 4h6" stroke="#e6926e" />
    </g>
  );
}

function Rear() {
  const grille = useId();
  return (
    <>
      <defs>
        <pattern id={grille} width="6" height="5" patternUnits="userSpaceOnUse">
          <path d="M.6 1.2h2.8m.2 2.5H6M0 3.7h.4" stroke="#283743" strokeWidth="1.6" />
        </pattern>
      </defs>
      <rect x=".5" y=".5" width="444" height="43" rx="2" fill="#c6d0d6" stroke="#657582" />
      {[2, 433].map(x => <g key={x} transform={`translate(${x} 2.5)`}>
        <rect width="10" height="39" rx="1" fill="#909eaa" />
        <rect x="2" y="13" width="6" height="13" rx="1.2" fill="#3c4c58" />
        {[5, 34].map(y => <circle key={y} cx="5" cy={y} r="1.8" fill="#485661" stroke="#c6d0d6" />)}
      </g>)}
      {[{ x: 15, w: 132 }, { x: 150, w: 74 }].map(({ x, w }) =>
        <g key={x} transform={`translate(${x} 2.5)`}>
          <rect width={w} height="7.5" rx="1" fill="#97a6b0" stroke="#647480" strokeWidth=".7" />
          <circle cx="4" cy="3.75" r="1.7" fill="#485661" stroke="#d4dfe5" />
          <path d={`M8 3.75h${w - 12}`} stroke="#43515e" strokeWidth="4.6" strokeDasharray="2.5 1.8" />
        </g>)}
      <rect x="31.5" y="11.7" width="96" height="20.6" rx="1.6" fill="#566673" />
      <rect x="196.5" y="11.3" width="27" height="31.5" rx="2" fill="#7140c7" />
      {gen8Ports.map(({ key, x }) => <text key={key} x={x} y="40.2" fontSize="9.6" fill={key === "bmc" ? "#fff" : "#182835"}>
        {key === "bmc" ? "iLO" : key.slice(3)}
      </text>)}
      {[145, 178].map((x, i) => <g key={x} transform={`translate(${x} 22)`}>
        <path d="M-11-6.5h22l-2 13h-18Z" fill={i ? "#eee8d7" : "#4576bb"} stroke="#54606c" />
        {[0, 1, 2].slice(0, i ? 2 : 3).map(row =>
          <path key={row} d={`M${row % 2 ? -6 : -7.5} ${i ? row * 5 - 2.5 : row * 3.7 - 3.7}h16`}
            stroke={i ? "#796034" : "#10283b"} strokeWidth="1.6" strokeDasharray="1.6 1.9" />)}
        <circle cx="-13.3" cy="0" r="1.3" fill="#697781" />
        <circle cx="13.3" cy="0" r="1.3" fill="#697781" />
        <text y="18" fontSize="7.5">{i ? "COM" : "VGA"}</text>
      </g>)}
      <rect x="226" y="2.5" width="17" height="10" fill={`url(#${grille})`} />
      <circle cx="234" cy="22" r="5.5" fill="#38485a" stroke="#798b99" strokeWidth="1.5" />
      <text x="234" y="40" fontSize="7.2">UID</text>
      {[3, 10.5, 18, 25.5].map(y => <g key={y} transform={`translate(246 ${y})`}>
        <rect width="18" height="6.2" rx=".5" fill="#15222f" stroke="#798d9c" />
        <path d="M2 2h14" stroke="#bac8d1" strokeWidth="1.5" />
      </g>)}
      <text x="255" y="40" fontSize="7.6">USB</text>
      <Supply x={269} number={2} grille={grille} />
      <Supply x={351} number={1} grille={grille} />
    </>
  );
}

export function Gen8Art({ rear }: { rear: boolean }) {
  return <g textAnchor="middle" fill="#1c2a37" fontFamily="Arial, sans-serif" fontWeight="700">
    {rear ? <Rear /> : <Front />}
  </g>;
}

export function DL360pDetail({ rear, socket }: { rear: boolean; socket: (key: string) => ReactNode }) {
  return (
    <span className="dl360-detail">
      <svg viewBox={`0 0 ${width} 44`} preserveAspectRatio="none" role="img"
        aria-label={rear ? "HP ProLiant DL360p Gen8 · 4 × RJ45 · iLO" : "HP ProLiant DL360p Gen8 · 8 SFF"}>
        <Gen8Art rear={rear} />
      </svg>
      {rear && gen8Ports.map(({ key, x }) => (
        <span key={key} className="dl360-jack" style={{ left: `${100 * x / width}%` }}>
          {socket(key)}
        </span>
      ))}
    </span>
  );
}
