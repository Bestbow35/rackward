import type { Drawing } from "./netDrawing";

function screen(p: Drawing, x: number, y: number) {
  p.box(x-11.45,y-11.45,22.9,22.9,"#0c182b",2.2,"#303742");
  p.dot(x,y,4.9,"#203b5a","#2862ad");
  if (!p.compact) {
    for (const d of [-1,1]) {
      p.dot(x+d*6.65,y+6.46,1.34,"#256cdc","#bbc9df");
      p.box(x+(d>0?5:-11),y,6,.25,"#326196");
      p.box(x,y+(d>0?5:-11),.25,6,"#326196");
    }
    p.box(x-7.9,y-7.88,2.87,2.15,"#bad5ff");
    for (let i=0;i<3;i++) p.box(x+5.25+i*.95,y-5.5-i*.84,.58,1+i*.84,"#aacbff");
  }
  p.dot(x,y,2.54,"#60a5ff");
}

function speed(p: Drawing,x: number,w: number,tag: string) {
  if (p.compact) return;
  p.box(x,39.2,w,2.55,"#929ba7");
  p.text(x+w/2,40.46,tag,1.96,"white");
}

function poe(p: Drawing,key: string,x: number,y: number) {
  const s = p.socket(key);
  if (!s?.poe || p.compact) return p.number(key,x,y,p.ink,2.8,4.9);
  p.text(x-2,y,s.label,2.8);
  p.mark(<path d="M.4 -1.6L-1 .23H-.1L-.42 1.65L1.05 -.47H.18Z" fill="#283034" transform={`translate(${x+1.4} ${y})`}/>);
  p.text(x+4,y,s.poe.slice(3),2.3);
}

