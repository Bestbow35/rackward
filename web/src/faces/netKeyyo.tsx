import type { Drawing } from "./netDrawing";

const white="#f3f4f4", black="#111316", steel="#474a50", led="#374243";

// The manuals show the panels but do not give dimensions. Work in drawing
// units and frame only the chassis, including the bases of pivoting aerials.
function base(d: Drawing, fill: string) {
  d.box(.5,.5,d.w-1,d.h-4,fill,1.8,"#62666c",.7);
  for (const x of [10,d.w-26]) d.box(x,d.h-3.5,16,3,black,1);
}

function kros600(d: Drawing, rear: boolean, wifi6: boolean) {
  const small=d.compact;
  d.w=246; d.h=50;
  base(d,"#101114");
  if (!rear) {
    d.put("u1",17,31,16,7);
    d.text(17,21,"USB",3.6,white);
    const tags=["⏻","1","2","3","3","2","1","4G","5GHz","2.4GHz","NET","i"];
    tags.forEach((s,i)=>{
      const x=48+13.5*i;
      d.text(x,21,s,3.2,white);
      d.dot(x,29,2.1,led,"#666e70");
    });
    for (const [i,label] of ["LAN","WAN","Wi-Fi"].entries()) {
      const x=[75,115.5,162.75][i]!;
      d.box(x-13,15,26,.4,"#adb4b7");
      d.text(x,11,label,3.3,white);
    }
    d.dot(228,32,3.2,"#292d31","#989b9c");
    d.text(228,21,"◐",5,white);
    return;
  }
  for (const x of wifi6?[14,93,153,232]:[14,68,123,178,232]) {
    d.dot(x,8.5,4.1,"#efad52","#8a531f");
    d.dot(x,8.5,2,"#824926");
    d.dot(x,8.5,.9,"#f8cb78");
  }
  if (small) d.text(41,8.5,wifi6?"RK606lw":"RK600lw",6.4,white);
  d.put("in1",14,29,11,11);
  d.box(28,19,83,18,"#52555a",.8);
  d.box(136,19,42,18,"#52555a",.8);
  const tags=["LAN 1","LAN 2","LAN 3","WAN 3","WAN 2","WAN 1"];
  [39,59.5,80,100.5,147,167].forEach((x,i)=>{
    d.put(["p1","p2","p3","p6","p5","p4"][i]!,x,28,small?19:17,small?15:14);
    d.text(x,41,tags[i]!,small?5.7:3.8,white);
  });
  d.dot(123,30,2.3,"#6e737a");
  d.put("s1",196,28,18,12);
  d.put("u2",230,31,16,7);
  for (const [x,label] of [[14,"DC IN"],[123,"RESET"],[196,"SFP"],[230,"USB"]] as const)
    d.text(x,41,label,small?4.7:3.5,white);
}

