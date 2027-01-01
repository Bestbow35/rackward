// Orthographic profiles of compact machines. Each row is the actual fitted
// row from Gear, including blanking plates or the user's chosen expansion.
import type { ReactNode } from "react";
import type { GearPreset, SocketBlock } from "../gear";
import type { Designer, FaceName, Hole, Plan } from "./plan";

// Nominal visible openings in drawing units. These are not drill templates.
const openings: Record<string, [number, number]> = {
  rj45: [14.2, 11.6], "console-rj45": [14.2, 11.6], "console-usb": [8, 3.5],
  "sfp+": [15, 10.2], sfp28: [15, 10.2], "usb-a": [13.5, 6], "usb-c": [9.4, 3.6], "usb-micro": [7.6, 3.3],
  hdmi: [14.8, 5.8], "mini-hdmi": [11, 4], "micro-hdmi": [7, 3.6], dp: [16.4, 5.8], "mini-dp": [8, 5.1],
  c8: [16.6, 9.5], dc: [9.5, 9.5], audio: [5.4, 5.4], ps2: [12, 12], card: [13, 2.4],
  db9: [26, 10.5], vga: [27.5, 10.5], "sff-8088": [17.6, 8.6], "sff-8644": [14.3, 8.6],
};

// Drawing extents for Gear entries lacking mm. The upright consoles show
// the I/O edge. Product references for the two stacked PiKVM enclosures:
// https://pikvm.org/products/v3-preasm/ and https://www.pikvm.org/products/v4-plus/
const caseSizes: Record<string, [number, number]> = {
  "pikvm-v3": [75, 42], "pikvm-v4-plus": [120, 44], "jetkvm-jetkvm": [43, 31],
  "tinypilot-voyager-2a": [81, 44], "nvidia-jetson-orin-nano": [103, 35],
  "beelink-ser8": [135, 44.7], "minisforum-um790-pro": [130, 53],
  "lenovo-m75q-gen2": [179, 34.5], "hp-prodesk-400-g4-mini": [177, 34], "dell-optiplex-3050-micro": [182, 36],
  "uctronics-pi-rack-1u": [482.6, 44],
};
const silver = "#c8ccce", ink = "#161b20", white = "#e7ebec";
const range = (n: number) => Array.from({ length: n }, (_, i) => i);

function blockSize(b: SocketBlock) {
  const cw = range(b.cols).map(() => 0), rh = range(b.rows).map(() => 0);
  for (const p of b.ports) {
    const [w, h] = openings[p.type] ?? [13, 7];
    cw[p.col] = Math.max(cw[p.col]!, w);
    rh[p.row] = Math.max(rh[p.row]!, h);
  }
  const pitch = (ns: number[], gap: number, n = ns.length) => ns.slice(0, n).reduce((a, v) => a + v + gap, 0);
  const x = (n: number) => pitch(cw, 1.9, n);
  const y = (n: number) => pitch(rh, 1.55, n);
  const w = Math.max(b.slot?.startsWith("pcie") ? 68 : b.slot ? 28 : 0, x(cw.length) - 1.9);
  return { w, h: Math.max(b.slot ? 11 : 0, y(rh.length) - 1.55),
    centers: b.ports.map(s => ({ socket: s,
      x: x(s.col) + cw[s.col]! / 2 + (w - x(cw.length) + 1.9) / 2,
      y: y(s.row) + rh[s.row]! / 2 })) };
}

