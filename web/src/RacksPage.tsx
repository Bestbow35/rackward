// Racks (decision 0019): draw 19" or 10" mini racks of any height and mount
// hardware in them. Every item is drawn from the hardware library
// (hardware.ts); linking it to an inventory device adds live status and, for
// switches and servers, live ports.
//
// Three modes (decision 0111). View, the first: click hardware to light up its
// cables and see its health, power and cables beside the racks; new hardware is dragged in from the side lists, as in
// Arrange (decision 0113). Arrange: also drag within the racks; click an item for its form. Cabling: the hardware is locked
// and the racks become a canvas you zoom with the wheel and pan by dragging;
// click a port, then the port it connects to; click a cable to edit it in the
// panel on the right. Zoom is a transform on a fixed layout, so ports never
// change size or move relative to each other.
// U1 is the bottom of a rack; an item fills position .. position+height-1. An
// item on a shelf has the shelf's place. The racks are seen from the front or
// the rear; full-depth gear shows on both, the rest leaves a hint of itself.
// A media box (decision 0154) is a rack of numbered holes, hole 1 lowest, with
// one face; its gear lies flat or stands upright, at the left, middle or right.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type DragEvent, type FormEvent, type ReactNode, type TouchEvent } from "react";
import { api, HttpError, type Asset, type BMC, type CableEnd, type DeviceDTO, type HomeRoom, type Ports, type PowerMeter, type PowerReport, type Rack, type RackCable, type RackItem, type RackItemInput, type RackItemKind, type RackUndo, type TopoLink, type TopoNode } from "./api";
import { bmcKind, controllerCandidates, hasMgmtPort } from "./bmc";
import { panelConflict, placementMessage } from "./RackPlacement";
import { awaitingFace, useRackPorts } from "./rackFaces";
import { kindLabel, statusOf } from "./DeviceNodeView";
import { DeviceIcon } from "./DevicePictureView";
import { tc, tn, tr } from "./i18n";
import { rich } from "./rich";
import { statusText, statusWord } from "./status";
import { Icon } from "./Icons";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";
import { DeviceForm, Modal } from "./ManualTools";
import { PortMapMenu } from "./PortMapExport";
import { PageBar, PageHeader } from "./Shell";
import { BoxFace, DinFace, RackBack, RackFace, SHELF_PLATE, ShelfThing } from "./RackFace";
import { RackInspector, RackOverview } from "./RackInspector";
import {
  canShelve, canSwap, copyLabel, deviceFrom, findItems, freeStarts, fullDepth, handPort, interfaceAt, isShelf, knownLink, MAX_ON_SHELF, modelText, nextPanelID, nudge, onShelf, originOf, panelName, placeAt, plugIntoLink, portOn, rackSize, removeItemQuestion, removeRackQuestion,
  runOf, sideOf, tintsFor, troubleOf, unitAt, unitPitch, upsByDevice, usedUnits, wiresOf, type Face, type Tint, type Tinting,
} from "./rackView";
import { runText, type RunNames } from "./RackRoute";
import { RoomDetails } from "./RoomDetails";
import { RoomGearPorts } from "./RoomGearPorts";
import { RoomCables, roomCount, RoomForm, RoomTiles, type RoomWire } from "./RoomTiles";
import { allGear, findInRooms, offMap, holderOf, holders, intoRoom, placeIn, placeOf, removeRoomQuestion, roomGroups, roomLabel, roomsOfWires, runsOfRoom, textCables, wiresOfRoom } from "./rooms";
import { useTouchDrag } from "./useTouchDrag";
import { hasChassis } from "./faces/chassis";
import { exactOf, gearChoices, gearDepth, gearLibrary, gearName, gearOf, gearPortText, gearPreset, gearUnits, isGear, isNetwork, sizeOf, sockets, useGear, wantGear, type Gear, type GearCategory, type Parts } from "./gear";
import { GearParts } from "./GearParts";
import { deviceKindOf, GearPicker, gearLine, isDevice, PickStep, type GearPickerProps } from "./GearPicker";
import { showing } from "./showing";
import { categories, fitsWidth, kindForDevice, kindNames, matchPreset, presetById, presetFor, presets, type Preset } from "./hardware";
import { closeTo, href, navigate, useViewState, type Route } from "./route";
import { useStream } from "./useStream";
import { BOX_W, boxDraw, boxHoles, colsFor, DEFAULT_HOLES, dinDraw, dinNeeds, edgeOf, edgesFor, fitTo, HOLE_PX, isBox, isDin, MAX_RAILS, oneFaced, rails as railCount, sameColumn, spot, thingsOn, thirdAt, type Across, type Edge, type Mount } from "./boxView";
import { cableHex, colorNames, speedText } from "./cables";
import { buildWires, CableForm, CableLegend, CableOverlay, ExitTo, exitReady, itemName, portName, RouteBuilder, RouteForm, wireColor, type ColorMode, type Exit, type Wire, type WireEnd } from "./RackCables";
import { usePanZoom, useZoom, type PanZoom } from "./usePanZoom";
import { uiScale } from "./uiSize";
import { PHONE, TOUCH, matches, useMedia } from "./usePhone";
import { useCanEdit } from "./role";

const MIN_ZOOM = 0.25;
const MAX_ZOOM = 4;
const DOCK_W = 380; // the cabling panel on the right, px
const WIDE = "(min-width: 1181px)"; // two columns, as in styles.css: the rooms are beside the racks
const maxHeight = 60; // units, for gear in a room

function stored(key: string, fallback: string): string {
  try {
    return localStorage.getItem(key) ?? fallback;
  } catch {
    return fallback;
  }
}
function store(key: string, v: string) {
  try {
    localStorage.setItem(key, v);
  } catch {
    /* storage blocked */
  }
}

const sizes: Record<number, number[]> = { 19: [6, 9, 12, 15, 18, 22, 24, 27, 32, 42, 45, 48], 10: [4, 6, 8, 9, 10, 12, 16] };
const infraKinds = new Set(["router", "switch", "server", "nas", "ap", "unmanaged", "other"]);

function deviceText(n: TopoNode): string {
  return [n.vendor, n.model, n.model_name].filter(Boolean).join(" ");
}

/** A library look for a device: from its model, else from its name (a server named after its model). */
function matchDevice(n: TopoNode): Preset | undefined {
  return matchPreset(deviceText(n)) ?? matchPreset(n.hardware ?? n.name);
}

/** What mounting a device creates: its type, look and height. */
function forDevice(n: TopoNode, catalogU?: number, meter?: PowerMeter): { kind: RackItemKind; preset: string; height: number; ports?: number } {
  const p = matchDevice(n);
  if (p) return { kind: p.kind, preset: p.id, height: p.height };
  // Discovery has no kind for a UPS or a PDU; what reads its power does.
  const kind = meter?.kind === "ups" || meter?.kind === "pdu" ? meter.kind : kindForDevice(n.kind);
  const height = catalogU && catalogU > 0 ? Math.max(1, Math.ceil(catalogU)) : kind === "server" || kind === "storage" || kind === "ups" ? 2 : 1;
  return { kind, preset: "", height, ...(kind === "pdu" && meter?.outlets?.length ? { ports: meter.outlets.length } : {}) };
}

/** How to draw an item: its exact model (a linked device's own goes first), its chosen look, else one matching its device's model, else its type's default. */
function lookFor(it: Pick<RackItem, "kind" | "preset" | "height" | "gear" | "parts">, node?: TopoNode, live?: Ports): Preset {
  const exact = gearOf(it, live, gearLibrary());
  if (exact) return exact;
  // A device can be mounted before its model is picked on the device page.
  // Keep the user's explicit rack look and any hand-edited port layout.
  const fp = live?.faceplate;
  if (!it.gear && !it.preset && fp?.gear && !fp.override?.layout && hasChassis(fp.gear)) {
    const linked = gearOf({ gear: fp.gear }, live, gearLibrary());
    if (linked?.kind === it.kind) return linked;
  }
  if (!it.preset && node) {
    const m = matchDevice(node);
    if (m && m.height === it.height) return m;
  }
  return presetFor(it.kind, it.preset, it.height);
}

/** What mounting a model creates. Its look is drawn from the model; preset stays empty. The model's name is
 * saved as text too: labels, the port map, power and the showcase name an item by it. */
function newFromGear(g: Gear): NewItem {
  return { kind: g.kind, gear: g.id, model: gearName(g), height: gearUnits(g), ports: g.kind === "patch" ? gearPreset(g, undefined, gearLibrary()).ports : undefined, depth: gearDepth(g) ?? "" };
}

