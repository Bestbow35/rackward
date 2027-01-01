import type { Drawing } from "./netDrawing";

// The ports are on the installer-facing panel on all five handoffs.
// Retain the physical groups, combo bracket and blank module bays on the map.
const silver="#dedfe1", steel="#59646b", cream="#efece6", red="#a93144";

function grille(d: Drawing, x: number, y: number, cols: number, rows: number, pitch: number) {
  // A single path for the staggered cells, including on the small CCR panel.
  const path=Array.from({length:cols*rows},(_,i)=>{
    const row=Math.floor(i/cols);
    return `M${(i%cols)*2+row%2} ${row*1.72}l.43-.75h.86l.43.75-.43.75H${(i%cols)*2+row%2+.43}Z`;
  });
  d.mark(<path d={path.join("")} transform={`translate(${x} ${y}) scale(${pitch/2})`} fill="#171c22"/>);
}

function rb3011(d: Drawing) {
  const {compact}=d;
  if (compact) d.w=304;
  d.chassis("#36373b",true);
  if (d.face==="rear") {
    d.box(13,10,31,24,"#313339",2,"#53595f");
    grille(d,56,8,58,2,4.6);
    d.put("c1",387,24);
    d.put("in1",407,24);
    d.text(387,13,"CONSOLE",2.7);
    d.text(407,13,"10-30V DC",2.7);
    d.screw(365,24);
    d.box(423,19,15,2,"#171c22");
    d.box(423,26,15,2,"#171c22");
    return;
  }
  const usb=compact?8:12, sfp=compact?25:31, cy=compact?24:31;
  d.box(usb-3.7,cy-7.9,7.4,15.8,"#377dbc");
  d.put("u1",usb,cy,6,14,90);
  d.put("s1",sfp,cy,compact?17:15,compact?12:10.5);
  d.text(sfp,compact?36:40,"SFP",compact?5.4:3);
  const step=compact?18.5:15, w=compact?16.8:14.5, h=compact?14:12;
  for (let bank=0;bank<2;bank++) {
    const start=compact?46+bank*105:51+bank*105;
    d.box(start-step/2,cy-h/2-.65,step*5,h+1.3,"#d1c6b7");
    if (!compact) d.text(start+step*2,21.5,"GIGABIT ETHERNET",2.55);
    for (let i=0;i<5;i++) {
      const n=bank*5+i+1, x=start+i*step;
      if (n===10) d.box(x-step/2,cy-h/2-1.6,step,h+3.2,"#ecd24b");
      d.put("p"+n,x,cy,w,h);
      d.text(x,compact?36.4:40,compact?String(n):"ETH"+n,compact?6.2:3);
    }
  }
  if (!compact) {
    grille(d,10,7,44,2,4.8);
    grille(d,300,7,28,2,4.8);
    for (let i=0;i<10;i++) {
      const x=124+(i%5)*4.7, lower=i>=5;
      d.dot(x,lower?34:29,1.3,"#819597");
      d.text(x,lower?39:24,String(i+1),2.3);
    }
    d.text(12,40,"USB 3",2.5);
    d.text(437,18,"MikroTik",5,d.ink,"end");
    d.text(437,27,"routerboard",10,d.ink,"end");
    d.text(437,38,"RB3011UiAS-RM",6.4,d.ink,"end");
  } else {
    d.text(7,7,"MikroTik    RB3011UiAS-RM",6.2,d.ink,"start");
    d.text(225,7,"PoE",5.2,"#ecd24b");
  }
  const x=compact?248:243;
  d.box(x,5,41,34,"#22232a",1,"#48494e");
  d.box(x+2,7,37,30,"#353c42");
  d.mark(<path d="M3 31V11L8 22L13 19L16 23L19 17L21 23L23 20L28 22L32 14L38 19V31Z" transform={`translate(${x} 5)`} fill="#744043"/>);
  if (!compact) {
    for(let i=0;i<4;i++) d.box(x+3,14+i*6,35,.25,"#8c8a83");
    d.text(x+4,10,"ether1",2.4,"#9caaa8","start");
  }
}