// Small primitives share one coordinate system with the interactive sockets.
// Compact artwork never changes a socket's position.
class Profile implements Plan {
  readonly holes: Hole[] = [];
  readonly drawings: ReactNode[] = [];
  get art() { return <>{this.drawings}</>; }
  readonly lines: SocketBlock[][];
  readonly w: number;
  readonly h: number;
  readonly id: string;
  constructor(readonly p: GearPreset, readonly face: FaceName, readonly compact: boolean) {
    const { id, mm } = p.gear;
    this.id = id;
    this.lines = p.faces[face]?.lines ?? [];
    const [w, h] = caseSizes[id] ?? [mm?.[0] ?? 100, mm?.[2] ?? 30];
    const shortEdge = /^(raspberry-pi|orange-pi)/.test(id) && face === "front";
    const side = face === "side" && !/^(raspberry-pi|orange-pi)/.test(id);
    // Stand-up thin clients are shown lying flat, as they are on a shelf.
    this.w = shortEdge || side ? (mm?.[1] ?? 92) : Math.max(w, h);
    this.h = Math.min(w, h);
  }
  rect(x: number, y: number, w: number, h: number, fill: string, r = 0, stroke?: string) {
    this.drawings.push(<rect key={this.drawings.length} x={x} y={y} width={w} height={h} fill={fill} rx={r} stroke={stroke} strokeWidth=".35"/>);
  }
  dot(x: number, y: number, r: number, fill: string, stroke?: string) {
    this.drawings.push(<circle key={this.drawings.length} cx={x} cy={y} r={r} fill={fill} stroke={stroke} strokeWidth=".4"/>);
  }
  path(d: string, fill: string, stroke?: string, width = .35) {
    this.drawings.push(<path key={this.drawings.length} d={d} fill={fill} stroke={stroke} strokeWidth={width} strokeLinecap="round" strokeLinejoin="round"/>);
  }
  text(x: number, y: number, s: string, size = 2.6, fill = white, bold = false) {
    if (this.compact) return;
    this.drawings.push(<text key={this.drawings.length} x={x} y={y + size * .34} fill={fill} textAnchor="middle" fontFamily="Arial, sans-serif" fontSize={size} fontWeight={bold ? 700 : 500}>{s}</text>);
  }
  case(fill: string, radius = 1.6) {
    const { w, h } = this;
    this.rect(.23, .23, w - .46, h - .46, fill, radius, "#11181d");
    if (this.compact) return;
    this.rect(radius, .6, w - radius * 2, .38, "#ffffff40");
    this.rect(radius, h - 1.2, w - radius * 2, .58, "#00000038");
  }
  screw(x: number, y: number, r = 1.65) {
    if (this.compact) return;
    this.dot(x, y, r, "#272d32", "#747c81");
    this.path(`M${x-r*.6} ${y}h${r*1.2} M${x} ${y-r*.6}v${r*1.2}`, "none", "#0b1115", .55);
  }
  power(x: number, y: number, r = 5, fill = "#282e34") {
    this.dot(x, y, r, fill, "#080d13");
    if (!this.compact) this.path(`M${x-r*.23} ${y-r*.37}a${r*.44} ${r*.44} 0 1 0 ${r*.46} 0 M${x} ${y-r*.61}v${r*.65}`,"none",white,.52);
  }
  // One path for a perforated grille, including the staggered Dell mesh.
  vent(x: number, y: number, w: number, h: number, style: "mesh" | "slot" | "rib" | "slant" = "mesh", fill = "#0c1015") {
    if (this.compact) { this.rect(x, y, w, h, fill, 1); return; }
    const nx = Math.max(1, Math.floor(w / (style === "slot" ? 9 : 2.8)));
    const ny = style === "rib" ? 1 : Math.max(1, Math.floor(h / 2.6));
    const dx = w / nx, dy = h / ny;
    let d = "";
    for (let j = 0; j < ny; j++) for (let i = 0; i < nx; i++) {
      const offset = style === "mesh" && j % 2 ? .5 : 0;
      if (i + offset >= nx - .01 || i + offset + .95 > nx) continue;
      const left = (x + (i + offset + .5) * dx).toFixed(2), top = (y + (j + .5) * dy).toFixed(2);
      d += `M${left} ${top}`;
      if (style === "mesh") d += "m-1 0 .5 -.86h1l.5 .86 -.5 .86h-1z";
      if (style === "slant") d += "m-1.3 .8 .9 -1.6h1.7l-.9 1.6z";
      if (style === "slot") d += `m${-.42*dx} -.73h${.84*dx}v1.46h${-.84*dx}z`;
      if (style === "rib") d += `m-.87 ${.35-dy/2}h1.74v${dy-.7}h-1.74z`;
    }
    this.path(d, fill);
  }
  // Fit whole blocks. Optional PCIe plates retain their reserved width even
  // when empty, so adjacent built-in connectors don't slide when one is fitted.
  row(index: number, x: number, y: number, width: number, height: number, opts: {
    legends?: "above" | "below"; ink?: string; chassis?: boolean; bottom?: boolean;
  } = {}) {
    const blocks = this.lines[index];
    if (!blocks?.length) return;
    const sizes = blocks.map(blockSize);
    const total = sizes.reduce((n, b) => n + b.w, 0);
    const k = Math.min(1, (width - 1.4 * (sizes.length - 1)) / total, height / Math.max(...sizes.map(s => s.h)));
    const gap = sizes.length > 1 ? (width - k * total) / (sizes.length - 1) : 0;
    let left = sizes.length > 1 ? x : x + (width - k*total) / 2;
    sizes.forEach((b, i) => {
      const block = blocks[i]!;
      const top = y + (height - k * b.h) * (opts.bottom ? 1 : .5);
      if (block.slot || opts.chassis) {
        this.rect(left - .46, top - .42, b.w*k + .92, b.h*k + .84, block.slot ? "#44494e" : "#949da1", .68, "#13181b");
        if (block.slot && !block.ports.length) {
          this.rect(left + .8, top + .9, b.w*k - 1.6, b.h*k - 1.8, "#2a3036", .58, "#777e83");
          if (block.slot.startsWith("pcie")) this.vent(left + 3, top + 2, b.w*k - 6, b.h*k - 4, "slot");
          else this.screw(left + 2.8, top + b.h*k/2, 1.13);
        }
      }
      for (const a of b.centers) {
        const {socket} = a;
        const [sw, sh] = openings[socket.type] ?? [13, 7];
        const cx = left + a.x*k, cy = top + a.y*k;
        this.holes.push({socket, x: cx-sw*k/2, y: cy-sh*k/2, w: sw*k, h: sh*k, label: this.compact});
        if (opts.legends && socket.row === (opts.legends === "above" ? 0 : block.rows - 1)) {
          const label = socket.label === "USB" && socket.speed?.endsWith("G") ? "SS" : socket.label;
          this.text(cx, opts.legends === "above" ? y - 2.18 : y + height + 2.18,
            label, Math.min(2.42, sw*k*1.6/label.length), opts.ink ?? "#c4cbd0");
        }
      }
      left += b.w*k + gap;
    });
  }
}

