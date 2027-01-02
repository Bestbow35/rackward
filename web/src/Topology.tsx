import { smallDevice, compactFront } from "./faces/compact";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Background,
  ControlButton,
  Controls,
  MiniMap,
  Panel,
  ReactFlow,
  SelectionMode,
  useNodesState,
  useStore,
  useStoreApi,
  ViewportPortal,
  type NodeChange,
  type NodeTypes,
  type EdgeTypes,
  type ReactFlowInstance,
  type OnNodeDrag,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";

import { api, HttpError, type DeviceDTO, type EventDTO, type Impact, type IncidentDTO, type IPAMReport, type HealthDTO, type MapZone, type Point, type ServiceDTO, type End, type Ports, type Topology as Topo, type TopoNode, type WiFiGroup } from "./api";
import { cardDetails, detailsHeight, type CardDetails } from "./cardDetails";
import { CardEdit, type CardEditor } from "./CardLists";
import { canFront, compactKinds, DeviceNodeView, frontText, kindLabel, statusOf, type DeviceNode, type DeviceNodeData } from "./DeviceNodeView";
import { speedBands, speedColor, UNKNOWN_SPEED } from "./cables";
import { dateLocale, tc, tn, tr } from "./i18n";
import { BundleEdgeView, LinkEdgeView, look, MgmtEdgeView, UsbEdgeView, WifiEdgeView } from "./LinkEdgeView";
import { buildEdges, foldEdge, midText, usbEdges, wifiEdges, type BundleEdge, type BundleEdgeData, type JoinEdge, type LinkEdge, type MapEdge } from "./edges";
import { routeCables, type BundleRoute, type Route } from "./cableRoutes";
import { frontOf, frontRooms, plugInto, HEAD_H, type Front } from "./front";
import { faceOf, fullSize, panelFront, panelPlug, panelRooms, type Face } from "./panelFront";
import { gearLibrary, loadGear, useGear, type GearLibrary } from "./gear";
import { CoveredPorts, FrontDefs } from "./FrontView";
import { folded, foldClients, type Fold } from "./fold";
import { rich } from "./rich";
import { serverCards, serverGearLayout, serverPlug } from "./serverCards";
import { controllerKind } from "./bmc";
import {
  dropRules,
  groupPositions,
  groupSize,
  DEFAULT_GRID,
  GAP_MAX,
  gridPositions,
  keepSide,
  makeRoom,
  nearestFree,
  NODE_H,
  NODE_W,
  PILL,
  placeNew,
  spanOf,
  placeOnAir,
  sideCorner,
  sideOf,
  strayMembers,
  treeLayout,
  wholeGroups,
  wholeWiFiOf,
  type Grid,
  type Side,
  type Space,
} from "./layout";
import { GRID, snap, type Box, type Guide } from "./snap";
import { findsHardware, impactView, onMap, pathToRouter, problemsOf, portTag, problemView, unzoned, unzonedView, uplinks, vlanView, type Mark, type Problem, type View, type VLANView } from "./mapLens";
import { forget, history, neverMade, refuse, remember, undoStep, type Snapshot, type Step } from "./mapUndo";
import { takeTurns, twice, undoInTurn, useDrawn } from "./turns";
import { CableCard, FoldPanel, LensBar, ViewMenu, vlanName } from "./MapTools";
import { summary } from "./ImpactCard";
import { DeviceIcon } from "./DevicePictureView";
import { KindIcon } from "./KindIcon";
import { SidePanel, type WiFiPlace } from "./SidePanel";
import { CableForm, DeviceForm, SuggestionsCard } from "./ManualTools";
import { statusText } from "./status";
import { WifiForm } from "./WifiForm";
import { useStream } from "./useStream";
import { timeAgo } from "./time";
import { Icon } from "./Icons";
import { PortMapMenu } from "./PortMapExport";
import { PageBar } from "./Shell";
import { StartPageButton } from "./StartPageButton";
import { href, navigate, useViewState } from "./route";
import { HANDHELD, PHONE, STACKED, TOUCH, matches, useMedia } from "./usePhone";
import { uiScale } from "./uiSize";
import { useCanEdit } from "./role";

import { avoidZones, fitting, otherFrames, replugged, seat, seated, unseat, zoneAnchor, zoneEdges, zoneFrames, zoneNodeID, zonesOf, zoneTree, zoneUnder } from "./mapZones";
import { ZoneMenu } from "./ZoneField";
import { useMapZones, type HiddenWiFi } from "./useMapZones";
import { ZoneNodeView, type ZoneNode } from "./ZoneNodeView";
import { dateTime } from "./timeFormat";

type MapNode = DeviceNode | ZoneNode;
const isDevice = (n: MapNode): n is DeviceNode => n.type !== "zone";
const nodeTypes: NodeTypes = { device: DeviceNodeView, zone: ZoneNodeView };
const edgeTypes: EdgeTypes = { link: LinkEdgeView, mgmt: MgmtEdgeView, wifi: WifiEdgeView, usb: UsbEdgeView, bundle: BundleEdgeView };

/** What the layout puts near each other: cabled devices, a Wi-Fi device and its access point, a USB device and
 * its machine. */
const joins = (t: Topo) => [
  ...t.links,
  ...t.wireless.map((w) => ({ a: { device_id: w.ap_id }, b: { device_id: w.device_id } })),
  ...(t.attached ?? []).map((u) => ({ a: { device_id: u.host_id }, b: { device_id: u.device_id } })),
];

/** A cell of an access point's Wi-Fi group: a Wi-Fi pill is 35 px tall and 120–200 px wide by its name, so
 * every cell is as wide as the widest pill. Columns then stay put whatever names join or leave. */
/** What the map library says itself: its zoom buttons and the overview. */
const flowLabels = {
  "controls.ariaLabel": tr("Control Panel"),
  "controls.zoomIn.ariaLabel": tr("Zoom In"),
  "controls.zoomOut.ariaLabel": tr("Zoom Out"),
  "minimap.ariaLabel": tr("Mini Map"),
};

/** Where a Wi-Fi group can stand beside its access point. */
const sides = {
  above: { label: tc("side", "Above"), put: tr("Put it above {name}, centred") },
  below: { label: tc("side", "Below"), put: tr("Put it below {name}, centred") },
  left: { label: tc("side", "Left"), put: tr("Put it to the left of {name}, centred") },
  right: { label: tc("side", "Right"), put: tr("Put it to the right of {name}, centred") },
};

const CELL = { w: 200, h: 35 };
const isPill = ({ data: { device, fold } }: DeviceNode) =>
  compactKinds.has(device.kind) || !!device.wifi_only || !!device.bmc_of || !!fold;
/** How far a Wi-Fi group's frame stands off its cells. */
const FRAME_PAD = 8;

/** Positions for the devices shown for their Wi-Fi alone. A device in its access point's Wi-Fi group
 * (decision 0059) is set out in it by name; the others go in a block under their access point, clear of
 * the Wi-Fi groups. `at` and `size` say where every other device is and how big its card is;
 * pinned are the Wi-Fi ones that were dragged. `members` is who is in which access point's Wi-Fi group. */
function onAirPositions(
  t: Topo,
  at: (id: string) => Point | undefined,
  size: (id: string) => { w: number; h: number },
  pinned: Map<string, Point>,
): { pos: Map<string, Point>; members: Map<string, string> } {
  const ap = new Map(t.wireless.map((w) => [w.device_id, w.ap_id]));
  const groups = new Map((t.wifi_groups ?? []).map((c) => [c.ap_id, c]));
  const members = new Map<string, string>();
  const pos = new Map<string, Point>();
  const blocks: { x: number; y: number; w: number; h: number }[] = [];
  const wifi = t.nodes.filter((n) => n.wifi_only);
  for (const c of groups.values()) {
    const base = at(c.ap_id);
    if (!base) continue;
    const mine = wifi.filter((n) => ap.get(n.id) === c.ap_id && !c.out.includes(n.id) && !pinned.has(n.id));
    const ps = groupPositions(mine.map((n) => ({ id: n.id, name: n.name, ...CELL })), gridOf(c), { x: base.x + c.dx, y: base.y + c.dy });
    for (const [id, p] of ps) (pos.set(id, p), members.set(id, c.ap_id));
    if (ps.size > 0) {
      const xs = [...ps.values()].map((p) => p.x);
      const ys = [...ps.values()].map((p) => p.y);
      blocks.push({ x: Math.min(...xs), y: Math.min(...ys), w: Math.max(...xs) - Math.min(...xs) + CELL.w, h: Math.max(...ys) - Math.min(...ys) + CELL.h });
    }
  }
  const air = wifi.filter((n) => !members.has(n.id)).map((n) => ({ id: n.id, ap: ap.get(n.id) ?? "", name: n.name }));
  if (air.length === 0) return { pos, members };
  // The usual card sizes, not the measured ones: those aren't known on the first draw.
  const boxes = new Map(
    t.nodes.filter((n) => !n.wifi_only).map((n) => [n.id, { ...(at(n.id) ?? { x: 0, y: 0 }), ...size(n.id) }]),
  );
  blocks.forEach((b, i) => boxes.set(`group:${i}`, b));
  // Clear of the zones their access point isn't in too: on one of those they would look as if they were.
  const tree = zoneTree(zonesOf(t) ?? []);
  const frames = [...zoneFrames(tree, boxes)];
  const others = (id: string) => frames.filter(([z]) => !tree.contents.get(z)!.includes(id)).map(([, b]) => b);
  for (const [id, p] of placeOnAir(air, boxes, pinned, others)) pos.set(id, p);
  return { pos, members };
}

/** The Wi-Fi devices on an access point that Arrange picks: every one shown for its Wi-Fi alone, except those
 * taken out of its Wi-Fi group. */
function wifiOf(t: Topo, ap: string): string[] {
  const c = t.wifi_groups?.find((x) => x.ap_id === ap);
  const wifi = new Set(t.nodes.filter((n) => n.wifi_only).map((n) => n.id));
  return t.wireless.filter((w) => w.ap_id === ap && wifi.has(w.device_id) && !c?.out.includes(w.device_id)).map((w) => w.device_id);
}

/** A Wi-Fi group's grid in Line up's terms. */
const gridOf = (c: WiFiGroup): Grid => ({ by: c.by, count: c.count, gapX: c.gap_x, gapY: c.gap_y });

/** Tidy up: every Wi-Fi group keeps its grid but goes under its own access point again, at the nearest free
 * spot below it (as the Wi-Fi block does), the busiest first. `at` is where Tidy up put the other devices. */
function groupsUnder(t: Topo, at: Map<string, Point>, box: (id: string) => { w: number; h: number }, fixed: ReadonlyMap<string, MapZone>): WiFiGroup[] {
  const ap = new Map(t.wireless.map((w) => [w.device_id, w.ap_id]));
  const size = (c: WiFiGroup) => t.nodes.filter((n) => n.wifi_only && ap.get(n.id) === c.ap_id && !c.out.includes(n.id)).length;
  const taken: Space[] = t.nodes.filter((n) => !n.wifi_only && at.has(n.id)).map((n) => ({ ...at.get(n.id)!, ...box(n.id) }));
  const moved = new Map<string, WiFiGroup>();
  for (const c of [...(t.wifi_groups ?? [])].sort((a, b) => size(b) - size(a) || a.ap_id.localeCompare(b.ap_id))) {
    const p = at.get(c.ap_id);
    if (!p || fixed.has(c.ap_id)) continue;
    const { w, h } = groupSize(size(c), gridOf(c), CELL);
    const spot = nearestFree({ ...p, ...box(c.ap_id) }, w, h, taken);
    taken.push(spot);
    moved.set(c.ap_id, { ...c, dx: Math.round(spot.x - p.x), dy: Math.round(spot.y - p.y) });
  }
  return (t.wifi_groups ?? []).map((c) => moved.get(c.ap_id) ?? c);
}
const FLASH_MS = 20_000;
const NONE: ReadonlySet<string> = new Set();
const sameSet = (a: ReadonlySet<string>, b: ReadonlySet<string>) => a.size === b.size && [...a].every((x) => b.has(x));

/** How close, in screen pixels, a dragged device snaps into line with another. */
const SNAP_PX = 10;

/** Nodes whose state differs between two fetches: status, presence, guest
 * counts, or one of their links appearing, vanishing or changing state. */
export function changedNodes(a: Topo, b: Topo): string[] {
  const out = new Set<string>();
  const before = new Map(a.nodes.map((n) => [n.id, n]));
  for (const n of b.nodes) {
    const o = before.get(n.id);
    if (!o) continue; // new nodes get placed, not flashed
    if (o.status !== n.status || o.present !== n.present || o.guests?.total !== n.guests?.total || o.guests?.running !== n.guests?.running) {
      out.add(n.id);
    }
  }
  const links = (t: Topo) => new Map(t.links.map((l) => [l.id, l]));
  const la = links(a);
  const lb = links(b);
  for (const [id, l] of lb) {
    if (la.get(id)?.status !== l.status) out.add(l.a.device_id).add(l.b.device_id);
  }
  for (const [id, l] of la) {
    if (!lb.has(id)) out.add(l.a.device_id).add(l.b.device_id);
  }
  // A device that joined an access point, left it or moved to another.
  const radio = (t: Topo) => new Map(t.wireless.map((w) => [w.device_id, w.ap_id]));
  const wa = radio(a);
  const wb = radio(b);
  // Only of devices already on the map: showing every Wi-Fi device isn't a change.
  for (const id of new Set([...wa.keys(), ...wb.keys()])) if (before.has(id) && wa.get(id) !== wb.get(id)) out.add(id);
  // And one that was plugged in over USB, unplugged or moved to another machine.
  const usb = (t: Topo) => new Map((t.attached ?? []).map((u) => [u.device_id, u.host_id]));
  const ua = usb(a);
  const ub = usb(b);
  for (const id of new Set([...ua.keys(), ...ub.keys()])) if (before.has(id) && ua.get(id) !== ub.get(id)) out.add(id);
  return [...out].filter((id) => b.nodes.some((n) => n.id === id));
}

function pref(key: string, fallback: string): string {
  try {
    return localStorage.getItem(key) ?? fallback;
  } catch {
    return fallback;
  }
}
function setPref(key: string, v: string) {
  try {
    localStorage.setItem(key, v);
  } catch {
    /* storage blocked: the choice still holds for this page */
  }
}

/** How picked devices are set out, as last chosen on this browser. */
function savedGrid(): Grid {
  try {
    const g = JSON.parse(pref("rackward.grid", "")) as Partial<Grid>;
    const num = (v: unknown, lo: number, hi: number, d: number) => (typeof v === "number" && v >= lo && v <= hi ? Math.round(v) : d);
    return {
      by: g.by === "rows" || g.by === "columns" ? g.by : DEFAULT_GRID.by,
      count: num(g.count, 1, 99, DEFAULT_GRID.count),
      gapX: num(g.gapX, 0, GAP_MAX, DEFAULT_GRID.gapX),
      gapY: num(g.gapY, 0, GAP_MAX, DEFAULT_GRID.gapY),
    };
  } catch {
    return DEFAULT_GRID;
  }
}

/** Room left around the map for its panels, which are drawn at the UI size: on a phone, the search box above it and the
 * buttons below; else what is over the top of it now (the toolbar, a suggestion, what the map points out). */
function fitOptions(duration: number) {
  const k = uiScale();
  const px = (n: number) => `${Math.round(n * k)}px` as const;
  if (matches(STACKED)) {
    const banner = document.querySelector<HTMLElement>(".zone-trace, .lens")?.offsetHeight ?? 0;
    return { padding: { top: px(banner ? 126 + banner / k : 112), bottom: px(banner ? 120 : 84), left: px(10), right: px(10) }, duration };
  }
  const over = document.querySelector<HTMLElement>(".map-top")?.offsetHeight ?? 46 * k;
  return { padding: { top: `${Math.round(over + 34 * k)}px` as const, bottom: px(64), left: px(40), right: px(40) }, duration };
}

const MIN_ZOOM = 0.1;
const MAX_ZOOM = 2.5;
/** Fit the whole map or a cable's two ends. A front can be wider than its place. */
function fitMap(inst: ReactFlowInstance<MapNode, MapEdge>, duration: number, ends?: string[]): Promise<unknown> {
  const pane = document.querySelector<HTMLElement>(".react-flow");
  const at = inst.getNodes().filter((n) => !n.hidden && (!ends || ends.includes(n.id))).map((n) => {
    const m = inst.getInternalNode(n.id)?.measured;
    if (n.type === "zone") return { l: n.position.x, t: n.position.y, r: n.position.x + n.width!, b: n.position.y + n.height! };
    const x = n.position.x + (n.data.frontX ?? 0);
    return { l: x, t: n.position.y, r: x + (n.data.front?.w ?? m?.width ?? NODE_W), b: n.position.y + (m?.height ?? NODE_H) };
  });
  if (!pane || at.length === 0) return Promise.resolve();
  const p = fitOptions(0).padding;
  const [top, right, bottom, left] = [p.top, p.right, p.bottom, p.left].map((x) => parseFloat(x)) as [number, number, number, number];
  const [l, t, r, b] = [Math.min(...at.map((n) => n.l)), Math.min(...at.map((n) => n.t)), Math.max(...at.map((n) => n.r)), Math.max(...at.map((n) => n.b))];
  const [w, h] = [Math.max(80, pane.clientWidth - left - right), Math.max(80, pane.clientHeight - top - bottom)];
  const zoom = Math.min(ends ? 1.15 : MAX_ZOOM, Math.max(MIN_ZOOM, Math.min(w / (r - l), h / (b - t))));
  return inst.setViewport({ x: left + (w - (r - l) * zoom) / 2 - l * zoom, y: top + (h - (b - t) * zoom) / 2 - t * zoom, zoom }, { duration });
}

/** Below this zoom the cards say only what can be read there: a large name, the state and one fact (decision 0112). */
const FAR = 0.72;
const TINY = 0.55; // and below this one the numbers on a front aren't drawn
const frontKinds = new Set(["router", "switch", "unmanaged"]);

/** The ports of what can be drawn as its hardware. One that looks as before stays the same object, and one that can't be
 * read stays as it was. */
async function readFaces(t: Topo, was: Map<string, Ports>, servers: boolean): Promise<Map<string, Ports>> {
  const ids = t.nodes.filter((n) => (frontKinds.has(n.kind) && canFront(n)) || (servers && n.kind === "server" && n.guests?.total && !n.bmc_of)).map((n) => n.id);
  const read = await Promise.all(ids.map((id) => api.ports(id).catch(() => undefined)));
  if (read.some((p) => p?.faceplate?.drawn)) await loadGear().catch(() => undefined); // their fronts are in it
  return new Map(
    ids.flatMap((id, i) => {
      const old = was.get(id);
      const p = read[i];
      const use = !p || (old && JSON.stringify(old) === JSON.stringify(p)) ? old : p;
      return use ? [[id, use] as const] : [];
    }),
  );
}
const NEAR_AFTER = 130; // ms on a device before it counts: not every one passed on the way
const SLOW = 30; // ms: cables that take longer to lay out aren't laid out again at every step of a drag
const TIP_ROOM = 260; // a cable this long has room for the card with its two ends, clear of the device pointed at
const FACES_WAIT = 1500; // the map doesn't wait longer for them

/** Where the text on a card with a front ends, near or zoomed out: cables from above come down past it. */
const textEnd = (d: DeviceNodeData) => Math.min(d.front!.w - 24, Math.max(72 + (d.device.name || d.device.mgmt_ip || "").length * 8.4, 34 + (d.device.name || "").length * 12, 52 + frontText(d).length * 5.9));

/** A search result, and where it leads. */
interface Hit extends Pick<TopoNode, "id" | "name" | "kind" | "vendor" | "model" | "model_name" | "mgmt_ip"> {
  state: string;
  about: (string | undefined)[];
  where: "map" | "wifi" | "page";
}

/** What the map points out instead of everything (decision 0112). */
type Lens = { kind: "problems"; key: string } | { kind: "impact"; id: string } | { kind: "vlan"; id: number } | { kind: "unzoned"; id?: string; at: number };

/** What the other pages read that the map uses: the cards' lists, the search, the problems. */
interface Inventory {
  devices: DeviceDTO[];
  services: ServiceDTO[];
  health: HealthDTO[];
  incidents: IncidentDTO[];
  missing: string[]; // what couldn't be read just now
}
const EMPTY: Inventory = { devices: [], services: [], health: [], incidents: [], missing: [] };

/** The whole map is too small to read on a phone: open close up on the device
 * with the most cables instead. The fit button still shows everything. */
const PHONE_ZOOM = 0.6;
function openView(inst: ReactFlowInstance<MapNode, MapEdge>, links: ReturnType<typeof joins>) {
  return fitMap(inst, 0).then(() => {
    if (!matches(STACKED) || inst.getZoom() >= PHONE_ZOOM) return;
    const cables = new Map<string, number>();
    for (const l of links) for (const id of [l.a.device_id, l.b.device_id]) cables.set(id, (cables.get(id) ?? 0) + 1);
    const hub = [...cables].sort((a, b) => b[1] - a[1]).map(([id]) => inst.getNode(id)).find((n): n is DeviceNode => !!n && isDevice(n) && !n.hidden);
    if (!hub) return;
    const w = 2 * (hub.data.frontX ?? 0) + (hub.data.front?.w ?? hub.measured?.width ?? 220);
    const h = hub.measured?.height ?? 80;
    void inst.setCenter(hub.position.x + w / 2, hub.position.y + h / 2, { zoom: PHONE_ZOOM });
  });
}

/** What can't be read just now stays as it was read last, and missing names it: the map still draws, and says so. */
async function readInventory(was: Inventory): Promise<Inventory> {
  const [devices, services, health, incidents] = await Promise.allSettled([api.deviceList(), api.services("24h"), api.health(), api.openIncidents()]);
  const missing: string[] = [];
  const got = <T, U>(r: PromiseSettledResult<T>, of: (x: T) => U, old: U, name: string): U => (r.status === "fulfilled" ? of(r.value) : (missing.push(name), old));
  return {
    devices: got(devices, (x) => x, was.devices, "devices"),
    services: got(services, (x) => x.services, was.services, "services"),
    health: got(health, (x) => x.items, was.health, "health"),
    incidents: got(incidents, (x) => x, was.incidents, "alerts"),
    missing,
  };
}