function kros900(d: Drawing, rear: boolean) {
  const small=d.compact;
  d.w=small?230:282; d.h=small?53:46;
  d.chassis("#28282e",true,1.6);
  if (!rear) {
    d.box(7,4,210,38,"#38383e",3,black,.7);
    d.box(87,4,130,38,"#191a20",3);
    d.vent(89,6,56,15,2.25,"#45454b");
    d.text(22,23,"KROS",6.5,"#babfc5");
    for (const [i,text] of ["ACT","LINK","ACT","LINK"].entries()) {
      const y=[14,19,26,31][i]!;
      d.text(41,y,text,3,white);
      for (let j=0;j<4;j++) d.dot(51+5*j,y,1,"#66686c");
    }
    for (let j=0;j<4;j++) {
      d.text(51+5*j,10,String(j%2*2+2),2.8,white);
      d.text(51+5*j,36,String(j%2*2+1),2.8,white);
    }
    d.text(53.5,6.6,"LAN",2.5,white);
    d.text(63.5,6.6,"WAN",2.5,white);
    d.box(225,4,52,38,"#3d3d44",1);
    d.text(251,12,"KROS",6.4,"#c4c6cf");
    for (const x of [235,244,253]) d.dot(x,19,1,led);
    d.dot(235,33,2.6,"#73333d",black);
    d.text(235,39,"RESET",2.6,white);
    d.dot(265,33,5,"#993841",black);
    d.text(265,33,"⏻",5,"#d07b83");
    return;
  }

  d.vent(4,8,3,5,3.2,black);
  d.vent(116,11,4,8,3.2,black);
  d.vent(137,8,11,3,3.2,black);
  d.vent(184,33,28,2,3.2,black);
  d.box(5,3,9,3,black,1.5);
  d.put("in1",9,36,11,11);
  const left=small?29:30;
  d.put("m1",left,14,16,12);
  d.text(left,4.6,"IPMI",small?5:3.5,white);
  d.put("u1",left,28,15,6);
  d.put("u2",left,37,15,6);
  // LAN and WAN each start at 1 on the bottom row.
  for (let col=0;col<4;col++) {
    const x=(small?53:55)+col*(small?21:16);
    for (const top of [true,false]) {
      const n=2*col+(top?2:1);
      const y=top?14:small?35:31;
      d.put("p"+n,x,y,small?19:15,small?15:12,top?0:180);
      d.text(x,top?3.7:small?47:41,(n>4?"WAN ":"LAN ")+(n>4?n-4:n),small?5.5:3.4,white);
    }
  }
  const vga=small?145:154;
  d.put("v1",vga,35,20,10);
  if (!small) for (const x of [vga-13,vga+13]) d.screw(x,35);
  d.text(vga,25,"VGA",small?4.5:3.2,white);
  const card=small?165:182, width=small?59:86;
  d.box(card-2,4,width+4,25,black,1);
  d.box(card,6,width,21,"#aaa8a7",.7,"#777677");
  for (const x of [card+8,card+width-8]) {
    d.dot(x,16,5.5,"#313239",steel);
    d.dot(x,16,2.2,black);
  }
  for (const y of [13,19]) d.dot(card+width*.62,y,1.4,led);
  d.text(card+width*.39,16,"4G",small?6:4,black);
  if (small) d.text(192,40,"RK900l",8,white);
}

// Both models have two cages and four copper ports. LAN 3 becomes
// TP-WAN by configuration, with no second opening for a cable.
const keys=["s1","s2","p4","p3","p2","p1"];
const names=["WAN 1","LAN 4","WAN 2","LAN 3","LAN 2","LAN 1"];
const blue="#4c87cc", yellow="#ecac54";

function kros507(d: Drawing, rear: boolean) {
  if (d.compact) {
    // Read the upright panel from top to bottom, then lay it out left to right.
    d.w=240; d.h=49;
    d.box(1,1,238,47,"#e1ddda",23,"#8d8a87",.6);
    d.box(5,4,230,41,"#1d1b1b",20);
    d.text(27,18,"RK507lw",6.5,white);
    d.put("u1",27,32,15,6);
    for (const [i,key] of keys.entries()) {
      const x=57+24*i+(i>1?12:0);
      d.put(key,x,23,20,i<2?13:15);
      d.text(x,11,names[i]!,6.5,white);
      d.box(x-10,32,20,1.5,i===0||i===2?blue:yellow);
      if (i===3) d.box(x-10,32,10,1.5,blue);
    }
    d.text(69,39,"10G",5,white);
    d.text(141,39,"TP-WAN",5,white);
    d.text(177,39,"1G",5,white);
    d.put("in1",213,24,11,11);
    return;
  }
  d.w=76; d.h=260;
  d.box(2,246,72,13,"#bdb9b6",5);
  d.box(4,1,68,250,"#e2dfdc",34,"#adaaac",.55);
  d.box(9,6,58,rear?240:180,rear?"#1d1b1b":"#4e4848",29);
  if (!rear) {
    d.vent(20,190,10,9,4,"#aba8a6");
    d.dot(38,210,16,"#f6f5f4","#ceccc8");
    d.text(38,208,"Bouygues",4.6,"#2484b8");
    d.text(38,215,"Pro",5.5,steel);
    for (const [y,label] of [[24,"⏻"],[42,"Internet"],[61,"Wi-Fi"],[97,"LAN"],[119,"WAN"],[139,"4G"],[159,"i"]] as const) {
      d.dot(38,y,8,"#3a3637","#969290");
      d.text(38,y,label,label.length>3?3.6:5,white);
    }
    for (const [y,label] of [[77,"WPS"],[174,"Reset"]] as const) {
      d.box(28,y-3.5,20,7,"#292727",3);
      d.text(38,y,label,3.6,white);
    }
    for (const [i,n] of [1,2,4,3].entries()) d.text(i%2?48:28,i<2?90:104,String(n),3.7,white);
    return;
  }
  d.vent(21,17,9,8,4,"#0e0d0e");
  for (const x of [12,59]) d.vent(x,39,2,42,4,black);
  d.put("u1",39,68,15,6);
  d.text(25,68,"USB",3.3,white);
  d.box(31,128,16,65,"#dcd7d4",.7);
  for (const [i,key] of keys.entries()) {
    const y=[84,104,137,153,169,185][i]!;
    d.put(key,39,y,i<2?12:13,i<2?17:15,270);
    d.text(28,y,names[i]!,3.6,white,"end");
    d.box(29,y-6,1.3,12,i===0||i===2?blue:yellow);
    if (i===3) {
      d.box(29,y-6,1.3,6,blue);
      d.text(28,y+4.4,"TP-WAN",3.2,white,"end");
    }
  }
  d.box(50,74,.5,40,white);
  d.box(50,128,.5,65,white);
  d.text(55,94,"10G",3.2,white);
  d.text(55,161,"1G",3.2,white);
  d.put("in1",39,202,10,10);
  d.text(25,202,"12V",3.6,white);
  d.box(26,215,24,15,"#393636",1);
  d.text(38,222,"RK507lw",4,white);
}

