import type { ReactNode } from "react";
import { onFace, type Designer, type Hole } from "./plan";

const repeat = (n: number, draw: (n:number)=>ReactNode) => Array.from({length:n}, (_,i)=><g key={i}>{draw(i)}</g>);
const screw = (x:number,y:number,r=1.6) => <g transform={`translate(${x} ${y})`}><circle r={r} fill="#56616b" stroke="#131a22" strokeWidth=".4"/><path d={`M-${r*.65} 0H${r*.65}M0 -${r*.65}V${r*.65}`} stroke="#181e29" strokeWidth=".65"/></g>;

const wifi: Designer = (p,face,compact) => {
  const {gear:g}=p;
  const w=g.mm?.[0]??180, r=w/2, tplink=g.brand==="TP-Link", rear=face==="rear";
  const ports=onFace(p,face);
  const channel=ports.length*22+9, ring=r*(g.id.includes("uap")?.36:.29);
  return {w,h:w,holes:ports.map((socket,i)=>({socket,x:r-channel/2+8+i*22,y:r+12,w:15,h:12,label:false})),art:<g>
    <circle cx={r} cy={r} r={r-1} fill="#bdc8ce" stroke="#788593"/>
    <circle cx={r} cy={r-1} r={r-3} fill={rear?"#d1d8dd":"#edf1f3"} stroke="#fafafa"/>
    {rear?<g>
      <circle cx={r} cy={r} r={r*.77} fill="#e1e6e9" stroke="#adb9c2"/>
      {!compact&&repeat(tplink?3:4,i=><g transform={`rotate(${i*(tplink?120:90)+45} ${r} ${r})`}>
        <rect x={r-12} y={r*.32} width={24} height={6} rx={2} fill="#949fa9"/><rect x={r-10} y={r*.32} width={16} height={4.5} rx={1} fill="#bdc7cd"/>
        <circle cx={r} cy={r*.18} r={2.6} fill="#9eaab5"/>
      </g>)}
      <rect x={r-channel/2} y={r+6} width={channel} height={r*.68} rx={4} fill="#97a6b0"/>
      <rect x={r-channel/2+1} y={r+8} width={channel-2} height={r*.67-3} rx={3} fill="#c6d0d6"/>
      {!compact&&<><text x={r} y={r-10} textAnchor="middle" fontSize={6} fontWeight="bold" fill="#667480">{g.model}</text>
        {ports.map((s,i)=><text key={s.key} x={r-channel/2+15.5+i*22} y={r+32} fontSize={4.3} fill="#495863" textAnchor="middle">{s.type==="dc"?"DC":s.label}</text>)}</>}
    </g>:tplink?<g>
      <circle cx={r} cy={r} r={r*.88} stroke="#d7dee2" strokeWidth={.85} fill="none"/>
      <text x={r} y={r+3} textAnchor="middle" fontSize={r*.13} fill="#84919b">tp-link</text>
      <rect x={r-6} y={r*1.6} width={12} height={2.3} rx={1} fill="#63bdbc"/>
    </g>:<g>
      <circle cx={r} cy={r} r={ring} stroke="#a9b7c8" strokeWidth={4} fill="#f3f5f7"/>
      <circle cx={r} cy={r} r={ring} stroke="#63c7fb" strokeWidth={2.4} fill="none"/>
      {!compact&&<text x={r} y={r+4} textAnchor="middle" fontSize={13} fontWeight="bold" fill="#bac5cb">U</text>}
    </g>}
  </g>};
};

