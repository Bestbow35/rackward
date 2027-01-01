import type { PortDTO, Ports } from "../api";
import { speedColor } from "../cables";
import { isNetwork, socketMap, socketName, socketFor, type GearPreset, type Socket } from "../gear";
import { socketTitle } from "../GearFace";
import type { Hole, Plan } from "./plan";
import "./socketArt.css";

const dark = "#080e16";
const rim = "#95a0ab";
const gold = "#cda767";
const pins = (n: number, x: number, y: number, pitch: number, height: number) =>
  Array.from({length: n}, (_,i) => <rect key={i} x={x+i*pitch} y={y} width={pitch*.5} height={height} fill={gold}/>);

// Artwork in a 16 by 13 view box. The designer places each socket once.
// A plug and its status are drawn separately from the hardware.
function opening(s: Socket, plain: boolean, on: boolean, poe: boolean) {
  const type = s.type;
  const rj = type.includes("rj") || type === "rj45";
  const sfp = /^q?sfp/.test(type);
  if (rj || sfp) return <>
    <rect x={.15} y={.15} width={15.7} height={12.7} rx={.35} fill={s.role==="mgmt"?"#9460e7":rim} stroke="#2c343d" strokeWidth={.3}/>
    <path d={rj?"M1 3.8H4.4V2.5H5.4V.9H10.6V2.5H11.6V3.8H15V12H1Z":"M.8 1H15.2V12H.8Z"} fill={dark}/>
    {!plain && (rj?<><rect x={1.5} y={8.5} width={13} height={3} fill="#283037"/>{pins(8,3.55,8.75,1.2,2.4)}</>:<>
      <rect x={1.5} y={1.4} width={13} height={2.2} fill="#1e423d"/>{pins(10,2.5,1.6,1.15,1.4)}
      <path d="M1 6H2V10H14V6H15V11H1Z" fill="#65717c"/>
    </>)}
    {rj&&<><rect x={.65} y={.65} width={3} height={1.65} rx={.3} fill={on?"#5cea91":"#48524f"}/><rect x={12.35} y={.65} width={3} height={1.65} rx={.3} fill={poe?"#ffba43":"#48524f"}/></>}
  </>;
  if (type.startsWith("nema")) return <><rect width={16} height={13} rx={2} fill="#11161d" stroke="#525961" strokeWidth={.55}/>
    <circle cx={8} cy={6.5} r={5.7} fill="#252a30" stroke="#41474e" strokeWidth={.3}/>
    <path d="M5 3V7M11 3.5V7M7 10V9Q8 7 9 9V10Z" fill={dark} stroke={dark} strokeWidth={1.4}/></>;
  if (/^c(13|14|19|20)$/.test(type)) return <><rect width={16} height={13} rx={1} fill="#151c23"/>
    <path d="M1.3 4L4 1.4H12L14.7 4V11.6H1.3Z" fill={dark} stroke="#61666a" strokeWidth={.55}/>
    <path d="M4.6 6V10M8 3V7M11.4 6V10" stroke={type==="c14"||type==="c20"?"#c3c4b8":"#3f464e"} strokeWidth={1.55}/></>;
  if(type==="c8") return <><path d="M8 3C10 0 15.7 1 15.7 6.5S10 13 8 10C6 13 .3 12 .3 6.5S6 0 8 3Z" fill={dark} stroke={rim} strokeWidth=".55"/><path d="M4.6 6.5H5M11 6.5H11.4" stroke="#adadb3" strokeWidth="2.1" strokeLinecap="round"/></>;
  if(type==="dc"&&/RPS|ATX/.test(s.label))return <><rect width="16" height="13" fill="#19222b" stroke={rim} strokeWidth=".4"/>{[2,7].map(y=><g key={y}>{pins(12,1,y,1.21,3.8)}</g>)}</>;
  if(type==="lc")return <><rect width="16" height="13" fill="#2c69af"/><path d="M2 3H7V11H2ZM9 3H14V11H9Z" fill="#0b1c29"/><path d="M4.5 9V6M11.5 9V6" stroke="#71a5d5" strokeWidth={2}/></>;
  if (/^(cord|dc|ps2|audio)$/.test(type)) return <>
    <rect width={16} height={13} rx={3} fill="#343a41" />
    <ellipse cx={8} cy={6.5} rx={6} ry={5.8} fill={dark} stroke="#737a83" strokeWidth={.6}/>
    <circle cx={8} cy={6.5} r={type==="cord"?3.7:1.55} fill={type==="cord"?"#41464b":type==="audio"?"#222":gold}/></>;
  if (/db9|vga/.test(type)) return <><rect width={16} height={13} rx={1} fill="#818991"/><path d="M2 2H14L12.5 11H3.5Z" fill={type==="vga"?"#295b95":"#183248"}/>{[0,1].map(r=><g key={r}>{Array.from({length:5-r},(_,i)=><circle key={i} cx={4+i*2+r} cy={4.5+r*3} r={.65} fill={gold}/>)}</g>)}</>;
  const usb=type.includes("usb");
  const round=type==="usb-c";
  return <><rect width={16} height={13} rx={round?6:1} fill={rim}/>
    <path d={type.includes("hdmi")?"M1 1H15V9L12 12H4L1 9Z":type.includes("dp")?"M1 1H15V8L12 12H1Z":round?"M5 1H11Q15 1 15 6.5T11 12H5Q1 12 1 6.5T5 1Z":"M1 1H15V12H1Z"} fill={dark}/>
    <rect x={2.2} y={round?5.3:usb?2:6} width={11.6} height={usb&&!round?4:2.1} rx={.4} fill={usb&&s.speed&&s.speed!=="480M"?"#3b85c0":"#626b72"}/>
    {!plain && !usb && pins(10,2.8,6,1.1,1.2)}</>;
}

