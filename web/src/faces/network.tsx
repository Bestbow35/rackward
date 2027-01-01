import type { Designer } from "./plan";
import { Drawing } from "./netDrawing";
import { mikrotik } from "./netMikrotik";
import { gateway } from "./netISP";
import { access } from "./netAccess";
import { etx102 } from "./netEtx102";
import { freePro } from "./netFreePro";
import { keyyo } from "./netKeyyo";
import { oneAccess } from "./netOneAccess";
import { rad } from "./netRad";
import { uniFi } from "./netUniFi";

function catalyst(p: Drawing) {
  const {compact} = p;
  const full = !!p.socket("p48"), poe = !!p.socket("p1")?.poe;
  p.w=445;p.h=45;
  p.chassis("#424b53",true);
  p.box(1.48,1.7,442,7.13,"#343e47");
  if (!compact) {
    p.text(10.73,5.37,"CISCO",3.52);
    p.text(441,5.5,"Catalyst 2960-X Series",2.91,p.ink,"end");
    p.box(18.5,3.3,3.7,3.65,"#131d21",.37,"#cbd5da");
    ["SYST","STAT","RPS","DUPLX","MAST","SPEED","STACK",poe?"PoE":" "].forEach((tag,i)=>{
      const x=23.35+Math.floor(i/2)*7.9,y=2.51+(i%2)*3.1;
      p.box(x,y,7.1,2.4,"#7c8b95",.77);
      p.text(x+3.46,y+1.23,tag,1.53,"#13232e");
    });
    p.box(119.4,3.55,274.5,3.45,"#8596a1");
    p.text(141,5.21,"C2960X   "+(full?"48":poe?"24 PoE+":"24"),2.62,"#142d37");
    p.mark(<path d={Array.from({length:82},(_,i)=>`M${165+i*2.75} 3.48l-2.4 3.62`).join("")} stroke="#152c35" strokeWidth=".71"/>);
    p.text(110,5,"USB",1.89);
    p.box(5.2,38,10.13,4,"#f1cb59");
    p.text(10.3,40,"MGMT",2,"#1e2e35");
    p.box(15.48,38,13.21,4,"#90cada");
    p.text(22,40,"CONSOLE",1.92,"#132936");
  } else {
    p.box(4.09,2.08,21.17,6.67,"#6635bf",1.3);
    p.text(14.71,5.47,"MGMT",4.39);
  }
  p.put("c1",61,5,7.4,5.15);
  p.put("u1",78,5,13.9,5.15);p.put("u2",98,5,13.9,5.15);
  p.put("m1",14.58,16.12,14.67,12.1,180);
  p.put("c2",14.58,30.11,14.67,12.1);
  p.vent(26,10.96,full?1:57,8,3.14);
  p.vent(385.73,10.96,3,8,3.14);
  p.vent(417.11,10.96,1,8,3.14);
  const banks = full?[33.53,123.64,213.75,303.86]:[213.75,303.86];
  banks.forEach((start,bank)=>{
    p.box(start-7.81,10.08,84.8,26.83,"#a8b0af",.63,"#1c282e");
    p.box(start-7.27,38,84.48,4.57,poe?"#f8d964":"#bfc9cd",.91);
    for(let i=0;i<12;i++){
      const n=bank*12+i+1, lower=i%2, x=start+Math.floor(i/2)*13.85;
      p.put("p"+n,x,16.63+lower*13.57,13.62,11.86,lower?0:180);
      if (compact) {
        const crowded=full && x>51 && x<110;
        p.text(crowded?x+(lower?3.5:-3.5):x,lower||crowded?40.31:6.71,String(n),crowded?3.65:4.32,lower||crowded?"#112233":"white");
      }
      else p.text(x+(lower?3.3:-3.3),40.28,String(n),2.42,"#212530");
    }
  });
  for (let i=0;i<2;i++){
    const x=403.31+i*26.68;
    p.box(x-8.42,10.13,16.87,26.06,"#263039");
    p.box(x-10.69,38,21.38,4.58,"#bfc9cd");
    for(let j=0;j<2;j++){
      const key="s"+(1+i*2+j);
      p.put(key,x,16.86+13.19*j,15.54,10.86);
      p.number(key,x+(compact?0:j?4:-4),!compact||j?40.26:6.46,compact&&!j?"white":"#142431",2.76,4.25);
    }
  }
}

