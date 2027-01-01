import { Fragment, type ReactNode } from "react";
import { baysOf, type GearPreset, type Socket } from "../gear";
import { onFace, type Designer, type FaceName, type Hole, type Plan } from "./plan";

// The catalogue supplies parts, keys, bay options, dimensions and the source
// for each model. Bay outlines and PSU details are static physical landmarks.
const ink = "#161d24", steel = "#9aa9b3", frost = "#dbe4e9", blue = "#318bd1";

class Case {
  readonly art: ReactNode[] = [];
  readonly holes: Hole[] = [];
  readonly ports: Socket[];
  readonly w: number;
  readonly h: number;
  readonly id: string;
  readonly model: string;
  readonly rack: boolean;
  readonly bays;
  constructor(readonly p: GearPreset, readonly face: FaceName, readonly compact: boolean) {
    const g = p.gear;
    this.id = g.id;
    this.model = g.model;
    this.rack = g.mount === "rack19";
    this.w = (face === "side" ? g.mm?.[1] : g.mm?.[0]) ?? 444;
    this.h = g.mm?.[2] ?? g.u * 44.45 - 1;
    this.ports = onFace(p, face);
    this.bays = baysOf(g, p.parts)?.sets.find(s => s.side === face);
  }
  finish(): Plan {
    return { w: this.w, h: this.h, holes: this.holes, art: this.art.map((elem, i) => <Fragment key={i}>{elem}</Fragment>) };
  }
  box(x: number, y: number, w: number, h: number, fill: string, r = 0, stroke = "none") {
    this.art.push(<rect x={x} y={y} width={w} height={h} fill={fill} rx={r} stroke={stroke} strokeWidth=".55" />);
  }
  dot(x: number, y: number, r: number, fill: string, stroke = "none") {
    this.art.push(<circle cx={x} cy={y} r={r} fill={fill} stroke={stroke} strokeWidth=".7" />);
  }
  print(x: number, y: number, name: string, size = 4, fill = frost, strong = false) {
    if (!this.compact || strong) this.art.push(
      <text x={x} y={y} fill={fill} fontFamily="Arial,sans-serif" fontSize={size} fontWeight={strong ? 700 : 500} textAnchor="middle">{name}</text>,
    );
  }
  mesh(x: number, y: number, w: number, h: number, pitch = 4, color = "#141b20") {
    if (this.compact) return;
    let d = "";
    for (let i = 0; i < Math.floor(h / pitch); i++) d += `M${x + i % 2 * pitch / 2} ${y + (i + .5) * pitch}h${w - pitch / 2}`;
    this.art.push(<path d={d} stroke={color} strokeWidth={pitch * .57} strokeDasharray={`${pitch * .74} ${pitch * .46}`} />);
  }
  screw(x: number, y: number) {
    if (!this.compact) this.art.push(<g transform={`translate(${x} ${y})`}>
      <circle r="1.85" fill="#62707b" stroke="#b8c2c9" strokeWidth=".45" />
      <path d="M-1 0h2M0-1v2" stroke="#222934" strokeWidth=".55" />
    </g>);
  }
  power(x: number, y: number, r = 5) {
    this.dot(x, y, r, "#2c3742", "#71818a");
    if (!this.compact) this.art.push(<path d="M0 -3v3 M-1.6 -1.7a2.5 2.5 0 1 0 3.2 0" fill="none"
      transform={`translate(${x} ${y}) scale(${r / 4.5})`} stroke="#b5cdd1" strokeWidth=".65" />);
  }
  fan(x: number, y: number, r: number, silver = false) {
    this.dot(x, y, r, "#10151b");
    if (this.compact) return;
    this.art.push(<g transform={`translate(${x} ${y}) scale(${r / 44})`}>
      {Array.from({ length: 7 }, (_, i) =>
        <path key={i} d="M-4-9Q-41-17-24-31Q-15-40-3-40Q-11-18 6-7Z" transform={`rotate(${i * 360 / 7})`} fill="#2a3238" />)}
      {(silver ? [33] : [15, 21, 28, 35, 42]).map(a =>
        <circle key={a} r={a} fill="none" stroke={silver ? "#b9bfc4" : "#50595f"} strokeWidth={silver ? 4 : 1.8} />)}
      {Array.from({ length: silver ? 3 : 4 }, (_, i) =>
        <path key={i} d="M0 0v-45" transform={`rotate(${silver ? i * 120 : i * 90 + 45})`} stroke={silver ? "#b9bfc4" : "#444e56"} strokeWidth="4" />)}
      <circle r={silver ? 24 : 12} fill={silver ? "#b9bfc4" : "#1c2228"} />
    </g>);
  }
  // An absent option leaves its reserved space blank. Never synthesize a socket.
  put(key: string, x: number, y: number, w: number, h: number, turn?: Hole["turn"]) {
    const socket = this.ports.find(s => s.key === key);
    if (!socket) return;
    if (socket.role === "mgmt") this.box(x - 1.2, y - 1.2, w + 2.4, h + 2.4, "#8853d5", 1.2);
    this.holes.push({ socket, x, y, w, h, turn, label: this.compact && socket.role !== "mgmt" });
  }
  group(slot: string) { return this.ports.filter(s => s.key.startsWith(slot + ".")).sort((a, b) => a.col - b.col); }
  row(ports: Socket[], x: number, cy: number, width: number, height: number, marked = false) {
    const widths = ports.map(s => s.type === "vga" || s.type === "db9" ? 28 : s.type === "ps2" ? 11 : s.type === "rj45" ? 15 : 16);
    const k = Math.min(1, width / (widths.reduce((sum, n) => sum + n + 2, 0) || 1));
    for (const [i, s] of ports.entries()) {
      const w = widths[i]! * k, h = Math.min(height, (/^usb/.test(s.type) ? 7 : s.type === "rj45" ? 13 : 11) * k);
      this.put(s.key, x, cy - h / 2, w, h);
      if (marked || s.role === "mgmt") {
        const color = s.role === "mgmt" ? "#593d96" : "#1b2935";
        this.print(x + w / 2, cy - h / 2 - 2, s.type === "ps2" ? "PS/2" : s.label, 3.8, color);
      }
      x += w + 2 * k;
    }
  }
}