function unifiRack(p: Drawing) {
  const {w,h,id,compact} = p;
  const max16 = id.endsWith("max-16-poe"), max24 = id.endsWith("max-24-poe");
  const beast = id.endsWith("beast"), agg = id.endsWith("aggregation");
  p.chassis("#cbd0d5");
  screen(p,16.9,h*.485);
  if (!compact) {
    p.text(16.9,h-5.85,p.p.gear.model.startsWith("USW") ? (max16||max24?"USW Pro Max":agg?"USW":"USW Pro") : p.p.gear.model,2.68);
    const vents = max16?4:5, step = (w-55)/vents;
    for (let i=0;i<vents;i++) {
      const x = 36.5+i*step;
      p.box(x,2.6,step-2.95,1.5,"#23292f");
      for (const j of [1,2]) p.box(x+(step-3)*j/3,2.7,.65,1.3,"#878e94");
    }
    p.dot(w-14.2,h-5.9,1,"#30383e");
    p.text(w-12,h-5.9,"RESET",1.82,p.ink,"start");
  }
  const twin = (key:string,x:number,lower:boolean,sfp=false) => {
    p.put(key,x,sfp?h*(lower?.68:.32):lower?29.02:14.98,sfp?14.88:13.74,sfp?10.31:11.42,lower?180:0);
    if (!beast || compact || key!=="p2") poe(p,key,x,lower?37.1:6.48);
  };
  if (max16 || max24) {
    const groups = max16?2:3;
    for (let i=0;i<groups;i++) {
      const start = max16 ? w*(.1359+.3609*i) : 43.1+117.3*i;
      p.box(start-7.54,20.78,115.26,12.94,"#9ca8af",.33,"#46535d");
      for (let j=0;j<8;j++) {
        const key = "p"+(1+8*i+j), x = start+14.3044*j;
        p.put(key,x,27.28,13.89,11.83);
        poe(p,key,x,36.48);
      }
    }
    const l = max16?280.35:397.1;
    for (let i=0;i<2;i++) {
      const key="s"+(1+i), x=l+i*15.97;
      p.put(key,x,29.52,14.7,9.97);
      p.number(key,x,36.66);
      if (!compact) p.box(x-1.07,19.1,2.14,2.14,"#fafbfd",.24,"#858e92");
    }
    speed(p,max16?211.85:270, max16?57.7:115.3,"2.5G");
    speed(p,l-7.65,31.3,"10G");
  } else if (agg || id.endsWith("pro-24-poe")) {
    if (!agg) for (let j=0;j<2;j++) {
      const start = w*(.4975+j*.1977);
      p.box(start-9,9.06,87.85,25.9,"#9aa3ae",.6,"#626974");
      for (let k=0;k<12;k++) twin("p"+(1+j*12+k),start+14.01*Math.floor(k/2),k%2===1);
    }
    for (let i=0;i<(agg?8:2);i++) twin("s"+(1+i),w*(agg?.8015+Math.floor(i/2)*.04412:.9345),i%2===1,true);
    speed(p,agg?346.7:405.49,agg?74.19:14.96,"10G");
  } else if (id.endsWith("xg-8")) {
    p.put("d1",254,29);
    p.put("u1",274,29);
    p.put("c1",298,29);
    for(let i=0;i<8;i++) twin("s"+(1+i),324+18*Math.floor(i/2),i%2===1,true);
    twin("p1",411,true);
    if (!compact) for (const [k,x] of [["d1",254],["u1",274],["c1",298]] as const) p.number(k,x,39);
  } else {
    const enterprise = id.endsWith("enterprise");
    const bays = p.p.gear.bays?.[0]?.sets[0]?.count ?? 0;
    for (let i=0;i<bays;i++) {
      const x = (beast?36.8:bays===2?72:184.5)+109*i;
      p.box(x,8,107,28.5,"#bdc4cb",.8,"#49515c",.7);
      if (!compact) {
        p.box(x+.5,8.5,2,27.5,"#3e454d");
        p.dot(x+98,22.2,1.05,"#f8f9fa","#7b8795");
        p.text(x+53,39,String(i+1),2.2);
      }
    }
    const ports = beast?[294,313,333,353,374]:enterprise?[352]:[316,332,348,364];
    ports.forEach((x,i)=>{
      p.box(x-7.94,9.04,15.88,25.84,"#9aa4ac",.56,"#747b82");
      twin("p"+(i*2+1),x,false);
      twin("p"+(i*2+2),x,true);
    });
    if (!beast && !enterprise) {
      twin("p9",394,true);
      p.text(394,18,"WAN",compact?3.5:2.72);
    }
    const cages = beast||enterprise ? [397.1,413.3]:[413];
    cages.forEach((x,i)=>{
      twin("s"+(i*2+1),x,false,true);
      twin("s"+(i*2+2),x,true,true);
      speed(p,x-7.4,14.8,i?"25G":"10G");
    });
    if (!compact && beast) {
      p.box(285.4,35.6,17.2,3.5,"#2966b5");
      p.text(294,37.25,"2  Shadow Mode",1.5,"white");
    }
    if (!compact && enterprise) p.vent(65,9.8,68,7,3.8,"#717981");
  }
}

function rear(p: Drawing) {
  const {w,h,id,compact} = p;
  p.chassis("#b7bdc3");
  const dual = id.endsWith("enterprise"), beast=id.endsWith("beast");
  const rps=p.socket("in1")?.label==="RPS";
  if (dual) {
    for (let i=0;i<2;i++) {
      const left = 5+i*99;
      p.box(left,2,95,h-4,"#747e88",1,"#3a424c");
      p.put("in"+(i+1),left+26,h/2);
      p.fan(left+72,h/2,15);
      p.box(left+46,3,7,4,"#617cb4");
    }
  } else if (rps) {
    p.put("in1",49,28,63,18);
    p.put("in2",393,24.5);
    if (beast) p.put("m1",96,28);
    if (!compact) {
      p.text(49,39.7,"REDUNDANT POWER",2.02);
      if (beast) p.text(96,39.7,"CONSOLE",2.1);
      p.box(410.6,20,4.6,8.2,"#707d8d");
    }
  } else if (p.socket("in1")?.type==="c14") p.put("in1",w-43,h/2);
  else p.put("in1",w-26,h/2);
  for (const x of [10.5,w/2,w-10.5]) p.screw(x,h-5.5);
  if (beast || dual) for(let j=0;j<(beast?5:4);j++) p.fan((beast?151:243)+46*j,h/2,17.8);
  else if (id.endsWith("max-16-poe") || id.endsWith("aggregation")) p.vent(20,7,Math.floor((w-85)/4),6,4,"#6b7178");
  else for (let j=0;j<2;j++) p.fan(282+46*j,h/2);
}