interface Props {
  plan: Plan; preset: GearPreset; compact?: boolean; itemId?: number; live?: Ports;
  selected?: string; plugs?: Map<string,string>; onPort?: (key: string, iface?: string) => void;
}

export function Artwork({plan,preset,compact=false,itemId=0,live,selected,plugs,onPort}: Props) {
  const map = socketMap(live).port;
  const ports = new Map(live?.ports.map(p=>[p.name,p]));
  const aliases = new Map<string,string[]>();
  if (plugs) for (const key of plugs.keys()) {
    const k=socketFor(key,preset.faces,live,preset.gear.id);
    if(k) aliases.set(k,[...(aliases.get(k)??[]),key]);
  }
  const draw=(hole: Hole) => {
    const {x,y,w,h,turn=0,socket:s}=hole;
    const port: PortDTO|undefined = ports.get(map.get(s.key)??"");
    const reading = plan.stale ? undefined : port;
    const key=port?.name??s.key;
    const saved=aliases.get(s.key)??[];
    const cable=plugs?.get(key)??plugs?.get(saved[0]??"");
    const color=cable??(reading?.oper_up?speedColor(reading.speed_mbps??0):undefined);
    const active=key===selected||s.key===selected||saved.includes(selected??"");
    const title=socketTitle(s,socketName(s,preset.gear.slots?.find(t=>s.key.startsWith(t.id+"."))?.name),reading);
    const name=hole.controller?.name ? title+" · "+hole.controller.name : title;
    const choose = onPort && (port || itemId) ? ()=>onPort(key,port?.name) : undefined;
    const attrs = choose && !itemId ? {role:"button", tabIndex:0, "aria-pressed":active, "aria-label":name} : {};
    const cross=turn===90||turn===270;
    return <g key={s.key} transform={`translate(${x} ${y})`}>
      <g transform={`translate(${w/2} ${h/2}) rotate(${turn}) scale(${(cross?h:w)/16} ${(cross?w:h)/13}) translate(-8 -6.5)`}>
        {!hole.painted && opening(s,compact,!!(reading?.oper_up || hole.controller?.on),!!reading?.poe_watts)}
        {color&&<><path d="M2 4H5V2H11V4H14V11H2Z" fill={color}/><path d="M3.3 5V10" stroke="white" opacity=".35" strokeWidth=".75"/></>}
      </g>
      {active&&<rect width={w} height={h} rx={1} fill="none" stroke="#69adff" strokeWidth={2.6} vectorEffect="non-scaling-stroke"/>}
      {hole.label!==false&&isNetwork(s)&&<text x={w/2} y={h*.92} fontSize={Math.min(w*.53,h*.49)} fill="#fff" stroke="#121820" strokeWidth={.75} paintOrder="stroke" textAnchor="middle">{s.label}</text>}
      {itemId>0&&saved.filter(k=>k!==key).map(k=><rect key={k} width={w} height={h} fill="none" data-pk={itemId+":"+k}/>)}
      <rect className="gear-hit" width={w} height={h} rx={.5} fill="transparent" data-pk={itemId?itemId+":"+key:undefined}
        data-socket={s.key} data-interface={port?.name} {...attrs}
        style={{cursor:choose?"pointer":undefined}}
        onClick={choose?e=>{e.stopPropagation();choose()}:undefined}
        onKeyDown={choose&&!itemId?e=>{if(e.key==="Enter"||e.key===" "){e.preventDefault();e.stopPropagation();choose()}}:undefined}>
        <title>{name}</title>
      </rect>
    </g>;
  };
  return <svg className="gear-art" data-gear={preset.gear.id} aria-label={preset.gear.name??preset.gear.model}
    width="100%" height="100%" viewBox={`0 0 ${plan.w} ${plan.h}`} preserveAspectRatio="xMidYMid meet" fontFamily="Arial, sans-serif">
    {plan.art}{plan.holes.map(draw)}
  </svg>;
}
