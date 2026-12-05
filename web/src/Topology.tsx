import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Background,
  Controls,
  MiniMap,
  Panel,
  ReactFlow,
  SelectionMode,
  useNodesState,
  useStoreApi,
  ViewportPortal,
  type NodeChange,
  type NodeTypes,
  type EdgeTypes,
  type ReactFlowInstance,
  type OnNodeDrag,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";

import { api, HttpError, type EventDTO, type Point, type Topology as Topo } from "./api";
import { cardDetails, detailsHeight, type CardDetails } from "./cardDetails";
import { compactKinds, DeviceNodeView, KindIcon, kindLabel, statusOf, type DeviceNode } from "./DeviceNodeView";
import { speedBands, UNKNOWN_SPEED } from "./cables";
import { LinkEdgeView, MgmtEdgeView, WifiEdgeView } from "./LinkEdgeView";
import { buildEdges, midText, wifiEdges, type MapEdge } from "./edges";
import { routeCables } from "./cableRoutes";
import { controllerKind } from "./bmc";
import { DEFAULT_GRID, GAP_MAX, gridPositions, NODE_H, NODE_W, placeNew, placeOnAir, treeLayout, type Grid } from "./layout";
import { GRID, snap, type Box, type Guide } from "./snap";
import { SidePanel } from "./SidePanel";
import { CableForm, DeviceForm, SuggestionsCard } from "./ManualTools";
import { useStream } from "./useStream";
import { timeAgo } from "./time";
import { Icon } from "./Icons";
import { PortMapMenu } from "./PortMapExport";
import { PageBar } from "./Shell";
import { StartPageButton } from "./StartPageButton";
import { href } from "./route";
import { HANDHELD, PHONE, TOUCH, matches, useMedia } from "./usePhone";

const nodeTypes: NodeTypes = { device: DeviceNodeView };
const edgeTypes: EdgeTypes = { link: LinkEdgeView, mgmt: MgmtEdgeView, wifi: WifiEdgeView };

/** What the layout puts near each other: cabled devices, and a Wi-Fi device and its access point. */
const joins = (t: Topo) => [...t.links, ...t.wireless.map((w) => ({ a: { device_id: w.ap_id }, b: { device_id: w.device_id } }))];

/** Positions for the devices shown for their Wi-Fi alone, around their access
 * points. `at` and `extra` say where every other device is and how much taller
 * its card is; pinned are the Wi-Fi ones that were dragged. */