function mac(c: Profile) {
  const { w, h, face, id } = c;
  const m4 = id.endsWith("m4");
  const base = m4 ? 5 : 2;
  c.rect(w*.13, h-base-2, w*.74, base+1.9, "#22262b", 2);
  if (m4) c.vent(w*.18, h-base, w*.64, base-.65, "rib");
  c.rect(.25, .25, w-.5, h-base-.5, silver, 1.8, "#7b838b");
  if (!c.compact) {
    c.rect(1.7, .54, w-3.4, .55, "#eeeeef");
    c.rect(1.7, h-base-1.6, w-3.4, 1.2, "#a9afb2");
  }
  if (face === "front") {
    if (m4) c.row(0, 38, 17, 51, 10);
    c.dot(w-11, (h-base)*.5, 1, white, "#93999b");
    return;
  }
  if (!m4) {
    c.rect(6, .3, w-12, h-base-.6, "#212429", 1.9);
    c.power(16, 15, 4.7);
    c.row(0, 29, 8, w-42, 14, {legends:"above"});
    c.vent(w*.25, h-10.4, w*.5, 6, "rib");
  } else {
    c.row(0, 8, 15, w-16, 16, {legends:"above", ink});
  }
}

function business(c: Profile) {
  const {w,h,id,face,p}=c;
  const lenovo = id.startsWith("lenovo-"), dell = id.startsWith("dell-");
  const thin = id.startsWith("hp-t") || id.includes("wyse");
  const light = id.includes("elitedesk") && !id.includes("-g2");
  c.case(light && face === "front" ? "#b9bfc4" : "#282e33", 1.9);
  if (face === "rear") {
    const split = c.lines.length > 1;
    const inset = split ? 5 : 8;
    c.rect(2.4,1.9,w-4.8,h-3.8, dell ? "#292e32" : "#34393c", .9, "#606467");
    if (split) {
      // The Tiny PCIe riser and the two option covers are above the I/O strip.
      const option = (c.lines[0] ?? []).reduce((n,b) => n + blockSize(b).w + 4,0);
      const left = w - option - 5;
      if (left > 12) c.vent(6, 3.8, left-9, 9.5, dell ? "mesh" : "slot");
      c.row(0, left, 3.3, option, 11);
      c.row(1, inset, h-15.5, w-2*inset, 12.35);
    } else {
      c.vent(7, 3.4, w-15, 5.2, thin ? "slot" : "rib");
      c.row(0, inset+2, 13, w-2*inset-4, h-16.5, {legends:"above"});
    }
    c.screw(3.1,h*.5); c.screw(w-3.1,h*.5);
    return;
  }
  if (lenovo) {
    const workstation = id.endsWith("p330-tiny");
    const newer = /m(70q|90q|75q)/.test(id);
    const edge = newer ? 85 : 79;
    c.rect(1.4,1.5,w-2.8,h-3,"#171b1f",1.3);
    c.vent(2.6,2.4,edge-3.8,h-5,"mesh","#06090e");
    c.rect(4.2,3.8,22,6.6,"#34393e",.6);
    c.text(15.2,7,"Lenovo",4.45,white,true);
    c.rect(edge-46,h-11.5,43,9,"#1b1f22",.4);
    c.text(edge-24.5,h-7,workstation ? "ThinkStation" : "ThinkCentre",5.2,white,true);
    if (!c.compact) c.dot(edge-34,h-9,.74,"#e32c37");
    c.path(`M${edge} 2h${w-edge-2}v${h-4}H${edge-4}Z`, "#25292d");
    c.path(`M${edge+1} 2l-4 ${h-4}`, "none", workstation ? "#db1d34" : "#444a4f", workstation ? 1.3 : .6);
    c.row(0, edge+6, 11, w-edge-36, h-22, {legends:"below"});
    c.power(w-13,h*.5,5.3);
    if (!c.compact) {
      c.rect(w-24, h*.5-2,.98,4,"#9ca1a4",.45);
      c.text(w-13, h-6, p.gear.model.replace(/^Think(Centre|Station) /, "").replace(" Tiny", ""), 2.6, "#b8bfc7");
    }
  } else if (dell) {
    const end = thin ? 117 : 94;
    c.rect(1.7,1.7,w-3.4,h-3.4,"#1c2023",.85);
    c.vent(3,3,w-6,h-6,"mesh","#070a0d");
    c.rect(1.6,1.6,end-1,h-8.3,"#2f3337",1);
    c.power(11,h*.42,4.7);
    if (!c.compact) c.rect(20,h*.42-2,1.25,4,"#a4a8aa",.6);
    c.row(0,26,8,end-33,13,{legends:"below"});
    const medallion = end + (thin ? 12 : 20);
    c.rect(medallion-9,h/2-9,18,18,"#aeb4b6",.55);
    c.dot(medallion,h/2,7.2,"#aeb4b6","#252b2e");
    c.text(medallion,h/2,"DELL",3.8,ink,true);
    c.rect(w-40,h/2-4,36,8,"#202427",.55);
    c.text(w-22,h/2,p.gear.model.replace(" Micro",""),3.65);
  } else {
    const end = thin ? 98 : 74;
    c.rect(1.8, 1.7, end-1.8,h-3.4, "#282c2f",.7);
    c.vent(3,3,end-4,h-6,thin ? "rib" : "slant");
    c.dot(14,h/2,8.2,"#25292b","#979b9d");
    c.text(14,h/2-.4,"hp",8.6,silver,true);
    const model = p.gear.model.split(" ")[0]!;
    c.rect(end-34, h-9.4, 32, 6.7, "#272a2e");
    c.text(end-18,h-6,model,3.85,silver);
    const color = light ? "#4c5157" : "#d1d6dd";
    c.row(0,end+6,10,w-end-33,h-20,{legends:"below",ink:color});
    c.power(w-11,h/2,4.6,light ? "#848b93" : "#252a30");
    if (!c.compact) c.dot(w-21,h/2,.83,color);
  }
}

