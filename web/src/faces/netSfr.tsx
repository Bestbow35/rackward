import { Drawing } from "./netDrawing";

// The fixed PON input and phone jack are panel landmarks, not extra LAN ports.
const lanYellow = "#f6cd35";
function optical(d: Drawing, x: number, y: number) {
  d.box(x-6.5,y-5,13,10,"#6dc37c",.7,"#172821");
  d.box(x-5,y-3.8,10,7.6,"#194437");
  d.box(x-3.9,y-2.6,7.8,5.2,"#b8cdbf");
}
function pon(d: Drawing, x: number, y: number) {
  optical(d,x,y);
  d.text(x+9,y,"PON",2.7,d.ink,"start");
}

function phone(d: Drawing, x: number, y: number, left = false) {
  d.box(x-6.5,y-8,13,16,"#c0c3c4",.7,"#53595e");
  d.mark(<path transform={`translate(${x} ${y}) scale(${left?-1:1} 1)`}
    d="M-5-6H2V-3H5V3H2V6H-5Z" fill="#43474b"/>);
  if (!d.compact) d.text(x+(left?-9:9),y,"TEL",2.8,d.ink,left?"end":"start");
}

function button(d: Drawing, x: number, y: number, r: number) {
  d.dot(x,y,r,"#101217","#555b60");
  d.dot(x,y,r*.76,"#35383b");
}

function lan(d: Drawing, x: number, top: number, count: number, right = false, turn: 90 | 270 = 90) {
  d.box(x-7.5,top-9,15,18*count,lanYellow,.8);
  for (let i=0; i<count; i++) {
    const y=top+18*i, key="p"+(i+1);
    d.put(key,x,y,12.5,15,turn);
    if (right) d.text(x+14,y,"LAN"+(i+1),3.7);
    else d.number(key,x-12,y,d.ink,5.4);
  }
}

function seven(d: Drawing, rear: boolean) {
  // Include the flared foot in the silhouette.
  d.w=56; d.h=244; d.ink="#e1e4e6";
  d.mark(<path d="M3 11Q3 1 13 1H43Q53 1 53 11V199Q53 221 55.5 238Q56 243 51 243H5Q0 243 .5 238Q3 221 3 199Z"
    fill="#343638" stroke="#626569" strokeWidth=".65"/>);
  if (!rear) {
    d.mark(<path d="M3 40L53 27" stroke="#202225" strokeWidth=".9"/>);
    ["TEL","@","S","⏻"].forEach((tag,i)=>{
      d.text(23,94+17*i,tag,i===0?3.5:5);
      d.dot(30,94+17*i,1.8,"#161a1c","#6b7175");
    });
    return;
  }
  d.box(9,8,38,27,"#d4d7d6",1);
  d.vent(34,12,5,5,2.1,"#575d62");
  [18,13,19].forEach((w,i)=>d.box(12,21+4*i,w,1,"#777e83"));
  phone(d,29,65);
  button(d,26,81,1.7);
  d.text(30,81,"RESET",2.65,d.ink,"start");
  lan(d,29,112,4,true);
  button(d,29,190,5);
  d.text(40,190,"ON/OFF",2.6);
  d.put("in1",29,205,12,11);
  d.number("in1",15,205);
  pon(d,28,222);
}