function managed(p: Drawing) {
  const {id,compact} = p;
  const brocade=id.startsWith("brocade"), centec=id.startsWith("centec");
  const count = p.socket("p48")?48:24;
  p.chassis(centec?"#e8e8ec":brocade?"#3e4145":"#45494d",!centec);
  if (!compact) {
    const left=brocade?67:centec?53:12;
    p.text(left,6,p.p.gear.brand.toUpperCase(),4.3,p.ink,"start");
    p.text(left,11,p.p.gear.model,2.9,p.ink,"start");
    ["PWR","SYS","LINK"].forEach((s,i)=>{
      p.dot(left+2+i*9,23,1.15,"#263438","#939da5");
      p.text(left+2+i*9,27,s,2);
    });
  }
  for(const block of p.p.faces.front!.lines.flat()) {
    const first = block.ports[0]?.key;
    for(const s of block.ports) {
      const row=s.row, c=s.col;
      const start = brocade?count===48?105:235:centec?145:165;
      const step=brocade?13.38:15.15;
      let x:number;
      if(first==="p1") {
        x=start+c*step+Math.floor(c/6)*3.9;
        if(!row && !(c%6)) p.box(x-step/2,8.35,step*6,27.28,s.poe?"#eec064":"#acbac4");
      } else if (first==="s1") x=(brocade?34:centec?351:408)+c*18;
      else if(first==="p25") x=367;
      else if(first==="p27") x=386;
      else if(first==="u1") x=36;
      else x=13.7;
      const key=s.key;
      p.put(key,x,row?29:15,first==="p1"?step-.46:undefined,undefined,row?180:0);
      p.number(key,x,row?39:5.5,p.ink,2.7,s.label.length>3?3.8:4.35);
    }
  }
  if(brocade && count===24) p.vent(113,10,31,8,3);
  if(!brocade&&!centec) {
    p.vent(55,10,30,8,3.36);
    p.box(377,8,40,.75,"#79acdd");
  }
}

function smallSwitch(p: Drawing) {
  const {id,compact,w}=p;
  const poe=id.endsWith("108pe"), netgear=id.startsWith("netgear");
  p.chassis(netgear?"#26303b":poe?"#424748":"#313d48",true);
  if(!compact){
    p.text(2.6,2.96,netgear?"NETGEAR":"tp-link",3.44,p.ink,"start");
    p.text(w-2,3,p.p.gear.model,2.4,p.ink,"end");
    if (poe) {
      p.text(17.67,3.09,"8-Port Gigabit Easy Smart Switch with 4-Port PoE+",1.97,p.ink,"start");
      p.text(78.8,2.42,"Link/Act   Green 1000 Mbps   Amber 10/100 Mbps",1.49,p.ink,"start");
      p.text(78.8,4.02,"PoE Status   On / Off",1.36,p.ink,"start");
    } else p.text(30,3,"8-Port Gigabit Ethernet Switch",2.25,p.ink,"start");
    for (let i=0;i<(poe?2:1);i++) {
      p.dot(7.7,10.28+i*5.42,1.69,"#1c2626","#b0bab6");
      p.dot(7.7,10.28+i*5.42,1.04,"#58665f");
      p.text(7.7,13.33+5.42*i,i?"PoE Max":"Power",1.44);
    }
    if (id.endsWith("e")){
      p.dot(150.15,14.26,1.19,"#101819","#828988");
      p.text(150.15,20.49,"Reset",1.98);
    }
  }
  const cy=netgear?14.1:11.6;
  for(let bank=0;bank<2;bank++) {
    p.box(14.3+64.95*bank,cy-6.5,64.4,12.84,"#c4c8c6",.18,"#d7d7d7");
    for(let j=0;j<4;j++) {
      const k="p"+(1+4*bank+j), x=22.38+64.95*bank+16.03*j;
      p.put(k,x,cy,15.49,12.22);
      p.number(k,x,cy+8.76,p.ink,2.13,3.64);
    }
  }
  if (poe && compact) {
    p.box(14.32,3.65,64.32,1,"#f6cc58");p.text(46.43,2,"PoE+",2.84,"#fff0ae");
  } else if(poe){
    p.mark(<path d="M22.38 21.64V23H42M50 23H70.55V21.64" fill="none" stroke="#f8fafc" strokeWidth=".23"/>);
    p.text(46,23,"PoE",1.95);
  }
}

