import type { Drawing } from "./netDrawing";

// Socket centres follow the front views from the catalog sources. For CRS305
// the manufacturer's outline has the short edge across the Ethernet jacks.
function crs305(p: Drawing) {
  p.w=115; p.h=27.5;
  p.chassis("#e1e2e1");
  if (p.face==="rear") {
    p.put("in1",15,14);
    p.put("in2",39,14);
    p.vent(62,5.5,15,5,3.3);
    if (!p.compact) {
      p.text(15,22.4,"DC1",2.3); p.text(39,22.4,"DC2",2.3);
    }
    return;
  }
  p.put("p1",14.95,12.25,17.3,14.3);
  p.text(14.95,3.15,p.compact?"ETH":"PoE in",p.compact?3.3:2.52);
  if (!p.compact) p.text(14.95,22.17,"ETH/BOOT",2.42);
  [34.55,54.85,75.15,95.45].forEach((x,i)=>{
    const k="s"+(1+i);
    p.put(k,x,13.9,16.5,11);
    p.number(k,x,22.43,p.ink,2.62,4.05);
  });
  p.mark(<path d="M26.3 7V5.18H60M70 5.18H103.7V7" fill="none" stroke="#34404a" strokeWidth=".26"/>);
  p.text(65,5,"SFP+",p.compact?3.42:2.64);
}

function rb5009(p: Drawing) {
  p.h=21.5;
  p.chassis("#34393e",true,.65);
  p.box(13.45,.12,193.1,21.2,"#373b3f",.36,"#697078",.18);
  for (const x of [.65,207.6]) {
    p.box(x,3.88,11.7,13.66,"#19242a");
    p.box(x,2.38,11.7,1.66,"#5b6268");
    p.box(x,17.04,11.7,1.72,"#50575c");
    if (!p.compact) for (let i=0;i<5;i++) p.box(x+.82+i*2.16,4.28,.88,12.36,"#393e44");
  }
  p.box(15.7,1.37,5.11,11.92,"#181d22",.37,"#6a747b");
  p.put("in1",27.15,7.37,10.76,11.95);
  p.put("s1",44,7.1,15.92,10.78);
  p.put("u1",62,7.32,14.3,6.6);
  p.text(44,17.4,"SFP+",p.compact?3.7:2.6);
  if (!p.compact) {
    p.mark(<text x="0" y=".7" textAnchor="middle" fill={p.ink} fontSize="2.18" transform="translate(18.34 7.36) rotate(-90)">RESET</text>);
    p.text(62,17.4,"USB",2.52); p.text(24,19.28,"24-57 V DC",1.72);
    [18,26].forEach((x,i)=>{ p.dot(x,15.6,.85,"#212a32","#a6b0bd");p.text(x+2.55,15.6,String(1+i),1.6); });
  }
  for(const x of [72,136.7]) p.box(x,.16,62.88,14.08,"#9da4ac",.26,"#d7dbe0");
  [80,95.7,111.3,127,144.51,160.19,175.9,191.58].forEach((x,i)=>{
    p.put("p"+(1+i),x,7.02,15.2,12.95);
    p.text(x,17.54,!i&&!p.compact?"2.5G":String(1+i),p.compact?4.04:2.6);
  });
}

function hex(p: Drawing) {
  p.chassis("#464e53",true);
  if (p.face==="side") {
    p.put("u1",44,14,6,14,90); p.put("d1",55,14,3,15,90);
    p.vent(6,5,8,6,3,"#171f25");
    return;
  }
  p.box(16,2,94,24,"#b8c0c3",1);
  p.box(93,4,15.2,21,"#ef9346");
  p.box(35,7.5,72.5,13.9,"#d1d1cb");
  p.put("in1",10,14,8,8);
  p.put("s1",25.7,15,15,10.5);
  p.text(25.7,5.15,"hEX S",3.9,"#414c55");
  for(let i=0;i<5;i++) {
    const x=42.9+i*14.14;
    p.put("p"+(i+1),x,14.5,13.35,12.5,180);
    p.text(x,5.15,String(i+1),p.compact?4:2.9,"#222c35");
  }
  if (!p.compact) {
    p.text(10,6.8,"POWER",1.8);p.text(25.7,23.2,"SFP",2.2,"#17212b");
    p.text(43,23.4,"PoE in",2.16,"#202a34");p.text(99.5,23.4,"PoE out",2.16,"#202a34");
  }
}

function back(p: Drawing) {
  const {id,h,w,compact} = p;
  const dual=id.includes("ccr2004"), passive=id.includes("crs309");
  p.put("in1",dual?30:passive?65:id.includes("crs326")?415:36,passive?29:h/2);
  if (dual) {
    p.put("in2",110,h/2);
    p.fan(170,21);p.fan(385,21);
  }
  if (dual||passive) {
    const left=dual?204:87;
    p.box(left,2,160,h-4,"#5b6268");
    if (!compact) for(let j=0;j<23;j++) p.box(left+1+j*7,2.2,2,h-4.4,"#acb0b3");
  } else {
    p.fan(142,h/2);
    p.vent(189,14,25,5,3.6,"#3d4347");
    p.vent(305,14,14,5,3.6,"#3d4347");
  }
  p.screw(8,5); p.screw(w-8,5);
}