function eight(d: Drawing, rear: boolean, xgs: boolean) {
  // Normalised photo coordinates, including the stand. The 8X has no
  // published enclosure dimensions in the source.
  d.w=72; d.h=244; d.ink="#e1e4e6";
  d.box(17,.5,38,11,"#36393b",2);
  d.box(18,230,36,9,"#14171a",1);
  d.box(.5,235,71,7.5,"#34373a",2,"#717579");
  d.box(14,5,44,228,"#282a2d",7,"#565d64",.65);
  d.box(16,7,20,223,"#323538",5);
  d.box(35.6,5,.8,227,"#171a1d");
  if (!rear) {
    ["PON","INTERNET","WPS","WIFI","TEL","POWER"].forEach((label,i)=>{
      d.dot(36,111+i*8,1.1,"#727a81");
      d.text(39,111+i*8,label,2.85,d.ink,"start");
    });
    for (const y of [187,206]) {
      button(d,36,y,4.7);
      d.text(42,y,y===187?"WPS":"WIFI",3,d.ink,"start");
    }
    return;
  }
  d.box(19,15,34,214,"#1b1e20",6,"#42474b");
  button(d,34,xgs?56:41,1.7);
  d.text(38,xgs?56:41,"RESET",2.5,d.ink,"start");
  phone(d,36,xgs?70:58);
  lan(d,36,xgs?91:81,4);
  if (xgs) {
    d.put("s1",36,167,11.3,16,90);
    d.text(24,167,"10G",3.4);
    d.put("u1",30,185,4.5,10,90);
    d.number("u1",41,185);
    button(d,36,199,4.4);
    pon(d,36,212);
    d.put("in1",36,223,11,9);
    d.number("in1",47,223);
  } else {
    pon(d,36,157);
    d.put("u1",36,175,14,6);
    d.number("u1",48,175);
    button(d,36,194,5);
    d.put("in1",36,212,12,11);
    d.number("in1",47,212);
  }
}

function ten(d: Drawing, rear: boolean) {
  d.w=97; d.h=198;
  d.mark(<path d="M2 190L16 11Q17 1 26 1H71Q80 1 81 11L95 190Q95 197 88 197H9Q2 197 2 190Z" fill="#373739" stroke="#595a60"/>);
  d.mark(<path d="M11 193L22 7Q23 1 28 1H69Q74 1 75 7L86 193Z" fill="#eae7e2"/>);
  if (!rear) {
    d.box(11,184,75,12,"#e1dfda",3);
    d.box(42,55,13,2,"#7a7b7f",1);
    d.box(26,69,45,91,"#242326",.8);
    d.box(32,81,33,66,"#3c3b3e",3);
    d.text(39,87,"SFR",3.4,"#edeae8");
    // Monochrome e-ink home screen.
    for(const x of [34,49.5]) for(const y of [102,119])
      d.box(x,y,13.5,14,"#d1cfca",1.3);
    d.dot(40.75,109,4.4,"#363639");
    d.mark(<path d="M36 109H45M41 104Q36 109 41 114Q46 109 41 104" stroke="#d1cfca" strokeWidth=".85" fill="none"/>);
    d.mark(<path d="M52 108Q56 104 60 108M53.5 110Q56 107.5 58.5 110M56 112h.1" stroke="#363639" strokeLinecap="round" strokeWidth="1.45" fill="none"/>);
    d.mark(<path d="M38 129Q36 123 44 122Q44 130 38 129L42 125M53 122L55 124L54 126L56 128L58 127L60 129Q56 132 52 125Z" fill="#363639"/>);
    return;
  }
  for (let i=0;i<8;i++) d.box(24+6.6*i,5,3.1,18,"#212125",1.5);
  button(d,63,34,1.65);
  d.text(59,34,"RESET",3.2,d.ink,"end");
  phone(d,61,48,true);
  d.box(20,59,25,84,"#f7f5f2",2);
  d.mark(<text x="40" y="65" transform="rotate(90 40 65)" fill="#31343b" fontSize="4" fontWeight="bold">BOX 10+</text>);
  lan(d,61,67,3,false,270);
  d.box(53.5,114,15,18,"#282a2e",.6);
  d.put("p4",61,123,12.5,15,270);
  d.number("p4",49,123,d.ink,5.4);
  d.text(74,129,"10G",3.8);
  d.put("u1",66,142,4.5,10,90);
  d.number("u1",59,142,d.ink,3.3);
  button(d,63,155,3.2);
  d.text(56,155,"ON/OFF",3.15,d.ink,"end");
  d.put("in1",62,168,12,10);
  d.number("in1",49,168,d.ink,3.5);
  d.box(43,190,11,3.8,"#659578");
  d.box(16,189,65,3,"#cdcac6",1);
}

