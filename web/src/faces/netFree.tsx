import type { Drawing } from "./netDrawing";

// The grey telephone and DSL jacks are landmarks. Only sockets declared in
// the catalogue can be picked or receive cables.
function phone(d: Drawing, x: number, y: number, tag = "TEL") {
  d.box(x-6.5,y-6,13,12,"#999fa4",.7,"#62696c");
  d.mark(<path transform={`translate(${x} ${y})`} d="M-5-3h3v-2h4v2h3v8H-5Z" fill="#343a40"/>);
  d.text(x,y+10,tag,d.compact?4.6:3);
}

function ethernet(d: Drawing, x: number, y: number, step: number) {
  const width=d.compact?17:14.5, height=d.compact?14:12;
  d.box(x-width/2-1.25,y-height/2-1.5,width+2.5+step*3,height+3,"#5f6366",1);
  for (let i=0;i<4;i++) {
    const key="p"+(i+1), cx=x+i*step;
    d.put(key,cx,y,width,height);
    d.number(key,cx,y+(d.compact?-12:10),d.ink,3.8,8);
  }
}

// On the map enlarge the four jacks together, with the uplinks at the
// same height. Keep the recessed panel, controls and finish of each server.
function compactUltra(d: Drawing) {
  d.mark(<path d="M1 4Q1 2 4 2H211Q214 2 214 4V36Q214 41 166 41H49Q1 41 1 36Z" fill="#f1f1ef" stroke="#adb4bc"/>);
  d.box(69,.3,77,1.8,"#72787d",.9);
  d.text(18,12,"Ultra",8);
  d.dot(18,26,5,"#e2e4e6","#888d92");
  d.text(18,26,"⏻",5,"#515963");
  d.box(35,4,160,35,"#dbddde",4,"#babec3",.6);
  d.mark(<path d="M41 8H190" stroke="#939a9e" strokeWidth="4" strokeDasharray="2 2"/>);
  d.put("in1",45,28,12,5);
  d.text(45,35,"ALIM",4.6);
  phone(d,61,25);
  d.box(72,18,21,15,"#72ae89",.8);
  d.put("s1",82.5,25.5,17,12);
  d.text(82.5,13.5,"FIBRE",6.5);
  d.put("s2",105.5,25.5,17,12);
  d.text(105.5,13.5,"10G",7);
  ethernet(d,127,25.5,18.5);
  d.text(154.75,36.5,"ETHERNET 2.5G",4.6);
  d.put("u1",204,24,7,16,90);
}

function compactDelta(d: Drawing) {
  d.mark(<path d="M7 1H208Q213 1 213 6L214 33Q214 37 208 38H7Q1 37 1 33L2 6Q2 1 7 1Z" fill="#eeeef0" stroke="#bfc3c7"/>);
  d.mark(<path d="M2 35Q107 38 213 35L202 41H13Z" fill="#2b3037"/>);
  d.text(19,22,"Delta",8);
  d.box(35,3,138,33.5,"#d7dade",3,"#b2b9bc");
  d.mark(<path d="M41 7H96M105 7H153" stroke="#969fa6" strokeWidth="3" strokeLinecap="round" strokeDasharray=".5 5"/>);
  d.box(157,4,11,6,"#657578");
  d.box(158.5,5,8,4,"#253f41");
  d.put("in1",45,25,12,5);
  d.text(45,15,"ALIM",5);
  ethernet(d,66,26,18.5);
  d.put("s1",143,26,17,12);
  d.text(143,14,"10G",7);
  phone(d,162,23);
  d.box(178,17,33,16,"#ced1d4",4,"#aeb4b9");
  d.put("u1",185,25,11,5);
  d.put("u2",201,25,15,7);
}

function compactRevolution(d: Drawing) {
  d.ink="#211d1e";
  d.mark(<path d="M7 1H214V35L13 41Q-2 42 2 30Q6 16 7 1Z" fill="#23252a" stroke="#595e63"/>);
  d.mark(<path d="M10 4H211V32L11 38Q4 38 6 30Z" fill="#db472b"/>);
  phone(d,18,22,"DSL");
  d.put("s1",38,22,17,12);
  d.text(38,10,"Fibre",7);
  ethernet(d,60,22,18.5);
  d.text(169,9,"Révolution",8);
  d.put("a1",133,17,6,6);
  d.put("a2",133,27,6,6);
  d.put("u1",147,16,14,5);
  d.put("u2",147,22,14,5);
  d.put("x1",147,28,14,4);
  phone(d,165,21);
  d.put("in1",180,22,9,9);
  d.mark(<path d="M189 17H208M189 21H208M189 25H208M189 29H208" stroke="#702721" strokeWidth="2" strokeDasharray="2 2"/>);
}