function supply(c: Case, slot: string, x: number, y: number, w: number, h: number) {
  const part = c.group(slot)[0];
  c.box(x, y, w, h, part ? "#8f9da5" : "#515c66", 1, "#48535e");
  c.mesh(x + 2, y + 2, w - 4, h - 4, 3.3, "#35434d");
  if (!part) return;
  const cx = x + w * .56, cy = y + h / 2;
  c.box(cx - 16, cy - 13, 32, 26, "#4a565f", 1, "#ccd5db");
  c.put(part.key, cx - 13, cy - 10, 26, 20);
  c.box(x + w - 10, cy - 11, 6, 22, c.id.startsWith("hpe") ? "#a04a31" : "#4a636e", 1);
  if (!c.compact) {
    c.box(x + 2, y + 2, 13, 7, "#dce3e6", .7);
    c.print(x + 8.5, y + 7, slot.slice(-1).toUpperCase(), 5, ink);
    c.art.push(<path d={`M${cx - 16} ${cy + 9}h-9q-5 0-5-5v-8q0-5 5-5h9`} fill="none" stroke="#e0e6ea" strokeWidth="2.1" />);
  }
}

function carrier(c: Case, x: number, y: number, w: number, h: number, n: number, vertical: boolean) {
  const hp = c.id.startsWith("hpe"), netapp = c.id.startsWith("netapp"), emc = c.id.startsWith("emc");
  const accent = hp ? "#aa6045" : netapp ? "#a4bf47" : emc ? "#699bcb" : "#914c37";
  const tint = hp ? "#49545d" : netapp ? "#a1abb1" : "#38444e";
  const transform = vertical ? `translate(${x} ${y + h}) rotate(-90) scale(${h / 90} ${w / 20})` : `translate(${x} ${y}) scale(${w / 90} ${h / 20})`;
  c.art.push(<g transform={transform}>
    <rect x=".6" y=".65" width="88.8" height="18.7" rx="1.5" fill="#11171d" stroke="#65707a" strokeWidth=".6" />
    <rect x="2" y="2" width="84" height="16" rx="1.2" fill={tint} />
    <rect x="82" y="4" width="3" height="12" rx=".8" fill={accent} />
    {!c.compact && <>
      <path d="M4 3.5h46l5 6.5-5 6.5H4Z" fill="#283039" stroke="#707d88" strokeWidth=".65" />
      <path d="M7 6.2h40M7 10h42M7 13.8h40" stroke="#0f171c" strokeWidth="2.3" strokeDasharray="3.1 1.3" />
      {hp ? <><circle cx="62" cy="10" r="6" fill="#242b33" stroke="#8c979d" /><circle cx="62" cy="10" r="2.5" fill="#68747f" /></>
        : <><rect x="57" y="4" width="11" height="12" rx="1" fill="#283037" /><path d="M60 7h5m-5 3h5m-5 3h5" stroke="#687985" /></>}
      <rect x="70" y="3" width="10" height="14" rx=".8" fill="#101a22" />
      <text x="75" y="11.4" textAnchor="middle" fill="#c7d2d9" fontSize="6" fontFamily="Arial,sans-serif">{n}</text>
      <path d="M72 14h2m2 0h2" stroke="#74858a" strokeWidth="1.2" />
    </>}
  </g>);
}

