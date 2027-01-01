import type { Drawing } from "./netDrawing";

const shell = "#171b20", ink = "#f4f6fb", yellow = "#f3bd38";

// RJ11 is a landmark, never an extra Ethernet target.
function phone(d: Drawing, x: number, y: number, angle: number) {
  d.mark(<g transform={`translate(${x} ${y}) rotate(${angle})`}>
    <rect x={-6} y={-7} width={12} height={14} fill="#55bd78" rx=".7"/>
    <path d="M-4 5V-2H-2V-5H2V-2H4V5Z" fill="#143a2f"/>
    <path d="M-2 2v2m2-2v2m2-2v2" stroke="#eac381" strokeWidth=".55"/>
  </g>);
}

// A single path for each perforated area, including the staggered XT grille.
function vents(d: Drawing, x: number, y: number, cols: number, rows: number, xt = false) {
  const shape = xt ? "a4 2.4 0 1 0 8 0a4 2.4 0 1 0-8 0" : "a1.6 1.6 0 1 0 3.2 0a1.6 1.6 0 1 0-3.2 0";
  const paths = Array.from({length: cols*rows}, (_,i)=>{
    const row = Math.floor(i/cols), col = i%cols;
    return `M${x+col*(xt?12:6)+(xt&&row%2?6:0)} ${y+row*(xt?8:6)}${shape}`;
  });
  d.mark(<path d={paths.join("")} fill="#101419"/>);
}

function fibre6(d: Drawing, rear: boolean) {
  d.box(4,224,133,6,"#101217",2);
  d.box(1,1,139,225,shell,7,"#555c64",.7);
  if (!rear) {
    d.box(14,1.8,113,223,"#0b0e13",4);
    d.mark(<path d="M9 5Q15 1 36 2L22 225H14ZM107 2H122L103 225H97Z" fill="#ffffff" opacity=".055"/>);
    d.box(48,68,45,34,"#0c1119",1);
    d.text(70.5,85,"Bbox",10,"#92deed");
    d.dot(70.5,168,21,"#05070a","#37393a");
    d.dot(70.5,168,19.5,"#c78c72","#e9bcaa");
    d.dot(70.5,168,17.4,"#212125","#714739");
    d.mark(<path d="M52 167a18.5 18.5 0 0 1 31-12.5" stroke="#ffe0cc" strokeWidth="1.1" fill="none"/>);
    for (const x of [36,105]) d.dot(x,168,5.6,shell,"#515964");
    d.mark(<path d="M36 166l-2 2 2 2m-2-2h5m63-1q3-3 6 0m-5 1.5q2-2 4 0" fill="none" stroke="#9ba0a7" strokeWidth=".85"/>);
    d.dot(105,170,.7,"#9ba0a7");
    return;
  }

  d.box(13,1.5,115,223,"#363b42",3);
  vents(d,21,8,17,5);
  vents(d,76,184,8,7);
  d.box(22,39,17,8,"#0d1013",1);
  d.text(30.5,43,"I    O",4,ink);
  d.text(47,43,"ON / OFF",3.9,ink,"start");
  d.dot(112,43,3.8,"#181b20");
  d.box(22,51,16,71,yellow,1);
  for (let i=0; i<4; i++) {
    const y = 59.5+i*18, key = "p"+(i+1);
    d.put(key,30,y,12,14.5,90);
    d.number(key,45,y,ink,6);
  }
  d.mark(<path d="M50 52h4v69h-4M54 86.5h5" stroke="#a0a9b5" strokeWidth=".8" fill="none"/>);
  d.text(63,86.5,"ETHERNET",4,ink,"start");
  d.put("p5",30,133,12,14.5,90);
  d.text(51,133,"10G",5.5,ink);
  phone(d,30,151,90);
  d.text(47,151,"TEL",4,ink,"start");
  d.put("u1",26,168,6,14,270);
  d.put("u2",34,168,6,14,90);
  d.text(47,168,"USB",4,ink,"start");
  d.put("in1",30,184);
  d.number("in1",52,184,ink,4.2);
  d.box(17,193,51,30,"#161a20",2);
  d.put("s1",30,208,10.5,15,90);
  d.text(51,208,"FIBRE",4.3,ink);
  d.box(73,146,47,30,"#dae0e4",1);
  d.text(96.5,155,"F5688b",5);
  d.text(96.5,166,"12 V",4);
}

// Parallel fluting follows the rounded rim, without document-global SVG IDs.
function ribs() {
  const edges: [number, number][] = [[13,153],[10,140],[8,128],[7,117],[6,106],[6,96],[6,86],[6,76],
    [6,66],[7,57],[8,48],[9,39],[12,32],[15,25]];
  const line = (x:number, y:number) => `M${x} ${5+y} L${191-y} ${196-x}`;
  return line(19,19) + edges.map(([x,y])=>line(x,y)+line(y,x)).join("");
}

