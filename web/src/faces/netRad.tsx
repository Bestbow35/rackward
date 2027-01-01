import type { Drawing } from "./netDrawing";

const white = "#efefec", silver = "#dbdad5", blue = "#397298", ink = "#252d36";

// The LED bezel and the terminal face are on opposite sides of the plastic
// enclosure. The metal units put their sockets and status LEDs on the front.
function bezel(d: Drawing) {
  d.chassis(white,false,5);
  d.mark(<path d="M1 12C62 36 151 36 216 12V34Q216 43 207 43H10Q1 43 1 34Z" fill={blue}/>);
  d.mark(<path d="M1 12Q108 45 216 12Q108 52 1 12" fill="#28536f"/>);
  d.text(9,8,"ETX-203AX",4.4,ink,"start");
  d.text(208,8,"RAD",4.5,blue,"end");
  const tags=["TEST","NET 1","2","3","4","5","6"];
  tags.forEach((s,i)=>{
    const x=78+10*i;
    d.text(x,20,s,3);
    d.dot(x,25,1.35,"#719888","#5d7772");
  });
  d.text(78,15.5,"ALM",2.5);
  d.text(78,11.5,"PWR",2.5);
  d.text(123,14,"USER",3);
  d.mark(<path d="M98 16v-2h17m16 0h8v2" stroke={ink} strokeWidth=".55" fill="none"/>);
}

function ax(d: Drawing, metal: boolean, model: string) {
  const {w,compact}=d;
  const color=metal ? ink : white;
  d.chassis(metal ? silver : white,false,metal ? 1 : 3.6);
  if (!metal) d.box(3,3,w-6,37.7,blue,1.2,"#305775");
  d.put("in1",20,22,27,21);
  d.put("c1",52,14,14.4,11.7,180);
  d.put("m1",52,29,14.4,11.7);
  if (compact) {
    d.text(7,6.1,model,5.1,color,"start");
    d.text(136,5.5,d.socket("s4") ? "2 SFP + 2 RJ45 + 2 SFP" : d.socket("s3") ? "1 SFP + 3 RJ45 + 2 SFP" : "2 SFP + 4 RJ45",4.6,color);
    d.text(52,37.5,"MGT",4.2,color);
  } else {
    d.box(36,10,6,6,"#efcc47",.2,"#81703b");
    d.text(39,13,"!",4);
    d.text(20,36,"POWER",2.7,color);
    d.text(52,5.8,"CONTROL",2.6,color);
    d.text(52,37.9,"MNG-ETH",2.7,color);
    if (metal) {
      d.text(137,6,model,4.6);
      d.dot(207,30,1.4,"#60796b");
      d.dot(207,35,1.4,"#7c514c");
      d.screw(207,6);
      d.screw(7,38);
    } else {
      d.text(20,7,"100-240V ~",2.5,color);
      d.text(139,8,"USER",3.3,color);
      d.mark(<path d="M118 11v-3h12m18 0h46v3" fill="none" stroke={color} strokeWidth=".55"/>);
    }
  }

  // The actual media vary by ordering code. NET 1 and NET/USER 2 precede
  // the four user ports in the same order as the numbers on the chassis.
  const data=d.sockets.filter(s=>s.key.startsWith("p") || s.key.startsWith("s"));
  data.forEach((s,i)=>{
    const cx=75+i*23, cage=s.type==="sfp";
    const size=compact ? 19 : 15;
    d.put(s.key,cx,compact ? 26 : 27,size,cage ? size*.69 : size*.81);
    d.number(s.key,cx,compact ? 12 : 16,color,4.2,8);
    if (!compact) {
      if (i<2 || metal) d.text(cx,metal ? 11 : 9,s.title??"",2.7,color);
      d.dot(cx-5,36,1,"#485952");
      d.dot(cx+5,36,1,"#485952");
    }
  });
}

function combo(d: Drawing) {
  // ACR/19 has two AC supplies. No optional clock or E1/T1 module.
  const {compact}=d;
  if (compact) d.w=304;
  d.chassis(white);
  d.mark(<path d="M1 1H14Q34 22 14 42.7H1Z" fill="#177fa2"/>);
  d.text(10,22,"RAD",compact ? 5.4 : 4.2,white);
  const control=compact ? 31 : 37;
  const mgmt=compact ? 50 : 53;
  d.put("c1",control,30);
  d.put("m1",mgmt,30);
  d.text(control,20,compact ? "CTL" : "CONTROL",compact ? 4.5 : 2.8);
  d.text(mgmt,20,compact ? "MGT" : "MNG-ETH",compact ? 4.5 : 2.8);
  if (!compact) {
    d.dot(26,26,1,"#586654");
    d.dot(26,33,1,"#8d6363");
    d.text(26,22,"PWR",2.2);
    d.text(26,37,"ALM",2.2);
    d.text(72,3.8,"NET",2.8);
    d.text(89,3.8,"NET/USER",2.5);
    d.text(130,3.8,"USER",2.8);
    d.text(113,40.5,"10/100/1000BT",2.6);
    d.box(166,4.7,64,33,"#dededb",.45,"#b7b6b0");
    d.text(257,9,"ETX-205A",5.2);
  } else {
    d.text(40,8,"ETX-205A",6.4);
    d.text(240,7,"ACR / 19",5.6);
  }
  for (let i=0;i<6;i++) {
    const x=(compact ? 73 : 72)+i*(compact ? 20 : 16.5);
    d.put("s"+(i+1),x,compact ? 9 : 12,compact ? 18 : 15,compact ? 12 : 10.5);
    d.text(x,compact ? 19.7 : 20.5,String(i+1),compact ? 7 : 3.8);
    d.put("p"+(i+1),x,compact ? 32 : 30,compact ? 18 : 15,compact ? 14 : 12);
  }
  for (let i=0;i<2;i++) {
    const x=(compact ? 215 : 317)+i*(compact ? 51 : 65);
    const y=compact ? 25 : 22;
    d.box(x-(compact ? 22 : 32),compact ? 12 : 1,compact ? 44 : 64,compact ? 28 : 41,silver,1,"#a4a19a");
    d.put("in"+(i+1),x,y,compact ? 26 : 31,compact ? 20 : 23);
    if (!compact) {
      d.screw(x-26,6);
      d.screw(x+26,6);
      d.dot(x-22,27,1.5,"#5b7566");
      d.text(x,37.5,"100-240V AC",2.8);
      d.text(x-27,39,"PS"+(i+1),2.6);
    }
  }
  if (!compact) d.screw(427,22);
}

export function rad(d: Drawing): boolean {
  if (d.face==="side") return false;
  switch (d.id) {
    case "rad-etx-203ax-2sfp-4utp":
    case "rad-etx-203ax-2sfp-2sfp2utp":
      // The catalogue thumbnail borrows the populated back as its front.
      if (d.face==="rear" || d.p.faces.front===d.p.gear.faces.rear) ax(d,false,"ETX-203AX");
      else bezel(d);
      return true;
    case "rad-etx-203ax-me-2sfp-4utp":
      ax(d,true,"ETX-203AX ME");
      return true;
    case "rad-etx-203ax-n-1sfp1utp-2utp2sfp":
      ax(d,true,"ETX-203AX N");
      return true;
    case "rad-etx-205a-acr-19":
      combo(d);
      return true;
    default:
      return false;
  }
}