function cage(c: Case, x: number, y: number, w: number, h: number) {
  const d = c.bays;
  if (!d) return;
  const rows = d.rows ?? 1, cols = Math.ceil(d.count / rows);
  const a = w / cols, b = h / rows;
  for (let i = 0; i < d.count; i++) {
    carrier(c, x + Math.floor(i / rows) * a, y + (i % rows) * b, a, b,
      c.id.startsWith("dell") ? i : i + 1, a < b);
  }
}

function serverFront(c: Case) {
  const { w, h, id, bays } = c;
  const hp = id.startsWith("hpe"), xd = id.endsWith("xd"), small = h < 50;
  const dense = xd || (bays?.count ?? 0) >= 12 || bays?.count === 10;
  const rail = dense ? 23 : 21;
  c.box(.5, .5, w - 1, h - 1, "#98a4ac", 2, ink);
  c.box(rail, 2, w - rail * 2, h - 4, ink, 1);
  for (const x of [2, w - rail + 1]) {
    c.box(x, 2, rail - 3, h - 4, hp ? "#495764" : "#25303b", 2);
    c.box(x + 3, 4, rail - 9, 2, steel, 1);
    c.box(x + 3, h - 6, rail - 9, 2, steel, 1);
  }
  c.power(rail / 2, 13, 4.7);
  if (!small) c.print(rail / 2, h - 9, hp ? "HP" : "DELL", hp ? 5.8 : 4.5, frost, true);
  const slim = bays?.size === "2.5" && !bays.rows && bays.count < 24;
  const half = small && bays?.count === 8;
  const bayW = slim ? bays.count * 16.8 : w - 2 * rail - 4 - (half ? 81 : 0);
  const strip = !dense && !slim ? small ? 6 : 21 : 0;
  const x = rail + 2, y = 3 + strip;
  cage(c, x, y, bayW, h - y - 3);
  const infoX = slim ? x + bayW + 2 : x;
  const infoW = w - rail - infoX - 2;
  if (slim || strip > 9) {
    const bh = slim ? h - 6 : strip - 1;
    c.box(infoX, 3, infoW, bh, "#35404c", 1);
    if (slim) c.mesh(infoX + 3, 27, infoW - 6, bh - 26);
    c.box(infoX + 4, 6, Math.min(96, infoW - 9), 11, "#192635", 1, "#556977");
    c.print(infoX + Math.min(52, infoW / 2), 13.5, c.model, 6.1, "#cfdae5");
    if (infoW > 180) c.mesh(infoX + 112, 6, infoW - 188, 11, 3.2);
  } else if (strip) c.mesh(x + 4, 3, bayW - 8, 5, 3);
  if (half) {
    const sx = x + bayW + 2;
    c.box(sx, 4, 77, h - 8, "#394957", 1);
    c.box(sx + 2, 6, 73, 9, "#142230", 1);
    c.print(sx + 38, 12.5, c.model, 5.6, "#cedbe5");
    c.mesh(sx + 2, 16, 73, 5, 2.4);
    c.row(c.ports, sx + 6, 30, 65, 11);
    return;
  }
  const margin = w - rail + 3;
  const right = c.ports.filter(p => p.type !== "vga");
  if (small || dense || slim || id === "dell-r740") {
    if (small) c.put("v1", 5, 18, 11, 14, 90);
    else c.put("v1", margin + 1, h - 36, 11, 24, 90);
    right.forEach((s, i) => c.put(s.key, margin, 9 + i * 9, s.type === "usb-micro" ? 9 : 13, 6));
  } else c.row(c.ports, w - rail - 73, 12.5, 71, 12);
  if (!small) for (let i = 0; i < 4; i++) c.dot(rail / 2, 26 + i * 7, 1.3, "#7f98a2");
}

function riser(c: Case, slot: string, x: number, y: number, w: number, h: number) {
  c.box(x, y, w, h, "#9ba9b2", 1, "#4f5c66");
  c.screw(x + 4, y + h / 2);
  const card = c.group(slot);
  if (card.length) c.row(card, x + 10, y + h / 2, w - 22, h - 2);
  else c.mesh(x + 9, y + 2, w - 21, h - 3, Math.min(3.2, (h - 3) / 2), "#3b4a57");
  c.print(x + w - 6, y + h / 2 + 1.6, slot.slice(-1), 4.3, ink);
}