function router(p: Drawing) {
  const {id,w,compact} = p;
  const ccr=id.includes("ccr2004"), small=id.includes("crs309");
  if (!compact) {
    p.text(w-5,5,ccr?"Cloud Core Router":"Cloud Router Switch",small?5:6.4,p.ink,"end");
    p.text(w-5,10,p.p.gear.model,2.79,p.ink,"end");
    p.text(w-5,38,"MikroTik",4.45,p.ink,"end");
  }
  if (ccr||small) {
    if (ccr) {
      for(let i=0;i<2;i++) {
        p.put("s"+(i+13),21,15+14.2*i,15,11);
        p.number("s"+(13+i),10,15+14.2*i);
      }
      p.vent(13,3,67,1,4.2);
      p.put("c1",286,15);p.put("p1",286,29,14.5,12,180);
      if(!compact) {
        p.text(286,6,"CONSOLE",2.3);
        p.text(286,38,"ETH/BOOT",2.3);
        ["USER","PWR 1","PWR 2"].forEach((t,i)=>{p.dot(303,14+6*i,1.4,"#323c46");p.text(307,14+6*i,t,2.4,p.ink,"start");});
      }
    } else {
      p.vent(8,7,59,2,3.35);
      p.vent(28,3.6,51,1,3.35);
      p.vent(203,14,13,1,3.35);
      p.put("p1",195,28.5);
      p.put("c1",223,28.5);
      if (!compact) {p.text(195,38,"PoE/BOOT");p.text(223,38,"CONSOLE");}
    }
    for (let i=0;i<(ccr?12:8);i++) {
      const x=(ccr?42:31)+i*19.7;
      p.put("s"+(i+1),x,29,15.45,10.5);
      p.text(x,38.2,compact?String(i+1):"SFP+ "+(i+1),compact?4.8:2.5);
      if (!compact) for(const offset of [-4.7,4.7]) {
        p.box(x+offset-1.1,19.4,2.2,2.15,"#393e44");
        p.text(x+offset,17,offset<0?"ACT":"10G",1.87);
      }
    }
  } else {
    const poe=id.includes("328");
    if (poe) p.box(56,6.9,206,3.7,"#ffbf63");
    else if (!compact) p.text(20,8,"MikroTik",4.5);
    for (let i=0;i<24;i++) {
      const k="p"+(i+1), x=(poe?72:46)+Math.floor(i/8)*(poe?70:64)+Math.floor(i%8/2)*14.55;
      const bottom=i%2;
      if (!(i%8)) p.box(x-7.5,9,58.8,26.4,"#c1c6c8",.25,"#7f8990");
      p.put(k,x,bottom?29:15.6,14.3,11.8,bottom?180:0);
      p.number(k,x,bottom?38.5:6.05);
    }
    const start=poe?280:237;
    for(let i=0;i<(poe?4:2);i++) {
      const k="s"+(i+1), lower=!poe||i%2===1,x=start+(poe?Math.floor(i/2):i)*18.7;
      p.put(k,x,lower?29:15);
      p.number(k,x,lower?38.5:6.05);
    }
    p.put("c1",poe?317:25,29);
    p.number("c1",poe?317:25,38.5);
    if(!compact && poe){p.dot(329,30,1.6,"#34404d");p.dot(339,30,1.6,"#34404d");p.text(329,26,"RST",2);p.text(339,26,"PWR",2);}
  }
}

function crs310(p: Drawing) {
  if(!p.compact) {
    for(const [x,n] of [[6,17],[149,11]] as const) {
      for(let j=0;j<n;j++) p.mark(<path d={`M${x+j*4} 6l${j%4>=2?4:-4} 7`} stroke="#343a40" strokeWidth="1.1"/>);
    }
    p.text(7,18,"MikroTik   /   CRS310-8G+2S+IN",3,p.ink,"start");
    p.dot(26,31,1.34,"#313d48");p.text(26,38,"RESET",2.3);
  }
  p.put("in1",59,30);
  p.put("u1",70,30,6.1,14,90);
  p.number("in1",59,39);p.number("u1",70,39);
  for(let i=0;i<8;i++) {
    const key="p"+(i+1), x=87.5+Math.floor(i/2)*14.6;
    p.put(key,x,i%2?16:30,14.3,12,i%2?0:180);
    p.number(key,x,i%2?6.6:39);
  }
  for (let i=0;i<2;i++) {
    p.put("s"+(i+1),149+i*19,30);
    p.text(149+i*19,39,"SFP+ "+(i+1),p.compact?3.8:2.74);
    if(!p.compact){p.dot(145+i*19,21,1.25,"#29313a");p.dot(153+i*19,21,1.25,"#29313a");}
  }
}

export function mikrotik(p: Drawing) {
  if (p.id.includes("crs305")) crs305(p);
  else if (p.id.includes("rb5009")) rb5009(p);
  else if (p.id.endsWith("hex-s")) hex(p);
  else {
    p.chassis("#e4e6e7");
    if (p.face==="rear") back(p);
    else if (p.id.includes("crs310")) crs310(p);
    else router(p);
  }
}
