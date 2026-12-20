// Racks (decision 0019): draw 19" or 10" mini racks of any height and mount
// hardware in them. Every item is drawn from the hardware library
// (hardware.ts); linking it to an inventory device adds live status and, for
// switches and servers, live ports.
//
// Two modes. Arrange: drag hardware from the side lists or within the racks;
// click an empty slot or an item for a form. Cabling: the hardware is locked
// and the racks become a canvas you zoom with the wheel and pan by dragging;
// click a port, then the port it connects to; click a cable to edit it in the
// panel on the right. Zoom is a transform on a fixed layout, so ports never
// change size or move relative to each other.
// U1 is the bottom of a rack; an item fills position .. position+height-1.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type DragEvent, type FormEvent } from "react";
import { api, HttpError, type BMC, type Ports, type Rack, type RackCable, type RackItem, type RackItemInput, type RackItemKind, type TopoLink, type TopoNode } from "./api";
import { bmcKind, controllerCandidates, hasMgmtPort } from "./bmc";
import { KindIcon, kindLabel, statusOf } from "./DeviceNodeView";
import { Icon } from "./Icons";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";
import { Modal } from "./ManualTools";
import { PortMapMenu } from "./PortMapExport";
import { PageBar, PageHeader } from "./Shell";
import { RackFace } from "./RackFace";
import { categories, fitsWidth, kindForDevice, kindNames, matchPreset, presetById, presetFor, presets, type Category, type Preset } from "./hardware";
import { href, navigate, useViewState } from "./route";
import { useStream } from "./useStream";
import { cableHex, speedText } from "./cables";
import { buildWires, CableForm, CableLegend, CableOverlay, itemName, portName, RouteBuilder, RouteForm, wireColor, type ColorMode, type Wire, type WireEnd } from "./RackCables";
import { usePanZoom, useZoom, type PanZoom } from "./usePanZoom";
import { uiScale } from "./uiSize";
import { PHONE, TOUCH, matches, useMedia } from "./usePhone";

// The racks are always laid out at one size: px per rack unit and a 19" rack's width.
const U_PX = 30;
const RACK_W = 560;
const rackWidth = (inches: number) => Math.round(RACK_W * (inches === 10 ? 0.56 : 1));
const RAILS = 72; // cabinet padding + both number rails
const MIN_ZOOM = 0.25;
const MAX_ZOOM = 4;
const DOCK_W = 380; // the cabling panel on the right, px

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

function span(position: number, height: number): string {
  return height === 1 ? `U${position}` : `U${position}–U${position + height - 1}`;
}

function deviceText(n: TopoNode): string {
  return [n.vendor, n.model, n.model_name].filter(Boolean).join(" ");
}

/** A library look for a device: from its model, else from its name (a server named after its model). */
function matchDevice(n: TopoNode): Preset | undefined {
  return matchPreset(deviceText(n)) ?? matchPreset(n.name);
}

/** What mounting a device creates: its type, look and height. */
function forDevice(n: TopoNode, catalogU?: number): { kind: RackItemKind; preset: string; height: number } {
  const kind = kindForDevice(n.kind);
  const p = matchDevice(n);
  if (p) return { kind: p.kind, preset: p.id, height: p.height };
  const height = catalogU && catalogU > 0 ? Math.max(1, Math.ceil(catalogU)) : kind === "server" || kind === "storage" ? 2 : 1;
  return { kind, preset: "", height };
}

/** How to draw an item: its chosen look, else one matching its device's model, else its type's default. */
function lookFor(it: Pick<RackItem, "kind" | "preset" | "height">, node?: TopoNode): Preset {
  if (!it.preset && node) {
    const m = matchDevice(node);
    if (m && m.height === it.height) return m;
  }
  return presetFor(it.kind, it.preset, it.height);
}

/** Positions where an item of this height fits, highest first. */
function freeStarts(r: Rack, height: number, except = 0): number[] {
  const out: number[] = [];
  for (let p = r.units - height + 1; p >= 1; p--) {
    const clash = r.items.some((it) => it.id !== except && it.position <= p + height - 1 && it.position + it.height - 1 >= p);
    if (!clash) out.push(p);
  }
  return out;
}

function fits(r: Rack, position: number, height: number, except = 0): boolean {
  return position >= 1 && position + height - 1 <= r.units && freeStarts(r, height, except).includes(position);
}

type NewItem = Omit<RackItemInput, "rack_id" | "position">;
type Drag = { what: "new"; item: NewItem; offset: number } | { what: "item"; item: RackItem; offset: number };
type Draft = { id?: number; init: Partial<RackItemInput> };
type Pending = { rack: number; item: number; key: string };
type Mode = "arrange" | "cabling";