const rails: Designer = (p,face,compact,panelID) => {
  if(face!=="front")return;
  const g=p.gear,w=g.mount==="rack10"?254:482.6,h=g.u*44.45;
  const sockets=onFace(p,face);
  const lc=g.id.includes("lc-"), split=g.id.includes("keystone"), gap=split?4:0;
  const pitch=(w-39-3*gap)/Math.max(sockets.length,1);
  const holes:Hole[]=sockets.map((socket,i)=>({
    socket:panelID ? {...socket,label:panelID+socket.key} : socket,
    x:19.5+i*pitch+Math.floor(i/6)*gap+(pitch-14.4)/2,y:h*.59-6,w:14.4,h:12,label:false,
  }));
  const half=h<=25;
  const fontSize=half ? 3.5 : panelID?.length===1 ? 6.25 : 5;
  // Even WW24 must fit on a 14.4 mm strip.
  const fontFamily=panelID?.length===2 ? "monospace" : undefined;
  const badgeH=half ? 7 : 13;
  const inset=half ? 3.7 : 6.35;
  const ear=g.kind==="patch" ? 9.5 : 8;
  const mounts=g.kind==="patch" ? [inset,h-inset] : [h/2];
  return {w,h,holes,art:<g>
    <rect x=".6" y=".6" width={w-1.2} height={h-1.2} rx="1" fill={lc?"#38485e":"#222933"} stroke="#080f18" />
    {repeat(2,i=><g transform={`translate(${i?w-ear:ear} 0)`}>
      {mounts.map(y=><g key={y} className="gear-mount" transform={`translate(0 ${y})`}>
        <rect x={-5} y={half?-2.4:-3} width={10} height={half?4.8:6} rx={3} fill="#090d13"/>
        {!compact&&screw(0,0,half?1.9:2.4)}
      </g>)}
      {i===0&&panelID&&<g className="gear-panel-id" transform={`translate(0 ${h/2})`}>
        <rect x={-8} y={-badgeH/2} width={16} height={badgeH} rx={1.6} fill="#93e9d8"/>
        <text dy=".36em" fontSize={half?6:panelID.length>1?7.4:10.5} fontWeight="bold" textAnchor="middle" fill="#0b262c">{panelID}</text>
      </g>}
    </g>)}
    {holes.map(({socket,x,y,w},i)=><g key={socket.key}>
      <rect x={x-.5} y={y-1} width={w+1} height={14} fill={lc?"#356ccd":"#090d13"} rx={.8}/>
      <rect x={x} y={y-(half?6:11)} width={w} height={half?4.7:8} fill="#d9e0e6" />
      <text x={x+w/2} y={y-(half?2:panelID?4.8:5)} fontSize={fontSize} fontFamily={fontFamily} fontWeight={panelID?700:undefined} textAnchor="middle" fill="#102337">{panelID?socket.label:i+1}</text>
    </g>)}
    {!holes.length&&<><path d={`M16 ${h-5}H${w-16}`} stroke="#56606d" strokeWidth="1.2"/>{!compact&&repeat(Math.floor((w-55)/15),i=><rect x={28+i*15} y={h-10} width={11} height={2} rx={1} fill="#111922"/>)}</>}
  </g>};
};

