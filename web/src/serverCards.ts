import type { End, Ports, TopoLink, TopoNode, Topology } from "./api";
import { controllerKind } from "./bmc";
import { speedColor, UNKNOWN_SPEED } from "./cables";
import type { CardDetails } from "./cardDetails";
import type { Plug } from "./front";
import { planFor } from "./faces/catalogue";
import type { Plan } from "./faces/plan";
import { gearOf, isNetwork, socketMap, type GearLibrary, type GearPreset } from "./gear";

export type ServerPanel = {
  controller?: TopoNode;
  artwork?: { plan: Plan; preset: GearPreset; live: Ports; sockets: Map<string, number> };
  jacks: { id: string; label: string; title: string; color: string; management?: boolean }[];
};

// A catalog can identify a dedicated port without a gear socket key.
// Never infer that role from names, a borrowed layout or a host NIC.
function hasManagementJack(data?: Ports): boolean {
  const face = data?.faceplate;
  if (!face) return false;
  const slots = face.groups.flatMap((g) => g.ports);
  if (slots.some((s) => s.socket === "bmc")) return true;
  if (face.gear) return false;
  const management = slots.filter((s) => s.mgmt_only);
  const [jack] = management;
  return management.length === 1 && jack?.kind === "rj45" && !jack.interface && !jack.pinned && !jack.socket;
}

// This is a view of the topology. Keep the original cable IDs and endpoints
// for tracing, editing and returning to the individual device cards.
export function serverCards(t: Topology | null, details: Map<string, CardDetails>, fronts: boolean, faces?: Map<string, Ports>, lib?: GearLibrary) {
  const panels = new Map<string, ServerPanel>();
  const owner = new Map<string, string>();
  if (!t) return { panels, owner };

  const nodes = new Map(t.nodes.map((n) => [n.id, n]));
  const separate = new Set<string>();
  const zone = new Map(t.zones?.flatMap((z) => z.members.map((id) => [id, z.id] as const)));
  for (const n of t.nodes) {
    if (n.kind === "server" && details.get(n.id)?.host) panels.set(n.id, { jacks: [] });
    if (n.wifi_only || nodes.get(n.id) !== n) separate.add(n.id);
    // A second claim on either end makes even a reciprocal pair ambiguous.
    if (n.bmc && nodes.get(n.bmc.device_id)?.bmc_of?.device_id !== n.id) separate.add(n.bmc.device_id);
    const host = n.bmc_of?.device_id;
    // Never hide a controller inside a host that belongs to a different zone.
    if (host && zone.get(host) !== zone.get(n.id)) separate.add(n.id);
    if (host && nodes.get(host)?.bmc?.device_id !== n.id) separate.add(host);
  }
  if (!panels.size) return { panels, owner };
  for (const w of t.wireless) {
    separate.add(w.device_id);
    separate.add(w.ap_id);
  }

  const cables = new Map<string, { link: TopoLink; end: End; peer: End }[]>();
  for (const link of t.links) {
    for (const [end, peer] of [[link.a, link.b], [link.b, link.a]] as const) {
      // Folding a controller directly cabled to its host would lose a link.
      if (end.device_id === peer.device_id || nodes.get(end.device_id)?.bmc?.device_id === peer.device_id) separate.add(end.device_id);
      if (!fronts || end.device_id === peer.device_id) continue;
      if (!panels.has(end.device_id) && !nodes.get(end.device_id)?.bmc_of) continue;
      const list = cables.get(end.device_id) ?? [];
      list.push({ link, end, peer });
      cables.set(end.device_id, list);
    }
  }

  function jacks(id: string, label?: string, dedicated = false) {
    const list = cables.get(id) ?? [];
    list.sort((a, b) => a.end.interface.localeCompare(b.end.interface, undefined, { numeric: true }) || a.link.id.localeCompare(b.link.id));
    // A switch can learn just a MAC. Only a single link on an explicit
    // management socket has an unambiguous destination without a port name.
    return list.filter(({ end }) => end.interface.trim() || (dedicated && list.length === 1)).map(({ link, end, peer }) => {
      const remote = [nodes.get(peer.device_id)?.name, peer.interface || peer.label].filter(Boolean).join(" · ");
      const local = [label, end.interface].filter(Boolean).join(" · ");
      return {
        id: link.id,
        management: !!label,
        label: label ?? end.interface,
        title: remote ? `${local} → ${remote}` : local,
        color: link.status === "down" ? "var(--down)" : !link.no_data && link.speed_mbps ? speedColor(link.speed_mbps) : UNKNOWN_SPEED,
      };
    });
  }

  for (const [id, panel] of panels) {
    panel.jacks = jacks(id);
    const host = nodes.get(id)!;
    const c = host.bmc && nodes.get(host.bmc.device_id);
    if (!c || host.bmc_of || c.bmc || c.bmc_of?.device_id !== id || c.bmc_of.item_id || panels.has(c.id)) continue;
    if (separate.has(id) || separate.has(c.id) || ["ap", "router", "switch", "unmanaged"].includes(c.kind)) continue;
    panel.controller = c;
    owner.set(c.id, id);
    const dedicated = hasManagementJack(faces?.get(id));
    panel.jacks.push(...jacks(c.id, controllerKind(c.bmc_of, c), dedicated));
  }
  if (fronts && faces) for (const [id, panel] of panels) {
    const ports = faces.get(id);
    if (!ports) continue;
    panel.jacks = networkStrip(panel, ports);
    const artwork = lib && ports.device_id === id && serverGear(panel, ports, lib);
    if (artwork) panel.artwork = artwork;
  }
  return { panels, owner };
}