function ccr1009(d: Drawing) {
  const {compact}=d;
  d.chassis(silver);
  if (d.face==="rear") {
    d.put("in1",28,25);
    d.text(28,16,"18–57V DC",2.8);
    d.box(52,1,162,42,"#898f95");
    for (let i=0;i<22;i++) {
      const x=54+i*7.5;
      d.box(x,1,3.8,42,steel);
      d.box(x,1,1.3,42,"#f0f3f5");
    }
    for (const x of [22,59,208,246]) d.screw(x,7);
    d.screw(260,30);
    return;
  }
  d.text(5,6,"MikroTik",compact?5.8:4.7,d.ink,"start");
  d.text(267,compact?7:4.8,"Cloud Core Router",compact?5.3:4.5,d.ink,"end");
  d.text(267,compact?14:9.5,"CCR1009-7G-1C-PC",compact?5.1:3.3,d.ink,"end");
  grille(d,39,5,compact?38:44,compact?2:4,compact?4.3:4);
  if (!compact) {
    grille(d,8,16,8,3,4);
    grille(d,225,16,10,1,4);
    grille(d,257,19.5,2,2,4);
    d.text(267,12.8,"PASSIVE COOLING",1.9,d.ink,"end");
  }
  const sfp=compact?30:51, start=compact?54:72, step=compact?20:17.8, y=compact?24:30;
  d.put("s1",sfp,y+1,compact?18:15,compact?12:10.5);
  d.box(start-step/2,y-(compact?8:7),8*step,compact?16:14,steel);
  for (let i=0;i<8;i++) {
    const x=start+i*step;
    d.put("p"+(i||8),x,y,compact?18:15.5,compact?14:12.5);
    if (i) d.text(x,compact?37:39.7,compact?String(i):"ETH"+i,compact?6.4:3);
    if (i===7) d.text(x,compact?12.5:21,compact?"PoE":"PoE/BOOT",compact?4.5:2.5);
  }
  d.dot((sfp+start)/2,y+2,1.7,"#46795e");
  const yy=compact?34:36.8;
  d.mark(<path d={`M${sfp} ${yy}v2H${start}v-2`} stroke={steel} strokeWidth=".7" fill="none"/>);
  d.text((sfp+start)/2,yy+4.3,"COMBO",compact?4.5:2.4);
  if (!compact) {
    d.text(sfp,23,"1G",2.4);
    d.dot(210,34,1.3,steel);
    d.text(210,39,"RESET",2.2);
    d.text(231,23,"CONSOLE",2.7);
    d.text(257,39,"USB",2.3);
  }
  d.put("c1",compact?224:231,y+1,30,12);
  d.put("u1",257,y+3,9,4);
  d.dot(248,y-1,1.5,"#508565");
  d.dot(248,y+3,1.5,"#42639a");
}

function converter(d: Drawing) {
  const {compact}=d;
  if (compact) { d.w=92; d.h=31; }
  d.chassis("#292d31",true,1.6);
  if (d.face==="rear") {
    d.put("in1",12,14);
    d.text(12,5,"DC 5V",2.7);
    d.box(50,9,13,9.5,"#c44544",.55);
    for (let i=0;i<4;i++) {
      d.box(51+i*3,11,1.9,3.7,"#faf5e8");
      d.text(52+i*3,16.7,String(i+1),1.6);
    }
    return;
  }
  const x=compact?16:13, y=compact?17:14;
  d.put("s1",x,y,compact?20:15,compact?14:10.5);
  d.put("p1",d.w-x,y,compact?20:14.5,compact?16:12);
  d.text(x,compact?5:5.5,compact?"SFP":"TX    RX",compact?4.8:2.75);
  d.text(d.w-x,compact?5:5.5,compact?"RJ45":"1G",compact?4.8:2.75);
  for (let i=0;i<6;i++) d.dot(d.w/2+(i%2?3:-3),y-5+Math.floor(i/2)*4.4,1.3,"#68ab87","#17271f");
  if (compact) d.text(46,6,"1G",5);
  else {
    d.text(35,4,"1000   100",2.2);
    d.text(35,22.7,"FDX   PWR",2.2);
    d.text(24.8,13.2,"FX",2.3);
    d.text(45.2,13.2,"TX",2.3);
  }
}

// Clock and alarm connections are landmarks, never Ethernet targets.
function timing(d: Drawing, x: number) {
  if (d.compact) return;
  for (const y of [8,15]) d.dot(x,y,2.4,"#d5a25c","#7c623f");
  for (const [i,label] of ["TOD/1PPS","EXT CLK"].entries()) {
    const cx=x+13+i*15;
    d.box(cx-7.4,6,14.8,12,"#c9c6c1",.4,"#857f77");
    d.box(cx-6.2,7.5,12.4,8.3,"#242b32");
    d.box(cx-3,15.5,6,1.8,"#242b32");
    d.text(cx,4.2,label,2.15);
  }
}