function serverRear(c: Case) {
  const { w, h, id } = c;
  const hp = id.startsWith("hpe"), small = h < 50;
  const split = hp && !id.includes("g7");
  c.box(.5, .5, w - 1, h - 1, "#bac4cc", 1.3, "#44545f");
  for (const x of [3, w - 9]) {
    c.box(x, 3, 6, h - 6, "#8897a4", 1);
    c.screw(x + 3, 7);
    c.screw(x + 3, h - 7);
  }
  const pw = small ? 70 : split ? 78 : 72;
  const supplyX = w - 12 - (split ? pw : pw * 2 + 2);
  const slots = c.p.faces.rear?.lines.flat().map(b => b.slot).filter((s): s is string => !!s?.startsWith("pcie")) ?? [];
  const slotW = (small || split ? supplyX : w - 12) - 13 - (c.bays ? 84 : 0);
  const across = small ? slots.length : Math.ceil(slots.length / 2);
  const rh = small ? 11 : 17;
  slots.forEach((s, i) => {
    const col = i % across, row = Math.floor(i / across);
    riser(c, s, 13 + col * slotW / across, 3 + row * (rh + 2), slotW / across - 2, rh);
  });
  if (c.bays) cage(c, 13 + slotW, 3, 82, 36);
  const cy = small ? h - 11 : h - 19;
  const ports = c.ports.filter(p => !/^(?:pcie|psu)/.test(p.key));

  if (!small) c.mesh(15, 42, supplyX - 20, 13, 3.8, "#445564");
  if (split) {
    supply(c, id.includes("gen9") ? "psu2" : "psu1", supplyX, 2, pw, h / 2 - 3);
    supply(c, id.includes("gen9") ? "psu1" : "psu2", supplyX, h / 2 + 1, pw, h / 2 - 3);
  } else {
    supply(c, hp ? "psu2" : "psu1", supplyX, h - 40, pw, 38);
    supply(c, hp ? "psu1" : "psu2", supplyX + pw + 2, h - 40, pw, 38);
  }
  // Keep the banks in physical order. On the G7 two ports sit on either
  // side of the control block. On Gen9 a second LOM can be fitted on the left.
  const bank = (nic: Socket[], x: number) => {
    if (!nic.length) return;
    const bw = nic.length * 17 + 6;
    c.box(x, cy - 12, bw, 22, "#8d9fab", 1, "#536575");
    c.row(nic, x + 3, cy, bw - 6, 13, true);
  };
  if (id.endsWith("g7")) {
    bank(ports.filter(s => s.key === "p3" || s.key === "p4").reverse(), 17);
    c.row(ports.filter(s => ["bmc", "c1", "u3", "u4"].includes(s.key)), 66, cy, 81, 13, true);
    bank(ports.filter(s => s.key === "p1" || s.key === "p2").reverse(), 152);
    c.row(ports.filter(s => ["v2", "u5", "u6"].includes(s.key)), 201, cy, supplyX - 207, 13, true);
  } else {
    const flom = c.group("flom");
    const nic = ports.filter(s => s.role !== "mgmt" && !s.key.startsWith("flom.") && /^(?:rj45|sfp)/.test(s.type));
    const controls = ports.filter(s => !nic.includes(s) && !flom.includes(s));
    const nicX = supplyX - (nic.length ? nic.length * 17 + 15 : 0) - (id.endsWith("gen9") ? 37 : 0);
    const controlX = flom.length ? 18 + flom.length * 17 + 22 : 19;
    bank(flom, 18);
    bank(nic, nicX);
    const usb = controls.filter(s => s.type === "usb-a");
    const usbPair = (x: number) => {
      usb.forEach(s => c.put(s.key, x, cy - 7.5 + s.row * 8.5, 14, 6.5));
      c.print(x + 7, cy - 9, "USB", 3.5, ink);
    };
    if (id.endsWith("gen9")) {
      usbPair(controlX);
      c.put("bmc", controlX + 26, cy - 6, 15, 13);
      c.print(controlX + 33, cy - 9, "iLO", 4, "#463572");
      // The board VGA sits after the four embedded jacks.
      c.put("v1", supplyX - 38, cy - 5, 28, 11);
    } else if (!hp) {
      c.row(controls.filter(s => s.type !== "usb-a"), controlX, cy, 79, 13, true);
      usbPair(controlX + 85);
    } else c.row(controls, controlX, cy, nicX - controlX - 7, 13, true);
  }
  if (!small) c.print(supplyX / 2, h - 3, c.model, 4.2, ink);
}