// A port can be idle and still have a known position. Reuse the resolver's
// interface bindings (including user pins) and its dedicated BMC socket.
// An unmatched link stays visible. Never assign a cable by array position.
function networkStrip(panel: ServerPanel, data: Ports): ServerPanel["jacks"] {
  const available = new Map(data.ports.filter((p) => p.physical).map((p) => [p.name, p]));
  const placed = new Set<string>();
  const strip: ServerPanel["jacks"] = [];
  const management = panel.jacks.filter((j) => j.management);
  let bmc = false;
  function place(name: string) {
    const port = available.get(name);
    if (!port || placed.has(name)) return;
    placed.add(name);
    const links = panel.jacks.filter((j) => !j.management && j.label === name);
    if (links.length) strip.push(...links);
    else strip.push({ id: "", label: name, title: port.display || name,
      color: port.oper_up ? (port.speed_mbps ? speedColor(port.speed_mbps) : UNKNOWN_SPEED) : "" });
  }
  for (const group of data.faceplate?.groups ?? []) {
    if (group.type === "console") continue;
    for (const slot of group.ports) {
      if (slot.socket === "bmc" && management.length && !bmc) {
        strip.push(...management);
        bmc = true;
      } else if (slot.interface) place(slot.interface);
    }
  }
  for (const name of available.keys()) place(name);
  // A catalog-only jack has no gear position. Keep it separate after all NICs,
  // including live interfaces that the catalog could not place by name.
  for (const j of panel.jacks) if (j.management ? !bmc : !placed.has(j.label)) strip.push(j);
  // A large host may have many unused NICs. Give its active cables priority.
  return strip.length > 8 ? strip.filter((j) => j.id) : strip;
}

// Only use a rear drawing when the resolver placed every jack. Never guess a
// port by its ordinal: e.g. the four ports may belong to a replaceable NIC.
function serverGear(panel: ServerPanel, live: Ports, lib: GearLibrary): ServerPanel["artwork"] {
  const fp = live.faceplate;
  if (!fp?.gear || fp.override?.layout || !panel.jacks.length || panel.jacks.length > 8) return;
  const preset = gearOf({ gear: fp.gear }, live, lib);
  if (!preset || preset.kind !== "server" || !preset.width) return;
  const plan = planFor(preset, "rear", true);
  if (!plan) return;
  const keys = socketMap(live).socket;
  const holes = plan.holes.filter(h => isNetwork(h.socket));
  const sockets = new Map<string, number>();
  for (const [i, jack] of panel.jacks.entries()) {
    const key = jack.management ? "bmc" : keys.get(jack.label);
    if (!key || sockets.has(key)) return;
    const hole = holes.find(h => h.socket.key === key);
    if (!hole || !!jack.management !== (key === "bmc" || hole.socket.role === "mgmt")) return;
    // A vertical cable would obscure another jack on a stacked expansion card.
    if (holes.some(h => h !== hole && h.x < hole.x + hole.w && hole.x < h.x + h.w)) return;
    sockets.set(key, i);
  }
  return { plan, preset, live, sockets };
}

