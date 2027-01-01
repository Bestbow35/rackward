import type { Ports } from "../api";
import type { Front } from "../front";
import { NODE_W } from "../layout";
import { gearOf, isNetwork, socketMap, gearPreset, type GearLibrary, type GearPreset } from "../gear";
import { planFor } from "./catalogue";
import type { Plan } from "./plan";

import type { TopoNode } from "../api";
import { Artwork } from "./SocketArt";

// The Dream Wall has the uplinks around the corner. Unfold just that bank
// beside the main ports, keeping all cable ends in the same card.
export function horizontal(p: GearPreset, front: Plan):Plan {
  if (p.gear.id !== "ubiquiti-udw") return front;
  const side=planFor(p,"side",true);
  if (!side) return front;
  const sockets=side.holes.filter(s=>isNetwork(s.socket));
  const dx=front.w+3-234;
  return {w:front.w+104,h:front.h,
    art:<>{front.art}<svg x={front.w+3} y={0} width={101} height={front.h} viewBox="234 0 101 42">{side.art}</svg></>,
    holes:[...front.holes,...sockets.map(s=>({...s,x:s.x+dx}))]};
}

// No extra requests per device. Only use an unambiguous product code,
// keeping the icon and the server port strip in all other cases.
export function smallDevice(d: TopoNode,lib: GearLibrary) {
  if(!d.model || d.bmc_of || d.wifi_only || !["nas","server","ap","other"].includes(d.kind))return;
  const model=d.model.trim().toLowerCase();
  const matches=lib.gear.filter(g=>!g.own&&!g.panel&&g.category!=="network"&&[g.model,...(g.match??[])].some(n=>n.toLowerCase()===model));
  if(matches.length!==1)return;
  const preset=gearPreset(matches[0]!,undefined,lib);
  const plan=planFor(preset,"front",true);
  if(plan)return <span className="map-product" style={{width:Math.min(68,Math.max(34,Math.round(34*plan.w/plan.h))),height:34,flexShrink:0}}><Artwork plan={plan} preset={preset} compact /></span>;
}

export interface CompactFace { plan:Plan; preset:GearPreset; live:Ports }

// Fit the card to the drawing within the space the map has left for it.
// Project the SVG socket boxes into the fitted card for cable endpoints.
export function compactFront(base: Front|null, live: Ports, lib: GearLibrary):Front|null {
  const fp=live.faceplate;
  if(!base||!fp?.gear||fp.override?.layout||fp.drawn||fp.extra?.length)return base;
  const preset=gearOf({gear:fp.gear},live,lib);
  if(!preset || preset.gear.category!=="network")return base;
  const names=socketMap(live).port;
  const byName=new Map(base.ports.filter(p=>p.name).map(p=>[p.name,p]));
  for(const face of ["front","rear"] as const){
    const drawing=planFor(preset,face,true);
    if(!drawing)continue;
    const plan=face==="front"?horizontal(preset,drawing):drawing;
    const k=Math.min(base.w/plan.w,base.h/plan.h);
    // Round outwards to keep the same scale, leaving at least a card's width for the name.
    const w=Math.min(base.w,Math.max(NODE_W,Math.ceil(plan.w*k)));
    const h=Math.min(base.h,Math.ceil(plan.h*k));
    const x0=(w-plan.w*k)/2,y0=(h-plan.h*k)/2;
    const ports=plan.holes.filter(s=>isNetwork(s.socket)).flatMap(h=>{
      const name=names.get(h.socket.key);
      const old=name&&byName.get(name);
      return old?[{...old,x:x0+h.x*k,y:y0+h.y*k,w:k*h.w,h:k*h.h,num:"",bypass:undefined as number|undefined}]:[];
    });
    if(!ports.length || ports.length!==byName.size || ports.some(p=>p.w<6||p.h<5))continue;
    for(const p of ports){
      const x=p.x+p.w/2;
      const column=ports.filter(q=>q!==p&&q.x<x&&q.x+q.w>x);
      p.under=column.some(q=>q.y>p.y);
      p.over=column.some(q=>q.y<p.y);
      if(column.length)p.bypass=Math.min(w-1,Math.max(...column.map(q=>q.x+q.w),p.x+p.w)+.8);
    }
    return {...base,w,h,ports,artwork:{plan,preset,live}};
  }
  return base;
}