function mini(c: Profile) {
  const {w,h,face,id} = c;
  const ms = id.startsWith("minisforum-ms"), um = id.startsWith("minisforum-um");
  const ser8 = id.endsWith("ser8"), ser5 = id.endsWith("ser5"), eq14 = id.endsWith("eq14");
  const light = ser8 || eq14 || id.endsWith("um790-pro");
  const shell = ms ? "#25282b" : ser8 ? "#b8b9b8" : eq14 ? "#d5d3d0" : um ? light ? "#a4a9ad" : "#4e5256" : "#29313a";
  const label = light ? "#333a43" : "#cbd2d8";
  c.case(shell, ms ? 2 : 3.2);
  if (face === "rear") {
    if (ms) {
      c.rect(2.5,2.3,w-5,h-4.6,"#191e22",1,"#484e53");
      c.vent(6,4.5,86,14);
      c.row(0, 96, 5, w-104, 13);
      c.row(1, 7, h-20.2, w-14, 14, {legends:"above"});
      c.screw(3,h/2); c.screw(w-3,h/2);
    } else {
      if (!ser8) {
        c.rect(2,1.8,w-4,h-3.6,"#242b32",1.4);
        c.vent(6.5,3.5,w-13,Math.max(7,h-30),um ? "rib" : "slot");
      }
      c.row(0,6,h-22,w-12,16,{legends:"above",ink:ser8 ? label : white});
    }
    return;
  }
  if (ms) {
    c.vent(2.9, 3, w-5.8, h-6, "mesh", "#101317");
    c.rect(w*.42,1.6,w*.58-1.8,h-3.2,"#202529",1);
    c.rect(7, h/2-5, 51, 10,"#21262b");
    c.text(32.4,h/2,"MINISFORUM",5.4,white,true);
    c.row(0,w*.46,15,73,16,{legends:"below"});
    c.power(w-15,h/2,6.4);
  } else {
    if (ser5) c.rect(3,2,w-6,h-4,"#20242a",2);
    if (!c.compact && !ser8) {
      c.dot(7,h*.52,1.2,"#10181e");
      c.text(7,h*.52+5.4,um?"RST":"CLR",1.85,label);
    }
    const mid = h * (ser8 ? .69 : .52);
    c.row(0,ser8?12:17,mid-6,w-(ser8?46:50),12,{legends:ser8?undefined:"below",ink:label});
    const powerFill = ser5 || id.endsWith("eq12") ? "#ab3837" : light ? "#7f8487" : "#19212b";
    c.power(w-15,mid,ser8?5:6.25,powerFill);
    if (!c.compact) c.dot(w-25,mid,.82,light ? "#66676c" : "#b0b9bd");
    if (um) c.text(w*.5,6.2,"MINISFORUM",3.4,label,true);
  }
}