/** One device, one model (decision 0119): what was picked in the rack is saved with the device too. */
async function modelToDevice(it: RackItemInput, live: Map<string, Ports>) {
  if (!it.device_id || !it.gear) return;
  const fp = live.get(it.device_id)?.faceplate;
  if ((fp?.gear === it.gear || fp?.override?.model === it.gear.replace(/^nb\//, "")) && JSON.stringify(fp.override?.parts ?? {}) === JSON.stringify(it.parts ?? {})) return;
  await api.saveFaceplate(it.device_id, { model: it.gear, parts: it.parts, layout: fp?.override?.layout ?? null });
}

type NewItem = Omit<RackItemInput, "rack_id" | "position">;
type Drag = { what: "new"; item: NewItem; offset: number } | { what: "item"; item: RackItem; offset: number };
/** Where a drag would land: a free place, on a shelf, or in another item's place (the two swap). */
type Aim = { rack: number; position: number; height: number; ok: boolean; shelf?: RackItem; slot?: number; swap?: RackItem; mount?: Mount; across?: Across; cols?: number };
type Draft = { id?: number; init: Partial<RackItemInput> };
type Pending = { rack: number; item: number; key: string };
type Mode = "view" | "arrange" | "cabling";
const MODE_KEY = "rackward.racks.mode"; // not the key from before View: everyone starts there once
const isMode = (v: string): v is Mode => v === "view" || v === "arrange" || v === "cabling";

const tintNames: Record<Tinting, string> = { status: tr("Status"), power: tr("Power"), ports: tr("Ports in use"), warranty: tr("Warranty") };

export function RacksPage({ target, onLoggedOut }: { target: Extract<Route, { page: "racks" }>; onLoggedOut: () => void }) {
  const [racks, setRacks] = useState<Rack[] | null>(null);
  const [rooms, setRooms] = useState<HomeRoom[]>([]);
  const [roomForm, setRoomForm] = useState<HomeRoom | "new" | null>(null);
  const [overRoom, setOverRoom] = useState(0); // something is dragged over this room
  const [gearPorts, setGearPorts] = useState(0); // Cabling: the gear in a room whose ports are listed
  const [maxUnits, setMaxUnits] = useState(60);
  const [nodes, setNodes] = useState<TopoNode[]>([]);
  const [heights, setHeights] = useState<Map<string, number>>(new Map());
  const [gears, setGears] = useState<Map<string, string>>(new Map()); // device → its exact model
  const [nodesReady, setNodesReady] = useState(false);
  const [err, setErr] = useState("");
  const [toast, setToast] = useState<{ text: string; undo?: boolean } | null>(null);
  const edits = useCanEdit();
  const [lastStep, setUndo] = useState<RackUndo | null>(null);
  const undo = edits ? lastStep : null;
  const [assets, setAssets] = useState<Asset[] | null>(null);
  const [tinting, setTinting] = useState<Tinting>("status");
  const [q, setQ] = useState("");
  const [rackForm, setRackForm] = useState<Rack | "new" | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [tab, setTab] = useState<"devices" | "hardware">("devices");
  const [cables, setCables] = useState<RackCable[]>([]);
  const [colors, setColors] = useState<string[]>(Object.keys(cableHex));
  const [links, setLinks] = useState<TopoLink[]>([]);
  const [bmcs, setBmcs] = useState<BMC[]>([]);
  const [chosen, setModeState] = useViewState<Mode>("mode", () => {
    if (target.item || target.device || target.rack) return "view";
    if (target.mount) return "arrange";
    const m = stored(MODE_KEY, "view");
    return isMode(m) ? m : "view";
  });
  const mode = edits ? chosen : "view";
  const [face, setFace] = useViewState<Face>("face", "front");
  // The hardware selected in View has an address, so it can be linked to.
  const setPicked = useCallback((item: number) => navigate({ page: "racks", item }), []);
  const closePicked = useCallback(() => closeTo({ page: "racks" }), []);
  const [power, setPower] = useState<PowerReport | null>(null);
  const [compact, setCompact] = useState(() => stored("rackward.rackcompact", "off") === "on");
  const [showCables, setShowCables] = useState(() => stored("rackward.rackcables", "on") === "on");
  const [showFound, setShowFound] = useState(() => stored("rackward.rackfound", "on") === "on");
  const [color, setColor] = useState("blue");
  const [pending, setPending] = useState<Pending | null>(null);
  const [wireEdit, setWireEdit] = useState<(Wire & { via?: { panel: number; port: number } }) | null>(null);
  const [colorMode, setColorModeState] = useState<ColorMode>(() => (stored("rackward.rackcolor", "speed") === "color" ? "color" : "speed"));
  const [side, setSide] = useState<"front" | "back">("front");
  const [exitText, setExitText] = useState<Exit | null>(null); // where a cable that "leaves the rack" goes, being filled in
  const [mapping, setMapping] = useState<RackItem | null>(null); // the hardware being added to the map
  const [dockOpen, setDockOpen] = useState(() => !matches(PHONE)); // on a phone it opens when asked for
  const [building, setBuilding] = useState<{ start?: WireEnd } | null>(null); // the route builder is open
  const pickRef = useRef<((item: number, port: string) => void) | null>(null);
  const [picking, setPicking] = useState(false);
  const onPick = useCallback((cb: ((item: number, port: string) => void) | null) => {
    pickRef.current = cb;
    setPicking(!!cb);
  }, []);
  const drag = useRef<Drag | null>(null);
  const [dragging, setDragging] = useState(0);
  const [hover, setHover] = useState<Aim | null>(null);
  const cabling = mode === "cabling";

  const fail = useCallback(
    (e: unknown) => {
      if (e instanceof HttpError && e.status === 401) onLoggedOut();
      else setErr(e instanceof Error ? placementMessage(e.message) : String(e));
    },
    [onLoggedOut],
  );
  const loadRacks = useCallback(
    () =>
      Promise.all([api.racks(), api.bmcs().catch(() => [] as BMC[])])
        .then(([r, b]) => (setRacks(r.racks), setRooms((r.rooms ?? []).map((m) => ({ ...m, items: m.items.map((it) => ({ ...it, height: it.height || 1 })) }))), // no height in a room; 1U if it ever goes in a rack
           setCables(r.cables ?? []), setUndo(r.undo ?? null), r.colors?.length && setColors(r.colors), setMaxUnits(r.max_units || 60), setBmcs(b), setErr("")))
        .catch(fail),
    [fail],
  );
  const loadNodes = useCallback(() => {
    // Extra: the page works without it (a UPS's own state, watts).
    api.power().then(setPower, () => undefined);
    // The map leaves out what nothing is known to connect, such as most of what is on Wi-Fi: the TV in a room is rarely on it.
    return Promise.all([api.topology(), api.deviceList().catch(() => [] as DeviceDTO[])]).then(([t, ds]) => (setNodes([...t.nodes, ...offMap(ds, t.nodes)]), setLinks(t.links))).catch(fail).finally(() => setNodesReady(true));
  }, [fail]);
  useEffect(() => {
    void loadRacks();
    void loadNodes();
    api
      .faceplates()
      .then((r) => {
        setHeights(new Map(r.devices.filter((d) => d.height_u).map((d) => [d.id, d.height_u!])));
        setGears(new Map(r.devices.filter((d) => d.gear).map((d) => [d.id, d.gear!])));
      })
      .catch(() => undefined);
  }, [loadRacks, loadNodes]);

  const { lib, ready: gearReady, error: gearError } = useGear();
  const [netBoxRead, setNetBoxRead] = useState("");
  const gearList = useMemo(() => allGear(racks ?? [], rooms), [racks, rooms]); // in racks and in rooms
  const fromNetBox = gearList.map((it) => it.gear ?? "").filter((id) => id.startsWith("nb/")).join(" ");
  useEffect(() => {
    if (!fromNetBox) return;
    let active = true;
    void wantGear(fromNetBox.split(" "), api.gearFromNetBox).catch(() => undefined).then(() => {
      if (active) setNetBoxRead(fromNetBox);
    });
    return () => { active = false; };
  }, [fromNetBox]);
  const byId = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes]);
  const ups = useMemo(() => upsByDevice(power), [power]);

  /** The UPS or PDU a device is, if its power is read. */
  const meterOf = useMemo(() => {
    const m = new Map<string, PowerMeter>();
    for (const x of [...(power?.meters ?? []), ...(power?.ups ?? [])]) if (x.kind === "ups" || x.kind === "pdu") m.set(x.device_id, x);
    return m;
  }, [power]);
  useEffect(() => {
    if (tinting === "warranty" && !assets) api.assets().then((r) => setAssets(r.items ?? []), fail);
  }, [tinting, assets, fail]);

  // Live ports of every linked device that has any, refreshed after each scan.
  const [scan, setScan] = useState(0);
  const linked = useMemo(
    () =>
      [...new Set(gearList.map((it) => it.device_id ?? "").filter((id) => id && (byId.get(id)?.ports ?? 0) > 0))]
        .sort()
        .join(","),
    [gearList, byId],
  );
  const { live, results } = useRackPorts(linked, scan);
  // Keep the rack in place, but don't draw the wrong sockets while a model is being identified.
  const [timedOut, setTimedOut] = useState(false);
  const faceData = { nodesReady, results, gearPending: !gearReady && !gearError, netBoxPending: fromNetBox !== netBoxRead, models: lib.byId };
  const waiting = new Set<number>();
  for (const r of racks ?? []) for (const it of r.items) {
    const ports = it.device_id ? byId.get(it.device_id)?.ports ?? 0 : 0;
    if (awaitingFace(it, ports, faceData)) waiting.add(it.id);
  }
  const pendingFaces = waiting.size > 0;
  if (timedOut) waiting.clear();
  useEffect(() => {
    if (!pendingFaces) {
      setTimedOut(false);
      return;
    }
    // A stalled request must not leave the rack unusable. A late reply still updates the face.
    const timer = window.setTimeout(() => setTimedOut(true), 3000);
    return () => window.clearTimeout(timer);
  }, [pendingFaces]);
  const stream = useStream({
    onEvents: () => void loadNodes(),
    onCycle: () => (void loadNodes(), setScan((s) => s + 1)),
    onError: () => undefined,
  });

  const mounted = useMemo(() => {
    const m = new Map<string, { item: RackItem }>();
    for (const it of gearList) if (it.device_id) m.set(it.device_id, { item: it });
    return m;
  }, [gearList]);

  const mountedIds = useMemo(() => new Set(mounted.keys()), [mounted]);

  // Management controllers: controller device → the item it manages, and back.
  const { bmcItem, itemBmc } = useMemo(() => {
    const byDev = new Map<string, number>();
    for (const it of gearList) if (it.device_id) byDev.set(it.device_id, it.id);
    const bmcItem = new Map<string, number>();
    const itemBmc = new Map<number, string>();
    for (const b of bmcs) {
      const item = b.host_item_id || (b.host_device_id ? byDev.get(b.host_device_id) : undefined);
      if (!item) continue;
      bmcItem.set(b.device_id, item);
      itemBmc.set(item, b.device_id);
    }
    return { bmcItem, itemBmc };
  }, [gearList, bmcs]);
  /** What an item's management port is called, and whether its controller is up. */
  const mgmtFor = (it: RackItem, p: Preset, node?: TopoNode) => {
    const ctl = itemBmc.get(it.id);
    const c = ctl ? byId.get(ctl) : undefined;
    return {
      kind: bmcKind(p.vendor, it.model, it.preset, node?.vendor, c?.vendor),
      on: !!c && c.present && c.status === "up",
      name: c ? `${c.name}${c.mgmt_ip && c.mgmt_ip !== c.name ? ` (${c.mgmt_ip})` : ""}` : undefined,
    };
  };

  const picked = target.item ?? (target.device ? mounted.get(target.device)?.item.id : undefined) ?? 0;
  const room = rooms.find((r) => r.id === target.room); // its details are open
  const placed = (racks?.length ?? 0) + rooms.length; // racks and rooms, something to show

  const phone = useMedia(PHONE);
  const fitRacks = useFitWidth(phone);
  const touch = useMedia(TOUCH);

  // --- cabling mode: a fixed-height stage with the racks on a pan/zoom canvas ---
  const pz = usePanZoom({ min: MIN_ZOOM, max: MAX_ZOOM, enabled: cabling });
  const { setView, zoomBy, stageRef, canvasRef } = pz;
  const [stageH, setStageH] = useState(600);
  useLayoutEffect(() => {
    if (!cabling) return;
    const fit = () => {
      const el = stageRef.current;
      if (el) setStageH(Math.max(420, Math.round(window.innerHeight - el.getBoundingClientRect().top - 16)));
    };
    fit();
    window.addEventListener("resize", fit);
    return () => window.removeEventListener("resize", fit);
  }, [cabling, racks === null, racks?.length === 0, err, stageRef]); // eslint-disable-line react-hooks/exhaustive-deps
  /** Fit every rack in the free part of the stage ("width": fill the width, top aligned). */
  const fitView = useCallback(
    (how: "all" | "width") => {
      const st = stageRef.current;
      const cv = canvasRef.current;
      if (!st || !cv) return;
      const beside = dockOpen && !matches(PHONE); // on a phone the panel is a sheet at the bottom
      const k = uiScale(); // the panel is drawn at the UI size
      const free = st.clientWidth - (beside ? (DOCK_W + 24) * k : 0) - 32;
      const cw = cv.offsetWidth;
      const ch = cv.offsetHeight;
      if (!cw || !ch) return;
      const sw = free / cw;
      const s = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, how === "all" ? Math.min(sw, (st.clientHeight - 32) / ch) : Math.min(sw, 1.6 * k)));
      setView({ s, x: 16 + Math.max(0, (free - cw * s) / 2), y: how === "all" ? Math.max(16, (st.clientHeight - ch * s) / 2) : 16 });
    },
    [dockOpen, setView, stageRef, canvasRef],
  );
  const fittedOnce = useRef(false);
  useLayoutEffect(() => {
    if (!cabling) {
      fittedOnce.current = false;
      return;
    }
    if (fittedOnce.current || !racks?.length) return;
    fittedOnce.current = true;
    fitView("width");
  }, [cabling, racks, stageH, fitView]);

  // Whatever was half done in the other mode is dropped, also when "back" changes it.
  const modeWas = useRef(mode);
  useEffect(() => {
    if (modeWas.current === mode) return;
    modeWas.current = mode;
    setPending(null);
    setWireEdit(null);
    setExitText(null);
    setBuilding(null);
    setGearPorts(0);
    onPick(null);
  }, [mode, onPick]);
  // "Add hardware": to the list it is dragged from, in place of the details.
  const palRef = useRef<HTMLElement>(null);
  const [calling, setCalling] = useState(0);
  const callPalette = () => {
    if (picked) closePicked();
    setTab("hardware");
    setCalling((n) => n + 1);
  };
  useEffect(() => {
    if (!calling || picked) return;
    palRef.current?.scrollIntoView({ block: "nearest", behavior: "smooth" });
    const t = window.setTimeout(() => setCalling(0), 1600);
    return () => window.clearTimeout(t);
  }, [calling, picked]);
  const setMode = (m: Mode) => {
    setModeState(m);
    store(MODE_KEY, m);
  };
  const toggleCompact = () => (setCompact(!compact), store("rackward.rackcompact", compact ? "off" : "on"));
  const toggleCables = (v: boolean) => (setShowCables(v), store("rackward.rackcables", v ? "on" : "off"));
  const toggleFound = (v: boolean) => (setShowFound(v), store("rackward.rackfound", v ? "on" : "off"));
  const setColorMode = (m: ColorMode) => (setColorModeState(m), store("rackward.rackcolor", m));

  // Keys in cabling mode: Esc steps back, + / - zoom, 0 fits.
  useEffect(() => {
    if (!cabling) return;
    const k = (e: KeyboardEvent) => {
      const typing = (e.target as HTMLElement).closest?.("input, select, textarea");
      if (e.key === "Escape") {
        if (pickRef.current) onPick(null);
        else if (building) setBuilding(null);
        else if (exitText !== null) setExitText(null);
        else if (pending) setPending(null);
        else if (wireEdit) setWireEdit(null);
        else if (gearPorts) setGearPorts(0);
        return;
      }
      if (typing || draft || rackForm || roomForm) return;
      if (e.key === "+" || e.key === "=") zoomBy(1.25);
      else if (e.key === "-") zoomBy(1 / 1.25);
      else if (e.key === "0") fitView("all");
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [cabling, pending, wireEdit, exitText, draft, rackForm, roomForm, gearPorts, zoomBy, fitView, building, onPick]);

  // In View, Esc closes the details; a room's in Arrange too.
  const open = (mode === "view" && !!picked) || (!cabling && !!room);
  useEffect(() => {
    if (!open) return;
    const k = (e: KeyboardEvent) => e.key === "Escape" && !draft && !rackForm && !roomForm && closePicked();
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [open, draft, rackForm, roomForm, closePicked]);

  // Everything to draw, across racks: cables typed in, then discovered links nobody routed.
  const wires = useMemo(
    () => buildWires({ racks: racks ?? [], rooms, cables, links, byId, live, showFound, bmcItem }),
    [racks, rooms, cables, links, byId, live, showFound, bmcItem, lib],
  );
  const itemRack = useMemo(() => {
    const m = new Map<number, number>();
    for (const r of racks ?? []) for (const it of r.items) m.set(it.id, r.id);
    return m;
  }, [racks]);
  const allItems = useMemo(() => new Map(gearList.map((it) => [it.id, it] as const)), [gearList]);
  const where = useMemo(() => holderOf(holders(racks ?? [], rooms)), [racks, rooms]);
  const pickedItem = mode === "view" ? allItems.get(picked) : undefined;
  const panels = useMemo(() => new Set([...allItems.values()].filter((it) => it.kind === "patch").map((it) => it.id)), [allItems]);
  const pickedId = pickedItem?.id;
  const lit = useMemo(() => (cabling ? undefined : pickedId ? wiresOf(wires, pickedId, panels) : room ? wiresOfRoom(wires, room, panels) : undefined), [cabling, pickedId, room, wires, panels]);
  // Keep what is selected in sight: clear of the details on a small screen, or in another rack when followed there.
  useEffect(() => {
    if (pickedId) document.querySelector(`.rk-racks [data-item="${pickedId}"]`)?.scrollIntoView({ block: "nearest", inline: "nearest", behavior: "smooth" });
  }, [pickedId]);
  const roomId = cabling ? undefined : room?.id;
  useEffect(() => {
    if (!roomId) return;
    // A moment later: opened by its address, the racks above it still change size.
    const t = window.setTimeout(() => document.querySelector(`[data-room="${roomId}"]`)?.scrollIntoView({ block: "nearest", behavior: "smooth" }), 250);
    return () => window.clearTimeout(t);
  }, [roomId]);
  /** A port for people: its live name with the faceplate position's ("Port7 (1gb 1)", decision 0083). */
  const portText = (item: number, key: string) => {
    const it = allItems.get(item);
    const lv = it?.device_id ? live.get(it.device_id) : undefined;
    return lv?.ports.find((p) => p.name === key)?.display || (it && gearPortText(gearOf(it, lv, lib), key)) || portName(key, it?.panel_id);
  };
  /** Names for a cable's run, step by step. */
  const runNames: RunNames = {
    name: (item) => itemName(allItems.get(item), byId),
    port: portText,
    panelID: (item) => allItems.get(item)?.panel_id ?? "",
    where: (item) => {
      const it = allItems.get(item);
      const at = where.get(item);
      return it && at ? placeOf(at, it) : "";
    },
    device: (item) => allItems.get(item)?.device_id,
    byId,
    links,
  };
  const drawCables = cabling || showCables;
  const boxes = useMemo(() => new Set((racks ?? []).filter(oneFaced).map((r) => r.id)), [racks]);
  // From the rear only cables with an end there are drawn; the other end goes round to the front.
  const seen = useMemo(() => {
    if (face === "front") return wires;
    const on = (e: WireEnd) => {
      const it = allItems.get(e.item);
      if (it && boxes.has(it.rack_id)) return true; // a box and a wall have one face
      const lv = it?.device_id ? live.get(it.device_id) : undefined;
      return portOn("rear", e, it, it && lookFor(it, it.device_id ? byId.get(it.device_id) : undefined, lv), lv);
    };
    return wires.filter((w) => on(w.a) || (!!w.b && on(w.b)));
  }, [face, wires, allItems, boxes, byId, live, lib]);

  // Cables to a room are drawn only from what is picked (in Cabling, for the cable being edited), and only with the
  // rooms beside the racks. The others show as leaving their rack.
  const beside = useMedia(WIDE);
  const wiresPicked = cabling ? (wireEdit ? wires.filter((w) => w.key === wireEdit.key) : []) : wires.filter((w) => lit?.has(w.key));
  const roomWires: RoomWire[] = !drawCables || !(beside || cabling) ? [] : wiresPicked.filter((w) => seen.includes(w)).flatMap((w) => {
    const [a, b] = [itemRack.get(w.a.item), w.b && itemRack.get(w.b.item)];
    if ((a === undefined) === (b === undefined)) return [];
    const far = a === undefined ? w.a : w.b;
    const to = w.room ?? (far && where.get(far.item)?.room?.id);
    return to ? [{ key: w.key, from: a === undefined ? w.b! : w.a, rack: (a ?? b)!, room: to, color: wireColor(w, colorMode), media: w.media }] : [];
  });
  const linkedRooms = roomsOfWires(wiresPicked, where);

  // Plugs drawn in the front ports of every cable that is drawn.
  const plugs = useMemo(() => {
    const m = new Map<number, Map<string, string>>();
    const put = (item: number, port: string, c: string) => {
      if (!m.has(item)) m.set(item, new Map());
      m.get(item)!.set(port, c);
    };
    for (const w of wires) {
      if (!w.cable && !drawCables) continue;
      const c = wireColor(w, colorMode);
      put(w.a.item, w.a.port, c);
      if (w.b) put(w.b.item, w.b.port, c);
    }
    return m;
  }, [wires, drawCables, colorMode]);

  const wireAt = (item: number, port: string) =>
    wires.find((w) => (w.a.item === item && w.a.port === port) || (w.b?.item === item && w.b.port === port));
  const onPort = (rack: number, it: RackItem, key0: string, iface?: string) => {
    if (!cabling) {
      if (iface && it.device_id) navigate({ page: "device", id: it.device_id, port: iface });
      return;
    }
    // Patch panels have a back: the same port, "r<N>".
    const key = it.kind === "patch" && face === "front" && side === "back" && /^\d+$/.test(key0) ? `r${key0}` : key0;
    // The route builder asked for a port: hand it this one.
    if (pickRef.current) return pickRef.current(it.id, key);
    const existing = wireAt(it.id, key);
    if (!pending) {
      setExitText(null);
      if (existing) return (setWireEdit(existing), setDockOpen(true));
      setWireEdit(null);
      setDockOpen(true);
      return setPending({ rack, item: it.id, key });
    }
    if (pending.item === it.id && pending.key === key) return setPending(null);
    if (existing?.cable) return setErr(tr("{port} already has a cable. Press Esc, then click it to change or remove that cable.", { port: `${itemName(it, byId)} ${portText(it.id, key)}` }));
    const from = pending;
    setPending(null);
    // A live port usually has a discovered link: that link runs through this cable.
    if (existing?.link) {
      const plug = plugIntoLink({ item: from.item, port: from.key }, { item: it.id, port: key }, existing, panels, cables);
      if ("route" in plug) return setWireEdit({ ...plug.route, via: { panel: from.item, port: Number(from.key) } });
      return void act(() => api.patch({ a_item: from.item, a_port: from.key, b_item: it.id, b_port: key, color, ...plug.cable }), tr("Cable added. It's drawn instead of the discovered link."));
    }
    void act(() => api.patch({ a_item: from.item, a_port: from.key, b_item: it.id, b_port: key, color }), tr("Cable added."));
  };
  /** The device and port a cable plugged in here comes from, through patch panels; undefined = not a device. */
  const nearOf = (from: WireEnd): CableEnd | undefined => {
    const o = originOf(from, wires, panels);
    if (!o) return undefined;
    if (o.port === "bmc") {
      const ctl = itemBmc.get(o.item); // a controller is a device of its own
      return ctl ? { device_id: ctl } : undefined;
    }
    const dev = allItems.get(o.item)?.device_id;
    return dev ? { device_id: dev, interface: interfaceAt(o.port, live.get(dev)) || undefined } : undefined;
  };
  /** In Cabling, a room takes the cable in hand: what it ends at there can be said later. */
  const endInRoom = (r: HomeRoom) => {
    if (!pending) return say(tr("Click the port the cable starts at first, then this room."));
    const from = pending;
    setPending(null);
    setExitText(null);
    void act(() => api.patch({ a_item: from.item, a_port: from.key, b_room: r.id, color }), tr("Cable added. It ends in {room}.", { room: r.name }));
  };
  /** The link a cable to a device outside the racks carries: the one already known, else one added by hand, which puts
   * it on the map (decision 0172). The rack cable itself still feeds nothing. */
  const linkTo = async (near: CableEnd, x: Exit, speed?: number) => {
    const far = { device_id: x.device!, interface: x.port || undefined };
    const known = knownLink(links, near, far);
    if (known) return known.id;
    const { id } = await api.addCable(near, far, speed);
    await loadNodes();
    return id;
  };
  const leaveRack = async (x: Exit) => {
    if (!pending || !exitReady(x)) return;
    const from = pending;
    const near = nearOf({ item: from.item, port: from.key });
    setPending(null);
    setExitText(null);
    const cable = { a_item: from.item, a_port: from.key, exit: x.text.trim(), color };
    if (!near || !x.device) return act(() => api.patch(cable), tr("Cable added."));
    await act(async () => {
      await api.patch({ ...cable, link_id: await linkTo(near, x) });
      say(tr("Cable added, and the connection is on the map."));
    });
  };
  /** The hardware became a device: link the two, and move its cables to the device's ports. */
  const mapped = async (it: RackItem, device: string) => {
    setMapping(null);
    await act(async () => {
      const { id, ...rest } = it;
      await api.editItem(id, { ...rest, device_id: device });
      const p = lookFor(it);
      const lv = await api.ports(device);
      const to = (item: number | undefined, port: string | undefined) =>
        item !== id || !port ? undefined : isGear(p) ? interfaceAt(port, lv) || undefined : handPort(port, it.ports || p.ports || 0, lv.ports.length);
      for (const c of cables) {
        const a = to(c.a_item, c.a_port);
        const b = to(c.b_item, c.b_port);
        if (a || b) await api.editPatch(c.id, { color: c.color, label: c.label ?? "", media: c.media ?? "", speed_mbps: c.speed_mbps ?? 0, exit: c.exit ?? "", a_port: a, b_port: b });
      }
      say(tr("Added to the map, and linked to this hardware."));
    });
    await loadNodes();
  };
  // The ports a cable end can be plugged into on an item: its management and
  // network port, a patch panel's fronts and backs, a switch's ports (live, or
  // as drawn), a linked device's physical ports as it reports them.
  const portChoices = (itemId: number) => {
    const it = allItems.get(itemId);
    if (!it) return [];
    const node = it.device_id ? byId.get(it.device_id) : undefined;
    const lv = it.device_id ? live.get(it.device_id) : undefined;
    const pr = lookFor(it, node, lv);
    const out: { name: string; label: string }[] = [];
    if (isGear(pr) && pr.look.t !== "patch") return gearChoices(pr, lv);
    if (hasMgmtPort(pr)) {
      const m = mgmtFor(it, pr, node);
      out.push({ name: "bmc", label: m.name ? tr("{kind} — management port ({name})", { kind: m.kind, name: m.name }) : tr("{kind} — management port", { kind: m.kind }) });
    }
    if (it.device_id && pr.look.t !== "switch" && pr.look.t !== "patch") out.push({ name: "nic", label: tr("Network port (which one isn't known)") });
    if (pr.look.t === "patch") {
      const n = it.ports || pr.ports || 24;
      for (let i = 1; i <= n; i++) out.push({ name: String(i), label: tr("Front {n}", { n: (it.panel_id ?? "") + i }) });
      for (let i = 1; i <= n; i++) out.push({ name: `r${i}`, label: tr("Back of {n}", { n: (it.panel_id ?? "") + i }) });
    }
    const phys = (lv?.ports ?? []).filter((x) => x.physical);
    for (const x of phys)
      out.push({
        name: x.name,
        label: `${x.display || x.name}${x.bond_parent ? ` ${tr("(in {name})", { name: x.bond_parent })}` : ""} · ${x.oper_up ? `${tc("port", "up")}${x.speed_mbps ? ` ${speedText(x.speed_mbps)}` : ""}` : tr("no link")}`,
      });
    if (pr.look.t === "switch" && phys.length === 0) {
      const n = it.ports || pr.ports || 0;
      for (let i = 1; i <= n; i++) out.push({ name: `p${i}`, label: tr("Port {n}", { n: i }) });
      for (let i = 1; i <= (pr.look.sfp ?? 0); i++) out.push({ name: `s${i}`, label: `SFP ${i}` });
    }
    return out;
  };
  /** For a cable on a discovered link: where the link's device now is in the racks, if this
   * route doesn't reach it yet (e.g. it was marked a server's iDRAC after the cable was made). */
  const routeSuggestion = (w: Wire) => {
    const c = w.cable;
    if (!c || !c.link_id || c.b_item) return undefined;
    const l = links.find((x) => x.id === c.link_id);
    if (!l) return undefined;
    const ends = new Set(cables.filter((x) => x.link_id === c.link_id).flatMap((x) => [x.a_item, x.b_item ?? 0]));
    for (const e of [l.a, l.b]) {
      const direct = mounted.get(e.device_id)?.item;
      const host = allItems.get(bmcItem.get(e.device_id) ?? 0);
      const item = host ?? direct;
      if (!item || ends.has(item.id) || (direct && ends.has(direct.id))) continue;
      const port = host ? "bmc" : e.interface || "nic";
      const what = host ? tr("the {kind} of {name}", { kind: mgmtFor(host, lookFor(host), undefined).kind, name: itemName(host, byId) }) : itemName(item, byId);
      return { item: item.id, port, why: tr("{name} is {what}.", { name: byId.get(e.device_id)?.name ?? tr("The other end"), what }) };
    }
    return undefined;
  };
  const onWire = (w: Wire) => {
    if (!cabling || pending || building) return;
    if (w.cable || w.link) (setWireEdit(w), setDockOpen(true));
  };

  const say = (text: string, undoable = false) => {
    const t = { text, undo: undoable };
    setToast(t);
    window.setTimeout(() => setToast((now) => (now === t ? null : now)), undoable ? 8000 : 4000);
  };
  const act = async (f: () => Promise<unknown>, done?: string) => {
    try {
      await f();
      setErr("");
      if (done) say(done, true);
    } catch (e) {
      fail(e);
    }
    await loadRacks();
  };
  const undoLast = useCallback(async () => {
    if (!undo) return;
    try {
      const r = await api.undoRack(undo.id);
      setErr("");
      const t = { text: tr("Undone: {what}.", { what: r.what }) };
      setToast(t);
      window.setTimeout(() => setToast((now) => (now === t ? null : now)), 4000);
    } catch (e) {
      fail(e);
    }
    setWireEdit(null);
    await loadRacks();
    void loadNodes();
  }, [undo, fail, loadRacks, loadNodes]);
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.shiftKey || e.key.toLowerCase() !== "z" || draft || rackForm || roomForm) return;
      if ((e.target as HTMLElement).closest?.("input, select, textarea")) return;
      e.preventDefault();
      void undoLast();
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [undoLast, draft, rackForm, roomForm]);
  const formDone = async (msg: string) => {
    setWireEdit(null);
    await loadRacks();
    say(msg);
  };

  // --- drag and drop (arrange mode) ---
  const startDrag = (e: DragEvent, d: Drag) => {
    drag.current = d;
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData("text/plain", "rackward-rack");
    if (d.what === "item") setDragging(d.item.id);
  };
  const endDrag = () => {
    drag.current = null;
    setDragging(0);
    setHover(null);
    setOverRoom(0);
  };
  const shelfLook = (it: RackItem) => isShelf(it, lookFor(it, it.device_id ? byId.get(it.device_id) : undefined).look);
  /** A thing's size in mm (width, depth, height), when its exact model is known. */
  const mmOf: MMOf = (it) => {
    const fp = it.device_id ? live.get(it.device_id)?.faceplate : undefined;
    return sizeOf(lib.byId.get(it.gear || (it.device_id ? (fp?.gear ?? gears.get(it.device_id)) : "") || ""), fp?.override?.parts ?? it.parts, lib);
  };
  const dinOf = (it: RackItem) => onRail(it, mmOf(it), it.device_id ? live.get(it.device_id) : undefined);
  /** What dropping d at a point of a rack's bay would do. */
  const aim = (d: Drag, x: number, y: number, bay: Element, r: Rack): Aim => {
    const box = bay.getBoundingClientRect();
    const under = unitAt(r.units, box, y);
    const self = d.what === "item" ? d.item.id : 0;
    const own = d.what === "item" && !d.item.shelf_id && !d.item.room_id;
    const boxed = isBox(r);
    const din = isDin(r);
    const from = d.what === "item" ? racks?.find((x) => x.id === d.item.rack_id) : undefined;
    // In a box it goes to the third it is over, the way up it was.
    const mount: Mount = boxed ? (d.item.mount ?? "") : "";
    const across: Across = boxed && d.item.kind !== "shelf" ? thirdAt((x - box.left) / box.width) : "";
    const there = r.items.find((it) => it.id !== self && !it.shelf_id && under >= it.position && under < it.position + it.height && (din || (boxed ? sameColumn(it, { across, cols: 1 }) : sideOf(it) === face || fullDepth(it))));
    if (there && shelfLook(there) && canShelve(d.item.kind) && !(own && onShelf(r, self).length)) {
      const on = onShelf(r, there.id).filter((it) => it.id !== self);
      if (din) {
        const at = (x - box.left) / (box.width / dinWidth(r, dinOf)); // zoomed
        const slot = dinDraw(on.map(dinOf), dinWidth(r, dinOf)).filter((p) => p.left + p.width / 2 < at).length;
        return { rack: r.id, position: there.position, height: 1, ok: on.length < MAX_ON_SHELF, shelf: there, slot };
      }
      const holds = boxed ? boxDraw(there, mmOf(there)) : { left: 0, width: box.width };
      const scale = boxed ? box.width / BOX_W : 1; // zoomed
      const across = ((x - box.left) / scale - holds.left - holds.width * SHELF_PLATE) / (holds.width * (1 - SHELF_PLATE));
      const slot = Math.max(0, Math.min(on.length, Math.floor((face === "rear" ? 1 - across : across) * (on.length + 1))));
      return { rack: r.id, position: there.position, height: there.height, ok: on.length < MAX_ON_SHELF, shelf: there, slot };
    }
    // Holes and U differ: what comes from elsewhere, or off a shelf, is sized again.
    const kept = own && from && (from.form ?? "") === (r.form ?? "");
    const height = boxed
      ? kept ? d.item.height : boxHoles(mmOf(d.item), mount, d.item.kind)
      : d.what === "item" && (d.item.shelf_id || (from && isBox(from))) ? offShelf(d.item) : d.item.height;
    const cols = boxed ? (kept && d.item.cols ? d.item.cols : colsFor(mmOf(d.item), mount, d.item.kind)) : 0;
    const position = Math.max(1, Math.min(r.units - height + 1, under - Math.min(d.offset, height - 1)));
    const at = { ...d.item, height, mount, across, cols, side: boxed ? ("front" as const) : own ? sideOf(d.item) : face };
    if (freeStarts(r, at, self).includes(position)) return { rack: r.id, position, height, ok: true, mount, across, cols };
    if (own && there && d.what === "item" && canSwap(racks ?? [], d.item, there)) return { rack: r.id, position: there.position, height: there.height, ok: true, swap: there, mount: there.mount, across: there.across, cols: there.cols };
    return { rack: r.id, position, height, ok: false, mount, across, cols };
  };
  /** The height of something taken off a shelf: its look's, else 1U. */
  const offShelf = (it: RackItem) => presetById.get(it.preset ?? "")?.height ?? 1;
  // Dropping from the library and duplicating both bypass the item form.
  const mountNew = (it: RackItemInput) => {
    const rack = racks?.find((r) => r.id === it.rack_id);
    return api.mount(it.kind === "patch" && rack ? { ...it, panel_id: nextPanelID(rack.items) } : it);
  };
  const drop = (d: Drag, t: Aim, r: Rack) => {
    if (!t.ok) return;
    const where = `${r.name}, ${spot(r, t.position, t.height, t)}`;
    if (t.swap && d.what === "item") {
      const other = t.swap;
      return void act(() => api.swapItems(d.item.id, other.id), tr("Swapped with {name}.", { name: itemName(other, byId) }));
    }
    const at = fitTo(r, t.shelf
      ? { ...d.item, room_id: 0, spot: "", rack_id: r.id, position: t.position, shelf_id: t.shelf.id, slot: t.slot, mount: "" as const, across: "" as const, cols: 0, edge: "" as const }
      : { ...placeAt({ ...d.item, room_id: 0, spot: "", rack_id: r.id, position: t.position }, { rack_id: r.id, position: t.position, height: t.height, side: d.what === "item" && !d.item.shelf_id && !d.item.room_id ? sideOf(d.item) : face }),
          mount: t.mount ?? "", across: t.across ?? "", cols: t.cols ?? 0, edge: (t.mount ?? "") === (d.item.mount ?? "") ? (d.item.edge ?? "") : ("" as const) });
    const name = t.shelf ? itemName(t.shelf, byId) : where;
    if (d.what === "item") {
      if (d.item.rack_id === r.id && (d.item.shelf_id ?? 0) === (at.shelf_id ?? 0) && (t.shelf ? d.item.slot === t.slot : d.item.position === t.position && (d.item.across ?? "") === (t.across ?? ""))) return;
      const { id, ...rest } = at as RackItem;
      void act(() => api.editItem(id, rest), t.shelf ? tr("Put on {name}.", { name }) : tr("Moved to {place}.", { place: name }));
    } else void act(() => mountNew(at), t.shelf ? tr("Put on {name}.", { name }) : tr("Mounted in {place}.", { place: name }));
  };
  /** Dropped on a room. What stands on a shelf has to come off first: the server says so. */
  const dropIn = (d: Drag, to: HomeRoom) => {
    const name = roomLabel(to, rooms);
    if (d.what === "new") return void act(() => api.mount(intoRoom(d.item, to.id)), tr("Put in {room}.", { room: name }));
    if (d.item.room_id === to.id) return;
    const { id, ...rest } = d.item;
    void act(() => api.editItem(id, intoRoom(rest, to.id)), tr("Put in {room}.", { room: name }));
  };
  const show = (t: Aim | null) =>
    setHover((h) => (h && t && h.rack === t.rack && h.position === t.position && h.ok === t.ok && h.height === t.height && h.shelf?.id === t.shelf?.id && h.slot === t.slot && h.swap?.id === t.swap?.id && h.across === t.across ? h : t));
  const onOver = (e: DragEvent, r: Rack) => {
    if (!drag.current) return;
    const t = aim(drag.current, e.clientX, e.clientY, e.currentTarget, r);
    e.preventDefault();
    e.dataTransfer.dropEffect = t.ok ? "move" : "none";
    show(t);
  };
  const onDrop = (e: DragEvent, r: Rack) => {
    e.preventDefault();
    const d = drag.current;
    const t = d && aim(d, e.clientX, e.clientY, e.currentTarget, r);
    endDrag();
    if (t && d) drop(d, t, r);
  };
  const bayAt = (x: number, y: number) => {
    const bay = document.elementsFromPoint(x, y).map((e) => e.closest(".rk-bay")).find(Boolean);
    const r = bay && racks?.find((k) => k.id === Number(bay.closest<HTMLElement>("[data-rack]")?.dataset.rack));
    return bay && r ? { bay, r } : null;
  };
  const roomAt = (x: number, y: number) => {
    const el = document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-room]");
    return el ? rooms.find((r) => r.id === Number(el.dataset.room)) : undefined;
  };
  const touchDrag = useTouchDrag<Drag>({
    onLift: (d) => d.what === "item" && setDragging(d.item.id),
    onMove: (d, x, y) => {
      const at = bayAt(x, y);
      show(at && aim(d, x, y, at.bay, at.r));
      setOverRoom(roomAt(x, y)?.id ?? 0);
    },
    onDrop: (d, x, y) => {
      const at = bayAt(x, y);
      if (at) return drop(d, aim(d, x, y, at.bay, at.r), at.r);
      const to = roomAt(x, y);
      if (to) dropIn(d, to);
    },
    onEnd: endDrag,
  });

  const newFromDevice = (n: TopoNode): NewItem => {
    const g = lib.byId.get(gears.get(n.id) ?? "");
    return { device_id: n.id, ...(g ? newFromGear(g) : forDevice(n, heights.get(n.id), meterOf.get(n.id))) };
  };
  const newFromPreset = (p: Preset): NewItem => ({ kind: p.kind, preset: p.id, height: p.height, ports: p.ports });
  /** Another one like it, not linked to a device, beside it on a shelf or in the nearest free place. */
  const duplicate = (it: RackItem) => {
    const rest: RackItemInput & { id?: number } = { ...it };
    delete rest.id;
    delete rest.device_id;
    const node = it.device_id ? byId.get(it.device_id) : undefined;
    // Only a model somebody typed or the device reports is stored: a drawing's name is in this user's language.
    const reported = node?.model_name || node?.model || "";
    // A catalogue model already carries its gear ID. Its synthetic "gear:…" key isn't a preset.
    const preset = it.preset || (it.gear || (it.shelf_id && !reported) ? "" : lookFor(it, node).id);
    const copy = { ...rest, preset, model: it.model || reported, label: copyLabel(it.label || node?.name || "", new Set([...allItems.values()].map((x) => itemName(x, byId)))) };
    if (it.room_id) return void act(() => api.mount({ ...copy, panel_id: undefined }), tr("Duplicated in the same room."));
    if (it.shelf_id) return void act(() => mountNew({ ...copy, slot: (it.slot ?? 0) + 1 }), isDin(racks?.find((r) => r.id === it.rack_id) ?? {}) ? tr("Duplicated on the same rail.") : tr("Duplicated on the same shelf."));
    const boxed = boxes.has(it.rack_id); // holes and U differ: a copy stays in its own kind
    for (const r of (racks ?? []).filter((x) => isBox(x) === boxed && !isDin(x)).sort((a, b) => Number(b.id === it.rack_id) - Number(a.id === it.rack_id))) {
      const at = freeStarts(r, it).sort((a, b) => Math.abs(a - it.position) - Math.abs(b - it.position))[0];
      if (at) return void act(() => mountNew({ ...copy, rack_id: r.id, position: at }), tr("Duplicated in {place}.", { place: `${r.name}, ${spot(r, at, it.height, it)}` }));
    }
    setErr(boxed ? tr("No media box has {n} holes free for a copy of {name}.", { n: it.height, name: itemName(it, byId) }) : tr("No rack has {n}U free for a copy of {name}.", { n: it.height, name: itemName(it, byId) }));
  };
  const step = (r: Rack, it: RackItem, up: boolean) => {
    const to = nudge(r, it, up);
    const { id, ...rest } = it;
    if (to) void act(() => api.editItem(id, { ...rest, position: to }), tr("Moved to {place}.", { place: spot(r, to, it.height, it) }));
  };

  // A device page's "mount it": the form, with the device chosen.
  useEffect(() => {
    if (!target.mount || !racks || !placed || !nodes.length) return;
    const n = byId.get(target.mount);
    const at = mounted.get(target.mount)?.item.id ?? bmcItem.get(target.mount);
    navigate(at ? { page: "racks", item: at } : { page: "racks" }, true);
    if (n && !at && !n.bmc_of) setDraft({ init: newFromDevice(n) });
  }, [target.mount, racks, rooms, nodes]); // eslint-disable-line react-hooks/exhaustive-deps
  // A link to one rack: bring it into view.
  const haveRacks = !!racks?.length;
  useEffect(() => {
    if (!target.rack || !haveRacks || showing) return; // a picture shows that rack alone
    const el = document.querySelector(`.rk-racks [data-rack="${target.rack}"]`);
    el?.scrollIntoView({ block: "start", behavior: "smooth" });
    el?.classList.add("called");
    const t = window.setTimeout(() => el?.classList.remove("called"), 2200);
    return () => window.clearTimeout(t);
  }, [target.rack, haveRacks]);

  // --- find and color ---
  const nodeFor = (it: RackItem) => (it.device_id ? byId.get(it.device_id) : undefined);
  const wordsOf = (it: RackItem) => {
    const n = nodeFor(it);
    return [itemName(it, byId), modelText(it, lookFor(it, n), n), n?.vendor, n?.name, n?.mgmt_ip, kindNames[it.kind], n && itemBmc.get(it.id) ? byId.get(itemBmc.get(it.id)!)?.mgmt_ip : ""].filter(Boolean).join(" ");
  };
  // A room itself is its id below zero.
  const hits = cabling ? [] : [...findItems(q, racks ?? [], wordsOf), ...findInRooms(q, rooms, wordsOf)];
  const goHit = () => {
    if (!hits.length) return;
    const next = hits[(hits.indexOf(room ? -room.id : picked) + 1) % hits.length]!;
    const it = allItems.get(next);
    const inRoom = next < 0 ? -next : it?.room_id;
    if (inRoom && (next < 0 || mode !== "view")) return navigate({ page: "racks", room: inRoom });
    if (it && !inRoom && face !== sideOf(it) && !fullDepth(it)) setFace(sideOf(it));
    if (mode === "view") setPicked(next);
    else document.querySelector(`.rk-racks [data-item="${next}"]`)?.scrollIntoView({ block: "center", behavior: "smooth" });
  };
  const tints = cabling || tinting === "status" ? undefined : tintsFor(tinting, racks ?? [], { live, cables, power, assets: assets ?? [], portsOf: (it) => {
    const p = lookFor(it, nodeFor(it), it.device_id ? live.get(it.device_id) : undefined);
    return p.look.t === "switch" ? (it.ports || p.ports || 0) + p.look.sfp : p.look.t === "patch" ? it.ports || p.ports || 24 : 0;
  } });

  const rails = racks?.filter((r) => !oneFaced(r)) ?? [];
  const walls = racks?.filter(isDin) ?? [];
  const cases = racks?.filter(isBox) ?? [];
  const totalUnits = rails.reduce((n, r) => n + r.units, 0);
  const usedU = rails.reduce((n, r) => n + usedUnits(r), 0);
  const counts = [
    rails.length ? `${tn(rails.length, "{n} rack", "{n} racks")} · ${tr("{used} of {total} U used", { used: usedU, total: totalUnits })}` : "",
    cases.length ? `${tn(cases.length, "{n} media box", "{n} media boxes")} · ${tr("{used} of {total} holes used", { used: cases.reduce((n, r) => n + usedUnits(r), 0), total: cases.reduce((n, r) => n + r.units, 0) })}` : "",
    walls.length ? tr("{rails} with {n} on them", { rails: railCount(walls.reduce((n, r) => n + r.units, 0)), n: walls.reduce((n, r) => n + thingsOn(r), 0) }) : "",
    roomCount(rooms),
  ].filter(Boolean).join(" · ");
  // Anything that moves a port on screen: the racks, each item's place and look (which can change
  // when its device's model arrives), and the live ports drawn on it.
  const layoutKey = `${mode}/${face}/${[...waiting].join(",")}/${(racks ?? [])
    .map(
      (r) =>
        `${r.id}:${r.units}:${r.width}:${r.form ?? ""}:${r.items
          .map((it) => {
            const node = it.device_id ? byId.get(it.device_id) : undefined;
            const lv = it.device_id ? live.get(it.device_id) : undefined;
            return `${it.id}@${it.position}+${it.height}:${it.orientation ?? ""}:${it.mount ?? ""}${it.across ?? ""}${it.cols ?? ""}${it.edge ?? ""}/${it.shelf_id ?? ""}.${it.slot ?? ""}:${lookFor(it, node, lv).id}:${JSON.stringify(it.parts ?? "")}:${it.ports}:${lv ? lv.ports.filter((p) => p.physical).map((p) => p.name).join(".") : ""}`;
          })
          .join(",")}`,
    )
    .join(";")}/${rooms.map((r) => `${r.id}${r.name}${r.group ?? ""}${r.items.length}`).join(",")}/${room?.id ?? ""}/${picked}`;
  const typed = wires.filter((w) => w.cable).length;
  const found = wires.length - typed;

  const rackViews = (racks ?? []).map((r) => (
    <RackView
      key={r.id}
      waiting={waiting}
      mgmtFor={mgmtFor}
      r={r}
      room={rooms.find((x) => x.id === r.room_id)}
      byId={byId}
      live={live}
      compact={compact}
      mmOf={mmOf}
      plugs={plugs}
      locked={cabling}
      viewing={mode === "view"}
      dinOf={dinOf}
      face={oneFaced(r) ? "front" : face}
      tints={tints}
      found={q.trim() && !cabling ? hits : undefined}
      onTouchDrag={mode === "arrange" ? touchDrag : undefined}
      onStep={(it, up) => step(r, it, up)}
      picked={pickedItem?.id}
      ups={ups}
      pending={pending?.rack === r.id ? pending : null}
      onPort={(it, key, iface) => onPort(r.id, it, key, iface)}
      dragging={dragging}
      hover={hover?.rack === r.id ? hover : null}
      onEdit={() => setRackForm(r)}
      onItem={(it) => (mode === "view" ? (picked === it.id ? closePicked() : setPicked(it.id)) : setDraft({ id: it.id, init: it }))}
      onFree={(position, across) => setDraft({ init: { rack_id: r.id, position, side: oneFaced(r) ? "front" : face, across } })}
      onDragStart={startDrag}
      onDragEnd={endDrag}
      onOver={(e) => onOver(e, r)}
      onLeave={() => setHover(null)}
      onDrop={(e) => onDrop(e, r)}
    />
  ));
  const overlay = (
    <CableOverlay
      // Re-measure from an empty SVG so the old height can't keep a compact rack's scroll area tall.
      key={compact ? "compact" : "scaled"}
      wires={waiting.size ? seen.filter((w) => !waiting.has(w.a.item) && (!w.b || !waiting.has(w.b.item))) : seen}
      elsewhere={new Set(roomWires.map((w) => w.key))}
      all={wires}
      panels={panels}
      names={runNames}
      tips={!pending && !picking}
      taps={mode === "view"}
      behind={face === "rear"}
      itemRack={itemRack}
      mode={colorMode}
      layoutKey={layoutKey}
      interactive={cabling && !pending}
      active={wireEdit?.key}
      lit={lit}
      onWire={onWire}
    />
  );
  // What to mount, to drag onto a rack: beside the racks in View and Arrange (decision 0113).
  const palette = (
    <aside className={`card rk-pal ${calling ? "called" : ""}`} ref={palRef} aria-label={tr("Hardware to add")}>
      <div className="seg rk-tabs" role="tablist">
        <button role="tab" aria-pressed={tab === "devices"} aria-selected={tab === "devices"} onClick={() => setTab("devices")}>
          {tr("Your devices")}
        </button>
        <button role="tab" aria-pressed={tab === "hardware"} aria-selected={tab === "hardware"} onClick={() => setTab("hardware")}>
          {tr("Hardware library")}
        </button>
      </div>
      {tab === "devices" ? (
        <DeviceList
          nodes={nodes.filter((n) => !n.bmc_of && !mounted.has(n.id))}
          lookOf={newFromDevice}
          onTouchDrag={(e, n) => {
            const it = newFromDevice(n);
            touchDrag(e, { what: "new", item: it, offset: it.height - 1 }, n.name || n.mgmt_ip || "device");
          }}
          onDrag={(e, n) => {
            const it = newFromDevice(n);
            startDrag(e, { what: "new", item: it, offset: it.height - 1 });
          }}
          onEnd={endDrag}
          onMount={(n) => setDraft({ init: newFromDevice(n) })}
        />
      ) : (
        <Library
          onTouchDrag={(e, p) => touchDrag(e, { what: "new", item: newFromPreset(p), offset: p.height - 1 }, p.name)}
          onDrag={(e, p) => startDrag(e, { what: "new", item: newFromPreset(p), offset: p.height - 1 })}
          onEnd={endDrag}
          onPick={(p) => setDraft({ init: newFromPreset(p) })}
          gear={{
            start: (e, g) => startDrag(e, { what: "new", item: newFromGear(g), offset: gearUnits(g) - 1 }),
            touch: (e, g) => touchDrag(e, { what: "new", item: newFromGear(g), offset: gearUnits(g) - 1 }, gearName(g)),
            end: endDrag,
            enabled: !matches(TOUCH),
          }}
          onGear={(g) => setDraft({ init: newFromGear(g) })}
        />
      )}
      <p className="rk-hint">
        {mode === "view"
          ? touch
            ? tr("Hold something for a moment, then drag it onto a rack or a shelf, or tap an empty slot.")
            : tr("Drag onto a rack or a shelf, or click an empty slot. To move what is already mounted, use Arrange hardware.")
          : touch
            ? tr("Hold something for a moment, then drag it onto a rack, or tap an empty slot. Tap anything mounted to change it.")
            : tr("Drag onto a rack or a shelf, or click an empty slot. Drop something on another item to swap them. Click anything mounted to change it, or move it with the up and down arrow keys.")}
      </p>
    </aside>
  );
  const roomTiles = rooms.length > 0 && (
    <RoomTiles
      rooms={rooms}
      racks={racks ?? []}
      byId={byId}
      nameOf={(it) => itemName(it, byId)}
      picked={cabling ? undefined : room?.id}
      linked={linkedRooms}
      found={q.trim() && !cabling ? hits : undefined}
      over={overRoom}
      cabling={cabling}
      onRoom={(r) => (cabling ? endInRoom(r) : r.id === room?.id ? closePicked() : navigate({ page: "racks", room: r.id }))}
      onGear={(it) => (setWireEdit(null), setGearPorts(it.id), setDockOpen(true))}
      onAdd={edits && !cabling ? () => setRoomForm("new") : undefined}
      onOver={edits && !cabling ? (e, r) => {
        if (!drag.current) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "move";
        setOverRoom(r.id);
      } : undefined}
      onLeave={() => setOverRoom(0)}
      onDrop={edits && !cabling ? (e, r) => {
        e.preventDefault();
        const d = drag.current;
        endDrag();
        if (d) dropIn(d, r);
      } : undefined}
      details={room && !cabling && (
        <RoomDetails
          key={room.id}
          room={room}
          racks={(racks ?? []).filter((r) => r.room_id === room.id)}
          byId={byId}
          nameOf={(it) => itemName(it, byId)}
          runs={runsOfRoom(wires, room, panels)}
          names={runNames}
          panels={panels}
          text={textCables(room, rooms, cables)}
          onGear={(it) => (mode === "view" ? setPicked(it.id) : setDraft({ id: it.id, init: it }))}
          onAdd={edits ? () => setDraft({ init: { room_id: room.id } }) : undefined}
          onEdit={edits ? () => setRoomForm(room) : undefined}
          onLink={edits ? () => void act(async () => {
            for (const c of textCables(room, rooms, cables)) await api.editPatch(c.id, { color: c.color, label: c.label ?? "", media: c.media ?? "", speed_mbps: c.speed_mbps ?? 0, exit: c.exit ?? "", b_room: room.id });
          }, tr("Linked to {room}.", { room: room.name })) : undefined}
          onClose={closePicked}
          {...(mode === "arrange" && {
            onDrag: (e: DragEvent, it: RackItem) => startDrag(e, { what: "item", item: it, offset: 0 }),
            onTouchDrag: (e: TouchEvent, it: RackItem) => touchDrag(e, { what: "item", item: it, offset: 0 }, itemName(it, byId)),
            onDragEnd: endDrag,
          })}
        />
      )}
    />
  );
  // The racks take the width they need; the rooms get the rest (styles.css, .rk-layout.has-rooms).
  const racksWide = (racks ?? []).reduce((n, r) => n + rackSize(r, compact, isDin(r) ? dinWidth(r, dinOf) : 0).W + 24, 8) * uiScale();
  const pickedNode = pickedItem?.device_id ? byId.get(pickedItem.device_id) : undefined;
  /** With rooms, the column beside the racks holds them too: under the details of what is picked, above the lists. */
  const besideRooms = (rest: ReactNode) =>
    !rooms.length ? rest : <div className="rk-side">{pickedItem ? <>{rest}{roomTiles}</> : <>{roomTiles}{rest}</>}</div>;
  const pendingName = pending ? `${itemName(allItems.get(pending.item), byId)}, ${portText(pending.item, pending.key)}` : "";

  return (
    <div className="page">
      <PageBar stream={stream} />
      <main className="page-body">
        <PageHeader
          title={tr("Racks")}
          sub={
            racks && placed > 0
              ? `${counts} · ${tr("{n} linked to a device", { n: mounted.size })} · ${tn(typed, "{n} cable", "{n} cables")}`
              : edits ? tr("Draw your racks and mount your hardware in them.") : ""
          }
        >
          <PortMapMenu />
          {edits && !cabling && (
            <>
              <button onClick={callPalette} disabled={!placed} title={tr("Show the list to drag hardware from")}>
                <Icon name="plus" size={16} /> {tr("Add hardware")}
              </button>
              {!rooms.length && (
                <button onClick={() => setRoomForm("new")} title={tr("For gear that isn't in a rack, and for where cables go")}>
                  <Icon name="home" size={16} /> {tr("Add a room")}
                </button>
              )}
              <button className="primary" onClick={() => setRackForm("new")}>
                <Icon name="rack" size={16} /> {tr("New rack")}
              </button>
            </>
          )}
        </PageHeader>
        {err && (
          <p className="error" role="alert">
            {err}{" "}
            <button className="linklike" onClick={() => setErr("")}>
              {tr("dismiss")}
            </button>
          </p>
        )}
        {toast && (
          <div className="toast" role="status">
            <span className="dot dot-up" /> {toast.text}
            {toast.undo && undo && (
              <button className="linklike" onClick={() => void undoLast()}>
                {tr("Undo")}
              </button>
            )}
          </div>
        )}

        {racks && placed > 0 && (
          <div className="rk-toolbar">
            {edits && <span className="seg rk-mode" role="group" aria-label={tr("Mode")}>
              <button aria-pressed={mode === "view"} onClick={() => setMode("view")} title={tr("Look: click hardware for its health, power and cables")}>
                <Icon name="eye" size={15} /> {tr("View")}
              </button>
              <button aria-pressed={mode === "arrange"} onClick={() => setMode("arrange")} title={tr("Mount, move and edit hardware")}>
                <Icon name="rack" size={15} /> {tr("Arrange hardware")}
              </button>
              <button aria-pressed={cabling} onClick={() => setMode("cabling")} title={tr("Hardware locked: zoom, pan and patch cables")}>
                <Icon name="cable" size={15} /> {tr("Cabling")}
              </button>
            </span>}
            {rails.length > 0 && <span className="seg" role="group" aria-label={tr("Side of the racks")}>
              <button aria-pressed={face === "front"} onClick={() => setFace("front")}>
                {tr("Front")}
              </button>
              <button aria-pressed={face === "rear"} onClick={() => setFace("rear")} title={tr("From behind: patch panel backs, servers' network ports and rear-mounted gear")}>
                {tr("Rear")}
              </button>
            </span>}
            {rails.length > 0 && (
              <button
                aria-pressed={compact}
                className={compact ? "primary" : undefined}
                onClick={toggleCompact}
                title={compact ? tr("Restore rack proportions") : tr("Show more rack units by reducing their height")}
              >
                <Icon name={compact ? "check" : "rack"} size={15} /> {tr("Compact view")}
              </button>
            )}
            {edits && <button className="small-btn" disabled={!undo} onClick={() => void undoLast()} title={undo ? tr("Undo: {what} (Ctrl+Z)", { what: undo.what }) : tr("Nothing to undo")}>
              <Icon name="undo" size={15} /> {tr("Undo")}
            </button>}
            {cabling ? (
              <>
                <ZoomControl pz={pz} fitView={fitView} />
                <span className="seg" role="group" aria-label={tr("Color cables by")}>
                  <button aria-pressed={colorMode === "speed"} onClick={() => setColorMode("speed")} title={tr("Color by link speed; line by cable type")}>
                    {tr("Speed & type")}
                  </button>
                  <button aria-pressed={colorMode === "color"} onClick={() => setColorMode("color")} title={tr("Each cable in its own color")}>
                    {tr("Cable color")}
                  </button>
                </span>
                <label className="check">
                  <input type="checkbox" checked={showFound} onChange={(e) => toggleFound(e.target.checked)} /> {tr("Discovered links")}
                </label>
                <span className="spacer" />
                <span className="muted small rk-hint-inline">
                  {touch ? tr("Pinch to zoom · drag to move around · tap a port to patch") : tr("Scroll to zoom · drag to move around · click a port to patch")}
                </span>
              </>
            ) : (
              <>
                <label className="check">
                  <input type="checkbox" checked={showCables} onChange={(e) => toggleCables(e.target.checked)} /> {tr("Show cables")}
                </label>
                {showCables && (
                  <label className="check">
                    <input type="checkbox" checked={showFound} onChange={(e) => toggleFound(e.target.checked)} /> {tr("Discovered links")}
                  </label>
                )}
                <label className="rk-color">
                  {tr("Color by")}
                  <select value={tinting} onChange={(e) => setTinting(e.target.value as Tinting)}>
                    {(Object.keys(tintNames) as Tinting[]).map((t) => (
                      <option key={t} value={t}>
                        {tintNames[t]}
                      </option>
                    ))}
                  </select>
                </label>
                <span className="spacer" />
                <form className="rk-search rk-findbox" role="search" onSubmit={(e) => (e.preventDefault(), goHit())}>
                  <Icon name="search" size={15} />
                  <input type="search" placeholder={tr("Find in the racks")} value={q} onChange={(e) => setQ(e.target.value)} aria-label={tr("Find in the racks")} title={tr("Name, model, address or rack. Enter goes to the next one.")} />
                  {q.trim() && <span className="muted small">{hits.length ? tr("{n} found", { n: hits.length }) : tc("rack search", "none")}</span>}
                </form>
              </>
            )}
          </div>
        )}
        {racks && placed === 0 ? (
          <section className="card empty">
            <Icon name="rack" size={44} />
            <h3>{tr("No racks yet")}</h3>
            {edits && <><p>{tr("Create a rack (a full 19″ rack or a 10″ mini rack) or a media box, say how big it is, then drag your hardware into it.")}</p>
            <p>{tr("A room holds what isn't in a rack: the TV, a speaker, the switch in the office. You can start with either.")}</p>
            <button className="primary" onClick={() => setRackForm("new")}>
                <Icon name="plus" size={16} /> {tr("Create your first rack")}
            </button>{" "}
            <button onClick={() => setRoomForm("new")}>
                <Icon name="home" size={16} /> {tr("Add a room")}
            </button></>}
          </section>
        ) : (
          racks &&
          (cabling ? (
            <div
              key="stage"
              className={`rk-stage ${pending || picking ? "has-pending" : ""} ${picking ? "picking" : ""}`}
              ref={pz.stage}
              style={{ height: stageH }}
              onClick={(e) => {
                // A click on the empty background (not a port, cable or the panel) puts the cable in hand down.
                const t = e.target as Element;
                if (t === e.currentTarget || t === canvasRef.current) {
                  if (pending) (setPending(null), setExitText(null));
                }
              }}
            >
              <div className="rk-canvas" ref={pz.canvas}>
                {overlay}
                {roomWires.length > 0 && <RoomCables wires={roomWires} layoutKey={layoutKey} />}
                {rackViews}
                {roomTiles}
              </div>
              {dockOpen ? (
                <aside className="rk-dock" data-nopan aria-label={tr("Cabling panel")}>
                  {building ? (
                    <RouteBuilder
                      start={building.start}
                      racks={racks}
                      rooms={rooms}
                      cables={cables}
                      byId={byId}
                      colors={colors}
                      portChoices={portChoices}
                      portText={portText}
                      nearOf={nearOf}
                      linkTo={linkTo}
                      mounted={mountedIds}
                      onPick={onPick}
                      armed={picking}
                      onClose={() => (setBuilding(null), onPick(null))}
                      onDone={async (msg) => {
                        setBuilding(null);
                        onPick(null);
                        await loadRacks();
                        say(msg);
                      }}
                    />
                  ) : wireEdit && wireEdit.cable ? (
                    <CableForm
                      key={wireEdit.key}
                      wire={wireEdit}
                      racks={racks}
                      rooms={rooms}
                      byId={byId}
                      suggest={routeSuggestion(wireEdit)}
                      colors={colors}
                      ends={[
                        `${itemName(allItems.get(wireEdit.a.item), byId)}, ${portText(wireEdit.a.item, wireEdit.a.port)}`,
                        wireEdit.b ? `${itemName(allItems.get(wireEdit.b.item), byId)}, ${portText(wireEdit.b.item, wireEdit.b.port)}` : wireEdit.room ? (wireEdit.exit ?? "") : tr("leaves the rack: {where}", { where: wireEdit.exit ?? "" }),
                      ]}
                      portChoices={portChoices}
                      portText={portText}
                      onClose={() => setWireEdit(null)}
                      onDone={formDone}
                      onStored={loadRacks}
                    />
                  ) : wireEdit && wireEdit.link ? (
                    <RouteForm
                      key={`${wireEdit.key}/${wireEdit.via?.panel ?? ""}:${wireEdit.via?.port ?? ""}`}
                      wire={wireEdit}
                      via={wireEdit.via}
                      racks={racks}
                      rooms={rooms}
                      cables={cables}
                      byId={byId}
                      colors={colors}
                      portChoices={portChoices}
                      portText={portText}
                      onClose={() => setWireEdit(null)}
                      onDone={formDone}
                    />
                  ) : gearPorts && allItems.has(gearPorts) ? (
                    <RoomGearPorts
                      key={gearPorts}
                      name={itemName(allItems.get(gearPorts), byId)}
                      choices={portChoices(gearPorts)}
                      cableAt={(port) => wireAt(gearPorts, port)?.about}
                      from={pending && pending.item !== gearPorts ? pendingName : undefined}
                      onPort={(port) => (setGearPorts(0), onPort(0, allItems.get(gearPorts)!, port))}
                      onClose={() => setGearPorts(0)}
                    />
                  ) : (
                    <div className="dock-body">
                      <header className="dock-head">
                        <h3>{pending ? tr("Cable in hand") : tr("Cabling")}</h3>
                        <button className="icon-btn ghost" onClick={() => setDockOpen(false)} title={tr("Hide this panel")} aria-label={tr("Hide panel")}>
                          <Icon name="chevronRight" size={16} />
                        </button>
                      </header>
                      {pending ? (
                        <div className="dock-step">
                          <p>
                            {rich("From {port}.", { port: <strong>{pendingName}</strong> })}
                          </p>
                          <p className="muted">{rooms.length ? tr("Click the port at the other end, in any rack, or a room or something in it. Esc cancels.") : tr("Click the port at the other end, in any rack. Esc cancels.")}</p>
                          <button
                            className="primary"
                            onClick={() => {
                              setBuilding({ start: { item: pending.item, port: pending.key } });
                              setPending(null);
                            }}
                          >
                            {tr("Build a full route from here…")}
                          </button>
                          {exitText === null ? (
                            <button onClick={() => setExitText({ text: "" })}>{tr("It leaves the rack…")}</button>
                          ) : (
                            <form
                              className="dock-exit"
                              onSubmit={(e) => {
                                e.preventDefault();
                                void leaveRack(exitText);
                              }}
                            >
                              <ExitTo value={exitText} onChange={setExitText} near={nearOf({ item: pending.item, port: pending.key })} nodes={nodes} mounted={mountedIds} />
                              <span className="row">
                                <button type="submit" className="primary" disabled={!exitReady(exitText)}>
                                  {tr("Add cable")}
                                </button>
                                <button type="button" onClick={() => setExitText(null)}>
                                  {tr("Back")}
                                </button>
                              </span>
                            </form>
                          )}
                          <button className="linklike" onClick={() => setPending(null)}>
                            {tr("Cancel this cable")}
                          </button>
                        </div>
                      ) : (
                        <>
                        <button className="primary rb-open" onClick={() => setBuilding({})}>
                            <Icon name="cable" size={16} /> {tr("New cable route…")}
                        </button>
                        <ol className="dock-how">
                            <li>{tr("Click a free port to pick up a cable, then click the port it goes to.")}</li>
                            <li>{tr("Click a cable, or a port that has one, to edit, re-plug or remove it.")}</li>
                            <li>{tr("Click a grey discovered link to say how it really runs (through a patch panel, out of the rack).")}</li>
                          <li>
                              {rich("{name} lays a whole run by hand (switch → patch panel → server), for cables that are plugged in but have no link yet.", { name: <strong>{tr("New cable route")}</strong> })}
                          </li>
                        </ol>
                        </>
                      )}
                      <div className="field">
                        <span className="field-label">{tr("New cables")}</span>
                        <span className="swatches" role="group" aria-label={tr("New cable color")}>
                          {colors.map((c) => (
                            <button key={c} className="sw" aria-pressed={color === c} title={colorNames[c] ?? c} style={{ background: cableHex[c] }} onClick={() => setColor(c)} />
                          ))}
                        </span>
                      </div>
                      {face === "front" && <div className="field">
                        <span className="field-label">{tr("Patch panel clicks go to its")}</span>
                        <span className="seg" role="group" aria-label={tr("Patch panel side")}>
                          <button aria-pressed={side === "front"} onClick={() => setSide("front")}>
                            {tr("Front")}
                          </button>
                          <button aria-pressed={side === "back"} onClick={() => setSide("back")}>
                            {tc("side", "Back")}
                          </button>
                        </span>
                      </div>}
                      <p className="muted small">
                        {[tn(typed, "{n} cable described", "{n} cables described"), showFound && tn(found, "{n} discovered link not routed yet", "{n} discovered links not routed yet")].filter(Boolean).join(" · ")}.
                      </p>
                      <CableLegend mode={colorMode} />
                    </div>
                  )}
                </aside>
              ) : (
                <button className="rk-dock-tab" data-nopan onClick={() => setDockOpen(true)} title={tr("Show the cabling panel")}>
                  <Icon name="cable" size={16} /> {tr("Panel")}
                </button>
              )}
            </div>
          ) : (
            <div key="layout" className={`rk-layout ${pickedItem ? "has-sel" : ""} ${!rooms.length ? "" : racks.length ? "has-rooms" : "only-rooms"}`} style={{ ["--racks" as string]: `${racksWide}px` }}>
              {roomWires.length > 0 && <RoomCables wires={roomWires} layoutKey={layoutKey} />}
              {racks.length > 0 && <div className="rk-racks" ref={fitRacks}>
                {showCables && overlay}
                {rackViews}
              </div>}

              {besideRooms(mode === "view" ? (
                pickedItem ? (
                  <RackInspector
                    key={pickedItem.id}
                    item={pickedItem}
                    rack={where.get(pickedItem.id)!}
                    node={pickedNode}
                    scan={scan}
                    live={pickedNode && live.get(pickedNode.id)}
                    preset={lookFor(pickedItem, pickedNode, pickedNode && live.get(pickedNode.id))}
                    wires={wires}
                    routeText={(w) => runText(runOf(wires, w, panels), runNames)}
                    power={power}
                    ups={pickedNode && ups.get(pickedNode.id)}
                    mgmt={itemBmc.has(pickedItem.id) ? mgmtFor(pickedItem, lookFor(pickedItem, pickedNode), pickedNode) : undefined}
                    place={placeIn(where.get(pickedItem.id)!, pickedItem)}
                    endText={(e) => ({ name: itemName(allItems.get(e.item), byId), port: portText(e.item, e.port) })}
                    onPick={setPicked}
                    onClose={closePicked}
                    onEdit={() => setDraft({ id: pickedItem.id, init: pickedItem })}
                    onMove={() => setMode("arrange")}
                    onDuplicate={() => duplicate(pickedItem)}
                    onMap={isDevice(pickedItem) ? () => setMapping(pickedItem) : undefined}
                  />
                ) : (
                  <div className={rooms.length ? "rk-rest" : "rk-side"}>
                    {edits && palette}
                    <RackOverview racks={racks} rooms={rooms} byId={byId} ups={ups} power={power} nameOf={(it) => itemName(it, byId)} onPick={setPicked} />
                  </div>
                )
              ) : (
                palette
              ))}
            </div>
          ))
        )}
      </main>

      {rackForm && (
        <RackForm
          rack={rackForm === "new" ? null : rackForm}
          rooms={rooms}
          maxUnits={maxUnits}
          onClose={() => setRackForm(null)}
          onSave={async (name, units, width, form, stands) => {
            await api.addRack(name, units, width, form, stands);
            setRackForm(null);
            await loadRacks();
            if (mode === "view") setMode("arrange"); // the next step is putting hardware in it
            say(form === "din" ? tr("“{name}” created with {rails}.", { name, rails: railCount(units) }) : form === "box" ? tr("Media box “{name}” created.", { name }) : tr("Rack “{name}” created.", { name }));
          }}
          onStore={async (name, units, width, stands) => {
            if (rackForm === "new") return;
            await api.editRack(rackForm.id, name, units, width, stands);
            await loadRacks();
          }}
          onRemove={
            rackForm === "new"
              ? undefined
              : async () => {
                  const rack = racks?.find((r) => r.id === rackForm.id) ?? rackForm;
                  if (!window.confirm(removeRackQuestion(rack, cables))) return;
                  await api.removeRack(rack.id);
                  setRackForm(null);
                  await loadRacks();
                say(rack.items.some((it) => it.device_id) ? tr("Rack removed. Its linked devices are back in the list.") : tr("Rack removed."), true);
                }
          }
        />
      )}
      {roomForm && (
        <RoomForm
          room={roomForm === "new" ? null : roomForm}
          groups={[...new Set(rooms.map((r) => r.group ?? "").filter(Boolean))]}
          onClose={() => setRoomForm(null)}
          onSave={async (name, group) => {
            const { id } = await api.addRoom(name, group);
            setRoomForm(null);
            await loadRacks();
            navigate({ page: "racks", room: id }); // the next step is putting something in it
            say(tr("“{name}” added.", { name }), true);
          }}
          onStore={async (name, group) => {
            if (roomForm === "new") return;
            await api.editRoom(roomForm.id, name, group);
            await loadRacks();
          }}
          onRemove={
            roomForm === "new"
              ? undefined
              : async () => {
                  const r = rooms.find((x) => x.id === roomForm.id) ?? roomForm;
                  if (!window.confirm(removeRoomQuestion(r, racks ?? [], cables))) return;
                  await api.removeRoom(r.id);
                  setRoomForm(null);
                  closePicked();
                  await loadRacks();
                  say(tr("{name} removed.", { name: r.name }), true);
                }
          }
        />
      )}
      {mapping && (
        <DeviceForm
          nodes={nodes}
          from={{ item: mapping.id, device: deviceFrom(mapping, lookFor(mapping), deviceKindOf(gearOf(mapping, undefined, lib)?.gear ?? mapping)) }}
          onClose={() => setMapping(null)}
          onDone={(id) => void mapped(mapping, id)}
        />
      )}
      {draft && racks && placed > 0 && (
        <ItemForm
          compact={compact}
          draft={draft}
          ctl={draft.id ? itemBmc.get(draft.id) : undefined}
          racks={racks}
          rooms={rooms}
          at={room?.id}
          nodes={nodes}
          mounted={mounted}
          lookOf={newFromDevice}
          live={live}
          onDuplicate={(it) => (setDraft(null), duplicate(it))}
          onClose={() => setDraft(null)}
          onSave={async (it, ctl) => {
            const id = draft.id ? (await api.editItem(draft.id, it), draft.id) : (await api.mount(it)).id;
            await modelToDevice(it, live);
            const was = draft.id ? itemBmc.get(draft.id) : undefined;
            if (ctl && ctl !== was) await api.setBmc(ctl, it.device_id ? { host_device_id: it.device_id } : { host_item_id: id });
            else if (ctl === "" && was) await api.clearBmc(was);
            setDraft(null);
            await loadRacks();
            void loadNodes();
            say(draft.id ? tr("Saved.") : it.room_id ? tr("Added.") : tr("Mounted."));
          }}
          onStore={async (it, ctl, was) => {
            if (!draft.id) return;
            await api.editItem(draft.id, it);
            await modelToDevice(it, live);
            if (ctl && ctl !== was) await api.setBmc(ctl, it.device_id ? { host_device_id: it.device_id } : { host_item_id: draft.id });
            else if (ctl === "" && was) await api.clearBmc(was);
            await loadRacks();
            void loadNodes();
          }}
          onRemove={
            draft.id
              ? async () => {
                  const it = allItems.get(draft.id!);
                  const ask = it ? removeItemQuestion(itemName(it, byId), it.id, cables, racks?.find((r) => r.id === it.rack_id), rooms.find((r) => r.id === it.room_id)?.name) : "";
                  if (ask && !window.confirm(ask)) return;
                  await api.unmount(draft.id!);
                  setDraft(null);
                  await loadRacks();
                say(it?.room_id ? tr("Removed from the room.") : tr("Removed from the rack."), true);
                }
              : undefined
          }
        />
      )}
    </div>
  );
}

