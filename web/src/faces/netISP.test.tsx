import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { gearPreset, isNetwork, makeLibrary, type Gear } from "../gear";
import { planFor } from "./catalogue";

const models: [string, string, number, number, ("front" | "rear")?][] = [
  ["orange-livebox-5", "p1 p2 p3 p4 u1 in1", 230, 45],
  ["orange-livebox-6-fr", "p4 p3 p2 p1 p5 u1 in1", 80, 183],
  ["orange-livebox-7-fr", "p4 p3 p2 p1 p5 u1 in1", 80, 205],
  ["orange-livebox-s", "p1 p2 p3 p4 in1", 0, 0],
  ["free-freebox-ultra", "in1 s1 s2 p1 p2 p3 p4 u1", 230, 65],
  ["free-freebox-delta", "in1 p1 p2 p3 p4 s1 u1 u2", 255, 60],
  ["free-freebox-revolution", "s1 p1 p2 p3 p4 a1 a2 u1 u2 x1 in1", 310, 70],
  ["sfr-box-7-fibre", "p1 p2 p3 p4 in1", 35, 244],
  ["sfr-box-8-fibre", "p1 p2 p3 p4 u1 in1", 35, 244],
  ["sfr-box-8x", "p1 p2 p3 p4 s1 u1 in1", 0, 0],
  ["sfr-box-10-plus", "p1 p2 p3 p4 u1 in1", 97, 198],
  ["bouygues-f5688b", "p1 p2 p3 p4 p5 u1 u2 in1 s1", 141, 231],
  ["bouygues-f5696b", "in1 p1 p2 p3 u1", 191, 215],
  ["orange-livebox-business-132", "c1 s1 p5 p1 p2 p3 p4 in1", 0, 0],
  ["orange-livebox-business-140", "p1 p2 p3 p4 p5 s1 c1 in1", 0, 0],
  ["orange-livebox-business-150", "c1 p1 p2 p3 p4 p5 s1 in1", 0, 0],
  ["rad-etx-203ax-2sfp-4utp", "in1 c1 m1 s1 s2 p1 p2 p3 p4", 217, 43.7],
  ["rad-etx-203ax-2sfp-2sfp2utp", "in1 c1 m1 s1 s2 p1 p2 s3 s4", 217, 43.7],
  ["rad-etx-203ax-me-2sfp-4utp", "in1 c1 m1 s1 s2 p1 p2 p3 p4", 215.5, 43.7, "front"],
  ["rad-etx-203ax-n-1sfp1utp-2utp2sfp", "in1 c1 m1 s1 p1 p2 p3 s2 s3", 215.5, 43.7, "front"],
  ["rad-etx-205a-acr-19", "c1 m1 s1 s2 s3 s4 s5 s6 p1 p2 p3 p4 p5 p6 in1 in2", 440, 43.7, "front"],
  ["keyyo-rk507lw", "u1 s1 s2 p4 p3 p2 p1 in1", 0, 0],
  ["keyyo-rk600lw", "in1 p1 p2 p3 p6 p5 p4 s1 u2", 0, 0],
  ["keyyo-rk606lw", "in1 p1 p2 p3 p6 p5 p4 s1 u2", 0, 0],
  ["keyyo-rk707lw", "in1 s1 s2 p4 p3 p2 p1 u2", 0, 0],
  ["keyyo-rk900l", "in1 m1 u1 u2 p2 p1 p4 p3 p6 p5 p8 p7 v1", 0, 0],
  ["free-freebox-pro-2021", "u1 s1 p1 p2 p3 p4 in1 s2 s3", 270, 44],
  ["free-freebox-pro-2025", "in1 s1 s2 p1 p2 p3 p4 u1", 295, 45.5],
  ["rad-etx-102-100fx-4utp", "in1 c1 s1 p2 p3 p4 p5 p6", 217, 43],
  ["rad-etx-2i-10g-2sfpp-4sfp", "s1 s2 s3 s4 s5 s6 u1 m1 c1 in1", 215.5, 43.7, "front"],
  ["rad-etx-2i-10g-b-4sfpp-8sfp", "s1 s2 s3 s4 s9 s5 s10 s6 s11 s7 s12 s8 m1 c1 in1 in2", 440, 43.7, "front"],
  ["ielo-converter-1g", "s1 p1", 70, 26, "front"],
  ["mikrotik-ccr1009-7g-1c-pc-combo", "s1 p8 p1 p2 p3 p4 p5 p6 p7 c1 u1", 272, 44, "front"],
  ["mikrotik-rb3011uias-rm-lcd", "u1 s1 p1 p2 p3 p4 p5 p6 p7 p8 p9 p10", 443, 44, "front"],
  ["oneaccess-one700-2p-av2-5t-a", "in1 c1 s1 p5 p1 p2 p3 p4", 333, 67],
];