function arrayRear(c: Case) {
  const { w, h, id } = c;
  const netapp = id.startsWith("netapp"), dell = id.startsWith("dell");
  const sw = netapp ? 112 : 94;
  c.box(.5, .5, w - 1, h - 1, "#475363", 1.4, ink);
  const sx = sw + 7, cw = w - 2 * sx;
  for (const i of [0, 1]) {
    const y = 3 + i * h / 2;
    const ch = h / 2 - 6;
    if (netapp) {
      supply(c, "psu" + (i * 2 + 1), 3, y, sw, ch);
      supply(c, "psu" + (i * 2 + 2), w - sw - 3, y, sw, ch);
    } else {
      supply(c, dell ? "psu" + (i + 1) : i ? "psu-b" : "psu-a", i ? w - sw - 3 : 3, 3, sw, h - 6);
    }
    const key = netapp ? (i ? "iom-b" : "iom-a") : dell ? "emm" + (i + 1) : i ? "lcc-b" : "lcc-a";
    const ports = c.group(key);
    c.box(sx, y, cw, ch, "#aab5bf", 1.5, ink);
    c.box(sx + 4, y + 4, 10, ch - 8, netapp ? "#9db22e" : "#274c6c", 1);
    c.mesh(sx + 18, y + 3, cw - 27, ch - 6, 4, "#526472");
    if (ports.length) {
      c.box(sx + 29, y + ch / 2 - 13, 130, 26, "#bec8cd", 1);
      const name = netapp ? (c.p.parts?.[key] ?? c.p.gear.slots?.find(s => s.id === key)?.part)?.slice(-4) : key;
      c.print(sx + 50, y + ch / 2 + 2, name?.toUpperCase() ?? "", 5, ink, true);
      c.row(ports, sx + 74, y + ch / 2 + 2, 83, 13, true);
      c.box(sx + cw - 41, y + ch / 2 - 6, 29, 12, "#c0cbd2", 1);
      for (let j = 0; j < 3; j++) c.dot(sx + cw - 35 + j * 8, y + ch / 2, 1.8, "#394a51");
    }
  }
}

function uniFi(c: Case) {
  const { w, h } = c;
  // Ubiquiti front and rear dimension drawings from the two gear sources.
  const nas = c.id === "ubiquiti-unas-pro";
  c.box(.4, .4, w - .8, h - .8, "#bfc4ca", 1.6, "#888f99");
  if (c.face === "front") {
    const tray = (x: number, y: number, width: number, n: number) => {
      c.box(x, y, width - 1, 29, "#34393e", .6);
      c.box(x + 2.6, y + .8, width - 4, 27.5, "#cdd1d6", .4);
      c.dot(x + width - 11, y + 14.5, .9, "#f3f5f8");
      c.print(x + width / 2, y + 33, n.toString(), 3.4, "#657280");
    };
    if (nas) {
      for (let i = 0; i < 5; i++) for (const y of [3, 83]) c.box(36 + i * 77.5, y, 75, 1.25, ink, .5);
      for (let i = 0; i < 3; i++) tray(36.5 + i * 108.3, 10.6, 108.3, i + 1);
      for (let i = 0; i < 4; i++) tray(4 + i * 108.4, 48, 108.4, i + 4);
      c.box(5, 13, 23, 23, "#121c28", 2.4);
      c.dot(16.5, 24.5, 6, "#0b1725", "#466986");
      c.print(16.5, 27.3, "U", 8, "#b9d1da", true);
      c.print(16.5, 41, "UNAS Pro", 3.3, ink);
      c.put("p1", 387, 21, 16.3, 13.8);
      c.put("s1", 406.2, 24.8, 15.2, 10.7);
      c.print(395, 18.6, "1", 3.4, ink);
      c.print(414, 18.6, "2", 3.4, ink);
      c.dot(w - 14, h - 4, .9, ink);
    } else {
      c.box(5, 2.7, 23, 1.9, "#72d9f4", .9);
      for (let i = 0; i < 5; i++) c.box(36 + i * 77.5, 3, 75, 1.25, ink, .5);
      c.print(16, 41, "NVR", 3.3, ink);
      c.dot(w - 14, h - 3, .9, ink);
      for (let i = 0; i < 4; i++) tray(4 + i * 108.4, 8, 108.4, i + 1);
    }
    return;
  }
  if (nas) {
    c.put("in1", 18, 60, 64, 18);
    c.fan(130, 44, 34, true);
    c.fan(208, 44, 34, true);
    c.put("in2", 377, 52, 34, 26);
    c.print(51, 84, "USP CONNECT", 3.4, ink);
  } else {
    c.put("in1", 17, 20, 64, 18);
    c.put("p1", 90, 21, 16, 13);
    c.put("s1", 111, 24, 16, 11);
    for (let i = 0; i < 3; i++) c.fan(151 + i * 46.5, 22, 18, true);
    c.put("in2", 378, 12, 32, 24);
  }
  c.print(336, h * .76, c.model, 5.5, "#424b55");
  for (const x of [9, w / 2, w - 9]) c.screw(x, h - 5);
}