// The display is on the lid, just proud of the front rim.
function ultra(d: Drawing, rear: boolean) {
  d.mark(<path d="M1 4Q1 2 4 2H226Q229 2 229 4V58Q229 64 176 64H54Q1 64 1 58Z" fill="#f1f1ef" stroke="#adb4bc"/>);
  d.box(73,.5,84,1.8,"#72787d",.9);
  d.mark(<path d="M2 57Q115 61 228 57" fill="none" stroke="#d0d2d3" strokeWidth="1.2"/>);
  if (!rear) {
    d.mark(<path d="M11 4Q3 23 10 56M219 4Q227 23 220 56" stroke="#e0e1e2" fill="none" strokeWidth="3" />);
    return;
  }
  d.box(37,13,155,47,"#dbddde",5,"#babec3",.6);
  for(let i=0;i<36;i++) d.box(43+i*4,16,2.1,14,"#939a9e",1);
  d.dot(24,46,5.2,"#e2e4e6","#888d92");
  d.text(24,46,"⏻",5,"#515963");
  d.put("in1",50,49);
  d.text(50,55,"ALIM",2.8);
  phone(d,66,45);
  d.box(77,37,18,15,"#72ae89",.8);
  d.put("s1",86,45);
  d.text(86,55,"FIBRE",3);
  d.put("s2",106,45);
  d.text(106,55,"SFP 10G",3);
  ethernet(d,127,45,15.5);
  d.text(150,33.5,"ETHERNET 2.5G",3.1);
  d.put("u1",204,42,6,14,90);
}

function delta(d: Drawing, rear: boolean) {
  d.mark(<path d="M10 1H245Q252 1 253 8L254 50Q254 55 246 56H9Q1 55 1 50L2 8Q3 1 10 1" fill="#eeeef0" stroke="#bfc3c7" />);
  d.mark(<path d="M3 51Q127 54 252 51L239 59H16Z" fill="#2b3037" />);
  if (!rear) {
    d.mark(<path d="M2 13Q127 20 253 13" fill="none" stroke="#dadbde" strokeWidth="1.4"/>);
    d.vent(12,5,85,2,2.7,"#c4c6ca");
    // A static dot matrix indicates the display, not a live clock.
    d.text(127,34,"13:37",16,"#7e858a");
    d.text(103,34,"‹",9,"#a4a8ae");
    d.text(152,34,"›",9,"#a4a8ae");
    return;
  }
  d.box(68,6,121,47,"#d7dade",3,"#b2b9bc");
  for (const x of [70,129]) {
    d.box(x,8,58,18,"#e0e3e5",2,"#9ea3a7");
    for(let i=0;i<10;i++) for(let j=0;j<3;j++)
      d.dot(x+5+i*5,12+j*5,1.65,"#969fa6");
  }
  d.box(87,15,22,4,"#c3c6c8",.5,"#878c8e");
  d.box(168,10,17,14,"#e2e4e6");
  d.box(170,12,13,9,"#657578");
  d.box(172,13,9,6,"#253f41");
  d.put("in1",76,34);
  d.text(76,45,"ALIM",3);
  ethernet(d,92,36,15.5);
  d.put("s1",158,36);
  d.text(158,46,"SFP 10G",3);
  phone(d,178,36);
  d.box(198,28,30,16,"#ced1d4",4,"#aeb4b9");
  d.put("u1",205,36);
  d.put("u2",219,36);
}

function revolution(d: Drawing, rear: boolean) {
  d.ink="#211d1e";
  d.mark(<path d="M10 2H308V51L24 69Q-5 70 3 48Q9 30 10 2Z" fill="#23252a" stroke="#595e63"
    transform={rear ? undefined : "translate(310 0) scale(-1 1)"} />);
  if (!rear) {
    d.mark(<path d="M3 4H298L304 37L125 57L3 45Z" fill="#181a20"/>);
    d.text(155,30,"13:37",20,"#c5bf79");
    d.text(193,29,"‹ ◉ ›",8,"#c5bf79");
    return;
  }
  d.mark(<path d="M16 8H302V46L16 63Q5 62 10 48Z" fill="#db472b"/>);
  d.vent(23,11,45,3,3,"#72251f");
  d.vent(188,12,33,8,3,"#702721");
  d.vent(75,47,19,1,6,"#6e201e");
  phone(d,37,31,"DSL");
  d.put("s1",53,31);
  d.text(53,41,"Fibre",3);
  ethernet(d,71,31,15.5);
  d.put("a1",135,23);
  d.put("a2",135,35);
  d.put("u1",152,20);
  d.put("u2",152,27);
  d.put("x1",152,35,15,5);
  d.text(152,41,"eSATA",2.9);
  phone(d,168,31);
  d.put("in1",182,31);
  d.text(182,41,"12V",3);
}

export function free(d: Drawing): boolean {
  if(d.face==="side") return false;
  const rear=d.face==="rear" || d.p.faces.front===d.p.gear.faces.rear;
  if(d.compact && !rear) return false;
  switch(d.id) {
    case "free-freebox-ultra": d.compact ? compactUltra(d) : ultra(d,rear); break;
    case "free-freebox-delta": d.compact ? compactDelta(d) : delta(d,rear); break;
    case "free-freebox-revolution": d.compact ? compactRevolution(d) : revolution(d,rear); break;
    default: return false;
  }
  if(d.compact) { d.w=215; d.h=42; }
  return true;
}