/** Draw the racks at the UI size (1 on ordinary screens, decision 0064), and on a phone
 * scale them down until the widest fits the screen. A transform, so the cable overlay
 * keeps measuring true (it reads the scale). */
function useFitWidth(phone: boolean) {
  const [el, setEl] = useState<HTMLDivElement | null>(null);
  useLayoutEffect(() => {
    const room = el?.parentElement;
    if (!el || !room) return;
    let last = "";
    const fit = () => {
      const target = phone ? 1 : uiScale();
      const key = `${room.clientWidth}/${el.offsetHeight}/${el.childElementCount}/${target}`;
      if (key === last) return;
      el.style.width = el.style.transform = el.style.marginBottom = "";
      const avail = el.clientWidth; // its grid column (the device panel may sit beside it)
      // Wrap the racks as if the room were already drawn at the UI size.
      if (target > 1) el.style.width = `${avail / target}px`;
      // The racks' own extent: the cable overlay keeps the size it was drawn at, so scrollWidth can't tell.
      const racks = [...el.children].filter((c): c is HTMLElement => c instanceof HTMLElement && c.classList.contains("rk"));
      const wide = racks.length ? Math.max(...racks.map((c) => c.offsetLeft + c.offsetWidth)) + 2 : el.scrollWidth;
      const fits = avail / Math.max(1, wide);
      // A phone shrinks to fit; a desktop never shrinks (wide racks scroll, as they always did).
      const s = phone ? Math.min(1, fits) : Math.max(1, Math.min(target, fits));
      if (s !== 1) {
        el.style.width = `${wide}px`;
        el.style.transform = `scale(${s})`;
        el.style.marginBottom = `${Math.round(el.offsetHeight * (s - 1))}px`;
      } else el.style.width = "";
      last = `${room.clientWidth}/${el.offsetHeight}/${el.childElementCount}/${target}`;
    };
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(room);
    ro.observe(el);
    window.addEventListener("rackward:uisize", fit);
    return () => {
      ro.disconnect();
      window.removeEventListener("rackward:uisize", fit);
      el.style.width = el.style.transform = el.style.marginBottom = "";
    };
  }, [el, phone]);
  return setEl;
}

