import type { Drawing } from "./netDrawing";

const white = "#e3e7e9";
const dark = "#14171b";
const orangeLed = "#ff8a36";
const liveboxSMark = "#398940";
const multigig = (seven: boolean) => seven ? "#d1d9e3" : "#ff8216";
const indicator = "#70c786";

// The fibre inlet and phone jacks are landmarks, not Ethernet cable targets.
function phone(d: Drawing, x: number, y: number, upright = false, scale = 1) {
  d.mark(<g transform={`translate(${x} ${y}) rotate(${upright ? 90 : 0}) scale(${scale})`}>
    <rect x="-7" y="-6" width="14" height="12" rx=".7" fill="#404448" stroke={dark} />
    <path d="M-5-3h3v-2h4v2h3v8H-5Z" fill="#090d12" />
    <path d="M-2 2v2M-.7 2v2M.7 2v2M2 2v2" stroke="#998052" strokeWidth=".65" />
  </g>);
}

function fibre(d: Drawing, x: number, y: number) {
  d.box(x-5.5,y-6.5,11,13,"#33844e",.6,"#141716",.7);
  d.box(x-4,y-5,8,10,"#102d23");
  d.dot(x,y,2.4,"#557a65","#3b955e");
  d.text(x,y+9,"Fibre",2.9,white);
}

function wifi(d: Drawing, x: number, y: number, scale: number) {
  d.mark(<g transform={`translate(${x} ${y}) scale(${scale})`}>
    <path d="M-4-1.6Q0-5 4-1.6M-2.7 0Q0-2.3 2.7 0M-1.4 1.6Q0 .4 1.4 1.6" fill="none" stroke={white} strokeWidth=".9" strokeLinecap="round" />
    <circle cy="3" r=".65" fill={white} />
  </g>);
}

function flat(d: Drawing, rear: boolean) {
  for (const x of [23,172]) d.box(x,40,35,5,dark);
  d.box(9,31,212,11,"#1b1b1e",1);
  d.mark(<path d="M2 .5H228L229.5 34H.5Z" fill="#2c2b2e" stroke="#59575a" strokeWidth=".65" />);
  d.vent(rear ? 57 : 170,1.3,rear ? 40 : 13,1,4,dark);
  if (!rear) {
    for (const [x,label] of [[175,"Wi-Fi"],[187,"WPS"]] as const) {
      d.box(x-1.7,.3,3.4,32.9,dark);
      d.box(x-1.2,1.2,2.4,20,"#505256");
      d.mark(<text transform={`translate(${x+1} 27) rotate(-90)`} fontSize="2.8" textAnchor="middle" fill={white}>{label}</text>);
    }
    for (const x of [198,207,216]) d.box(x-.65,2,1.3,11.5,orangeLed,.5);
    d.mark(<g stroke={white} strokeWidth=".55" fill="none">
      <circle cx="198" cy="20" r="2.8" /><ellipse cx="198" cy="20" rx="1.3" ry="2.8" />
      <path d="M195 20h6M214 17.5q0 4 4 5l.5-1.5-1.3-.6-.6.5-1.1-1.5.6-.6-.6-1.6Z" />
    </g>);
    wifi(d,207,20,.75);
    return;
  }
  const top = d.compact ? 3 : 7, band = d.compact ? 9 : 5;
  d.box(17,top,37,band,"#5cc3ec");
  d.text(35.5,top+band/2,d.compact ? "T1    T2" : "1    Téléphone    2",d.compact ? 6 : 3,dark);
  phone(d,26,20);
  phone(d,45,20);
  d.box(56,top,65,band,"#f8da42");
  d.box(105,top,16,band,"#7dcc8a");
  for (let i=0;i<4;i++) {
    const x = 64 + 16.3*i;
    d.put("p"+(i+1),x,20);
    d.number("p"+(i+1),x,top+band/2,dark,4.2,7.8);
  }
  d.dot(128,22,1.5,dark);
  d.put("u1",142,19,7,15,90);
  d.box(151,7,16,6,"#72bd67");
  d.box(152,14,14,12,"#17211b",.4,"#408549");
  d.dot(175,22,4,"#37383a","#030506");
  d.put("in1",190,20);
  d.box(199,12,6,14,dark,.7,"#777");
  d.box(200,13,4,8,"#47474a");
  if (d.compact) {
    d.text(115,37.5,"Livebox 5",7.5,white);
    d.text(159,10,"Fibre",4.8,dark);
    d.text(142,6,"USB",5.5,white);
    return;
  }
  for (const [x,t] of [[128,"Reset"],[142,"USB"],[159,"Fibre"],[175,"Service"],[190,"Alim."],[202,"I/O"]] as const)
    d.text(x,9.5,t,2.9,x===159 ? dark : white);
}

