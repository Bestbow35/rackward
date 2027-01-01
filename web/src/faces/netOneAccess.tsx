import type { Drawing } from "./netDrawing";

const shell = "#f4f4f3", ink = "#222930", blue = "#076594";
const ethernet = "#ffe66b", isdn = "#ee9045", dsl = "#c2b5dc";

// DSL and the two PRI jacks are visible landmarks, never Ethernet targets.
function lineJack(d: Drawing, x: number, y: number) {
  d.box(x-7,y-6,14,12,"#64656b",.45);
  d.mark(<path d={`M${x-6} ${y-4}h12v8h-4v1h-4v-1h-4Z`} fill="#17191d"/>);
}

function rear(d: Drawing) {
  const {compact}=d;
  if (compact) {
    d.w=284;
    d.h=50;
  }
  d.chassis(shell,false,2);
  const y=compact ? 28 : 49;
  const dc=compact ? 19 : 44, consoleX=compact ? 76 : 123;
  d.put("in1",dc,y,10,10);
  d.put("c1",consoleX,y,compact ? 17 : 15,compact ? 14 : 12);
  d.text(consoleX,y-11,"CONSOLE",compact ? 4.2 : 3.2);
  if (compact) {
    d.text(6,9,"ONE700",6.4,blue,"start");
  } else {
    d.text(dc,y-11,"12V DC",3.1);
    for (const x of [30,303]) {
      d.dot(x,12,5,shell,"#7f8186");
      d.text(x,20,"WLAN",3);
    }
    for (const cy of [31,47]) d.box(27,cy-5,6,10,shell,3,"#9c9da1");
    ["STATUS","VDSL / ADSL","IP","WLAN","SFP","AUX","COM"].forEach((tag,i)=>{
      const x=[46,65,119,140,160,278,296][i]!;
      d.dot(x,60,1.35,"#d1d2d3","#717579");
      d.text(x+(i===1 ? 3 : -3),60,tag,2.9,ink,i===1 ? "start" : "end");
    });
  }

  const dx=compact ? 48 : 79, dy=compact ? y : 31;
  d.box(dx-9,dy-13,18,21,dsl,.5);
  d.text(dx,dy-10,compact ? "DSL" : "VDSL/ADSL",compact ? 4.2 : 2.7);
  lineJack(d,dx,dy);

  // The leftmost two openings in the yellow bank share Fast Ethernet 1/0.
  const sfp=compact ? 103 : 171, utp=compact ? 126 : 193;
  const lan=compact ? 152 : 215, pitch=compact ? 23 : 15;
  const labelY=y-(compact ? 13 : 10);
  d.box(sfp-10,y-(compact ? 18 : 13),lan+3*pitch+20-sfp,compact ? 28 : 21,ethernet,.5);
  d.put("s1",sfp,y,compact ? 18 : 15,compact ? 13 : 10.5);
  d.put("p5",utp,y,compact ? 18 : 15,compact ? 15 : 12);
  d.text(sfp,labelY,"SFP",compact ? 5.8 : 3.4);
  d.text(utp,labelY,"UTP",compact ? 5.8 : 3.4);
  d.text((sfp+utp)/2,compact ? 43 : labelY,compact ? "WAN 1/0" : "1/0",compact ? 5.4 : 3.2);
  for (let i=0;i<4;i++) {
    const x=lan+pitch*i;
    d.put("p"+(i+1),x,y,compact ? 19 : 14.5,compact ? 15 : 12);
    d.text(x,labelY,"0/"+i,compact ? 6.7 : 3.6);
  }
  if (!compact) d.text(lan+1.5*pitch,labelY,"ETH",3.1);

  const pri=compact ? 249 : 281;
  d.box(pri-10,y-13,36,21,isdn,.5);
  lineJack(d,pri,y);
  lineJack(d,pri+16,y);
  d.text(pri+8,y-10,"PRI",compact ? 4.2 : 3.3);
  if (!compact) {
    d.text(pri-3,y-10,"5/0",3.3);
    d.text(pri+19,y-10,"5/1",3.3);
  }
}

export function oneAccess(d: Drawing): boolean {
  if (d.id!=="oneaccess-one700-2p-av2-5t-a" || d.face==="side") return false;
  if (d.face==="rear" || d.p.faces.front===d.p.gear.faces.rear) {
    rear(d);
  } else {
    d.chassis(blue,true,2);
    d.box(.8,61.2,d.w-1.6,5,shell,.5);
    d.text(16,19,"ONEACCESS",8.7,shell,"start");
    d.text(307,21,"ONE700",11.6,shell,"end");
    d.text(75,57,"Status",3.7,shell);
    d.dot(75,63.5,1.3,"#6b9585","#436b60");
  }
  return true;
}