/** The zoom buttons: the only part of the page that re-renders while zooming. */
function ZoomControl({ pz, fitView }: { pz: PanZoom; fitView: (how: "all" | "width") => void }) {
  const s = useZoom(pz);
  return (
    <span className="zoomctl" role="group" aria-label={tr("Zoom")}>
      <button className="icon-btn ghost" onClick={() => pz.zoomBy(1 / 1.25)} disabled={s <= MIN_ZOOM + 0.001} title={tr("Zoom out (−)")} aria-label={tr("Zoom out")}>
        −
      </button>
      <button className="zoompct" onClick={() => fitView("width")} title={tr("Fit the racks' width")}>
        {Math.round(s * 100)}%
      </button>
      <button className="icon-btn ghost" onClick={() => pz.zoomBy(1.25)} disabled={s >= MAX_ZOOM - 0.001} title={tr("Zoom in (+)")} aria-label={tr("Zoom in")}>
        +
      </button>
      <button className="ghost small-btn" onClick={() => fitView("all")} title={tr("Show every rack whole (0)")}>
        {tr("Fit")}
      </button>
    </span>
  );
}

function DeviceList({ nodes, lookOf, onDrag, onTouchDrag, onEnd, onMount }: {
  nodes: TopoNode[];
  lookOf: (n: TopoNode) => NewItem;
  onTouchDrag: (e: TouchEvent, n: TopoNode) => void;
  onDrag: (e: DragEvent, n: TopoNode) => void;
  onEnd: () => void;
  onMount: (n: TopoNode) => void;
}) {
  const [q, setQ] = useState("");
  const [all, setAll] = useState(false);
  const s = q.trim().toLowerCase();
  const list = nodes
    .filter((n) => all || s || infraKinds.has(n.kind))
    .filter((n) => !s || [n.name, n.model_name, n.model, n.vendor, n.mgmt_ip].some((x) => x?.toLowerCase().includes(s)))
    .sort((a, b) => Number(infraKinds.has(b.kind)) - Number(infraKinds.has(a.kind)) || a.name.localeCompare(b.name, undefined, { numeric: true }));
  const hidden = nodes.filter((n) => !infraKinds.has(n.kind)).length;
  return (
    <>
      <div className="rk-search">
        <Icon name="search" size={15} />
        <input type="search" placeholder={tr("Find a device (name, model, IP)")} value={q} onChange={(e) => setQ(e.target.value)} aria-label={tr("Find a device")} />
      </div>
      {list.length === 0 ? (
        <p className="muted small">{q ? tr("No match.") : tr("Every device has its place.")}</p>
      ) : (
        <ul className="rk-list">
          {list.map((n) => {
            const f = lookOf(n);
            return (
              <li key={n.id} className="rk-dev" onTouchStart={(e) => onTouchDrag(e, n)} draggable={!matches(TOUCH)} onDragStart={(e) => onDrag(e, n)} onDragEnd={onEnd} title={tr("Drag onto a rack or a room")}>
                <Icon name="grip" size={14} className="grip" />
                <DeviceIcon d={n} className={`node-icon node-${n.kind}`} />
                <span className="rk-dev-text">
                  <span className="rk-dev-name">
                    <span className={`dot dot-${statusOf(n)}`} />
                    {n.name || n.mgmt_ip || tr("unnamed")}
                  </span>
                  <span className="rk-dev-sub">{f.preset ? presetById.get(f.preset)!.name : n.model_name || n.model || n.mgmt_ip || kindLabel[n.kind]}</span>
                </span>
                <span className="u">{f.height}U</span>
                <button onClick={() => onMount(n)} aria-label={tr("Mount {name}", { name: n.name })}>
                  {tr("Mount")}
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {!s && hidden > 0 && (
        <label className="small rk-all">
          <input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} />{" "}
          {tr("Also show clients and other devices ({n}), e.g. a networked UPS, PDU or iDRAC", { n: hidden })}
        </label>
      )}
    </>
  );
}

function Library({ gear, onGear, ...looks }: LooksProps & { gear: GearPickerProps["drag"]; onGear: (g: Gear) => void }) {
  return <GearPicker drag={gear} onPick={onGear} more={(q, category, exact) => <Looks {...looks} q={q} category={category} exact={exact} />} />;
}

interface LooksProps {
  onDrag: (e: DragEvent, p: Preset) => void;
  onTouchDrag: (e: TouchEvent, p: Preset) => void;
  onEnd: () => void;
  onPick: (p: Preset) => void;
}

/** Simple looks, for what has no exact model (hardware.ts). */
function Looks({ onDrag, onTouchDrag, onEnd, onPick, q, category, exact }: LooksProps & { q: string; category: GearCategory | ""; exact: number }) {
  const { lib } = useGear();
  const cat = category === "wifi" ? "network" : category === "computers" || category === "boards" ? "other" : category;
  const s = q.trim().toLowerCase();
  const list = presets.filter((p) => !lib.byId.has(exactOf[p.id]?.gear ?? "") && (!cat || p.category === cat || p.category === "mini") && (!s || `${p.vendor ?? ""} ${p.name} ${kindNames[p.kind]}`.toLowerCase().includes(s)));
  return (
    <>
      {list.length > 0 && <h4 className="gear-more">{tr("Simple looks, when the exact model isn't here")}</h4>}
      <ul className="rk-list lib">
        {list.map((p) => (
          <li
            key={p.id}
            className="rk-dev"
            onTouchStart={(e) => onTouchDrag(e, p)}
            draggable={!matches(TOUCH)}
            onDragStart={(e) => onDrag(e, p)}
            onDragEnd={onEnd}
            onClick={() => onPick(p)}
            onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && onPick(p)}
            tabIndex={0}
            role="button"
            title={tr("Drag onto a rack, or click")}
          >
            <span className="lib-thumb" aria-hidden="true">
              <span className="rk-item" style={{ height: Math.min(p.height, 2) * 16 }}>
                <RackFace
                  item={{ id: 0, rack_id: 0, kind: p.kind, position: 1, height: Math.min(p.height, 2), preset: p.id, ports: p.ports, label: "" }}
                  preset={p}
                  narrow={false}
                  widthPx={92}
                  heightPx={Math.min(p.height, 2) * 16}
                  thumb
                />
              </span>
            </span>
            <span className="rk-dev-text">
              <span className="rk-dev-name">{p.vendor ? `${p.vendor} ${p.name}` : p.name}</span>
              <span className="rk-dev-sub">
                {kindNames[p.kind]}
                {p.width === 10 ? " · 10″" : p.width === 0 ? ` · ${tr("10″ or 19″")}` : ""}
              </span>
            </span>
            <span className="u">{tr("{n}U", { n: p.height })}</span>
          </li>
        ))}
        {list.length === 0 && exact === 0 && <li className="muted small">{tr("No simple look matches either. Pick “Other device” and type the model.")}</li>}
      </ul>
    </>
  );
}

type MMOf = (it: { gear?: string; device_id?: string; parts?: Parts }) => number[] | undefined;
type OnRail = { mm?: readonly number[]; ports?: number };

/** What the size of a thing on a DIN rail is worked out from. */
function onRail(it: Pick<RackItem, "ports" | "kind" | "preset" | "height" | "gear" | "parts">, mm?: readonly number[], live?: Ports): OnRail {
  const p = lookFor(it, undefined, live);
  return { mm, ports: live?.ports.filter((x) => x.physical).length || (isGear(p) ? sockets(p.faces).filter(isNetwork).length : it.kind === "switch" || it.kind === "router" ? it.ports || p.ports : 0) };
}

/** How wide a wall with DIN rails is drawn: like a 19″ rack, or as its fullest rail needs. */
const dinWidth = (r: Rack, of: (it: RackItem) => OnRail) =>
  Math.max(rackSize({ width: 19 }, false).bayW, Math.min(1100, ...[Math.max(0, ...r.items.filter((it) => !it.shelf_id).map((rail) => dinNeeds(onShelf(r, rail.id).map(of))))]));

function RackView({ r, room, byId, live, waiting, ups, mmOf, dinOf, compact, plugs, locked, viewing, face, tints, found, onTouchDrag, onStep, picked, pending, onPort, dragging, hover, onEdit, onItem, onFree, onDragStart, onDragEnd, onOver, onLeave, onDrop, mgmtFor }: {
  r: Rack;
  room?: HomeRoom; // it stands in
  waiting: ReadonlySet<number>;
  mgmtFor: (it: RackItem, p: Preset, node?: TopoNode) => { kind: string; on: boolean; name?: string };
  byId: Map<string, TopoNode>;
  live: Map<string, Ports>;
  compact: boolean;
  mmOf: MMOf;
  dinOf: (it: RackItem) => OnRail;
  plugs: Map<number, Map<string, string>>;
  ups: Map<string, PowerMeter>;
  locked: boolean; // cabling mode: the hardware stays put, ports take the clicks
  viewing: boolean; // view mode: a click selects, nothing moves
  face: Face;
  tints?: Map<number, Tint>;
  found?: number[]; // what a search found: the rest fades
  onTouchDrag?: (e: TouchEvent, d: Drag, label: string) => void;
  onStep: (it: RackItem, up: boolean) => void;
  picked?: number; // the item selected in view mode
  pending: Pending | null;
  onPort: (it: RackItem, key: string, iface?: string) => void;
  dragging: number;
  hover: Aim | null;
  onEdit: () => void;
  onItem: (it: RackItem) => void;
  onFree: (position: number, across?: Across) => void;
  onDragStart: (e: DragEvent, d: Drag) => void;
  onDragEnd: () => void;
  onOver: (e: DragEvent) => void;
  onLeave: () => void;
  onDrop: (e: DragEvent) => void;
}) {
  const used = usedUnits(r);
  const rows = Array.from({ length: r.units }, (_, i) => i); // top row first
  const boxed = isBox(r);
  const din = isDin(r);
  const narrow = !boxed && r.width === 10;
  const { W, bayW, U } = rackSize(r, compact, din ? dinWidth(r, dinOf) : 0);
  const own = (it: RackItem) => sideOf(it) === face;
  const lookOf = (it: RackItem) => lookFor(it, it.device_id ? byId.get(it.device_id) : undefined, it.device_id ? live.get(it.device_id) : undefined);
  // Units with nothing in the way on this side.
  const taken = new Set<number>();
  if (boxed) {
    // A hole is free while some third of the width is.
    const on = (u: number, across: Across) => r.items.some((it) => !it.shelf_id && sameColumn(it, { across, cols: 1 }) && u >= it.position && u < it.position + it.height);
    for (let u = 1; u <= r.units; u++) if (on(u, "left") && on(u, "") && on(u, "right")) taken.add(u);
  } else if (!din) for (const it of r.items) if (!it.shelf_id && (own(it) || fullDepth(it))) for (let u = it.position; u < it.position + it.height; u++) taken.add(u);
  const covered = (it: RackItem) => r.items.some((o) => o.id !== it.id && !o.shelf_id && own(o) && o.position < it.position + it.height && it.position < o.position + o.height);

  /** One item's box: where it is, what a click, a key and a drag on it do. */
  const box = (it: RackItem, place: { left?: number; width?: number; bottom?: number; height?: number }, children: ReactNode, extra = "") => {
    const node = it.device_id ? byId.get(it.device_id) : undefined;
    const st = node ? statusOf(node) : "";
    const trouble = node && troubleOf(node, ups.get(node.id));
    const name = panelName(it, it.label || node?.name || modelText(it, lookOf(it)));
    const tint = tints?.get(it.id);
    return (
      <div
        key={it.id}
        data-item={it.id}
        aria-busy={waiting.has(it.id) || undefined}
        // Which side its cables leave by (rackPaths.ts); on or as a shelf, upward.
        data-edge={din ? "bottom" : boxed ? (it.shelf_id || it.kind === "shelf" ? "top" : edgeOf(it)) : undefined}
        role={locked ? undefined : "button"}
        tabIndex={locked ? undefined : 0}
        className={`rk-item ${extra} ${st ? `st-${st}` : ""} ${dragging === it.id ? "dragging" : ""} ${locked ? "locked" : ""} ${viewing ? "viewing" : ""} ${picked === it.id ? "picked" : ""} ${found ? (found.includes(it.id) ? "found" : "missed") : ""}`}
        aria-pressed={viewing ? picked === it.id : undefined}
        style={{ bottom: (it.position - 1) * U + (it.shelf_id ? 5 : 1), height: it.height * U - (it.shelf_id ? 7 : 2), ...place, ...(place.left === undefined ? {} : { right: "auto" }) }}
        draggable={!locked && !viewing && !matches(TOUCH)}
        onDragStart={(e) => {
          e.stopPropagation();
          const rect = e.currentTarget.getBoundingClientRect();
          const unit = rect.height / it.height; // U on screen, at any scale
          const offset = Math.min(it.height - 1, Math.max(0, Math.floor((rect.bottom - e.clientY) / unit)));
          onDragStart(e, { what: "item", item: it, offset });
        }}
        onDragEnd={onDragEnd}
        onTouchStart={onTouchDrag && ((e) => onTouchDrag(e, { what: "item", item: it, offset: 0 }, name))}
        onClick={() => !locked && onItem(it)}
        onKeyDown={(e) => {
          if (locked || e.target !== e.currentTarget) return;
          if (e.key === "Enter" || e.key === " ") (e.preventDefault(), onItem(it));
          else if (!viewing && !it.shelf_id && (e.key === "ArrowUp" || e.key === "ArrowDown")) (e.preventDefault(), onStep(it, e.key === "ArrowUp"));
        }}
        title={`${name} · ${spot(r, it.position, it.height, it)}${node && st ? ` · ${statusWord(st)}${trouble && trouble !== statusWord(st) ? `, ${trouble}` : ""}` : ""}${tint ? ` · ${tint.text}` : ""}${locked || viewing ? "" : `\n${tr("Drag to move, click to edit")}`}`}
      >
        {waiting.has(it.id) ? <span className="rk-wait">{it.label || node?.name || it.model || tr("Loading…")}</span> : children}
        {tint && (
          <span className={`rk-tint t-${tint.level}`}>
            <b>{tint.text}</b>
          </span>
        )}
      </div>
    );
  };
  const faceProps = (it: RackItem) => {
    const node = it.device_id ? byId.get(it.device_id) : undefined;
    const p = lookOf(it);
    return {
      item: it,
      preset: p,
      node,
      live: it.device_id ? live.get(it.device_id) : undefined,
      narrow,
      heightPx: it.height * U - 2,
      plugs: plugs.get(it.id),
      selected: pending?.item === it.id ? (face === "front" ? pending.key.replace(/^r(\d+)$/, "$1") : pending.key) : undefined,
      onPort: locked || it.device_id ? (key: string, iface?: string) => onPort(it, key, iface) : undefined,
      mgmt: mgmtFor(it, p, node),
      ups: node && ups.get(node.id),
    };
  };
  /** A shelf's things, side by side to the right of its name (mirrored from behind). In a box what holds them can be narrower. */
  const things = (sh: RackItem, at = { left: 0, width: bayW }) => {
    const on = onShelf(r, sh.id);
    const left = at.left + Math.round(at.width * SHELF_PLATE);
    const w = Math.floor((at.left + at.width - left - 8) / Math.max(1, on.length));
    return on.map((it, i) =>
      box(it, { left: left + (face === "rear" ? on.length - 1 - i : i) * w, width: w - 3 }, <ShelfThing {...faceProps(it)} rear={face !== sideOf(sh)} widthPx={w - 3} heightPx={it.height * U - 7} />, "on-shelf"),
    );
  };

  /** A DIN rail and what is clipped on it, upright and to scale. */
  const onDin = (rail: RackItem) => {
    const on = onShelf(r, rail.id);
    const at = dinDraw(on.map(dinOf), bayW);
    const base = (rail.position - 1) * U;
    return [
      <span key={rail.id} className="din-rail" style={{ bottom: base + U / 2 }} aria-hidden="true" />,
      ...on.map((it, i) => box(it, { ...at[i]!, bottom: base + at[i]!.bottom }, <DinFace {...faceProps(it)} widthPx={at[i]!.width} heightPx={at[i]!.height} />, "on-din")),
    ];
  };

  const edits = useCanEdit();
  /** What is mounted on a media box's backboard: a shelf across it, anything else drawn to scale. */
  const inBox = (it: RackItem) => {
    const on = r.items.some((x) => x.shelf_id === it.id);
    const place = boxDraw(it, mmOf(it));
    if (on || it.kind === "shelf") return [box(it, place, <RackFace {...faceProps(it)} widthPx={place.width} slim={on} ears={false} />), ...things(it, place)];
    return [box(it, place, <BoxFace {...faceProps(it)} widthPx={place.width} heightPx={it.height * U - 2} />, "in-box")];
  };

  return (
    <section className={`rk ${narrow ? "mini" : ""} ${boxed ? "box" : ""} ${din ? "din" : ""} ${locked ? "locked" : ""}`} data-rack={r.id} style={{ width: W }} aria-label={din ? tr("DIN rails {name}", { name: r.name }) : boxed ? tr("Media box {name}", { name: r.name }) : tr("Rack {name}", { name: r.name })}>
      <div className="rk-head">
        <h2>{r.name}</h2>
        <span className="muted">
          {room && <><a href={href({ page: "racks", room: room.id })} title={tr("The room it stands in")}>{room.name}</a> · </>}
          {narrow ? "10″ · " : ""}
          {din ? tr("{rails} · {n} on them", { rails: railCount(r.units), n: thingsOn(r) }) : <>{boxed ? tn(r.units, "{n} hole", "{n} holes") : tr("{n}U", { n: r.units })} · {tr("{n} free", { n: r.units - used })}</>}
        </span>
        <span className="rk-tools">
          {edits && <a className="icon-btn ghost" href={href({ page: "showcase", what: `rack:${r.id}` })} title={tr("A picture of this rack to share (Showcase)")} aria-label={tr("Picture of rack {name}", { name: r.name })}>
            <Icon name="share" size={16} />
          </a>}
          {edits && !locked && (
            <button className="icon-btn ghost" onClick={onEdit} title={din ? tr("Rename it, change how many rails it has, or remove it") : boxed ? tr("Rename, resize or remove this box") : tr("Rename, resize or remove this rack")} aria-label={tr("Edit rack {name}", { name: r.name })}>
              <Icon name="edit" size={16} />
            </button>
          )}
        </span>
      </div>
      <div className="rk-meter" title={din ? tr("{used} of {total} rails used", { used, total: r.units }) : boxed ? tr("{used} of {total} holes used", { used, total: r.units }) : tr("{used} of {total} U used", { used, total: r.units })}>
        <span style={{ width: `${(used / r.units) * 100}%` }} />
      </div>
      <div className="rk-cab" style={{ ["--u" as string]: `${U}px` }}>
        <div className="rk-body">
          {/* Numbered both ways: from the bottom on the left, from the top on the right. */}
          <div className="rk-nums" aria-hidden="true" title={tr("Counted from the bottom")}>
            {rows.map((i) => (
              <span key={i}>{r.units - i}</span>
            ))}
          </div>
          <div
            className="rk-bay"
            style={{ height: r.units * U }}
            onDragOver={onOver}
            onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && onLeave()}
            onDrop={onDrop}
          >
            {edits &&
              !locked &&
              rows
                .map((i) => r.units - i)
                .filter((u) => !taken.has(u))
                .map((u) => (
                  <button key={u} className="rk-free" style={{ bottom: (u - 1) * U }} onClick={(e) => {
                    // By mouse or finger, the third clicked; from the keyboard the form picks.
                    const at = e.currentTarget.getBoundingClientRect();
                    onFree(u, boxed && e.detail ? thirdAt((e.clientX - at.left) / at.width) : undefined);
                  }} aria-label={din ? tr("Clip something on {place} of {rack}", { place: spot(r, u, 1), rack: r.name }) : face === "rear" ? tr("Mount something at {place} of {rack}, rear", { place: spot(r, u, 1), rack: r.name }) : tr("Mount something at {place} of {rack}", { place: spot(r, u, 1), rack: r.name })}>
                    + {din ? tr("Clip something on {place}", { place: spot(r, u, 1) }) : spot(r, u, 1)}
                  </button>
                ))}
            {r.items
              .filter((it) => !it.shelf_id)
              .flatMap((it) => {
                if (boxed) return inBox(it);
                if (din) return onDin(it);
                const on = r.items.some((x) => x.shelf_id === it.id);
                if (own(it)) return [box(it, {}, <RackFace {...faceProps(it)} widthPx={bayW - 2} slim={on} />), ...things(it)];
                if (fullDepth(it) || (it.kind === "patch" && !covered(it))) return [box(it, {}, on ? <RackFace {...faceProps(it)} widthPx={bayW - 2} slim /> : <RackBack {...faceProps(it)} widthPx={bayW - 2} />), ...things(it)];
                if (covered(it)) return [];
                // Shallow gear on the other side: only a hint, the units here are free.
                return [
                  <div key={it.id} data-item={it.id} className="rk-ghost" style={{ bottom: (it.position - 1) * U + 1, height: it.height * U - 2 }}>
                    {it.label || (it.device_id && byId.get(it.device_id)?.name) || modelText(it, lookOf(it))} · {sideOf(it) === "rear" ? tr("on the rear") : tr("on the front")}
                  </div>,
                ];
              })}
            {hover && (
              <div className={`rk-slot ${hover.ok ? "drop-ok" : "drop-bad"}`} style={{ bottom: (hover.position - 1) * U, height: hover.height * U, ...(boxed && !hover.shelf ? { ...boxDraw({ mount: hover.mount, across: hover.across, cols: hover.cols }, undefined), right: "auto" } : {}) }} aria-hidden="true">
                {hover.ok && (hover.swap || hover.shelf) && <b>{hover.swap ? tr("Swap") : din ? tr("Clip it on {place}", { place: spot(r, hover.position, 1) }) : tr("Put on the shelf")}</b>}
              </div>
            )}
          </div>
          <div className="rk-nums" aria-hidden="true" title={din ? tr("Rails, counted from the bottom") : boxed ? tr("Holes, counted from the bottom") : tr("Counted from the top")}>
            {rows.map((i) => (
              <span key={i}>{boxed || din ? r.units - i : i + 1}</span>
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}

/** A rack's settings. An existing rack saves by itself; a new one is made with Create, and what was typed is kept
 *  as a draft until then (decision 0075). */
function RackForm({ rack, rooms, maxUnits, onClose, onSave, onStore, onRemove }: {
  rack: Rack | null;
  rooms: HomeRoom[];
  maxUnits: number;
  onClose: () => void;
  /** Create the rack (and close). */
  onSave: (name: string, units: number, width: number, form: Rack["form"], stands: number) => Promise<void>;
  /** Save an existing rack's change, staying open. */
  onStore: (name: string, units: number, width: number, stands: number) => Promise<void>;
  onRemove?: () => Promise<void>;
}) {
  const [name, setName] = useState(rack?.name ?? "");
  const [width, setWidth] = useState<number>(rack?.width ?? 19);
  const [units, setUnits] = useState(rack?.units ?? 12);
  const [form, setForm] = useState<Rack["form"]>(rack?.form);
  const [stands, setStands] = useState(rack?.room_id ?? 0); // the room it stands in
  const [boxed, din] = [form === "box", form === "din"];
  const most = din ? MAX_RAILS : maxUnits;
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const top = rack ? Math.max(0, ...rack.items.filter((it) => !isDin(rack) || it.shelf_id).map((it) => it.position + it.height - 1)) : 0;
  const run = async (f: () => Promise<void>) => {
    setBusy(true);
    setErr("");
    try {
      await f();
    } catch (x) {
      setErr(x instanceof Error ? x.message : String(x));
    } finally {
      setBusy(false);
    }
  };
  const valid = name.trim() !== "" && units >= 1 && units <= most && units >= top;
  const saver = useSavedValue({ name: name.trim(), units, width, stands }, (v) => onStore(v.name, v.units, v.width, v.stands), {
    delay: 800,
    enabled: !!rack,
    valid: () => valid,
  });
  const draft = useDraft(rack ? null : "rack-new", { name, units, width, form }, (d) => (setName(d.name), setUnits(d.units), setWidth(d.width), setForm(d.form)));
  /** Picking a type: a box starts with a 28" enclosure's holes, a wall with one rail. */
  const pickType = (w: number, to?: Rack["form"]) => {
    setWidth(w);
    setForm(to);
    if (rack || (to && to === form)) return;
    if (to) setUnits(to === "box" ? DEFAULT_HOLES : 1);
    else if (form || (w === 10 && units > 16)) setUnits(w === 10 ? 8 : 12);
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (rack) void saver.flush().then(() => saver.state !== "error" && onClose());
    else void run(async () => (await onSave(name.trim(), units, width, form, stands), draft.clear()));
  };
  const close = () => {
    if (rack) void saver.flush();
    onClose();
  };
  return (
    <Modal title={rack ? tr("Edit {name}", { name: rack.name }) : din ? tr("New DIN rails") : boxed ? tr("New media box") : tr("New rack")} onClose={close}>
      {draft.restored && <DraftNote onDiscard={() => (draft.clear(), setName(""), setWidth(19), setUnits(12), setForm(undefined))} />}
      <form onSubmit={submit}>
        <div className="form-grid">
          <label className="wide">
            {tr("Name")}
            <input autoFocus value={name} maxLength={80} placeholder={din ? tr("e.g. Control panel, Workshop wall") : tr("e.g. Main rack, Closet, Desk mini rack")} onChange={(e) => setName(e.target.value)} />
          </label>
          {rooms.length > 0 && (
            <label className="wide">
              {tr("Stands in")}
              <select value={stands} onChange={(e) => setStands(Number(e.target.value))}>
                <option value={0}>{tr("No room")}</option>
                <RoomOptions rooms={rooms} />
              </select>
            </label>
          )}
          <div className="wide field">
            <span className="field-label">{tr("Type")}</span>
            <span className="choice">
              <button type="button" aria-pressed={!form && width === 19} disabled={!!rack && !!form} onClick={() => pickType(19)}>
                <strong>{tr("19″ rack")}</strong>
                <small>{tr("Standard server rack or wall cabinet")}</small>
              </button>
              <button type="button" aria-pressed={!form && width === 10} disabled={!!rack && !!form} onClick={() => pickType(10)}>
                <strong>{tr("10″ mini rack")}</strong>
                <small>{tr("DeskPi RackMate, GeeekPi, Project Mini Rack")}</small>
              </button>
              <button type="button" aria-pressed={boxed} disabled={!!rack && !boxed} onClick={() => pickType(19, "box")}>
                <strong>{tr("Media box")}</strong>
                <small>{tr("In-wall structured enclosure with a row of holes")}</small>
              </button>
              <button type="button" aria-pressed={din} disabled={!!rack && !din} onClick={() => pickType(19, "din")}>
                <strong>{tr("DIN rails")}</strong>
                <small>{tr("On a wall or in a control panel, for industrial switches and the like")}</small>
              </button>
            </span>
          </div>
          <label className="wide">
            {din ? tr("Rails, one above the other") : boxed ? tr("Holes in one column") : tr("Height in rack units (U)")}
            <span className="row" style={{ margin: 0 }}>
              <input type="number" className="num" min={Math.max(1, top)} max={most} value={units || ""} onChange={(e) => setUnits(Math.floor(Number(e.target.value)) || 0)} aria-label={din ? tr("Rails") : boxed ? tr("Holes") : tr("Rack units")} />
              <span className="muted small">
                {din
                  ? `${tr("1 to {max}, counted from the bottom", { max: MAX_RAILS })}${top > 1 ? `. ${tr("A rail can go once nothing is on it, the highest first")}` : ""}`
                  : boxed
                  ? `${tr("1 to {max} holes, counted from the bottom (a 28″ box has {usual})", { max: maxUnits, usual: DEFAULT_HOLES })}${top > 0 ? ` · ${tr("at least {n}, something is mounted there", { n: top })}` : ""}`
                  : `${tr("1 to {max} U", { max: maxUnits })}${top > 0 ? ` · ${tr("at least {n}U, something is mounted at U{n}", { n: top })}` : ""}`}
              </span>
            </span>
            <span className="presets" role="group" aria-label={tr("Common sizes")}>
              {(form ? [] : sizes[width]!)
                .filter((p) => p <= maxUnits)
                .map((p) => (
                  <button type="button" key={p} aria-pressed={units === p} onClick={() => setUnits(p)} disabled={p < top}>
                    {tr("{n}U", { n: p })}
                  </button>
                ))}
            </span>
          </label>
        </div>
        {!form && <div className="rack-preview" aria-hidden="true">
          <span className={`mini ${width === 10 ? "ten" : ""}`}>
            {Array.from({ length: Math.min(Math.max(units, 1), maxUnits) }, (_, i) => (
              <i key={i} />
            ))}
          </span>
          <span>
            {units > 0 ? tr("{n}U", { n: units }) : "—"} · {tr("about {cm} cm of mounting space", { cm: ((Math.max(units, 0) * 44.45) / 10).toFixed(0) })}
          </span>
        </div>}
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <div className="form-actions">
          {onRemove && (
            <button
              type="button"
              className="danger"
              disabled={busy}
              onClick={() => void run(onRemove)}
            >
              <Icon name="trash" size={15} /> {din ? tr("Remove these rails") : tr("Remove rack")}
            </button>
          )}
          <span className="spacer" />
          {rack ? (
            <>
              <SaveStatus state={saver.state} error={saver.error} />
              {!valid && <span className="warn-text small">{din ? tr("Not saved until it has a name and a number of rails that fits.") : tr("Not saved until it has a name and a height that fits.")}</span>}
              <button type="submit" className="primary">
                {tc("button", "Done")}
              </button>
            </>
          ) : (
            <>
              <button type="button" onClick={() => (draft.clear(), onClose())} title={tr("Close and forget what was typed")}>
                {tr("Discard")}
              </button>
              <button type="submit" className="primary" disabled={busy || !valid}>
                {busy ? tr("Saving…") : din ? tr("Create DIN rails") : tr("Create rack")}
              </button>
            </>
          )}
        </div>
      </form>
    </Modal>
  );
}

function RoomOptions({ rooms, sign = 1 }: { rooms: HomeRoom[]; sign?: 1 | -1 }) {
  return roomGroups(rooms).map((g) =>
    g.rooms.map((r) => (
      <option key={r.id} value={sign * r.id}>
        {g.group ? `${g.group} · ${r.name}` : r.name}
      </option>
    )),
  );
}

const portLooks = new Set(["switch", "patch", "pdu", "kvm", "pi", "console"]);

/** Hardware in a rack. A mounted item saves by itself (decision 0075); a new one is mounted with Mount. */
function ItemForm({ compact, draft, ctl: ctl0, racks, rooms, at, nodes, mounted, lookOf, live, onDuplicate, onClose, onSave, onStore, onRemove }: {
  compact: boolean;
  ctl?: string; // its management controller now
  draft: Draft;
  racks: Rack[];
  rooms: HomeRoom[];
  at?: number; // the room that is open: new hardware goes there unless it says otherwise
  nodes: TopoNode[];
  mounted: Map<string, { item: RackItem }>;
  lookOf: (n: TopoNode) => NewItem;
  live: Map<string, Ports>;
  onDuplicate: (it: RackItem) => void;
  onClose: () => void;
  onSave: (it: RackItemInput, ctl: string | undefined) => Promise<void>; // ctl: "" = none, undefined = unchanged
  /** Save a mounted item's change, staying open; `was` is its controller before. */
  onStore: (it: RackItemInput, ctl: string | undefined, was: string | undefined) => Promise<void>;
  onRemove?: () => Promise<void>;
}) {
  const i = draft.init;
  // The rack it is in, or a room as its id below zero.
  const [rackId, setRackId] = useState(i.room_id ? -i.room_id : i.rack_id || (at ? -at : racks[0]?.id) || -rooms[0]!.id);
  const roomId = rackId < 0 ? -rackId : 0;
  const [inRoomAt, setInRoomAt] = useState(i.spot ?? "");
  const [kind, setKind] = useState<RackItemKind>(i.kind ?? (isDin(racks.find((r) => r.id === i.rack_id) ?? {}) ? "switch" : rackId < 0 ? "other" : "server"));
  const [preset, setPreset] = useState(i.preset ?? "");
  const [deviceId, setDeviceId] = useState(i.device_id ?? "");
  const [gearId, setGearId] = useState(i.gear ?? "");
  const [parts, setParts] = useState<Parts>(i.parts ?? {});
  const [picking, setPicking] = useState(false);
  const { lib } = useGear();
  const [label, setLabel] = useState(i.label ?? "");
  // An empty string is intentional. Only a new panel follows the destination rack's suggestion.
  const [panelChoice, setPanelChoice] = useState(draft.id ? i.panel_id ?? "" : undefined);
  const [model, setModel] = useState(i.model ?? "");
  const [ports, setPorts] = useState(i.ports ?? 0);
  const [height, setHeight] = useState(i.height ?? 1);
  const [position, setPosition] = useState(i.position ?? 0);
  const [shelfId, setShelfId] = useState(i.shelf_id ?? 0);
  const [orientation, setOrientation] = useState<NonNullable<RackItem["orientation"]>>(i.orientation ?? "");
  const [mountSide, setMountSide] = useState<Face>(i.side ?? "front");
  const [depth, setDepth] = useState<NonNullable<RackItem["depth"]>>(i.depth ?? "");
  const [mount, setMount] = useState<Mount>(i.mount ?? "");
  const [across, setAcross] = useState<Across>(i.across ?? "");
  const [cols, setCols] = useState(i.cols ?? 0); // 0 = from its size
  const [edge, setEdge] = useState<Edge | "">(i.edge ?? "");
  const [devQ, setDevQ] = useState("");
  const [ctl, setCtl] = useState(ctl0 ?? "");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  const rack: Rack = racks.find((r) => r.id === rackId) ?? { id: 0, name: "", units: maxHeight, width: 19, items: [] }; // in a room: no rack, and no limits
  const boxed = isBox(rack);
  const din = isDin(rack);
  const upright: Mount = boxed && kind !== "shelf" ? mount : "";
  const side: Across = boxed && kind !== "shelf" ? across : "";
  const starts = freeStarts(rack, { kind, height, side: boxed ? "front" : mountSide, depth, mount: upright, across: side, cols: boxed ? cols || colsFor(lib.byId.get(gearId)?.mm, upright, kind) : 0 }, draft.id ?? 0);
  const startsKey = starts.join(",");
  // Shelves of this rack it could stand on.
  const holdsThings = !!draft.id && rack.items.some((it) => it.shelf_id === draft.id);
  const shelves = holdsThings || !canShelve(kind) ? [] : rack.items.filter((it) => it.id !== draft.id && isShelf(it, lookFor(it, it.device_id ? nodes.find((n) => n.id === it.device_id) : undefined).look));
  // Everything on DIN rails is on one of them: the one asked for, else the lowest.
  const shelf = shelves.find((it) => it.id === shelfId) ?? (din ? (shelves.find((it) => it.position === i.position) ?? [...shelves].sort((a, b) => a.position - b.position)[0]) : undefined);
  const full = shelf && shelf.id !== i.shelf_id && onShelf(rack, shelf.id).length >= MAX_ON_SHELF;
  // Keep the position valid: prefer the clicked or current slot, else the highest free one.
  useEffect(() => {
    if (boxed || shelf || starts.includes(position)) return; // in a box the holes are typed in
    const want = i.position !== undefined ? starts.find((x) => x <= i.position! && x + height - 1 >= i.position!) : undefined;
    setPosition(want ?? starts[0] ?? 0);
  }, [startsKey, height, !shelf]); // eslint-disable-line react-hooks/exhaustive-deps

  const node = deviceId ? nodes.find((n) => n.id === deviceId) : undefined;
  const exact = lib.byId.get(gearId);
  const mm = sizeOf(lib.byId.get(gearId || live.get(deviceId)?.faceplate?.gear || ""), gearId ? parts : live.get(deviceId)?.faceplate?.override?.parts, lib);
  // In a box the holes it covers follow from its size: worked out when it is new, or when what it is or how it
  // is turned changes. What was saved, or typed since, stays.
  const sizeKey = `${boxed}/${upright}/${gearId}/${deviceId}${draft.id ? "" : `/${mm?.join("x") ?? ""}/${kind}`}`;
  const wasBoxed = !!draft.id && isBox(racks.find((r) => r.id === i.rack_id) ?? {});
  const sized = useRef(wasBoxed ? sizeKey : "");
  useEffect(() => {
    if (sized.current === sizeKey) return;
    const before = sized.current;
    sized.current = sizeKey;
    if (!boxed) {
      if (before.startsWith("true") || (!before && wasBoxed)) setHeight(presetById.get(preset)?.height ?? 1);
      return;
    }
    const holes = Math.min(rack.units, boxHoles(mm, upright, kind));
    setHeight(holes);
    if (draft.id && wasBoxed) return;
    const wide = colsFor(mm, upright, kind);
    setCols(0);
    const want = draft.id ? 1 : (i.position ?? 1);
    const away = (a: number) => Math.abs(a - want);
    // The third asked for, else whichever has a free place nearest the hole asked for, the middle first.
    const asked = i.across !== undefined || before ? [side] : (["", "left", "right"] as Across[]);
    const best = asked
      .map((at) => ({ at, hole: freeStarts(rack, { kind, height: holes, mount: upright, across: at, cols: wide }, draft.id ?? 0).sort((a, b) => away(a) - away(b) || a - b)[0] }))
      .filter((x) => x.hole !== undefined)
      .sort((a, b) => away(a.hole!) - away(b.hole!))[0];
    setAcross(best?.at ?? side);
    setPosition(best?.hole ?? 1);
  }, [sizeKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const p = exact ? gearPreset(exact, parts, lib) : lookFor({ kind, preset, height: boxed ? 1 : height }, node);
  // The exact model an old look stands for, or the one the device is: offered, never set by itself.
  const offer = gearId ? undefined : (lib.byId.get(live.get(deviceId)?.faceplate?.gear ?? "") ?? lib.byId.get(exactOf[preset]?.gear ?? ""));
  const pickGear = (g: Gear, with_: Parts = {}) => {
    const n = newFromGear(g);
    const was = exact && gearName(exact);
    if (!model.trim() || model === was) setModel(gearName(g)); // what the user typed stays
    setGearId(g.id);
    setParts(with_);
    setKind(n.kind);
    setHeight(n.height);
    setPorts(n.ports ?? 0);
    setDepth(n.depth ?? "");
    setPicking(false);
  };
  const choices = presets.filter((x) => fitsWidth(x, rack.width) || x.id === preset);
  const s = devQ.trim().toLowerCase();
  const linkable = nodes
    // A linked controller can only be picked for the management port. Keep a legacy
    // placement editable so the user can check its cables before removing it.
    .filter((n) => (draft.id && n.id === i.device_id) || (!n.bmc_of && (!mounted.has(n.id) || mounted.get(n.id)!.item.id === draft.id)))
    .filter((n) => !s || n.id === deviceId || [n.name, n.model_name, n.model, n.vendor, n.mgmt_ip].some((x) => x?.toLowerCase().includes(s)))
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));

  const pickPreset = (id: string) => {
    setPreset(id);
    const np = presetById.get(id);
    if (np) {
      setKind(np.kind);
      setHeight(np.height);
      setPorts(np.ports ?? 0);
    }
  };
  const pickDevice = (id: string) => {
    setDeviceId(id);
    const n = nodes.find((x) => x.id === id);
    if (n && !draft.id && !preset) {
      const f = lookOf(n);
      setKind(f.kind);
      setPreset(f.preset ?? "");
      setHeight(f.height);
      setPorts(f.ports ?? 0);
    }
  };

  const panelID = kind === "patch" ? panelChoice ?? (roomId ? "" : nextPanelID(rack.items)) : "";
  const panelError = !/^[A-Z]{0,2}$/.test(panelID) ? tr("Use one or two letters (A–Z) or leave the panel ID blank.")
    : panelID && rack.items.some((it) => it.id !== draft.id && it.panel_id === panelID) ? panelConflict(panelID) : "";
  const placed = !!roomId || !!shelf || (!!position && starts.includes(position));
  const inRack: RackItemInput = {
    rack_id: rackId, kind, panel_id: panelID || undefined, preset, device_id: deviceId || undefined, label: label.trim(), model: model.trim(), ports, height, depth, gear: gearId || undefined, parts: gearId ? parts : undefined,
    ...(shelf ? { position: shelf.position, shelf_id: shelf.id, slot: shelf.id === i.shelf_id ? i.slot : onShelf(rack, shelf.id).length } : { position, side: mountSide }),
    orientation: shelf && !boxed && !din ? orientation || undefined : undefined,
    mount: shelf ? "" : upright, across: shelf ? "" : side, cols: boxed && !shelf ? cols || colsFor(mm, upright, kind) : 0, edge: boxed && !shelf && (edge === "" || edgesFor(upright).includes(edge)) ? edge : "",
  };
  const input: RackItemInput = roomId ? intoRoom(inRack, roomId, inRoomAt.trim()) : { ...inRack, ...fitTo(rack, inRack), room_id: 0, spot: "" };
  const ctlNow = useRef(ctl0 ?? "");
  const saver = useSavedValue(
    { input, ctl: hasMgmtPort(p) ? ctl : ctlNow.current },
    async (v) => {
      const was = ctlNow.current;
      await onStore(v.input, v.ctl !== was ? v.ctl : undefined, was || undefined);
      ctlNow.current = v.ctl;
    },
    { delay: 800, enabled: !!draft.id, valid: () => placed && !full && !panelError },
  );
  const close = () => {
    if (draft.id) void saver.flush();
    onClose();
  };
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (panelError) return;
    if (draft.id) {
      await saver.flush();
      if (saver.state !== "error") onClose();
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await onSave(input, hasMgmtPort(p) && ctl !== (ctl0 ?? "") ? ctl : undefined);
    } catch (x) {
      setErr(x instanceof Error ? placementMessage(x.message) : String(x));
    } finally {
      setBusy(false);
    }
  };

  const previewW = rack.width === 10 ? 250 : 500;
  const onRackShelf = shelf && !boxed && !din;
  const caseHeight = input.orientation && mm ? (orientation === "vertical" ? Math.max(mm[0], mm[2]) : Math.min(mm[0], mm[2])) : undefined;
  const previewH = Math.min(onRackShelf ? shelf.height : height, 6) * unitPitch(rack.width, previewW, compact) - (onRackShelf ? 7 : 2);
  const preview: RackItem = { id: draft.id ?? 0, panel_id: panelError ? undefined : input.panel_id, rack_id: rackId, kind, preset, device_id: deviceId || undefined, label, model, ports, position: 1, height: onRackShelf ? shelf.height : height, shelf_id: shelf?.id, orientation: input.orientation, mount: upright, across: side, cols: input.cols, edge: input.edge };
  const drawn = boxDraw(preview, mm);
  const clip = dinDraw([onRail({ ...preview, gear: gearId || undefined, parts }, mm, live.get(deviceId))], 1000)[0]!;
  const tall = Math.min(height, 20) * HOLE_PX - 2;
  const title = draft.id ? tr("Edit {name}", { name: label || node?.name || model || p.name }) : node ? tr("Mount {name}", { name: node.name }) : tr("Add hardware");

  return (
    <Modal title={title} onClose={close}>
      {picking && <PickStep rack={rack.width === 10 ? 10 : 19} initial={model} onPick={(g) => pickGear(g)} onBack={() => setPicking(false)} />}
      <form onSubmit={submit} className="item-form" style={picking ? { display: "none" } : undefined}>
        {roomId && !exact && !preset ? null : din ? (
          <div className="item-preview" aria-hidden="true">
            <span className="rk-item in-box on-din" style={{ height: clip.height, width: clip.width }}>
              <DinFace item={preview} preset={p} node={node} live={deviceId ? live.get(deviceId) : undefined} widthPx={clip.width} heightPx={clip.height} />
            </span>
          </div>
        ) : boxed && kind !== "shelf" && !shelf ? (
          <div className="item-preview" aria-hidden="true">
            <span className="rk-item in-box" style={{ height: tall, width: drawn.width }}>
              <BoxFace item={preview} preset={p} node={node} live={deviceId ? live.get(deviceId) : undefined} widthPx={drawn.width} heightPx={tall} />
            </span>
          </div>
        ) : (
        <div className={`item-preview ${rack.width === 10 ? "mini" : ""}`} aria-hidden="true">
          <span className="rk-item" style={{ height: previewH, width: previewW }}>
            {onRackShelf ? (
              <ShelfThing item={preview} preset={lookFor(input, node, live.get(deviceId))} node={node} live={live.get(deviceId)} widthPx={previewW} heightPx={previewH} />
            ) : (
              <RackFace
                item={preview}
                preset={p}
                node={node}
                live={deviceId ? live.get(deviceId) : undefined}
                narrow={rack.width === 10}
                widthPx={previewW}
                heightPx={previewH}
                ears={!boxed && !shelf && !roomId}
              />
            )}
          </span>
        </div>
        )}
        <div className="form-grid">
          {kind === "patch" && (
            <div className="wide rk-panel-id">
              <label>
                <span>{tr("Panel ID")} <span className="muted">{tr("(optional)")}</span></span>
                <input value={panelID} autoCapitalize="characters" spellCheck={false} aria-describedby="panel-id-help"
                  aria-invalid={!!panelError} onChange={(e) => setPanelChoice(e.target.value.trim().replace(/[a-z]/g, (c) => c.toUpperCase()))} />
              </label>
              <div id="panel-id-help">
                {panelError ? <span className="bad small" role="alert">{panelError}</span> : (
                  <>
                    <strong>{panelID}1 – {panelID}{ports || p.ports || 24}</strong>
                    <span className="muted small">{tr("Use one or two letters from the panel, or leave this blank for numbers only.")}</span>
                  </>
                )}
              </div>
            </div>
          )}
          <div className="wide gear-model">
            {exact ? (
              <p>
                <strong>{gearName(exact)}</strong> <span className="muted">{gearLine(exact, rack.width)}</span>
              </p>
            ) : (
              <p className="muted">{offer ? tr("A simple look. The exact model shows every port in its place.") : tr("No exact model chosen.")}</p>
            )}
            <span className="row">
              {offer && (
                <button type="button" onClick={() => pickGear(offer, exactOf[preset]?.gear === offer.id ? exactOf[preset]!.parts : {})}>
                  {tr("Use {name}", { name: gearName(offer) })}
                </button>
              )}
              <button type="button" onClick={() => setPicking(true)}>
                {exact ? tr("Change model") : tr("Choose an exact model")}
              </button>
              {exact && (
                <button type="button" onClick={() => (setGearId(""), setParts({}))}>
                  {tr("Use a simple look")}
                </button>
              )}
            </span>
            {exact && <GearParts gear={exact} parts={parts} onChange={setParts} />}
          </div>
          {!exact && (
            <label className="wide">
              {tr("Looks like")}
              <select value={preset} onChange={(e) => pickPreset(e.target.value)} autoFocus={!draft.id}>
                <option value="">{!preset && p.match && node ? tr("Automatic: {name}", { name: p.vendor ? `${p.vendor} ${p.name}` : p.name }) : tr("Default look ({kind})", { kind: kindNames[kind] })}</option>
                {categories.map((c) => {
                  const xs = choices.filter((x) => x.category === c.id);
                  return xs.length ? (
                    <optgroup key={c.id} label={c.label}>
                      {xs.map((x) => (
                        <option key={x.id} value={x.id}>
                          {x.vendor ? `${x.vendor} ${x.name}` : x.name} · {tr("{n}U", { n: x.height })}
                        </option>
                      ))}
                    </optgroup>
                  ) : null;
                })}
              </select>
            </label>
          )}
          <label>
            <span>
              {tr("Name")} <span className="muted">{tr("(optional)")}</span>
            </span>
            <input value={label} maxLength={80} placeholder={node?.name || (roomId ? tr("e.g. TV, Radio") : tr("e.g. pve-02, Patch A"))} onChange={(e) => setLabel(e.target.value)} />
          </label>
          <label>
            <span>
              {tr("Model")} <span className="muted">{tr("(optional)")}</span>
            </span>
            <input value={model} maxLength={120} placeholder={p.vendor ? `${p.vendor} ${p.name}` : tr("e.g. Dell PowerEdge R740")} onChange={(e) => setModel(e.target.value)} />
          </label>
          <label>
            {tr("Type")}
            <select value={kind} onChange={(e) => setKind(e.target.value as RackItemKind)}>
              {(Object.keys(kindNames) as RackItemKind[]).map((k) => (
                <option key={k} value={k}>
                  {kindNames[k]}
                </option>
              ))}
            </select>
          </label>
          {portLooks.has(p.look.t) ? (
            <label>
              {p.look.t === "pdu" ? tr("Outlets") : p.look.t === "pi" ? tr("Boards") : tr("Ports")}
              <span className="row" style={{ margin: 0 }}>
                <input
                  type="number"
                  className="num"
                  min={0}
                  max={96}
                  value={ports || p.ports || ""}
                  placeholder={tr("auto")}
                  onChange={(e) => setPorts(Math.max(0, Math.min(96, Math.floor(Number(e.target.value)) || 0)))}
                />
                {p.editPorts && (
                  <span className="presets inline">
                    {p.editPorts.map((n) => (
                      <button type="button" key={n} aria-pressed={(ports || p.ports) === n} onClick={() => setPorts(n)}>
                        {n}
                      </button>
                    ))}
                  </span>
                )}
              </span>
            </label>
          ) : (
            <span />
          )}
          <div className="wide field">
            <span className="field-label">
              {tr("Linked device")} <span className="muted">{p.look.t === "switch" || p.look.t === "server" ? tr("(optional: live status and ports)") : tr("(optional: live status)")}</span>
            </span>
            <span className="row" style={{ margin: 0 }}>
              <input type="search" placeholder={tr("Filter by name, model or IP")} value={devQ} onChange={(e) => setDevQ(e.target.value)} aria-label={tr("Filter devices")} style={{ flex: "1 1 150px" }} />
              <select value={deviceId} onChange={(e) => pickDevice(e.target.value)} style={{ flex: "2 1 220px", minWidth: 0 }} aria-label={tr("Linked device")}>
                <option value="">{tr("Not linked (offline or not on the network)")}</option>
                {linkable.map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.name || tr("unnamed")} · {kindLabel[n.kind] ?? n.kind}
                    {n.mgmt_ip ? ` · ${n.mgmt_ip}` : ""}
                    {n.vendor ? ` · ${n.vendor}` : ""}
                  </option>
                ))}
              </select>
            </span>
            {node && (
              <span className="muted small">
                <span className={`dot dot-${statusOf(node)}`} /> {statusText[statusOf(node)]} · <a href={href({ page: "device", id: node.id })}>{tr("open device page")}</a>
              </span>
            )}
          </div>
          {hasMgmtPort(p) && (
            <MgmtField
              kind={bmcKind(p.vendor, model, preset, node?.vendor)}
              value={ctl}
              onChange={setCtl}
              host={{ id: deviceId || undefined, vendor: node?.vendor || p.vendor, model: model || p.name, preset }}
              nodes={nodes.filter((n) => n.id !== deviceId && (n.id === ctl0 || (!n.bmc_of && !mounted.has(n.id))))}
            />
          )}
          <label>
            {rooms.length ? tr("Rack or room") : din ? tr("DIN rails") : boxed ? tr("Media box") : tr("Rack")}
            <select value={rackId} onChange={(e) => (setRackId(Number(e.target.value)), setShelfId(0))}>
              {racks.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name} ({isDin(r) ? railCount(r.units) : isBox(r) ? tn(r.units, "{n} hole", "{n} holes") : `${r.width === 10 ? "10″, " : ""}${tr("{n}U", { n: r.units })}`})
                </option>
              ))}
              {rooms.length > 0 && (
                <optgroup label={tr("Rooms")}>
                  <RoomOptions rooms={rooms} sign={-1} />
                </optgroup>
              )}
            </select>
          </label>
          {roomId ? (
            <label>
              <span>
                {tr("Where in the room")} <span className="muted">{tr("(optional)")}</span>
              </span>
              <input value={inRoomAt} maxLength={80} placeholder={tr("e.g. TV stand, on the wall")} onChange={(e) => setInRoomAt(e.target.value)} />
            </label>
          ) : din ? (
            <label>
              {tr("Clipped on")}
              <select value={shelf?.id ?? 0} onChange={(e) => setShelfId(Number(e.target.value))} disabled={shelves.length < 2}>
                {!shelf && <option value={0}>{tr("Nothing: this type doesn't go on a rail")}</option>}
                {[...shelves].sort((a, b) => b.position - a.position).map((x) => (
                  <option key={x.id} value={x.id}>
                    {spot(rack, x.position, 1)[0]!.toUpperCase() + spot(rack, x.position, 1).slice(1)}
                    {x.id === i.shelf_id ? ` ${tr("(where it is now)")}` : ""}
                  </option>
                ))}
              </select>
            </label>
          ) : boxed ? (
            <>
              <label>
                {tr("Rests on")}
                <select value={shelf ? shelf.id : 0} onChange={(e) => setShelfId(Number(e.target.value))} disabled={shelves.length === 0}>
                  <option value={0}>{tr("The backboard")}</option>
                  {shelves.map((x) => (
                    <option key={x.id} value={x.id}>
                      {itemName(x, new Map(nodes.map((n) => [n.id, n])))}, {spot(rack, x.position, x.height)}
                    </option>
                  ))}
                </select>
              </label>
              {!shelf && (
                <>
                  <label>
                    {tr("Lowest hole")}
                    <input type="number" className="num" min={1} max={rack.units} value={position || ""} onChange={(e) => setPosition(Math.max(0, Math.floor(Number(e.target.value)) || 0))} />
                  </label>
                  <label>
                    {tr("Highest hole")}
                    <input type="number" className="num" min={position} max={rack.units} value={position + height - 1 || ""} onChange={(e) => setHeight(Math.max(1, (Math.floor(Number(e.target.value)) || 0) - position + 1))} />
                  </label>
                  {kind !== "shelf" && (
                    <>
                      <label>
                        {tr("Mounted")}
                        <select value={mount} onChange={(e) => (setMount(e.target.value as Mount), setEdge(""), setCols(0))}>
                          <option value="">{tr("Flat (horizontal)")}</option>
                          <option value="upright" disabled={holdsThings}>{holdsThings ? tr("Upright (vertical): take what stands on it off first") : tr("Upright (vertical)")}</option>
                        </select>
                      </label>
                      <label>
                        {tr("Position across")}
                        <select value={across} onChange={(e) => setAcross(e.target.value as Across)}>
                          <option value="left">{tc("side", "Left")}</option>
                          <option value="">{tr("Middle")}</option>
                          <option value="right">{tc("side", "Right")}</option>
                        </select>
                      </label>
                      <label>
                        {tr("Width it takes")}
                        <select value={input.cols} onChange={(e) => setCols(Number(e.target.value))}>
                          <option value={1}>{tr("One third of the box")}</option>
                          <option value={2}>{tr("Two thirds")}</option>
                          <option value={3}>{tr("The whole width")}</option>
                        </select>
                      </label>
                      <label>
                        {tr("Ports face")}
                        <select value={edgeOf({ mount: upright, across: side, edge: input.edge })} onChange={(e) => setEdge(e.target.value as Edge)}>
                          {edgesFor(upright).map((x) => (
                            <option key={x} value={x}>
                              {{ top: tc("side", "Up"), bottom: tc("side", "Down"), left: tc("side", "Left"), right: tc("side", "Right") }[x]}
                            </option>
                          ))}
                        </select>
                      </label>
                    </>
                  )}
                </>
              )}
            </>
          ) : (
            <>
          <label>
                {tr("Height (U)")}
                <input type="number" className="num" min={1} max={rack.units} value={shelf ? shelf.height : height} disabled={!!shelf} title={shelf ? tr("The shelf's height") : undefined} onChange={(e) => setHeight(Math.max(1, Math.floor(Number(e.target.value)) || 1))} />
          </label>
          <label className="wide">
                {tr("Position")}
            <select
              value={shelf ? `s${shelf.id}` : position}
              onChange={(e) => {
                const v = e.target.value;
                if (v.startsWith("s")) return setShelfId(Number(v.slice(1)));
                if (shelfId) setHeight(presetById.get(preset)?.height ?? 1);
                setShelfId(0);
                setPosition(Number(v));
              }}
              disabled={starts.length === 0 && shelves.length === 0}
            >
                  {starts.length === 0 && <option value={0}>{tr("No {n}U space free in this rack", { n: height })}</option>}
              {shelves.length > 0 && (
                    <optgroup label={tr("On a shelf")}>
                  {shelves.map((x) => (
                    <option key={x.id} value={`s${x.id}`}>
                          {tr("On {name}, {place}", { name: itemName(x, new Map(nodes.map((n) => [n.id, n]))), place: spot(rack, x.position, x.height) })}
                          {x.id === i.shelf_id ? ` ${tr("(where it is now)")}` : ""}
                    </option>
                  ))}
                </optgroup>
              )}
                  <optgroup label={tr("In the rack")}>
                {starts.map((x) => (
                  <option key={x} value={x}>
                    {spot(rack, x, height)}
                        {draft.id && !i.shelf_id && x === i.position && rackId === i.rack_id && height === i.height && mountSide === (i.side ?? "front") ? ` ${tr("(where it is now)")}` : ""}
                  </option>
                ))}
              </optgroup>
            </select>
          </label>
          {onRackShelf && (
            <label>
              {tr("Orientation")}
              <select value={orientation} onChange={(e) => setOrientation(e.target.value as typeof orientation)}>
                <option value="">{tr("Model default")}</option>
                <option value="horizontal">{tr("Horizontal")}</option>
                <option value="vertical">{tr("Vertical")}</option>
              </select>
            </label>
          )}
          {input.orientation && shelf && (
            <span className="wide muted small">
              {caseHeight && caseHeight > shelf.height * 44.45 && <strong>{tr("The case is {n} mm high and exceeds the shelf space.", { n: caseHeight })} </strong>}
              {tr("Display only. Follow the manufacturer's mounting instructions.")}
            </span>
          )}
        {!shelf && (
          <>
            <label>
                    {tr("Mounted on the")}
              <select value={mountSide} onChange={(e) => setMountSide(e.target.value as Face)}>
                      <option value="front">{tr("Front rails")}</option>
                      <option value="rear">{tr("Rear rails")}</option>
              </select>
            </label>
            <label>
                    {tr("Depth")}
              <select value={depth} onChange={(e) => setDepth(e.target.value as NonNullable<RackItem["depth"]>)}>
                      <option value="">{fullDepth({ kind }) ? tr("Usual for its type (full)") : tr("Usual for its type (shallow)")}</option>
                      <option value="full">{tr("Full: blocks the other side too")}</option>
                      <option value="half">{tr("Shallow: the other side stays free")}</option>
              </select>
            </label>
          </>
        )}
            </>
          )}
        </div>
        {full && <p className="warn-text small">{din ? tr("That rail holds {n} things already.", { n: MAX_ON_SHELF }) : tr("That shelf holds {n} things already.", { n: MAX_ON_SHELF })}</p>}
        {boxed && !shelf && !placed && (
          <p className="warn-text small">
            {position < 1 || position + height - 1 > rack.units ? tr("{place} don't fit in {n} holes.", { place: spot(rack, position, height), n: rack.units }) : tr("{place} aren't free.", { place: spot(rack, position, height) })}
          </p>
        )}
        {!roomId && !boxed && p.width === 10 && rack.width === 19 && <p className="muted small">{tr("This is made for 10″ racks; it's drawn full width here.")}</p>}
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <div className="form-actions">
          {onRemove && (
            <button type="button" className="danger" disabled={busy} onClick={() => void onRemove()}>
              <Icon name="trash" size={15} /> {roomId ? tr("Remove from the room") : din ? tr("Take off the rail") : tr("Remove from rack")}
            </button>
          )}
          <span className="spacer" />
          {draft.id ? (
            <>
              <SaveStatus state={saver.state} error={placementMessage(saver.error)} />
              <button type="button" disabled={!!panelError} onClick={() => void saver.flush().then(() => onDuplicate({ ...input, id: draft.id! }))} title={tr("Another one like it, not linked to a device")}>
                {tr("Duplicate")}
              </button>
              <button type="submit" className="primary" disabled={!!panelError}>
                {tc("button", "Done")}
              </button>
            </>
          ) : (
            <>
              <button type="button" onClick={onClose}>
                {tr("Cancel")}
              </button>
              <button type="submit" className="primary" disabled={busy || !placed || !!full || !!panelError}>
                {busy ? tr("Saving…") : roomId ? tr("Add") : tr("Mount")}
              </button>
            </>
          )}
        </div>
      </form>
    </Modal>
  );
}

