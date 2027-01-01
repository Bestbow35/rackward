import type { Drawing } from "./netDrawing";

const shell="#222327", ink="#f2f1f0", slot="#0a0c0e", rim="#62666b";

// The FXS socket is a landmark, not a fifth Ethernet jack.
function phone(d: Drawing, x: number, y: number) {
  d.box(x-6,y-6,12,12,"#909496",.7);
  d.mark(<path transform={"translate("+x+" "+y+")"} d="M-5 5V-2H-2V-4H2V-2H5V5Z" fill="#22282c"/>);
  d.text(x,y+(d.compact?-10:10),"TEL",d.compact?4.5:3.1,ink);
}

function arrows(d: Drawing, x: number, y: number, radius: number) {
  for (const turn of [0,90,180,270]) {
    d.mark(<path transform={"translate("+x+" "+y+") rotate("+turn+") translate(0 -"+radius+")"}
      d="M-1.6 1 0-.65 1.6 1" stroke="#cbcdd0" strokeWidth=".8" fill="none"/>);
  }
}

function lan(d: Drawing, first: number, y: number, modern: boolean) {
  const pitch=d.compact?20:15.5;
  d.box(first-pitch/2,y-pitch*.42,4*pitch,pitch*.84,rim,.8);
  for (let i=0;i<4;i++) {
    const x=first+i*pitch;
    if (modern && i===3) {
      // The Switch tab identifies the last jack as the PoE output.
      d.box(x-pitch/2,y-pitch*.47,pitch,pitch*.94,"#4e90ba",.6);
      d.text(x,y+(d.compact?13:10.4),"PoE",d.compact?5.3:3.8,"#9cd4ff");
    }
    const key="p"+(i+1);
    d.put(key,x,y,pitch-1,d.compact?14:12,modern?0:180);
    d.number(key,x,y-(d.compact?12:9.5),ink,3.8,7);
  }
}

function pro2021(d: Drawing, rear: boolean) {
  const small=d.compact;
  if (small) { d.w=234; d.h=54; }
  d.chassis(shell,true,3);
  if (!rear) {
    for (const x of [10,259]) d.box(x,3,2.4,38,"#ca3840",.5);
    d.dot(111,8,2,slot,rim);
    d.text(239,12,"free PRO",5.5,ink);
    d.text(86,22,"N",4,ink);
    d.mark(<path d="M89 20q1.6 2 0 4m2-6q3 4 0 8m2-10q4 6 0 12" fill="none" stroke="#c3c6c8" strokeWidth=".9"/>);
    arrows(d,180,22,9);
    d.text(204,22,"↶",6,ink);
    return;
  }
  for (const x of small?[5,207]:[10,225]) {
    for (let i=0;i<(small?6:11);i++) d.box(x+i*3.2,4,1.8,d.h-8,slot,.8);
  }
  // The external ONU and the 4G modem connect below the LAN ports.
  if (small) {
    d.text(36,8,"Pro 21",6.5,ink);
    d.put("u1",32,21,6,14,90);
    phone(d,53,19);
    d.put("s1",76,19,18,12);
    d.text(76,7,"10G",6.3,ink);
    lan(d,102,19,false);
    d.put("in1",189,19,10,10);
    d.dot(200,20,1.4,slot,rim);
    d.put("s2",60,41,18,12);
    d.put("s3",157,41,18,12);
    d.text(74,41,"WAN 10G",6,ink,"start");
    d.text(170,41,"WAN 1G",6,ink,"start");
    return;
  }
  d.put("u1",70,12,6,14,90);
  phone(d,84,12);
  d.put("s1",103,12);
  d.text(103,21.5,"LAN 10G",3.1,ink);
  lan(d,123,12,false);
  d.put("in1",185,12);
  d.dot(197,15,2,slot,rim);
  d.put("s2",91,33,15,10.5,180);
  d.put("s3",160,33,15,10.5,180);
  d.text(79,33,"WAN 10G",3.4,ink,"end");
  d.text(148,33,"WAN 1G",3.4,ink,"end");
  for (const x of [109,178]) for (let i=0;i<8;i++) d.box(x+i*3,24,1.7,18,slot,.5);
}

function pro2025(d: Drawing, rear: boolean) {
  const small=d.compact;
  if (small) { d.w=236; d.h=45; }
  d.chassis("#28282c",true,3);
  for (let i=0;i<9;i++) {
    const inset=rear?0:5-Math.abs(4-i);
    const y=5+i*4;
    d.box(small?5:16,y,(small?10:32)-inset,2.3,slot,1);
    d.box((small?221:247)+inset,y,(small?10:32)-inset,2.3,slot,1);
  }
  if (!rear) {
    d.box(13,2,1.6,41,"#ca3840",.6);
    d.box(280,2,1.6,41,"#ca3840",.6);
    d.text(75,22,"free PRO",6.2,ink);
    d.dot(117,9,2,slot,rim);
    d.dot(187,22,11.4,"#121418","#abaeb2");
    d.dot(187,22,10,"#212125",rim);
    arrows(d,187,22,7.4);
    return;
  }
  if (small) {
    d.text(30,14,"Pro",6.8,ink);
    d.text(30,24,"25",7.5,ink);
  } else {
    d.box(65,1,165,43,"#1b1c20",.5,rim);
    d.box(51,1,14,43,shell,.5,rim);
    d.dot(58,26,2.5,slot,rim);
    d.dot(221,17,2,slot,rim);
  }
  const fibre=small?85:116, lan10=small?107:136;
  d.put("in1",small?47:82,26,10,4);
  d.text(small?47:82,35,"ALIM",small?4.1:3.1,ink);
  phone(d,small?64:98,23);
  d.put("s1",fibre,23,small?18:15,small?12:10.5);
  d.text(fibre,small?11:13,"FIBRE",small?5.7:3.3,ink);
  d.put("s2",lan10,23,small?18:15,small?12:10.5);
  d.text(lan10,small?11:13,"0",small?7:3.8,ink);
  d.text(lan10,small?36:33.4,"10G",small?6:3.8,ink);
  lan(d,small?131:158,23,true);
  d.text(small?151:173.5,small?36:33.4,"2.5G",small?5.5:3.8,ink);
  d.put("u1",small?211:237,23,6,14,90);
}

export function freePro(d: Drawing): boolean {
  if (d.face==="side") return false;
  const rear=d.face==="rear" || d.p.faces.front===d.p.gear.faces.rear;
  if (d.compact && !rear) return false;
  if (d.id==="free-freebox-pro-2021") pro2021(d,rear);
  else if (d.id==="free-freebox-pro-2025") pro2025(d,rear);
  else return false;
  return true;
}