function green(c: Profile) {
  const {w,h}=c;
  c.case("#2d3136",2.3);
  c.vent(3,1.6,w-6,6.8,"rib","#0c1217");
  c.rect(1,8.8,w-2,h-10,"#8eabaa",1.7,"#a7c7c7");
  c.rect(2.4,10.6,w-4.8,15.7,"#427e65",1.4);
  if (c.face === "rear") {
    c.row(0,5,11.4,w-10,14.4,{legends:"below", ink});
  } else {
    c.rect(3,11.3,w-6,13.8,"#86afa1",.9);
    if (!c.compact) {
      c.rect(6,14,w-12,2.2,"#58736d",.3);
      c.rect(6,18.3,w-12,2.2,"#58736d",.3);
      c.rect(18,12.2,39,11.8,"#619987",1);
      c.text(37.5,18.1,"Home Assistant",4.1,white,true);
    }
  }
}

// For an uncased board the thin strip below the metal cans is the PCB.
// The side view spans its long edge on Raspberry Pi and Orange Pi.
function board(c: Profile) {
  const {w,h,id,face}=c;
  const pi = id.startsWith("raspberry-"), orange = id.startsWith("orange-");
  const odroid = id.startsWith("hardkernel-"), jetson = id.startsWith("nvidia-");
  const zero = id.endsWith("zero-2-w");
  const pcb = pi ? "#23714f" : orange ? "#326598" : jetson ? "#2d5a39" : "#333d45";
  const edge = zero ? 1.24 : 1.85;
  c.rect(.1,h-edge,w-.2,edge,pcb,.38);
  if (!c.compact) {
    c.rect(.3,h-edge,w-.6,.35,"#8aae8b");
    for (let i=3;i<w-3;i+=4.2) c.rect(i,h-.9,1.3,.57,"#beaa79",.12);
  }
  if (zero) {
    if (face === "side") {
      c.row(0,6,.55,w-14,h-edge-1.07,{chassis:true,bottom:true});
    } else {
      // The short edge only shows the side of the connector and packages.
      c.rect(.8,.44,5.5,3.35,"#afb4b1",.18,"#545b5b");
      c.rect(8.5,2.15,12,1.58,"#202628",.2);
      c.rect(22.5,2.55,4,1.15,"#4e585a",.18);
      if (!c.compact) {
        c.rect(1.5,.74,4.2,.43,"#dddeda",.1);
        for (let i=0;i<8;i++) c.rect(9+i*1.48,3.34,.6,.4,"#a69971");
      }
    }
    return;
  }
  if (pi || orange) {
    if (face === "side") {
      const rail = pi ? 51 : 45;
      c.rect(6,h-7.9,rail,6.1,"#242b2c",.24);
      if (!c.compact) {
        for (const n of range(pi?20:17)) c.rect(6.6+n*2.54,h-13,.68,5.25,"#bca66c",.15);
        c.rect(1.7,h-4.1,w-3.4,2.3,pcb,.25);
      }
      c.rect(w-16,2.2,15, h-4.3,"#a4a8a6",.6,"#50545a");
      if (!c.compact) {
        c.rect(w-14.8,3.8,11,.72,"#d1d1cb");
        c.screw(w-5,6.4,1.05);
      }
      c.row(0, pi?5:3, h-9.2, pi?(id.endsWith("-5")?39.5:54):w-24, 6.8,{bottom:true,chassis:true});
    } else {
      if (!c.compact) {
        c.rect(1.3,h-5,w-2.6,3,pcb,.24);
        for (let i=2;i<w-3;i+=2.54) c.rect(i,h-7.4,1.37,2.5,"#303a3d",.1);
      }
      c.row(0,2,.8,w-4,h-edge-1.42,{bottom:true,chassis:true});
    }
  } else {
    const turing = id.startsWith("turing-");
    if (odroid || jetson) {
      const width = odroid ? w*.73 : w*.68;
      const x = (w-width)/2;
      c.rect(x,4.7,width,h-7,ink,.5);
      c.vent(x+.5,1.25,width-1,h-8,"rib","#42484d");
      c.rect(x,odroid?13:9,width,1.3,"#72787a");
      if (!c.compact && jetson) c.rect(x+3,4,width-6,.9,"#81b64f");
    }
    if (turing) {
      if (face === "front") {
        c.rect(3,h-10,w-6,8,"#294238",.6);
        for (let i = 0; i < 16; i++) c.rect(5+i*10,h-6,6,3,"#73887b",.45);
      }
      for (let i=0;i<4;i++) {
        const x=6 + i*40;
        const fitted = c.p.parts?.["node"+(i+1)];
        if (fitted) {
          c.rect(x+1.5,2.7,30,h-14,"#225744",.68);
          c.rect(x+7.5,5,18,11,"#242b32",.5);
        }
        c.rect(x,h-16,33,14,"#192428",1,"#454d53");
        c.rect(x+2,h-21,29,6,"#384047",.8);
        if (!c.compact && !fitted) c.vent(x+3,h-20,27,4,"rib","#927739");
      }
    }
    if (c.lines.length) c.row(0, turing?18:4, 7, w-(turing?44:8), h-edge-7.75,{bottom:true,chassis:true});
  }
}