function rack(c: Case) {
  if (c.p.gear.brand === "Ubiquiti") return uniFi(c);
  if (c.p.gear.category === "servers") return c.face === "front" ? serverFront(c) : serverRear(c);
  if (c.face === "rear") return arrayRear(c);
  const { w, h } = c;
  const dell = c.id.startsWith("dell"), netapp = c.id.startsWith("netapp");
  c.box(.5, .5, w - 1, h - 1, "#67727b", 2, ink);
  for (const x of [2, w - 24]) {
    c.box(x, 2, 22, h - 4, netapp ? "#475763" : "#253340", 1.5);
    c.screw(x + 11, 7);
    c.screw(x + 11, h - 7);
    c.print(x + 11, h / 2 + 3, dell ? "DELL" : netapp ? "NetApp" : "EMC", netapp ? 4.7 : 5.7, frost, true);
    c.print(x + 11, h / 2 + 11, c.model.split(" ").at(-1)!, 4.4);
    for (let j = 0; j < 3; j++) c.dot(x + 5 + j * 6, 17, 1.2, "#718590");
  }
  cage(c, 26, 3, w - 52, h - 6);
}

function diskStation(c: Case) {
  const { w, h } = c;
  // The DS1019+ is the four-bay case with a fifth tray and the fans further apart.
  const five = w > 220, four = w > 150;
  c.box(.5, .5, w - 1, h - 5, "#22272e", 4, "#12151a");
  for (const x of [9, w - 28]) c.box(x, h - 5, 19, 4, "#13181d", 1);
  if (c.face === "front") {
    const strip = w - 24;
    if (four) {
      c.box(23, 16, five ? 164 : 132, 129, "#12171c", 1.3);
      for (let i = 0; i < (five ? 5 : 4); i++) {
        const x = 26 + 32 * i;
        c.box(x, 18, 28, 117, "#30353a", 1);
        c.dot(x + 14, 110, 4.2, "#292e33", "#11181e");
        c.dot(x + 14, 110, 1.65, "#10161b");
        c.box(x + 13.3, 110, 1.4, 3, "#10161b");
        c.box(x + 13.4, 122, 1.2, 4, ink);
        c.print(x + 14, 142, String(i + 1), 4.4, "#b4bcc1");
      }
    } else {
      // DS220+/224+ have a single removable cover in front of both trays.
      c.box(1, 2, strip - 2, h - 8, "#161a1e", 3, ink);
      c.box(3, 3, strip - 6, 1, "#30383e", .6);
      c.box(strip - 5, 7, 2, h - 16, "#20262b", .7);
    }
    c.box(strip, 1, 1, h - 6, "#11161b");
    const lamps = five ? ["STATUS", "DISK 1", "DISK 2", "DISK 3", "DISK 4", "DISK 5"] : four ? ["STATUS", "DISK 1", "DISK 2", "DISK 3", "DISK 4"] : ["STATUS", "LAN 1", "LAN 2", "DISK 1", "DISK 2"];
    lamps.forEach((s, i) => {
      c.print(w - 13, 30 + i * 10, s, 3.8);
      c.box(w - 4, 26 + i * 10, 3.3, 5, "#63716e", .6, "#12171c");
    });
    if (!four) c.box(strip + 5, 91, 13, 9, "#373f45", 1, ink);
    c.put("u1", strip + 7, 111, 7, 14, 90);
    c.power(strip + 10.5, 141, 6.6);
    c.print(strip + 11, 157, c.model, 4.5, frost, true);
    return;
  }
  for (const x of five ? [64, 166] : four ? [52, 146] : [54]) {
    c.box(x - 46, 11, 92, 93, "#202327", 3, "#12161a");
    c.fan(x, 57, 44);
    for (const a of [-41, 41]) for (const b of [-41, 41]) c.screw(x + a, 57 + b);
  }
  const left = four ? 20 : 37;
  c.box(left - 1, 107, 34, 17, steel, 1, ink);
  for (const i of [0, 1]) c.put("p" + (i + 1), left + i * 16.5, 109, 15, 13);
  c.print(left + 16, 105.5, "LAN 1 / 2", 3.5);
  c.put("x1", left, 127, 18, 5);
  c.put("in1", left + 3, 138, 13, 13);
  c.put("u2", four ? 131 : 51, four ? 138 : 127, 14, 7);
  c.dot(13, 113, 1.5, "#10151a", "#727b84");
  c.print(13, 109, "RESET", 3);
  if (five) c.box(134, 117.5, 8.5, 4.5, "#0d1115", 1.2, "#4a545c"); // security slot
  if (c.id === "synology-ds923-plus") {
    c.box(107, 107, 71, 23, "#303941", 1, ink);
    c.screw(113, 118);
    c.screw(172, 118);
    c.row(c.group("net"), 134, 118, 22, 14);
  }
  c.box(4, h - 12, w - 8, .9, "#11161a");
  c.screw(8, h - 17);
  c.screw(w - 8, h - 17);
}

