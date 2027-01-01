// Coordinates are taken at socket centres, with the origin at the upper left.
// A face is built from the catalog's own sockets: the drawing never creates one.
import type { ReactNode } from "react";
import type { GearPreset, Socket } from "../gear";
import { onFace, type FaceName, type Hole, type Plan } from "./plan";

const size: Record<string, [number, number]> = {
  rj45: [14.5, 12], "console-rj45": [14.5, 12], sfp: [15, 10.5], "sfp+": [15, 10.5], sfp28: [15, 10.5],
  "usb-a": [14, 6], "usb-c": [10, 4], "console-usb": [8, 4], dc: [10, 10], c14: [31, 23], c8: [18, 9],
  hdmi: [15, 6], dp: [17, 6], db9: [30, 12], "console-db9": [30, 12], card: [15, 3], audio: [6, 6],
};

export class Drawing {
  w: number;
  h: number;
  readonly id: string;
  readonly sockets: Socket[];
  ink = "#28323d";
  private marks: ReactNode[] = [];
  private holes: Hole[] = [];
  constructor(readonly p: GearPreset, readonly face: FaceName, readonly compact: boolean) {
    this.id = p.gear.id;
    this.sockets = onFace(p, face);
    const [w, depth, h] = p.gear.mm ?? (p.gear.u ? [442, 280, 44] : [135, 120, 35]);
    this.w = face === "side" ? depth : w;
    this.h = h;
  }
  mark(element: ReactNode) {
    this.marks.push(<g key={this.marks.length}>{element}</g>);
  }
  box(x: number, y: number, w: number, h: number, fill: string, r = .4, stroke = "none", sw = .3) {
    this.mark(<rect x={x} y={y} width={w} height={h} rx={r} fill={fill} stroke={stroke} strokeWidth={sw} />);
  }
  dot(x: number, y: number, r: number, fill: string, stroke = "none") {
    this.mark(<circle cx={x} cy={y} r={r} fill={fill} stroke={stroke} strokeWidth=".24" />);
  }
  text(x: number, y: number, text: string, z = 2.6, fill = this.ink, anchor: "middle" | "start" | "end" = "middle") {
    this.mark(<text x={x} y={y + .34 * z} fontFamily="Arial, sans-serif" fontSize={z} fontWeight="600" textAnchor={anchor} fill={fill}>{text}</text>);
  }
  chassis(color: string, dark = false, radius = .8) {
    const {w,h} = this;
    this.ink = dark ? "#f0f3f6" : "#25303d";
    this.box(.15,.15,w-.3,h-.3,color,radius,dark ? "#646f78" : "#9ca7b2");
    if (!this.compact) {
      this.box(radius,.6,w-2*radius,.45,dark ? "#717c86" : "#f6f7fa");
      this.box(radius,h-1.1,w-2*radius,.65,dark ? "#18212a" : "#a8afb7");
    }
  }
  screw(x: number, y: number) {
    if (this.compact) return;
    this.dot(x,y,1.6,"#8e979e","#505961");
    this.mark(<path d={`M${x-.9} ${y}h1.8M${x} ${y-.9}v1.8`} stroke="#22292f" strokeWidth=".4" />);
  }
  vent(x: number, y: number, cols: number, rows: number, pitch = 3.2, fill = "#212932") {
    if (this.compact) return;
    // A single path per grille keeps repeated fans and perforations cheap.
    const steps = Array.from({length: cols * rows}, (_,i) =>
      `M${x+(i%cols)*pitch} ${y+Math.floor(i/cols)*pitch}h${pitch*.64}v${pitch*.6}h${-pitch*.64}Z`);
    this.mark(<path d={steps.join("")} fill={fill} />);
  }
  fan(x: number, y: number, r = 17) {
    this.dot(x,y,r,"#21272d","#606770");
    this.dot(x,y,r*.62,"#83898e");
    if (!this.compact) for (const deg of [30,150,270]) {
      this.mark(<path d={`M${x} ${y}h${r+.15}`} stroke="#83898e" strokeWidth="2.2" transform={`rotate(${deg} ${x} ${y})`} />);
    }
  }
  socket(key: string) { return this.sockets.find(s=>s.key===key); }
  put(key: string, cx: number, cy: number, width?: number, height?: number, turn?: Hole["turn"]) {
    const socket = this.socket(key);
    if (!socket) return;
    const [w0,h0] = size[socket.type] ?? [12,7], w = width ?? w0, h = height ?? h0;
    this.holes.push({socket,x:cx-w/2,y:cy-h/2,w,h,turn,label:false});
  }
  number(key: string, x: number, y: number, ink = this.ink, small = 2.75, large = 4.5) {
    const s = this.socket(key);
    if (!s || (this.compact && !(s.type === "rj45" || s.type.startsWith("sfp")))) return;
    const tag = s.label;
    this.text(x,y,tag,Math.min(this.compact ? large : small, 23 / Math.max(1,tag.length)),ink);
  }
  // Auxiliary connectors in source order. The service panel can be much
  // narrower than the port panel, so centre the populated area as a unit.
  row(list: Socket[], left: number, right: number, y: number, gap: number, labels: number) {
    const widths = list.map(s => size[s.type]?.[0] ?? 12);
    const total = widths.reduce((a,b)=>a+b,0) + gap * Math.max(0,list.length-1);
    const k = Math.min(1,(right-left)/Math.max(1,total));
    let x = (left+right-total*k)/2;
    list.forEach((s,i) => {
      const w = widths[i]!*k;
      this.put(s.key,x+w/2,y,w);
      this.number(s.key,x+w/2,labels);
      x += w+gap*k;
    });
  }
  finish(): Plan | undefined {
    if (this.holes.length !== this.sockets.length) return;
    return {w:this.w,h:this.h,art:<g aria-hidden="true">{this.marks}</g>, holes:this.holes};
  }
}
