import type { ReactNode } from "react";
import type { Ports } from "./api";
import { describe } from "./Faceplate";
import { Jack, type FaceProps } from "./RackFace";
import { isGear, socketFor, socketMap, sockets, type GearPreset } from "./gear";
import { lampOf } from "./rackView";
import { tr } from "./i18n";
import { DiskStation, nasSize } from "./DiskStation";
import { DL360pDetail } from "./DL360pDetail";
import { FreeboxDetail, popSize } from "./FreeboxDetail";
import { NetworkDetail, type Position } from "./NetworkDetail";
import "./DetailedChassis.css";

const gateway = "ubiquiti-udm-pro";
const dimensions = {
  udm: { width: 442.4, height: 43.7 },
  netgear: { width: 328, height: 44 },
  nas: nasSize,
  gen8: { width: 445, height: 44 },
  pop: popSize,
};

type Drawing =
  | { model: "pop" | "nas" }
  | { model: "gen8"; sff: boolean; copper: boolean }
  | { model: "netgear" | "udm"; positions: Position[] };

// Like GearFace, save a cable by its live interface name when available,
// otherwise by its socket key. Preserve cables saved with the other name.
function gatewayPorts(exact: GearPreset | undefined, live?: Ports): Position[] | undefined {
  const panel = live?.faceplate;
  if (panel?.gear && panel.gear !== gateway) return;
  if (exact) {
    const front = sockets({ front: exact.faces.front });
    const names = socketMap(live).port;
    if (front.length !== 11 || !exact.faces.front?.checked) return;
    const positions: Position[] = [];
    for (const s of front) {
      const n = Number(s.label);
      if (!Number.isInteger(n) || n < 1 || n > 11 || s.type !== (n > 9 ? "sfp+" : "rj45")) return;
      const port = live?.ports.find(p => p.physical && p.name === names.get(s.key));
      positions.push({ n, key: port?.name ?? s.key, alias: s.key, port, kind: s.type });
    }
    if (new Set(positions.map(p => p.n)).size !== 11 || new Set(positions.map(p => p.key)).size !== 11) return;
    return positions;
  }
  if (panel?.gear === gateway && live) return numberedPorts(live, 11);
}

// Use the reported assignment, including any pins. Never infer a socket from
// MAC, label, inventory order or connectivity. Missing/duplicate → standard view.
function numberedPorts(live: Ports, count: number): Position[] | undefined {
  const physical = live.ports.filter(p => p.physical);
  const byName = new Map(physical.map(p => [p.name, p]));
  const slots = live.faceplate?.groups.flatMap(b => b.ports) ?? [];
  if (physical.length !== count || byName.size !== count || slots.length !== count || live.faceplate?.extra?.length) return;
  const found = new Map<number, Position>();
  const keys = new Set(byName.keys());
  for (const s of slots) {
    const n = s.number;
    const port = s.interface && byName.get(s.interface);
    if (!port || s.mgmt_only || !Number.isInteger(n) || n < 1 || n > count || found.has(n)) return;
    const cage = count === 11 && n > 9;
    if (cage ? !["sfp+", "sfp"].includes(s.kind) : s.kind !== "rj45") return;
    if (!cage && port.kind && !["rj45", "ethernet"].includes(port.kind)) return;
    if (s.socket && s.socket !== port.name && keys.has(s.socket)) return;
    if (s.socket) keys.add(s.socket);
    found.set(n, { n, key: port.name, port, kind: s.kind, alias: s.socket });
    byName.delete(port.name);
  }
  return [...found.values()].sort((a, b) => a.n - b.n);
}