function power(p: Drawing) {
  const {w,h,id,compact} = p;
  const rack=p.p.gear.mount==="rack19";
  p.chassis(rack?"#939ca3":"#343a42",!rack);
  if (rack) {
    p.put("in1",37,h/2);
    if(p.socket("in2")) p.put("in2",118,h/2,40,17);
    p.vent(158,10,50,7,3.6);
    p.fan(393,h/2);
  } else {
    p.put("in1",w-17,h/2);
    if (!compact) {
      p.text(w-17,h/2+8.3,"DC IN",2.25);
      p.text(24,h/2,p.p.gear.model,3.1);
      if (id.endsWith("er605")) p.vent(48,6,16,5,3);
    }
  }
  p.screw(5,5); p.screw(w-5,h-5);
}

function firewall(p: Drawing) {
  const {id,w,h,face,compact} = p;
  const apu=id.startsWith("pc-engines"), vp=id.endsWith("vp2420"), fw=id.endsWith("fw4b");
  p.chassis(apu?"#434b53":"#30353a",true);
  if(!compact && !apu) for(let x=3;x<w-3;x+=3.1) p.box(x,1.1,1.64,4.4,"#181f24");
  p.screw(3.1,h-4);p.screw(w-3.1,h-4);
  const cy=apu?13:h*.54;
  if (apu) {
    p.put("c1",23,cy);p.put("in1",139,cy);
    p.put("u1",112,cy-3.5);p.put("u2",112,cy+3.5);
    for(let i=0;i<3;i++) {
      const k="p"+(1+i), x=52+16*i;
      p.put(k,x,cy);p.number(k,x,23);
    }
    if(!compact) for(let i=0;i<3;i++) p.dot(66+5*i,3,1,"#181f25","#83969a");
    return;
  }
  if (face==="rear") {
    const start=vp?22:fw?14:50;
    const dx=vp?23:fw?19:16;
    for(let i=0;i<4;i++) {
      const key="p"+(i+1),x=start+dx*(vp||fw?3-i:i);
      p.box(x-7.6,cy-6.8,15.2,13.6,"#a3abb4");
      p.put(key,x,cy);p.number(key,x,cy+10);
    }
    if(!vp&&!fw) {
      p.put("u3",12,cy-3.5);p.put("u4",12,cy+3.5);
      p.put("v1",31,cy-4);p.put("v2",31,cy+4);
    }
    p.put("in1",w-14,cy);
    p.number("in1",w-14,cy+10);
  } else {
    const x=vp?40:fw?30:82;
    p.put("u1",x,cy-3.5);p.put("u2",x,cy+3.5);
    p.number("u1",x,cy+10);
    if (fw) {
      p.put("a1",12,cy); p.put("c1",50,cy);
      p.put("v1",72,cy); p.put("v2",90,cy);
      p.number("c1",50,cy+10);p.number("v1",81,cy+10);
    } else if(vp) {
      p.put("v1",16,cy); p.put("v2",63,cy);
      p.put("u3",83,cy); p.put("c1",101,cy);
      p.number("v1",16,cy+10);p.number("v2",63,cy+10);
      p.number("u3",83,cy+10);p.number("c1",101,cy+10);
    } else {
      p.put("d1",103,cy);
      p.number("d1",103,cy+10);
      if (!compact) p.vent(9,8,13,6);
    }
    p.dot(w-12,cy,4.14,"#19252b","#8493a3");
    if (!compact) {
      p.dot(w-12,cy,2.9,"#353f4a","#91b7d3");
      p.text(w-12,cy+8.6,"PWR",2.15);
    }
  }
}

function router(p: Drawing) {
  const {w,h,face,id,compact}=p;
  if(id.endsWith("er605")) {
    p.chassis("#3b4349",true);
    p.put("u1",40,13);
    for(let i=0;i<5;i++){
      const x=60+i*17;
      p.put("p"+(1+i),x,13);
      p.text(x,21.5,compact?String(i+1):i===0?"WAN":i<3?"WAN/LAN":"LAN",compact?3.8:2.37);
    }
    if(!compact) {
      p.text(5,5,"tp-link",4.15,p.ink,"start");p.text(5,10,"ER605",2.55,p.ink,"start");
      p.text(40,21,"USB",2);
      p.dot(143,14,1.1,"#17242b");p.text(143,21,"Reset",2);
      p.box(52,3.5,16,1.1,"#4787cb");p.box(69,3.5,33,1.1,"#adc3cd");
    }
  } else {
    p.chassis("#262d32",true,3.5);
    p.vent(8,3,Math.floor((w-16)/3.2),3);
    if(face==="front") {
      p.box(w/2-29,h/2,58,1.7,"#428ee2");
      if(!compact) p.text(w/2,h-11,"GL.iNet",5);
    } else if(face==="rear") {
      p.row(p.sockets,36,w-36,h*.55,6,h*.55+10);
      if(!compact) p.text(w/2,h-7,"GL-MT6000",2.95);
    } else p.put("u1",w/2,h*.6);
  }
}

