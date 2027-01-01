import type { ReactNode } from "react";
import type { PortDTO } from "./api";

export type NetworkModel = "udm" | "netgear";
export type Position = { n: number; key: string; port?: PortDTO; kind: string; alias?: string };

export function Brackets({ inset }: { inset: number }) {
  return <svg className="network-art" aria-hidden="true" viewBox="0 0 482.6 44.45" preserveAspectRatio="none">
    {[false, true].map(right => <g key={String(right)} transform={right ? "translate(482.6 0) scale(-1 1)" : undefined}>
      <rect width={inset} height="44.45" fill="#525961" />
      {[7, 37.45].map(y => <g key={y} transform={`translate(9 ${y})`}>
        <rect x="-5.5" y="-3.6" width="11" height="7.2" rx="3.6" fill="#242a32" />
        <circle r="3.3" fill="#89929b" />
        <path d="M-2 0H2M0-2V2" stroke="#262e37" />
      </g>)}
    </g>)}
  </svg>;
}

// UDM-Pro front as in https://dl.ui.com/qsg/UDM-Pro/image/UDM-Pro_Front_Callouts.png
function Gateway() {
  return <svg className="network-art" aria-hidden="true" viewBox="0 0 442.4 44" preserveAspectRatio="none">
    <rect width="442.4" height="44" fill="#c6cbd2" />
    {[37, 115, 193, 271, 349].map(x =>
      <rect key={x} x={x} y="2.1" width="75" height="1.25" rx=".5" fill="#58616d" />
    )}
    <rect x="5.5" y="10" width="23" height="23" rx="2.2" fill="#101c30" />
    <circle cx="17" cy="21.5" r="6.2" fill="none" stroke="#3d7ab8" strokeWidth="1.6" />
    <circle cx="17" cy="21.5" r="2.9" fill="#8fc8ff" />
    <rect x="184.5" y="8" width="107" height="28.5" rx="1" stroke="#58616d" strokeWidth=".85" fill="#cbd0d6" />
    <circle cx="283" cy="22.25" r=".95" fill="#49525c" />
    <circle cx="428" cy="36.5" r="1" fill="#49525c" />
    <g fill="#283342" textAnchor="middle" fontSize="4.4" fontWeight="600">
      <text x="17" y="39">UDM-Pro</text>
      <text x="435.2" y="37.5" fontSize="3.3">RESET</text>
      <text x="394" y="19">WAN</text>
    </g>
  </svg>;
}

// Printed indicators of the JGS516PE. Only network link and PoE consumption
// are available here. Power, fan and PoE Max remain neutral.
export function NetgearArt({ slots, stale }: { slots: (Pick<Position, "port" | "n"> & { bottom: boolean })[]; stale?: boolean }) {
  return <>
    <rect width="328" height="44" fill="#c9cbd0" />
    <path d="M28 44V15Q28 5 38 5H328V44Z" fill="#3a3e45" />
    <text x="3" y="6.5" fontSize="5.6" fontWeight="bold" fill="#282d35">NETGEAR</text>
    <g fill="#282d35" fontSize="3.4">
      <text x="326" y="4" textAnchor="end" fontSize="4.1" fontWeight="bold">ProSAFE JGS516PE</text>
      {["Power", "Fan", "PoE Max"].map((label, i) => <g key={label} transform={`translate(5 ${16 + i * 4.7})`}>
        <rect width="4" height="2.2" fill="#72777d" />
        <text x="5.5" y="2.2">{label}</text>
      </g>)}
      <circle cx="7" cy="33" r="1" />
      <text x="4" y="39">Reset</text>
    </g>
    <g fontSize="3.6" textAnchor="middle" fill="#e8edf3">
      {slots.map(({ port, n, bottom }) => {
        const link = stale || !port?.oper_up ? "#767d86" : !port.speed_mbps ? "#c4ccda" : port.speed_mbps >= 1000 ? "#35e07f" : "#f2b13c";
        return <g key={n} transform={`translate(${42 + Math.floor((n - 1) / 2) * 6} ${bottom ? 30 : 15})`}>
          <text y="-1.5">{n}</text>
          <rect x="-2.1" width="4.2" height="2.4" rx=".35" fill={link} />
          {n <= 8 && <rect x="-2.1" y="5" width="4.2" height="2.4" rx=".35" fill={!stale && (port?.poe_watts ?? 0) > 0 ? "#35e07f" : "#767d86"} />}
        </g>;
      })}
    </g>
    {[16, 31].map(y => <g key={y} transform={`translate(91 ${y})`} fill="#e8edf3" fontSize="3.6">
      <path d="M-4 0H0M-28 5H0" stroke="#afb7c1" strokeWidth=".55"/>
      <text x="2" y="1">Link / ACT</text><text x="2" y="6">PoE</text>
    </g>)}
    <rect x="158" y="5" width="61.5" height="38" rx=".6" fill="#ffe661" />
    {[159.4, 254.4].map(x => <rect key={x} x={x} y="10.6" width="58.7" height="26" fill="#a9b1bb" />)}
  </>;
}

export const netgearX = (n: number) => (n <= 8 ? 167 : 262) + Math.floor((n - 1) / 2) % 4 * 14.5;

type Props = {
  model: NetworkModel;
  positions: Position[];
  rack: boolean;
  stale: boolean;
  socket: (p: Position, bottom: boolean) => ReactNode;
};

export function NetworkDetail({ model, positions, rack, stale, socket }: Props) {
  const netgear = model === "netgear";
  const width = netgear ? 328 : 442.4;
  const inset = rack ? (482.6 - width) / 2 : 0;
  const slots = positions.map(p => {
    const n = p.n;
    const col = Math.floor((n - 1) / 2);
    const x = netgear ? netgearX(n) : n <= 8 ? 316 + col * 16 : n === 9 ? 394 : 413;
    const bottom = netgear || n <= 8 ? n % 2 === 0 : n !== 10;
    return { ...p, x, bottom, w: netgear ? 13.6 : n <= 9 ? 14.5 : 16 };
  });
  return <span className="network-detail">
    {rack && <Brackets inset={inset} />}
    <span className="network-body" style={{ insetInline: 100 * inset / 482.6 + "%" }}>
      {model === "udm" ? <Gateway /> : (
        <svg className="network-art" aria-hidden="true" viewBox="0 0 328 44" preserveAspectRatio="none">
          <NetgearArt slots={slots} stale={stale} />
        </svg>
      )}
      {slots.map((p) => {
        const { n, x, w, bottom } = p;
        return (
          <span key={n} className={`network-socket${bottom ? " lower" : ""}${model === "netgear" && n > 8 ? " pale" : ""}`}
            style={{ left: (x - w / 2) * 100 / width + "%", width: w * 100 / width + "%" }}>
            <span className="network-number" aria-hidden="true">{n}</span>
            {socket(p, bottom)}
          </span>
        );
      })}
    </span>
  </span>;
}