function edgeBox(c: Profile) {
  const {id,face,w,h}=c;
  const ice = id.startsWith("icewhale"), blade = id.endsWith("zimablade");
  c.case(ice ? blade ? "#60676b" : "#3e454d" : "#22272b",1.3);
  const lip = blade ? 3 : ice ? 8 : 4;
  if (blade) {
    c.rect(.4,.42,w-.8,4.5,"#a6afb1",.64);
    c.rect(1,1.6,w-2,1.8,"#708889",.3);
    c.rect(2.5,4.3,w-5,.74,"#ba623e");
  } else {
    c.vent(1.5,.33,w-3,lip,"rib","#0c1015");
    c.rect(.75,lip+1,w-1.5,.74,ice?"#a8583e":"#5d6162");
  }
  if (ice && !blade) {
    c.rect(5,lip+2,w-10,h-lip-4,"#252b2e",2);
    c.row(0,26,lip+2.7,w-52,h-lip-5,{bottom:true});
    if (!c.compact) {
      c.rect(10,lip+6,10,1.4,"#cc5b36");
      c.rect(w-20,lip+6,10,1.4,"#cc5b36");
    }
  } else {
    const margin = blade ? 12 : 5.5;
    c.row(0,margin,lip+5,w-2*margin,h-lip-7.7,{legends:blade?undefined:"above"});
    if (!ice && face === "rear" && !id.endsWith("r4s")) c.text(w/2,h-4,c.p.gear.model,2.5);
  }
  c.screw(2.85,(h+lip)/2,1.35); c.screw(w-2.85,(h+lip)/2,1.35);
}