// Only exact gear models get a drawing. A model with changed sockets or a
// future variant falls back to Rackward's own face instead of dropping ports.
export const network: Designer = (preset,face,compact) => {
  const {gear}=preset;
  if (gear.category!=="network" || gear.mount==="din" || gear.own || gear.id.startsWith("nb/")) return;
  if (face!=="front" && !preset.faces[face]) return;
  const p=new Drawing(preset,face,compact);
  const {id}=p;
  if (access(p) || etx102(p) || rad(p) || (gear.kind==="router" && (keyyo(p) || oneAccess(p) || freePro(p) || gateway(p)))) {
    // At this density, even the map can show copper contacts and cage rails.
    const plan=p.finish();
    if (plan && compact) plan.showContacts=true;
    return plan;
  }
  if(id.startsWith("ubiquiti-")) uniFi(p);
  else if(id.startsWith("mikrotik-")) mikrotik(p);
  else if(/^(generic-firewall-|pc-engines-|protectli-)/.test(id)) firewall(p);
  else if(id==="gl-inet-gl-mt6000") router(p);
  else if(id.startsWith("fortinet-fs-124g")) forti(p);
  else if(face==="rear") power(p);
  else if(id.startsWith("cisco-2960x")) catalyst(p);
  else if(id.startsWith("brocade-")||id.startsWith("centec-")||id==="cisco-sg300-28") managed(p);
  else if(id==="tp-link-er605") router(p);
  else if(id.startsWith("netgear-")||id.startsWith("tp-link-tl-")) smallSwitch(p);
  else return;
  return p.finish();
};

// FortiSwitch 124G quick-start guide, pp. 8–15. The FPOE model has the
// same cut-outs, but distinguishes ports 1–8 from the other sixteen.
function forti(p: Drawing) {
  const {compact,w,h} = p;
  const poe=!!p.p.gear.poe;
  p.chassis("#eeeff1");
  if (p.face==="rear") {
    p.box(12,5,w-24,h-6,"#dfe0e3",0,"#a6afb7");
    p.put("in1",398,23,34,23);
    for(const x of [128,316]) p.screw(x,7);
    p.screw(357,20);
    if(!compact) p.text(398,38,"100–240V AC  50/60 Hz",2.1);
    return;
  }
  p.box(5,3.8,w-10,h-7.6,"#e5e7e9",1.3,"#aab2bb");
  p.put("c1",94,28,16,14,180);
  p.put("u1",346,28,6,14,90);
  if (!compact) {
    p.text(26,11,"FORTINET",6.3);
    p.text(434,6.8,p.p.gear.name!,2.9,p.ink,"end");
    p.text(94,18.3,"CONSOLE",2.48);
    p.text(346,38,"USB",2);
    p.dot(125,33,1.05,"#343c42");
    ["PWR","ALARM","BT/BLE",...(poe?["PoE MAX"]:[])].forEach((tag,i)=>{
      p.box(106.5,17+i*5,2.1,1.25,"#727880");p.text(110.5,17.5+i*5,tag,2.1,p.ink,"start");
    });
    p.text(366,25,"LINK / ACT",2.12);
    p.vent(357,29,6,2,3.2,"#606770");
    if (poe) {
      p.text(164,6,"PoE 90 W",2.4,"#bf2526");
      p.text(266,6,"PoE 30 W",2.4,"#bf2526");
    }
  }
  for(let i=0;i<24;i++) {
    const x=140+68*Math.floor(i/8)+15.9*Math.floor(i%8/2);
    const key="p"+(1+i), lower=i%2;
    if (!(i%8)) p.box(x-8.3,9,64.4,26.4,"#b5bbc1",.3,"#5d666e");
    p.put(key,x,lower?29.4:15.15,15.46,12,lower?180:0);
    if(poe&&!lower&&!compact) p.number(key,x,22,p.ink,1.8);
    else p.number(key,x,lower?38:7,p.ink,2.4,4.1);
  }
  for(let j=0;j<6;j++){
    const x=387+19*Math.floor(j/2), lower=j%2;
    p.put("s"+(1+j),x,lower?29.4:14.5,15.9,10.8);
    if(compact)p.number("s"+(1+j),x,lower?38:7);
    else p.number("s"+(1+j),x+(lower?3.5:-3.5),38,p.ink,2.4);
  }
}
