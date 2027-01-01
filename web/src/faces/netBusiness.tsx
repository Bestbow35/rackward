import type { Drawing } from "./netDrawing";

type Model = 132 | 140 | 150;
const amber = "#f4ce4e", white = "#e7e7e4", orange = "#ff8b38", dark = "#17191d";

// The ADSL and ISDN sockets share the panel with Ethernet but never carry
// Ethernet cables. Keep them out of the Gear socket list.
function jack(d: Drawing, x: number, y: number, size: number) {
  d.mark(<g transform={`translate(${x} ${y}) scale(${size/14})`}>
    <rect x="-7" y="-6" width="14" height="12" rx=".65" fill="#45484b"/>
    <path d="M-6-4H6V4H2V5H-2V4H-6Z" fill="#0b1014"/>
    <path d="M-2-4v3M0-4v3M2-4v3" stroke="#ab945f" strokeWidth=".8"/>
  </g>);
}

function bri(d: Drawing, x: number, y: number) {
  const size=d.compact?7.5:15, step=size+1;
  d.box(x-step/2,y-step*.79,step*4,step*1.6,"#d88646",.6);
  d.box(x-step/2+.5,y-step*.5,step*4-1,step,"#fbf2de",.3);
  for (let i=0;i<4;i++) {
    jack(d,x+step*i,y,size-1);
    if (!d.compact) d.text(x+step*i,y+10.2,"5/"+i,3.2,dark);
  }
  d.text(x+step*1.5,y-(d.compact?10.3:10.1),"BRI",d.compact?4.7:3.3,d.compact?white:dark);
}

function lan(d: Drawing, x: number, y: number, model: Model) {
  const step=d.compact?21:17;
  const fill=model===150?"#fbe537":model===140?"#fff0ac":amber;
  d.box(x-step/2,y-(d.compact?9:13),4*step,d.compact?18:26,fill,.6);
  for (let i=0;i<4;i++) {
    const cx=x+step*i;
    d.put("p"+(i+1),cx,y,d.compact?18:15,d.compact?15:12);
    d.text(cx,y+(d.compact?-14:10),"0/"+i,d.compact?6.6:3.8,d.compact?white:dark);
  }
  if (!d.compact) d.text(x+step*1.5,y-10,model===150?"GE LAN":"LAN",3.4,dark);
}

function wan(d: Drawing, x: number, y: number, model: Model) {
  // One interface, two physical openings. The 132 has SFP on the left.
  const gap=d.compact?22:20;
  const sfp=model===132?x:x+gap, copper=model===132?x+gap:x;
  d.box(x-gap/2,y-(d.compact?9:13),gap*2,d.compact?18:26,white,.6);
  d.put("s1",sfp,y,d.compact?18:15,d.compact?13:10.5);
  d.put("p5",copper,y,d.compact?18:15,d.compact?15:12);
  if (d.compact) {
    d.text(sfp,y-14,"SFP",6.1,white);
    d.text(copper,y-14,"1/0",6.6,white);
    d.text(x+gap/2,y+12.4,"WAN 1/0",4.4,white);
  } else {
    d.text(x+gap/2,y-10,model===150?"GE WAN":"WAN HIGH SPEED",3.2,dark);
    d.text(sfp,y+10,"SFP",3.2,dark);
    d.text(copper,y+10,"RJ45",3.2,dark);
    d.text(x+gap/2,y+10,"1/0",3.2,dark);
  }
}

function compact(d: Drawing, model: Model) {
  // Keep the rear order while shortening the antennae and non-network banks.
  const old=model===132;
  d.w=old?276:254; d.h=46;
  d.box(.5,4,d.w-1,39,"#15171a",3,"#565d64",.8);
  d.box(4,7,d.w-8,33,"#292a2f",1);
  for (const x of [12,d.w-27]) d.box(x,43,15,2,dark,1);
  if (model!==150) for(const x of [6,d.w-9]) d.box(x,0,3.2,17,"#393a40",1,"#707782");
  d.text(24,18,"LBB",7.5,orange);
  d.text(24,28,String(model),8.5,white);
  const x=model===140?210:model===150?53:71;
  d.put("c1",x,25,14,12);
  d.text(x,13,"Console",4.4,white);
  const dsl=model===150?239:49;
  d.box(dsl-8,16,16,18,model===150?"#e1cce3":"#ccd0d4",.7);
  jack(d,dsl,25,12);
  d.text(dsl,12,"DSL",5,white);
  d.put("in1",model===150?216:d.w-17,25,10,10);
  lan(d,old?141:model===140?73:78,25,model);
  wan(d,old?95:model===140?160:165,25,model);
  if (old) bri(d,221,25);
  if (model===150) {
    d.dot(200,27,1.5,"#131719","#eb633c");
    d.box(204,18,5,14,"#0d0e10",.8);
    d.box(205,19,3,5,"#414549",.4);
  }
}