// The PDU has a bank of sideways outlets above four widely spaced outlets.
// On the UPS the fourth outlet in each row is offset to leave room for large plugs.
const unifiPower: Designer = (p,face,compact) => {
  const ups=p.gear.id==="ubiquiti-ups-2u";
  const front=face==="front";
  const holes:Hole[]=[];
  const labels: ReactNode[]=[];
  for(const socket of onFace(p,face)){
    const {key,col,row}=socket;
    const place=(cx:number,cy:number,w:number,h:number,turn?:Hole["turn"])=>{
      holes.push({socket,x:cx-w/2,y:cy-h/2,w,h,label:false,turn});
    };
    if(key==="in1") place(ups?27:17,64,18,18);
    else if(socket.type.startsWith("nema")){
      const upper=!ups&&Number(key.slice(1))<=12;
      const x=ups?83+col*32+(col===3?28:0):upper?65+col*27.3:78+col*91.5;
      const y=ups?23+row*41:upper?22:66;
      place(x,y,27,27,upper?90:0);
      if(!compact) labels.push(<text key={key} x={x} y={y+18.1} textAnchor="middle" fill="#454d54" fontSize="4">{socket.label}</text>);
    } else if(ups) {
      if(key==="m1") place(397,68,16,13);
      else if(key==="p1"||key==="p2") place(key==="p1"?372:397,43,16,13);
    } else if(socket.type==="usb-c") place(12+col*14,14+row*17,5,11,90);
    else if(key==="p1") place(389,72,16,13);
    else if(key==="p2"||key==="p3") place(412,59+row*14,16,13);
    else if(key==="p4") place(57,73,16,13);
  }
  return {w:442.4,h:87.4,holes,art:<g>
    <rect x=".5" y=".5" width="441.4" height="86.4" rx="2" fill="#cdd1d6" stroke="#919ca8"/>
    {ups&&front&&<g>
      {repeat(2,i=><g transform={`translate(0 ${i?80:7})`}>
        <rect x="14" y="-4.2" width="414" height="8.4" rx="4" fill="#a2aab2"/>
        {repeat(5,k=><g transform={`translate(${21+k*81.3} 0)`}>
          <rect y="-2.6" width="75" height="5.2" rx="2.6" fill="#424952"/>
          {!compact&&<path d="M25 -3V3M50 -3V3" stroke="#a2aab2" strokeWidth="1.5"/>}
        </g>)}
      </g>)}
      <circle cx="21" cy="44" r="8" fill="#bbc2cb" stroke="#4176c4" strokeWidth="1.5"/>
      <path d="M21 40V44M19 41.5a3.3 3.3 0 1 0 4 0" fill="none" stroke="#445266"/>
      {!compact&&<text x="34" y="46" fontSize="5" fill="#374455">UPS</text>}
      <path d="M215 37v8a6 6 0 0 0 12 0v-3" stroke="#919ca8" strokeWidth="4" fill="none"/>
      <circle cx="227" cy="38" r="2" fill="#919ca8"/>
    </g>}
    {ups&&!front&&<g>
      <circle cx="27" cy="22" r="9" fill="#394049" stroke="#7f8994" strokeWidth="2"/>
      <circle cx="294" cy="43" r="34" fill="#222831"/>
      <circle cx="294" cy="43" r="20" fill="#b9c1c9"/>
      <circle cx="294" cy="43" r="27" fill="none" stroke="#b9c1c9" strokeWidth="2"/>
      {repeat(3,i=><path transform={`rotate(${i*120} 294 43)`} d="M294 8V24" stroke="#b9c1c9" strokeWidth="3.3"/>)}
      {!compact&&<g fontSize="4" textAnchor="middle" fill="#334153">
        <text x="372" y="33">IN</text><text x="397" y="33">OUT</text><text x="397" y="58">MGMT</text>
      </g>}
    </g>}
    {!ups&&front&&<g>
      <rect x="5" y="54" width="23" height="23" rx="3" fill="#101d32"/>
      <circle cx="16.5" cy="65.5" r="5" stroke="#64bef7" fill="#1e405e"/>
      <circle cx="412" cy="22" r="2.5" fill="#3c444b"/>
      {!compact&&<><text x="16.5" y="82" textAnchor="middle" fontSize="3.6" fill="#334153">PDU Pro</text>
        <circle cx="426" cy="81" r="1.2" fill="#394049"/></>}
    </g>}
    {!ups&&!front&&!compact&&<><text x="21" y="24" fontSize="6" fill="#6e7c89">USP-PDU-Pro</text>{screw(222,81)}{screw(431,81)}</>}
    {labels}
  </g>};
};