function drawing({ item, node, live, preset, narrow, thumb, slim }: FaceProps): Drawing | undefined {
  const fp = live?.faceplate;
  const override = fp?.override;
  if (thumb || slim || override?.layout || Object.keys(override?.parts ?? {}).length || Object.keys(item.parts ?? {}).length) return;
  if (live && item.device_id && item.device_id !== live.device_id) return;
  if (live && node && node.id !== live.device_id) return;
  if (item.device_id && node && item.device_id !== node.id) return;
  const rackUnit = !narrow && !item.shelf_id && (!item.id || item.height === 1);
  const exact = isGear(preset) ? preset : undefined;
  const chosen = exact?.gear.id || item.gear || fp?.gear;
  if (item.preset && !(chosen === gateway && item.preset === "unifi-udm-pro")) return;
  if (chosen === gateway && item.kind === "router" && (!live || live.kind === "router") && rackUnit && (!override?.model || override.model === gateway)) {
    const positions = gatewayPorts(exact, live);
    if (positions) return { model: "udm", positions };
  }
  if (chosen || !live) return;
  const name = (item.model || node?.model || node?.model_name || "").trim();
  const physical = live.ports.filter(p => p.physical);
  const has = (names: string[]) => physical.length === names.length && names.every(k =>
    physical.some(p => p.name === k && (!p.kind || ["rj45", "ethernet"].includes(p.kind))));
  // DL360p Gen8 shipped with different cages. No suffix means we only
  // know the rear, and only for the four-port copper adapter.
  if (rackUnit && item.kind === "server" && live.kind === "server" &&
      (!override?.model || override.model === "hpe-proliant-dl360p-gen8")) {
    const match = /^(?:HPE?\s+)?(?:ProLiant\s+)?DL360p\s+Gen8(?:\s+\(?(8\s*SFF|8\s*[x×]\s*2\.5["″]?)\)?)?$/i.exec(name);
    const copper = has(["eno1", "eno2", "eno3", "eno4"]);
    if (match && (match[1] || copper)) return { model: "gen8", sff: !!match[1], copper };
  }
  if (override?.model) return;
  if (item.kind === "switch" && rackUnit && (!item.ports || item.ports === 16) && live.kind === "switch" && /^(?:Netgear\s+)?(?:ProSAFE\s+)?JGS516PE$/i.test(name)) {
    const positions = numberedPorts(live, 16);
    if (positions) return { model: "netgear", positions };
  }
  if (item.id && !item.shelf_id) return;
  if (item.kind === "storage" && live.kind === "nas" && /^(?:Synology\s+)?(?:DiskStation\s+)?DS918\+$/i.test(name)
      && has(["eth0", "eth1"])) return { model: "nas" };
  if (item.kind === "router" && live.kind === "router" && /^(?:Freebox (?:Server )?Pop|FBXGW8-R1)$/i.test(name)
      && has(["Port1", "Port2", "Port3"])) return { model: "pop" };
}

/** Millimetres without rack ears. Desk hardware keeps its aspect ratio on a shelf. */
export function chassisSize(props: FaceProps, rear?: boolean) {
  const which = drawing(props);
  if (rear && (which?.model === "udm" || which?.model === "netgear")) return;
  if (rear !== undefined && which?.model === "gen8" && !(rear ? which.copper : which.sff)) return;
  return which && dimensions[which.model];
}

/** Return null for every unknown face, leaving its model and cable keys to RackFace. */
export function detailedChassis(props: FaceProps, rear: boolean): ReactNode | null {
  const which = drawing(props);
  if (!which || (which.model === "gen8" && !(rear ? which.copper : which.sff))) return null;
  const { item, node, live, preset, plugs, selected, onPort, mgmt } = props;
  const stale = !!node?.no_data;
  const rack = item.id > 0;
  // Saved aliases share the same centre as their jack. No second socket or click target.
  const aliases = new Map<string, string[]>();
  if (isGear(preset)) {
    for (const saved of plugs?.keys() ?? []) {
      const key = socketFor(saved, preset.faces, live);
      if (key) aliases.set(key, [...(aliases.get(key) ?? []), saved]);
    }
  }
  const jack = ({ key, port, kind, alias }: Pick<Position, "key" | "port" | "kind" | "alias">, flip = false) => {
    const names = (aliases.get(alias ?? key) ?? []).filter(k => k !== key);
    if (!isGear(preset) && alias && alias !== key && plugs?.has(alias)) names.push(alias);
    const color = names[0] && plugs?.get(names[0]);
    const wire = color && !plugs?.has(key) ? new Map(plugs).set(key, color) : plugs;
    const at = alias && selected === alias ? key : selected;
    const current = stale ? undefined : port;
    const title = key === "bmc" ? tr("{kind} (management port)", { kind: "iLO" }) + (mgmt?.name ? " · " + mgmt.name : "")
      : describe({ slot: 0, number: 0, row: 0, col: 0, label: key, name: port?.name ?? key, kind }, current);
    const selectable = rack || port || (key === "bmc" && node?.bmc);
    const click = onPort && selectable ? () => onPort(key, port?.name) : undefined;
    return <>
      <Jack ctx={{ itemId: item.id, plugs: wire, selected: at, onPort: click }} k={key} kind={kind}
        p={current} title={title} flip={flip} lit={key === "bmc" && mgmt?.on} />
      {rack && names.map(k => <span key={k} className="chassis-alias" data-pk={item.id + ":" + k} />)}
    </>;
  };
  const socket = (key: string) => jack({ key, kind: "rj45", port: live?.ports.find(p => p.name === key && p.physical) });
  const { width, height } = dimensions[which.model];
  // RacksPage leaves 7 px of clearance when placing an item on its shelf.
  const pitch = (props.heightPx + 7) / Math.max(1, item.height);
  const scale = Math.min(props.widthPx / width, props.heightPx / height, rack ? pitch / 44.45 : Infinity);
  const desk = which.model === "nas" || which.model === "pop";
  const size = desk ? { width: width * scale, height: height * scale, marginInline: "auto", top: rack ? props.heightPx - height * scale : 0 } : { width: "100%", height: "100%" };
  let art: ReactNode;
  switch (which.model) {
    case "udm":
    case "netgear":
      if (rear) return null; // native drawing includes the gateway's rear AC and RPS sockets
      art = <NetworkDetail model={which.model} positions={which.positions} rack={rack} stale={stale} socket={jack} />;
      break;
    case "gen8": art = <DL360pDetail rear={rear} socket={socket} />; break;
    case "nas": art = <DiskStation rear={rear} socket={socket} lamp={node && !stale ? lampOf(node) : "off"} />; break;
    case "pop": art = <FreeboxDetail rear={rear} socket={socket} />; break;
  }
  return <span className="chassis-detail" style={size}>
    {art}
    {rack && (desk || which.model === "gen8") && <span className="hw-nics chassis-edge" aria-hidden="true" />}
  </span>;
}