function fibre7(d: Drawing, rear: boolean) {
  d.mark(<path d="M30 185h26l-6 29H37ZM135 185h26l-7 29h-13Z" fill={shell} stroke="#484e56"/>);
  d.mark(<path d="M95.5 1C177 1 190 14 190 100S177 201 95.5 201 1 186 1 100 14 1 95.5 1Z"
    fill={rear ? "#383e44" : "#50565b"} stroke={shell} strokeWidth="1.8"/>);
  if (!rear) {
    d.mark(<path d={ribs()} fill="none" stroke="#363c42" strokeWidth="3" strokeLinecap="round"/>);
    d.mark(<ellipse cx="95.5" cy="100" rx="39" ry="76" transform="rotate(32 95.5 100)"
      fill="#0b1019" stroke="#252a30" strokeWidth="1.4"/>);
    d.box(72,81,47,38,"#101825",2);
    d.text(95.5,100,"Bbox",10,"#91dbeb");
    d.dot(62,151,2.4,ink);
    return;
  }

  vents(d,47,17,8,2,true);
  vents(d,23,33,12,2,true);
  vents(d,17,49,13,5,true);
  d.text(95.5,103,"Bbox",9,"#101419");
  d.box(25,121,138,61,"#20252b",2,"#11161b");
  d.dot(17,132,1.2,"#101419");
  d.box(33,124,126,25,"#dbe1e6",1);
  d.text(43,136,"F5696b",5.5,shell,"start");
  d.text(150,136,"12 V",4,shell,"end");
  d.box(26,164,9,13,"#080c11",.8);
  d.text(30.5,167.5,"I",3.5,ink);
  d.text(30.5,173.5,"O",3.5,ink);
  d.put("in1",44,170);
  d.number("in1",44,156,ink,3.9);
  d.box(54,163,10,14,"#101518",.6,"#5a666c");
  d.box(54,163,10,1,"#5cb67b");
  d.text(59,156,"FIBRE",3.9,ink);
  d.box(70,162,31,16,yellow,.7);
  d.put("p1",78,170);
  d.put("p2",93,170);
  d.text(85.5,156,"LAN 1G",4.4,ink);
  d.put("p3",110,170);
  d.text(110,153.4,"LAN / WAN",3.4,ink);
  d.text(110,158.3,"10G",4.5,ink);
  d.put("u1",128,170,6,14,270);
  d.number("u1",128,156,ink,3.9);
  phone(d,153,170,0);
  d.text(153,156,"TEL",3.9,ink);
}

function map6(d: Drawing) {
  d.w=244; d.h=44;
  d.chassis(shell,true,6);
  d.box(4,4,236,36,"#34393e",4);
  d.dot(15,22,8,"#c78c72");
  d.dot(15,22,6,"#212125");
  d.text(38,17,"Bbox",8,ink);
  d.text(38,27,"Wi-Fi 6",6.4,ink);
  d.box(54,16,76,18,yellow,1);
  for (let i=0;i<4;i++) {
    const cx=63.5+19*i;
    d.put("p"+(i+1),cx,25,16,13);
    d.number("p"+(i+1),cx,10,ink,4,7.7);
  }
  d.put("p5",144,25,17,14);
  d.text(144,10,"10G",7,ink);
  phone(d,163,25,0);
  d.text(163,10,"TEL",5.4,ink);
  d.put("u1",182,21,14,5);
  d.put("u2",182,29,14,5,180);
  d.put("in1",199,25);
  d.box(209,6,27,30,"#161a20",2);
  d.text(222.5,11,"FIBRE",6,ink);
  d.put("s1",222.5,25,18,13);
}

function map7(d: Drawing) {
  d.w=210; d.h=46;
  for (const x of [25,172]) d.box(x,38,12,7,shell,1,"#484e56");
  d.box(.6,.5,208.8,41,"#383e44",12,shell);
  d.box(49,4,153,34,"#20252b",5,"#11161b");
  d.mark(<ellipse cx="25" cy="21" rx="14" ry="21" transform="rotate(58 25 21)" fill="#0b1019"/>);
  d.text(25,17,"Bbox",7.4,"#91dbeb");
  d.text(25,26,"7 XT",7,ink);
  d.put("in1",63,25);
  d.box(73,18,10,14,"#101518",.6,"#5a666c");
  d.box(73,18,10,1.5,"#5cb67b");
  d.text(78,11,"FIBRE",5.3,ink);
  d.box(90,16,41,18,yellow,1);
  for (const [i,cx] of [100,121].entries()) {
    d.put("p"+(i+1),cx,25,17,14);
    d.number("p"+(i+1),cx,10.5,ink,4,7.8);
  }
  d.put("p3",145,25,17,14);
  d.text(145,10.5,"10G",7.5,ink);
  d.put("u1",165,25,6,14,270);
  phone(d,186,25,0);
  d.text(186,11,"TEL",5.3,ink);
}

export function bouygues(d: Drawing): boolean {
  if (d.face === "side") return false;
  const rear = d.face === "rear" || d.p.faces.front === d.p.gear.faces.rear;
  if (d.id === "bouygues-f5688b") d.compact ? map6(d) : fibre6(d,rear);
  else if (d.id === "bouygues-f5696b") d.compact ? map7(d) : fibre7(d,rear);
  else return false;
  return true;
}