function piShelf(c: Profile) {
  const {w,h}=c;
  c.case("#2d3237");
  for (const x of [7,w-7]) for (const y of [6.8,h-6.8]) {
    c.rect(x-4.8,y-2.8,9.6,5.6,"#0c1118",2.3,"#5b6065");
  }
  // Empty carrier. A mounted Pi contributes its own ports.
  c.rect(17,1.4,w-34,h-2.8,"#202529",1);
  c.text(w/2,6,"UCTRONICS",4.1,white,true);
  // A four-tray carrier as in UCTRONICS' standard 19-inch family.
  // https://www.uctronics.com/download/Amazon/UCTRONICS-Rack-Mount-Series.pdf
  const pitch = (w-44)/4;
  for (const i of range(4)) {
    const x = 22 + i*pitch;
    c.rect(x,10,pitch-2.6,29,"#373e44",1.3,"#5a666e");
    c.vent(x+13,13,pitch-29,23,"slot");
    c.screw(x+6,24.5,2.7);
    c.screw(x+pitch-9,24.5,2.7);
    c.text(x+pitch/2-1,6.6,String(i+1),3.7);
  }
}

function kvm(c: Profile) {
  const {id,w,h,face}=c;
  const front=face==="front";
  if (id.startsWith("pikvm")) {
    const v4=id.endsWith("v4-plus");
    c.case("#252a30",2);
    for(const x of [3.6,w-3.6]) for(const y of [3.5,h-3.5]) c.screw(x,y,1.3);
    if (face==="side") {
      c.vent(7,6,w-14,16,"slot");
      c.row(0,w*.5,27,19,8,{legends:"below"});
    } else {
      if (!c.compact) c.rect(6.8,h/2,w-13.6,.38,"#53595d");
      const inset=v4?11:8;
      c.row(0,inset,6,w-2*inset,13.4,{legends:"above"});
      if (!front && !v4) {
        c.text(w*.29,30,"PiKVM",4.6,"#d6dbdd",true);
        c.row(1,w*.6,h-15,17,9,{legends:"below"});
      } else {
        c.row(1,inset,h-19.2,w-2*inset,14.4,{legends:"below"});
        if (!c.compact) {
          const x = front ? w*.46 : w*.62;
          c.dot(x,h*.5,.92,"#747b7b");
          c.dot(x+3,h*.5,.92,"#747b7b");
        }
      }
    }
  } else if (id.startsWith("jetkvm")) {
    c.case("#464b4f",3);
    if (front) {
      c.rect(1.2,1.12,w-2.4,h-2.4,"#0a1119",2.5,"#5b686f");
      c.rect(5,3,w-10,h-6,"#101a23",1.5);
      c.text(w/2,h/2,"JetKVM",4.2,white,true);
    } else {
      c.rect(1.3,1.8,w-2.6,h-3.6,"#1e2428",1.5);
      c.row(0,3,8,w-6,13,{legends:"below"});
    }
  } else if (id.startsWith("sipeed")) {
    c.case("#22292d",2.7);
    if (front) {
      c.text(20,4.8,"NanoKVM",3.9,white,true);
      c.row(0,8,7.8,17,22,{chassis:true});
      if (!c.compact) for(const {socket,x,y,w:sw,h:sh} of c.holes)
        c.text(x+sw/2+13,y+sh/2,socket.label,2.5);
    } else {
      c.row(0,4,10,w-8,14,{legends:"below"});
      c.screw(4,4);c.screw(w-4,h-4);
    }
  } else if (id === "gl-inet-gl-rm1") {
    c.case("#d4d8da",1.8);
    c.rect(1.1,1.3,w-2.2,h-2.6,"#24292f",1.1);
    c.row(0,6,2.35,w-12,h-4.7);
  } else {
    c.case("#191f23",2.5);
    c.rect(1.2,1.2,w-2.4,h-2.4,"#2c3439",1.8,"#0e1316");
    if (front) {
      c.row(0,7,5,21,10,{legends:"below"});
      c.row(1,7,22,31,9,{legends:"below"});
      c.row(2,49,21,23,10,{legends:"below"});
      c.text(55,10,"TinyPilot",5.2,white,true);
    } else {
      c.vent(5,4,w-10,10,"slot");
      c.row(0,9,19,w-18,16,{legends:"below"});
    }
    c.screw(4,h/2);c.screw(w-4,h/2);
  }
}

export const compute: Designer = (preset,face,compact) => {
  const {gear:g}=preset;
  if (g.own || /^(my|nb)\//.test(g.id) || (!preset.faces[face] && face !== "front")) return;
  const c = new Profile(preset,face,compact);
  switch (g.category) {
    case "computers":
      if (c.id.startsWith("apple-")) mac(c);
      else if (/^(dell-|hp-|lenovo-)/.test(c.id)) business(c);
      else if (c.id === "home-assistant-green") green(c);
      else mini(c);
      break;
    case "boards":
      if (g.kind === "shelf") piShelf(c);
      else if (/^(icewhale|friendlyelec)-/.test(c.id)) edgeBox(c);
      else board(c);
      break;
    case "console":
      kvm(c);
      break;
    default: return;
  }
  return c;
};