function tower(p: Drawing) {
  const {id,face,compact} = p;
  const five = id.endsWith("5g-max"), classic=id.endsWith("udr");
  if (compact) {
    p.w=154;p.h=30;
    p.chassis("#ebedf0",false,4);
    p.box(7,1,140,1.2,"#3e8eff");
    p.row(p.sockets,5,149,14,4,24);
    return;
  }
  if (face==="side") {
    // The catalog's extra edge for the 5G unit is the recessed base.
    p.h=110;
    p.dot(55,55,54,"#e8ebee","#4e90e9");
    p.box(17,44,76,41,"#aeb7c1",12,"#96a4ad");
    p.box(43,79,24,17,"#d1d8dd",2);
    p.put("d3",67,54);p.put("in1",42,54);
    p.text(67,63,"microSD");p.text(42,63,"54V DC");
    p.dot(55,71,1,"#49535d");
    return;
  }
  const h=p.h;
  p.box(0,0,110,h,"#e8ebee",31,"#b8c2c9");
  p.box(3,24,104,2.4,"#5899ec",1);
  p.box(4,26.4,102,.6,"#bdc7d1");
  if (face==="front") {
    p.box(49.6,h*.5-11,10.8,22,"#142949",5.4);
    p.box(52,h*.5,6,.8,"#c4ddf8");
    p.box(52,h*.5+3,4,.8,"#6097e2");

  } else {
    const top = five?138:classic?58:60;
    if (five) {
      p.put("d1",46,top-23);p.put("d2",64,top-23);
    } else p.put("d1",55,classic?top-16:143);
    const keys = classic?["p1","p2","p3","p4","p5"]:["p1","p2","p3","p4","s1"];
    keys.forEach((key,i)=>{
      const y=top+i*16.3+(key==="s1"?2:0);
      p.put(key,55,y,12.8,15.6,90);
      p.number(key,43.8,y);
      if (p.socket(key)?.title==="WAN") p.dot(43.8,y+3.3,1.15,"#519ff6");
    });
    if (!five) p.put("in1",55,157.5);
    p.box(64,top-7.5,1.2,64,"#bec8d1");
  }
}

function wall(p: Drawing) {
  p.w=342;
  p.h=p.compact||p.face==="side"?42:549;
  p.chassis("#ebedef",false,5);
  if(p.face==="side") {
    p.put("d1",24,21);p.put("in1",57,21);
    p.row(p.sockets.slice(2),243,320,19,6,31);
    return;
  }
  p.row(p.sockets,14,328,18,3.4,30);
  if(!p.compact) {
    p.box(5,42,332,504,"#fafbfd",4,"#cbd2d7");
    p.box(125,77,92,48,"#17293d",5);
    p.box(145,93,52,2,"#438ce7");
    p.vent(52,501,60,6,4,"#b5bdc9");
  }
}