function antennae(d: Drawing) {
  for (const x of [13,287]) {
    d.box(x-5,82,10,9,"#14171b",3,"#44484f");
    d.mark(<path d={`M${x-4} 87l1.8-84q2.2-4 4.4 0L${x+4} 87Z`} fill="#2c3036" stroke="#646771" strokeWidth=".7"/>);
    d.box(x-1.6,6,.7,78,"#444951");
  }
}

function front(d: Drawing, model: Model, top: number) {
  d.text(12,top+18,"Livebox Business",8,orange,"start");
  d.text(82,top+18,String(model),6.2,white,"start");
  d.box(258,top+19,22,22,"#f58128",.5);
  const tags=model===150 ? ["Status","IP","WiFi","Maintenance","SFP","ADSL / VDSL","WPS"] :
    model===140 ? ["Status","ADSL / VDSL","IP","WiFi","Maintenance"] :
      ["Status","ADSL","SFP","IP","WiFi","Maintenance","Com"];
  tags.forEach((tag,i)=>{
    const x=139+i*(model===140?15:11), y=top+35;
    d.dot(x,y+5,1.8,"#101217","#555861");
    d.mark(<text x={x} y={y} transform={`rotate(${model===150?-62:-90} ${x} ${y})`}
      fontSize="3.9" fill={white} fontFamily="Arial, sans-serif">{tag}</text>);
  });
  if (model===150) {
    d.dot(223,top+39,5.6,white);
    d.text(223,top+39,"↻",8,dark);
  }
}

function rear(d: Drawing, model: Model, y: number) {
  const x=model===140?172:model===150?55:48;
  const dsl=model===150?276:26;
  const dc=model===150?236:274;
  d.put("c1",x,y,14,12);
  d.text(x,y-10,"CONSOLE",3.2,white);
  d.put("in1",dc,y,10,10);
  d.text(dc,y+10,"12V DC",3.4,white);
  d.box(dsl-10,y-13,20,26,model===150?"#e1cce3":"#ccd0d4",.7);
  jack(d,dsl,y,12);
  d.text(dsl,y+(model===150?10:-10),model===132?"ADSL":"ADSL / VDSL",2.65,dark);
  if (model===132) {
    wan(d,72,y,model);
    lan(d,115,y,model);
    bri(d,190,y);
  } else if (model===140) {
    lan(d,48,y,model);
    wan(d,123,y,model);
  } else {
    lan(d,79,y,model);
    wan(d,151,y,model);
    d.dot(208,y+5,2,"#131719","#eb633c");
    d.text(208,y,"Reset",3.3,white);
    d.box(217,y-8,8,17,"#0d0e10",.8);
    d.box(218,y-6,6,6,"#414549",.4);
    d.box(278,y-28,6,17,"#0f1215",3,"#4c5258");
  }
}

export function business(d: Drawing): boolean {
  if (d.face==="side") return false;
  const model=d.id==="orange-livebox-business-132"?132:d.id==="orange-livebox-business-140"?140:
    d.id==="orange-livebox-business-150"?150:undefined;
  if (!model) return false;
  const back=d.face==="rear" || d.p.faces.front===d.p.gear.faces.rear;
  if (d.compact) {
    if (!back) return false;
    compact(d,model);
    return true;
  }
  // Coordinates from the panel photos. The manuals give no chassis dimensions.
  const top=model===150?3:80;
  d.w=300; d.h=top+62;
  if (!back && model!==150) antennae(d);
  d.box(1,top,298,58,"#15171a",3,"#565d64",.8);
  d.box(5,top+4,290,48,back?"#292a2f":"#202024",1);
  for (const x of [12,273]) d.box(x,top+58,15,3,"#15181d",1);
  if (back) {
    rear(d,model,top+32);
    if (model!==150) antennae(d);
  } else front(d,model,top);
  return true;
}
