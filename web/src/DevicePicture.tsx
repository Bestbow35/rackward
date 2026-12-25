// Small pictures of what a device is (decision 0130): own drawings, 48 × 48, nothing downloaded. Which one a device gets
// is up to devicePicture.ts.
import { useId, type ReactNode } from "react";
import type { TopoNode } from "./api";
import { pictureOf, type Picture } from "./devicePicture";
import { KindIcon } from "./KindIcon";

const DARK = "#10151d"; // glass
const EDGE = "#aeb8c6"; // round white plastic
const RIM = "#5a6778"; // round dark plastic
const LENS = "#6fb2ff";
const RING = "#3d9bff";

const lens = (x: number, y: number, r: number) => (
  <>
    <circle cx={x} cy={y} r={r} fill="#1d2836" stroke="#3b4a5e" />
    <circle cx={x + r * 0.25} cy={y - r * 0.3} r={r * 0.31} fill={LENS} />
  </>
);

/** white: the paint of white plastic. */
const draw: Record<Picture, (white: string) => ReactNode> = {
  ap: (w) => (
    <>
      <circle cx="24" cy="24" r="19" fill={w} stroke={EDGE} strokeWidth=".9" />
      <circle cx="24" cy="24" r="8.8" fill="none" stroke={RING} strokeWidth="5.4" opacity=".22" />
      <circle cx="24" cy="24" r="8.8" fill="none" stroke={RING} strokeWidth="1.9" />
    </>
  ),
  bullet: (w) => (
    <>
      <path d="M14 33v6h-5" stroke={EDGE} strokeWidth="3.4" fill="none" strokeLinejoin="round" />
      <rect x="6.5" y="35" width="3.5" height="9" rx="1.2" fill="#c3ccd8" />
      <g transform="rotate(-9 24 22)">
        <rect x="6" y="13" width="31" height="18" rx="8" fill={w} stroke={EDGE} strokeWidth=".8" />
        <path d="M30 13h4a9 9 0 0 1 0 18h-4Z" fill={DARK} />
        {lens(36, 22, 5)}
      </g>
    </>
  ),
  dome: (w) => (
    <>
      <path d="M8 21h32a16 17 0 0 1-32 0Z" fill={DARK} stroke={RIM} strokeWidth=".9" />
      <rect x="5" y="12" width="38" height="10.5" rx="4" fill={w} stroke={EDGE} strokeWidth=".8" />
      {lens(24, 28.5, 5)}
    </>
  ),
  mini: (w) => (
    <>
      <ellipse cx="24" cy="42" rx="9" ry="2.2" fill="#c3ccd8" />
      <rect x="22.3" y="33" width="3.4" height="9" fill={EDGE} />
      <rect x="12" y="5" width="24" height="29" rx="10" fill={w} stroke={EDGE} strokeWidth=".8" />
      <rect x="15" y="9" width="18" height="18" rx="9" fill={DARK} />
      {lens(24, 18, 5)}
    </>
  ),
  doorbell: () => (
    <>
      <rect x="14.5" y="3.5" width="19" height="41" rx="9.5" fill="#2a323e" stroke={RIM} strokeWidth=".9" />
      {lens(24, 13.5, 5.4)}
      <circle cx="24" cy="34.5" r="5" fill="#1a212b" stroke={RING} strokeWidth="1.6" />
    </>
  ),
  hub: (w) => (
    <>
      <rect x="6" y="10" width="36" height="28" rx="4" fill={w} stroke={EDGE} strokeWidth=".8" />
      <circle cx="24" cy="20.5" r="3.6" fill="none" stroke={RING} strokeWidth="1.7" />
      <path d="M11 30h4.6v4.4H11zM18 30h4.6v4.4H18zM25 30h4.6v4.4H25zM32 30h4.6v4.4H32z" fill="#3a4656" />
    </>
  ),
  chime: (w) => (
    <>
      <rect x="9" y="9" width="30" height="30" rx="8.5" fill={w} stroke={EDGE} strokeWidth=".8" />
      <g fill="#76849a">{[0, 1, 2, 3].flatMap((r) => [0, 1, 2, 3].map((c) => <circle key={`${r}${c}`} cx={16.8 + c * 4.8} cy={16.8 + r * 4.8} r="1.2" />))}</g>
    </>
  ),
  ups: () => (
    <>
      <rect x="11" y="4" width="26" height="40" rx="2.5" fill="#222a35" stroke={RIM} strokeWidth=".9" />
      <rect x="15" y="8" width="18" height="9" rx="1.2" fill="#8fd0ff" />
      <path d="M25.5 20.5 19.5 29h4.2l-1.8 7.5 6.6-9.3h-4.3l1.6-6.7Z" fill="#f2c14a" />
    </>
  ),
  printer: (w) => (
    <>
      <path d="M14 6h20v13H14z" fill="#fff" stroke={EDGE} strokeWidth=".8" />
      <rect x="6" y="17" width="36" height="17" rx="3" fill={w} stroke={EDGE} strokeWidth=".8" />
      <path d="M10 27h28v3H10z" fill={DARK} />
      <path d="M13 29h22v13H13z" fill="#fff" stroke={EDGE} strokeWidth=".8" />
      <path d="M17 33.5h14M17 37.5h10" stroke="#76849a" strokeWidth="1.4" />
      <circle cx="37" cy="21.5" r="1.4" fill="#3fbf75" />
    </>
  ),
  phone: () => (
    <>
      <rect x="14" y="3.5" width="20" height="41" rx="4.5" fill="#1b222d" stroke="#6a788c" strokeWidth="1.1" />
      <rect x="16" y="6" width="16" height="36" rx="2.5" fill="#2f6fd0" />
      <circle cx="24" cy="8.7" r="1" fill="#0c1119" />
    </>
  ),
  tablet: () => (
    <>
      <rect x="8.5" y="4" width="31" height="40" rx="3.5" fill="#1b222d" stroke="#6a788c" strokeWidth="1.1" />
      <rect x="11.5" y="7.5" width="25" height="33" rx="1.2" fill="#2f6fd0" />
    </>
  ),
  laptop: () => (
    <>
      <rect x="9" y="9" width="30" height="21" rx="2" fill="#1b222d" stroke="#8a97aa" />
      <rect x="11.3" y="11.3" width="25.4" height="16.4" fill="#2f6fd0" />
      <path d="M4 32h40l-2.5 4.5h-35Z" fill="#b6c0ce" stroke="#8a97aa" strokeWidth=".6" />
    </>
  ),
  tv: () => (
    <>
      <rect x="3.5" y="9" width="41" height="26" rx="1.8" fill="#0d1219" stroke="#6a788c" />
      <rect x="5.5" y="11" width="37" height="21.5" fill="#28518f" />
      <path d="M15 39.5h18" stroke="#8a97aa" strokeWidth="2.4" strokeLinecap="round" />
    </>
  ),
  speaker: () => (
    <>
      <rect x="12.5" y="3.5" width="23" height="41" rx="5" fill="#262e39" stroke={RIM} />
      <circle cx="24" cy="29.5" r="7.5" fill="#151b24" stroke={RIM} />
      <circle cx="24" cy="29.5" r="2.5" fill={RIM} />
      <circle cx="24" cy="13.5" r="3.2" fill="#151b24" stroke={RIM} />
    </>
  ),
  dimmer: (w) => (
    <>
      <rect x="11.5" y="3.5" width="25" height="41" rx="3.5" fill={w} stroke={EDGE} strokeWidth=".8" />
      <rect x="17" y="9.5" width="14" height="25" rx="2" fill="#fff" stroke="#b9c2cf" />
      <circle cx="24" cy="30" r="1.5" fill="#3fbf75" />
      <path d="M20 39.5h8" stroke="#76849a" strokeWidth="1.5" strokeLinecap="round" />
    </>
  ),
  plug: (w) => (
    <>
      <rect x="8" y="7" width="32" height="34" rx="10" fill={w} stroke={EDGE} strokeWidth=".8" />
      <circle cx="24" cy="23" r="10" fill="#fff" stroke="#b9c2cf" />
      <path d="M20 19.5v5.5M28 19.5v5.5" stroke={DARK} strokeWidth="2.4" strokeLinecap="round" />
      <circle cx="24" cy="37" r="1.5" fill="#3fbf75" />
    </>
  ),
  thermostat: () => (
    <>
      <circle cx="24" cy="24" r="19" fill={EDGE} />
      <circle cx="24" cy="24" r="16.3" fill="#11171f" />
      <path d="M13.6 31.5a12.6 12.6 0 1 1 20.8 0" stroke="#f07f1d" strokeWidth="2.6" fill="none" strokeLinecap="round" />
      <path d="M24 18v7" stroke="#fff" strokeWidth="2.6" strokeLinecap="round" />
      <circle cx="24" cy="29" r="3.2" fill="#fff" />
    </>
  ),
  car: () => (
    <>
      <path d="M3 32v-6l7-3 5-8q1-2 4-2h11q3 0 4.5 2l5 8 5.5 2.5V32q0 2-2 2H5q-2 0-2-2Z" fill="#c0392f" />
      <path d="M14 22l3.5-6h6v6ZM25.5 16H31l4 6h-9.5Z" fill="#16202c" />
      <g fill="#0f141b" stroke="#8a97aa" strokeWidth="1.6">
        <circle cx="13" cy="34" r="4.3" />
        <circle cx="35" cy="34" r="4.3" />
      </g>
    </>
  ),
};

export function DevicePicture({ picture }: { picture: Picture }) {
  const id = useId();
  return (
    <svg viewBox="0 0 48 48" aria-hidden="true">
      <defs>
        <linearGradient id={id} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#fff" />
          <stop offset="1" stopColor="#d5dce6" />
        </linearGradient>
      </defs>
      {draw[picture](`url(#${id})`)}
    </svg>
  );
}

/** What a device is, in its frame: a picture of it, else the icon of its kind. */
export function DeviceIcon({ d, className = "node-icon" }: { d: Pick<TopoNode, "kind" | "name" | "vendor" | "model" | "model_name">; className?: string }) {
  const p = pictureOf(d);
  return <span className={`${className} ${p ? "pic" : ""}`}>{p ? <DevicePicture picture={p} /> : <KindIcon kind={d.kind} />}</span>;
}