// The two book-shaped boxes stand on the narrow edge. The rear port bank
// counts from the bottom up, with a separate multigigabit jack underneath.
function tower(d: Drawing, rear: boolean, seven: boolean) {
  if (d.compact) return towerMap(d,seven);
  const {h} = d;
  d.box(1,h-14,78,13,dark,1);
  d.box(2,1,76,h-7,"#242529",10,"#64666b",.5);
  for (const x of [5,64]) {
    for (const offset of [0,1.25]) {
      const paths = Array.from({length:4},(_,i)=>`M${x+offset+i*2.5} ${10+offset}v${h-25}`);
      d.mark(<path d={paths.join("")} stroke="#404146" strokeWidth="1.2" strokeDasharray="1.2 1.3" />);
    }
  }
  d.box(15,2,50,h-7,"#101215",3);
  d.box(17,.5,46,h-5,"#373c42",2,"#656972",.4);
  if (!rear) {
    d.box(39.3,.5,1.4,25,orangeLed,.5);
    if (seven) d.box(39.3,30,1.4,6,white,.6);
    const y = seven ? 60 : 48;
    d.box(18,y,44,93,"#43464b",1.3,dark,.65);
    d.box(25,y+7,30,72,"#535860",6);
    d.mark(<g transform={`translate(40 ${y+43})`} stroke={white} fill="none" strokeWidth=".75">
      <circle cy="-21" r="6" /><ellipse cy="-21" rx="2.6" ry="6" />
      <path d="M-6-21H6M-4-25h8M-4-17h8M-2 15a6 6 0 1 0 8 8a6 6 0 0 1-8-8M-2.2 31L0 33.2 2.2 31" />
    </g>);
    wifi(d,40,y+43,1.65);
    d.text(40,y+85,"Livebox",5,white);
    return;
  }
  const bank = h-113;
  d.dot(51,bank-15,8.4,"#41464d",dark);
  d.mark(<path d={`M51 ${bank-30}v3.7m-1.6-2a2.6 2.6 0 1 0 3.2 0`} fill="none" stroke={white} strokeWidth=".7" />);
  d.dot(51,bank+2,4,"#41464d",dark);
  d.text(51,bank-4,"Service",2.8,white);
  d.text(51,bank+9,"Reset",2.8,white);
  d.dot(51,bank+13,1.5,"#9f3639");
  d.text(31,bank-11,seven ? "1G" : "Ethernet",3.3,white);
  for (let i=0;i<4;i++) {
    const y = bank+16*i;
    const key = "p"+(4-i);
    d.put(key,31,y,12.7,15,270);
    if (!seven && i===3) d.dot(21,y,2.7,"#238f68");
    d.number(key,21,y,white,4.3);
  }
  for (let i=0;i<2;i++) {
    const y = bank+28+i*18;
    phone(d,53,y,true);
    d.text(43,y,"T"+(2-i),3,white);
  }
  const fast = h-42;
  d.box(23.7,fast-8.6,14.6,17.2,multigig(seven),.6);
  d.put("p5",31,fast,12,14.8,270);
  d.text(31,fast-11.4,seven ? "10G" : "2.5G",3.9,seven ? white : "#ffb168");
  if (seven) d.dot(21,fast,1.2,indicator);
  fibre(d,52,fast-2);
  d.put("u1",31,h-24,15,7,180);
  d.put("in1",52,h-24);
  d.number("u1",31,h-17,white,3);
  d.number("in1",52,h-17,white,3);
}

// Looking at the rear, lay the box down with its top to the left. The two
// columns become two rows. The multigigabit jack stays beside LAN 1.
function towerMap(d: Drawing, seven: boolean) {
  d.w=seven ? 216 : 201;
  d.h=48;
  const x=d.w-132;
  d.box(.5,2,d.w-4,44,"#242529",8,"#64666b",.7);
  d.box(d.w-6,.5,5,47,dark,1);
  d.box(2,5,d.w-10,38,"#373c42",4,"#656972",.6);
  d.text(x/2,23,seven ? "Livebox 7" : "Livebox 6",8.5,white);
  d.box(7,11,20,1.8,orangeLed,.9);
  if (seven) d.box(31,11,5,1.8,white,.9);
  d.dot(x-1,12,4.7,"#41464d",dark);
  d.dot(x+11,12,2.7,"#41464d",dark);
  d.dot(x+20,12,1.4,"#9f3639");
  for (const [i,tag] of ["T2","T1"].entries()) {
    const cx=x+34+i*21;
    phone(d,cx,11.5,false,.84);
    d.text(cx+11,11.5,tag,5,white);
  }
  for (let i=0;i<4;i++) {
    const cx=x+i*19, key="p"+(4-i);
    d.put(key,cx,28,17,13,180);
    // Drop cables leave the centre of each jack. Keep its legend clear.
    if (!seven && i===3) d.dot(cx-7,39,4.3,"#238f68");
    d.number(key,cx-7,39,white,4,7.5);
  }
  const fast=x+82;
  d.box(fast-10.5,19.5,21,17,multigig(seven),1);
  d.put("p5",fast,28,17,13,180);
  d.text(fast+12,40,seven ? "10G" : "2.5G",7,seven ? white : "#ffb168");
  if (seven) d.dot(fast-6,40,1.7,indicator);
  d.box(fast-7,6,14,10,"#33844e",1);
  d.box(fast-4,8,8,6,"#102d23",.6);
  d.dot(fast,11,2,"#557a65");
  d.put("u1",x+106,28,7,15,90);
  d.put("in1",x+106,11.5,10,10);
}