function etx(d: Drawing, dual: boolean) {
  const {compact}=d;
  if (compact) d.w=dual?312:239;
  d.chassis(cream);
  d.box(4,4,compact?17:13,compact?8:7,red,1);
  d.text(compact?12.5:10.5,compact?8:7.5,"RAD",compact?5.8:4.6,"#fff");
  const model=dual?"ETX-2i-10G-B":"ETX-2i-10G";
  d.text(compact?24:18,compact?8:7.5,model,compact?5.4:3,undefined,"start");
  timing(d,dual?74:39);
  if (!compact) {
    d.box(5,14,6,5,"#e8c649",.4,"#766e4c");
    d.text(8,16.5,"!",3.5);
    d.dot(6,30,1,"#7f524e");
    d.dot(6,35,1,"#607a67");
    if (dual) {
      d.vent(15,14,6,6,3.7);
      d.vent(37.2,14,6,2,3.7);
    }
    else d.vent(80,1.7,40,1,3.1,"#706f69");
  }
  // 5.2 has a pair of blanking plates. 5.3 stacks ports 9–12 over 5–8.
  const first=compact?(dual?25:17):(dual?49:17);
  const step=compact?20:16.5;
  const count=dual?4:2;
  const base=compact?(dual?108:87):(dual?130:85);
  const size=compact?18:15;
  if (!dual) {
    d.box(first+step*1.55,24,base-first-2.2*step,14,"#e7e5df",.3,"#c5c1bb");
    d.box(base-step/2,compact?4:6,step*4,compact?10:12,"#e7e5df",.3,"#c5c1bb");
  }
  for (let i=0;i<count+4;i++) {
    const x=i<count?first+i*step:base+(i-count)*step;
    const label=dual?String(i+1):i<2?"1/"+(i+1):"3/"+(i-1);
    d.put("s"+(i+1),x,31,size,compact?12:10.5);
    d.text(x,40,label,compact?5.3:3.1);
    if (dual && i>=count) {
      d.put("s"+(i+5),x,10,size,compact?12:10.5);
      d.text(x,20,String(i+5),compact?5.3:3.1);
    }
    if (!compact) {
      d.box(x-6,22,5.5,1.6,steel);
      d.box(x+.5,22,5.5,1.6,steel);
    }
  }
  d.text(first+(count-1)*step/2,compact?18:20,"10G / 1G",compact?4.7:2.55);
  if (!dual) d.text(base+step*1.5,compact?18:20,"1G",compact?4.7:2.55);
  const mgmt=compact?(dual?191:170):(dual?195:155);
  d.put("m1",mgmt,30,compact?17:14.5,compact?14:12);
  d.text(mgmt,compact?18:21,compact?"MGT":"MNG-ETH",compact?4.6:2.6);
  d.put("c1",mgmt+21,33,8,4);
  if (!compact) d.text(mgmt+21,28,"CONTROL",2.5);
  if (dual) {
    for (let i=0;i<2;i++) {
      const x=compact?247+43*i:332+58*i;
      d.box(x-(compact?20:25),2,compact?40:50,39,"#e2dfd9",.5,"#d0cdc7");
      d.put("in"+(i+1),x,22);
      d.text(x,compact?6:7,compact?"PS"+(i+1):"100-240V AC",compact?4:2.8);
      if (!compact) d.dot(x-20,32,1.5,"#597261");
    }
    d.screw(d.w-7,25);
  } else {
    d.put("u1",mgmt,compact?8:11,6,14,90);
    d.box(mgmt+6,10,21,6,"#4f815b",.45);
    if (!compact) {
      d.text(mgmt+16,8,"ALARM",2.4);
      for (let i=0;i<9;i++) d.dot(mgmt+8+i*2.15,13,.75,"#d7c598");
    }
    d.put("in1",d.w-19,23,23,31,90);
    if (!compact) d.text(d.w-19,5.5,"100-240V AC",2.3);
  }
}

export function access(d: Drawing): boolean {
  if (d.face==="side" || (d.compact && d.face!=="front")) return false;
  switch (d.id) {
    case "mikrotik-rb3011uias-rm-lcd": rb3011(d); return true;
    case "mikrotik-ccr1009-7g-1c-pc-combo": ccr1009(d); return true;
    case "ielo-converter-1g": converter(d); return true;
    case "rad-etx-2i-10g-2sfpp-4sfp":
    case "rad-etx-2i-10g-b-4sfpp-8sfp":
      if (d.face!=="front") return false;
      etx(d,d.id.endsWith("8sfp"));
      return true;
    default: return false;
  }
}