function onAirPositions(t: Topo, at: (id: string) => Point | undefined, extra: (id: string) => number, pinned: Map<string, Point>): Map<string, Point> {
  const ap = new Map(t.wireless.map((w) => [w.device_id, w.ap_id]));
  const air = t.nodes.filter((n) => n.wifi_only).map((n) => ({ id: n.id, ap: ap.get(n.id) ?? "", name: n.name }));
  if (air.length === 0) return new Map();
  // The usual card sizes, not the measured ones: those aren't known on the first draw.
  const boxes = new Map(
    t.nodes.filter((n) => !n.wifi_only).map((n) => [n.id, { ...(at(n.id) ?? { x: 0, y: 0 }), w: NODE_W, h: NODE_H + extra(n.id) }]),
  );
  return placeOnAir(air, boxes, pinned);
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

/** Room around the fitted map; on a phone, clear of the search box above it and the buttons below. */
function fitOptions(duration: number) {
  return matches(HANDHELD)
    ? { padding: { top: "112px", bottom: "84px", left: "10px", right: "10px" } as const, duration }
    : { padding: { top: "190px", bottom: "90px", left: "48px", right: "48px" } as const, duration };
}

/** The whole map is too small to read on a phone: open close up on the device
 * with the most cables instead. The fit button still shows everything. */
const PHONE_ZOOM = 0.6;
function openView(inst: ReactFlowInstance<DeviceNode, MapEdge>, links: ReturnType<typeof joins>) {
  void inst.fitView(fitOptions(0)).then(() => {
    if (!matches(HANDHELD) || inst.getZoom() >= PHONE_ZOOM) return;
    const cables = new Map<string, number>();
    for (const l of links) for (const id of [l.a.device_id, l.b.device_id]) cables.set(id, (cables.get(id) ?? 0) + 1);
    const hub = [...cables].sort((a, b) => b[1] - a[1]).map(([id]) => inst.getNode(id)).find(Boolean);
    if (!hub) return;
    const w = hub.measured?.width ?? 220;
    const h = hub.measured?.height ?? 80;
    void inst.setCenter(hub.position.x + w / 2, hub.position.y + h / 2, { zoom: PHONE_ZOOM });
  });
}

/** What the cards list under their summaries; null if it can't be read just
 * now (the map still draws). */
async function readDetails(t: Topo): Promise<Map<string, CardDetails> | null> {
  try {
    const [devices, services, health] = await Promise.all([api.deviceList(), api.services("24h"), api.health()]);
    return cardDetails(t.nodes, devices, services.services, health.items);
  } catch {
    return null;
  }
}

function round(p: Point): Point {
  return { x: Math.round(p.x), y: Math.round(p.y) };
}

export function Topology({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [topo, setTopo] = useState<Topo | null>(null);
  const [nodes, setNodes, onNodesChange] = useNodesState<DeviceNode>([]);
  const [selected, setSelected] = useState<string | null>(null);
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
  const [details, setDetails] = useState<Map<string, CardDetails>>(new Map());
  const detailsRef = useRef(details);
  const showDetailsRef = useRef(showDetails);
  showDetailsRef.current = showDetails;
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
  const [adding, setAdding] = useState<"" | "device" | "cable">("");
  const phone = useMedia(PHONE);
  const handheld = useMedia(HANDHELD);
  const touch = useMedia(TOUCH);
  // With a finger, a swipe that starts on a device would drag it and save that,
  // so devices stay put until "Move devices" is switched on.
  const [moving, setMoving] = useState(false);
  // Select mode (the Select button): a click picks or drops a device, a drag on the empty map draws a box
  // (a finger still pans), and Line up appears. Shift-drag and Ctrl-click work without it.
  const [picking, setPicking] = useState(false);
  const pickingRef = useRef(false);
  pickingRef.current = picking;
  const flowStore = useStoreApi();
  // How picked devices are set out (rows or columns, how many, the gaps), and, once Line up has been
  // pressed, where they stood before: changing the settings then sets them out again from there, live.
  const [grid, setGrid] = useState<Grid>(savedGrid);
  const [lined, setLined] = useState<{ ids: string[]; from: Map<string, Point> } | null>(null);
  const saveTimer = useRef(0);
  // Saves in flight or about to start: a refresh of the map waits for them, or it would put the old places back for a moment.
  const writes = useRef(0);
  const loadAgain = useRef(0);
  const loadRef = useRef<(() => Promise<void>) | null>(null);
  // The Line up settings take room: open on a screen with plenty, folded away on a phone until asked for.
  const [arrangeOpen, setArrangeOpen] = useState(() => !window.matchMedia(PHONE).matches);
  // In Select mode a click on a device adds it to the picked ones (or drops it), as Ctrl-click does: React Flow is told so
  // just for that click. Grabbing a device that isn't picked starts a new pick of that one, and moves only it.
  const clickAdds = (e: React.MouseEvent) => {
    if (!picking || !(e.target instanceof Element) || !e.target.closest(".react-flow__node")) return;
    flowStore.setState({ multiSelectionActive: true });
    window.setTimeout(() => flowStore.setState({ multiSelectionActive: false }), 0);
  };
  // The cable whose card shows: the one under the pointer, else the one last
  // clicked or tapped (a phone has no pointer to rest on it).
  const [hovered, setHovered] = useState<string | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
  const pointed = hovered ?? picked;
  const [guides, setGuides] = useState<{ lines: Guide[]; px: number }>({ lines: [], px: 1 });
  // Set while a device is being dragged: where each one was snapped to.
  const drag = useRef<Map<string, Point> | null>(null);
  // While dragging in Select mode: each Wi-Fi device's place relative to its access point, so that it
  // goes where the access point goes.
  const follow = useRef<Map<string, { ap: string; dx: number; dy: number }>>(new Map());
  const [, tick] = useState(0);
  const rf = useRef<ReactFlowInstance<DeviceNode, MapEdge> | null>(null);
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

  // A Wi-Fi device that is saved is pinned: its access point is saved with it, so that when it joins
  // another one the pin is dropped and it's placed under the new one (see load).
  const savePositions = useCallback(
    (ps: Map<string, Point>): Promise<void> => {
      if (ps.size === 0) return Promise.resolve();
      const t = topoRef.current;
      const ap = new Map(t?.wireless.map((w) => [w.device_id, w.ap_id]));
      const wifi = new Set(t?.nodes.filter((n) => n.wifi_only).map((n) => n.id));
      return api
        .saveLayout([...ps].map(([device_id, p]) => ({ device_id, ...round(p), ...(wifi.has(device_id) && ap.has(device_id) ? { anchor: ap.get(device_id) } : {}) })))
        .then(() => undefined)
        .catch(handleAuthError);
    },
    [handleAuthError],
  );

  // Fetch the map and merge it into React Flow state. Saved positions win;
  // nodes without one are placed automatically and the placement is saved,
  // so the layout never jumps on refresh.
  const load = useCallback(async () => {
    if (drag.current || writes.current > 0) {
      window.clearTimeout(loadAgain.current);
      loadAgain.current = window.setTimeout(() => void loadRef.current?.(), 400);
      return;
    }
    let t: Topo;
    try {
      t = await api.topology(showWiFiRef.current);
    } catch (e) {
      handleAuthError(e);
      return;
    }
    setError("");
    const read = await readDetails(t);
    if (read) {
      detailsRef.current = read;
      setDetails(read);
    }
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
    topoRef.current = t;
    setTopo(t);
    setVersion((v) => v + 1);
    const cur = new Map(nodesRef.current.map((n) => [n.id, n]));
    const extra = (id: string) => (showDetailsRef.current ? detailsHeight(detailsRef.current.get(id)) : 0);
    // Devices shown for their Wi-Fi alone are arranged apart: they take no
    // room in the layout and their places aren't saved.
    const base = t.nodes.filter((n) => !n.wifi_only);
    const placed = new Map<string, Point>();
    for (const n of base) {
      const p = n.position ?? cur.get(n.id)?.position;
      if (p) placed.set(n.id, p);
    }
    const here = new Set(base.map((n) => n.id));
    const fresh = placeNew(base, joins(t).filter((j) => here.has(j.a.device_id) && here.has(j.b.device_id)), placed, extra);
    savePositions(fresh);
    // A pinned Wi-Fi device whose access point has changed since it was put there is let go: it is
    // placed under the new one. One pinned before the access point was recorded is recorded now.
    const apOf = new Map(t.wireless.map((w) => [w.device_id, w.ap_id]));
    const pinned = t.nodes.filter((n) => n.wifi_only && n.position && apOf.has(n.id));
    const let_go = new Set(pinned.filter((n) => n.anchor && n.anchor !== apOf.get(n.id)).map((n) => n.id));
    if (let_go.size > 0) void api.saveLayout([], [...let_go]).catch(handleAuthError);
    savePositions(new Map(pinned.filter((n) => !n.anchor).map((n) => [n.id, n.position!])));
    const dragged = new Map(t.nodes.filter((n) => n.wifi_only && n.position && !let_go.has(n.id)).map((n) => [n.id, n.position!]));
    const air = onAirPositions(t, (id) => placed.get(id) ?? fresh.get(id), extra, dragged);
    setNodes(
      t.nodes.map((d) => ({
        id: d.id,
        type: "device" as const,
        // One that was dragged stays where it was put.
        position: (d.wifi_only ? ((let_go.has(d.id) ? undefined : d.position) ?? air.get(d.id)) : (placed.get(d.id) ?? fresh.get(d.id))) ?? { x: 0, y: 0 },
        measured: cur.get(d.id)?.measured,
        data: { device: d, flash: false },
      })),
    );
    if (refit.current) {
      refit.current = false;
      setTimeout(() => void rf.current?.fitView(fitOptions(300)), 80);
    }
    if (!fitted.current) {
      fitted.current = true;
      setTimeout(() => rf.current && openView(rf.current, joins(t)), 60);
    }
  }, [handleAuthError, savePositions, setNodes]);

  loadRef.current = load;

  // Coalesce bursts (events + cycle arrive together) into one refetch.
  const pending = useRef<number | undefined>(undefined);
  const reload = useCallback(() => {
    window.clearTimeout(pending.current);
    pending.current = window.setTimeout(() => void load(), 250);
  }, [load]);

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
      for (const id of [l.a.device_id, l.b.device_id]) {
        const x = m.get(id) ?? { cables: 0, top: 0 };
        x.cables++;
        if (l.status === "up") x.top = Math.max(x.top, l.speed_mbps ?? 0);
        m.set(id, x);
      }
    return m;
  }, [topo]);
  const q = query.trim().toLowerCase();
  // What runs on a device that the search matches ("plex" finds its NAS).
  const runs = useCallback(
    (id: string) => {
      const d = details.get(id);
      return d && [...d.services.map((s) => s.name), ...d.stopped].find((x) => x.toLowerCase().includes(q));
    },
    [details, q],
  );
  const matches = useMemo(
    () =>
      q
        ? (topo?.nodes ?? [])
            .filter((n) => [n.name, n.mgmt_ip, n.model_name, n.model, n.vendor, runs(n.id)].some((x) => x?.toLowerCase().includes(q)))
            .sort((a, b) => Number(compactKinds.has(a.kind)) - Number(compactKinds.has(b.kind)) || a.name.localeCompare(b.name))
        : [],
    [q, topo, runs],
  );
  const matchIds = useMemo(() => new Set(matches.map((n) => n.id)), [matches]);
  const onWiFi = useMemo(() => new Map((topo?.wireless ?? []).map((w) => [w.device_id, w])), [topo]);

  const shownNodes = useMemo(
    () =>
      nodes.map((n) => {
        const f = flash.has(n.id);
        const sel = n.id === selected || group.has(n.id);
        const ls = linkStats.get(n.id);
        const dim = q !== "" && !matchIds.has(n.id);
        // "Show clients" is about the cabled ones; the Wi-Fi button has its own.
        const hidden = !sel && (n.data.device.wifi_only ? !showWiFi : !showClients && compactKinds.has(n.data.device.kind) && !n.data.device.bmc_of);
        const more = showDetails ? details.get(n.id) : undefined;
        const wifi = onWiFi.get(n.id);
        if (more === n.data.details && wifi === n.data.wifi && f === n.data.flash && sel === !!n.selected && dim === !!n.data.dim && hidden === !!n.hidden && ls?.cables === n.data.cables && ls?.top === n.data.topSpeed) return n;
        return { ...n, selected: sel, hidden, data: { ...n.data, flash: f, dim, cables: ls?.cables ?? 0, topSpeed: ls?.top ?? 0, details: more, wifi } };
      }),
    [nodes, flash, selected, group, linkStats, q, matchIds, showClients, showWiFi, showDetails, details, onWiFi],
  );
  const flyTo = (id: string) => {
    const n = rf.current?.getNode(id);
    setSelected(id);
    setQuery("");
    setQOpen(false);
    if (!n) return;
    const w = n.measured?.width ?? 220;
    const h = n.measured?.height ?? 80;
    rf.current?.setCenter(n.position.x + w / 2, n.position.y + h / 2, { zoom: Math.max(rf.current.getZoom(), 1.1), duration: 450 });
  };
  const clientCount = topo?.nodes.filter((n) => compactKinds.has(n.kind) && !n.wifi_only).length ?? 0;

  const edges = useMemo(() => {
    const es: MapEdge[] = buildEdges(topo?.links ?? []);
    es.push(...wifiEdges(topo?.wireless ?? [], new Set(topo?.nodes.filter((n) => n.wifi_only).map((n) => n.id))));
    // Each management controller tied to its server, when both are on the map.
    const onMap = new Set(topo?.nodes.map((n) => n.id));
    for (const n of topo?.nodes ?? []) {
      const h = n.bmc_of?.device_id;
      if (!h || !onMap.has(h)) continue;
      es.push({
        id: `m:${n.id}`,
        type: "mgmt",
        source: n.id,
        target: h,
        selectable: false,
        data: { kind: controllerKind(n.bmc_of, n), down: !n.present || n.status === "down" },
      });
    }
    if (selected) {
      for (const e of es) if (e.source === selected || e.target === selected) e.data!.highlight = true;
    }
    for (const e of es) if (e.type !== "mgmt" && e.id === pointed) e.data!.pointed = true;
    return es;
  }, [topo, selected, pointed]);
  // Where each cable is drawn depends on its neighbours, so route them together.
  const routed = useMemo(() => {
    const boxes = new Map(
      shownNodes.filter((n) => !n.hidden).map((n) => [n.id, { ...n.position, w: n.measured?.width ?? NODE_W, h: n.measured?.height ?? NODE_H }]),
    );
    const routes = routeCables(
      boxes,
      edges.flatMap((e) => {
        if (e.type !== "link") return [];
        const { offset, aLabel, bLabel } = e.data!;
        return [{ id: e.id, source: e.source, target: e.target, offset, aLabel, bLabel, midLabel: midText(e.data!, false) }];
      }),
    );
    return edges.map((e) => (e.type === "link" ? { ...e, data: { ...e.data!, route: routes.get(e.id) } } : e));
  }, [edges, shownNodes]);
  // A controller just given a host on the map: put it under the host and save that.
  const placeNear = useCallback(
    (set: { ctl: string; host?: string }) => {
      if (!set.host) return;
      const host = rf.current?.getNode(set.host);
      if (!host) return;
      const p = { x: host.position.x + 20, y: host.position.y + (host.measured?.height ?? 90) + 46 };
      setNodes((ns) => ns.map((n) => (n.id === set.ctl ? { ...n, position: p } : n)));
      savePositions(new Map([[set.ctl, p]]));
    },
    [setNodes, savePositions],
  );

  // While dragging, move devices to the snapped spot instead of exactly under
  // the pointer (see snap.ts). Keyboard moves are left alone.
  const onChanges = useCallback(
    (all: NodeChange<DeviceNode>[]) => {
      // Who is picked is kept here, and the nodes follow it (shownNodes): React Flow's own
      // select changes are read and not passed on, or the nodes would fight over it.
      const picks = all.filter((c) => c.type === "select");
      if (picks.length > 0) {
        setGroup((g) => {
          const next = new Set(g);
          for (const c of picks) if (c.type === "select") c.selected ? next.add(c.id) : next.delete(c.id);
          return sameSet(g, next) ? g : next;
        });
      }
      const changes = picks.length > 0 ? all.filter((c) => c.type !== "select") : all;
      if (changes.length === 0) return;
      const inst = rf.current;
      const lead = changes.find((c) => c.type === "position" && c.position);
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
    [onNodesChange],
  );

  const onDragStart = useCallback(() => {
    drag.current = new Map();
    follow.current = new Map();
    const t = topoRef.current;
    if (pickingRef.current && t) {
      const at = new Map(nodesRef.current.map((n) => [n.id, n.position]));
      const wifi = new Set(t.nodes.filter((n) => n.wifi_only).map((n) => n.id));
      for (const w of t.wireless) {
        const ap = at.get(w.ap_id);
        const me = at.get(w.device_id);
        if (ap && me && wifi.has(w.device_id)) follow.current.set(w.device_id, { ap: w.ap_id, dx: me.x - ap.x, dy: me.y - ap.y });
      }
    }
    setHovered(null);
    setPicked(null);
  }, []);
  const onDragStop: OnNodeDrag<DeviceNode> = useCallback(
    (_e, _node, dragged) => {
      // React Flow reports where the pointer is; save where the device landed.
      const landed = drag.current;
      const carried = follow.current;
      drag.current = null;
      follow.current = new Map();
      setLined(null);
      setGuides({ lines: [], px: 1 });
      const t = topoRef.current;
      const saves = new Map(dragged.map((n) => [n.id, landed?.get(n.id) ?? n.position]));
      // A Wi-Fi device that went along with its access point is saved only if it was pinned: the others
      // are placed under the access point again, which is what lets them follow it when they roam.
      const pins = new Set(t?.nodes.filter((n) => n.wifi_only && n.position).map((n) => n.id));
      for (const [id, f] of carried) if (landed?.has(id) && landed.has(f.ap) && pins.has(id)) saves.set(id, landed.get(id)!);
      // An access point that moved: settle its unpinned Wi-Fi devices under it once its place is saved.
      const settle = (t?.wireless ?? []).some((w) => saves.has(w.ap_id) && !saves.has(w.device_id));
      writes.current++;
      void savePositions(saves)
        .finally(() => void (writes.current--))
        .then(() => settle && void load());
    },
    [savePositions, load],
  );

  const relayout = () => {
    if (!topo || !window.confirm("Re-arrange every device automatically? Your manual placement will be replaced.")) return;
    const extra = (id: string) => (showDetails ? detailsHeight(details.get(id)) : 0);
    const base = topo.nodes.filter((n) => !n.wifi_only);
    const here = new Set(base.map((n) => n.id));
    const ps = treeLayout(base, joins(topo).filter((j) => here.has(j.a.device_id) && here.has(j.b.device_id)), extra);
    const air = onAirPositions(topo, (id) => ps.get(id), extra, new Map());
    setNodes((ns) => ns.map((n) => ({ ...n, position: ps.get(n.id) ?? air.get(n.id) ?? n.position })));
    // A Wi-Fi device that had been dragged is saved at its new place too, or it would jump back.
    for (const n of topo.nodes) {
      const p = air.get(n.id);
      if (n.position && p) ps.set(n.id, p);
    }
    savePositions(ps);
    setTimeout(() => rf.current?.fitView(fitOptions(300)), 60);
  };

  // The picked devices that are on the map now.
  const chosen = useMemo(() => shownNodes.filter((n) => group.has(n.id) && !n.hidden).map((n) => n.id), [shownNodes, group]);
  const clearGroup = () => setGroup(NONE);
  // One device picked is the one whose panel is open: closing the panel, or opening another, drops it.
  useEffect(() => {
    setGroup((g) => {
      if (g.size === 0) return g;
      if (selected && !(g.size === 1 && g.has(selected))) return NONE;
      if (!selected && g.size === 1 && !picking) return NONE;
      return g;
    });
  }, [selected, picking, group]);

  // Escape: drop the picked devices; again, leave Select mode.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      const el = e.target instanceof HTMLElement ? e.target : null;
      if (el && (el.isContentEditable || (el.tagName === "INPUT" && (el as HTMLInputElement).type !== "range") || el.tagName === "TEXTAREA" || el.tagName === "SELECT")) return;
      if (group.size > 0) setGroup(NONE);
      else if (picking) setPicking(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [group, picking]);

  // Set the picked devices out in a grid. `from` is where they stood before Line up, so the settings can be
  // changed over and over without the devices drifting; the new places are kept a moment after the last change.
  const setOut = (g: Grid, ids: string[], from: Map<string, Point>) => {
    const inst = rf.current;
    if (!inst) return;
    const items = ids.map((id) => {
      const m = inst.getInternalNode(id)?.measured;
      return { id, ...(from.get(id) ?? { x: 0, y: 0 }), w: m?.width ?? NODE_W, h: m?.height ?? NODE_H };
    });
    const to = gridPositions(items, g);
    setNodes((ns) => ns.map((n) => ({ ...n, position: to.get(n.id) ?? n.position })));
    if (!saveTimer.current) writes.current++;
    window.clearTimeout(saveTimer.current);
    saveTimer.current = window.setTimeout(() => {
      saveTimer.current = 0;
      void savePositions(to).finally(() => void (writes.current--));
    }, 300);
  };
  const lineUp = () => {
    if (chosen.length < 2) return;
    const from = lined && lined.ids.length === chosen.length && chosen.every((id) => lined.ids.includes(id)) ? lined.from : new Map(nodesRef.current.filter((n) => chosen.includes(n.id)).map((n) => [n.id, n.position]));
    setLined({ ids: chosen, from });
    setOut(grid, chosen, from);
  };
  const changeGrid = (patch: Partial<Grid>) => {
    const next = { ...grid, ...patch };
    setGrid(next);
    setPref("rackward.grid", JSON.stringify(next));
    if (lined) setOut(next, lined.ids, lined.from);
  };
  const undoLineUp = () => {
    if (!lined) return;
    if (saveTimer.current) {
      window.clearTimeout(saveTimer.current);
      saveTimer.current = 0;
      writes.current--;
    }
    setNodes((ns) => ns.map((n) => ({ ...n, position: lined.from.get(n.id) ?? n.position })));
    writes.current++;
    void savePositions(lined.from).finally(() => void (writes.current--));
    setLined(null);
  };
  // A different set of devices, or a drag, ends the live adjusting.
  useEffect(() => {
    if (lined && (chosen.length !== lined.ids.length || chosen.some((id) => !lined.ids.includes(id)))) setLined(null);
  }, [chosen, lined]);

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
    refit.current = !handheld; // a phone stays where the reader is
    reload();
  };
  const toggleClients = () => {
    const v = !showClients;
    setShowClients(v);
    setPref("rackward.clients", v ? "on" : "off");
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
    const c = { up: 0, down: 0, gone: 0 };
    // The lab's devices: phones shown for their Wi-Fi don't change the tally.
    for (const n of (topo?.nodes ?? []).filter((n) => !n.wifi_only)) {
      const s = statusOf(n);
      if (s === "down") c.down++;
      else if (s === "gone") c.gone++;
      else c.up++;
    }
    return c;
  }, [topo]);
  const linksDown = topo?.links.filter((l) => l.status === "down").length ?? 0;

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

  return (
    <div className={`app ${showPorts ? "" : "hide-ports"}`}>
      <PageBar stream={stream} />
      {error && <div className="banner">{error}</div>}

      <main className="main">
        <div className={picking && !touch ? "map selecting" : "map"} onClickCapture={clickAdds}>
          <div className="map-top">
          <div className="map-toolbar">
            <div className="map-title floating">
              <div className="mt-row">
                <h1>Network map</h1>
                <span className="muted small" title={topo?.last_cycle ? new Date(topo.last_cycle).toLocaleString() : ""}>
                  {topo?.last_cycle ? `scanned ${timeAgo(topo.last_cycle)}` : "no scan yet"}
                </span>
              </div>
              <div className="stats">
                <span className="stat">
                  <span className="dot dot-up" /> <strong>{counts.up}</strong> up
                </span>
                <span className={`stat ${counts.down ? "stat-bad" : "muted"}`}>
                  <span className="dot dot-down" /> <strong>{counts.down}</strong> down
                </span>
                {counts.gone > 0 && (
                  <span className="stat muted">
                    <span className="dot dot-gone" /> <strong>{counts.gone}</strong> gone
                  </span>
                )}
                <span className="stat-sep" />
                <span className="stat">
                  <strong>{topo?.links.length ?? 0}</strong> links
                </span>
                {linksDown > 0 && (
                  <span className="stat stat-bad">
                    <strong>{linksDown}</strong> down
                  </span>
                )}
                {!!topo?.wireless.length && (
                  <span className="stat" title="Devices on the map that are on Wi-Fi">
                    <strong>{topo.wireless.length}</strong> Wi-Fi
                  </span>
                )}
              </div>
              <StartPageButton page="map" className="map-start" />
            </div>
            <div className="map-search floating" onClick={(e) => e.stopPropagation()}>
              <Icon name="search" size={16} />
              <input
                type="search"
                placeholder="Find a device…"
                value={query}
                aria-label="Find a device on the map"
                onChange={(e) => (setQuery(e.target.value), setQOpen(true))}
                onFocus={() => setQOpen(true)}
                onBlur={() => window.setTimeout(() => setQOpen(false), 150)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && matches[0]) flyTo(matches[0].id);
                  if (e.key === "Escape") (setQuery(""), setQOpen(false));
                }}
              />
              {qOpen && q && (
                <ul className="map-results" role="listbox">
                  {matches.length === 0 && <li className="muted">No device matches “{query}”.</li>}
                  {matches.slice(0, 8).map((n) => (
                    <li key={n.id} role="option" aria-selected={false}>
                      <button onMouseDown={(e) => e.preventDefault()} onClick={() => flyTo(n.id)}>
                        <span className={`mr-icon node-${n.kind}`}>
                          <KindIcon kind={n.kind} />
                        </span>
                        <span className="mr-text">
                          <strong>{n.name || n.mgmt_ip}</strong>
                          <small>{[kindLabel[n.kind] ?? n.kind, n.mgmt_ip, runs(n.id) && `runs ${runs(n.id)}`].filter(Boolean).join(" · ")}</small>
                        </span>
                        <span className={`dot dot-${statusOf(n)}`} />
                      </button>
                    </li>
                  ))}
                  {matches.length > 8 && <li className="muted small">… and {matches.length - 8} more</li>}
                </ul>
              )}
            </div>
            <div className="map-actions floating">
              <button className="icon-btn ghost" onClick={toggleClients} aria-pressed={showClients} title={showClients ? `Hide clients (${clientCount})` : `Show clients (${clientCount})`}>
                <Icon name="client" />
              </button>
              {(showWiFi || !!topo?.wifi_more) && (
                <button
                  className="icon-btn ghost"
                  onClick={toggleWiFi}
                  aria-pressed={showWiFi}
                  aria-label="Show all Wi-Fi devices"
                  title={showWiFi ? `Hide Wi-Fi devices (${topo?.wifi_more ?? 0})` : `Show all Wi-Fi devices (${topo?.wifi_more ?? 0} more)`}
                >
                  <Icon name="wifi" />
                </button>
              )}
              <button
                className="icon-btn ghost"
                onClick={toggleDetails}
                aria-pressed={showDetails}
                aria-label="Details on cards"
                title="What's running, pools and drives on the cards"
              >
                <Icon name="list" />
              </button>
              <button className="icon-btn ghost" onClick={togglePorts} aria-pressed={showPorts} title="Port names on cables">
                <Icon name="tag" />
              </button>
              <button className="icon-btn ghost" onClick={toggleLegend} aria-pressed={legendOpen} title="Legend">
                <Icon name="legend" />
              </button>
              {touch && (
                <button className="icon-btn ghost" onClick={() => setMoving(!moving)} aria-pressed={moving} aria-label="Move devices" title="Move devices (off: a swipe only pans)">
                  <Icon name="move" />
                </button>
              )}
              <button
                className="ghost map-select"
                onClick={() => (setPicking(!picking), picking && clearGroup())}
                aria-pressed={picking}
                title="Pick several devices to move together or line up (Shift-drag a box or Ctrl-click does the same)"
              >
                <Icon name="check" />
                <span>Select</span>
              </button>
              <button className="icon-btn ghost" onClick={relayout} title="Re-arrange every device automatically">
                <Icon name="layout" />
              </button>
              <a className="icon-btn ghost map-share" href={href({ page: "showcase", what: "map" })} title="A picture of the map to share (Showcase)" aria-label="Picture of the map">
                <Icon name="share" />
              </a>
              <PortMapMenu iconOnly />
              <span className="tb-sep" />
              <div className="menu-wrap">
                <button
                  onClick={(e) => {
                    e.stopPropagation();
                    setAddOpen(!addOpen);
                  }}
                  aria-expanded={addOpen}
                  aria-haspopup="menu"
                >
                  <Icon name="plus" size={16} /> <span className="menu-label">Add</span> <Icon name="chevronDown" size={14} className="menu-chev" />
                </button>
                {addOpen && (
                  <div className="menu" role="menu">
                    <button role="menuitem" onClick={() => setAdding("device")}>
                      <Icon name="device" />
                      <span>
                        Device
                        <small>One no source can see, like a dumb switch</small>
                      </span>
                    </button>
                    <button role="menuitem" onClick={() => setAdding("cable")}>
                      <Icon name="cable" />
                      <span>
                        Cable
                        <small>A connection discovery can't see</small>
                      </span>
                    </button>
                  </div>
                )}
              </div>
              <button className="primary map-scan" onClick={scanNow} disabled={scan === "queued"} aria-label={scan === "queued" ? "Scanning" : "Scan now"}>
                <Icon name="scan" size={16} className={scan === "queued" ? "spin" : ""} />{" "}
                <span className="scan-label">{scan === "queued" ? "Scanning…" : phone ? "Scan" : "Scan now"}</span>
              </button>
            </div>
          </div>
            <SuggestionsCard version={version} onChanged={reload} onSelect={setSelected} />
          </div>
          {topo && topo.nodes.length === 0 && (
            <div className="map-empty card" role="status">
              <h3>Your map is empty</h3>
              <p className="muted">
                Rackward hasn't read anything from your network yet. Connect your router, switches or Wi-Fi controller and
                it draws the map on the next scan, cables and all.
              </p>
              <div className="svc-actions">
                <a className="button primary" href={href({ page: "start" })}>
                  Get started
                </a>
                <a className="button" href={href({ page: "sources" })}>
                  Add a source
                </a>
              </div>
            </div>
          )}
          <ReactFlow<DeviceNode, MapEdge>
            nodes={shownNodes}
            edges={routed}
            nodeTypes={nodeTypes}
            edgeTypes={edgeTypes}
            onNodesChange={onChanges}
            onNodeDragStart={onDragStart}
            onNodeDragStop={onDragStop}
            nodeDragThreshold={5}
            nodeClickDistance={5}
            onNodeClick={(e, n) => {
              setPicked(null);
              // In Select mode, or with Ctrl/Cmd/Shift, a click picks or drops a device and the panel closes.
              setSelected(picking || e.ctrlKey || e.metaKey || e.shiftKey ? null : n.id);
            }}
            onPaneClick={() => (setSelected(null), setPicked(null))}
            onSelectionStart={() => setSelected(null)}
            onSelectionDragStart={() => onDragStart()}
            onSelectionDragStop={(e, ns) => onDragStop(e.nativeEvent, ns[0]!, ns)}
            onEdgeMouseEnter={(_, e) => setHovered(e.id)}
            onEdgeMouseLeave={() => setHovered(null)}
            onEdgeClick={(_, e) => setPicked(e.id)}
            onInit={(inst) => {
              rf.current = inst;
            }}
            nodesConnectable={false}
            nodesDraggable={!touch || moving || picking}
            selectionOnDrag={picking && !touch}
            panOnDrag={picking && !touch ? [1, 2] : true}
            selectionMode={SelectionMode.Partial}
            deleteKeyCode={null}
            minZoom={0.1}
            maxZoom={2.5}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={2 * GRID} size={1.4} />
            {(picking || chosen.length > 1) && (
              <Panel position="bottom-center" className="map-group floating">
                <div className="map-group-head">
                  <strong>{chosen.length === 0 ? "Select devices" : `${chosen.length} selected`}</strong>
                  <span className="map-group-end">
                    {chosen.length > 1 && (
                      <button className="ghost" aria-expanded={arrangeOpen} onClick={() => setArrangeOpen(!arrangeOpen)}>
                        {arrangeOpen ? "Hide line up" : "Line up…"}
                      </button>
                    )}
                    {chosen.length > 0 && (
                      <button className="ghost" onClick={clearGroup}>
                        Clear
                      </button>
                    )}
                    {picking && (
                      <button className="ghost" onClick={() => (setPicking(false), clearGroup())}>
                        Done
                      </button>
                    )}
                  </span>
                </div>
                <div className="muted small map-hint">
                  {chosen.length < 2
                    ? touch
                      ? "tap devices to pick them"
                      : "drag a box on the map or click devices · right-drag or Space-drag to pan · Esc to finish"
                    : "drag one to move them all"}
                </div>
                {chosen.length > 1 && arrangeOpen && (
                  <div className="map-arrange" role="group" aria-label="Line up the selected devices">
                    <div className="map-arrange-row">
                      <span className="seg" role="group" aria-label="Count">
                        <button className={grid.by === "rows" ? "on" : ""} aria-pressed={grid.by === "rows"} onClick={() => changeGrid({ by: "rows" })}>
                          Rows
                        </button>
                        <button className={grid.by === "columns" ? "on" : ""} aria-pressed={grid.by === "columns"} onClick={() => changeGrid({ by: "columns" })}>
                          Columns
                        </button>
                      </span>
                      <span className="stepper">
                        <button className="ghost" aria-label="One fewer" disabled={grid.count <= 1} onClick={() => changeGrid({ count: grid.count - 1 })}>
                          −
                        </button>
                        <output aria-label={grid.by === "rows" ? "Rows" : "Columns"}>{Math.min(grid.count, chosen.length)}</output>
                        <button className="ghost" aria-label="One more" disabled={grid.count >= chosen.length} onClick={() => changeGrid({ count: Math.min(grid.count + 1, chosen.length) })}>
                          +
                        </button>
                      </span>
                      <span className="muted small">{grid.by === "rows" ? "as many columns as it takes" : "as many rows as it takes"}</span>
                    </div>
                    <div className="map-arrange-row">
                      <label className="gap">
                        <span>Space across</span>
                        <input type="range" min={0} max={GAP_MAX} step={2} value={grid.gapX} onChange={(e) => changeGrid({ gapX: Number(e.target.value) })} />
                        <output>{grid.gapX}px</output>
                      </label>
                      <label className="gap">
                        <span>Space down</span>
                        <input type="range" min={0} max={GAP_MAX} step={2} value={grid.gapY} onChange={(e) => changeGrid({ gapY: Number(e.target.value) })} />
                        <output>{grid.gapY}px</output>
                      </label>
                    </div>
                    <div className="map-arrange-row">
                      {lined ? (
                        <>
                          <span className="muted small">Lined up: change the settings above and it follows.</span>
                          <button className="ghost" onClick={undoLineUp}>
                            Undo
                          </button>
                        </>
                      ) : (
                        <button className="primary" onClick={lineUp}>
                          Line up
                        </button>
                      )}
                    </div>
                  </div>
                )}
              </Panel>
            )}
            <ViewportPortal>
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
            <Controls showInteractive={false} showZoom={!(handheld && touch)} />
            <MiniMap
              pannable
              zoomable
              nodeBorderRadius={6}
              nodeClassName={(n) => `mm-${(n as DeviceNode).data.device.kind} mm-${statusOf((n as DeviceNode).data.device)}`}
            />
          </ReactFlow>

          {legendOpen && (
            <div className="legend floating" aria-label="Legend">
              <div className="legend-title">Link speed</div>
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
              <div className="legend-title">How it was found</div>
              <div>
                <svg width="34" height="8">
                  <line x1="0" y1="4" x2="34" y2="4" className="lg" />
                </svg>{" "}
                LLDP (both ends confirm)
              </div>
              <div>
                <svg width="34" height="8">
                  <line x1="0" y1="4" x2="34" y2="4" className="lg lg-dash" />
                </svg>{" "}
                inferred (LACP / MAC table)
              </div>
              <div>
                <svg width="34" height="8">
                  <line x1="0" y1="4" x2="34" y2="4" className="lg lg-dot" />
                </svg>{" "}
                added by hand
              </div>
              <div>
                <svg width="34" height="8">
                  <line x1="0" y1="4" x2="34" y2="4" className="lg lg-down" />
                </svg>{" "}
                down
              </div>
              <div>
                <svg width="34" height="8">
                  <path d="M1 7 Q 17 -3 33 7" className="lg lg-wifi" />
                </svg>{" "}
                Wi-Fi, colored by signal
              </div>
              <div className="legend-title">Devices</div>
              <div className="lg-kinds">
                {(["router", "switch", "server", "nas", "ap", "client"] as const).map((k) => (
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


          <section className={`feed floating ${feedOpen ? "" : "closed"}`}>
            <button className="feed-head" onClick={toggleFeed} aria-expanded={feedOpen}>
              <span className={`feed-pulse ${events[0] && Date.now() - new Date(events[0].ts).getTime() < 10 * 60_000 ? "on" : ""}`} />
              Recent changes {events.length > 0 && <span className="count">{events.length}</span>}
              {!feedOpen && events[0] && <span className="feed-last">{events[0].summary}</span>}
              <Icon name={feedOpen ? "chevronDown" : "chevronRight"} size={16} className="chev" />
            </button>
            {feedOpen && (
              <ul className="events">
                {events.length === 0 && <li className="muted">No changes recorded yet.</li>}
                {events.map((e) => (
                  <li key={e.id} className={e.device_id ? "clickable" : ""} onClick={() => e.device_id && setSelected(e.device_id)}>
                    <span className={`ev ev-${e.kind}`}>{e.kind.replace(/_/g, " ")}</span>
                    <span className="ev-sum">{e.summary}</span>
                    <time className="muted" title={new Date(e.ts).toLocaleString()}>
                      {timeAgo(e.ts)}
                    </time>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>

        {selected && (
          <SidePanel
            id={selected}
            version={version}
            nodes={topo?.nodes ?? []}
            onClose={() => setSelected(null)}
            onSelect={setSelected}
            onChanged={reload}
            onBmcSet={placeNear}
          />
        )}
      </main>
      {adding === "device" && (
        <DeviceForm nodes={topo?.nodes ?? []} onClose={() => setAdding("")} onDone={(id) => (setAdding(""), reload(), setSelected(id))} />
      )}
      {adding === "cable" && <CableForm nodes={topo?.nodes ?? []} onClose={() => setAdding("")} onDone={() => (setAdding(""), reload())} />}
    </div>
  );
}