function nasync(c: Case) {
  const { w, h } = c;
  const n = w > 140 ? 4 : 2;
  c.box(.6, .6, w - 1.2, h - 5, "#555e69", 5, "#333e46");
  for (const x of [7, w - 26]) c.box(x, h - 5, 19, 4, "#222931", 1);
  if (c.face === "front") {
    const pitch = (w - 10) / n;
    c.box(4, 4, w - 8, 136, "#151b22", 2.5);
    for (let i = 0; i < n; i++) {
      const x = 5 + i * pitch;
      c.box(x + 1.3, 5, pitch - 2.6, 133, "#313944", 2);
      c.box(x + 4, 8, pitch - 8, 97, "#3e4853", 1);
      c.box(x + 6, 107, pitch - 12, 1, ink, .5);
      c.print(x + pitch / 2, 115, "0" + (i + 1), 4.4);
      c.dot(x + pitch / 2, 126, 4.4, "#606972", ink);
      c.box(x + pitch / 2 - .6, 123, 1.2, 6, "#1b232a");
    }
    c.power(13, 158, 5.4);
    for (let i = 0; i < n + 2; i++) c.dot(27 + i * 5, 158, 1.05, "#263543", "#9da9b2");
    if (n === 4) c.put("d1", 91, 156, 25, 3);
    c.put("u1", w - 49, 155, 10, 5);
    c.put("u2", w - 29, 154, 15, 7);
    c.print(w * .5, 149, c.model, 4);
    c.print(30, 169, "UGREEN", 4.4, frost, true);
    return;
  }
  const side = Math.min(123, w - 13);
  c.box((w - side) / 2, 7, side, side, "#303944", 3, "#171f27");
  c.fan(w / 2, 7 + side / 2, side / 2 - 3);
  for (const x of [(w - side) / 2 + 4, (w + side) / 2 - 4]) for (const y of [11, side + 3]) c.screw(x, y);
  c.box(5, 139, w - 10, 30, "#323a45", 2, ink);
  const x = n === 4 ? 14 : 7;
  c.put("v1", x, 152, 15, 7);
  c.put("u3", x + 19, 150, 14, 7);
  c.put("u4", x + 36, 146, 14, 7);
  c.put("u5", x + 36, 155, 14, 7);
  c.put("p2", x + 62, 148, 15, 13);
  c.put("p1", n === 4 ? x + 81 : x + 53, 148, 15, 13);
  c.put("in1", w - 22, 149, 12, 12);
  if (n === 4) {
    c.print(x + 69, 145, "2.5G", 3.5);
    c.print(x + 88, 145, "10G", 3.5);
  } else c.mesh(10, 109, w - 20, 25, 3.6);
}

function desktop(c: Case) {
  const { w, h } = c;
  if (c.id === "aoostar-wtr-pro") {
    c.box(.5, .5, w - 1, h - 1, "#444d54", 3, ink);
    if (c.face === "front") {
      // The four spring-loaded trays sit behind the removable grille.
      c.box(4, 5, w - 8, 133, "#242b32", 2, ink);
      c.mesh(8, 9, w - 16, 125, 3.4, "#11171e");
      c.print(w / 2, 77, "AOOSTAR", 8, frost, true);
      c.mesh(6, 149, 94, 25, 3.2);
      c.box(108, 150, 34, 19, "#69737b", 2, ink);
      c.power(118, 159.5, 6);
      c.box(128, 152, 12, 15, "#465058", 2);
    } else {
      c.mesh(14, 11, w - 28, 118, 4, "#283038");
      c.box(9, 136, w - 18, 40, "#303943", 2, ink);
      c.put("in1", 19, 150, 12, 12);
      c.put("p1", 40, 149, 15, 13);
      c.put("p2", 56, 149, 15, 13);
      c.put("u1", 81, 145, 10, 5);
      c.put("d1", 75, 161, 22, 3);
      c.put("v1", 102, 143, 17, 8);
      c.put("v2", 102, 157, 17, 8);
      for (const i of [0, 1, 2, 3]) c.put("u" + (i + 2), 127 + Math.floor(i / 2) * 19, 143 + (i % 2) * 12, 15, 7);
      c.put("a1", 172, 151, 7, 7);
    }
  } else {
    c.box(.6, .6, w - 1.2, h - 1.2, "#c7c8c9", 6, "#77858f");
    c.mesh(4, 7, w - 8, 11, 2.4, "#505d68");
    if (c.face === "front") {
      c.print(w / 2, 46, "Beelink", 8, "#515f6b", true);
      c.put("u1", 14, 76, 11, 5);
      c.put("u2", 35, 75, 15, 7);
      c.power(78, 78, 6.5);
    } else {
      c.mesh(8, 24, w - 16, 26, 2.8, "#5a6671");
      c.put("in1", 6, 75, 19, 11);
      c.put("u3", 28, 78, 14, 7);
      c.put("p1", 45, 73, 15, 13);
      c.put("p2", 61, 73, 15, 13);
      c.put("v1", 78, 77, 15, 7);
      c.print(61, 69, "2 × 2.5 GbE", 3.7, ink);
    }
  }
}