// Both the drawing and router measure from the card's outer top left. The
// usual strip has a 1px bottom rule. Leave enough height for a 2U chassis.
export function serverGearLayout(panel: ServerPanel, width: number) {
  if (!panel.artwork) return;
  const { plan, sockets } = panel.artwork;
  const scale = Math.min(1, (width - 2) / plan.w, 88 / plan.h);
  // Reserve the bottom label row when the drawing is scaled down.
  const pad = Math.max(0, Math.ceil((.8 - scale) * 20));
  const height = Math.max(44, Math.ceil(plan.h * scale) + 1 + pad);
  const x = (width - plan.w * scale) / 2;
  const y = 1 + (height - 1 - plan.h * scale) / 2;
  const slots: { x: number; y: number }[] = [];
  for (const h of plan.holes) {
    const i = sockets.get(h.socket.key);
    if (i !== undefined) slots[i] = { x: x + (h.x + h.w / 2) * scale, y: y + (h.y + h.h / 2) * scale };
  }
  return { x, y, scale, height, slots };
}

export const JACK_Y = 16;
const inset = 12;

// Keep the physical order, including controllers on the left. The strip
// and cable router share the same layout at every card width.
export function jackLayout(jacks: ServerPanel["jacks"], width: number) {
  if (!jacks.length || jacks.length > 8) return [];
  const room = width - 2 * inset;
  const breaks = jacks.map((jack, i) => i > 0 && !!jack.management !== !!jacks[i - 1]!.management);
  const gaps = breaks.filter(Boolean).length;
  const mgmt = jacks.filter((j) => j.management).length;
  const lan = jacks.length - mgmt;
  // Keep the labels legible on a narrow card, especially iDRAC.
  const spare = Math.max(0, room - 22 * lan - 34 * mgmt);
  const preferred = Math.max(8, (room - 36 * jacks.length) / (gaps || 1));
  const gap = gaps ? Math.min(32, preferred, spare / gaps) : 0;
  const available = room - gap * gaps;
  const pitch = Math.min(40, available / jacks.length);
  const controller = mgmt && lan ? Math.max(pitch, Math.min(34, (available - 22 * lan) / mgmt)) : pitch;
  const network = lan ? (pitch * jacks.length - mgmt * controller) / lan : pitch;
  let left = (width - pitch * jacks.length - gap * gaps) / 2;
  return jacks.map((jack, i) => {
    const before = breaks[i] ? gap : 0;
    const size = jack.management ? controller : network;
    left += before;
    const x = left + size / 2;
    left += size;
    return { x, size, before };
  });
}

export function serverPlug(panel: ServerPanel, links: { id: string }[], w: number, h: number): { top: Plug; bottom: Plug } | undefined {
  const count = panel.jacks.length;
  if (!links.length || !count || count > 8) return;
  const [first, ...others] = links.map((link) => panel.jacks.findIndex((jack) => jack.id === link.id));
  // Keep the cable on the card edge if any socket is missing.
  if (first == null || first < 0 || others.includes(-1)) return;

  const slots = serverGearLayout(panel, w)?.slots ?? jackLayout(panel.jacks, w).map(({ x }) => ({ x, y: JACK_Y }));
  const { x, y } = slots[first]!;
  // Up to four cables fit on either side, outside the guest list.
  const margin = 2 + Math.min(first, count - 1 - first) * 2.5;
  const edge = first < count / 2 ? margin : w - margin;
  const join = 5;
  const more = others.map((i) => {
    const from = slots[i]!;
    return [from, { x: from.x, y: join }, { x, y: join }];
  });
  return {
    top: { edge: x, path: [{ x, y: 0 }, { x, y }], more },
    bottom: { edge, path: [{ x: edge, y: h }, { x: edge, y: join }, { x, y: join }, { x, y }], more },
  };
}