// Use the catalog's actual block and row ordering, including fitted management cards.
const power: Designer = (p,face,compact) => {
  const {gear:g}=p;
  if(g.id==="ubiquiti-ups-2u"||g.id==="ubiquiti-usp-pdu-pro")return unifiPower(p,face,compact);
  const desk=g.mount==="desk", apc=g.brand==="APC", ui=g.brand==="Ubiquiti";
  const w=g.mm?.[0]??(desk?171:432), h=g.mm?.[2]??(desk?219:44*g.u);
  const front=face==="front", ups=g.kind==="ups", lcd=front&&ups;
  const ink=ui?"#253041":"#e6e7ea", finish=ui?"#cbd0d5":apc?"#2d3034":"#222832";
  const holes:Hole[]=[], bits:ReactNode[]=[];
  const lines=p.faces[face]?.lines??[];
  const lineWeight=lines.map(row=>Math.max(1,...row.map(b=>b.rows)));
  const total=lineWeight.reduce((a,b)=>a+b,0);
  const top=(lcd&&desk?h*.53:0)+h*.05;
  const left=desk?6:front?(ui?44:apc?64:88):12;
  const height=(h-top-(desk?h*.07:2))/Math.max(total,1);
  let y=top;
  lines.forEach((blocks,j)=>{
    const lineH=lineWeight[j]!*height;
    const weight=blocks.map(b=>b.cols*(b.ports[0]?.type.startsWith("nema")?1.52:1));
    const cell=(w-left-(desk?6:12))/weight.reduce((a,b)=>a+b,0);
    let x=left;
    blocks.forEach((b,k)=>{
      const bw=cell*weight[k]!;
      if(!b.ports.length&&!compact) bits.push(<rect key={j+"s"+k} x={x+2} y={y+lineH*.25} width={bw-4} height={lineH*.5} rx="1" fill="#131b24" stroke="#505964" strokeWidth=".6"/>);
      b.ports.forEach(s=>{
        const cw=bw/b.cols,ch=lineH/b.rows;
        const ac=/^nema|^c13/.test(s.type);
        const sw=Math.min(cw*.84, ch*.83,ac?29:s.type==="cord"?19:16);
        const sh=sw*(s.type.startsWith("usb")?.48:ac?.93:.83);
        const cy=y+(s.row+.5)*ch;
        holes.push({socket:s,x:x+(s.col+.5)*cw-sw/2,y:cy-sh/2,w:sw,h:sh,label:false});
        if(!compact&&ac)bits.push(<text key={s.key} x={x+(s.col+.5)*cw} y={cy-sh/2-1} fontSize={Math.min(3.35,(ch-sh)*.38)} fill={ink} textAnchor="middle">{s.label}</text>);
      });
      x+=bw;
    }); y+=lineH;
  });
  const panelW=desk?w*.62:ui?28:h>55?66:46;
  const panelH=desk?Math.min(50,h*.2):Math.min(32,h*.65);
  const center=desk?w/2:ui?26:apc?w*.28:w*.72;
  return {w,h,holes,art:<g>
    <rect x=".5" y=".5" width={w-1} height={h-1} rx={desk?6:1.75} fill={finish} stroke="#101c29"/>
    {!compact&&repeat(2,i=><g transform={`translate(${i?w-5:5} 0)`}>{screw(0,5)}{screw(0,h-5)}</g>)}
    {lcd?<g>
      {!compact&&!ui&&repeat(desk?19:Math.floor((w-30)/6),i=>desk?<rect x={9} y={h*.72+i*h*.011} width={w-18} height={h*.006} rx={.6} fill="#0b1016"/>:
        <rect x={13+i*6} y={5} width={3} height={h-10} rx={1.2} fill="#101620" />)}
      {!ui&&<rect x={desk?2:11} y={desk?2:h*.12} width={desk?w-4:w-22} height={desk?h*.46:h*.76} rx={2} fill="#292e36"/>}
      <g transform={`translate(${center-panelW/2} ${desk?h*.18:(h-panelH)/2})`}>
        <rect width={panelW} height={panelH} rx={2} fill="#070e19" stroke="#596b78" strokeWidth=".75"/>
        <rect x={panelW*.1} y={panelH*.14} width={panelW*.8} height={panelH*.72} rx=".7" fill={ui?"#113353":"#1d3346"}/>
        <circle cx={panelW*.5} cy={panelH*.5} r={Math.min(panelW,panelH)*.15} stroke="#64bef7" strokeWidth={1} fill="none"/>
      </g>
      {!compact&&!ui&&<><text x={desk?w/2:w*.5} y={desk?h*.128:h*.51} fontWeight="bold" fontSize={desk?8:8.6} textAnchor="middle" fill={apc?"#ed5a53":ink}>{g.brand}</text>
        <text x={desk?w/2:w*.5} y={desk?h*.46:h*.65} fontSize={desk?5:4.5} textAnchor="middle" fill={ink}>{g.model}</text>
        {repeat(3,i=><circle cx={desk?center-13+i*13:center+panelW*.72} cy={desk?h*.18+panelH+8:h*.5+(i-1)*8} r={desk?2.6:2} fill="#0e151d" stroke="#818d99" strokeWidth=".6"/>)}</>}
    </g>:front&&<g>
      {ui?<rect x="10" y="12" width="25" height="25" rx="3" fill="#0d2942"/>:<>
        <text x={left*.5} y={h*.35} fontSize="7" fontWeight="bold" textAnchor="middle" fill={apc?"#f86057":ink}>{g.brand}</text>
        <rect x={left*.5-10} y={h*.5} width="20" height="12" rx="1" stroke="#0a1119" fill={apc?"#0c1820":"#b63332"}/>
      </>}
    </g>}
    {bits}
  </g>};
};
export const facilities: Designer = (p,face,compact,panelID) => {
  if(face==="side")return;
  if(p.gear.category==="wifi")return wifi(p,face,compact);
  if(p.gear.category==="cabling"||p.gear.kind==="shelf")return rails(p,face,compact,p.gear.kind==="patch"?panelID:undefined);
  if(p.gear.category==="power")return power(p,face,compact);
};