// A speed palette must not replace the physical markings on the map.
const markings: Record<string, string[]> = {
  "orange-livebox-5": ["#5cc3ec", "#f8da42", "#7dcc8a"],
  "orange-livebox-6-fr": ["#238f68", "#ff8216", "#33844e", "#998052"],
  "orange-livebox-7-fr": ["#d1d9e3", "#70c786", "#33844e", "#998052"],
  "orange-livebox-s": ["#398940", "#f3d54b"],
  "orange-livebox-business-132": ["#d88646", "#f4ce4e"],
  "orange-livebox-business-140": ["#fff0ac"],
  "orange-livebox-business-150": ["#fbe537", "#e1cce3"],
  "free-freebox-revolution": ["#db472b"],
  "free-freebox-delta": ["#253f41"],
  "free-freebox-ultra": ["#72ae89"],
  "bouygues-f5688b": ["#f3bd38", "#55bd78"],
  "bouygues-f5696b": ["#f3bd38", "#55bd78"],
  "sfr-box-7-fibre": ["#f6cd35", "#194437"],
  "sfr-box-8-fibre": ["#f6cd35", "#194437"],
  "sfr-box-8x": ["#f6cd35", "#194437"],
  "sfr-box-10-plus": ["#f6cd35", "#282a2e"],
  "rad-etx-203ax-2sfp-4utp": ["#397298"],
  "rad-etx-203ax-2sfp-2sfp2utp": ["#397298"],
  "rad-etx-203ax-me-2sfp-4utp": ["#dbdad5"],
  "rad-etx-203ax-n-1sfp1utp-2utp2sfp": ["#dbdad5"],
  "rad-etx-205a-acr-19": ["#177fa2", "#dbdad5"],
  "keyyo-rk507lw": ["#ecac54", "#4c87cc"],
  "keyyo-rk600lw": ["#efad52"],
  "keyyo-rk606lw": ["#efad52"],
  "keyyo-rk707lw": ["#4378b2"],
  "keyyo-rk900l": ["#aaa8a7"],
  "free-freebox-pro-2021": ["#62666b"],
  "free-freebox-pro-2025": ["#4e90ba"],
  "rad-etx-102-100fx-4utp": ["#397298"],
  "rad-etx-2i-10g-2sfpp-4sfp": ["#a93144"],
  "rad-etx-2i-10g-b-4sfpp-8sfp": ["#a93144"],
  "ielo-converter-1g": ["#292d31", "#68ab87"],
  "mikrotik-ccr1009-7g-1c-pc-combo": ["#dedfe1", "#59646b"],
  "mikrotik-rb3011uias-rm-lcd": ["#36373b", "#ecd24b"],
  "oneaccess-one700-2p-av2-5t-a": ["#ffe66b", "#ee9045"],
};