// Lay the towers down with the top to the left. Keep the telephone,
// power and optical landmarks in the same sequence as the rear drawing.
function onMap(d: Drawing): boolean {
  const seven=d.id==="sfr-box-7-fibre", eight=d.id==="sfr-box-8-fibre";
  const xgs=d.id==="sfr-box-8x", ten=d.id==="sfr-box-10-plus";
  if (!seven && !eight && !xgs && !ten) return false;
  d.w=xgs ? 238 : 220;
  d.h=42;
  d.ink=ten ? "#282a2e" : "#e1e4e6";
  if (ten) {
    d.mark(<path d="M1 10Q1 5 8 5L212 1Q219 1 219 7V35Q219 41 212 41L8 37Q1 37 1 32Z" fill="#eae7e2" stroke="#595a60" /> );
    for (let i=0;i<6;i++) d.box(5,11+4*i,9,2,"#212125",1);
    d.box(212,10,3,21,"#cdcac6",1);
  } else if (seven) {
    d.mark(<path d="M1 10Q1 4 8 4H175L215 1Q219 1 219 5V37Q219 41 215 41L175 38H8Q1 38 1 32Z" fill="#343638" stroke="#626569" /> );
    d.box(8,10,40,22,"#d4d7d6",1);
  } else {
    d.box(d.w-6,1,5,40,"#34373a",2,"#717579");
    d.box(1,3,d.w-9,36,"#282a2d",7,"#565d64");
    d.box(44,5,d.w-58,32,"#1b1e20",5,"#42474b");
  }
  d.text(ten?32:25,17,"SFR",7,seven?"#353739":d.ink);
  d.text(ten?32:25,26,seven?"Box 7":ten?"Box 10+":xgs?"Box 8X":"Box 8",7.5,seven?"#353739":d.ink);
  const x=ten||seven ? 83 : 75;
  phone(d,x-21,24,true);
  d.text(x-21,10,"TEL",5.2);
  const count=ten ? 3 : 4;
  d.box(x-10.5,16,21*count,18,lanYellow,1);
  for (let i=0;i<4;i++) {
    const cx=x+21*i+(ten&&i===3 ? 3 : 0);
    if (ten && i===3) d.box(cx-10,16,20,18,"#282a2e",1);
    d.put("p"+(i+1),cx,25,17.5,14,ten?180:0);
    d.number("p"+(i+1),cx,10,d.ink,4,7.8);
    if (ten && i===3) d.text(cx,36.8,"10G",5);
  }
  if (xgs) {
    d.put("s1",162,25,18,12);
    d.text(162,10,"10G",7);
    d.put("u1",180,25,10,4);
    button(d,193,25,4);
    optical(d,205,25);
    d.put("in1",219,25);
  } else if (eight) {
    optical(d,159,25);
    d.put("u1",174,25,6,14,90);
    button(d,185,25,4);
    d.put("in1",198,25);
  } else if (seven) {
    button(d,168,25,5.5);
    d.put("in1",183,25);
    optical(d,202,25);
  } else {
    d.put("u1",170,25,10,4);
    button(d,184,25,4);
    d.put("in1",198,25);
    d.box(214,17,3,9,"#659578");
  }
  return true;
}

export function sfr(d: Drawing): boolean {
  if (d.face === "side") return false;
  if (d.compact) return onMap(d);
  const rear = d.face === "rear" || (!!d.p.gear.faces.rear && d.p.faces.front === d.p.gear.faces.rear);
  switch (d.id) {
    case "sfr-box-7-fibre": seven(d,rear); break;
    case "sfr-box-8-fibre": eight(d,rear,false); break;
    case "sfr-box-8x": eight(d,rear,true); break;
    case "sfr-box-10-plus": ten(d,rear); break;
    default: return false;
  }
  return true;
}