// Crop the tall body of the S to its lower connector recess. Keep the
// actual spacing of the three-port block and the separate fourth jack.
function liveboxS(d: Drawing, rear: boolean) {
  // Drawing units follow the guide illustration, not a physical measurement.
  d.w = 160;
  d.h = 154;
  if (d.compact) {
    d.h=47;
    d.mark(<path d="M1 43L30 38V43L1 46ZM159 43L130 38V43L159 46Z" fill="#22252a" stroke="#484e56"/>);
    d.box(5,1,150,41,"#393e43",9,"#656972",.6);
    d.box(11,3,32,10,dark,2);
    d.box(13,4,8,8,"#979797",1);
    d.mark(<path d="M17 5L20 10H14Z" fill="#f3d54b" />);
    d.text(31,8,"Fibre",5.3,white);
    d.text(80,7.5,"Livebox S",8.2,white);
    d.box(133,5,11,5,"#555b61",2,dark);
  } else {
    d.mark(<path d="M1 145L33 137V146L1 153ZM159 145L127 137V146L159 153Z" fill="#22252a" stroke="#484e56" />);
    d.box(5,1,150,144,"#393e43",21,"#656972",.6);
    if (!rear) {
      d.mark(<path d="M5 70V24Q5 1 27 1H133Q155 1 155 24V70Z" fill="#2b3034" />);
      const weave = Array.from({length:26},(_,i) => {
        const start = 8 + Math.max(0,6-i)**2 / 4;
        return `M${start} ${6+2.4*i}H${160-start}`;
      });
      d.mark(<path d={weave.join("")} stroke="#494d50" strokeWidth="1.1" strokeDasharray="1.3 1.1" />);
      d.box(6,70,148,4,dark);
      d.box(61,52,38,53,"#48484b",6,dark,.6);
      d.box(76.5,57,7,1.3,orangeLed,.5);
      d.text(80,66,"Livebox",4.4,white);
      d.box(67,74,26,26,"#68686a",1);
      d.dot(80,86,7,"none",white);
      wifi(d,80,86,.94);
      d.text(70,86,"‹",4,white);
      d.text(90,86,"›",4,white);
      return;
    }
    d.box(6,70,148,5,"#22252a");
    d.vent(9,70.5,51,2,2.4,"#0a0c0e");
    d.box(140,70,11,5,"#555b61",2,dark);
    d.mark(<path d="M145.5 70.7v1.5m-1-.7a1.5 1.5 0 1 0 2 0" fill="none" stroke={white} strokeWidth=".45" />);
    d.box(10,79,33,35,dark,2);
    d.box(13,81,27,32,"#414549",1);
    d.box(23,87,9,15,"#979797",1);
    d.mark(<path d="M27.5 88L31 94H24Z" fill="#f3d54b" />);
    d.text(27.5,99,"Fibre",2.7,dark);
  }
  const y=d.compact ? 31 : 132;
  d.box(10,y-18,140,26,"#303439",10,dark,.5);
  d.dot(21,y-8,1.4,"#b03545");
  if (!d.compact) d.text(21,y-3,"Reset",3,white);
  phone(d,38,y);
  d.text(38,y-11,"Tél.",d.compact ? 5 : 3.4,white);
  for (const [i,x] of [57,72,87,106].entries()) {
    if (i===3) d.dot(x,y-11.5,d.compact ? 4.7 : 3.2,liveboxSMark);
    d.number("p"+(i+1),x,y-11.5,white,4.7,7.6);
    d.put("p"+(i+1),x,y);
  }
  d.number("in1",122,y-11,white,3);
  d.put("in1",122,y);
  d.dot(136,y-5,4.4,"#484c51",dark);
  if (!d.compact) d.text(136,y+4,"Service",2.9,white);
}

export function orange(d: Drawing): boolean {
  if (d.face==="side") return false;
  const rear = d.face==="rear" || d.p.faces.front===d.p.gear.faces.rear;
  switch (d.id) {
    case "orange-livebox-5": flat(d,rear); break;
    case "orange-livebox-6-fr": tower(d,rear,false); break;
    case "orange-livebox-7-fr": tower(d,rear,true); break;
    case "orange-livebox-s": liveboxS(d,rear); break;
    default: return false;
  }
  return true;
}