const foldMarks = new WeakMap<object, Map<string, Mark | undefined>>();
/** What the map points out in a fold: how many of its clients. One object per view, so its card isn't drawn anew. */
function foldMark(f: Fold | undefined, view: View | null): Mark | undefined {
  if (!f || !view) return undefined;
  const m = foldMarks.get(view) ?? new Map<string, Mark | undefined>();
  foldMarks.set(view, m);
  if (!m.has(f.id)) {
    const marks = f.ids.flatMap((id) => view.nodes.get(id) ?? []);
    const tone = marks.find((x) => x.tone === "bad")?.tone ?? marks.find((x) => x.tone === "warn")?.tone ?? "on";
    m.set(f.id, marks.length > 0 ? { tone, note: tr("{n} of {all}", { n: marks.length, all: f.ids.length }) } : undefined);
  }
  return m.get(f.id);
}

function round(p: Point): Point {
  return { x: Math.round(p.x), y: Math.round(p.y) };
}

export function Topology({ device, onLoggedOut }: { device?: string; onLoggedOut: () => void }) {
  const [topo, setTopo] = useState<Topo | null>(null);
  // A view-only user (decision 0145) looks around and folds cards; nothing is moved, and what the map saves by itself isn't.
  const edits = useCanEdit();
  const ownCards = useRef(new Map<string, TopoNode["card"]>()); // the cards they folded or listed in full, until the page is left
  const [nodes, setNodes, onNodesChange] = useNodesState<DeviceNode>([]);
  const [selected, openDevice, closeDevice] = useViewState<string | null>("device", null);
  const setSelected = useCallback((id: string | null) => (id === null ? closeDevice() : openDevice(id)), [openDevice, closeDevice]);
  // Everything React Flow has picked: a click, a Shift-drag box, a Ctrl/Cmd-click, or Select mode.
  // It comes from React Flow's own "select" changes (see onChanges), not from the nodes' flags.
  // `selected` is the one whose panel is open.
  const [group, setGroup] = useState<ReadonlySet<string>>(NONE);
  const [events, setEvents] = useState<EventDTO[]>([]);
  const [flash, setFlash] = useState<Map<string, number>>(new Map());
  const [error, setError] = useState("");
  const [version, setVersion] = useState(0);
  const [showPorts, setShowPorts] = useState(() => pref("rackward.ports", "on") !== "off");
  const [feedOpen, setFeedOpen] = useState(() => pref("rackward.feed", "closed") === "open");
  const [legendOpen, setLegendOpen] = useState(() => pref("rackward.legend", "off") !== "off");
  const [showClients, setShowClients] = useState(() => pref("rackward.clients", "on") !== "off");
  // Every device on Wi-Fi, not only those that are on the map anyway.
  const [showWiFi, setShowWiFi] = useState(() => pref("rackward.wifi", "off") === "on");
  const showWiFiRef = useRef(showWiFi);
  const refit = useRef(false); // fit the map once the next answer is drawn
  const [showDetails, setShowDetails] = useState(() => pref("rackward.details", "on") !== "off");
  const [servers, setServers] = useState(() => pref("rackward.servers", "off") === "on");
  const serversRef = useRef(servers);
  const [details, setDetails] = useState<Map<string, CardDetails>>(new Map());
  const detailsRef = useRef(details);
  const [inventory, setInventory] = useState<Inventory>(EMPTY);
  const inventoryRef = useRef(inventory);
  const [square, setSquare] = useState(() => pref("rackward.cables", "square") !== "straight");
  const [bundleCables, setBundleCables] = useState(() => pref("rackward.bundles", "on") !== "off");
  const [overview, setOverview] = useState(() => pref("rackward.overview", "off") === "on");
  const [opened, setOpened] = useState(false); // the first view is set
  const [folding, setFolding] = useState(() => pref("rackward.fold", "on") !== "off");
  // Like the other View choices, folding is local, including for viewers.
  const [collapsed, setCollapsed] = useState(() => new Set(pref("rackward.foldedZones", "").split(",").filter(Boolean)));
  const foldingRef = useRef(folding);
  const [folds, setFolds] = useState<Fold[]>([]);
  const foldsRef = useRef<Fold[]>([]);
  const [dragging, setDragging] = useState(false);
  const [openFold, setOpenFold, closeFold] = useViewState<string | null>("clients", null);
  const [lens, setLens] = useState<Lens | null>(null);
  const [impact, setImpact] = useState<Impact | null>(null);
  const [ipam, setIPAM] = useState<IPAMReport | null>(null);
  // Wi-Fi devices that aren't shown now, for the search; read when it is first used.
  const [hiddenWiFi, setHiddenWiFi] = useState<TopoNode[]>([]);
  const flyNext = useRef(""); // one to go to once it's on the map
  const flying = useRef(""); // the search is on its way to this one: opening its panel moves nothing else
  const [resultAt, setResultAt] = useState(0);
  const [steps, setSteps] = useState(history.length); // what can be undone (mapUndo.ts)
  const [notice, setNotice] = useState<{ text: string; undo: boolean } | null>(null);
  const noticeTimer = useRef(0);
  const mapBox = useRef<HTMLDivElement>(null);
  const [showFronts, setShowFronts] = useState(() => pref("rackward.fronts", "on") !== "off");
  const showFrontsRef = useRef(showFronts);
  showFrontsRef.current = showFronts;
  const [faces, setFaces] = useState<Map<string, Ports>>(new Map());
  const facesRef = useRef(faces);
  const showDetailsRef = useRef(showDetails);
  showDetailsRef.current = showDetails;
  const { lib } = useGear(showFronts);
  const stacks = useMemo(() => serverCards(servers ? topo : null, details, showFronts, faces, lib), [topo, details, servers, showFronts, faces, lib]);
  const stacksRef = useRef(stacks);
  stacksRef.current = stacks;
  // How big a device's card is before it is drawn, the size it was given counted in (decision 0123).
  const sizeOf = useCallback((id: string) => {
    const lists = showDetailsRef.current ? detailsRef.current.get(id) : undefined;
    const panel = stacksRef.current.panels.get(id);
    const card = (lists || panel) && topoRef.current?.nodes.find((n) => n.id === id)?.card;
    const strip = panel?.jacks.length ? serverGearLayout(panel, card?.w ?? NODE_W)?.height ?? 44 : 0;
    const added = strip + (panel?.controller ? 28 : 0);
    const h = NODE_H + detailsHeight(lists, card) + added;
    return { w: card?.w ?? NODE_W, h: panel && card?.h ? Math.min(h, Math.max(card.h, 214)) : h };
  }, []);
  // A model's real front is much taller than a card (decision 0195): what is placed leaves room for it.
  const drawnOf = (id: string) => {
    const of = showFrontsRef.current ? facesRef.current.get(id) : undefined;
    return of && frontKinds.has(of.kind) ? faceOf(of, gearLibrary()) : null;
  };
  const extra = useCallback((id: string) => {
    const face = drawnOf(id);
    return Math.max(sizeOf(id).h, face ? fullSize(face).h : 0) - NODE_H;
  }, [sizeOf]);
  const roomOf = useCallback((id: string) => ({ w: sizeOf(id).w, h: NODE_H + extra(id) }), [sizeOf, extra]);
  // A front, or a card that was made wider, is set out over several columns.
  const span = (id: string) => {
    const of = showFrontsRef.current ? facesRef.current.get(id) : undefined;
    const face = drawnOf(id);
    if (face) return spanOf(fullSize(face).w);
    return of && frontKinds.has(of.kind) && (frontOf(of)?.w ?? 0) > NODE_W + 20 ? 2 : spanOf(sizeOf(id).w);
  };
  // A card with all the room it wants. A real front is wider than the card it replaces, to both sides.
  const fullBox = useCallback((id: string, p: Point): Box => {
    const face = drawnOf(id);
    if (!face) return { ...p, ...roomOf(id) };
    const full = fullSize(face);
    return { ...full, x: Math.round(p.x + (sizeOf(id).w - full.w) / 2), y: p.y };
  }, [roomOf, sizeOf]);
  // Where the Wi-Fi devices of a map are: at their own place, or under their access point.
  const airOf = useCallback((t: Topo, at: (id: string) => Point | undefined): Map<string, { ap: string; box: Box }> => {
    const apOf = new Map(t.wireless.map((w) => [w.device_id, w.ap_id]));
    const pins = new Map(t.nodes.filter((n) => n.wifi_only && n.position && (!n.anchor || n.anchor === apOf.get(n.id))).map((n) => [n.id, n.position!]));
    const { pos } = onAirPositions({ ...t, nodes: folded(t, foldsRef.current).nodes }, at, roomOf, pins);
    return new Map(t.nodes.flatMap((n) => {
      const p = pins.get(n.id) ?? pos.get(n.id), ap = apOf.get(n.id);
      return n.wifi_only && p && ap ? [[n.id, { ap, box: { ...p, ...PILL } }] as const] : [];
    }));
  }, [roomOf]);
  const [query, setQuery] = useState("");
  const [qOpen, setQOpen] = useState(false);
  const [addOpen, setAddOpen] = useState(false);
  const [scan, setScan] = useState<"" | "queued" | "error">("");
  // Scan now runs several cycles in a row: it's over a few seconds after the last one ends.
  const scanTimer = useRef<number>(0);
  const scanning = useRef(false);
  scanning.current = scan === "queued";
  const scanEnds = (ms: number) => {
    window.clearTimeout(scanTimer.current);
    scanTimer.current = window.setTimeout(() => setScan(""), ms);
  };
  const [adding, setAdding] = useState<"" | "device" | "cable" | "wifi">("");
  const phone = useMedia(PHONE);
  const handheld = useMedia(HANDHELD);
  const stacked = useMedia(STACKED);
  const touch = useMedia(TOUCH);
  // With a finger, a swipe that starts on a device would drag it and save that,
  // so devices stay put until "Move devices" is switched on.
  const [moving, setMoving] = useState(false);
  // Select mode (the Select button): a click picks or drops a device, a drag on the empty map draws a box
  // (a finger still pans), and Line up appears. Shift-drag, Shift-click and Ctrl-click work without it.
  const [picking, setPicking] = useState(false);
  const pickingRef = useRef(false);
  pickingRef.current = picking;
  const flowStore = useStoreApi();
  const far = useStore((s) => s.transform[2] < FAR);
  const tiny = useStore((s) => s.transform[2] < TINY);
  // How picked devices are set out (rows or columns, how many, the gaps), and, once Line up has been
  // pressed, where they stood before: changing the settings then sets them out again from there, live.
  const [grid, setGrid] = useState<Grid>(savedGrid);
  // `unplaced`: Wi-Fi devices that had no place of their own before Line up; Undo lets them follow their access
  // point again.
  const [lined, setLined] = useState<{ ids: string[]; from: Map<string, Point>; unplaced?: string[] } | null>(null);
  // An access point's Wi-Fi group being arranged (decisions 0059, 0062): the picks are exactly its Wi-Fi devices,
  // from Arrange Wi-Fi devices on its panel or picked by hand. Line up then makes them its Wi-Fi group.
  const [arranging, setArranging] = useState<string | null>(null);
  // How arranging started: Arrange Wi-Fi devices / Edit Wi-Fi group on the access point's panel ("button"): a click
  // elsewhere finishes it; or its devices picked in Select mode ("picks"): Select goes on as usual (decision 0062).
  const [arrangedBy, setArrangedBy] = useState<"button" | "picks">("button");
  const editing = !!arranging && arrangedBy === "button";
  const saved = !!arranging && !!topo?.wifi_groups?.some((c) => c.ap_id === arranging);
  // Access points with a Wi-Fi group being dragged now: their groups' frames show while they move.
  const [movingAPs, setMovingAPs] = useState<string[]>([]);
  // How far the frame of the Wi-Fi group being arranged has been dragged so far (it moves with the pointer).
  const [shift, setShift] = useState<{ ap: string; dx: number; dy: number } | null>(null);
  const arrangingRef = useRef<string | null>(null);
  arrangingRef.current = arranging;
  const arrangeIds = useRef<string[]>([]);
  const startArrange = useRef<string | null>(null); // picked once the map has its Wi-Fi devices
  // Who is in which access point's Wi-Fi group, as last placed: a drag of one asks before taking it out.
  const members = useRef<Map<string, string>>(new Map());
  const groupTimer = useRef(0);
  // Who joined or left the access point while its devices are being arranged (a refresh): said in the bar
  // for a moment, so a device sliding into place has a reason.
  const [arrangeNote, setArrangeNote] = useState("");
  const noteTimer = useRef(0);
  const withWiFi = useRef(false); // the map on screen has every Wi-Fi device
  const prevNames = useRef<Map<string, string>>(new Map()); // the last map's device names
  const saveTimer = useRef(0);
  // Saves in flight or about to start: a refresh of the map waits for them, or it would put the old places back for a moment.
  const writes = useRef(0);
  const loadAgain = useRef(0);
  const loadRef = useRef<(() => Promise<void>) | null>(null);
  // The Line up settings take room: open on a screen with plenty, folded away on a phone until asked for.
  const [arrangeOpen, setArrangeOpen] = useState(() => !window.matchMedia(PHONE).matches);
  // In Select mode, or with Shift, a click on a device adds it to the picked ones (or drops it), as Ctrl-click does: React
  // Flow is told so just for that click. Grabbing a device that isn't picked starts a new pick of that one, and moves only it.
  const clickAdds = (e: React.MouseEvent) => {
    // Editing a Wi-Fi group, a click on a device finishes it and opens that device (onNodeClick), it doesn't pick.
    if (!(picking || e.shiftKey) || editing || !(e.target instanceof Element) || !e.target.closest(".react-flow__node")) return;
    flowStore.setState({ multiSelectionActive: true });
    window.setTimeout(() => flowStore.setState({ multiSelectionActive: false }), 0);
  };
  // The cable whose card shows: the one under the pointer, else the one last
  // clicked or tapped (a phone has no pointer to rest on it).
  const [hovered, setHovered] = useState<string | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
  // The device the pointer rests on: its cables light up, the rest steps back (decision 0130).
  const [near, setNear] = useState<string | null>(null);
  const nearTimer = useRef(0);
  const pointAt = (id: string | null) => {
    window.clearTimeout(nearTimer.current);
    if (id && !window.matchMedia("(hover: hover)").matches) return; // a tap opens it
    nearTimer.current = window.setTimeout(() => setNear(id), id ? NEAR_AFTER : 40);
  };
  // A cable counts after the same moment: the pointer crosses many on its way, and each one redraws the map.
  const cableTimer = useRef(0);
  const pointAtCable = (id: string | null) => {
    window.clearTimeout(cableTimer.current);
    if (id) cableTimer.current = window.setTimeout(() => setHovered(id), NEAR_AFTER);
    else setHovered(null);
  };
  const [guides, setGuides] = useState<{ lines: Guide[]; px: number }>({ lines: [], px: 1 });
  // Set while a device is being dragged: where each one was snapped to.
  const drag = useRef<Map<string, Point> | null>(null);
  // While dragging in Select mode: each Wi-Fi device's place relative to its access point, so that it
  // goes where the access point goes.
  const follow = useRef<Map<string, { ap: string; dx: number; dy: number }>>(new Map());
  const [, tick] = useState(0);
  const rf = useRef<ReactFlowInstance<MapNode, MapEdge> | null>(null);
  const fitted = useRef(false);
  const topoRef = useRef<Topo | null>(null);
  const nodesRef = useRef<DeviceNode[]>([]);
  nodesRef.current = nodes;

  const handleAuthError = useCallback(
    (e: unknown) => {
      if (e instanceof HttpError && e.status === 401) onLoggedOut();
      else setError(e instanceof Error ? e.message : String(e));
    },
    [onLoggedOut],
  );

  // The map's own copy of an access point's Wi-Fi group, kept in step with what was just saved (or removed),
  // so the bar and Arrange opened again show it before the next refresh does.
  const groupHere = useCallback((ap: string, c: Omit<WiFiGroup, "ap_id" | "out"> | null) => {
    const t = topoRef.current;
    if (!t) return;
    const was = t.wifi_groups?.find((x) => x.ap_id === ap);
    const rest = (t.wifi_groups ?? []).filter((x) => x.ap_id !== ap);
    const next = { ...t, wifi_groups: c ? [...rest, { ...c, ap_id: ap, out: was?.out ?? [] }] : rest };
    topoRef.current = next;
    setTopo(next);
  }, []);
  // The same for who is taken out of it: kept in step with what was just saved.
  const outHere = useCallback((ap: string, ids: string[], out: boolean) => {
    const t = topoRef.current;
    if (!t) return;
    const next = {
      ...t,
      wifi_groups: (t.wifi_groups ?? []).map((c) =>
        c.ap_id !== ap ? c : { ...c, out: out ? [...new Set([...c.out, ...ids])] : c.out.filter((id) => !ids.includes(id)) },
      ),
    };
    if (out) ids.forEach((id) => members.current.delete(id));
    topoRef.current = next;
    setTopo(next);
  }, []);

  // A Wi-Fi device that is saved is pinned: its access point is saved with it, so that when it joins
  // another one the pin is dropped and it's placed under the new one (see load).
  const zoneWrites = useRef(Promise.resolve());
  // A client that follows its switch is saved with the zone it has its place in, for the same reason (decision 0205).
  const savePositions = useCallback(
    (ps: Map<string, Point>, zones?: MapZone[], clear: string[] = [], who?: Pick<Topo, "no_zone" | "no_room">): Promise<void> => {
      if (ps.size === 0 && !zones) return Promise.resolve();
      // A fold's card stands where one of its clients is saved.
      ps = new Map([...ps].map(([id, p]) => [foldsRef.current.find((f) => f.id === id)?.at ?? id, p]));
      const t = topoRef.current;
      const ap = new Map(t?.wireless.map((w) => [w.device_id, w.ap_id]));
      const wifi = new Set(t?.nodes.filter((n) => n.wifi_only).map((n) => n.id));
      const next = t && { ...t, zones: zones ?? t.zones, ...who };
      const follows = next ? seated(next) : new Map<string, string>();
      const anchorOf = (id: string) => (wifi.has(id) ? ap.get(id) : follows.get(id) ?? t?.zone_positions?.[id]?.anchor);
      // With an edit of the zones others can start or stop following, where they stand.
      if (t && zones) for (const n of t.nodes)
        if (n.position && !n.wifi_only && !ps.has(n.id) && !clear.includes(n.id) && zoneAnchor(n, t.zones) !== follows.get(n.id)) ps.set(n.id, n.position);
      // The map's own copy knows them too, before the next refresh does (undo reads it).
      if (t) {
        const nodes = t.nodes.map((n) => {
          if (clear.includes(n.id)) return { ...n, position: null };
          if (!ps.has(n.id)) return n;
          return { ...n, position: round(ps.get(n.id)!), anchor: anchorOf(n.id) };
        });
        const absent = { ...t.zone_positions };
        for (const [id, p] of ps) if (Object.hasOwn(absent, id)) absent[id] = { ...absent[id], ...round(p) };
        topoRef.current = { ...next!, nodes, zone_positions: absent };
      }
      if (!edits) return Promise.resolve();
      const positions = [...ps].map(([device_id, p]) => ({ device_id, ...round(p), anchor: anchorOf(device_id) }));
      if (!zones) return api.saveLayout(positions).then(() => undefined).catch(handleAuthError);
      // A quick second edit must land after the first, including its moved cards.
      const saved = zoneWrites.current.then(() => api.saveLayout(positions, clear, [], zones, who?.no_zone)).then(() => undefined);
      zoneWrites.current = saved.catch(() => undefined);
      return saved;
    },
    [handleAuthError, edits],
  );
  // A viewer's browser saves no places. Where it put the clients that came to a zone by their cable, until the server has another place for them.
  const given = useRef(new Map<string, { zone: string; from: Point | null | undefined; to: Point }>());
  const savedZones = useRef<Pick<Topo, "zones" | "no_zone">>({}); // as the server has them
  /** Shows zones and places at once, and saves them. When that is refused, the map has what it had before this rejects,
   * also when it can't be read again. `followers` move along without being saved. */
  const saveLayout = async (moved: Map<string, Point>, zones: MapZone[] | undefined, clear: string[] = [], followers?: Map<string, Point>, who?: Pick<Topo, "no_zone" | "no_room">) => {
    const was = topoRef.current!;
    const stood = new Map(nodesRef.current.map((n) => [n.id, n.position]));
    const to = (id: string) => moved.get(id) ?? followers?.get(id);
    setNodes((ns) => ns.map((n) => (to(n.id) ? { ...n, position: to(n.id)! } : n)));
    writes.current++;
    const saving = savePositions(moved, zones, clear, who);
    const made = topoRef.current!;
    setTopo(made);
    try {
      await saving;
      if (zones) savedZones.current = { zones, no_zone: made.no_zone };
    } catch (e) {
      topoRef.current = refuse(topoRef.current!, made, was, savedZones.current);
      setTopo(topoRef.current);
      setNodes((ns) => ns.map((n) => (to(n.id) && n.position === to(n.id) ? { ...n, position: stood.get(n.id) ?? n.position } : n)));
      throw e;
    } finally {
      writes.current--;
    }
  };
  // Changes of zones and Undo take turns: each works from what is saved, not from one before it that was refused.
  const allDrawn = useDrawn();
  const topoShown = useRef(topo);
  topoShown.current = topo;
  const later = useRef<Step | undefined>(undefined); // what was changed without a turn after the last edit that takes one
  const inTurn = useRef(takeTurns(async () => {
    setTopo(topoRef.current);
    // The map can have been left in the meantime. What it showed last is good, unless it changed since.
    return (await allDrawn()) || topoShown.current?.zones === topoRef.current?.zones;
  })).current;

  const takeInventory = useCallback((t: Topo, read: Inventory) => {
    const lists = cardDetails(t.nodes, read.devices, read.services, read.health, serversRef.current);
    stacksRef.current = serverCards(serversRef.current ? t : null, lists, showFrontsRef.current, facesRef.current, gearLibrary());
    detailsRef.current = lists;
    setDetails(lists);
    inventoryRef.current = read;
    setInventory(read);
  }, []);

  // Fetch the map and merge it into React Flow state. Saved positions win;
  // nodes without one are placed automatically and the placement is saved,
  // so the layout never jumps on refresh.
  const load = useCallback(async () => {
    if (drag.current || writes.current > 0) {
      window.clearTimeout(loadAgain.current);
      loadAgain.current = window.setTimeout(() => void loadRef.current?.(), 400);
      return;
    }
    const editsAtStart = zoneWrites.current;
    let t: Topo;
    const asked = showWiFiRef.current;
    try {
      t = await api.topology(asked);
    } catch (e) {
      handleAuthError(e);
      return;
    }
    if (ownCards.current.size > 0) t = { ...t, nodes: t.nodes.map((n) => (ownCards.current.has(n.id) ? { ...n, card: ownCards.current.get(n.id) } : n)) };
    setError("");
    // A Wi-Fi device with a place of its own is out of its access point's Wi-Fi group (decision 0062): one
    // not listed as taken out (a Line up before 0062) is recorded so, for its panel to say so and offer Add back.
    {
      const apOf = new Map(t.wireless.map((w) => [w.device_id, w.ap_id]));
      const pinned = t.nodes.filter((n) => n.wifi_only && n.position && apOf.has(n.id) && (!n.anchor || n.anchor === apOf.get(n.id)));
      const strays = strayMembers(pinned.map((n) => ({ id: n.id, ap: apOf.get(n.id)! })), t.wifi_groups ?? []);
      if (strays.length > 0) {
        t = { ...t, wifi_groups: (t.wifi_groups ?? []).map((c) => ({ ...c, out: [...c.out, ...(strays.find((s) => s.ap === c.ap_id)?.ids ?? [])] })) };
        if (edits) for (const s of strays) for (const id of s.ids) void api.setWiFiGroupOut(s.ap, id, true).catch(handleAuthError);
      }
    }
    const reading = showFrontsRef.current ? readFaces(t, facesRef.current, serversRef.current).then((f) => ((facesRef.current = f), setFaces(f))) : undefined;
    // Clients that came to a zone by their cable since they got their place, or left one (decision 0205). Those that came
    // must not land on a Wi-Fi device that isn't shown. If those can't be read they stay out of the zone until the next time.
    const { joined, left } = replugged(t);
    const saved = new Map(t.nodes.map((n) => [n.id, n.position]));
    for (const [id, s] of given.current) {
      const was = saved.get(id);
      if (joined.get(id) === s.zone && was?.x === s.from?.x && was?.y === s.from?.y) joined.delete(id);
      else given.current.delete(id);
    }
    const all = joined.size > 0 && !asked && t.wifi_more ? await api.topology(true).catch(() => undefined) : t;
    const unsure = all ? [] : t.nodes.filter((n) => n.position && joined.has(n.id)).map((n) => n.id);
    const [read] = await Promise.all([readInventory(inventoryRef.current), reading && Promise.race([reading, new Promise((r) => setTimeout(r, FACES_WAIT))])]);
    if (editsAtStart !== zoneWrites.current || writes.current > 0 || drag.current) {
      window.clearTimeout(loadAgain.current);
      loadAgain.current = window.setTimeout(() => void loadRef.current?.(), 400);
      return;
    }
    takeInventory(t, read);
    const prev = topoRef.current;
    if (prev) {
      // Flash what visibly changed since the last fetch. This also covers
      // events about things that aren't nodes (a guest → its host).
      const changed = changedNodes(prev, t);
      if (changed.length > 0) {
        const until = Date.now() + FLASH_MS;
        setFlash((f) => new Map([...f, ...changed.map((id) => [id, until] as [string, number])]));
      }
    }
    if (topoRef.current) prevNames.current = new Map(topoRef.current.nodes.map((n) => [n.id, n.name]));
    topoRef.current = t;
    savedZones.current = t;
    withWiFi.current = asked;
    const cur = new Map(nodesRef.current.map((n) => [n.id, n]));
    // Devices shown for their Wi-Fi alone are arranged apart: they take no
    // room in the layout and their places aren't saved.
    // Those with a problem of their own stay on the map; a source that stopped answering is no reason to unfold.
    const troubled = problemsOf(t, read.incidents, read.devices, read.services, read.health).filter((p) => !p.source);
    // Those that came and find no room stay out of their zone, and can be in a fold.
    const { zoned, fs, drawn, base, placed, places, out } = fitting((out) => {
      t.no_room = Object.fromEntries([...joined].filter(([id]) => out.has(id)));
      const come = new Map([...joined].filter(([id]) => !out.has(id)));
      const zoned = zonesOf(t);
      const separate = new Set([...(zoned ?? []).flatMap((z) => z.members), ...troubled.flatMap((p) => p.nodes)]);
      // A device assigned to a zone needs its own card and position.
      const fs = foldingRef.current ? foldClients(t, separate) : [];
      foldsRef.current = fs;
      const drawn = folded(t, fs);
      const base = drawn.nodes.filter((n) => !n.wifi_only);
      // A fold stays where it is when the one whose place it has leaves it.
      const were = fs.length && come.size ? foldClients(t, new Set([...separate].filter((id) => !come.has(id)))) : [];
      const held = new Map(were.map((f) => [f.id, t.nodes.find((n) => n.id === f.at)?.position]));
      const placed = new Map<string, Point>();
      for (const n of base) {
        const p = given.current.get(n.id)?.to ?? held.get(n.id) ?? n.position ?? cur.get(n.id)?.position;
        if (p && !left.has(n.id)) placed.set(n.id, p); // one that left goes to its new switch
      }
      const made = { zoned, fs, drawn, base, placed, places: new Map<string, Point | null>() };
      if (!zoned || !come.size) return made;
      const small = { w: NODE_W, h: PILL.h };
      const pills = new Set(base.filter((n) => compactKinds.has(n.kind) || n.bmc_of || fs.some((f) => f.id === n.id)).map((n) => n.id));
      const at = new Map([...placed].filter(([id]) => !stacksRef.current.owner.has(id)).map(([id, p]) => [id, pills.has(id) ? { ...p, ...small } : fullBox(id, p)]));
      const aps = new Map<string, string>();
      for (const [id, { ap, box }] of airOf(all ?? t, (id) => placed.get(id))) (at.set(id, box), aps.set(id, ap));
      return { ...made, places: seat(zoned, unseat(zoned, come, at, aps, (id) => cur.has(id)), at, () => small, aps) };
    }, unsure);
    for (const [id, p] of places) placed.set(id, p);
    for (const id of out) joined.delete(id);
    const cardOf = new Map(fs.map((f) => [f.id, f]));
    setFolds(fs);
    setTopo(t);
    setVersion((v) => v + 1);
    const here = new Set(base.map((n) => n.id));
    const fresh = placeNew(base, [...joins(t), ...drawn.joins].filter((j) => here.has(j.a.device_id) && here.has(j.b.device_id)), placed, extra, span, (id) => sizeOf(id).w);
    avoidZones(fresh, zoned, placed, roomOf);
    for (const [id, zone] of joined) {
      const to = placed.get(id);
      if (!to) continue;
      fresh.set(id, to);
      for (const { before } of history) if (before.at.has(id)) before.at.set(id, to); // an older step to undo doesn't take it back out
      if (!edits) given.current.set(id, { zone, from: saved.get(id), to });
    }
    // Folded clients whose place left with one of them (it joined a zone) keep it: saved as another's from now on.
    for (const f of fs) {
      const p = placed.get(f.id), was = base.find((n) => n.id === f.id)!.position;
      if (p && (p.x !== was?.x || p.y !== was.y)) fresh.set(f.id, p);
    }
    savePositions(fresh);
    // A pinned Wi-Fi device whose access point has changed since it was put there is let go: it is
    // placed under the new one. One pinned before the access point was recorded is recorded now.
    const apOf = new Map(t.wireless.map((w) => [w.device_id, w.ap_id]));
    const pinned = t.nodes.filter((n) => n.wifi_only && n.position && apOf.has(n.id));
    const let_go = new Set(pinned.filter((n) => n.anchor && n.anchor !== apOf.get(n.id)).map((n) => n.id));
    if (edits && let_go.size > 0) void api.saveLayout([], [...let_go]).catch(handleAuthError);
    savePositions(new Map(pinned.filter((n) => !n.anchor).map((n) => [n.id, n.position!])));
    const dragged = new Map(t.nodes.filter((n) => n.wifi_only && n.position && !let_go.has(n.id)).map((n) => [n.id, n.position!]));
    const { pos: air, members: inside } = onAirPositions({ ...t, nodes: drawn.nodes }, (id) => placed.get(id) ?? fresh.get(id), roomOf, dragged);
    members.current = inside;
    setNodes(
      drawn.nodes.map((d) => ({
        id: d.id,
        type: "device" as const,
        // One that was dragged stays where it was put.
        position: (d.wifi_only ? ((let_go.has(d.id) ? undefined : d.position) ?? air.get(d.id)) : (placed.get(d.id) ?? fresh.get(d.id))) ?? { x: 0, y: 0 },
        measured: cur.get(d.id)?.measured,
        data: { device: d, flash: false, fold: cardOf.get(d.id) },
      })),
    );
    if (refit.current) {
      refit.current = false;
      setTimeout(() => void (rf.current && fitMap(rf.current, 300)), 80);
    }
    if (!fitted.current) {
      fitted.current = true;
      // Once every card has its size: a map fitted before that is fitted to the wrong one.
      const open = (tries: number) => {
        const inst = rf.current;
        const ready = inst && nodesRef.current.every((n) => n.measured?.width || inst.getInternalNode(n.id)?.measured.width || inst.getNode(n.id)?.hidden);
        if (ready || tries > 40) return void (inst && openView(inst, joins(t)).then(() => setOpened(true)));
        setTimeout(() => open(tries + 1), 50);
      };
      setTimeout(() => open(0), 60);
    }
  }, [handleAuthError, savePositions, setNodes, takeInventory, extra, sizeOf, roomOf, fullBox, airOf, edits]);

  loadRef.current = load;

  // Coalesce bursts (events + cycle arrive together) into one refetch.
  const pending = useRef<number | undefined>(undefined);
  const reload = useCallback(() => {
    window.clearTimeout(pending.current);
    pending.current = window.setTimeout(() => void load(), 250);
  }, [load]);

  // A check or an alert changed: only what the cards and the problems read, not the map itself.
  const pendingRead = useRef<number | undefined>(undefined);
  const reread = useCallback(() => {
    window.clearTimeout(pendingRead.current);
    pendingRead.current = window.setTimeout(async () => {
      const read = await readInventory(inventoryRef.current);
      if (topoRef.current) takeInventory(topoRef.current, read);
    }, 500);
  }, [takeInventory]);

  useEffect(() => {
    void load();
    api
      .events(40)
      .then((r) => setEvents(r.events))
      .catch(handleAuthError);
    const iv = window.setInterval(() => tick((x) => x + 1), 30_000);
    return () => window.clearInterval(iv);
  }, [load, handleAuthError]);

  const stream = useStream({
    onEvents: (evs) => {
      setEvents((old) => {
        const ids = new Set(old.map((e) => e.id));
        return [...[...evs].reverse().filter((e) => !ids.has(e.id)), ...old].slice(0, 200);
      });
      const until = Date.now() + FLASH_MS;
      setFlash((f) => {
        const next = new Map(f);
        for (const e of evs) {
          if (e.device_id) next.set(e.device_id, until);
          const l = topoRef.current?.links.find((x) => x.id === e.link_id);
          if (l) {
            next.set(l.a.device_id, until);
            next.set(l.b.device_id, until);
          }
        }
        return next;
      });
      reload();
    },
    onCycle: () => {
      reload();
      if (scanning.current) scanEnds(4000);
    },
    onChecks: reread,
    onAlerts: reread,
    onError: () => {
      api
        .session()
        .then((s) => !s.authenticated && onLoggedOut())
        .catch(() => undefined);
    },
  });

  // Expire flashes.
  useEffect(() => {
    if (flash.size === 0) return;
    const next = Math.min(...flash.values()) - Date.now();
    const t = window.setTimeout(() => {
      const now = Date.now();
      setFlash((f) => new Map([...f].filter(([, u]) => u > now)));
    }, Math.max(0, next) + 50);
    return () => window.clearTimeout(t);
  }, [flash]);

  // Per device: how many cables, and its fastest link that is up.
  const linkStats = useMemo(() => {
    const m = new Map<string, { cables: number; top: number }>();
    for (const l of topo?.links ?? [])
      for (const end of [l.a, l.b]) {
        const id = stacks.owner.get(end.device_id) ?? end.device_id;
        const x = m.get(id) ?? { cables: 0, top: 0 };
        x.cables++;
        if (l.status === "up") x.top = Math.max(x.top, l.speed_mbps ?? 0);
        m.set(id, x);
      }
    return m;
  }, [topo, stacks]);
  const q = query.trim().toLowerCase();
  const deviceOf = useMemo(() => new Map(inventory.devices.map((d) => [d.id, d])), [inventory]);
  // What runs on a device that the search matches, by name, address or MAC ("plex" finds its NAS).
  const guestHits = useMemo(() => {
    const m = new Map<string, string>();
    if (!q || !topo) return m;
    const at = onMap(topo.nodes, inventory.devices);
    for (const d of inventory.devices) {
      if (!d.present || !d.parent_id) continue;
      if (![d.name, d.mgmt_ip].some((x) => x?.toLowerCase().includes(q)) && !findsHardware(q, d)) continue;
      const host = at(d.id);
      if (host && host !== d.id && !m.has(host)) m.set(host, d.name);
    }
    return m;
  }, [q, topo, inventory]);
  const runs = useCallback(
    (id: string) => details.get(id)?.services.find((s) => s.name.toLowerCase().includes(q))?.name ?? guestHits.get(id),
    [details, q, guestHits],
  );
  const hardware = useCallback((id: string) => findsHardware(q, deviceOf.get(id)), [q, deviceOf]);
  const matches = useMemo(
    () =>
      q
        ? (topo?.nodes ?? [])
            .filter((n) => [n.name, n.mgmt_ip, n.model_name, n.model, n.vendor].some((x) => x?.toLowerCase().includes(q)) || runs(n.id) || hardware(n.id))
            .sort((a, b) => Number(compactKinds.has(a.kind)) - Number(compactKinds.has(b.kind)) || a.name.localeCompare(b.name))
        : [],
    [q, topo, runs, hardware],
  );
  // A folded client or management controller is found on the card that contains it.
  const stand = useMemo(() => {
    const m = new Map(folds.flatMap((f) => f.ids.map((id) => [id, f.id] as const)));
    return (id: string) => stacks.owner.get(id) ?? m.get(id) ?? id;
  }, [folds, stacks]);
  const matchIds = useMemo(() => new Set(matches.map((n) => stand(n.id))), [matches, stand]);
  // What the search offers: devices on the map, then Wi-Fi devices that aren't shown, then the rest of the inventory.
  const hits = useMemo((): Hit[] => {
    if (!q || !topo) return [];
    const at = onMap([...topo.nodes, ...hiddenWiFi], inventory.devices);
    const finds = (n: { id: string; name: string; mgmt_ip?: string }) => [n.name, n.mgmt_ip].some((x) => x?.toLowerCase().includes(q)) || !!hardware(n.id);
    const here = new Set(topo.nodes.map((n) => n.id));
    return [
      ...matches.map((n) => ({ ...n, state: statusOf(n), about: [n.mgmt_ip, runs(n.id) && tr("runs {what}", { what: runs(n.id) ?? "" }), hardware(n.id)], where: "map" as const })),
      ...hiddenWiFi.filter((n) => !here.has(n.id) && finds(n)).map((n) => ({ ...n, state: statusOf(n), about: [n.mgmt_ip, hardware(n.id), tr("on Wi-Fi, not shown now")], where: "wifi" as const })),
      ...inventory.devices
        .filter((d) => d.present && !at(d.id) && finds(d))
        .map((d) => ({ id: d.id, name: d.name, kind: d.kind, mgmt_ip: d.mgmt_ip, state: d.status, about: [d.mgmt_ip, hardware(d.id), tr("not on the map")], where: "page" as const })),
    ].slice(0, 40);
  }, [q, topo, matches, hiddenWiFi, inventory, runs, hardware]);
  useEffect(() => setResultAt(0), [q]);
  const onWiFi = useMemo(() => new Map((topo?.wireless ?? []).map((w) => [w.device_id, w])), [topo]);
  // A machine with something on USB stays when the clients are hidden: its line would go with it.
  const usbHosts = useMemo(() => new Set(topo?.attached?.map((u) => u.host_id)), [topo]);

  const problems = useMemo(
    () => (topo ? problemsOf(topo, inventory.incidents, inventory.devices, inventory.services, inventory.health) : []),
    [topo, inventory],
  );
  const problemOn = useMemo(() => new Map(problems.filter((p) => p.links.length === 0).map((p) => [p.key, p])), [problems]);
  const downs = problems.filter((p) => p.level === "down").length;
  const loose = useMemo(() => (topo ? unzoned(topo, stacks.owner) : []), [topo, stacks]);
  // What the map points out: the devices and cables that stand out, the rest is faded.
  const view = useMemo((): View | VLANView | null => {
    if (!lens || !topo) return null;
    if (lens.kind === "problems") return problemView(problems);
    if (lens.kind === "unzoned") return unzonedView(loose);
    if (lens.kind === "vlan") return ipam && vlanView(ipam, lens.id, topo, inventory.devices);
    return impact && impactView(impact, lens.id, topo, inventory.devices);
  }, [lens, topo, problems, impact, ipam, inventory, loose]);
  // Else the device that is open: its way to the router and what it is joined to (decision 0112).
  const trace = useMemo(() => {
    if (!selected || !topo || lens || !topo.nodes.some((n) => n.id === selected)) return null;
    const { path, near } = pathToRouter(selected, topo.nodes, joins(topo));
    return { path: path.map(stand), stay: new Set([...path, ...near].map(stand)) };
  }, [selected, topo, lens, stand]);
  const open = selected && stand(selected);
  const plugs = useMemo(() => {
    const names = new Map(topo?.nodes.map((n) => [n.id, n.name || n.mgmt_ip || tr("a device")]));
    return new Map([...uplinks(topo?.nodes ?? [], topo?.links ?? [])].flatMap(([id, u]) => {
      const tag = portTag(u.ports);
      return tag ? [[id, { tag, on: u.on, whole: u.ports.length === 1 && !tag.endsWith("…"), title: tr("Plugged into {device}, {ports}", { device: names.get(u.on) ?? "", ports: u.ports.filter(Boolean).join(` ${tr("and")} `) }) }] as const] : [];
    }));
  }, [topo]);
  // Routers and switches as the hardware they are (decision 0120): each as wide as the room beside it allows. Worked out
  // again when a drag ends, not during it.
  const lastFronts = useRef(new Map<string, { of: Ports; w: number; h?: number; lib: GearLibrary; front: Front; x: number }>());
  const fronts = useMemo(() => {
    if (dragging) return lastFronts.current;
    const next: typeof lastFronts.current = new Map();
    if (showFronts) {
      const want = new Map<string, number>();
      const cards = new Map<string, Box>();
      const drawn = new Map<string, Face>();
      for (const n of nodes) {
        const d = n.data.device;
        cards.set(n.id, { ...n.position, ...(isPill(n) ? PILL : sizeOf(n.id)) });
        const of = faces.get(n.id);
        if (!of || !frontKinds.has(d.kind) || !canFront(d) || onWiFi.has(n.id)) continue;
        const face = faceOf(of, lib);
        const w = face ? undefined : frontOf(of)?.w;
        if (face) drawn.set(n.id, face);
        else if (w) want.set(n.id, w);
      }
      // Its own size never moves a frame, so it can't go back and forth. What is drawn in a server's card isn't in one.
      const framed = new Map([...cards].filter(([id]) => !stacks.owner.has(id)));
      const follows = new Set(topo?.nodes.filter((n) => n.wifi_only).map((n) => n.id));
      const aps = new Map(topo?.wireless.filter((w) => follows.has(w.device_id)).map((w) => [w.device_id, w.ap_id]));
      const rooms = panelRooms(cards, drawn, want, otherFrames(topo ? zonesOf(topo) : undefined, framed, aps));
      for (const [id, r] of rooms) {
        want.set(id, r.w);
        cards.set(id, { ...cards.get(id)!, h: r.h });
      }
      for (const [id, r] of frontRooms(cards, want)) {
        const of = faces.get(id)!;
        const w = Math.round(r.w);
        const was = lastFronts.current.get(id);
        const h = rooms.get(id)?.h;
        const same = was && was.of === of && was.w === w && was.h === h && was.lib === lib;
        const front = same ? was.front : h ? panelFront(drawn.get(id)!, w, h) : compactFront(frontOf(of, w), of, lib);
        if (!front) continue;
        // Centre the drawing in its room, which a neighbour may have pushed to one side.
        const x = Math.round(r.x - cards.get(id)!.x + (w - front.w) / 2);
        next.set(id, same && was.x === x ? was : { of, w, h, lib, front, x });
      }
    }
    lastFronts.current = next;
    return next;
  }, [nodes, faces, showFronts, dragging, details, showDetails, onWiFi, topo, sizeOf, lib, stacks]);
  const cardOf = useMemo(() => new Map((topo?.nodes ?? []).flatMap((n) => (n.card ? [[n.id, n.card] as const] : []))), [topo]);
  const thumbnails = useMemo(() => new Map((showFronts ? topo?.nodes ?? [] : []).map(d => [d.id, smallDevice(d,lib)])), [showFronts,topo,lib]);
  const deviceCards = useMemo(
    () =>
      nodes.map((n) => {
        const server = stacks.panels.get(n.id);
        const controller = server?.controller?.id;
        const f = (!!controller && flash.has(controller)) || flash.has(n.id) || !!n.data.fold?.ids.some((id) => flash.has(id));
        const sel = n.id === open || group.has(n.id);
        const ls = linkStats.get(n.id);
        const mark = view?.nodes.get(n.id) ?? (controller ? view?.nodes.get(controller) : undefined) ?? foldMark(n.data.fold, view);
        const port = plugs.get(n.id);
        const problem = problemOn.get(n.id) ?? (controller ? problemOn.get(controller) : undefined);
        const dim = q !== "" ? !matchIds.has(n.id) : view ? !mark : !!trace && !trace.stay.has(n.id);
        // "Show clients" is about the cabled ones; the Wi-Fi button has its own.
        const hidden = stacks.owner.has(n.id) || (!sel && !mark &&
          (n.data.device.wifi_only ? !showWiFi : !showClients && compactKinds.has(n.data.device.kind) && !n.data.device.bmc_of && !usbHosts.has(n.id)));
        const more = showDetails ? details.get(n.id) : undefined;
        const card = (more || server) && cardOf.get(n.id);
        const wifi = onWiFi.get(n.id);
        // A Wi-Fi group's devices move only while it is arranged; otherwise with their access point (decision 0062).
        const ap = members.current.get(n.id);
        const locked = !!ap && ap !== arranging;
        const hw = fronts.get(n.id);
        const front = hw?.front;
        const thumbnail = !server && !front ? thumbnails.get(n.id) : undefined;
        if (thumbnail === n.data.thumbnail && server === n.data.server && front === n.data.front && hw?.x === n.data.frontX && port === n.data.port && more === n.data.details && card === n.data.card && mark === n.data.mark && problem === n.data.problem && wifi === n.data.wifi && f === n.data.flash && sel === !!n.selected && dim === !!n.data.dim && hidden === !!n.hidden && ls?.cables === n.data.cables && ls?.top === n.data.topSpeed && locked === (n.draggable === false)) return n;
        const d = n.data.device;
        const ariaLabel = [d.name || d.mgmt_ip, kindLabel[d.kind] ?? d.kind, statusText[statusOf(d)], ...(problem?.lines ?? [])].filter(Boolean).join(", ");
        return { ...n, ariaLabel, selected: sel, hidden, draggable: locked ? false : undefined, data: { ...n.data, flash: f, dim, mark, problem, cables: ls?.cables ?? 0, topSpeed: ls?.top ?? 0, details: more, card, wifi, port, server, thumbnail, front, frontX: hw?.x } };
      }),
    [nodes, flash, selected, group, linkStats, q, matchIds, showClients, showWiFi, showDetails, details, cardOf, onWiFi, usbHosts, arranging, view, problemOn, trace, open, plugs, fronts, stacks, thumbnails],
  );
  const snapshot = useCallback((): Snapshot => {
    const at = new Map(nodesRef.current.map((n) => [n.id, n.position]));
    const t = topoRef.current;
    const saved = new Map<string, Point | null>(Object.entries(t?.zone_positions ?? {}));
    for (const n of t?.nodes ?? []) saved.set(n.id, n.wifi_only ? n.position : (at.get(n.id) ?? n.position));
    return { zones: t?.zones, none: t?.no_zone, at: saved, groups: t?.wifi_groups ?? [], cards: new Map(t?.nodes.flatMap((n) => (n.card ? [[n.id, n.card] as const] : []))) };
  }, []);
  const keep = useCallback((label: string, before: Snapshot, key?: string, zoneEdit?: Step["zoneEdit"]) => {
    if (!edits) return; // nothing is saved, so there is nothing to undo
    const step = { label, before, key, zoneEdit };
    remember(history, step);
    if (!zoneEdit) later.current = step;
    setSteps(history.length);
    return step;
  }, [edits]);
  const problemAt = lens?.kind === "problems" ? Math.max(0, problems.findIndex((p) => p.key === lens.key)) : 0;
  const issues = useMemo(() => {
    const ids = new Set(problems.flatMap((p) => p.nodes));
    const present = new Set(topo?.nodes.filter((n) => n.present).map((n) => n.id));
    for (const z of (topo && zonesOf(topo)) ?? []) for (const id of z.members) if (!present.has(id)) ids.add(id);
    return ids;
  }, [problems, topo]);
  // A card as it is drawn. One that hasn't been yet, such as in a zone that was collapsed when the page opened, as it will be.
  const boxOf = useCallback((n: DeviceNode): Box => {
    const { front, frontX = 0 } = n.data;
    const due = isPill(n) ? { w: NODE_W, h: PILL.h } : front ? { w: front.w, h: HEAD_H + front.h } : sizeOf(n.id);
    return { x: n.position.x + frontX, y: n.position.y, w: front?.w ?? n.measured?.width ?? due.w, h: n.measured?.height ?? due.h };
  }, [sizeOf]);
  // The same with all the room it wants. A real front (decision 0195) is smaller above another card, and grows when that goes.
  const fullBoxOf = useCallback((n: DeviceNode): Box => {
    const face = isPill(n) || n.data.wifi ? null : drawnOf(n.id);
    return face ? fullBox(n.id, n.position) : boxOf(n);
  }, [boxOf, fullBox]);
  // Where the Wi-Fi devices are that aren't shown now, set out as when they are: their pins move with an access point too.
  const hiddenWiFiAt = useCallback(async (): Promise<HiddenWiFi> => {
    // Turning Wi-Fi on sets the preference before the clients have loaded. Use the map we actually have.
    if (withWiFi.current || !topoRef.current?.wifi_more) return new Map();
    const t = await twice(() => api.topology(true), (e) => e instanceof HttpError && e.status === 401);
    const at = new Map(nodesRef.current.map((n) => [n.id, n.position]));
    return new Map([...airOf(t, (id) => at.get(id))].filter(([id]) => !at.has(id)));
  }, [airOf]);
  const zones = useMapZones({
    boxOf, fullBoxOf, hiddenWiFi: hiddenWiFiAt,
    inTurn: (edit) => ((later.current = undefined), inTurn(edit)),
    onUnread: (e, what) => (e instanceof HttpError && e.status === 401 ? handleAuthError(e) : say(what, false)),
    onOutdated: () => say(tr("Zones have changed since this edit. Kept the current layout."), false),
    topo, cards: deviceCards, stand, issues, collapsed, selected: open,
    problem: lens?.kind === "problems" ? problems[problemAt]?.nodes : undefined,
    onFold: (next) => {
      setCollapsed(next);
      setPref("rackward.foldedZones", [...next].join(","));
    },
    clearSelection: () => {
      if (lens?.kind === "problems") setLens(null);
      if (openFold) closeFold();
      setLined(null);
      setSelected(null);
      setPicked(null);
      pointAtCable(null);
      setGroup(NONE);
      setPicking(false);
    },
    commit: async (next, moved, label, followers, who) => {
      const current = topoRef.current;
      if (!current) return false;
      const before = snapshot();
      for (const n of current.nodes) if (moved.has(n.id) && !n.position) before.at.set(n.id, null);
      const changed = [...moved].filter(([id, p]) => {
        const was = before.at.get(id);
        return !was || was.x !== p.x || was.y !== p.y;
      });
      const step = keep(label, before, undefined, { after: next, none: who?.no_zone ?? current.no_zone, moved: changed.map(([id]) => id) });
      try {
        await saveLayout(moved, next, [], followers, who);
      } catch (e) {
        if (step) (neverMade(history, step, moved), setSteps(history.length));
        await load().finally(() => handleAuthError(e));
        return false;
      }
      // Re-evaluate client folds and Wi-Fi clients after a change of membership or an AP move.
      if (folds.length || current.zones?.length || moved.size) reload();
      return true;
    },
    onCleared: (what) => say(what, true),
  });
  // Of the devices in no zone, the ones that look as if they are in one: their card stands on its frame.
  const standsOn = useMemo(() => {
    const m = new Map<string, string>();
    if (lens?.kind !== "unzoned") return m;
    for (const id of new Set(loose.map((n) => stand(n.id)))) {
      const box = zones.boxes.get(id);
      const under = box && zoneUnder(box, zones.bounds);
      if (under) m.set(id, under);
    }
    return m;
  }, [lens?.kind, loose, stand, zones.boxes, zones.bounds]);
  const onZone = useMemo(() => {
    const names = new Map(topo?.zones?.map((z) => [z.id, z.name]));
    return new Map([...standsOn].map(([id, z]): [string, Mark] => [id, { tone: "warn", note: tr("Not in {zone}", { zone: names.get(z) ?? "" }) }]));
  }, [standsOn, topo]);
  // Per zone the devices that one click puts in it.
  const addable = useMemo(() => zones.choices.flatMap((z) => {
    const ids = loose.filter((n) => standsOn.get(stand(n.id)) === z.id).map((n) => n.id);
    return ids.length ? [{ ...z, ids }] : [];
  }), [zones.choices, loose, standsOn, stand]);
  const addTo = async (ids: string[], zone: string) => {
    const done = await zones.assignAll(ids, zone);
    if (done) say(done, true);
    return !!done;
  };
  const shownNodes = useMemo(
    () => (onZone.size === 0 ? zones.shown : zones.shown.map((n) => (onZone.has(n.id) ? { ...n, data: { ...n.data, mark: onZone.get(n.id) } } : n))),
    [zones.shown, onZone],
  );
  const standRef = useRef(stand);
  standRef.current = stand;
  // Bring devices to the middle, close enough to read.
  const showNodes = (ids: string[], zoom: number) => {
    // Once a panel that opens or a bar that appears has taken its room.
    window.setTimeout(() => {
      const inst = rf.current;
      const on = [...new Set(ids.map(standRef.current))].filter((id) => inst?.getNode(id));
      if (inst && on.length > 0) void inst.fitView({ ...fitOptions(450), nodes: on.map((id) => ({ id })), maxZoom: zoom, minZoom: 0.2 });
    }, 60);
  };
  useEffect(() => {
    const ends = zones.inspection?.ends;
    if (!ends) return;
    // Let newly revealed cards and the trace banner take their space first.
    const timer = window.setTimeout(() => {
      if (rf.current) void fitMap(rf.current, 450, ends.map(standRef.current));
    }, 60);
    return () => window.clearTimeout(timer);
  }, [zones.inspection]);
  const flyTo = (id: string) => {
    flying.current = id;
    setLens(null);
    setSelected(id);
    showNodes([id], Math.max(rf.current?.getZoom() ?? 1, 1.1));
  };
  // A search result: on the map, on it once the Wi-Fi devices are shown, or on a page of its own.
  const pick = (h: Hit) => {
    setQuery("");
    setQOpen(false);
    if (h.where === "map") return flyTo(h.id);
    if (h.where === "page") return navigate({ page: "device", id: h.id });
    flyNext.current = h.id;
    toggleWiFi();
  };
  useEffect(() => {
    const id = flyNext.current;
    if (!id || !withWiFi.current || !topo?.nodes.some((n) => n.id === id)) return;
    flyNext.current = "";
    flyTo(id);
  }, [topo]); // eslint-disable-line react-hooks/exhaustive-deps
  // #/map?device=…: shown once the map is there. The address is then the map's own again, so "back" leads to where the
  // link was (decision 0093).
  useEffect(() => {
    if (!device || !opened || !topo) return;
    navigate({ page: "map" }, true);
    const at = onMap(topo.nodes, inventory.devices)(device); // a guest: its host
    if (at) return flyTo(at);
    const name = inventory.devices.find((d) => d.id === device)?.name ?? tr("That device");
    const absent = () => say(tr("{name} isn't on the map: no cable to it is known. If you know it, choose Add → Cable.", { name }), false);
    if (showWiFi || !topo.wifi_more) return absent();
    api
      .topology(true)
      .then((t) => (t.nodes.some((n) => n.id === device) ? ((flyNext.current = device), toggleWiFi()) : absent()))
      .catch(handleAuthError);
  }, [device, opened]); // eslint-disable-line react-hooks/exhaustive-deps
  const readHiddenWiFi = () => {
    if (showWiFi || !topo?.wifi_more || hiddenWiFi.length > 0) return;
    api
      .topology(true)
      .then((t) => setHiddenWiFi(t.nodes.filter((n) => n.wifi_only)))
      .catch(() => undefined); // the search finds what is on the map
  };
  // The panel takes its room from the map: keep the device that was opened in sight (decision 0112), also when it is put
  // in another zone.
  const openZone = selected ? zones.tree.owner.get(selected)?.id : undefined;
  useEffect(() => {
    if (!selected || stacked) return;
    if (flying.current === selected) return void (flying.current = "");
    const timer = window.setTimeout(() => {
      const inst = rf.current;
      const n = inst?.getNode(standRef.current(selected));
      const box = mapBox.current;
      if (!inst || !n || !box) return;
      const { x, y, zoom } = inst.getViewport();
      const k = uiScale();
      const top = (document.querySelector<HTMLElement>(".map-top")?.offsetHeight ?? 46) + 30 * k;
      const by = (from: number, size: number, lo: number, hi: number) => (from < lo || size > hi - lo ? lo - from : Math.min(0, hi - from - size));
      const dx = by(n.position.x * zoom + x, (n.measured?.width ?? NODE_W) * zoom, 24 * k, box.clientWidth - 24 * k);
      // Of a card with a long list, its top is what has to be seen.
      const dy = by(n.position.y * zoom + y, Math.min(n.measured?.height ?? NODE_H, 160) * zoom, top, box.clientHeight - 64 * k);
      if (dx || dy) void inst.setViewport({ x: x + dx, y: y + dy, zoom }, { duration: 250 });
    }, 60);
    return () => window.clearTimeout(timer);
  }, [selected, stacked, openZone]);

  // What goes down with a device, while the map shows it.
  const impactOf = lens?.kind === "impact" ? lens.id : "";
  useEffect(() => {
    if (!impactOf) return setImpact(null);
    let live = true;
    api
      .impact(`device:${impactOf}`)
      .then((x) => live && setImpact({ ...x, devices: x.devices ?? [], degraded: x.degraded ?? [], services: x.services ?? [], apps: x.apps ?? [], domains: x.domains ?? [] }))
      .catch((e) => live && (setLens(null), handleAuthError(e)));
    return () => {
      live = false;
    };
  }, [impactOf, version, handleAuthError]);
  // VLANs: once for the View menu, and kept fresh while they are on the map or on a cable's card.
  const wantsVLANs = lens?.kind === "vlan" || picked !== null;
  const drawn = version > 0;
  const vlanVersion = wantsVLANs ? version : 0;
  useEffect(() => {
    if (!drawn) return;
    let live = true;
    api
      .ipam()
      .then((r) => live && setIPAM(r))
      .catch(() => undefined); // no VLANs to follow
    return () => {
      live = false;
    };
  }, [drawn, vlanVersion]);

  // Step through what has a problem (decision 0112).
  const goProblem = (p: Problem | undefined) => {
    if (!p) return;
    setSelected(null);
    setPicked(null);
    setLens({ kind: "problems", key: p.key });
    showNodes(p.nodes, 0.95);
  };
  const stepProblem = (by: number) => goProblem(problems[(problemAt + by + problems.length) % problems.length]);
  // Step through the devices in no zone, those standing on one first. Each opens its panel, to set its zone there. One
  // that just got a zone has left the list: the next one took its place.
  const looseList = useMemo(() => {
    const on = (n: TopoNode) => Number(onZone.has(stand(n.id)));
    return [...loose].sort((a, b) => on(b) - on(a) || a.name.localeCompare(b.name, undefined, { numeric: true }));
  }, [loose, onZone, stand]);
  const looseHere = looseList.findIndex((n) => n.id === (selected ?? (lens?.kind === "unzoned" ? lens.id : undefined)));
  const stepLoose = (by: 1 | -1) => {
    if (lens?.kind !== "unzoned" || looseList.length === 0) return;
    const to = looseHere >= 0 ? looseHere + by : by > 0 ? lens.at : lens.at - 1;
    const at = (to + looseList.length) % looseList.length;
    const id = looseList[at]!.id;
    setPicked(null);
    setLens({ kind: "unzoned", id, at });
    // On a small screen the panel covers the map: there the device is only brought into sight.
    if (stacked) setSelected(null);
    else if (selected !== id) (flying.current = id), setSelected(id);
    showNodes([id], 0.95);
  };
  const clientCount = topo?.nodes.filter((n) => compactKinds.has(n.kind) && !n.wifi_only).length ?? 0;

  const edges = useMemo(() => {
    const inside = new Set(folds.flatMap((f) => f.ids));
    const es: JoinEdge[] = buildEdges((topo?.links ?? []).filter((l) => !inside.has(l.a.device_id) && !inside.has(l.b.device_id)));
    es.push(...folds.map((f) => foldEdge(f, topo?.links ?? [])));
    es.push(...wifiEdges(topo?.wireless ?? [], new Set(topo?.nodes.filter((n) => n.wifi_only).map((n) => n.id))));
    es.push(...usbEdges(topo?.attached ?? []));
    // Each management controller tied to its server, when both are on the map.
    const onMap = new Set(topo?.nodes.map((n) => n.id));
    for (const n of topo?.nodes ?? []) {
      const h = n.bmc_of?.device_id;
      if (!h || !onMap.has(h) || stacks.owner.has(n.id)) continue;
      es.push({
        id: `m:${n.id}`,
        type: "mgmt",
        source: n.id,
        target: h,
        selectable: false,
        focusable: false,
        data: { kind: controllerKind(n.bmc_of, n), down: !n.present || n.status === "down" },
      });
    }
    // Following a VLAN, a port's label says what it does with it.
    const tags = view && "tags" in view ? view.tags : undefined;
    const names = new Map(topo?.nodes.map((n) => [n.id, n.name || n.mgmt_ip || tr("a device")]));
    for (const e of es) {
      if (e.type === "mgmt") continue;
      const ab = { a: names.get(e.source) ?? "", b: names.get(e.target) ?? "" };
      e.ariaLabel = e.type === "wifi" ? tr("Wi-Fi between {a} and {b}", ab) : e.type === "usb" ? tr("USB between {a} and {b}", ab) : tr("Cable between {a} and {b}", ab);
      if (e.type !== "link" || !tags || e.data!.fold) continue;
      const l = e.data!.links[0]!;
      const t = tags.get(l.id);
      const say = (label: string, tag: string | undefined) => (tag === undefined ? label : [label, tag || tr("not on this VLAN")].filter(Boolean).join(" · "));
      if (t) (e.data!.aLabel = say(e.data!.aLabel, l.a.device_id === e.source ? t.a : t.b)), (e.data!.bLabel = say(e.data!.bLabel, l.a.device_id === e.source ? t.b : t.a));
    }
    // Keep the real links inside edge data for the cable editor and for tracing.
    for (const e of es) {
      if (e.type !== "link") continue;
      e.source = stacks.owner.get(e.source) ?? e.source;
      e.target = stacks.owner.get(e.target) ?? e.target;
    }
    return zoneEdges(es, zones.tree.hidden, names, square, zones.inspection?.edge);
  }, [topo, view, folds, stacks, zones.tree, square, zones.inspection]);
  const pointed = hovered ?? picked ?? zones.inspection?.edge;
  // Where each cable is drawn depends on its neighbours, so route them together.
  const lastRoutes = useRef<{ key: unknown[]; boxes: Map<string, Box>; fronts: Map<string, Front | undefined>; routes: Map<string, Route>; took: number } | null>(null);
  const routes = useMemo(() => {
    const boxes = new Map(
      shownNodes.filter((n) => !n.hidden).map((n) => [n.id, n.data.front
        ? { x: n.position.x + (n.data.frontX ?? 0), y: n.position.y, w: n.data.front.w, h: HEAD_H + n.data.front.h }
        : { ...n.position, w: n.measured?.width ?? NODE_W, h: n.measured?.height ?? NODE_H }]),
    );
    for (const id of zones.tree.collapsed) {
      const box = zones.bounds.get(id);
      if (box) boxes.set(zoneNodeID(id), box);
    }
    // Nothing has moved: a device was only pointed at or opened.
    const fronts = new Map(shownNodes.map((n) => [n.id, n.data.front]));
    const key = [edges, square, bundleCables, topo, plugs, view];
    const last = lastRoutes.current;
    const still = (id: string, b: Box) => ((was) => !!was && was.x === b.x && was.y === b.y && was.w === b.w && was.h === b.h && last?.fronts.get(id) === fronts.get(id))(last?.boxes.get(id));
    if (last && last.boxes.size === boxes.size && key.every((k, i) => k === last.key[i]) && [...boxes].every(([id, b]) => still(id, b))) return last.routes;
    const hw = new Map(shownNodes.flatMap((n) => (n.data.front ? [[n.id, { f: n.data.front, text: textEnd(n.data) }] as const] : [])));
    const socket = (id: string, links: { id: string; a: End; b: End }[]) => {
      const panel = stacks.panels.get(id);
      const box = boxes.get(id);
      if (panel && box) return serverPlug(panel, links, box.w, box.h);
      const h = hw.get(id);
      const names = links.flatMap((l) => [l.a, l.b].filter((x) => x.device_id === id && x.interface).map((x) => x.interface));
      const into = h?.f.panel ? panelPlug : plugInto;
      const [bottom, top] = h ? [into(h.f, names, "bottom", h.text), into(h.f, names, "top", h.text)] : [];
      return bottom && top ? { bottom, top } : undefined;
    };
    const compact = new Set(topo?.nodes.filter((n) => compactKinds.has(n.kind) || n.wifi_only).map((n) => n.id));
    const hubs = new Set(topo?.nodes.filter((n) => frontKinds.has(n.kind)).map((n) => n.id));
    const cables = edges.flatMap((e) => {
      if (e.type !== "link") return [];
      const { offset, aLabel, bLabel } = e.data!;
      // A client's card already says the port it is plugged into. Following a VLAN, the label says more than that.
      const says = (id: string, on: string) => !(view && "tags" in view) && compact.has(id) && plugs.get(id)?.on === on && plugs.get(id)!.whole;
      // The boundary already summarises the devices. Keep each connection individually reachable.
      const zone = !!e.data!.zoneEnds;
      const backbone = zone || (hubs.has(e.source) && hubs.has(e.target));
      return [{ id: e.id, source: e.source, target: e.target, offset, aLabel, bLabel, aSaid: says(e.target, e.source), bSaid: says(e.source, e.target), aPlug: socket(e.source, e.data!.links), bPlug: socket(e.target, e.data!.links), midLabel: midText(e.data!, true), apart: !!(e.data!.down || e.data!.partial), backbone, zone }];
    });
    if (dragging && last && last.took > SLOW && key.every((k, i) => k === last.key[i])) {
      // A very large map: while dragging, only the cables of what moves, the rest once it is dropped.
      const moved = new Set([...boxes].filter(([id, b]) => !still(id, b)).map(([id]) => id));
      return new Map([...last.routes, ...routeCables(boxes, cables.filter((c) => moved.has(c.source) || moved.has(c.target)), square, bundleCables)]);
    }
    const began = performance.now();
    const all = routeCables(boxes, cables, square, bundleCables);
    lastRoutes.current = { key, boxes, fronts, routes: all, took: performance.now() - began };
    return all;
  }, [edges, shownNodes, square, bundleCables, dragging, topo, plugs, view, stacks, zones.tree, zones.bounds]);
  const covered = useMemo(
    () => edges.flatMap((e) => [[e.source, routes.get(e.id)?.pa?.num], [e.target, routes.get(e.id)?.pb?.num]] as const).flatMap(([id, n]) => (n ? [`${id} ${n.name}`] : [])).sort().join("\n"),
    [edges, routes],
  );
  // What stands out: the cable under the pointer or clicked, what the map points out, the way to the router.
  const lastEdges = useRef(new Map<string, MapEdge>());
  // What is pointed at while nothing else is singled out: a device, a cable, or cables that run together.
  const peek = useMemo(() => {
    if (dragging || lens || open || picked || picking || zones.inspection || group.size > 1 || q !== "") return null;
    const bundle = hovered ? [...routes.values()].find((r) => r.bundle?.id === hovered)?.bundle : undefined;
    const es = edges.filter((e) => (hovered ? e.id === hovered || !!bundle?.ids.includes(e.id) : e.source === near || e.target === near));
    if (es.length === 0) return null;
    const tip = !hovered && es.length === 1 && (routes.get(es[0]!.id)?.long ?? 0) > TIP_ROOM ? es[0]!.id : undefined;
    return { edges: new Set(es.map((e) => e.id)), nodes: new Set(es.flatMap((e) => [e.source, e.target])), many: !!bundle || es.length > 2, tip };
  }, [dragging, lens, open, picked, picking, zones.inspection, group, q, hovered, near, edges, routes]);
  const routed = useMemo((): MapEdge[] => {
    const onPath = new Set(trace?.path.slice(1).flatMap((id, i) => [`${trace.path[i]}|${id}`, `${id}|${trace.path[i]}`]));
    // Past two, the labels of all its cables would cover each other: those that fit show, or the one pointed at.
    const crowded = !!peek?.many || edges.filter((e) => e.type === "link" && (e.source === open || e.target === open)).length > 2;
    const next = edges.map((e): JoinEdge => {
      const className = peek?.edges.has(e.id) ? "peeked" : undefined;
      const touches = e.source === open || e.target === open;
      const found = q === "" || (matchIds.has(e.source) && matchIds.has(e.target));
      if (e.type === "mgmt") return { ...e, className, data: { ...e.data!, highlight: touches, faint: !found || (view ? !(view.nodes.has(e.source) && view.nodes.has(e.target)) : !!trace && !touches) } };
      const lit = !view && (onPath.has(`${e.source}|${e.target}`) || touches || !!className);
      const at = { highlight: lit, pointed: e.id === pointed };
      if (e.type === "wifi" || e.type === "usb") {
        const faint = !found || (view ? !(view.nodes.has(e.source) && view.nodes.has(e.target)) : !!trace && !lit);
        return { ...e, className, data: { ...e.data!, ...at, faint } } as JoinEdge;
      }
      const cable = e as LinkEdge;
      const tones = view ? cable.data!.links.map((l) => view.links.get(l.id)) : [];
      const tone = tones.find((x) => x === "bad") ?? tones.find((x) => x === "warn") ?? tones.find(Boolean);
      return { ...cable, className, data: { ...cable.data!, ...at, crowded, tip: e.id === (hovered ?? peek?.tip) && e.id !== picked, tone, faint: !found || (view ? !tone : !!trace && !lit), route: routes.get(e.id) } };
    });
    // One that is drawn as before stays the same object, so React Flow leaves it alone.
    const alike = (a: unknown, b: unknown) => a === b || (Array.isArray(a) && Array.isArray(b) && a.length === b.length && a.every((x, i) => x === b[i]));
    const same = <E extends MapEdge>(e: E): E => {
      const was = lastEdges.current.get(e.id);
      const [a, b] = [was?.data as Record<string, unknown> | undefined, e.data as Record<string, unknown>];
      return was && a && Object.keys(b).every((k) => alike(a[k], b[k])) && was.source === e.source && was.target === e.target && was.ariaLabel === e.ariaLabel && was.className === e.className ? (was as E) : e;
    };
    const joined = next.map(same);
    // Cables that run together lie over all others, with the ones that stand out drawn on top.
    const together = new Map<BundleRoute, LinkEdge[]>();
    for (const e of joined) if (e.type === "link" && e.data?.route?.bundle) together.set(e.data.route.bundle, [...(together.get(e.data.route.bundle) ?? []), e]);
    const nameOfNode = (id: string) => ((n) => n?.name || n?.mgmt_ip || tr("a device"))(topo?.nodes.find((n) => n.id === id));
    const bundles = [...together].map(([route, es]): BundleEdge => {
      const far = (e: LinkEdge) => (e.source === route.on ? e.target : e.source);
      const data: BundleEdgeData = { route, faint: es.every((e) => e.data!.faint), lit: es.filter((e) => e.data!.highlight || e.data!.pointed || e.data!.tone) };
      if (hovered === route.id)
        data.rows = es
          .map((e) => ({ port: e.source === route.on ? e.data!.aLabel : e.data!.bLabel, name: nameOfNode(far(e)), down: e.data!.down, color: look(e.data!).color }))
          .sort((p, q) => p.port.localeCompare(q.port, undefined, { numeric: true }));
      return same({ id: route.id, type: "bundle", source: route.on, target: far(es[0]!), selectable: false, focusable: false, className: es.some((e) => peek?.edges.has(e.id)) ? "peeked" : undefined, data });
    });
    const all = [...joined, ...bundles];
    lastEdges.current = new Map(all.map((e) => [e.id, e]));
    return all;
  }, [edges, routes, open, pointed, hovered, picked, view, trace, q, matchIds, peek, topo]);
  // Only what is pointed at is marked: the rest steps back in the style sheet, without being drawn again.
  const drawnNodes = useMemo(() => {
    if (!peek && !zones.inspection) return shownNodes;
    const targets = zones.inspection?.ends.map(stand);
    return shownNodes.map((n) => {
      if (targets?.includes(n.id)) return { ...n, className: "zone-target peeked" };
      return peek?.nodes.has(n.id) ? { ...n, className: "peeked" } : n;
    });
  }, [shownNodes, peek, zones.inspection, stand]);
  const zoneNodes = zones.render(edges);
  const clickEdge = (e: MapEdge) => {
    if (zones.follow(e)) return;
    if (e.type === "link" && e.data?.fold) {
      setSelected(null);
      setOpenFold(e.data.fold);
    } else if (e.type === "bundle") {
      setPicked(null);
      setSelected(e.source);
    } else setPicked(e.id);
  };
  // A controller just given a host on the map: put it under the host and save that.
  const placeNear = useCallback(
    (set: { ctl: string; host?: string }) => {
      // Pairing a controller must leave its chosen place in a zone intact.
      if (!set.host || (topoRef.current && zonesOf(topoRef.current)?.some((z) => z.members.includes(set.ctl)))) return;
      const host = rf.current?.getNode(set.host);
      if (!host) return;
      const p = { x: host.position.x + 20, y: host.position.y + (host.measured?.height ?? 90) + 46 };
      setNodes((ns) => ns.map((n) => (n.id === set.ctl ? { ...n, position: p } : n)));
      savePositions(new Map([[set.ctl, p]]));
    },
    [setNodes, savePositions],
  );

  // Undo (decision 0112): what the layout is before a change, and back to it.
  const say = (text: string, undo: boolean) => {
    window.clearTimeout(noticeTimer.current);
    setNotice({ text, undo });
    noticeTimer.current = window.setTimeout(() => setNotice(null), 10_000);
  };
  const undoNow = async () => {
    const step = history.at(-1);
    if (!step) return false;
    const c = undoStep(step, snapshot());
    const discard = () => {
      forget(history, step);
      setSteps(history.length);
    };
    // A zone edit is one layout write. Keep it available for a retry if that write fails.
    // Other steps can make several changes, some of which may already have succeeded.
    if (!c || !step.zoneEdit) discard();
    if (!c) return (say(tr("Zones have changed since this edit. Kept the current layout."), false), false);
    // Nothing that was about to be saved may land after this.
    if (saveTimer.current) (window.clearTimeout(saveTimer.current), (saveTimer.current = 0), writes.current--);
    if (groupTimer.current) (window.clearTimeout(groupTimer.current), (groupTimer.current = 0), writes.current--);
    if (keyMove.current) (window.clearTimeout(keyMove.current.timer), (keyMove.current = null), writes.current--);
    setLined(null);
    if (arranging) finishArrange();
    writes.current++;
    let saved = false;
    try {
      // The groups first: saving one forgets its devices' own places, which are put back after it.
      for (const ap of c.dropGroups) await api.deleteWiFiGroup(ap);
      for (const g of c.setGroups) await api.saveWiFiGroup(g.ap_id, { by: g.by, count: g.count, gap_x: g.gap_x, gap_y: g.gap_y, dx: g.dx, dy: g.dy });
      for (const o of c.out) await api.setWiFiGroupOut(o.ap, o.id, o.out);
      if (!c.zones && (c.clear.length > 0 || c.cards.length > 0)) await api.saveLayout([], c.clear, c.cards);
      await saveLayout(c.save, c.zones, c.clear, undefined, c.none && { no_zone: c.none });
      if (step.zoneEdit) discard();
      saved = true;
      say(tr("Undone: {what}", { what: step.label }), false);
    } catch (e) {
      handleAuthError(e);
    } finally {
      writes.current--;
    }
    await load();
    return saved;
  };
  const undo = () => {
    const last = later.current;
    later.current = undefined;
    return undoInTurn(inTurn, undoNow, !!last && last === history.at(-1));
  };
  const undoRef = useRef(undo);
  undoRef.current = undo;
  useEffect(() => {
    if (!edits) return;
    const k = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== "z" || !(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey) return;
      if (e.target instanceof HTMLElement && e.target.closest("input, textarea, select, [contenteditable], .modal")) return;
      e.preventDefault();
      void undoRef.current();
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [edits]);
  // How a card looks: its size, what it lists (CardLists.tsx, decision 0123). Saved for every browser, like its place.
  const heldBox = useRef<Space | undefined>(undefined); // the card being resized, as it was
  // Every card as it is drawn now, but the Wi-Fi devices': those go with their access point.
  const boxesNow = useCallback(() => {
    const inst = rf.current;
    return new Map<string, Space>(
      (inst?.getNodes() ?? []).filter(isDevice).filter((n) => !n.hidden && !n.data.device.wifi_only).map((n) => {
        const m = inst!.getInternalNode(n.id)?.measured;
        return [n.id, { x: n.position.x + (n.data.frontX ?? 0), y: n.position.y, w: n.data.front?.w ?? m?.width ?? NODE_W, h: m?.height ?? NODE_H }];
      }),
    );
  }, []);
  const cardEditor = useMemo(
    (): CardEditor => ({
      hold: (id, on) => {
        if (on) (heldBox.current = boxesNow().get(id));
        setDragging(on);
        writes.current += on ? 1 : -1;
      },
      change: (id, card, label, key) => {
        const t = topoRef.current;
        const n = t?.nodes.find((x) => x.id === id);
        if (!t || !n) return;
        keep(label.replace("{name}", () => n.name || n.mgmt_ip || tr("a card")), snapshot(), key && `${key}:${id}`);
        const was = heldBox.current ?? boxesNow().get(id);
        heldBox.current = undefined;
        const usual = !card.w && !card.h && !card.look?.length;
        const next = { ...t, nodes: t.nodes.map((x) => (x.id === id ? { ...x, card: usual ? undefined : card } : x)) };
        topoRef.current = next;
        setTopo(next);
        if (!edits) ownCards.current.set(id, usual ? undefined : card);
        writes.current++;
        void (edits ? api.saveLayout([], [], [{ device_id: id, ...card }]) : Promise.resolve())
          .catch(handleAuthError)
          .finally(() => void writes.current--);
        // Once it is drawn in its new size: what it now covers moves aside. The same step undoes that.
        if (!was) return;
        writes.current++;
        window.setTimeout(() => {
          const aside = new Map(rf.current?.getNodes().filter(isDevice).map((n) => [n.id, n.data.frontX ?? 0]));
          const to = new Map([...makeRoom(boxesNow(), id, was)].map(([k, p]) => [k, { ...p, x: p.x - (aside.get(k) ?? 0) }]));
          for (const z of (topoRef.current && zonesOf(topoRef.current)) ?? []) if (z.locked) for (const member of z.members) to.delete(member);
          setNodes((ns) => (to.size > 0 ? ns.map((x) => ({ ...x, position: to.get(x.id) ?? x.position })) : ns));
          const settle = topoRef.current?.wireless.some((w) => to.has(w.ap_id)); // its Wi-Fi devices go with an access point
          void savePositions(to)
            .finally(() => void writes.current--)
            .then(() => settle && void loadRef.current?.());
        }, 80);
      },
    }),
    [keep, snapshot, handleAuthError, boxesNow, savePositions, setNodes, edits],
  );
  // Devices moved with the arrow keys: saved once the keys rest.
  const keyMove = useRef<{ timer: number; before: Snapshot; ids: Set<string> } | null>(null);
  const movedByKey = useCallback(
    (ids: string[]) => {
      const m = keyMove.current ?? { timer: 0, before: snapshot(), ids: new Set<string>() };
      keyMove.current = m;
      ids.forEach((id) => m.ids.add(id));
      if (!m.timer) writes.current++;
      window.clearTimeout(m.timer);
      m.timer = window.setTimeout(() => {
        keyMove.current = null;
        // A Wi-Fi group's devices stand where the group puts them.
        const at = new Map(nodesRef.current.filter((n) => m.ids.has(n.id) && !members.current.has(n.id)).map((n) => [n.id, n.position]));
        const t = topoRef.current;
        const names = [...at.keys()].map((id) => t?.nodes.find((n) => n.id === id)?.name ?? id);
        if (at.size > 0) keep(names.length === 1 ? tr("Moved {name}", { name: names[0]! }) : tn(names.length, "Moved {n} device", "Moved {n} devices"), m.before);
        const settle = at.size < m.ids.size || !!t?.wireless.some((w) => at.has(w.ap_id));
        void savePositions(at)
          .finally(() => void writes.current--)
          .then(() => settle && void loadRef.current?.());
      }, 400);
    },
    [snapshot, keep, savePositions],
  );

  // React Flow picks a focused device that isn't picked when Escape is pressed on it (its keyboard selection), and a
  // device stays focused after it is clicked: Escape could then never leave Select mode. Set during an Escape key
  // press, so the pick it makes is ignored; Enter and Space still pick from the keyboard.
  const escaping = useRef(false);
  // A box being drawn (Shift-drag, or a drag in Select mode): it picks devices as Select mode does.
  const boxing = useRef(false);
  const pickedSeveral = useRef(false); // the last pick was one of those (a first Shift-click is kept, see below)
  // While the devices in no zone are pointed out, a box leaves the faded ones between them alone.
  const boxOnly = useRef<ReadonlySet<string> | null>(null);
  boxOnly.current = lens?.kind === "unzoned" ? new Set(loose.map((n) => stand(n.id))) : null;
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      escaping.current = true;
      window.setTimeout(() => void (escaping.current = false), 0);
    };
    window.addEventListener("keydown", k, true);
    return () => window.removeEventListener("keydown", k, true);
  }, []);

  // While dragging, move devices to the snapped spot instead of exactly under
  // the pointer (see snap.ts). Keyboard moves are left alone.
  const onChanges = useCallback(
    (changesIn: NodeChange<MapNode>[]) => {
      // Zone dimensions and movement are managed by the frame, never written as device positions.
      const all = changesIn.filter((c): c is NodeChange<DeviceNode> =>
        c.type === "add" || c.type === "replace" ? isDevice(c.item) :
          !c.id.startsWith("zone:") && !(c.type === "position" && zones.tree.owner.get(c.id)?.locked));
      // Who is picked is kept here, and the nodes follow it (shownNodes): React Flow's own
      // select changes are read and not passed on, or the nodes would fight over it.
      const picks = all.filter((c) => c.type === "select");
      if (picks.length > 0) {
        const adding = !escaping.current; // Escape never picks (see escaping)
        setGroup((g) => {
          const next = new Set(g);
          for (const c of picks) if (c.type === "select") c.selected ? adding && (!boxing.current || boxOnly.current?.has(c.id) !== false) && next.add(c.id) : next.delete(c.id);
          // Picking several (Select mode, a box, Shift- or Ctrl/Cmd-click), a Wi-Fi group is picked and dropped whole, so
          // it can't be split (decision 0062). A plain click picks just that device and opens its panel.
          const several = pickingRef.current || boxing.current || flowStore.getState().multiSelectionActive;
          pickedSeveral.current = several;
          const whole = several ? wholeGroups(g, next, members.current) : next;
          return sameSet(g, whole) ? g : whole;
        });
      }
      const changes = picks.length > 0 ? all.filter((c) => c.type !== "select") : all;
      if (changes.length === 0) return;
      const inst = rf.current;
      const lead = changes.find((c) => c.type === "position" && c.position);
      if (!drag.current) {
        const keyed = changes.flatMap((c) => (c.type === "position" && c.position && !c.dragging ? [c.id] : []));
        if (keyed.length > 0) (movedByKey(keyed), setLined(null));
      }
      if (!drag.current || !inst || lead?.type !== "position" || !lead.position) return onNodesChange(changes);
      const box = (id: string, p: Point): Box => {
        const m = inst.getInternalNode(id)?.measured;
        return { ...p, w: m?.width ?? NODE_W, h: m?.height ?? NODE_H };
      };
      // An access point on the move takes its Wi-Fi devices with it (Select mode).
      const moving = new Map(changes.flatMap((c) => (c.type === "position" && c.position ? [[c.id, c.position] as const] : [])));
      const carried: NodeChange<DeviceNode>[] = [];
      for (const [id, f] of follow.current) {
        const ap = moving.get(f.ap);
        if (ap && !moving.has(id)) carried.push({ type: "position", id, position: { x: ap.x + f.dx, y: ap.y + f.dy }, dragging: true });
      }
      const moved = carried.length > 0 ? [...changes, ...carried] : changes;
      const dragged = new Set(moved.map((c) => (c.type === "position" ? c.id : "")));
      const others = nodesRef.current.filter((n) => !dragged.has(n.id) && !inst.getNode(n.id)?.hidden).map((n) => box(n.id, n.position));
      const zoom = inst.getZoom();
      const to = snap(box(lead.id, lead.position), others, SNAP_PX / zoom);
      const dx = to.x - lead.position.x;
      const dy = to.y - lead.position.y;
      setGuides({ lines: lead.dragging ? to.guides : [], px: 1 / zoom });
      onNodesChange(
        moved.map((c) => {
          if (c.type !== "position" || !c.position) return c;
          const position = { x: c.position.x + dx, y: c.position.y + dy };
          drag.current?.set(c.id, position);
          return { ...c, position };
        }),
      );
    },
    [onNodesChange, movedByKey, zones.tree],
  );

  // Dropping some of a Wi-Fi group's devices on their own takes them out of it (decision 0059): the reader is asked
  // first. Only while the group is being edited can its devices be dragged at all (decision 0062).
  const askTakeOut = useCallback((ap: string, ids: string[]) => {
    const t = topoRef.current;
    const names = ids.map((id) => t?.nodes.find((n) => n.id === id)?.name ?? id);
    const apName = t?.nodes.find((n) => n.id === ap)?.name ?? tr("the access point");
    const one = names.length === 1;
    return window.confirm(
      one
        ? tr("Remove {name} from {ap}'s Wi-Fi group?\n\nOK: it stays where you dropped it and won't rejoin when it reconnects.\nCancel: put it back.", { name: names[0]!, ap: apName })
        : tr("Remove these {n} devices from {ap}'s Wi-Fi group?\n\nOK: they stay where you dropped them and won't rejoin when they reconnect.\nCancel: put them back.", { n: names.length, ap: apName }),
    );
  }, []);
  const takeOutOf = useCallback(
    (ap: string, ids: string[]) => {
      outHere(ap, ids, true);
      writes.current++;
      void Promise.all(ids.map((id) => api.setWiFiGroupOut(ap, id, true)))
        .catch(handleAuthError)
        .finally(() => void (writes.current--));
    },
    [outHere, handleAuthError],
  );

  const dragBefore = useRef<Snapshot | null>(null);
  const onDragStart: OnNodeDrag<MapNode> = useCallback((_e, _node, dragged) => {
    drag.current = new Map();
    setDragging(true);
    dragBefore.current = snapshot();
    follow.current = new Map();
    const t = topoRef.current;
    const grouped = new Set(t?.wifi_groups?.map((c) => c.ap_id));
    setMovingAPs(dragged.map((n) => n.id).filter((id) => grouped.has(id)));
    if (pickingRef.current && t) {
      const at = new Map(nodesRef.current.map((n) => [n.id, n.position]));
      const wifi = new Set(t.nodes.filter((n) => n.wifi_only).map((n) => n.id));
      for (const w of t.wireless) {
        const ap = at.get(w.ap_id);
        const me = at.get(w.device_id);
        if (ap && me && wifi.has(w.device_id)) follow.current.set(w.device_id, { ap: w.ap_id, dx: me.x - ap.x, dy: me.y - ap.y });
      }
    }
    pointAtCable(null);
    setPicked(null);
  }, [snapshot]);
  const onDragStop: OnNodeDrag<MapNode> = useCallback(
    (_e, _node, dragged) => {
      // React Flow reports where the pointer is; save where the device landed.
      const landed = drag.current;
      const carried = follow.current;
      drag.current = null;
      setDragging(false);
      follow.current = new Map();
      // Arranging a Wi-Fi group goes on after a drag: its devices are picked again (decision 0062).
      if (arrangingRef.current) setGroup(new Set(arrangeIds.current));
      else setLined(null);
      setGuides({ lines: [], px: 1 });
      setMovingAPs([]);
      const t = topoRef.current;
      // The drop rules (decisions 0054, 0059) are dropRules in layout.ts: carry, move a Wi-Fi group, remove some.
      const groups = new Map<string, Point>();
      for (const c of t?.wifi_groups ?? []) {
        const at = nodesRef.current.find((n) => n.id === c.ap_id)?.position;
        if (at) groups.set(c.ap_id, at);
      }
      const { saves, moved, takeOut } = dropRules({
        dragged: new Map(dragged.map((n) => [n.id, landed?.get(n.id) ?? n.position])),
        carried: new Map([...carried].flatMap(([id, f]) => (landed?.has(id) && landed.has(f.ap) ? [[id, { ap: f.ap, at: landed.get(id)! }] as const] : []))),
        pinned: new Set(t?.nodes.filter((n) => n.wifi_only && n.position).map((n) => n.id)),
        members: members.current,
        groups,
      });
      for (const m of moved) {
        const c = t?.wifi_groups?.find((x) => x.ap_id === m.ap);
        if (!c) continue;
        const next = { by: c.by, count: c.count, gap_x: c.gap_x, gap_y: c.gap_y, dx: m.dx, dy: m.dy };
        groupHere(m.ap, next);
        writes.current++;
        void api
          .saveWiFiGroup(m.ap, next)
          .catch(handleAuthError)
          .finally(() => void (writes.current--));
      }
      for (const { ap, ids } of takeOut) {
        if (askTakeOut(ap, ids)) takeOutOf(ap, ids);
        else ids.forEach((id) => saves.delete(id));
      }
      if (dragBefore.current && (saves.size > 0 || moved.length > 0)) {
        const one = dragged.length === 1 ? t?.nodes.find((n) => n.id === dragged[0]!.id)?.name : "";
        keep(one ? tr("Moved {name}", { name: one }) : tn(dragged.length, "Moved {n} device", "Moved {n} devices"), dragBefore.current);
      }
      dragBefore.current = null;
      const reshape = moved.length > 0 || takeOut.length > 0;
      // An access point that moved: settle its unpinned Wi-Fi devices under it once its place is saved.
      const settle = reshape || (t?.wireless ?? []).some((w) => saves.has(w.ap_id) && !saves.has(w.device_id));
      writes.current++;
      void savePositions(saves)
        .finally(() => void (writes.current--))
        .then(() => settle && void load());
    },
    [savePositions, load, handleAuthError, groupHere, askTakeOut, takeOutOf, keep],
  );

  const relayout = () => {
    if (!topo) return;
    keep(tr("Tidy up"), snapshot());
    say(topo.zones?.length ? tr("Devices outside zones were set out again.") : tr("Every device was set out again."), true);
    setLined(null);
    const drawn = folded(topo, folds);
    const base = drawn.nodes.filter((n) => !n.wifi_only);
    const here = new Set(base.map((n) => n.id));
    const parents = topo.zones?.length ? new Map<string, string>() : undefined;
    const links = [...joins(topo), ...drawn.joins].filter((j) => here.has(j.a.device_id) && here.has(j.b.device_id));
    const ps = treeLayout(base, links, extra, span, parents);
    // A card that was made wider starts at its left edge, not in the middle of its columns.
    for (const [id, p] of ps) ps.set(id, { ...p, x: p.x - (sizeOf(id).w - NODE_W) / 2 });
    if (parents) {
      // Keep assigned cards in place. Counting a client as a full card
      // can make its zone reach into the next switch's column.
      const pills = new Set<string>();
      for (const n of nodesRef.current) {
        if (zones.tree.owner.has(n.id)) ps.set(n.id, n.position);
        if (isPill(n)) pills.add(n.id);
      }
      avoidZones(ps, zonesOf(topo), ps, (id) => pills.has(id) ? PILL : roomOf(id), zones.wifi, parents);
    }
    // The Wi-Fi groups keep their grids and go under their own access points (decision 0059).
    const groups = groupsUnder(topo, ps, roomOf, zones.tree.owner);
    for (const c of groups) {
      const was = topo.wifi_groups?.find((x) => x.ap_id === c.ap_id);
      if (!was || (was.dx === c.dx && was.dy === c.dy)) continue;
      writes.current++;
      void api
        .saveWiFiGroup(c.ap_id, { by: c.by, count: c.count, gap_x: c.gap_x, gap_y: c.gap_y, dx: c.dx, dy: c.dy })
        .catch(handleAuthError)
        .finally(() => void (writes.current--));
    }
    // The folded clients' own old places go with the old layout: unfolded, each is set out beside its device again.
    const old = new Set(folds.flatMap((f) => f.ids.filter((id) => id !== f.at && topo.nodes.find((n) => n.id === id)?.position)));
    const arranged = { ...topo, wifi_groups: groups, nodes: topo.nodes.map((n) => (old.has(n.id) ? { ...n, position: null } : n)) };
    topoRef.current = arranged;
    setTopo(arranged);
    const { pos: air } = onAirPositions({ ...arranged, nodes: drawn.nodes }, (id) => ps.get(id), roomOf, new Map());
    setNodes((ns) => ns.map((n) => ({ ...n, position: ps.get(n.id) ?? air.get(n.id) ?? n.position })));
    // A Wi-Fi device that had been dragged is saved at its new place too, or it would jump back.
    for (const n of topo.nodes) {
      const p = air.get(n.id);
      if (n.position && p) ps.set(n.id, p);
    }
    for (const id of zones.tree.owner.keys()) ps.delete(id);
    savePositions(ps);
    if (old.size > 0) {
      writes.current++;
      void api
        .saveLayout([], [...old])
        .catch(handleAuthError)
        .finally(() => void (writes.current--));
    }
    setTimeout(() => rf.current && fitMap(rf.current, 300), 60);
  };

  // The picked devices that are on the map now.
  const chosen = useMemo(() => shownNodes.filter((n) => group.has(n.id) && !n.hidden).map((n) => n.id), [shownNodes, group]);
  // A folded card stands for its devices. A zone never stores the fold's temporary ID.
  const assignable = useMemo(() => shownNodes.flatMap((n) =>
    group.has(n.id) && !n.hidden && !n.data.device.wifi_only && !zones.tree.owner.get(n.id)?.locked
      ? n.data.fold?.ids ?? [n.id] : []), [shownNodes, group, zones.tree]);
  const movable = chosen.filter((id) => !members.current.has(id) && !zones.tree.owner.get(id)?.locked);
  const clearGroup = () => setGroup(NONE);
  // One device picked is the one whose panel is open: closing the panel, or opening another, drops it. Not the first of
  // several picked with Shift or Ctrl/Cmd: it has no panel.
  useEffect(() => {
    setGroup((g) => {
      if (g.size === 0) return g;
      if (selected && !(g.size === 1 && g.has(selected))) return NONE;
      if (!selected && g.size === 1 && !picking && !pickedSeveral.current) return NONE;
      return g;
    });
  }, [selected, picking, group]);

  // Escape: drop the picked devices; again, leave Select mode.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || document.querySelector(".dropdown-list")) return; // an open menu closes first
      const el = e.target instanceof HTMLElement ? e.target : null;
      if (el && (el.isContentEditable || (el.tagName === "INPUT" && (el as HTMLInputElement).type !== "range") || el.tagName === "TEXTAREA" || el.tagName === "SELECT")) return;
      if (group.size > 0) setGroup(NONE);
      else if (picking) setPicking(false);
      else if (picked) setPicked(null);
      else if (zones.inspection && !selected) zones.restore();
      else if (!selected) setLens(null); // the panel closes first
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [group, picking, picked, selected, zones.inspection]);

  // Set the picked devices out in a grid. `from` is where they stood before Line up, so the settings can be
  // changed over and over without the devices drifting; the new places are kept a moment after the last change.
  const setOut = (g: Grid, ids: string[], from: Map<string, Point>) => {
    const inst = rf.current;
    if (!inst) return;
    // An access point's Wi-Fi devices being arranged are set out as its Wi-Fi group sets them: by name, in
    // cells of one size. The grid is saved for the access point, never the devices' places (decision 0062).
    if (arranging) {
      if (!saved) return;
      const name = (id: string) => topoRef.current?.nodes.find((n) => n.id === id)?.name ?? id;
      // From the access point, not from where its devices stand: it stays on its side as the settings change
      // (`grid` is still the settings before this change).
      const corner = cornerFor(arranging, g, ids);
      const to = groupPositions(ids.map((id) => ({ id, name: name(id), ...CELL })), g, corner);
      setNodes((ns) => ns.map((n) => ({ ...n, position: to.get(n.id) ?? n.position })));
      return saveGroupSoon(arranging, g, corner);
    }
    const items = ids.map((id) => {
      const m = inst.getInternalNode(id)?.measured;
      return { id, ...(from.get(id) ?? { x: 0, y: 0 }), w: m?.width ?? NODE_W, h: m?.height ?? NODE_H };
    });
    saveSoon(gridPositions(items, g), true);
  };
  // The places set out, kept a moment after the last change (Line up's live adjusting).
  const saveSoon = (to: Map<string, Point>, move = false) => {
    if (move) setNodes((ns) => ns.map((n) => ({ ...n, position: to.get(n.id) ?? n.position })));
    if (!saveTimer.current) writes.current++;
    window.clearTimeout(saveTimer.current);
    saveTimer.current = window.setTimeout(() => {
      saveTimer.current = 0;
      void savePositions(to).finally(() => void (writes.current--));
    }, 300);
  };
  // Line up (decisions 0053, 0062). Exactly one access point's Wi-Fi devices picked: it makes them its Wi-Fi
  // group. Otherwise each device's place is saved, but not of Wi-Fi group devices: Select never changes a group.
  const lineUp = () => {
    if (arranging) return makeGroup();
    const ids = movable;
    if (ids.length < 2) return;
    const again = lined && lined.ids.length === ids.length && ids.every((id) => lined.ids.includes(id));
    const from = again ? lined.from : new Map(nodesRef.current.filter((n) => ids.includes(n.id)).map((n) => [n.id, n.position]));
    const t = topoRef.current;
    const unplaced = again
      ? (lined.unplaced ?? [])
      : ids.filter((id) => {
          const n = t?.nodes.find((x) => x.id === id);
          return !!n?.wifi_only && !n.position;
        });
    if (!again) keep(tr("Line up"), snapshot());
    setLined({ ids, from, unplaced });
    setOut(grid, ids, from);
  };
  const changeGrid = (patch: Partial<Grid>) => {
    const next = { ...grid, ...patch };
    if (arranging && saved) keep(tr("Wi-Fi group settings"), snapshot(), `grid:${arranging}`);
    setGrid(next);
    setPref("rackward.grid", JSON.stringify(next));
    if (lined) setOut(next, lined.ids, lined.from);
    else if (arranging && saved) saveGroupSoon(arranging, next, cornerFor(arranging, next, arrangeIds.current)); // stays on its side
  };
  // How big the devices ids are as grid g sets them out, as drawn.
  const groupExtent = (g: Grid, ids: string[]) => {
    if (ids.length === 0) return { w: CELL.w, h: CELL.h };
    const name = (id: string) => topoRef.current?.nodes.find((n) => n.id === id)?.name ?? id;
    const cells = groupPositions(ids.map((id) => ({ id, name: name(id), ...CELL })), g, { x: 0, y: 0 });
    const m = (id: string) => nodesRef.current.find((x) => x.id === id)?.measured;
    return {
      w: Math.max(...ids.map((id) => cells.get(id)!.x + (m(id)?.width ?? CELL.w))),
      h: Math.max(...ids.map((id) => cells.get(id)!.y + (m(id)?.height ?? CELL.h))),
    };
  };
  // An access point's card on the map, as drawn.
  const apBox = (ap: string) => {
    const at = nodesRef.current.find((x) => x.id === ap);
    return { ...(at?.position ?? { x: 0, y: 0 }), w: at?.measured?.width ?? NODE_W, h: at?.measured?.height ?? NODE_H };
  };
  // Where an access point's Wi-Fi group starts: as saved, else centred just under the access point (as its Wi-Fi block
  // is): the devices ids as grid g sets them out, measured as drawn. Never where its devices happen to stand, so one
  // device dropped far away can't drag the grid with it.
  const groupCorner = (ap: string, g: Grid, ids: string[]): Point => {
    const p = apBox(ap);
    const c = topoRef.current?.wifi_groups?.find((x) => x.ap_id === ap);
    if (c) return { x: p.x + c.dx, y: p.y + c.dy };
    return sideCorner("below", p, groupExtent(g, ids));
  };
  // Which side of its access point the Wi-Fi group is on now (decision 0062).
  const groupSide = (ap: string, ids: string[]): Side => sideOf(apBox(ap), { ...groupCorner(ap, grid, ids), ...groupExtent(grid, ids) });
  // Where the Wi-Fi group goes when its settings change from `grid` to g: on the same side of its access point, the
  // middle of the edge facing it where it was, so one centred under it stays so (decision 0062).
  const cornerFor = (ap: string, g: Grid, ids: string[]): Point => {
    const was = { ...groupCorner(ap, grid, ids), ...groupExtent(grid, ids) };
    return keepSide(sideOf(apBox(ap), was), was, groupExtent(g, ids));
  };
  // The frame around a Wi-Fi group (decision 0059): around its devices as its grid sets them out from its corner, so
  // it follows the access point as it moves, named after it. Shown only while it is being arranged and while its
  // access point is dragged. An empty group is framed as one cell.
  // Picked devices that are in a Wi-Fi group: Select's Line up and drag leave them where their group puts them.
  const inGroups = chosen.filter((id) => members.current.has(id)).length;
  // The name of the access point whose Wi-Fi group is being arranged, for the bar.
  const apLabel = (arranging && topo?.nodes.find((n) => n.id === arranging)?.name) || tr("the access point");
  const frames = useMemo(() => {
    const out: { ap: string; x: number; y: number; w: number; h: number; label: string }[] = [];
    const nameOf = (id: string) => topo?.nodes.find((n) => n.id === id)?.name;
    const size = new Map(nodes.map((n) => [n.id, n.measured]));
    const frame = (ap: string, g: Grid, ids: string[]) => {
      const at = groupCorner(ap, g, ids);
      const corner = shift?.ap === ap ? { x: at.x + shift.dx, y: at.y + shift.dy } : at; // the frame being dragged
      const cells = groupPositions(ids.map((id) => ({ id, name: nameOf(id) ?? id, ...CELL })), g, corner);
      const boxes = ids.map((id) => {
        const at = cells.get(id)!;
        const m = size.get(id); // as React Flow measured it
        return { x: at.x, y: at.y, r: at.x + (m?.width ?? CELL.w), b: at.y + (m?.height ?? CELL.h) };
      });
      if (boxes.length === 0) boxes.push({ ...corner, r: corner.x + CELL.w, b: corner.y + CELL.h });
      const x = Math.min(...boxes.map((b) => b.x));
      const y = Math.min(...boxes.map((b) => b.y));
      const n = ids.length;
      const name = nameOf(ap) ?? tr("Access point");
      out.push({ ap, x, y, w: Math.max(...boxes.map((b) => b.r)) - x, h: Math.max(...boxes.map((b) => b.b)) - y, label: tn(n, "{name}'s Wi-Fi group · {n} device", "{name}'s Wi-Fi group · {n} devices", { name }) });
    };
    // The devices being arranged, also while the access point is dragged (the picks are then the access point).
    if (arranging) frame(arranging, grid, arrangeIds.current);
    for (const ap of movingAPs) {
      const c = topo?.wifi_groups?.find((x) => x.ap_id === ap);
      if (c && ap !== arranging) frame(ap, gridOf(c), [...members.current].filter(([, a]) => a === ap).map(([id]) => id));
    }
    return out;
    // nodes: the frames follow the access points as they move.
  }, [arranging, grid, chosen, movingAPs, topo, nodes, shift]);
  // Drag the frame of the Wi-Fi group being arranged to put it anywhere (decision 0062): its devices go along, and
  // where it lands is saved as the group's place relative to its access point. One not kept yet is made there.
  const frameDrag = useRef<{ ap: string; x: number; y: number; zoom: number; from: Map<string, Point>; corner: Point } | null>(null);
  const grabFrame = (e: React.PointerEvent, ap: string) => {
    if (e.button !== 0 || ap !== arranging) return;
    e.preventDefault();
    e.stopPropagation(); // not a box on the map
    e.currentTarget.setPointerCapture(e.pointerId);
    const ids = arrangeIds.current;
    frameDrag.current = {
      ap,
      x: e.clientX,
      y: e.clientY,
      zoom: rf.current?.getZoom() ?? 1,
      from: new Map(nodesRef.current.filter((n) => ids.includes(n.id)).map((n) => [n.id, n.position])),
      corner: groupCorner(ap, grid, ids),
    };
    setShift({ ap, dx: 0, dy: 0 });
  };
  const moveFrame = (e: React.PointerEvent) => {
    const d = frameDrag.current;
    if (!d) return;
    const dx = (e.clientX - d.x) / d.zoom;
    const dy = (e.clientY - d.y) / d.zoom;
    setShift({ ap: d.ap, dx, dy });
    setNodes((ns) =>
      ns.map((n) => {
        const p = d.from.get(n.id);
        return p ? { ...n, position: { x: p.x + dx, y: p.y + dy } } : n;
      }),
    );
  };
  const dropFrame = (e: React.PointerEvent) => {
    const d = frameDrag.current;
    if (!d) return;
    frameDrag.current = null;
    const dx = (e.clientX - d.x) / d.zoom;
    const dy = (e.clientY - d.y) / d.zoom;
    setShift(null);
    if (Math.abs(dx) + Math.abs(dy) < 1) return;
    if (saved) keep(tr("Moved a Wi-Fi group"), snapshot());
    const corner = { x: d.corner.x + dx, y: d.corner.y + dy };
    if (saved) saveGroupSoon(d.ap, grid, corner);
    else setGroupSaved(true, corner);
  };
  // Save the access point's Wi-Fi group a moment after the last change.
  const saveGroupSoon = (ap: string, g: Grid, corner: Point) => {
    const at = nodesRef.current.find((n) => n.id === ap)?.position ?? { x: 0, y: 0 };
    const c = { by: g.by, count: g.count, gap_x: g.gapX, gap_y: g.gapY, dx: Math.round(corner.x - at.x), dy: Math.round(corner.y - at.y) };
    groupHere(ap, c);
    if (!groupTimer.current) writes.current++;
    window.clearTimeout(groupTimer.current);
    groupTimer.current = window.setTimeout(() => {
      groupTimer.current = 0;
      void api
        .saveWiFiGroup(ap, c)
        .catch(handleAuthError)
        .finally(() => void (writes.current--));
    }, 300);
  };
  // Line up while arranging makes the Wi-Fi group: the grid is saved for the access point and its devices' own
  // places are forgotten (they are set out in it from now on). Remove Wi-Fi group: it goes, and they are placed
  // under the access point as before (decisions 0059, 0062).
  const makeGroup = () => setGroupSaved(true);
  const removeGroup = () => setGroupSaved(false);
  // `at`: where to make it (a side, or where its frame was dropped); else where groupCorner says.
  const setGroupSaved = (on: boolean, at0?: Point) => {
    if (!arranging) return;
    const ap = arranging;
    keep(on ? tr("Made a Wi-Fi group") : tr("Removed a Wi-Fi group"), snapshot());
    if (saveTimer.current) {
      window.clearTimeout(saveTimer.current);
      saveTimer.current = 0;
      writes.current--;
    }
    setLined(null);
    const ids = arrangeIds.current;
    const at = new Map(nodesRef.current.map((n) => [n.id, n.position]));
    const corner = at0 ?? groupCorner(ap, grid, ids);
    const base = at.get(ap) ?? { x: 0, y: 0 };
    const settings = { by: grid.by, count: grid.count, gap_x: grid.gapX, gap_y: grid.gapY, dx: Math.round(corner.x - base.x), dy: Math.round(corner.y - base.y) };
    groupHere(ap, on ? settings : null);
    const name = (id: string) => topoRef.current?.nodes.find((n) => n.id === id)?.name ?? id;
    const placed = groupPositions(ids.map((id) => ({ id, name: name(id), ...CELL })), grid, corner);
    writes.current++;
    const done = on
      ? api
          .saveWiFiGroup(ap, settings) // the server lets its devices' own places go in the same write
      : api.deleteWiFiGroup(ap);
    void done
      .catch(handleAuthError)
      .finally(() => void (writes.current--))
      .then(() => load())
      .then(() => {
        if (on) setLined({ ids, from: placed });
      });
  };
  // Put the Wi-Fi group on a side of its access point, centred on it (the bar's Below / Above / Left / Right, decision
  // 0062). One not kept yet is made there.
  const putOnSide = (side: Side) => {
    if (!arranging) return;
    const ids = arrangeIds.current;
    const corner = sideCorner(side, apBox(arranging), groupExtent(grid, ids));
    if (!saved) return setGroupSaved(true, corner);
    keep(tr("Moved a Wi-Fi group"), snapshot());
    const name = (id: string) => topoRef.current?.nodes.find((n) => n.id === id)?.name ?? id;
    const to = groupPositions(ids.map((id) => ({ id, name: name(id), ...CELL })), grid, corner);
    setNodes((ns) => ns.map((n) => ({ ...n, position: to.get(n.id) ?? n.position })));
    saveGroupSoon(arranging, grid, corner);
  };
  // Done arranging: leave Select mode, nothing picked (the bar's Done, or a click elsewhere on the map).
  const finishArrange = () => (setPicking(false), clearGroup());
  // Arrange Wi-Fi devices / Edit Wi-Fi group (an access point's panel): Select mode, every Wi-Fi device on it that isn't
  // taken out picked, and Line up open with the Wi-Fi group's settings. The Wi-Fi devices are shown first.
  const arrange = (ap: string) => {
    setSelected(null);
    startArrange.current = ap;
    if (!showWiFi) toggleWiFi();
    else tick((x) => x + 1);
  };
  // Start arranging access point ap's Wi-Fi group: its Wi-Fi devices picked, the bar with its settings. `open`:
  // unfold Line up's settings (the panel's button asks for them; picks made by hand keep the bar as it is).
  const beginArrange = (t: Topo, ap: string, open: boolean) => {
    if (zones.tree.owner.get(ap)?.locked) return;
    const c = t.wifi_groups?.find((x) => x.ap_id === ap);
    const ids = wifiOf(t, ap);
    arrangeIds.current = ids;
    setArranging(ap);
    setArrangedBy(open ? "button" : "picks");
    setPicking(true);
    setGroup(new Set(ids));
    if (open) setArrangeOpen(!window.matchMedia(PHONE).matches); // on a phone, folded behind Line up… as Select has it (0053)
    if (c) setGrid(gridOf(c));
    setLined(c && ids.length > 0 ? { ids, from: new Map(nodesRef.current.filter((n) => ids.includes(n.id)).map((n) => [n.id, n.position])) } : null);
  };
  useEffect(() => {
    const ap = startArrange.current;
    if (!ap || !topo || !withWiFi.current) return;
    startArrange.current = null;
    beginArrange(topo, ap, true);
  });
  // Picks that are exactly one access point's Wi-Fi devices are its Wi-Fi group being arranged: an existing group
  // (picking one of its devices picks them all), or two or more to make one (decision 0062). In Select mode, or picked
  // with Shift or Ctrl/Cmd (two at least: one device on its own is a plain click, its panel), which then turns Select
  // mode on. With every Wi-Fi device on the map, so none is missed.
  useEffect(() => {
    if (arranging || startArrange.current || !(picking || chosen.length >= 2) || !topo || !withWiFi.current || chosen.length === 0) return;
    const apOf = new Map(topo.wireless.filter((w) => topo.nodes.some((n) => n.id === w.device_id && n.wifi_only)).map((w) => [w.device_id, w.ap_id]));
    const ap = wholeWiFiOf(chosen, apOf, (a) => wifiOf(topo, a));
    if (ap && (chosen.length >= 2 || topo.wifi_groups?.some((c) => c.ap_id === ap))) beginArrange(topo, ap, false);
  }, [chosen, topo, arranging, picking]); // eslint-disable-line react-hooks/exhaustive-deps
  // While arranging, the picks follow the access point's Wi-Fi devices as they join and leave (a scan), so
  // the bar keeps working. A saved Wi-Fi group sets newcomers out itself as the map loads.
  useEffect(() => {
    if (!arranging || startArrange.current || !topo) return;
    if (zones.tree.owner.get(arranging)?.locked) {
      finishArrange();
      return;
    }
    const ids = wifiOf(topo, arranging);
    if (ids.length === arrangeIds.current.length && ids.every((id) => arrangeIds.current.includes(id))) return;
    const name = (id: string) => topo.nodes.find((n) => n.id === id)?.name ?? prevNames.current.get(id) ?? tr("a device");
    const joined = ids.filter((id) => !arrangeIds.current.includes(id)).map(name);
    const left = arrangeIds.current.filter((id) => !ids.includes(id)).map(name);
    const who = (names: string[]) => (names.length > 3 ? tn(names.length, "{n} device", "{n} devices") : names.join(", "));
    setArrangeNote([joined.length > 0 && tr("{names} joined", { names: who(joined) }), left.length > 0 && tr("{names} left", { names: who(left) })].filter(Boolean).join(" · "));
    window.clearTimeout(noteTimer.current);
    noteTimer.current = window.setTimeout(() => setArrangeNote(""), 10_000);
    arrangeIds.current = ids;
    setGroup(new Set(ids));
    if (lined) {
      const corner = groupCorner(arranging, grid, ids);
      setLined({ ids, from: new Map(ids.map((id) => [id, lined.from.get(id) ?? corner])) });
    }
    // On a fresh map only: the rest is read as it stands then.
  }, [topo]);
  // Leaving Select mode, or picking other devices yourself, ends arranging. Not a drag: grabbing the access point
  // (or anything else) makes it the only pick while it moves, and the picks come back when it's dropped.
  useEffect(() => {
    if (!arranging || startArrange.current || drag.current || frameDrag.current) return;
    const same = group.size === arrangeIds.current.length && arrangeIds.current.every((id) => group.has(id));
    if (!picking || !same) (setArranging(null), setArrangeNote(""));
  }, [arranging, picking, group]);
  // Add back to the Wi-Fi group: placed in it again (the server forgets their own places in the same write).
  const addBack = (ap: string, ids: string[]) => {
    outHere(ap, ids, false);
    return Promise.all(ids.map((id) => api.setWiFiGroupOut(ap, id, false))).catch(handleAuthError);
  };
  // A device's panel: Add back to the Wi-Fi group, or Put back under the access point (a Wi-Fi device placed by
  // hand forgets its place and follows its access point again, decision 0062). Then the map is placed anew.
  const backToAP = (ap: string, id: string, inGroup: boolean) => {
    writes.current++;
    void (inGroup ? addBack(ap, [id]) : api.saveLayout([], [id]).catch(handleAuthError))
      .finally(() => void (writes.current--))
      .then(() => load());
  };
  // Take out of the Wi-Fi group (a device's panel): the one way to split a group outside editing it (decision 0062).
  // It is placed under the access point, apart from the group, and can then be moved on its own.
  const takeOutOne = (ap: string, id: string) => {
    outHere(ap, [id], true);
    writes.current++;
    void api
      .setWiFiGroupOut(ap, id, true)
      .catch(handleAuthError)
      .finally(() => void (writes.current--))
      .then(() => load());
  };
  // What the panel of the device that is open says about where a Wi-Fi device is placed: in its access point's
  // Wi-Fi group, taken out of it, placed by hand, or under its access point as the map places it (decision 0062).
  const panelGroup = useMemo(() => {
    if (!selected || !topo || zones.tree.owner.get(selected)?.locked) return {};
    const n = topo.nodes.find((x) => x.id === selected);
    if (n?.kind === "ap") return { arrange: () => arrange(selected), arranged: !!topo.wifi_groups?.some((c) => c.ap_id === selected) };
    const ap = topo.wireless.find((w) => w.device_id === selected)?.ap_id;
    if (!n?.wifi_only || !ap) return {};
    const c = topo.wifi_groups?.find((x) => x.ap_id === ap);
    const apName = topo.nodes.find((x) => x.id === ap)?.name ?? tr("its access point");
    const place: WiFiPlace["place"] = c?.out.includes(selected) ? "out" : n.position ? "hand" : c ? "group" : "auto";
    const onBack = place === "out" ? () => backToAP(ap, selected, true) : place === "hand" ? () => backToAP(ap, selected, false) : undefined;
    const onTakeOut = place === "group" ? () => takeOutOne(ap, selected) : undefined;
    return { wifiPlace: { apName, place, onBack, onTakeOut } satisfies WiFiPlace };
  }, [selected, topo, zones.tree]);
  const zoneHere = selected ? zones.zoneOf(selected) : undefined;
  const panelZone = zoneHere && {
    ...zoneHere,
    onNew: () => zones.create([selected!]),
    onSet: (to?: string) => {
      void zones.assign(selected!, to).then((done) => done && say(done, true));
    },
    onFollow: () => {
      void zones.assign(selected!, undefined, true).then((done) => done && say(done, true));
    },
  };
  // A different set of devices, or a drag, ends the live adjusting.
  useEffect(() => {
    if (arranging) return;
    if (lined && (chosen.length !== lined.ids.length || chosen.some((id) => !lined.ids.includes(id)))) setLined(null);
  }, [chosen, lined, arranging]);

  const scanNow = () => {
    api
      .scan()
      .then(() => (setScan("queued"), scanEnds(90_000)))
      .catch((e) => {
        setScan("error");
        scanEnds(8000);
        handleAuthError(e);
      });
  };

  const togglePorts = () => {
    const v = !showPorts;
    setShowPorts(v);
    setPref("rackward.ports", v ? "on" : "off");
  };
  const toggleWiFi = () => {
    const v = !showWiFi;
    setShowWiFi(v);
    showWiFiRef.current = v;
    setPref("rackward.wifi", v ? "on" : "off");
    refit.current = !handheld && !flyNext.current; // a phone stays where the reader is
    reload();
  };
  const toggleClients = () => {
    const v = !showClients;
    setShowClients(v);
    setPref("rackward.clients", v ? "on" : "off");
  };
  const toggleFold = () => {
    const v = !folding;
    setFolding(v);
    foldingRef.current = v;
    setPref("rackward.fold", v ? "on" : "off");
    setOpenFold(null);
    refit.current = !handheld;
    reload();
  };
  const toggleServers = () => {
    const v = !servers;
    setServers(v);
    serversRef.current = v;
    setPref("rackward.servers", v ? "on" : "off");
    if (topo) takeInventory(topo, inventoryRef.current);
    if (v && showFronts) reload();
  };
  const toggleDetails = () => {
    const v = !showDetails;
    setShowDetails(v);
    setPref("rackward.details", v ? "on" : "off");
  };
  const toggleFeed = () => {
    const v = !feedOpen;
    setFeedOpen(v);
    setPref("rackward.feed", v ? "open" : "closed");
  };

  const counts = useMemo(() => {
    const c = { up: 0, down: 0, unknown: 0, nodata: 0, gone: 0 };
    // The lab's devices: phones shown for their Wi-Fi don't change the tally.
    for (const n of (topo?.nodes ?? []).filter((n) => !n.wifi_only)) {
      c[statusOf(n)]++;
    }
    return c;
  }, [topo]);
  const nameOf = (id: string) => topo?.nodes.find((n) => n.id === id)?.name || tr("this device");
  const vlan = lens?.kind === "vlan" ? ipam?.vlans.find((v) => v.id === lens.id) : undefined;
  const vlanText = useMemo(() => {
    if (!view || !("tags" in view)) return "";
    const n = view.links.size;
    const parts = [vlan?.subnets?.join(", "), tn(n, "{n} cable carries it", "{n} cables carry it"), tn(view.nodes.size, "{n} device", "{n} devices")];
    if (view.oneSided.length > 0) parts.push(tr("{n} only at one end: the other end's port isn't on it", { n: view.oneSided.length }));
    return parts.filter(Boolean).join(" · ");
  }, [view, vlan]);
  // The clicked cable's card.
  const card = useMemo(() => {
    const e = routed.find((x) => x.id === picked);
    const link = e?.type === "link" && !e.data?.fold ? e.data?.links[0] : undefined;
    const from = topo?.nodes.find((n) => n.id === (link?.a.device_id ?? e?.source));
    const to = topo?.nodes.find((n) => n.id === (link?.b.device_id ?? e?.target));
    if (e?.type !== "link" || !e.data?.route || !from || !to) return null;
    const d = e.data;
    // The links as this cable is drawn: end a is its source.
    return { data: d, at: d.route!.mid, color: d.down ? "var(--down)" : d.speedMbps ? speedColor(d.speedMbps) : UNKNOWN_SPEED, from, to };
  }, [routed, picked, topo]);

  const foldShown = useMemo(() => {
    const f = folds.find((x) => x.id === openFold);
    if (!f || !topo) return null;
    const by = new Map(topo.nodes.map((x) => [x.id, x]));
    const port = new Map(topo.links.flatMap((l) => (l.a.device_id === f.on ? [[l.b.device_id, l.a.label] as const] : l.b.device_id === f.on ? [[l.a.device_id, l.b.label] as const] : [])));
    return { on: by.get(f.on)?.name ?? "", rows: f.ids.flatMap((id) => (by.has(id) ? [{ n: by.get(id)!, port: port.get(id) ?? "" }] : [])) };
  }, [openFold, folds, topo]);
  const toggleLegend = () => {
    const v = !legendOpen;
    setLegendOpen(v);
    setPref("rackward.legend", v ? "on" : "off");
  };

  // Close the "Add" menu on any outside click or Escape.
  useEffect(() => {
    if (!addOpen) return;
    const close = () => setAddOpen(false);
    const k = (e: KeyboardEvent) => e.key === "Escape" && close();
    window.addEventListener("click", close);
    window.addEventListener("keydown", k);
    return () => {
      window.removeEventListener("click", close);
      window.removeEventListener("keydown", k);
    };
  }, [addOpen]);

  const noticeBar = notice && (
    <div className="map-notice floating" role="status">
      {notice.text}
      {notice.undo && steps > 0 && (
        <button className="ghost" onClick={() => void undo()}>
          {tr("Undo")}
        </button>
      )}
      <button className="ghost icon-btn" onClick={() => setNotice(null)} aria-label={tr("Close")}>
        <Icon name="close" size={14} />
      </button>
    </div>
  );

  return (
    <div className={`app ${showPorts ? "" : "hide-ports"}`}>
      <PageBar stream={stream} />
      {error && <div className="banner">{error}</div>}

      <main className="main">
        <div
          ref={mapBox}
          className={["map", picking && !touch ? "selecting" : "", far ? "far" : "", tiny ? "tiny" : "", peek ? "peek" : ""].filter(Boolean).join(" ")}
          onClickCapture={edits ? clickAdds : undefined}
          onKeyDown={(e) => {
            // Enter on a focused device or cable opens it, as a click does.
            if (e.key !== "Enter" || !(e.target instanceof Element)) return;
            const id = e.target.getAttribute("data-id");
            if (!id) return;
            const fold = id.replace(/^e:/, "");
            if (fold.startsWith("fold:") && !picking) return (setPicked(null), setSelected(null), setOpenFold(fold));
            if (e.target.classList.contains("react-flow__node") && !picking) (setPicked(null), setSelected(id));
            if (e.target.classList.contains("react-flow__edge")) {
              const edge = routed.find((x) => x.id === id);
              if (edge) clickEdge(edge);
            }
          }}
        >
          <div className="map-top">
          <div className="map-toolbar">
              <div className="map-title floating" title={topo?.last_cycle ? tr("Scanned {when}", { when: dateTime(new Date(topo.last_cycle), undefined, dateLocale) }) : tr("No scan yet")}>
                <h1>{tr("Map")}</h1>
              <div className="stats">
                <span className="stat">
                    <span className="dot dot-up" /> {rich("{n} up", { n: <strong>{counts.up}</strong> })}
                </span>
                {problems.length > 0 && (
                  <button
                    className={`stat-btn ${downs > 0 ? "bad" : "warn"}`}
                    aria-pressed={lens?.kind === "problems"}
                    onClick={() => (lens?.kind === "problems" ? setLens(null) : goProblem(problems[0]))}
                      title={tr("Go through what is down, has an open alert or needs a look")}
                  >
                    <Icon name="alerts" size={14} />
                      {[downs > 0 && tr("{n} down", { n: downs }), problems.length > downs && tr("{n} to check", { n: problems.length - downs })].filter(Boolean).join(" · ")}
                  </button>
                )}
                {counts.nodata > 0 && (
                    <span className="stat" title={tr("Their source doesn't answer: what is shown is what it said last")}>
                      <span className="dot dot-nodata" /> {rich("{n} no data", { n: <strong>{counts.nodata}</strong> })}
                  </span>
                )}
                {inventory.missing.length > 0 && (
                    <span className="stat stat-warn" title={tr("What is shown of them was read before. The map tries again with the next scan.")}>
                      {tr("{names} not read", { names: inventory.missing.join(", ") })}
                  </span>
                )}
                {counts.gone > 0 && (
                  <span className="stat muted">
                      <span className="dot dot-gone" /> {rich("{n} gone", { n: <strong>{counts.gone}</strong> })}
                  </span>
                )}
                {counts.unknown > 0 && (
                    <span className="stat muted" title={tr("No source says whether they are up")}>
                      <span className="dot dot-unknown" /> {rich("{n} unknown", { n: <strong>{counts.unknown}</strong> })}
                  </span>
                )}
                <span className="stat stat-more">
                    {rich("Cables: {n}", { n: <strong>{topo?.links.length ?? 0}</strong> })}
                </span>
                  <span className="stat stat-more muted">{topo?.last_cycle ? tr("scanned {when}", { when: timeAgo(topo.last_cycle) }) : tr("no scan yet")}</span>
              </div>
            </div>
            <div className="map-search floating" onClick={(e) => e.stopPropagation()}>
              <Icon name="search" size={16} />
              <input
                type="search"
                  placeholder={tr("Find by name, IP, MAC, app…")}
                value={query}
                  aria-label={tr("Find a device on the map")}
                onChange={(e) => (setQuery(e.target.value), setQOpen(true))}
                role="combobox"
                aria-expanded={qOpen && q !== ""}
                aria-controls="map-results"
                aria-activedescendant={qOpen && hits[resultAt] ? `map-hit-${resultAt}` : undefined}
                onFocus={() => (setQOpen(true), readHiddenWiFi())}
                onBlur={() => window.setTimeout(() => setQOpen(false), 150)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && hits[resultAt]) pick(hits[resultAt]);
                  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                    e.preventDefault();
                    setQOpen(true);
                    if (hits.length > 0) setResultAt((resultAt + (e.key === "ArrowDown" ? 1 : -1) + hits.length) % hits.length);
                  }
                  if (e.key === "Escape") (setQuery(""), setQOpen(false));
                }}
              />
              {qOpen && q && (
                <ul className="map-results" role="listbox" id="map-results">
                    {hits.length === 0 && <li className="muted">{tr("Nothing matches “{q}”.", { q: query })}</li>}
                  {hits.map((h, i) => (
                    <li key={h.id} id={`map-hit-${i}`} role="option" aria-selected={i === resultAt} ref={i === resultAt ? (el) => el?.scrollIntoView({ block: "nearest" }) : undefined}>
                      <button className={i === resultAt ? "on" : ""} tabIndex={-1} onMouseDown={(e) => e.preventDefault()} onMouseMove={() => i !== resultAt && setResultAt(i)} onClick={() => pick(h)}>
                        <DeviceIcon d={h} className={`mr-icon node-${h.kind}`} />
                        <span className="mr-text">
                          <strong>{h.name || h.mgmt_ip}</strong>
                          <small>{[kindLabel[h.kind] ?? h.kind, ...h.about].filter(Boolean).join(" · ")}</small>
                        </span>
                        <span className={`dot dot-${h.state}`} />
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </div>
            <div className="map-actions floating">
              <ViewMenu
                vlans={ipam && ipam.have.port_vlans > 0 ? ipam.vlans : null}
                vlan={lens?.kind === "vlan" ? lens.id : 0}
                onVLAN={(id) => (setSelected(null), setLens(id ? { kind: "vlan", id } : null))}
                switches={[
                    { label: tr("Clients"), about: tr("Cabled end devices ({n})", { n: clientCount }), on: showClients, toggle: toggleClients },
                    ...(showWiFi || topo?.wifi_more ? [{ label: tr("All Wi-Fi devices"), about: tr("{n} on the access points", { n: topo?.wifi_more ?? 0 }), on: showWiFi, toggle: toggleWiFi }] : []),
                    { label: tr("Fold clients"), about: tr("More than 8 on one switch become one card"), on: folding, toggle: toggleFold },
                    { label: tr("Real fronts"), about: tr("Network ports on routers, switches and grouped servers"), on: showFronts, toggle: () => (setShowFronts(!showFronts), setPref("rackward.fronts", showFronts ? "off" : "on"), reload()) },
                    { label: tr("Server cards"), about: tr("Keep the host and its controller together, even with lists hidden"), on: servers, toggle: toggleServers },
                    { label: tr("Lists on cards"), about: tr("What's running, pools and drives"), on: showDetails, toggle: toggleDetails },
                    { label: tr("Port names"), about: tr("At both ends of a cable, zoomed in"), on: showPorts, toggle: togglePorts },
                    { label: tr("Square cables"), about: tr("Draw cables with right-angle bends"), on: square, toggle: () => (setSquare(!square), setPref("rackward.cables", square ? "straight" : "square")) },
                  ...(square ? [{ label: tr("Bundle cables"), about: tr("Share a path to devices in a row or column"), on: bundleCables, toggle: () => (setBundleCables(!bundleCables), setPref("rackward.bundles", bundleCables ? "off" : "on")) }] : []),
                    ...(topo?.zones?.length ? [{ label: tr("Devices not in a zone"), about: tr("{n} of {all}", { n: loose.length, all: topo.nodes.length }), on: lens?.kind === "unzoned",
                      toggle: () => (setSelected(null), setPicked(null), setLens(lens?.kind === "unzoned" ? null : { kind: "unzoned", at: 0 })) }] : []),
                    { label: tr("Legend"), on: legendOpen, toggle: toggleLegend },
                    ...(handheld ? [] : [{ label: tr("Overview"), about: tr("The whole map, small, in the corner"), on: overview, toggle: () => (setOverview(!overview), setPref("rackward.overview", overview ? "off" : "on")) }]),
                ]}
              >
                {edits && (
                  <div className="mv-start">
                    <StartPageButton page="map" />
                  </div>
                )}
              </ViewMenu>
              {edits && <>
              {touch && (
                    <button className="icon-btn ghost" onClick={() => setMoving(!moving)} aria-pressed={moving} aria-label={tr("Move devices")} title={tr("Move devices (off: a swipe only pans)")}>
                  <Icon name="move" />
                </button>
              )}
              <button
                className="ghost map-btn"
                onClick={() => (setPicking(!picking), picking && clearGroup())}
                aria-pressed={picking}
                    aria-label={tr("Select devices")}
                    title={tr("Pick several devices to move together or line up (Shift-drag a box, Shift-click or Ctrl-click does the same)")}
              >
                <Icon name="check" size={16} />
                    <span className="mb-label">{tr("Select")}</span>
              </button>
                  <button className="ghost map-btn" onClick={relayout} aria-label={tr("Tidy up")} title={topo?.zones?.length ?
                    tr("Set out devices outside zones again. Undo puts them back.") : tr("Set out every device again, automatically. Undo puts them back.")}>
                <Icon name="layout" size={16} />
                    <span className="mb-label">{tr("Tidy up")}</span>
              </button>
              <button
                className="icon-btn ghost"
                onClick={() => void undo()}
                disabled={steps === 0}
                    aria-label={tr("Undo")}
                    title={steps > 0 ? tr("Undo: {what} (Ctrl+Z)", { what: history[history.length - 1]?.label ?? "" }) : tr("Nothing to undo")}
              >
                <Icon name="undo" />
              </button>
              <span className="tb-sep" />
                  <a className="icon-btn ghost map-share" href={href({ page: "showcase", what: "map" })} title={tr("A picture of the map to share (Showcase)")} aria-label={tr("Picture of the map")}>
                <Icon name="share" />
              </a>
              </>}
              <PortMapMenu iconOnly inventory />
              {edits && <>
              <span className="tb-sep" />
              <div className="menu-wrap">
                <button
                  onClick={(e) => {
                    e.stopPropagation();
                    setAddOpen(!addOpen);
                  }}
                      aria-label={tr("Add")}
                  aria-expanded={addOpen}
                  aria-haspopup="menu"
                >
                      <Icon name="plus" size={16} /> <span className="menu-label">{tr("Add")}</span> <Icon name="chevronDown" size={14} className="menu-chev" />
                </button>
                {addOpen && (
                  <div className="menu" role="menu">
                    <button role="menuitem" onClick={() => setAdding("device")}>
                      <Icon name="device" />
                      <span>
                            {tr("Device")}
                            <small>{tr("One no source can see, like a dumb switch")}</small>
                      </span>
                    </button>
                    <button role="menuitem" onClick={() => setAdding("cable")}>
                      <Icon name="cable" />
                      <span>
                            {tr("Cable")}
                            <small>{tr("A connection discovery can't see")}</small>
                      </span>
                    </button>
                    <button role="menuitem" onClick={() => setAdding("wifi")}>
                      <Icon name="wifi" />
                      <span>
                            {tr("Wi-Fi")}
                            <small>{tr("Which access point a device is on")}</small>
                      </span>
                    </button>
                    <button role="menuitem" onClick={() => zones.create(assignable)} disabled={!topo?.nodes.length}>
                      <Icon name="box" />
                      <span>{tr("Create zone")}<small>{tr("Group devices or nest a zone inside another")}</small></span>
                    </button>
                  </div>
                )}
              </div>
                  <button className="primary map-scan" onClick={scanNow} disabled={scan === "queued"} aria-label={scan === "queued" ? tr("Scanning") : tr("Scan now")}>
                <Icon name="scan" size={16} className={scan === "queued" ? "spin" : ""} />{" "}
                    <span className="scan-label">{scan === "queued" ? tr("Scanning…") : phone ? tr("Scan") : tr("Scan now")}</span>
              </button>
              </>}
            </div>
          </div>
            {lens?.kind === "problems" && (
              <LensBar
                tone={problems[problemAt]?.level === "down" ? "bad" : problems.length > 0 ? "warn" : "on"}
                title={problems[problemAt]?.title ?? tr("Nothing needs a look now")}
                at={problemAt}
                of={problems.length}
                onStep={stepProblem}
                onClose={() => setLens(null)}
              >
                {problems[problemAt]?.lines.join(" · ")}
              </LensBar>
            )}
            {lens?.kind === "impact" && (
              <LensBar tone="bad" title={tr("If {name} goes down", { name: nameOf(lens.id) })} onClose={() => setLens(null)}>
                {!impact ? tr("Working it out…") : impact.devices.length + impact.services.length === 0 ? tr("Nothing else depends on it, as far as Rackward can see.") : tr("{what} go down with it.", { what: summary(impact) })} {tr("Click another device to see its own.")}
              </LensBar>
            )}
            {lens?.kind === "vlan" && (
              <LensBar tone="on" title={vlan ? vlanName(vlan) : `VLAN ${lens.id}`} onClose={() => setLens(null)}>
                {vlanText}
              </LensBar>
            )}
            {lens?.kind === "unzoned" && (
              <LensBar
                tone={onZone.size > 0 ? "warn" : "on"}
                title={loose.length === 0 ? tr("Every device is in a zone") : tn(loose.length, "{n} device isn't in a zone", "{n} devices aren't in a zone")}
                at={looseHere >= 0 ? looseHere : undefined}
                of={looseList.length}
                onStep={stepLoose}
                onClose={() => setLens(null)}
                action={edits && addable.length > 0 && (addable.length === 1 ? (
                  <button disabled={addable[0]!.locked} title={addable[0]!.locked ? tr("{name} (locked)", { name: addable[0]!.path }) : addable[0]!.path}
                    onClick={() => void addTo(addable[0]!.ids, addable[0]!.id)}>
                    {tr("Add {n} to {zone}", { n: addable[0]!.ids.length, zone: addable[0]!.name })}
                  </button>
                ) : (
                  <ZoneMenu title={tr("Add the devices to the zone they stand on")} zones={addable.map((z) => ({ ...z, about: tn(z.ids.length, "{n} device", "{n} devices") }))}
                    onPick={(id) => void addTo(addable.find((z) => z.id === id)!.ids, id)} />
                ))}
              >
                {onZone.size > 0 && tn(onZone.size, "{n} card stands on a zone it isn't in.", "{n} cards stand on a zone they aren't in.")}
              </LensBar>
            )}
            {zones.banner(edges)}
            {!zones.inspection && !lens && !card && <SuggestionsCard version={version} onChanged={reload} onSelect={setSelected} />}
          </div>
          {topo && topo.nodes.length === 0 && (
            <div className="map-empty card" role="status">
              <h3>{tr("Your map is empty")}</h3>
              <p className="muted">
                {tr("Rackward hasn't read anything from your network yet. Connect your router, switches or Wi-Fi controller and it draws the map on the next scan, cables and all.")}
              </p>
              {edits && <div className="svc-actions">
                <a className="button primary" href={href({ page: "start" })}>
                  {tr("Get started")}
                </a>
                <a className="button" href={href({ page: "sources" })}>
                  {tr("Add a source")}
                </a>
              </div>}
            </div>
          )}
          <FrontDefs />
          <CoveredPorts.Provider value={covered}>
          <CardEdit.Provider value={cardEditor}>
          <ReactFlow<MapNode, MapEdge>
            ariaLabelConfig={flowLabels}
            nodes={zoneNodes.length ? [...zoneNodes, ...drawnNodes] : drawnNodes}
            edges={routed}
            nodeTypes={nodeTypes}
            edgeTypes={edgeTypes}
            onNodesChange={onChanges}
            onNodeDragStart={onDragStart}
            onNodeDragStop={onDragStop}
            nodeDragThreshold={5}
            nodeClickDistance={5}
            onNodeClick={(e, n) => {
              if (!isDevice(n)) return;
              setPicked(null);
              if (n.data.fold && !picking && !editing) return (setSelected(null), setOpenFold(n.data.fold.id));
              // Editing a Wi-Fi group (from its access point's panel): a click anywhere else finishes it, as Done does.
              if (editing) return (finishArrange(), setSelected(n.id));
              if (lens?.kind === "impact" && !picking) setLens({ kind: "impact", id: n.id });
              // In Select mode, or with Ctrl/Cmd/Shift, a click picks or drops a device and the panel closes.
              setSelected(edits && (picking || e.ctrlKey || e.metaKey || e.shiftKey) ? null : n.id);
            }}
            onPaneClick={() => (setSelected(null), setPicked(null), setOpenFold(null), editing && finishArrange())}
            onSelectionStart={() => (setSelected(null), (boxing.current = true))}
            onSelectionEnd={() => void (boxing.current = false)}
            onSelectionDragStart={(e, ns) => onDragStart(e.nativeEvent, ns[0]!, ns)}
            onSelectionDragStop={(e, ns) => onDragStop(e.nativeEvent, ns[0]!, ns)}
            onNodeMouseEnter={(_, n) => pointAt(n.id)}
            onNodeMouseLeave={() => pointAt(null)}
            onEdgeMouseEnter={(_, e) => !zones.inspection && pointAtCable(e.id)}
            onEdgeMouseMove={zones.inspection ? (_, e) => setHovered(e.id) : undefined}
            onEdgeMouseLeave={() => pointAtCable(null)}
            onEdgeClick={(_, e) => clickEdge(e)}
            onInit={(inst) => {
              rf.current = inst;
            }}
            nodesConnectable={false}
            nodesDraggable={edits && (!touch || moving || picking)}
            {...(edits ? {} : { selectionKeyCode: null, multiSelectionKeyCode: null })}
            selectionOnDrag={picking && !touch}
            panOnDrag={picking && !touch ? [1, 2] : true}
            selectionMode={SelectionMode.Partial}
            deleteKeyCode={null}
            minZoom={MIN_ZOOM}
            maxZoom={MAX_ZOOM}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={2 * GRID} size={1.4} />
            {edits && (picking || chosen.length > 1) && (
              <Panel position="bottom-center" className="map-group floating">
                <div className="map-group-head">
                  <strong>
                    {arranging
                          ? tn(arrangeIds.current.length, "{name}'s Wi-Fi group: {n} device", "{name}'s Wi-Fi group: {n} devices", { name: apLabel })
                      : chosen.length === 0
                            ? tr("Select devices")
                            : tr("{n} selected", { n: chosen.length })}
                  </strong>
                  <span className="map-group-end">
                    {!arranging && assignable.length > 0 && (
                      <button className="ghost" onClick={() => zones.create(assignable)}>{tr("Create zone")}</button>
                    )}
                    {!arranging && assignable.length > 0 && zones.choices.length > 0 && (
                      <ZoneMenu className="ghost" title={tr("Add the selected devices to a zone")} zones={zones.choices}
                        onPick={(id) => void addTo(assignable, id).then((done) => done && clearGroup())} />
                    )}
                    {(movable.length > 1 || arranging) && (
                      <button className="ghost" aria-expanded={arrangeOpen} onClick={() => setArrangeOpen(!arrangeOpen)}>
                            {arrangeOpen ? tr("Hide line up") : tr("Line up…")}
                      </button>
                    )}
                    {chosen.length > 0 && (
                      <button className="ghost" onClick={clearGroup}>
                            {tc("selection", "Clear")}
                      </button>
                    )}
                    {picking && (
                      <button className="ghost" onClick={() => (setPicking(false), clearGroup())}>
                            {tc("button", "Done")}
                      </button>
                    )}
                  </span>
                </div>
                <div className="muted small map-hint">
                  {arranging
                        ? tr("sorted by name · devices that connect later fill in automatically")
                    : chosen.length < 2
                    ? touch
                            ? tr("tap devices to pick them")
                            : tr("drag a box on the map or click devices · right-drag or Space-drag to pan · Esc to finish")
                          : tr("drag one to move them all")}
                </div>
                {!arranging && inGroups > 0 && (
                  <div className="muted small map-note">
                        {tr("{n} in Wi-Fi groups: they stay in their groups and go where their access point goes · Edit Wi-Fi group on an access point changes one", { n: inGroups })}
                  </div>
                )}
                {arranging && arrangeNote && (
                  <div className="small map-note" role="status">
                    {arrangeNote}
                  </div>
                )}
                {(movable.length > 1 || arranging) && arrangeOpen && (
                      <div className="map-arrange" role="group" aria-label={tr("Line up the selected devices")}>
                    <div className="map-arrange-row">
                          <span className="seg" role="group" aria-label={tr("Count")}>
                        <button className={grid.by === "rows" ? "on" : ""} aria-pressed={grid.by === "rows"} onClick={() => changeGrid({ by: "rows" })}>
                              {tr("Rows")}
                        </button>
                        <button className={grid.by === "columns" ? "on" : ""} aria-pressed={grid.by === "columns"} onClick={() => changeGrid({ by: "columns" })}>
                              {tr("Columns")}
                        </button>
                      </span>
                      <span className="stepper">
                            <button className="ghost" aria-label={tr("One fewer")} disabled={grid.count <= 1} onClick={() => changeGrid({ count: grid.count - 1 })}>
                          −
                        </button>
                            <output aria-label={grid.by === "rows" ? tr("Rows") : tr("Columns")}>{arranging ? grid.count : Math.min(grid.count, chosen.length)}</output>
                        <button
                          className="ghost"
                              aria-label={tr("One more")}
                          disabled={grid.count >= (arranging ? 99 : chosen.length)}
                          onClick={() => changeGrid({ count: Math.min(grid.count + 1, arranging ? 99 : chosen.length) })}
                        >
                          +
                        </button>
                      </span>
                          <span className="muted small">{grid.by === "rows" ? tr("as many columns as it takes") : tr("as many rows as it takes")}</span>
                    </div>
                    <div className="map-arrange-row">
                      <label className="gap">
                            <span>{tr("Space across")}</span>
                        <input type="range" min={0} max={GAP_MAX} step={2} value={grid.gapX} onChange={(e) => changeGrid({ gapX: Number(e.target.value) })} />
                        <output>{grid.gapX}px</output>
                      </label>
                      <label className="gap">
                            <span>{tr("Space down")}</span>
                        <input type="range" min={0} max={GAP_MAX} step={2} value={grid.gapY} onChange={(e) => changeGrid({ gapY: Number(e.target.value) })} />
                        <output>{grid.gapY}px</output>
                      </label>
                    </div>
                    {arranging && (
                      <div className="map-arrange-row">
                            <span className="seg" role="group" aria-label={tr("Side of {name}", { name: apLabel })}>
                          {(["above", "below", "left", "right"] as const).map((side) => {
                            const on = saved && groupSide(arranging, arrangeIds.current) === side;
                            return (
                                  <button key={side} className={on ? "on" : ""} aria-pressed={on} onClick={() => putOnSide(side)} title={sides[side].put.replace("{name}", () => apLabel)}>
                                    {sides[side].label}
                              </button>
                            );
                          })}
                        </span>
                            <span className="muted small">{tr("of {name} · or drag its frame anywhere", { name: apLabel })}</span>
                      </div>
                    )}
                    <div className="map-arrange-row">
                      {arranging && saved ? (
                        <>
                              <span className="muted small">{tr("Saved as {name}'s Wi-Fi group: changes apply as you make them.", { name: apLabel })}</span>
                              <button className="ghost" onClick={removeGroup} title={tr("Its Wi-Fi devices are placed under {name} as before", { name: apLabel })}>
                                {tr("Remove Wi-Fi group")}
                          </button>
                        </>
                      ) : arranging ? (
                        <>
                          <button className="primary" onClick={lineUp}>
                                {tr("Line up")}
                          </button>
                              <span className="muted small">{tr("keeps it as {name}'s Wi-Fi group", { name: apLabel })}</span>
                        </>
                      ) : lined ? (
                        <>
                              <span className="muted small">{tr("Lined up: change the settings above and it follows.")}</span>
                          <button className="ghost" onClick={() => void undo()}>
                                {tr("Undo")}
                          </button>
                        </>
                      ) : (
                        <button className="primary" onClick={lineUp}>
                              {tr("Line up")}
                        </button>
                      )}
                    </div>
                  </div>
                )}
              </Panel>
            )}
            <ViewportPortal>
              {frames.filter((f) => !zones.tree.hidden.has(f.ap)).map((f) => {
                // The frame of the Wi-Fi group being arranged is grabbed by its edges or its name (decision 0062);
                // inside it, the map and its devices work as usual. nopan: the map doesn't pan instead.
                const grab = f.ap === arranging;
                const handle = grab
                  ? { onPointerDown: (e: React.PointerEvent) => grabFrame(e, f.ap), onPointerMove: moveFrame, onPointerUp: dropFrame, onPointerCancel: dropFrame }
                  : {};
                return (
                  <div
                    key={f.ap}
                    className={`wifi-frame ${grab ? "grab" : ""} ${shift?.ap === f.ap ? "moving" : ""}`}
                    style={{ left: f.x - FRAME_PAD, top: f.y - FRAME_PAD, width: f.w + 2 * FRAME_PAD, height: f.h + 2 * FRAME_PAD }}
                  >
                    {grab && (["t", "r", "b", "l"] as const).map((edge) => <i key={edge} className={`wifi-frame-edge e-${edge} nopan nodrag`} aria-hidden="true" {...handle} />)}
                        <span className={`wifi-frame-label ${grab ? "nopan nodrag" : ""}`} title={grab ? tr("Drag to put the Wi-Fi group anywhere") : undefined} {...handle}>
                      {grab && <Icon name="move" size={12} />}
                      {f.label}
                    </span>
                  </div>
                );
              })}
              {guides.lines.map((g) => {
                const line = guides.px * 1.5;
                const spare = guides.px * 18; // run a little past the outermost devices
                const at = g.at - line / 2;
                const from = g.from - spare;
                const length = g.to - g.from + 2 * spare;
                return (
                  <div
                    key={g.axis}
                    className="snap-guide"
                    style={g.axis === "x" ? { left: at, top: from, width: line, height: length } : { left: from, top: at, width: length, height: line }}
                  />
                );
              })}
            </ViewportPortal>
            {card && (
              <ViewportPortal>
                <CableCard
                  {...card}
                  ipam={ipam}
                  onOpen={(id) => (setPicked(null), setSelected(id))}
                  onRemoved={() => (setPicked(null), reload())}
                  onClose={() => setPicked(null)}
                />
              </ViewportPortal>
            )}
            <Controls showInteractive={false} showZoom={!(handheld && touch)} showFitView={false}>
                  <ControlButton onClick={() => void (rf.current && fitMap(rf.current, 300))} title={tr("Show the whole map")} aria-label={tr("Show the whole map")}>
                <Icon name="fit" size={15} />
              </ControlButton>
            </Controls>
            {overview && !handheld && (
              <MiniMap
                pannable
                zoomable
                nodeBorderRadius={6}
                nodeClassName={(n) => n.type === "zone" ? "mm-zone" : `mm-${(n as DeviceNode).data.device.kind} mm-${statusOf((n as DeviceNode).data.device)}`}
              />
            )}
          </ReactFlow>
          </CardEdit.Provider>
          </CoveredPorts.Provider>

          {legendOpen && (
            <div className="legend floating" aria-label={tr("Legend")}>
              <div className="legend-title">{tr("Link speed")}</div>
              <div className="lg-speeds">
                {speedBands.map((b) => (
                  <span key={b.label}>
                    <i style={{ background: b.color }} />
                    {b.label}
                  </span>
                ))}
                <span>
                  <i style={{ background: UNKNOWN_SPEED }} />?
                </span>
              </div>
              <div className="legend-title">{tr("Lines")}</div>
              {square && bundleCables && (
                <div>
                  <svg width="34" height="12">
                    <g className="bundle">
                      <line x1="7" y1="6" x2="27" y2="6" className="bundle-rim" />
                      <line x1="7" y1="6" x2="27" y2="6" className="bundle-fill" />
                      <line x1="7" y1="6" x2="27" y2="6" className="bundle-core" />
                    </g>
                  </svg>{" "}
                  {tr("cables to devices that stand lined up")}
                </div>
              )}
              <div>
                <svg width="34" height="8">
                  <line x1="0" y1="4" x2="34" y2="4" className="lg lg-down" />
                </svg>{" "}
                {tc("status", "down")}
              </div>
              <div>
                <svg width="34" height="8">
                  <path d="M1 7 Q 17 -3 33 7" className="lg lg-wifi" />
                </svg>{" "}
                {tr("Wi-Fi, colored by signal")}
              </div>
              <div>
                <svg width="34" height="8">
                  <line x1="0" y1="4" x2="34" y2="4" className="lg lg-usb" />
                </svg>{" "}
                {tr("USB")}
              </div>
              <div className="legend-title">{tr("Devices")}</div>
              <div>
                <span className="node-port">12</span> {tr("the port it is plugged into")}
              </div>
              <div className="lg-kinds">
                {(["router", "switch", "unmanaged", "server", "nas", "ap", "client"] as const).map((k) => (
                  <span key={k} className={`node-${k}`}>
                    <i className="mr-icon">
                      <KindIcon kind={k} />
                    </i>
                    {kindLabel[k]}
                  </span>
                ))}
              </div>
            </div>
          )}


          {!(stacked && selected) && noticeBar}
          <section className={`feed floating ${feedOpen ? "" : "closed"}`}>
            <button className="feed-head" onClick={toggleFeed} aria-expanded={feedOpen}>
              <span className={`feed-pulse ${events[0] && Date.now() - new Date(events[0].ts).getTime() < 10 * 60_000 ? "on" : ""}`} />
              {tr("Recent changes")} {events.length > 0 && <span className="count">{events.length}</span>}
              {!feedOpen && events[0] && <span className="feed-last">{events[0].summary}</span>}
              <Icon name={feedOpen ? "chevronDown" : "chevronRight"} size={16} className="chev" />
            </button>
            {feedOpen && (
              <ul className="events">
                {events.length === 0 && <li className="muted">{tr("No changes recorded yet.")}</li>}
                {events.map((e) => (
                  <li key={e.id} className={e.device_id ? "clickable" : ""} onClick={() => e.device_id && setSelected(e.device_id)}>
                    <span className={`ev ev-${e.kind}`}>{e.kind.replace(/_/g, " ")}</span>
                    <span className="ev-sum">{e.summary}</span>
                    <time className="muted" title={dateTime(new Date(e.ts), undefined, dateLocale)}>
                      {timeAgo(e.ts)}
                    </time>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>

        {/* On a small screen the panel covers the map, and what was just done there can be undone here. */}
        {stacked && selected && noticeBar}
        {!selected && foldShown && <FoldPanel {...foldShown} onOpen={setSelected} onAll={toggleFold} onClose={closeFold} />}
        {selected && (
          <SidePanel
            id={selected}
            version={version}
            nodes={topo?.nodes ?? []}
            onClose={() => setSelected(null)}
            onSelect={setSelected}
            onChanged={reload}
            onBmcSet={placeNear}
            onImpact={() => (stacked && setSelected(null), setLens({ kind: "impact", id: selected }))}
            {...panelGroup}
            zone={panelZone}
          />
        )}
      </main>
      {zones.editor}
      {adding === "device" && (
        <DeviceForm nodes={topo?.nodes ?? []} onClose={() => setAdding("")} onDone={(id) => (setAdding(""), reload(), setSelected(id))} />
      )}
      {adding === "wifi" && <WifiForm onClose={() => setAdding("")} onDone={() => (setAdding(""), reload())} />}
      {adding === "cable" && <CableForm nodes={topo?.nodes ?? []} onClose={() => setAdding("")} onDone={() => (setAdding(""), reload())} />}
    </div>
  );
}