function microServer(c: Case) {
  const { w, h } = c;
  const gen8 = c.id.endsWith("gen8");
  c.box(.5, .5, w - 1, h - 1, "#333d43", 4, ink);
  if (c.face === "front") {
    if (gen8) {
      c.box(3, 29, w - 6, h - 41, "#a4abb1", 2, ink);
      c.mesh(8, 34, w - 16, h - 49, 4, "#273138");
      c.box(40, 8, 126, 14, ink, 1);
      c.put("u1", 174, 10, 14, 7);
      c.put("u2", 191, 10, 14, 7);
      c.power(217, 14, 6);
      c.dot(w / 2, h * .54, 17, "#53646e", frost);
      c.print(w / 2, h * .54 + 5, "hp", 17, frost, true);
      c.box(30, h - 7, w - 60, 1.5, blue);
    } else {
      c.box(5, 5, w - 10, h - 10, "#21282d", 4);
      c.mesh(9, 9, w - 18, h - 42, 3.5, "#070f13");
      c.box(11, 10, 42, 19, "#313a41", 1);
      c.box(17, 15, 30, 9, "none", 0, "#48cabc");
      c.print(73, h - 12, c.model, 5.7);
      c.put("u1", 177, h - 21, 14, 7);
      c.put("u2", 194, h - 21, 14, 7);
      c.power(225, h - 18, 6.5);
    }
    return;
  }
  c.box(4, 4, w - 8, h - 8, "#a4afb7", 2, ink);
  if (gen8) {
    c.fan(88, 80, 67);
    c.box(163, 9, 58, 140, "#8c979e", 2, ink);
    c.mesh(168, 14, 48, 90);
    c.put("in1", 178, 113, 28, 22);
    c.box(9, 155, w - 18, 68, "#85929c", 1.5, ink);
    c.put("p2", 16, 173, 15, 13);
    c.put("p1", 36, 173, 15, 13);
    for (const i of [0, 1, 2, 3]) c.put("u" + (i + 3), 16 + 20 * Math.floor(i / 2), 188 + 9 * (i % 2), 14, 7);
    c.put("v1", 65, 193, 29, 12);
    c.put("bmc", 109, 192, 15, 13);
    c.print(116, 188, "iLO", 5, "#463572", true);
    riser(c, "pcie1", 63, 162, 140, 17);
  } else {
    c.fan(50, 47, 38);
    riser(c, "pcie1", 105, 12, 123, 18);
    c.row(c.group("ilo"), 107, 49, 22, 13, true);
    c.mesh(137, 38, 86, 24, 4);
    const fixed = c.ports.filter(s => !s.key.includes("."));
    c.row(fixed.filter(s => s.type !== "usb-a"), 11, 100, w - 66, 13, true);
    fixed.filter(s => s.type === "usb-a").forEach(s => c.put(s.key, w - 33, 72 + 9 * s.row, 14, 7));
  }
  for (const x of [9, w - 9]) for (const y of [9, h - 9]) c.screw(x, y);
}

// These layouts are specific to their chassis. New library models should use
// the standard renderer until their openings and controls have been checked.
const supported = new Set([
  "dell-r620", "dell-r630", "dell-r640", "dell-r710", "dell-r720", "dell-r720xd",
  "dell-r730", "dell-r730xd", "dell-r740", "dell-r740xd", "dell-md1200", "dell-md1220",
  "hpe-dl380-g7", "hpe-dl380p-gen8", "hpe-dl380-gen9", "hpe-microserver-gen8",
  "hpe-microserver-gen10-plus", "netapp-ds4243", "netapp-ds4246", "emc-ktn-stl3",
  "synology-ds220-plus", "synology-ds224-plus", "synology-ds920-plus", "synology-ds923-plus",
  "synology-ds1019-plus", "ugreen-dxp2800", "ugreen-dxp4800-plus", "aoostar-wtr-pro", "beelink-me-mini",
  "ubiquiti-unvr", "ubiquiti-unas-pro",
]);

export const storage: Designer = (preset, face, compact) => {
  const g = preset.gear;
  if (!supported.has(g.id) || g.own || (face !== "front" && !preset.faces[face])) return;
  const c = new Case(preset, face, compact);
  if (c.rack) rack(c);
  else if (g.brand === "Synology") diskStation(c);
  else if (g.brand === "UGREEN") nasync(c);
  else if (g.brand === "HPE") microServer(c);
  else if (g.id === "aoostar-wtr-pro" || g.id === "beelink-me-mini") desktop(c);
  else return;
  return c.finish();
};