describe("gateways and demarcation devices", () => {
  it.each(models)("keeps %s socket order and markings on the map", (id, keys, w, h, face = "rear") => {
    const ports = keys.split(" ").map((key, col) => ({
      key, col, row: 0, label: key.slice(1),
      type: key==="c1" ? "console-rj45" : key==="m1" || key.startsWith("p") ? "rj45" : key.startsWith("s") ? "sfp" :
        key.startsWith("a") ? "audio" : key.startsWith("in") ? "dc" : "usb-a",
    }));
    const g: Gear = {
      id, brand: "Example", model: id, category: "network", kind: id.startsWith("rad-") ? "switch" : "router", mount: "desk", u: 0,
      mm: w ? [w, 100, h] : undefined,
      faces: { [face]: { checked: true, lines: [[{ rows: 1, cols: ports.length, ports }]] } },
    };
    const frontUSB = /^keyyo-rk(600|606|707)lw$/.test(id);
    if (frontUSB) g.faces.front = { checked: true, lines: [[{ rows: 1, cols: 1, ports: [
      { key: "u1", type: "usb-a", row: 0, col: 0, label: "USB" },
    ] }]] };
    const preset = gearPreset(g, undefined, makeLibrary([g], []));
    if (face==="rear") expect(planFor(preset, "front")!.holes.map(h => h.socket.key)).toEqual(frontUSB ? ["u1"] : []);
    const full = planFor(preset, face)!;
    const small = planFor(preset, face, true)!;
    expect(small.showContacts).toBe(true);
    if (id.startsWith("orange-livebox-business-")) {
      // Neither face reserves space above the chassis for removable antennas.
      const front=planFor(preset, "front")!;
      expect([front.w,front.h,full.w,full.h]).toEqual([300,65,300,65]);
      for (const hole of full.holes) expect(hole.y+hole.h/2).toBe(35);
    }
    const palette = markings[id];
    if (!palette?.length) throw new Error("Missing physical markings for " + id);
    for (const plan of [full, small]) {
      const svg=renderToStaticMarkup(<svg>{plan.art}</svg>);
      for (const colour of palette) expect(svg).toContain(colour);
      expect(plan.holes.map(b => b.socket.key).sort()).toEqual(keys.split(" ").sort());
      for (const [i, a] of plan.holes.entries()) {
        expect(a.x >= 0 && a.y >= 0 && a.x+a.w <= plan.w && a.y+a.h <= plan.h).toBe(true);
        for (const b of plan.holes.slice(i+1)) {
          expect(a.x+a.w <= b.x || b.x+b.w <= a.x || a.y+a.h <= b.y || b.y+b.h <= a.y).toBe(true);
        }
      }
    }
    // Keep stacked sockets on both drawings rather than flattening every chassis.
    if (id==="keyyo-rk900l" || id==="rad-etx-2i-10g-b-4sfpp-8sfp" || id==="free-freebox-pro-2021") {
      const pairs = id==="keyyo-rk900l" ? [["p2","p1"], ["p4","p3"], ["p6","p5"], ["p8","p7"]] :
        id==="free-freebox-pro-2021" ? [["s1","s2"], ["p1","s3"]] :
        [["s9","s5"], ["s10","s6"], ["s11","s7"], ["s12","s8"]];
      for (const plan of [small,full]) for (const [above,below] of pairs) {
        const a=plan.holes.find(h => h.socket.key===above)!;
        const b=plan.holes.find(h => h.socket.key===below)!;
        expect(a.y).toBeLessThan(b.y);
        if (id!=="free-freebox-pro-2021") expect(a.x+a.w/2).toBeCloseTo(b.x+b.w/2);
      }
      return;
    }
    if (id==="rad-etx-205a-acr-19") {
      for (let i=1;i<=6;i++) {
        const copper=small.holes.find(h => h.socket.key==="p"+i)!;
        const cage=small.holes.find(h => h.socket.key==="s"+i)!;
        expect(copper.x+copper.w/2).toBeCloseTo(cage.x+cage.w/2);
        expect(cage.y).toBeLessThan(copper.y);
      }
      return;
    }
    const row = small.holes.filter(s => isNetwork(s.socket) && s.socket.key!=="m1").sort((a,b) => a.x-b.x);
    // The CCR combo SFP cage sits 1 mm lower than its adjacent RJ45 jack.
    const offset = (key: string) => id==="mikrotik-ccr1009-7g-1c-pc-combo" && key==="s1" ? 1 : 0;
    expect(new Set(row.map(s => s.y+s.h/2-offset(s.socket.key))).size).toBe(1);
    expect(row.map(s => s.socket.key)).toEqual(ports.filter(s => isNetwork(s) && s.key!=="m1").map(s => s.key));
    if (id==="free-freebox-ultra") expect(row.slice(0,2).map(s => s.socket.key)).toEqual(["s1","s2"]);
    if (id==="orange-livebox-6-fr" || id==="orange-livebox-7-fr") {
      const byHeight = full.holes.filter(s => isNetwork(s.socket)).sort((a,b) => a.y-b.y);
      expect(byHeight.map(s => s.socket.key)).toEqual(["p4","p3","p2","p1","p5"]);
    }
  });
});
