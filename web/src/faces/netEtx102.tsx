import type { Drawing } from "./netDrawing";

const white = "#efefec", blue = "#397298";

// The plastic enclosure has a curved LED bezel. All connections are on the back.
function indicators(d: Drawing) {
  d.chassis(white,false,5);
  d.mark(<path d="M1 12C62 36 151 36 216 12V34Q216 42.5 207 42.5H10Q1 42.5 1 34Z" fill={blue}/>);
  d.mark(<path d="M1 12Q108 45 216 12Q108 52 1 12" fill="#28536f"/>);
  d.text(9,8,"ETX-102",4.4,d.ink,"start");
  d.text(208,8,"RAD",4.5,blue,"end");
  d.text(87,14,"NET",3);
  d.text(105,14,"NET/USER",3);
  d.text(137,14,"USER",3);
  d.mark(<path d="M119 16v-2h10m16 0h10v2" stroke={d.ink} strokeWidth=".55" fill="none"/>);
  ["PWR","TST/ALM","1","2","3","4","5","6"].forEach((tag,i)=>{
    const x=[54,71,87,105,119,131,143,155][i]!;
    d.text(x,19.5,tag,3);
    d.dot(x,24.5,1.35,i===1 ? "#985954" : "#719888","#5d7772");
  });
}

export function etx102(d: Drawing): boolean {
  if (d.id!=="rad-etx-102-100fx-4utp" || d.face==="side") return false;
  // The model picker can borrow the populated rear as its thumbnail.
  if (d.face==="front" && d.p.faces.front!==d.p.gear.faces.rear) {
    indicators(d);
    return true;
  }
  const {compact}=d;
  d.chassis(white,false,3.6);
  d.box(3,3,211,37,blue,1.2,"#305775");
  d.put("in1",21,23,27,21);
  d.put("c1",55,24,30,12);
  if (compact) {
    d.text(39,8,"ETX-102",6,white);
    d.text(55,35,"DB9",4.4,white);
  } else {
    d.text(21,8,"100-240V ~",2.7,white);
    d.text(55,13,"CONTROL",3.1,white);
    d.text(55,35,"DCE",2.8,white);
    d.text(84,8,"NET",3,white);
    d.text(107,8,"NET/USER",3,white);
    d.text(164.5,8,"USER",3,white);
    d.mark(<path d="M130 11V8h26m17 0h26v3" fill="none" stroke={white} strokeWidth=".55"/>);
  }
  // 100FX uses a Fast Ethernet SFP. Port 2 is a single NET/USER copper jack.
  ["s1","p2","p3","p4","p5","p6"].forEach((key,i)=>{
    const x=84+23*i, size=compact ? 19 : 15;
    d.put(key,x,24,size,i===0 ? size*.69 : size*.81);
    d.number(key,x,compact ? 10 : 14,white,4.2,8);
    if (!compact || i===0) d.text(x,35,i===0 ? "100FX" : "10/100BT",compact ? 4 : 2.8,white);
  });
  return true;
}
