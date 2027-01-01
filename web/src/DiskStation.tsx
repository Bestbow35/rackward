import type { ReactNode } from "react";
import type { Lamp } from "./rackView";

// Synology DS918+ hardware guide, p. 12.
export const nasSize = { width: 199, height: 166 };
export const diskStationPorts = [{ name: "eth0", x: 27 }, { name: "eth1", x: 41 }];

const led = { up: "#35e07f", warn: "#f2b13c", down: "#ed6257", off: "#51565a" };

function Face({ status, powered }: { status: string; powered: boolean }) {
  return <>
    <rect x="26" y="16" width="129" height="128" rx="1.8" fill="#191d23" />
    {[30.5, 61.9, 93.3, 124.7].map((x, i) =>
      <g key={x} transform={`translate(${x} 18.5)`}>
        <rect width="26" height="116.5" rx="1.3" fill="#2c3036" />
        <circle cx="13" cy="91.4" r="4" fill="none" stroke="#11151a" strokeWidth="1" />
        <path d="M11.2 90.5L13 89.4L14.8 90.5V92L13.6 92.6V93.8H12.4V92.6L11.2 92Z" fill="#11151a" />
        <path d="M13 105V108.5" stroke="#11151a" strokeLinecap="round" strokeWidth="1" />
        <text x="13" y="122" fontSize="4.6" fill="#a2aab5" textAnchor="middle">{i + 1}</text>
      </g>
    )}
    <rect x="173.5" y="1" width="24.4" height="160" rx="1.6" fill="#22262c" />
    <path d="M173.5 1V161" stroke="#11161b" strokeWidth=".8" />
    {["STATUS", "DISK 1", "DISK 2", "DISK 3", "DISK 4"].map((s, i) =>
      <g key={s} transform={`translate(0 ${31 + 10 * i})`}>
        <text x="192" y="1.3" textAnchor="end" fill="#e8edf3" fontSize="4.1">{s}</text>
        <rect x="195" y="-2.5" width="3.5" height="5" rx=".7" fill={i === 0 ? status : "#555b5e"} stroke="#12161a" strokeWidth=".7" />
      </g>
    )}
    <rect x="180.5" y="113" width="7" height="14" rx=".7" fill="#101214" stroke="#8c939a" />
    <path d="M185.5 114v12" stroke="#2881ce" strokeWidth="2" />
    <path d="M190 119.5H195M190 119.5L191.3 118M190 119.5L191.3 121M192 119.5L193.6 118H195M192 119.5L193.6 121H195" stroke="#ccc" strokeWidth=".45" fill="none" />
    <rect x="177" y="138" width="13" height="13" rx="1.5" fill="#33383f" stroke="#11161b" />
    <path d="M183.5 140.6v3.7M181.5 142.5a3.1 3.1 0 1 0 4 0" fill="none" stroke={powered ? "#45b7ff" : "#828990"} strokeWidth="1.3" />
    <text x="186" y="158" fill="#d2d6dc" textAnchor="middle" fontSize="5.6" fontWeight="bold">DS918+</text>
  </>;
}

function Fan({ x }: { x: number }) {
  return <g transform={`translate(${x} 58)`}>
    <rect x="-47" y="-47" width="94" height="94" rx="3" fill="#202327" stroke="#101214" />
    <circle r="44" fill="#080a0c" stroke="#494d51" />
    {Array.from({ length: 7 }, (_, i) =>
      <path key={i} transform={`rotate(${i * 360 / 7})`} d="M-5-7C-19-12-34-19-30-28Q-19-41-6-41C-13-29-2-24 5-9Z" fill="#282c30" />
    )}
    <circle r="16" fill="#15171b" />
    <path d="M-41-41L41 41M41-41L-41 41" stroke="#363a40" strokeWidth="4" />
    {[10, 16, 22, 28, 34, 40, 45].map(r =>
      <circle key={r} r={r} fill="none" stroke="#484d52" strokeWidth="2.1" />
    )}
    {[-41, 41].flatMap(a => [-41, 41].map(b =>
      <g key={a + "/" + b} transform={`translate(${a} ${b})`}>
        <circle r="3.6" fill="#0b0d0e" stroke="#4b4f54" />
        <path d="M-2 0H2M0-2V2" stroke="#686d70" />
      </g>
    ))}
  </g>;
}

function Back() {
  return <>
    <Fan x={52} /><Fan x={146} />
    <circle cx="16" cy="116" r="1.6" fill="#090a0b" stroke="#676a6d" />
    <text x="13" y="111" textAnchor="middle" fill="#d1d6da" fontSize="3.1">RESET</text>
    <rect x="20" y="107" width="28" height="18" rx=".8" fill="#9ea3aa" stroke="#101216" />
    <text x="50" y="117.5" fill="#d4d7da" fontSize="4.3">LAN 1 / 2</text>
    <rect x="21" y="127" width="18" height="6" rx=".8" fill="#111316" stroke="#8c9295" />
    <path d="M23 130H37" stroke="#cc3a30" strokeWidth="2" />
    <text x="41" y="131.5" fill="#c5c8cb" fontSize="4">eSATA</text>
    <circle cx="27" cy="142" r="7" fill="#0d1013" stroke="#848a8f" strokeWidth="1.5" />
    <path d="M25 140h.1M29 140h.1M25 144h.1M29 144h.1" stroke="#c1c5cb" strokeWidth="1.6" strokeLinecap="round" />
    <rect x="134" y="116" width="8" height="4" rx="1" fill="#111316" stroke="#686d71" />
    <rect x="131" y="139" width="14" height="7" rx=".6" fill="#101215" stroke="#a9afb5" />
    <path d="M132 141H144" stroke="#2682ca" strokeWidth="2" />
    <path d="M5 153H194" stroke="#141619" />
    {[9, 190].map(x => <circle key={x} cx={x} cy="148" r="2.7" fill="#090b0d" stroke="#4a5054" />)}
  </>;
}

export function DiskStationArt({ lamp, rear }: { lamp: Lamp; rear: boolean }) {
  const status = led[lamp];
  return <>
    <path d="M11 159h22v7H11zM166 159h22v7h-22z" fill="#11151a" />
    <rect x=".5" y=".5" width="198" height="161" rx="2.5" fill="#30343a" stroke="#555d66" />
    {rear ? <Back /> : <Face status={status} powered={lamp === "up" || lamp === "warn"} />}
  </>;
}

export function DiskStation({ lamp, rear, socket }: {
  lamp: Lamp; rear: boolean; socket: (key: string) => ReactNode;
}) {
  const label = "Synology DS918+";
  return <span className="ds918-body">
    <svg viewBox="0 0 199 166" role="img" aria-label={label} fontFamily="Arial, sans-serif">
      <DiskStationArt lamp={lamp} rear={rear} />
    </svg>
    {rear && diskStationPorts.map(({ name: k, x }, i) => {
      return <span key={k} className="ds918-port" style={{ left: (100 * x / nasSize.width) + "%", transform: `translate(-50%, -50%) rotate(${i ? -90 : 90}deg)` }}>
        {socket(k)}
      </span>;
    })}
  </span>;
}