function desktop(p: Drawing) {
  const {w,h,face,id,compact} = p;
  const industrial=id.endsWith("industrial"), lite16=id.endsWith("lite-16-poe");
  const edge=id.endsWith("er-x"), flex=id.endsWith("flex-mini");
  if (industrial) {
    p.ink="#e7ecf2";
    p.mark(<path d="M.6 43V29L28 .6H280L307 29V43Z" fill="#343638" stroke="#505255" />);
    p.box(34,5,238,34,"#414245",6,"#191c1f",1);
    if (!compact) for(let i=0;i<21;i++) p.box(58+i*9.5,1.1,7,3.8,"#1b1b1f");
    if (face==="front") {
      for (const x of [74,232]) {
        p.dot(x,22,10,"#101217","#25262a");
        p.dot(x,22,7,"#383b3f","#56595c");
      }
    } else {
      p.put("d1",61,17,13,2.4);p.put("d2",61,28,13,2.4);p.put("d3",81,28,13,2.4);
      if (!compact) for (const [k,x,y] of [["d1",61,13],["d2",61,24],["d3",81,24]] as const) p.number(k,x,y,p.ink,2.1);
      for(let i=0;i<6;i++) {
        const key=i<5?"p"+(i+1):"s1", x=104+19.7*i;
        p.put(key,x,i<5?21:23,i<5?13.5:15.5,11);
        poe(p,key,x,11.8);
      }
      p.put("in1",224,24,11,9);p.put("in2",240,22,7.8,7.8);
      if (!compact) {
        p.dot(253,22,1,"#121212");
        p.box(97,32,72,2.1,"#767b81");p.text(133,33,"2.5G",1.82);
        p.box(176,32,35,2.1,"#767b81");p.text(193.5,33,"10G",1.82);
        p.text(224,33,"ATX",2.3);p.text(240,29,"54V DC",2.3);
      }
    }
    return;
  }
  p.chassis(edge?"#252b30":"#edf0f2",edge,edge?1:3.3);
  if (!p.sockets.length) {
    p.box(w/2-12,7,24,10.8,"#132643",5);
    p.mark(<path d={`M${w/2-10} 14l5 -1 4 2 6 -4 5 1`} fill="none" stroke="#5498fa" strokeWidth=".6"/>);
    if(!compact) p.text(w/2,21.5,p.p.gear.name??p.p.gear.model,2.74,"#85929c");
    p.box(9,h-3,w-18,2.6,"#bcc5ca",1);
  } else if (lite16 && face==="front") {
    p.sockets.forEach((s,i)=>{
      const x=31+Math.floor(i/2)*16.4+(i>=8?13:0);
      p.put(s.key,x,i%2?28.7:15,14.5,12,i%2?180:0);
      poe(p,s.key,x,i%2?38.5:5.1);
    });
  } else if (face==="rear" && p.sockets.length===1) {
    p.put("in1",w/2,h/2);
    if(!compact) {
      p.dot(w/2+(lite16?27:16),h/2,1,"#545b63");
      p.text(w/2+(lite16?27:16),h/2+4,"RESET",1.88);
    }
  } else {
    const ordered = [...p.sockets];
    if (id.endsWith("ucg-max")) ordered.splice(1,5,...ordered.slice(1).reverse());
    const gap = id.endsWith("fiber")?8:edge||flex?2.45:4.7;
    p.row(ordered,5,w-5,h*.45,gap,Math.min(h-2.7,h*.45+9.2));
    if(!compact && id.endsWith("lite-8-poe")) {
      p.box(9.8,4.4,71,.55,"#a4aeb6");
      p.text(45,2.8,"PoE+",2.4);
    }
    if(!compact && id.includes("flex-2-5g")) p.text(176,4.5,"10G   /   COMBO",2.68);
    if (!compact && h>25 && !id.includes("-usw-")) {
      p.dot(7,h*.46,1,"#64707e");
      p.text(7,h*.46+4,"RESET",1.85);
    }
  }
}

export function uniFi(p: Drawing) {
  if (p.id.startsWith("ubiquiti-udr")) tower(p);
  else if (p.id.endsWith("-udw")) wall(p);
  else if(p.p.gear.mount==="rack19") {
    if(p.face==="front") unifiRack(p);
    else rear(p);
  } else desktop(p);
}