function kros707(d: Drawing, rear: boolean) {
  const small=d.compact;
  d.w=225; d.h=52;
  base(d,rear?"#28282a":"#404347");
  if (!rear) {
    d.box(15,9,69,11,"#222326",5);
    for (const [i,label] of ["⏻","NET","4G","Wi-Fi"].entries()) {
      const x=23+i*17.6;
      d.dot(x,12.4,1.3,"#626965");
      d.text(x,17,label,3,white);
    }
    d.box(15,27,24,11,"#131417",5);
    d.put("u1",27,32.5,15,6);
    d.box(142,6,33,34,"#09090a",6);
    d.mark(<path d="M153 23q5.5-6 11 0m-9 2q3.5-4 7 0m-5 2q1.5-2 3 0" fill="none" stroke="#52bfd5" strokeWidth="1"/>);
    d.dot(199,23,5,black,"#75787a");
    for (const [x,y] of [[190,23],[208,23],[199,14],[199,32]] as const) d.dot(x,y,.8,white);
    d.vent(10,44,66,1,3.1,black);
    return;
  }
  d.box(1,1,223,6,"#424548",1);
  for (const x of [24,80,144,200]) {
    d.dot(x,11,5.2,"#4378b2",black);
    d.dot(x,11,3.9,black);
  }
  for (const x of [46,95,156]) d.box(x,9,22,2,black,1);
  if (small) d.text(112,6,"RK707lw",6.8,white);
  d.put("in1",15,31,11,11);
  d.text(15,43,"12V",4,white);
  d.box(94,22,80,17,"#66686d",.6);
  for (const [i,key] of keys.entries()) {
    const x=[41,65,104,124,144,164][i]!;
    d.put(key,x,30,small?18.5:16,i<2?12:14,i<2?0:180);
    d.text(x,42,names[i]!,small?5.3:3.7,white);
  }
  d.text(124,46.6,"TP-WAN",small?3.9:2.9,white);
  d.text(53,17,"10G",small?5:3.6,white);
  d.text(134,17,"2.5G",small?5:3.6,white);
  for (const x of [84,185]) d.dot(x,32,2.2,black,"#626268");
  d.put("u2",204,31,16,7);
  d.text(204,43,"USB",4,white);
}

export function keyyo(d: Drawing): boolean {
  if (d.face==="side") return false;
  const rear=d.face==="rear" || d.p.faces.front===d.p.gear.faces.rear;
  if (d.compact && !rear) return false;
  switch (d.id) {
    case "keyyo-rk600lw": kros600(d,rear,false); break;
    case "keyyo-rk606lw": kros600(d,rear,true); break;
    case "keyyo-rk900l": kros900(d,rear); break;
    case "keyyo-rk507lw": kros507(d,rear); break;
    case "keyyo-rk707lw": kros707(d,rear); break;
    default: return false;
  }
  return true;
}
