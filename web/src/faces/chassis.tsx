// Reuse the artwork from DetailedChassis for exact library matches.
// Here the library owns every socket, including non-network cable endpoints.
import { Gen8Art, gen8Ports } from "../DL360pDetail";
import { DiskStationArt, diskStationPorts } from "../DiskStation";
import { FreeboxArt, popEthernet, popJack } from "../FreeboxDetail";
import { Brackets, NetgearArt, netgearX } from "../NetworkDetail";
import type { FaceProps } from "../RackFace";
import { isNetwork, socketMap, type GearPreset } from "../gear";
import { lampOf } from "../rackView";
import { Drawing } from "./netDrawing";
import type { FaceName, Plan } from "./plan";

export type ChassisState = Pick<FaceProps, "live" | "node" | "mgmt" | "item">;

function netgear(d: Drawing, state?: ChassisState) {
  if (d.face === "rear") {
    d.chassis("#939ca3");
    d.put("in1", 37, d.h / 2);
    return;
  }
  const inset = state?.item.id && !d.compact ? (482.6 - d.w) / 2 : 0;
  if (inset) {
    d.w = 482.6;
    d.mark(<Brackets inset={inset} />);
  }
  d.h = 44;
  const names = socketMap(state?.live).port;
  const slots = Array.from({ length: 16 }, (_, i) => {
    const n = i + 1, bottom = n % 2 === 0;
    const key = "p" + n;
    d.put(key, inset + netgearX(n), bottom ? 30 : 16.8, 13.6, 11.2, bottom ? 180 : 0);
    const port = state?.live?.ports.find(p => p.name === names.get(key));
    return { n, bottom, port };
  });
  if (d.compact) {
    d.chassis("#373b42", true);
    d.box(158, 5, 61.5, 38, "#ffe661");
    d.text(6, 10, "NETGEAR", 6, "#fff", "start");
  } else {
    d.mark(<g transform={`translate(${inset} 0)`}><NetgearArt slots={slots} stale={!!state?.node?.no_data} /></g>);
  }
  for (const { n, bottom } of slots) {
    d.number("p" + n, inset + netgearX(n), bottom ? 39.4 : 7.5, n <= 8 ? "#151a1e" : "#eef2f6", 4.3, 5);
  }
}

function gen8(d: Drawing) {
  d.w = 445;
  d.h = 44;
  d.mark(<Gen8Art rear={d.face === "rear"} />);
  if (d.face === "front") {
    d.put("u1", 404.35, 10, 6.7, 12);
    d.put("u2", 414.35, 10, 6.7, 12);
    return;
  }
  for (const {key, x} of gen8Ports) d.put(key.replace(/^eno/, "p"), x, 22, 20, 17);
  d.put("v1", 145, 22, 22, 13);
  d.put("c1", 178, 22, 22, 13);
  for (let i = 0; i < 4; i++) d.put("u" + (3 + i), 255, 6.1 + i * 7.5, 18, 6.2);
  d.put("in2", 317.5, 21.5, 21, 16);
  d.put("in1", 399.5, 21.5, 21, 16);
}

function nas(d: Drawing, state?: ChassisState) {
  const node = state?.node;
  d.mark(<DiskStationArt rear={d.face === "rear"} lamp={node && !node.no_data ? lampOf(node) : "off"} />);
  if (d.face === "front") {
    d.put("u1", 184, 120, 7, 14);
    return;
  }
  diskStationPorts.forEach(({ x }, i) => d.put("p" + (i + 1), x, 116, 13, 17, i ? 270 : 90));
  d.put("x1", 30, 130, 18, 6);
  d.put("in1", 27, 142, 14, 14);
  d.put("u2", 138, 142.5, 14, 7);
}

function pop(d: Drawing) {
  // GearThumb previews the rear on the front when a device has only rear ports.
  const rear = d.face === "rear" || d.p.faces.front === d.p.gear.faces.rear;
  d.mark(<FreeboxArt rear={rear} />);
  if (!rear) return;
  d.put("in1", 80.5, 15.2, 9.9, 3.8);
  const { top, width, height } = popJack;
  popEthernet.forEach(({ x }, i) => d.put("p" + (i + 1), x, top + height / 2, width, height, 180));
  d.put("u1", 151.8, 25.5, 5.4, 7);
}

const designs: Record<string, (d: Drawing, state?: ChassisState) => void> = {
  "netgear-jgs516pe": netgear,
  "hpe-dl360p-gen8": gen8,
  "synology-ds918-plus": nas,
  "free-freebox-pop": pop,
};

export const hasChassis = (id: string) => Object.hasOwn(designs, id);

export function chassisPlan(preset: GearPreset, face: FaceName, compact: boolean, state?: ChassisState): Plan | undefined {
  const design = designs[preset.gear.id];
  if (!design || face === "side") return;
  const d = new Drawing(preset, face, compact);
  design(d, state);
  const plan = d.finish();
  if (!plan) return;
  if (state?.node?.no_data) plan.stale = true;
  for (const h of plan.holes) {
    // The existing shells already include the service and power connectors.
    if (design !== netgear && !isNetwork(h.socket)) h.painted = true;
    if (h.socket.key === "bmc") h.controller = state?.mgmt;
  }
  return plan;
}