export function RacksPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [racks, setRacks] = useState<Rack[] | null>(null);
  const [maxUnits, setMaxUnits] = useState(60);
  const [nodes, setNodes] = useState<TopoNode[]>([]);
  const [heights, setHeights] = useState<Map<string, number>>(new Map());
  const [live, setLive] = useState<Map<string, Ports>>(new Map());
  const [err, setErr] = useState("");
  const [toast, setToast] = useState("");
  const [rackForm, setRackForm] = useState<Rack | "new" | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [tab, setTab] = useState<"devices" | "hardware">("devices");
  const [cables, setCables] = useState<RackCable[]>([]);
  const [colors, setColors] = useState<string[]>(Object.keys(cableHex));
  const [links, setLinks] = useState<TopoLink[]>([]);
  const [bmcs, setBmcs] = useState<BMC[]>([]);
  const [mode, setModeState] = useViewState<Mode>("mode", () => (stored("rackward.rackmode", "arrange") === "cabling" ? "cabling" : "arrange"));
  const [showCables, setShowCables] = useState(() => stored("rackward.rackcables", "on") === "on");
  const [showFound, setShowFound] = useState(() => stored("rackward.rackfound", "on") === "on");
  const [color, setColor] = useState("blue");
  const [pending, setPending] = useState<Pending | null>(null);
  const [wireEdit, setWireEdit] = useState<Wire | null>(null);
  const [colorMode, setColorModeState] = useState<ColorMode>(() => (stored("rackward.rackcolor", "speed") === "color" ? "color" : "speed"));
  const [side, setSide] = useState<"front" | "back">("front");
  const [exitText, setExitText] = useState<string | null>(null); // "leaves the rack" being typed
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
  const [hover, setHover] = useState<{ rack: number; position: number; height: number; ok: boolean } | null>(null);
  const cabling = mode === "cabling";

  const fail = useCallback(
    (e: unknown) => {
      if (e instanceof HttpError && e.status === 401) onLoggedOut();
      else setErr(e instanceof Error ? e.message : String(e));
    },
    [onLoggedOut],
  );
  const loadRacks = useCallback(
    () =>
      Promise.all([api.racks(), api.bmcs().catch(() => [] as BMC[])])
        .then(([r, b]) => (setRacks(r.racks), setCables(r.cables ?? []), r.colors?.length && setColors(r.colors), setMaxUnits(r.max_units || 60), setBmcs(b), setErr("")))
        .catch(fail),
    [fail],
  );
  const loadNodes = useCallback(() => api.topology().then((t) => (setNodes(t.nodes), setLinks(t.links))).catch(fail), [fail]);
  useEffect(() => {
    void loadRacks();
    void loadNodes();
    api
      .faceplates()
      .then((r) => setHeights(new Map(r.devices.filter((d) => d.height_u).map((d) => [d.id, d.height_u!]))))
      .catch(() => undefined);
  }, [loadRacks, loadNodes]);

  const byId = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes]);

  // Live ports of every linked device that has any, refreshed after each scan.
  const [scan, setScan] = useState(0);
  const linked = useMemo(
    () =>
      [...new Set((racks ?? []).flatMap((r) => r.items.map((it) => it.device_id ?? "")).filter((id) => id && (byId.get(id)?.ports ?? 0) > 0))]
        .sort()
        .join(","),
    [racks, byId],
  );
  useEffect(() => {
    if (!linked) return;
    let alive = true;
    Promise.all(linked.split(",").map((id) => api.ports(id).then((p) => [id, p] as const).catch(() => null))).then((rs) => {
      if (alive) setLive(new Map(rs.filter((x): x is readonly [string, Ports] => x !== null)));
    });
    return () => {
      alive = false;
    };
  }, [linked, scan]);
  const stream = useStream({
    onEvents: () => void loadNodes(),
    onCycle: () => (void loadNodes(), setScan((s) => s + 1)),
    onError: () => undefined,
  });

  const mounted = useMemo(() => {
    const m = new Map<string, { rack: Rack; item: RackItem }>();
    for (const r of racks ?? []) for (const it of r.items) if (it.device_id) m.set(it.device_id, { rack: r, item: it });
    return m;
  }, [racks]);

  // Management controllers: controller device → the item it manages, and back.
  const { bmcItem, itemBmc } = useMemo(() => {
    const byDev = new Map<string, number>();
    for (const r of racks ?? []) for (const it of r.items) if (it.device_id) byDev.set(it.device_id, it.id);
    const bmcItem = new Map<string, number>();
    const itemBmc = new Map<number, string>();
    for (const b of bmcs) {
      const item = b.host_item_id || (b.host_device_id ? byDev.get(b.host_device_id) : undefined);
      if (!item) continue;
      bmcItem.set(b.device_id, item);
      itemBmc.set(item, b.device_id);
    }
    return { bmcItem, itemBmc };
  }, [racks, bmcs]);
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
    onPick(null);
  }, [mode, onPick]);
  const setMode = (m: Mode) => {
    setModeState(m);
    store("rackward.rackmode", m);
  };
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
        return;
      }
      if (typing || draft || rackForm) return;
      if (e.key === "+" || e.key === "=") zoomBy(1.25);
      else if (e.key === "-") zoomBy(1 / 1.25);
      else if (e.key === "0") fitView("all");
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [cabling, pending, wireEdit, exitText, draft, rackForm, zoomBy, fitView, building, onPick]);

  // Everything to draw, across racks: cables typed in, then discovered links nobody routed.
  const wires = useMemo(
    () => buildWires({ racks: racks ?? [], cables, links, byId, live, showFound, bmcItem }),
    [racks, cables, links, byId, live, showFound, bmcItem],
  );
  const itemRack = useMemo(() => {
    const m = new Map<number, number>();
    for (const r of racks ?? []) for (const it of r.items) m.set(it.id, r.id);
    return m;
  }, [racks]);
  const allItems = useMemo(() => new Map((racks ?? []).flatMap((r) => r.items.map((it) => [it.id, it] as const))), [racks]);
  /** A port for people: its live name with the faceplate position's ("Port7 (1gb 1)", decision 0083). */
  const portText = (item: number, key: string) => {
    const dev = allItems.get(item)?.device_id;
    return (dev && live.get(dev)?.ports.find((p) => p.name === key)?.display) || portName(key);
  };
  const drawCables = cabling || showCables;

  // Plugs drawn in the front ports of every cable that is drawn.
  const plugs = useMemo(() => {
    const m = new Map<number, Map<string, string>>();
    const put = (item: number, port: string, c: string) => {
      if (/^r\d+$/.test(port)) return; // the back of a patch panel isn't seen from the front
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
  const onPort = (r: Rack, it: RackItem, key0: string, iface?: string) => {
    if (!cabling) {
      if (iface && it.device_id) navigate({ page: "device", id: it.device_id, port: iface });
      return;
    }
    // Patch panels have a back: the same port, "r<N>".
    const key = it.kind === "patch" && side === "back" && /^\d+$/.test(key0) ? `r${key0}` : key0;
    // The route builder asked for a port: hand it this one.
    if (pickRef.current) return pickRef.current(it.id, key);
    const existing = wireAt(it.id, key);
    if (!pending) {
      setExitText(null);
      if (existing) return (setWireEdit(existing), setDockOpen(true));
      setWireEdit(null);
      setDockOpen(true);
      return setPending({ rack: r.id, item: it.id, key });
    }
    if (pending.item === it.id && pending.key === key) return setPending(null);
    if (existing) return setErr(`${itemName(it, byId)} ${portText(it.id, key)} already has a cable. Press Esc, then click it to change or remove that cable.`);
    const from = pending;
    setPending(null);
    void act(() => api.patch({ a_item: from.item, a_port: from.key, b_item: it.id, b_port: key, color }), "Cable added.");
  };
  const leaveRack = (where: string) => {
    if (!pending || !where.trim()) return;
    const from = pending;
    setPending(null);
    setExitText(null);
    void act(() => api.patch({ a_item: from.item, a_port: from.key, exit: where.trim(), color }), "Cable added.");
  };
  // The ports a cable end can be plugged into on an item: its management and
  // network port, a patch panel's fronts and backs, a switch's ports (live, or
  // as drawn), a linked device's physical ports as it reports them.
  const portChoices = (itemId: number) => {
    const it = allItems.get(itemId);
    if (!it) return [];
    const node = it.device_id ? byId.get(it.device_id) : undefined;
    const pr = lookFor(it, node);
    const lv = it.device_id ? live.get(it.device_id) : undefined;
    const out: { name: string; label: string }[] = [];
    if (hasMgmtPort(pr.look.t)) {
      const m = mgmtFor(it, pr, node);
      out.push({ name: "bmc", label: `${m.kind} — management port${m.name ? ` (${m.name})` : ""}` });
    }
    if (it.device_id && pr.look.t !== "switch" && pr.look.t !== "patch") out.push({ name: "nic", label: "Network port (which one isn't known)" });
    if (pr.look.t === "patch") {
      const n = it.ports || pr.ports || 24;
      for (let i = 1; i <= n; i++) out.push({ name: String(i), label: `Front ${i}` });
      for (let i = 1; i <= n; i++) out.push({ name: `r${i}`, label: `Back of ${i}` });
    }
    const phys = (lv?.ports ?? []).filter((x) => x.physical);
    for (const x of phys)
      out.push({
        name: x.name,
        label: `${x.display || x.name}${x.bond_parent ? ` (in ${x.bond_parent})` : ""}${x.oper_up ? ` · up${x.speed_mbps ? ` ${speedText(x.speed_mbps)}` : ""}` : " · no link"}`,
      });
    if (pr.look.t === "switch" && phys.length === 0) {
      const n = it.ports || pr.ports || 0;
      for (let i = 1; i <= n; i++) out.push({ name: `p${i}`, label: `Port ${i}` });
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
      const mountedItem = [...allItems.values()].find((it) => it.device_id === e.device_id);
      const item = mountedItem?.id ?? bmcItem.get(e.device_id);
      if (!item || ends.has(item)) continue;
      const port = mountedItem ? e.interface || "nic" : "bmc";
      const what = mountedItem ? itemName(mountedItem, byId) : `the ${mgmtFor(allItems.get(item)!, lookFor(allItems.get(item)!), undefined).kind} of ${itemName(allItems.get(item), byId)}`;
      return { item, port, why: `${byId.get(e.device_id)?.name ?? "The other end"} is ${what}.` };
    }
    return undefined;
  };
  const onWire = (w: Wire) => {
    if (!cabling || pending || building) return;
    if (w.cable || w.link) (setWireEdit(w), setDockOpen(true));
  };

  const say = (m: string) => {
    setToast(m);
    window.setTimeout(() => setToast((t) => (t === m ? "" : t)), 4000);
  };
  const act = async (f: () => Promise<unknown>, done?: string) => {
    try {
      await f();
      setErr("");
      if (done) say(done);
    } catch (e) {
      fail(e);
    }
    await loadRacks();
  };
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
  };
  const target = (e: DragEvent, r: Rack) => {
    const d = drag.current;
    if (!d) return null;
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const under = Math.floor((rect.bottom - e.clientY) / (rect.height / r.units)) + 1;
    const h = d.item.height;
    const position = Math.max(1, Math.min(r.units - h + 1, under - d.offset));
    return { rack: r.id, position, height: h, ok: fits(r, position, h, d.what === "item" ? d.item.id : 0) };
  };
  const onOver = (e: DragEvent, r: Rack) => {
    const t = target(e, r);
    if (!t) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = t.ok ? "move" : "none";
    if (!hover || hover.rack !== t.rack || hover.position !== t.position || hover.ok !== t.ok || hover.height !== t.height) setHover(t);
  };
  const onDrop = (e: DragEvent, r: Rack) => {
    e.preventDefault();
    const t = target(e, r);
    const d = drag.current;
    endDrag();
    if (!t || !d || !t.ok) return;
    if (d.what === "item") {
      if (d.item.rack_id === r.id && d.item.position === t.position) return;
      const { id, ...rest } = d.item;
      void act(() => api.editItem(id, { ...rest, rack_id: r.id, position: t.position }), `Moved to ${r.name}, ${span(t.position, d.item.height)}.`);
    } else {
      void act(() => api.mount({ ...d.item, rack_id: r.id, position: t.position }), `Mounted in ${r.name}, ${span(t.position, d.item.height)}.`);
    }
  };

  const newFromDevice = (n: TopoNode): NewItem => ({ device_id: n.id, ...forDevice(n, heights.get(n.id)) });
  const newFromPreset = (p: Preset): NewItem => ({ kind: p.kind, preset: p.id, height: p.height, ports: p.ports });

  const totalUnits = racks?.reduce((n, r) => n + r.units, 0) ?? 0;
  const usedUnits = racks?.reduce((n, r) => n + r.items.reduce((m, it) => m + it.height, 0), 0) ?? 0;
  // Anything that moves a port on screen: the racks, each item's place and look (which can change
  // when its device's model arrives), and the live ports drawn on it.
  const layoutKey = `${mode}/${(racks ?? [])
    .map(
      (r) =>
        `${r.id}:${r.units}:${r.width}:${r.items
          .map((it) => {
            const node = it.device_id ? byId.get(it.device_id) : undefined;
            const lv = it.device_id ? live.get(it.device_id) : undefined;
            return `${it.id}@${it.position}+${it.height}:${lookFor(it, node).id}:${it.ports}:${lv ? lv.ports.filter((p) => p.physical).map((p) => p.name).join(".") : ""}`;
          })
          .join(",")}`,
    )
    .join(";")}`;
  const typed = wires.filter((w) => w.cable).length;
  const found = wires.length - typed;

  const rackViews = (racks ?? []).map((r) => (
    <RackView
      key={r.id}
      mgmtFor={mgmtFor}
      r={r}
      byId={byId}
      live={live}
      U={U_PX}
      W={rackWidth(r.width)}
      plugs={plugs}
      locked={cabling}
      pending={pending?.rack === r.id ? pending : null}
      onPort={(it, key, iface) => onPort(r, it, key, iface)}
      dragging={dragging}
      hover={hover?.rack === r.id ? hover : null}
      onEdit={() => setRackForm(r)}
      onItem={(it) => setDraft({ id: it.id, init: it })}
      onFree={(position) => setDraft({ init: { rack_id: r.id, position } })}
      onDragStart={startDrag}
      onDragEnd={endDrag}
      onOver={(e) => onOver(e, r)}
      onLeave={() => setHover(null)}
      onDrop={(e) => onDrop(e, r)}
    />
  ));
  const overlay = (
    <CableOverlay
      wires={wires}
      itemRack={itemRack}
      mode={colorMode}
      layoutKey={layoutKey}
      interactive={cabling && !pending}
      active={wireEdit?.key}
      onWire={onWire}
    />
  );
  const pendingName = pending ? `${itemName(allItems.get(pending.item), byId)}, ${portText(pending.item, pending.key)}` : "";

  return (
    <div className="page">
      <PageBar stream={stream} />
      <main className="page-body">
        <PageHeader
          title="Racks"
          sub={
            racks && racks.length > 0
              ? `${racks.length} rack${racks.length === 1 ? "" : "s"} · ${usedUnits} of ${totalUnits} U used · ${mounted.size} linked to a device · ${typed} cable${typed === 1 ? "" : "s"}`
              : "Draw your racks and mount your hardware in them."
          }
        >
          <PortMapMenu />
          {!cabling && (
            <>
              <button onClick={() => setDraft({ init: {} })} disabled={!racks?.length}>
                <Icon name="plus" size={16} /> Add hardware
              </button>
              <button className="primary" onClick={() => setRackForm("new")}>
                <Icon name="rack" size={16} /> New rack
              </button>
            </>
          )}
        </PageHeader>
        {err && (
          <p className="error" role="alert">
            {err}{" "}
            <button className="linklike" onClick={() => setErr("")}>
              dismiss
            </button>
          </p>
        )}
        {toast && (
          <div className="toast" role="status">
            <span className="dot dot-up" /> {toast}
          </div>
        )}

        {racks && racks.length > 0 && (
          <div className="rk-toolbar">
            <span className="seg rk-mode" role="group" aria-label="Mode">
              <button aria-pressed={!cabling} onClick={() => setMode("arrange")} title="Mount, move and edit hardware">
                <Icon name="rack" size={15} /> Arrange hardware
              </button>
              <button aria-pressed={cabling} onClick={() => setMode("cabling")} title="Hardware locked: zoom, pan and patch cables">
                <Icon name="cable" size={15} /> Cabling
              </button>
            </span>
            {cabling ? (
              <>
                <ZoomControl pz={pz} fitView={fitView} />
                <span className="seg" role="group" aria-label="Color cables by">
                  <button aria-pressed={colorMode === "speed"} onClick={() => setColorMode("speed")} title="Color by link speed; line by cable type">
                    Speed &amp; type
                  </button>
                  <button aria-pressed={colorMode === "color"} onClick={() => setColorMode("color")} title="Each cable in its own color">
                    Cable color
                  </button>
                </span>
                <label className="check">
                  <input type="checkbox" checked={showFound} onChange={(e) => toggleFound(e.target.checked)} /> Discovered links
                </label>
                <span className="spacer" />
                <span className="muted small rk-hint-inline">
                  {touch ? "Pinch to zoom · drag to move around · tap a port to patch" : "Scroll to zoom · drag to move around · click a port to patch"}
                </span>
              </>
            ) : (
              <>
                <label className="check">
                  <input type="checkbox" checked={showCables} onChange={(e) => toggleCables(e.target.checked)} /> Show cables
                </label>
                {showCables && (
                  <label className="check">
                    <input type="checkbox" checked={showFound} onChange={(e) => toggleFound(e.target.checked)} /> Discovered links
                  </label>
                )}
                <span className="spacer" />
                <span className="muted small rk-hint-inline">To patch or edit cables, switch to Cabling.</span>
              </>
            )}
          </div>
        )}
        {racks && racks.length === 0 ? (
          <section className="card empty">
            <Icon name="rack" size={44} />
            <h3>No racks yet</h3>
            <p>Create a rack (a full 19″ rack or a 10″ mini rack), choose how many units it has, then drag your hardware into it.</p>
            <button className="primary" onClick={() => setRackForm("new")}>
              <Icon name="plus" size={16} /> Create your first rack
            </button>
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
                {rackViews}
              </div>
              {dockOpen ? (
                <aside className="rk-dock" data-nopan aria-label="Cabling panel">
                  {building ? (
                    <RouteBuilder
                      start={building.start}
                      racks={racks}
                      cables={cables}
                      byId={byId}
                      colors={colors}
                      portChoices={portChoices}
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
                      byId={byId}
                      suggest={routeSuggestion(wireEdit)}
                      colors={colors}
                      ends={[
                        `${itemName(allItems.get(wireEdit.a.item), byId)}, ${portText(wireEdit.a.item, wireEdit.a.port)}`,
                        wireEdit.b ? `${itemName(allItems.get(wireEdit.b.item), byId)}, ${portText(wireEdit.b.item, wireEdit.b.port)}` : `leaves the rack: ${wireEdit.exit}`,
                      ]}
                      portChoices={portChoices}
                      onClose={() => setWireEdit(null)}
                      onDone={formDone}
                      onStored={loadRacks}
                    />
                  ) : wireEdit && wireEdit.link ? (
                    <RouteForm
                      key={wireEdit.key}
                      wire={wireEdit}
                      racks={racks}
                      cables={cables}
                      byId={byId}
                      colors={colors}
                      portChoices={portChoices}
                      onClose={() => setWireEdit(null)}
                      onDone={formDone}
                    />
                  ) : (
                    <div className="dock-body">
                      <header className="dock-head">
                        <h3>{pending ? "Cable in hand" : "Cabling"}</h3>
                        <button className="icon-btn ghost" onClick={() => setDockOpen(false)} title="Hide this panel" aria-label="Hide panel">
                          <Icon name="chevronRight" size={16} />
                        </button>
                      </header>
                      {pending ? (
                        <div className="dock-step">
                          <p>
                            From <strong>{pendingName}</strong>.
                          </p>
                          <p className="muted">Click the port at the other end, in any rack. Esc cancels.</p>
                          <button
                            className="primary"
                            onClick={() => {
                              setBuilding({ start: { item: pending.item, port: pending.key } });
                              setPending(null);
                            }}
                          >
                            Build a full route from here…
                          </button>
                          {exitText === null ? (
                            <button onClick={() => setExitText("")}>It leaves the rack…</button>
                          ) : (
                            <form
                              className="dock-exit"
                              onSubmit={(e) => {
                                e.preventDefault();
                                leaveRack(exitText);
                              }}
                            >
                              <label>
                                Where does it go?
                                <input autoFocus value={exitText} maxLength={80} placeholder="e.g. office wall jack 12, upstairs AP" onChange={(e) => setExitText(e.target.value)} />
                              </label>
                              <span className="row">
                                <button type="submit" className="primary" disabled={!exitText.trim()}>
                                  Add cable
                                </button>
                                <button type="button" onClick={() => setExitText(null)}>
                                  Back
                                </button>
                              </span>
                            </form>
                          )}
                          <button className="linklike" onClick={() => setPending(null)}>
                            Cancel this cable
                          </button>
                        </div>
                      ) : (
                        <>
                        <button className="primary rb-open" onClick={() => setBuilding({})}>
                          <Icon name="cable" size={16} /> New cable route…
                        </button>
                        <ol className="dock-how">
                          <li>Click a free port to pick up a cable, then click the port it goes to.</li>
                          <li>Click a cable, or a port that has one, to edit, re-plug or remove it.</li>
                          <li>Click a grey discovered link to say how it really runs (through a patch panel, out of the rack).</li>
                          <li>
                            <strong>New cable route</strong> lays a whole run by hand (switch → patch panel → server), for cables that are
                            plugged in but have no link yet.
                          </li>
                        </ol>
                        </>
                      )}
                      <div className="field">
                        <span className="field-label">New cables</span>
                        <span className="swatches" role="group" aria-label="New cable color">
                          {colors.map((c) => (
                            <button key={c} className="sw" aria-pressed={color === c} title={c} style={{ background: cableHex[c] }} onClick={() => setColor(c)} />
                          ))}
                        </span>
                      </div>
                      <div className="field">
                        <span className="field-label">Patch panel clicks go to its</span>
                        <span className="seg" role="group" aria-label="Patch panel side">
                          <button aria-pressed={side === "front"} onClick={() => setSide("front")}>
                            Front
                          </button>
                          <button aria-pressed={side === "back"} onClick={() => setSide("back")}>
                            Back
                          </button>
                        </span>
                      </div>
                      <p className="muted small">
                        {typed} cable{typed === 1 ? "" : "s"} described{showFound ? ` · ${found} discovered link${found === 1 ? "" : "s"} not routed yet` : ""}.
                      </p>
                      <CableLegend mode={colorMode} />
                    </div>
                  )}
                </aside>
              ) : (
                <button className="rk-dock-tab" data-nopan onClick={() => setDockOpen(true)} title="Show the cabling panel">
                  <Icon name="cable" size={16} /> Panel
                </button>
              )}
            </div>
          ) : (
            <div key="layout" className="rk-layout">
              <div className="rk-racks" ref={fitRacks}>
                {showCables && overlay}
                {rackViews}
              </div>

              <aside className="card rk-pal">
                <div className="seg rk-tabs" role="tablist">
                  <button role="tab" aria-pressed={tab === "devices"} aria-selected={tab === "devices"} onClick={() => setTab("devices")}>
                    Your devices
                  </button>
                  <button role="tab" aria-pressed={tab === "hardware"} aria-selected={tab === "hardware"} onClick={() => setTab("hardware")}>
                    Hardware library
                  </button>
                </div>
                {tab === "devices" ? (
                  <DeviceList
                    nodes={nodes.filter((n) => !mounted.has(n.id))}
                    heights={heights}
                    onDrag={(e, n) => {
                      const it = newFromDevice(n);
                      startDrag(e, { what: "new", item: it, offset: it.height - 1 });
                    }}
                    onEnd={endDrag}
                    onMount={(n) => setDraft({ init: newFromDevice(n) })}
                  />
                ) : (
                  <Library
                    onDrag={(e, p) => startDrag(e, { what: "new", item: newFromPreset(p), offset: p.height - 1 })}
                    onEnd={endDrag}
                    onPick={(p) => setDraft({ init: newFromPreset(p) })}
                  />
                )}
                <p className="rk-hint">Drag onto a rack, or click an empty slot. Click anything mounted to change it; click a lit port to open it.</p>
              </aside>
            </div>
          ))
        )}
      </main>

      {rackForm && (
        <RackForm
          rack={rackForm === "new" ? null : rackForm}
          maxUnits={maxUnits}
          onClose={() => setRackForm(null)}
          onSave={async (name, units, width) => {
            await api.addRack(name, units, width);
            setRackForm(null);
            await loadRacks();
            say(`Rack “${name}” created.`);
          }}
          onStore={async (name, units, width) => {
            if (rackForm === "new") return;
            await api.editRack(rackForm.id, name, units, width);
            await loadRacks();
          }}
          onRemove={
            rackForm === "new"
              ? undefined
              : async () => {
                  await api.removeRack(rackForm.id);
                  setRackForm(null);
                  await loadRacks();
                  say("Rack removed. Its devices are back in the list.");
                }
          }
        />
      )}
      {draft && racks && racks.length > 0 && (
        <ItemForm
          draft={draft}
          ctl={draft.id ? itemBmc.get(draft.id) : undefined}
          racks={racks}
          nodes={nodes}
          mounted={mounted}
          heights={heights}
          live={live}
          onClose={() => setDraft(null)}
          onSave={async (it, ctl) => {
            const id = draft.id ? (await api.editItem(draft.id, it), draft.id) : (await api.mount(it)).id;
            const was = draft.id ? itemBmc.get(draft.id) : undefined;
            if (ctl && ctl !== was) await api.setBmc(ctl, it.device_id ? { host_device_id: it.device_id } : { host_item_id: id });
            else if (ctl === "" && was) await api.clearBmc(was);
            setDraft(null);
            await loadRacks();
            void loadNodes();
            say(draft.id ? "Saved." : "Mounted.");
          }}
          onStore={async (it, ctl, was) => {
            if (!draft.id) return;
            await api.editItem(draft.id, it);
            if (ctl && ctl !== was) await api.setBmc(ctl, it.device_id ? { host_device_id: it.device_id } : { host_item_id: draft.id });
            else if (ctl === "" && was) await api.clearBmc(was);
            await loadRacks();
            void loadNodes();
          }}
          onRemove={
            draft.id
              ? async () => {
                  await api.unmount(draft.id!);
                  setDraft(null);
                  await loadRacks();
                  say("Removed from the rack.");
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
    <span className="zoomctl" role="group" aria-label="Zoom">
      <button className="icon-btn ghost" onClick={() => pz.zoomBy(1 / 1.25)} disabled={s <= MIN_ZOOM + 0.001} title="Zoom out (−)" aria-label="Zoom out">
        −
      </button>
      <button className="zoompct" onClick={() => fitView("width")} title="Fit the racks' width">
        {Math.round(s * 100)}%
      </button>
      <button className="icon-btn ghost" onClick={() => pz.zoomBy(1.25)} disabled={s >= MAX_ZOOM - 0.001} title="Zoom in (+)" aria-label="Zoom in">
        +
      </button>
      <button className="ghost small-btn" onClick={() => fitView("all")} title="Show every rack whole (0)">
        Fit
      </button>
    </span>
  );
}

function DeviceList({ nodes, heights, onDrag, onEnd, onMount }: {
  nodes: TopoNode[];
  heights: Map<string, number>;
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
        <input type="search" placeholder="Find a device (name, model, IP)" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Find a device" />
      </div>
      {list.length === 0 ? (
        <p className="muted small">{q ? "No match." : "Every device is in a rack."}</p>
      ) : (
        <ul className="rk-list">
          {list.map((n) => {
            const f = forDevice(n, heights.get(n.id));
            return (
              <li key={n.id} className="rk-dev" draggable onDragStart={(e) => onDrag(e, n)} onDragEnd={onEnd} title="Drag onto a rack">
                <Icon name="grip" size={14} className="grip" />
                <span className={`node-icon node-${n.kind}`}>
                  <KindIcon kind={n.kind} />
                </span>
                <span className="rk-dev-text">
                  <span className="rk-dev-name">
                    <span className={`dot dot-${statusOf(n)}`} />
                    {n.name || n.mgmt_ip || "unnamed"}
                  </span>
                  <span className="rk-dev-sub">{f.preset ? presetById.get(f.preset)!.name : n.model_name || n.model || n.mgmt_ip || kindLabel[n.kind]}</span>
                </span>
                <span className="u">{f.height}U</span>
                <button onClick={() => onMount(n)} aria-label={`Mount ${n.name}`}>
                  Mount
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {!s && hidden > 0 && (
        <label className="small rk-all">
          <input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} /> Also show clients and other devices ({hidden}), e.g. a networked UPS, PDU or iDRAC
        </label>
      )}
    </>
  );
}

function Library({ onDrag, onEnd, onPick }: { onDrag: (e: DragEvent, p: Preset) => void; onEnd: () => void; onPick: (p: Preset) => void }) {
  const [q, setQ] = useState("");
  const [cat, setCat] = useState<Category | "">("");
  const s = q.trim().toLowerCase();
  const list = presets.filter((p) => (!cat || p.category === cat) && (!s || `${p.vendor ?? ""} ${p.name} ${kindNames[p.kind]}`.toLowerCase().includes(s)));
  return (
    <>
      <div className="rk-search">
        <Icon name="search" size={15} />
        <input type="search" placeholder="Search: R740, UPS, patch, KVM…" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Search hardware" />
      </div>
      <div className="chips">
        <button aria-pressed={cat === ""} onClick={() => setCat("")}>
          All
        </button>
        {categories.map((c) => (
          <button key={c.id} aria-pressed={cat === c.id} onClick={() => setCat(cat === c.id ? "" : c.id)}>
            {c.label}
          </button>
        ))}
      </div>
      <ul className="rk-list lib">
        {list.map((p) => (
          <li
            key={p.id}
            className="rk-dev"
            draggable
            onDragStart={(e) => onDrag(e, p)}
            onDragEnd={onEnd}
            onClick={() => onPick(p)}
            onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && onPick(p)}
            tabIndex={0}
            role="button"
            title="Drag onto a rack, or click"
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
                {p.width === 10 ? " · 10″" : p.width === 0 ? " · 10″ or 19″" : ""}
              </span>
            </span>
            <span className="u">{p.height}U</span>
          </li>
        ))}
        {list.length === 0 && <li className="muted small">Nothing matches. Pick “Other device” and type the model.</li>}
      </ul>
    </>
  );
}

function RackView({ r, byId, live, U, W, plugs, locked, pending, onPort, dragging, hover, onEdit, onItem, onFree, onDragStart, onDragEnd, onOver, onLeave, onDrop, mgmtFor }: {
  r: Rack;
  mgmtFor: (it: RackItem, p: Preset, node?: TopoNode) => { kind: string; on: boolean; name?: string };
  byId: Map<string, TopoNode>;
  live: Map<string, Ports>;
  U: number;
  W: number;
  plugs: Map<number, Map<string, string>>;
  locked: boolean; // cabling mode: the hardware stays put, ports take the clicks
  pending: Pending | null;
  onPort: (it: RackItem, key: string, iface?: string) => void;
  dragging: number;
  hover: { position: number; height: number; ok: boolean } | null;
  onEdit: () => void;
  onItem: (it: RackItem) => void;
  onFree: (position: number) => void;
  onDragStart: (e: DragEvent, d: Drag) => void;
  onDragEnd: () => void;
  onOver: (e: DragEvent) => void;
  onLeave: () => void;
  onDrop: (e: DragEvent) => void;
}) {
  const used = r.items.reduce((n, it) => n + it.height, 0);
  const rows = Array.from({ length: r.units }, (_, i) => i); // top row first
  const taken = new Set<number>();
  for (const it of r.items) for (let u = it.position; u < it.position + it.height; u++) taken.add(u);
  const narrow = r.width === 10;
  const bayW = W - RAILS;

  return (
    <section className={`rk ${narrow ? "mini" : ""} ${locked ? "locked" : ""}`} data-rack={r.id} style={{ width: W }} aria-label={`Rack ${r.name}`}>
      <div className="rk-head">
        <h2>{r.name}</h2>
        <span className="muted">
          {narrow ? "10″ · " : ""}
          {r.units}U · {r.units - used} free
        </span>
        <span className="rk-tools">
          <a className="icon-btn ghost" href={href({ page: "showcase", what: `rack:${r.id}` })} title="A picture of this rack to share (Showcase)" aria-label={`Picture of rack ${r.name}`}>
            <Icon name="share" size={16} />
          </a>
          {!locked && (
            <button className="icon-btn ghost" onClick={onEdit} title="Rename, resize or remove this rack" aria-label={`Edit rack ${r.name}`}>
              <Icon name="edit" size={16} />
            </button>
          )}
        </span>
      </div>
      <div className="rk-meter" title={`${used} of ${r.units} U used`}>
        <span style={{ width: `${(used / r.units) * 100}%` }} />
      </div>
      <div className="rk-cab" style={{ ["--u" as string]: `${U}px` }}>
        <div className="rk-body">
          {/* Numbered both ways: from the bottom on the left, from the top on the right. */}
          <div className="rk-nums" aria-hidden="true" title="Counted from the bottom">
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
            {!locked &&
              rows
              .map((i) => r.units - i)
              .filter((u) => !taken.has(u))
              .map((u) => (
                <button key={u} className="rk-free" style={{ bottom: (u - 1) * U }} onClick={() => onFree(u)} aria-label={`Mount something at U${u} of ${r.name}`}>
                  + U{u}
                </button>
              ))}
            {r.items.map((it) => {
              const node = it.device_id ? byId.get(it.device_id) : undefined;
              const st = node ? statusOf(node) : "";
              const p = lookFor(it, node);
              return (
                <div
                  key={it.id}
                  data-item={it.id}
                  role={locked ? undefined : "button"}
                  tabIndex={locked ? undefined : 0}
                  className={`rk-item ${st ? `st-${st}` : ""} ${dragging === it.id ? "dragging" : ""} ${locked ? "locked" : ""}`}
                  style={{ bottom: (it.position - 1) * U + 1, height: it.height * U - 2 }}
                  draggable={!locked}
                  onDragStart={(e) => {
                    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
                    const unit = rect.height / it.height; // U on screen, at any scale
                    const offset = Math.min(it.height - 1, Math.max(0, Math.floor((rect.bottom - e.clientY) / unit)));
                    onDragStart(e, { what: "item", item: it, offset });
                  }}
                  onDragEnd={onDragEnd}
                  onClick={() => !locked && onItem(it)}
                  onKeyDown={(e) => !locked && (e.key === "Enter" || e.key === " ") && e.target === e.currentTarget && (e.preventDefault(), onItem(it))}
                  title={`${it.label || node?.name || it.model || p.name} · ${span(it.position, it.height)}${node ? ` · ${st}` : ""}${locked ? "" : "\nDrag to move, click to edit"}`}
                >
                  <RackFace
                    item={it}
                    preset={p}
                    node={node}
                    live={it.device_id ? live.get(it.device_id) : undefined}
                    narrow={narrow}
                    widthPx={bayW - 2}
                    heightPx={it.height * U - 2}
                    plugs={plugs.get(it.id)}
                    selected={pending?.item === it.id ? pending.key.replace(/^r(\d+)$/, "$1") : undefined}
                    onPort={locked || it.device_id ? (key, iface) => onPort(it, key, iface) : undefined}
                    mgmt={mgmtFor(it, p, node)}
                  />
                </div>
              );
            })}
            {hover && <div className={`rk-slot ${hover.ok ? "drop-ok" : "drop-bad"}`} style={{ bottom: (hover.position - 1) * U, height: hover.height * U }} aria-hidden="true" />}
          </div>
          <div className="rk-nums" aria-hidden="true" title="Counted from the top">
            {rows.map((i) => (
              <span key={i}>{i + 1}</span>
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}

/** A rack's settings. An existing rack saves by itself; a new one is made with Create, and what was typed is kept
 *  as a draft until then (decision 0075). */
function RackForm({ rack, maxUnits, onClose, onSave, onStore, onRemove }: {
  rack: Rack | null;
  maxUnits: number;
  onClose: () => void;
  /** Create the rack (and close). */
  onSave: (name: string, units: number, width: number) => Promise<void>;
  /** Save an existing rack's change, staying open. */
  onStore: (name: string, units: number, width: number) => Promise<void>;
  onRemove?: () => Promise<void>;
}) {
  const [name, setName] = useState(rack?.name ?? "");
  const [width, setWidth] = useState<number>(rack?.width ?? 19);
  const [units, setUnits] = useState(rack?.units ?? 12);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const top = rack ? Math.max(0, ...rack.items.map((it) => it.position + it.height - 1)) : 0;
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
  const valid = name.trim() !== "" && units >= 1 && units <= maxUnits && units >= top;
  const saver = useSavedValue({ name: name.trim(), units, width }, (v) => onStore(v.name, v.units, v.width), {
    delay: 800,
    enabled: !!rack,
    valid: () => valid,
  });
  const draft = useDraft(rack ? null : "rack-new", { name, units, width }, (d) => (setName(d.name), setUnits(d.units), setWidth(d.width)));
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (rack) void saver.flush().then(() => saver.state !== "error" && onClose());
    else void run(async () => (await onSave(name.trim(), units, width), draft.clear()));
  };
  const close = () => {
    if (rack) void saver.flush();
    onClose();
  };
  return (
    <Modal title={rack ? `Edit ${rack.name}` : "New rack"} onClose={close}>
      {draft.restored && <DraftNote onDiscard={() => (draft.clear(), setName(""), setWidth(19), setUnits(12))} />}
      <form onSubmit={submit}>
        <div className="form-grid">
          <label className="wide">
            Name
            <input autoFocus value={name} maxLength={80} placeholder="e.g. Main rack, Closet, Desk mini rack" onChange={(e) => setName(e.target.value)} />
          </label>
          <div className="wide field">
            <span className="field-label">Type</span>
            <span className="choice">
              <button type="button" aria-pressed={width === 19} onClick={() => setWidth(19)}>
                <strong>19″ rack</strong>
                <small>Standard server rack or wall cabinet</small>
              </button>
              <button type="button" aria-pressed={width === 10} onClick={() => (setWidth(10), !rack && units > 16 && setUnits(8))}>
                <strong>10″ mini rack</strong>
                <small>DeskPi RackMate, GeeekPi, Project Mini Rack</small>
              </button>
            </span>
          </div>
          <label className="wide">
            Height in rack units (U)
            <span className="row" style={{ margin: 0 }}>
              <input type="number" className="num" min={Math.max(1, top)} max={maxUnits} value={units || ""} onChange={(e) => setUnits(Math.floor(Number(e.target.value)) || 0)} aria-label="Rack units" />
              <span className="muted small">
                1 to {maxUnits} U{top > 0 ? ` · at least ${top}U, something is mounted at U${top}` : ""}
              </span>
            </span>
            <span className="presets" role="group" aria-label="Common sizes">
              {sizes[width]!
                .filter((p) => p <= maxUnits)
                .map((p) => (
                  <button type="button" key={p} aria-pressed={units === p} onClick={() => setUnits(p)} disabled={p < top}>
                    {p}U
                  </button>
                ))}
            </span>
          </label>
        </div>
        <div className="rack-preview" aria-hidden="true">
          <span className={`mini ${width === 10 ? "ten" : ""}`}>
            {Array.from({ length: Math.min(Math.max(units, 1), maxUnits) }, (_, i) => (
              <i key={i} />
            ))}
          </span>
          <span>
            {units > 0 ? `${units}U` : "—"} · about {((Math.max(units, 0) * 44.45) / 10).toFixed(0)} cm of mounting space
          </span>
        </div>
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
              onClick={() => window.confirm(`Remove ${rack!.name}? ${rack!.items.length ? "Everything in it goes back to the lists." : ""}`) && void run(onRemove)}
            >
              <Icon name="trash" size={15} /> Remove rack
            </button>
          )}
          <span className="spacer" />
          {rack ? (
            <>
              <SaveStatus state={saver.state} error={saver.error} />
              {!valid && <span className="warn-text small">Not saved until it has a name and a height that fits.</span>}
              <button type="submit" className="primary">
                Done
              </button>
            </>
          ) : (
            <>
              <button type="button" onClick={() => (draft.clear(), onClose())} title="Close and forget what was typed">
                Discard
              </button>
              <button type="submit" className="primary" disabled={busy || !valid}>
                {busy ? "Saving…" : "Create rack"}
              </button>
            </>
          )}
        </div>
      </form>
    </Modal>
  );
}

const portLooks = new Set(["switch", "patch", "pdu", "kvm", "pi", "console"]);

/** Hardware in a rack. A mounted item saves by itself (decision 0075); a new one is mounted with Mount. */
function ItemForm({ draft, ctl: ctl0, racks, nodes, mounted, heights, live, onClose, onSave, onStore, onRemove }: {
  ctl?: string; // its management controller now
  draft: Draft;
  racks: Rack[];
  nodes: TopoNode[];
  mounted: Map<string, { rack: Rack; item: RackItem }>;
  heights: Map<string, number>;
  live: Map<string, Ports>;
  onClose: () => void;
  onSave: (it: RackItemInput, ctl: string | undefined) => Promise<void>; // ctl: "" = none, undefined = unchanged
  /** Save a mounted item's change, staying open; `was` is its controller before. */
  onStore: (it: RackItemInput, ctl: string | undefined, was: string | undefined) => Promise<void>;
  onRemove?: () => Promise<void>;
}) {
  const i = draft.init;
  const [rackId, setRackId] = useState(i.rack_id ?? racks[0]!.id);
  const [kind, setKind] = useState<RackItemKind>(i.kind ?? "server");
  const [preset, setPreset] = useState(i.preset ?? "");
  const [deviceId, setDeviceId] = useState(i.device_id ?? "");
  const [label, setLabel] = useState(i.label ?? "");
  const [model, setModel] = useState(i.model ?? "");
  const [ports, setPorts] = useState(i.ports ?? 0);
  const [height, setHeight] = useState(i.height ?? 1);
  const [position, setPosition] = useState(i.position ?? 0);
  const [devQ, setDevQ] = useState("");
  const [ctl, setCtl] = useState(ctl0 ?? "");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  const rack = racks.find((r) => r.id === rackId) ?? racks[0]!;
  const starts = freeStarts(rack, height, draft.id ?? 0);
  const startsKey = starts.join(",");
  // Keep the position valid: prefer the clicked or current slot, else the highest free one.
  useEffect(() => {
    if (starts.includes(position)) return;
    const want = i.position !== undefined ? starts.find((x) => x <= i.position! && x + height - 1 >= i.position!) : undefined;
    setPosition(want ?? starts[0] ?? 0);
  }, [startsKey, height]); // eslint-disable-line react-hooks/exhaustive-deps

  const node = deviceId ? nodes.find((n) => n.id === deviceId) : undefined;
  const p = lookFor({ kind, preset, height }, node);
  const choices = presets.filter((x) => fitsWidth(x, rack.width) || x.id === preset);
  const s = devQ.trim().toLowerCase();
  const linkable = nodes
    .filter((n) => n.id === deviceId || !mounted.has(n.id) || mounted.get(n.id)!.item.id === draft.id)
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
      const f = forDevice(n, heights.get(n.id));
      setKind(f.kind);
      setPreset(f.preset);
      setHeight(f.height);
    }
  };

  const input: RackItemInput = { rack_id: rackId, kind, preset, device_id: deviceId || undefined, label: label.trim(), model: model.trim(), ports, position, height };
  const ctlNow = useRef(ctl0 ?? "");
  const saver = useSavedValue(
    { input, ctl: hasMgmtPort(lookFor({ kind, preset, height }, deviceId ? nodes.find((n) => n.id === deviceId) : undefined).look.t) ? ctl : ctlNow.current },
    async (v) => {
      const was = ctlNow.current;
      await onStore(v.input, v.ctl !== was ? v.ctl : undefined, was || undefined);
      ctlNow.current = v.ctl;
    },
    { delay: 800, enabled: !!draft.id, valid: (v) => !!v.input.position && starts.includes(v.input.position) },
  );
  const close = () => {
    if (draft.id) void saver.flush();
    onClose();
  };
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (draft.id) {
      await saver.flush();
      if (saver.state !== "error") onClose();
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await onSave({ rack_id: rackId, kind, preset, device_id: deviceId || undefined, label: label.trim(), model: model.trim(), ports, position, height }, hasMgmtPort(p.look.t) && ctl !== (ctl0 ?? "") ? ctl : undefined);
    } catch (x) {
      setErr(x instanceof Error ? x.message : String(x));
    } finally {
      setBusy(false);
    }
  };

  const preview: RackItem = { id: draft.id ?? 0, rack_id: rackId, kind, preset, device_id: deviceId || undefined, label, model, ports, position: 1, height };
  const title = draft.id ? `Edit ${label || node?.name || model || p.name}` : node ? `Mount ${node.name}` : "Add hardware";

  return (
    <Modal title={title} onClose={close}>
      <form onSubmit={submit} className="item-form">
        <div className={`item-preview ${rack.width === 10 ? "mini" : ""}`} aria-hidden="true">
          <span className="rk-item" style={{ height: Math.min(height, 6) * 30 - 2, width: rack.width === 10 ? 250 : 500 }}>
            <RackFace
              item={preview}
              preset={p}
              node={node}
              live={deviceId ? live.get(deviceId) : undefined}
              narrow={rack.width === 10}
              widthPx={rack.width === 10 ? 250 : 500}
              heightPx={Math.min(height, 6) * 30 - 2}
            />
          </span>
        </div>
        <div className="form-grid">
          <label className="wide">
            Looks like
            <select value={preset} onChange={(e) => pickPreset(e.target.value)} autoFocus={!draft.id}>
              <option value="">{!preset && p.match && node ? `Automatic: ${p.vendor ? `${p.vendor} ` : ""}${p.name}` : `Default ${kindNames[kind].toLowerCase()} look`}</option>
              {categories.map((c) => {
                const xs = choices.filter((x) => x.category === c.id);
                return xs.length ? (
                  <optgroup key={c.id} label={c.label}>
                    {xs.map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.vendor ? `${x.vendor} ${x.name}` : x.name} · {x.height}U
                      </option>
                    ))}
                  </optgroup>
                ) : null;
              })}
            </select>
          </label>
          <label>
            <span>
              Name <span className="muted">(optional)</span>
            </span>
            <input value={label} maxLength={80} placeholder={node?.name || "e.g. pve-02, Patch A"} onChange={(e) => setLabel(e.target.value)} />
          </label>
          <label>
            <span>
              Model <span className="muted">(optional)</span>
            </span>
            <input value={model} maxLength={120} placeholder={p.vendor ? `${p.vendor} ${p.name}` : "e.g. Dell PowerEdge R740"} onChange={(e) => setModel(e.target.value)} />
          </label>
          <label>
            Type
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
              {p.look.t === "pdu" ? "Outlets" : p.look.t === "pi" ? "Boards" : "Ports"}
              <span className="row" style={{ margin: 0 }}>
                <input
                  type="number"
                  className="num"
                  min={0}
                  max={96}
                  value={ports || p.ports || ""}
                  placeholder="auto"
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
              Linked device <span className="muted">(optional: live status{p.look.t === "switch" || p.look.t === "server" ? " and ports" : ""})</span>
            </span>
            <span className="row" style={{ margin: 0 }}>
              <input type="search" placeholder="Filter by name, model or IP" value={devQ} onChange={(e) => setDevQ(e.target.value)} aria-label="Filter devices" style={{ flex: "1 1 150px" }} />
              <select value={deviceId} onChange={(e) => pickDevice(e.target.value)} style={{ flex: "2 1 220px", minWidth: 0 }} aria-label="Linked device">
                <option value="">Not linked (offline or not on the network)</option>
                {linkable.map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.name || "unnamed"} · {kindLabel[n.kind] ?? n.kind}
                    {n.mgmt_ip ? ` · ${n.mgmt_ip}` : ""}
                    {n.vendor ? ` · ${n.vendor}` : ""}
                  </option>
                ))}
              </select>
            </span>
            {node && (
              <span className="muted small">
                <span className={`dot dot-${statusOf(node)}`} /> {statusOf(node)} · <a href={href({ page: "device", id: node.id })}>open device page</a>
              </span>
            )}
          </div>
          {hasMgmtPort(p.look.t) && (
            <MgmtField
              kind={bmcKind(p.vendor, model, preset, node?.vendor)}
              value={ctl}
              onChange={setCtl}
              host={{ id: deviceId || undefined, vendor: node?.vendor || p.vendor, model: model || p.name, preset }}
              nodes={nodes.filter((n) => n.id !== deviceId && (!n.bmc_of || n.id === ctl0) && !mounted.has(n.id))}
            />
          )}
          <label>
            Rack
            <select value={rackId} onChange={(e) => setRackId(Number(e.target.value))}>
              {racks.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name} ({r.width === 10 ? "10″, " : ""}
                  {r.units}U)
                </option>
              ))}
            </select>
          </label>
          <label>
            Height (U)
            <input type="number" className="num" min={1} max={rack.units} value={height} onChange={(e) => setHeight(Math.max(1, Math.floor(Number(e.target.value)) || 1))} />
          </label>
          <label className="wide">
            Position
            <select value={position} onChange={(e) => setPosition(Number(e.target.value))} disabled={starts.length === 0}>
              {starts.length === 0 && <option value={0}>No {height}U space free in this rack</option>}
              {starts.map((x) => (
                <option key={x} value={x}>
                  {span(x, height)}
                  {draft.id && x === i.position && rackId === i.rack_id && height === i.height ? " (where it is now)" : ""}
                </option>
              ))}
            </select>
          </label>
        </div>
        {p.width === 10 && rack.width === 19 && <p className="muted small">This is made for 10″ racks; it's drawn full width here.</p>}
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <div className="form-actions">
          {onRemove && (
            <button type="button" className="danger" disabled={busy} onClick={() => void onRemove()}>
              <Icon name="trash" size={15} /> Remove from rack
            </button>
          )}
          <span className="spacer" />
          {draft.id ? (
            <>
              <SaveStatus state={saver.state} error={saver.error} />
              <button type="submit" className="primary">
                Done
              </button>
            </>
          ) : (
            <>
              <button type="button" onClick={onClose}>
                Cancel
              </button>
              <button type="submit" className="primary" disabled={busy || starts.length === 0 || !position}>
                {busy ? "Saving…" : "Mount"}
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
        {name} <span className="muted">(management port: which device on the network it is)</span>
      </span>
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">Not set</option>
        {choices.some((c) => c.suggested) && <optgroup label="Likely">{choices.filter((c) => c.suggested).map((c) => opt(c.n))}</optgroup>}
        <optgroup label="Other devices">{choices.filter((c) => !c.suggested).map((c) => opt(c.n))}</optgroup>
      </select>
      <span className="muted small">Cables to it are drawn into this server's {name} port, even while the server itself is off.</span>
    </label>
  );
}