/** An item's management controller (iLO / iDRAC): which device on the network it is. */
function MgmtField({ kind, value, onChange, host, nodes }: {
  kind: string;
  value: string;
  onChange: (v: string) => void;
  host: { id?: string; vendor?: string; model?: string; preset?: string };
  nodes: TopoNode[];
}) {
  const choices = controllerCandidates(host, nodes);
  const name = kind === "BMC" ? "iLO / iDRAC" : kind;
  const opt = (n: TopoNode) => (
    <option key={n.id} value={n.id}>
      {n.name}
      {n.mgmt_ip && n.mgmt_ip !== n.name ? ` · ${n.mgmt_ip}` : ""}
      {n.vendor ? ` · ${n.vendor}` : ""}
    </option>
  );
  return (
    <label className="wide">
      <span>
        {name} <span className="muted">{tr("(management port: which device on the network it is)")}</span>
      </span>
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">{tr("Not set")}</option>
        {choices.some((c) => c.suggested) && <optgroup label={tr("Likely")}>{choices.filter((c) => c.suggested).map((c) => opt(c.n))}</optgroup>}
        <optgroup label={tr("Other devices")}>{choices.filter((c) => !c.suggested).map((c) => opt(c.n))}</optgroup>
      </select>
      <span className="muted small">{tr("Cables to it are drawn into this server's {name} port, even while the server itself is off.", { name })}</span>
    </label>
  );
}
