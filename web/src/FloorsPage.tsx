// Floor plans (M23, decision 0038): draw a floor (or upload a plan and set
// its scale), place access points, wall jacks, racks, patch panels, cameras
// and any device on it, wire each jack to a port in a rack (through patch
// panels) or straight to a device, and trace it to its switch port. Placed
// APs paint an estimate of Wi-Fi coverage, calibrated by the wireless clients
// placed near them. Nothing here is discovered: the user draws it.
import { t, tc, tn } from "./i18n";
import { rich } from "./rich";
import { kindLabel } from "./DeviceNodeView";
import { kindNames } from "./hardware";
import { panelName } from "./rackView";
import { qualityText } from "./wifi";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  api,
  HttpError,
  type APCoverage,
  type Band,
  type DeviceDTO,
  type Drawing,
  type Floor,
  type FloorItem,
  type FloorItemInput,
  type FloorsReport,
  type HomeRoom,
  type JackPort,
  type JackWire,
  type Ports,
  type Rack,
  type RackItem,
  type Trace,
  type WallMaterial,
} from "./api";
import { cableHex, colorNames } from "./cables";
import { gearChoices, gearLibrary, gearOf, useGear, wantGear } from "./gear";
import { bandName, field, heatColors, levelOf, paint } from "./coverage";
import { Icon } from "./Icons";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";
import { PageBar, PageHeader } from "./Shell";
import { href, navigate } from "./route";
import { usePanZoom, useZoom } from "./usePanZoom";
import { useStream } from "./useStream";
import { TOUCH, useMedia } from "./usePhone";
import { planDepth, takeFiles } from "./files";
import { useCanEdit } from "./role";
import { isBox, isDin, rails, spot } from "./boxView";
import { allGear, holders } from "./rooms";

const materialName: Record<WallMaterial, string> = {
  drywall: t("drywall"), wood: t("wood"), glass: t("glass"), brick: t("brick"), concrete: t("concrete"), metal: t("metal"),
};
const iconName: Record<string, string> = {
  ...kindLabel, camera: t("Camera"), computer: t("Computer"), phone: t("Phone"), printer: t("Printer"),
  tv: t("TV"), speaker: t("Speaker"), sensor: t("Sensor"), other: t("Other"),
};

const PX = 48; // pixels per metre at 100 %
type Mode = "select" | "wall" | "room" | "measure" | "place";
type Sel = { t: "item"; id: number } | { t: "wall"; i: number } | { t: "room"; i: number } | null;
type Pt = { x: number; y: number };

const r2 = (v: number) => Math.round(v * 100) / 100;
const m = (v: number) => `${Math.round(v * 10) / 10} m`;

function errText(x: unknown, fallback: string): string {
  return x instanceof HttpError ? x.message : fallback;
}

/** What a rack item is called: its device, label or model. */
function rackItemName(it: RackItem, devs: Map<string, DeviceDTO>): string {
  return panelName(it, (it.device_id && devs.get(it.device_id)?.name) || it.label || it.model || kindNames[it.kind] || it.kind);
}

/** The ports a jack can be wired to on a rack item ("r7" is a patch panel's back). */
function rackPorts(it: RackItem | undefined, live?: Ports): { key: string; text: string }[] {
  if (!it) return [];
  if (it.kind === "patch") {
    const n = it.ports || 24;
    const out: { key: string; text: string }[] = [];
    for (let i = 1; i <= n; i++) out.push({ key: `r${i}`, text: t("back {n}", { n: (it.panel_id ?? "") + i }) });
    for (let i = 1; i <= n; i++) out.push({ key: `${i}`, text: t("front {n}", { n: (it.panel_id ?? "") + i }) });
    return out;
  }
  const exact = gearOf(it, live, gearLibrary());
  if (exact) return gearChoices(exact, live).map((c) => ({ key: c.name, text: c.label }));
  if (live) return live.ports.filter((p) => p.physical).map((p) => ({ key: p.name, text: p.label ? `${p.name} (${p.label})` : p.name }));
  const out = [];
  for (let i = 1; i <= (it.ports || 0); i++) out.push({ key: `p${i}`, text: t("port {n}", { n: i }) });
  return out;
}

/** The in-wall end, even if there is no patch cord yet. Never infer a panel from a switch port. */
export function jackPatch(jp: JackPort, racks: Map<number, Rack>, items: Map<number, RackItem>): string {
  const panel = items.get(jp.rack_item ?? 0);
  const number = /^r?([1-9]\d*)$/.exec(jp.rack_port ?? "")?.[1];
  if (panel?.kind !== "patch" || !number || (panel.ports && Number(number) > panel.ports)) return "";
  const rack = racks.get(panel.rack_id);
  if (!rack) return "";
  // A bare number would be ambiguous on two unmarked panels in the same rack.
  if (!panel.panel_id && rack.items.some((i) => i.id !== panel.id && i.kind === "patch" && !i.panel_id)) return "";
  return `${rack.name}-${panel.panel_id ?? ""}${number}`;
}

function itemTitle(it: FloorItem, devs: Map<string, DeviceDTO>, racks: Map<number, Rack>, rackItems: Map<number, RackItem>): string {
  switch (it.kind) {
    case "jack":
      return it.label || t("Wall jack");
    case "rack":
      return racks.get(it.rack_id ?? 0)?.name ?? t("Rack");
    case "panel": {
      const ri = rackItems.get(it.rack_item_id ?? 0);
      return ri ? rackItemName(ri, devs) : t("Patch panel");
    }
  }
  return (it.device_id && devs.get(it.device_id)?.name) || it.label || t("Item");
}

function itemIcon(it: FloorItem, devs: Map<string, DeviceDTO>): string {
  if (it.kind !== "device" && it.kind !== "other") return it.kind;
  if (it.icon) return it.icon;
  const d = it.device_id ? devs.get(it.device_id) : undefined;
  switch (d?.kind) {
    case "ap":
      return "ap";
    case "switch":
    case "unmanaged":
      return "switch";
    case "router":
      return "router";
    case "server":
    case "nas":
      return "server";
  }
  const v = `${d?.name ?? ""} ${d?.vendor ?? ""}`.toLowerCase();
  if (/cam|reolink|hikvision|axis|protect/.test(v)) return "camera";
  if (/print|brother|epson|canon/.test(v)) return "printer";
  if (/tv|lg elec|samsung|roku|chromecast/.test(v)) return "tv";
  if (/phone|pixel|iphone|android/.test(v)) return "phone";
  if (/sonos|speaker|echo|homepod/.test(v)) return "speaker";
  return "computer";
}

const glyph: Record<string, string> = {
  ap: "◉",
  camera: "◐",
  computer: "▭",
  phone: "▯",
  printer: "▤",
  tv: "▬",
  speaker: "◍",
  sensor: "◇",
  server: "▥",
  switch: "▦",
  router: "◈",
  other: "●",
};

// --- the page ----------------------------------------------------------------

export function FloorsPage({ floorId, itemId, onLoggedOut }: { floorId?: number; itemId?: number; onLoggedOut: () => void }) {
  const [rep, setRep] = useState<FloorsReport | null>(null);
  const [racks, setRacks] = useState<Rack[]>([]);
  const [rooms, setRooms] = useState<HomeRoom[]>([]);
  const [devices, setDevices] = useState<DeviceDTO[]>([]);
  const [err, setErr] = useState("");
  const load = useCallback(() => {
    Promise.all([api.floors(), api.racks().catch(() => null), api.deviceList().catch(() => [] as DeviceDTO[])])
      .then(([f, r, d]) => {
        setRep(f);
        if (r) setRacks(r.racks ?? []);
        if (r) setRooms(r.rooms ?? []);
        if (r) wantGear(allGear(r.racks ?? [], r.rooms ?? []).map((it) => it.gear), api.gearFromNetBox).catch(() => undefined);
        setDevices(d);
        setErr("");
      })
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(errText(x, t("Could not load the floor plans.")));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: () => undefined, onCycle: load, onError: () => undefined });

  const floors = rep?.floors ?? [];
  const floor = floors.find((f) => f.id === floorId) ?? floors[0];
  const [adding, setAdding] = useState(false);
  const edits = useCanEdit();

  return (
    <div className="page">
      <PageBar stream={stream} current="floors" />
      <main className="page-body fl-page">
        <PageHeader
          title={t("Floor plans")}
          sub={
            <>
              {t("Where things are: access points, wall jacks, racks and devices. Each jack traces through its patch panel to the switch port; the access points show an estimate of Wi-Fi coverage.")}
            </>
          }
        >
          {floors.length > 0 && (
            <>
              <div className="seg" role="tablist">
                {floors.map((f) => (
                  <button key={f.id} aria-pressed={f.id === floor?.id} onClick={() => navigate({ page: "floors", id: f.id })}>
                    {f.name}
                  </button>
                ))}
              </div>
              {edits && (
                <button onClick={() => setAdding(true)}>
                  <Icon name="plus" size={16} /> {t("Floor")}
                </button>
              )}
            </>
          )}
        </PageHeader>
        {err && <p className="error">{err}</p>}
        {rep && !edits && floors.length === 0 && <p className="muted">{t("No floor plan has been drawn yet.")}</p>}
        {rep && edits && (floors.length === 0 || adding) && (
          <NewFloor
            first={floors.length === 0}
            onCancel={floors.length ? () => setAdding(false) : undefined}
            onAdded={(id) => {
              setAdding(false);
              load();
              navigate({ page: "floors", id });
            }}
          />
        )}
        {rep && floor && (
          <FloorEditor key={floor.id} rep={rep} floor={floor} racks={racks} rooms={rooms} devices={devices} focus={itemId} reload={load} />
        )}
      </main>
    </div>
  );
}

function NewFloor({ first, onAdded, onCancel }: { first: boolean; onAdded: (id: number) => void; onCancel?: () => void }) {
  const [name, setName] = useState(first ? t("Ground floor") : "");
  const [w, setW] = useState("15");
  const [h, setH] = useState("10");
  const [err, setErr] = useState("");
  // Left before Add floor: what was typed is put back next time (decision 0075).
  const draft = useDraft("floor-new", { name, w, h }, (d) => (setName(d.name), setW(d.w), setH(d.h)));
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    api.addFloor(name, Number(w), Number(h)).then(
      (r) => (draft.clear(), onAdded(r.id)),
      (x) => setErr(errText(x, t("Could not add the floor."))),
    );
  };
  return (
    <section className="card">
      <h3>{first ? t("Draw your first floor") : t("Add a floor")}</h3>
      {first && (
        <p className="muted">
          {t("Optional: Rackward works without one. A floor plan shows where things are, traces each wall jack to its switch port, and estimates Wi-Fi coverage from where the access points hang. Start with the floor's outer size; you can upload a plan image and fix the scale later.")}
        </p>
      )}
      <form className="form-grid" onSubmit={submit}>
        <label className="field">
          <span className="field-label">{t("Name")}</span>
          <input value={name} maxLength={80} onChange={(e) => setName(e.target.value)} placeholder={t("Upstairs")} required />
        </label>
        <label className="field">
          <span className="field-label">{t("Width (m)")}</span>
          <input inputMode="decimal" value={w} onChange={(e) => setW(e.target.value)} />
        </label>
        <label className="field">
          <span className="field-label">{t("Depth (m)")}</span>
          <input inputMode="decimal" value={h} onChange={(e) => setH(e.target.value)} />
        </label>
        <div className="form-actions">
          <button type="submit" className="primary">
            {t("Add floor")}
          </button>
          {onCancel && (
            <button type="button" onClick={() => (draft.clear(), onCancel())} title={t("Close and forget what was typed")}>
              {t("Discard")}
            </button>
          )}
        </div>
      </form>
      {draft.restored && <DraftNote onDiscard={() => (draft.clear(), setName(first ? t("Ground floor") : ""), setW("15"), setH("10"))} />}
      {err && <p className="error">{err}</p>}
    </section>
  );
}

// --- the editor ----------------------------------------------------------------

interface EditorProps {
  rep: FloorsReport;
  floor: Floor;
  racks: Rack[];
  rooms: HomeRoom[];
  devices: DeviceDTO[];
  focus?: number;
  reload: () => void;
}

function FloorEditor({ rep, floor, racks, rooms, devices, focus, reload }: EditorProps) {
  const W = floor.width_m;
  const H = floor.height_m;
  const devs = useMemo(() => new Map(devices.map((d) => [d.id, d])), [devices]);
  const rackMap = useMemo(() => new Map(racks.map((r) => [r.id, r])), [racks]);
  const rackItems = useMemo(() => {
    const mp = new Map<number, RackItem>();
    for (const it of allGear(racks, rooms)) mp.set(it.id, it);
    return mp;
  }, [racks, rooms]);
  const cov = rep.coverage.find((c) => c.floor_id === floor.id);
  const traces = useMemo(() => {
    const mp = new Map<string, Trace>();
    for (const t of rep.traces) mp.set(`${t.jack_id}/${t.port}`, t);
    return mp;
  }, [rep.traces]);

  const edits = useCanEdit(); // without it the mode stays "select", and only placed things can be picked
  const [mode, setMode] = useState<Mode>("select");
  const [sel, setSel] = useState<Sel>(focus ? { t: "item", id: focus } : null);
  const [material, setMaterial] = useState<WallMaterial>("drywall");
  const [draft, setDraft] = useState<Pt[]>([]);
  const [hover, setHover] = useState<Pt | null>(null);
  const [placing, setPlacing] = useState<FloorItemInput | null>(null);
  const [drag, setDrag] = useState<{ id: number; x: number; y: number } | null>(null);
  const [err, setErr] = useState("");
  const [drawing, setDrawing] = useState<Drawing>(floor.drawing);
  useEffect(() => setDrawing(floor.drawing), [floor.drawing]);
  const [settings, setSettings] = useState(false);

  const bands = useMemo(() => {
    const b = new Set<Band>();
    for (const a of cov?.aps ?? []) for (const r of a.radios) b.add(r.band);
    return (["2.4", "5", "6"] as Band[]).filter((x) => b.has(x));
  }, [cov]);
  const [band, setBand] = useState<Band | "">("");
  const heatBand: Band | "" = band === "" ? (bands.includes("5") ? "5" : (bands[0] ?? "")) : band;
  const [heatOn, setHeatOn] = useState(true);
  const touch = useMedia(TOUCH);
  const sideRef = useRef<HTMLElement | null>(null);

  // Pan and zoom; fit the floor in the stage on first show.
  const pz = usePanZoom({ min: 0.15, max: 6, enabled: true });
  const zoom = useZoom(pz);
  const { stageRef, setView } = pz; // stable, unlike pz: a re-render must not fit again and undo a zoom
  const fit = useCallback(() => {
    const el = stageRef.current;
    if (!el) return;
    const pad = el.clientWidth < 500 ? 56 : 40; // names of things by the edges reach past the floor
    const s = Math.min((el.clientWidth - pad) / (W * PX), (el.clientHeight - pad) / (H * PX), 3);
    setView({ s, x: (el.clientWidth - W * PX * s) / 2, y: (el.clientHeight - H * PX * s) / 2 });
  }, [stageRef, setView, W, H]);
  useEffect(() => {
    const t = window.setTimeout(fit, 0);
    return () => window.clearTimeout(t);
  }, [fit]);

  const svgRef = useRef<SVGSVGElement | null>(null);
  const toM = (e: { clientX: number; clientY: number }): Pt => {
    const svg = svgRef.current;
    const ctm = svg?.getScreenCTM();
    if (!svg || !ctm) return { x: 0, y: 0 };
    const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(ctm.inverse());
    return { x: Math.min(W, Math.max(0, p.x)), y: Math.min(H, Math.max(0, p.y)) };
  };
  /** Snap to wall ends within 30 cm, else to a 10 cm grid; straighten nearly level lines. */
  const snap = (p: Pt, from?: Pt): Pt => {
    for (const w of drawing.walls) {
      for (const q of [
        { x: w.x1, y: w.y1 },
        { x: w.x2, y: w.y2 },
      ]) {
        if (Math.hypot(q.x - p.x, q.y - p.y) < 0.3) return q;
      }
    }
    let x = Math.round(p.x * 10) / 10;
    let y = Math.round(p.y * 10) / 10;
    if (from) {
      const a = Math.abs(Math.atan2(y - from.y, x - from.x));
      if (a < 0.12 || Math.abs(a - Math.PI) < 0.12) y = from.y;
      else if (Math.abs(a - Math.PI / 2) < 0.12) x = from.x;
    }
    return { x: Math.min(W, Math.max(0, x)), y: Math.min(H, Math.max(0, y)) };
  };

  const saveDrawing = (d: Drawing) => {
    setDrawing(d);
    api.editFloor(floor.id, { name: floor.name, width_m: W, height_m: H, drawing: d }).then(
      () => (setErr(""), reload()),
      (x) => (setErr(errText(x, t("Could not save the drawing."))), setDrawing(floor.drawing)),
    );
  };

  const finishDraft = () => {
    if (mode === "room" && draft.length >= 3) {
      const name = window.prompt(t("Room name (optional)"), "") ?? "";
      saveDrawing({ ...drawing, rooms: [...drawing.rooms, { name, points: draft.map((p) => [r2(p.x), r2(p.y)]) }] });
    }
    setDraft([]);
  };
  const changeMode = (md: Mode) => {
    finishDraft();
    setMode(md);
    setPlacing(null);
    if (md !== "select") setSel(null);
  };

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest("input, textarea, select")) return;
      if (e.key === "Escape") {
        if (draft.length) setDraft([]);
        else if (placing) setPlacing(null);
        else if (mode !== "select") setMode("select");
        else setSel(null);
      } else if (e.key === "Enter") finishDraft();
      else if (edits && (e.key === "Delete" || e.key === "Backspace") && sel) removeSel();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  const removeSel = () => {
    if (!sel) return;
    if (sel.t === "wall") saveDrawing({ ...drawing, walls: drawing.walls.filter((_, i) => i !== sel.i) });
    else if (sel.t === "room") saveDrawing({ ...drawing, rooms: drawing.rooms.filter((_, i) => i !== sel.i) });
    else {
      const it = floor.items.find((x) => x.id === sel.id);
      if (it?.kind === "jack" && it.jack_ports?.some((p) => p.cable_id || p.device_id)) {
        if (!window.confirm(t("Remove {jack}? Its in-wall cables stay in their racks, leaving to \"{jack}\".", { jack: it.label ?? "" }))) return;
      }
      api.unplace(sel.id).then(reload, (x) => setErr(errText(x, tc("floor plan", "Could not remove it."))));
    }
    setSel(null);
  };

  const onCanvasClick = (e: React.MouseEvent) => {
    const raw = toM(e);
    if (mode === "place" && placing) {
      api.place({ ...placing, floor_id: floor.id, x: r2(raw.x), y: r2(raw.y) }).then(
        (r) => {
          setPlacing(null);
          setMode("select");
          setSel({ t: "item", id: r.id });
          reload();
        },
        (x) => setErr(errText(x, t("Could not place it."))),
      );
      return;
    }
    if (mode === "wall") {
      const p = snap(raw, draft[draft.length - 1]);
      if (e.detail >= 2) return setDraft([]); // a double click ends the run
      const a = draft[draft.length - 1];
      if (a) {
        if (a.x !== p.x || a.y !== p.y) {
          saveDrawing({ ...drawing, walls: [...drawing.walls, { x1: r2(a.x), y1: r2(a.y), x2: r2(p.x), y2: r2(p.y), material }] });
        }
      }
      setDraft([p]);
      return;
    }
    if (mode === "room") {
      const p = snap(raw, draft[draft.length - 1]);
      const first = draft[0];
      if (first && draft.length >= 3 && Math.hypot(first.x - p.x, first.y - p.y) < 0.3) return finishDraft();
      setDraft([...draft, p]);
      return;
    }
    if (mode === "measure") {
      const p = snap(raw);
      const a = draft[0];
      if (!a) return setDraft([p]);
      const d = Math.hypot(p.x - a.x, p.y - a.y);
      setDraft([]);
      if (d < 0.05) return;
      const real = Number(window.prompt(t("This line is {length} on the plan. How long is it really (m)?", { length: m(d) }), (Math.round(d * 100) / 100).toString()));
      if (!real || real <= 0) return;
      api.scaleFloor(floor.id, real / d).then(
        () => (setMode("select"), reload(), window.setTimeout(fit, 50)),
        (x) => setErr(errText(x, t("Could not rescale the floor."))),
      );
      return;
    }
    setSel(null);
  };

  // Dragging an item (select mode). A finger drags only the selected item, so
  // a swipe across the plan pans it instead of moving whatever it started on.
  const draggable = (it: FloorItem) => edits && mode === "select" && (!touch || (sel?.t === "item" && sel.id === it.id));
  const startDrag = (e: React.PointerEvent, it: FloorItem) => {
    if (!draggable(it) || e.button !== 0) return;
    e.stopPropagation();
    const start = { x: e.clientX, y: e.clientY };
    let moved = false;
    const el = e.currentTarget as Element;
    el.setPointerCapture(e.pointerId);
    const move = (ev: PointerEvent) => {
      if (!moved && Math.hypot(ev.clientX - start.x, ev.clientY - start.y) < 4) return;
      moved = true;
      const p = toM(ev);
      setDrag({ id: it.id, x: r2(p.x), y: r2(p.y) });
    };
    const done = () => {
      el.removeEventListener("pointermove", move as EventListener);
      el.removeEventListener("pointerup", up as EventListener);
      el.removeEventListener("pointercancel", cancel);
      window.removeEventListener("pointerdown", second, true);
    };
    const cancel = () => (done(), setDrag(null));
    // A second finger is a pinch, not a move.
    const second = (ev: PointerEvent) => ev.pointerId !== e.pointerId && cancel();
    const up = (ev: PointerEvent) => {
      done();
      setSel({ t: "item", id: it.id });
      if (!moved) return;
      const p = toM(ev);
      const next = { ...it, x: r2(p.x), y: r2(p.y) };
      api.editPlaced(it.id, next).then(
        () => (setDrag(null), reload()),
        (x) => (setDrag(null), setErr(errText(x, t("Could not move it.")))),
      );
    };
    el.addEventListener("pointermove", move as EventListener);
    el.addEventListener("pointerup", up as EventListener);
    el.addEventListener("pointercancel", cancel);
    window.addEventListener("pointerdown", second, true);
  };

  // The heatmap image, repainted when the inputs change.
  const heat = useMemo(() => {
    if (!heatOn || !heatBand || !cov || cov.aps.length === 0) return "";
    const f = field({ ...floor, drawing }, cov, heatBand, rep.wall_loss_db);
    return paint(f, rep.levels, heatColors());
  }, [heatOn, heatBand, cov, floor, drawing, rep.wall_loss_db, rep.levels]);

  const pos = (it: FloorItem): Pt => (drag?.id === it.id ? drag : it);
  const selItem = sel?.t === "item" ? floor.items.find((i) => i.id === sel.id) : undefined;
  const selWall = sel?.t === "wall" ? drawing.walls[sel.i] : undefined;
  const selRoom = sel?.t === "room" ? drawing.rooms[sel.i] : undefined;
  // A selected jack's trace line to the rack (or panel) it runs to, when it's on this floor.
  const traceLines = useMemo(() => {
    if (!selItem || selItem.kind !== "jack") return [];
    const out: { a: Pt; b: Pt }[] = [];
    for (const jp of selItem.jack_ports ?? []) {
      const tr = traces.get(`${selItem.id}/${jp.port}`);
      const hop = tr?.hops.find((h) => h.item_id);
      if (!hop) continue;
      const target = floor.items.find(
        (x) => (x.kind === "panel" && x.rack_item_id === hop.item_id) || (x.kind === "rack" && x.rack_id === hop.rack_id),
      );
      if (target) out.push({ a: selItem, b: pos(target) });
    }
    return out;
  }, [selItem, traces, floor.items, drag]);
  const placedSignal = useMemo(() => new Map((cov?.clients ?? []).map((c) => [c.item_id, c])), [cov]);
  const apItems = useMemo(() => new Map((cov?.aps ?? []).map((a) => [a.item_id, a])), [cov]);

  const sizeU = 1 / Math.max(zoom, 0.3); // keep marks a readable size when zoomed out
  const last = draft[draft.length - 1];
  const preview = hover && last && (mode === "wall" || mode === "room" || mode === "measure") ? snap(hover, mode === "measure" ? undefined : last) : null;

  return (
    <div className="fl-editor">
      <div className="fl-toolbar">
        {edits && <div className="seg">
          {(
            [
              ["select", t("Select")],
              ["wall", t("Wall")],
              ["room", t("Room")],
              ["measure", t("Set scale")],
            ] as [Mode, string][]
          ).map(([md, label]) => (
            <button key={md} aria-pressed={mode === md} onClick={() => changeMode(md)}>
              {label}
            </button>
          ))}
        </div>}
        {mode === "wall" && (
          <label className="small">
            {t("Material")}{" "}
            <select value={material} onChange={(e) => setMaterial(e.target.value as WallMaterial)}>
              {rep.materials.map((x) => (
                <option key={x} value={x}>
                  {t("{material} ({loss} dB at 5 GHz)", { material: materialName[x] ?? x, loss: rep.wall_loss_db[x]["5"] })}
                </option>
              ))}
            </select>
          </label>
        )}
        {edits && (
          <button onClick={() => (changeMode("place"), setSel(null))} aria-pressed={mode === "place"}>
            <Icon name="plus" size={16} /> {t("Place…")}
          </button>
        )}
        <span className="spacer" />
        {bands.length > 0 && (
          <div className="fl-heat-ctl">
            <label className="check small">
              <input type="checkbox" checked={heatOn} onChange={(e) => setHeatOn(e.target.checked)} /> {t("Wi-Fi coverage")}
            </label>
            {heatOn && (
              <div className="seg">
                {bands.map((b) => (
                  <button key={b} aria-pressed={heatBand === b} onClick={() => setBand(b)}>
                    {bandName[b]}
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
        <div className="seg">
          <button title={t("Zoom out")} onClick={() => pz.zoomBy(1 / 1.25)}>
            −
          </button>
          <button title={t("Fit")} onClick={fit}>
            {Math.round(zoom * 100)} %
          </button>
          <button title={t("Zoom in")} onClick={() => pz.zoomBy(1.25)}>
            +
          </button>
        </div>
        {edits && (
          <button className="icon-btn ghost" title={t("Floor settings")} onClick={() => setSettings((s) => !s)}>
            <Icon name="edit" size={18} />
          </button>
        )}
      </div>
      {err && (
        <p className="error">
          {err}{" "}
          <button className="linklike small" onClick={() => setErr("")}>
            {t("dismiss")}
          </button>
        </p>
      )}
      <p className="muted small fl-hint">
        {!edits && (touch
          ? t("Tap something to see what it is. Pinch to zoom, drag the plan to pan.")
          : t("Click something to see what it is. Scroll to zoom, drag the plan to pan."))}
        {edits && mode === "select" &&
          (touch
            ? t("Tap something to select it, then drag it to move it. Drag the plan to pan, pinch to zoom.")
            : t("Drag things to move them; click one to see and edit it. Scroll to zoom, drag the plan to pan."))}
        {mode === "wall" &&
          (touch
            ? t("Tap to start a wall, tap again for each corner. Tap Select to finish. Ends snap to other walls.")
            : t("Click to start a wall, click again for each corner. Double-click or Esc ends it. Ends snap to other walls."))}
        {mode === "room" && (touch ? t("Tap each corner; tap the first one again to close the room.") : t("Click each corner; click the first one again (or press Enter) to close the room."))}
        {mode === "measure" && (touch
          ? t("Tap both ends of something whose real length you know; everything is rescaled to match.")
          : t("Click both ends of something whose real length you know; everything is rescaled to match."))}
        {mode === "place" && (placing ? (touch ? t("Tap on the plan where it is.") : t("Click on the plan where it is.")) : t("Choose what to place from the list."))}
      </p>

      <div className="fl-body">
        <div className={`fl-stage mode-${mode}`} ref={pz.stage}>
          <div className="fl-canvas" ref={pz.canvas as (el: HTMLDivElement | null) => void}>
            <svg
              ref={svgRef}
              width={W * PX}
              height={H * PX}
              viewBox={`0 0 ${W} ${H}`}
              className="fl-svg"
              onClick={onCanvasClick}
              onPointerMove={(e) => (mode === "wall" || mode === "room" || mode === "measure") && setHover(toM(e))}
              onPointerLeave={() => setHover(null)}
            >
              <rect x={0} y={0} width={W} height={H} className="fl-floor" />
              {floor.image_sha && (
                <image href={`/api/floors/${floor.id}/image?v=${floor.image_sha}`} x={0} y={0} width={W} height={H} preserveAspectRatio="none" />
              )}
              <Grid w={W} h={H} />
              {drawing.rooms.map((r, i) => {
                // The name in the room's top-left corner, clear of things placed in its middle.
                const cx = Math.min(...r.points.map((p) => p[0])) + 0.25;
                const cy = Math.min(...r.points.map((p) => p[1])) + 0.45;
                return (
                  <g key={`r${i}`} className={`fl-room ${sel?.t === "room" && sel.i === i ? "sel" : ""}`}>
                    <polygon
                      points={r.points.map((p) => p.join(",")).join(" ")}
                      onClick={(e) => edits && mode === "select" && (e.stopPropagation(), setSel({ t: "room", i }))}
                    />
                    {r.name && (
                      <text x={cx} y={cy} fontSize={0.45 * Math.min(1.6, sizeU)} className="fl-room-name">
                        {r.name}
                      </text>
                    )}
                  </g>
                );
              })}
              {heat && <image href={heat} x={0} y={0} width={W} height={H} preserveAspectRatio="none" className="fl-heat" />}
              {drawing.walls.map((w, i) => (
                <line
                  key={`w${i}`}
                  x1={w.x1}
                  y1={w.y1}
                  x2={w.x2}
                  y2={w.y2}
                  className={`fl-wall m-${w.material} ${sel?.t === "wall" && sel.i === i ? "sel" : ""}`}
                  onClick={(e) => edits && mode === "select" && (e.stopPropagation(), setSel({ t: "wall", i }))}
                />
              ))}
              {traceLines.map((l, i) => (
                <line key={`t${i}`} x1={l.a.x} y1={l.a.y} x2={l.b.x} y2={l.b.y} className="fl-trace" />
              ))}
              {draft.length > 0 && (
                <polyline
                  className={`fl-draft ${mode}`}
                  points={[...draft, ...(preview ? [preview] : [])].map((p) => `${p.x},${p.y}`).join(" ")}
                />
              )}
              {preview && last && (
                <text x={(last.x + preview.x) / 2} y={(last.y + preview.y) / 2 - 0.15} fontSize={0.35 * sizeU} className="fl-measure">
                  {m(Math.hypot(preview.x - last.x, preview.y - last.y))}
                </text>
              )}
              {floor.items.map((it) => {
                const p = pos(it);
                const ap = apItems.get(it.id);
                const sig = placedSignal.get(it.id);
                const kind = itemIcon(it, devs);
                const d = it.device_id ? devs.get(it.device_id) : undefined;
                const down = d ? d.status !== "up" : ap ? !ap.up : false;
                const s = 0.32 * Math.min(1.8, sizeU);
                const name = itemTitle(it, devs, rackMap, rackItems);
                const patch = (it.jack_ports ?? []).flatMap((jp) => {
                  const ref = jackPatch(jp, rackMap, rackItems);
                  return ref && ref !== name ? [(it.ports ?? 1) > 1 ? `${jp.port} · ${ref}` : ref] : [];
                });
                return (
                  <g
                    key={it.id}
                    className={`fl-item k-${kind} ${sel?.t === "item" && sel.id === it.id ? "sel" : ""} ${down ? "down" : ""}`}
                    transform={`translate(${p.x} ${p.y})`}
                    data-nopan={draggable(it) ? "" : undefined}
                    onPointerDown={(e) => startDrag(e, it)}
                    onClick={(e) => mode === "select" && (e.stopPropagation(), setSel({ t: "item", id: it.id }))}
                  >
                    {patch.length > 0 && <title>{[name, ...patch].join("\n")}</title>}
                    {it.kind === "jack" ? (
                      <rect x={-s * 0.8} y={-s * 0.8} width={s * 1.6} height={s * 1.6} rx={s * 0.2} className="fl-mark" />
                    ) : it.kind === "rack" || it.kind === "panel" ? (
                      <rect x={-s * 0.9} y={-s * 1.2} width={s * 1.8} height={s * 2.4} rx={s * 0.15} className="fl-mark" />
                    ) : (
                      <circle r={s} className="fl-mark" />
                    )}
                    <text y={s * 0.36} fontSize={s * 1.05} className="fl-glyph">
                      {it.kind === "jack" ? String(it.ports ?? 1) : (glyph[kind] ?? "●")}
                    </text>
                    <text y={s * 2.3} fontSize={s * 0.85} className="fl-label">
                      {name}
                      {patch.slice(0, 2).map((ref, i) => (
                        <tspan key={ref} x={0} dy="1.25em" className="fl-patch">
                          {ref}{i === 1 && patch.length > 2 ? ` +${patch.length - 2}` : ""}
                        </tspan>
                      ))}
                    </text>
                    {sig && (
                      <text y={-s * 1.4} fontSize={s * 0.8} className={`fl-sig l${levelOf(sig.signal_dbm, rep.levels)}`}>
                        {sig.signal_dbm} dBm
                      </text>
                    )}
                  </g>
                );
              })}
            </svg>
          </div>
          {heat && <HeatLegend rep={rep} cov={cov} band={heatBand as Band} />}
        </div>

        {/* On a phone the panel is below the plan: this takes you to it. */}
        {(mode === "place" ? !placing : !!sel || settings) && (
          <button className="fl-jump" onClick={() => sideRef.current?.scrollIntoView({ block: "start", behavior: "smooth" })}>
            {mode === "place" ? t("Choose what to place") : settings ? t("Floor settings") : t("Details")} <Icon name="chevronDown" size={14} />
          </button>
        )}

        <aside className="fl-side" data-nopan="" ref={sideRef}>
          {settings ? (
            <FloorSettings floor={floor} reload={reload} onClose={() => setSettings(false)} onScale={() => (setSettings(false), changeMode("measure"))} />
          ) : mode === "place" ? (
            <PlacePanel floor={floor} rep={rep} devices={devices} racks={racks} placing={placing} onPick={setPlacing} />
          ) : selWall ? (
            <WallPanel
              wall={selWall}
              rep={rep}
              onChange={(mat) => saveDrawing({ ...drawing, walls: drawing.walls.map((w) => (w === selWall ? { ...w, material: mat } : w)) })}
              onRemove={removeSel}
            />
          ) : selRoom ? (
            <RoomPanel
              key={`room-${sel?.t === "room" ? sel.i : ""}`}
              name={selRoom.name}
              onRename={(name) => saveDrawing({ ...drawing, rooms: drawing.rooms.map((r) => (r === selRoom ? { ...r, name } : r)) })}
              onRemove={removeSel}
            />
          ) : selItem ? (
            <ItemPanel
              key={selItem.id}
              item={selItem}
              rep={rep}
              floor={floor}
              devs={devs}
              racks={racks}
              rooms={rooms}
              rackItems={rackItems}
              rackMap={rackMap}
              traces={traces}
              ap={apItems.get(selItem.id)}
              reload={reload}
              onRemove={removeSel}
            />
          ) : (
            <Overview floor={floor} rep={rep} traces={traces} cov={cov} onSelect={(id) => setSel({ t: "item", id })} />
          )}
        </aside>
      </div>
    </div>
  );
}

function Grid({ w, h }: { w: number; h: number }) {
  const step = w * h > 4000 ? 5 : 1;
  const lines = [];
  for (let x = step; x < w; x += step) lines.push(<line key={`x${x}`} x1={x} y1={0} x2={x} y2={h} />);
  for (let y = step; y < h; y += step) lines.push(<line key={`y${y}`} x1={0} y1={y} x2={w} y2={y} />);
  return <g className="fl-grid">{lines}</g>;
}

function HeatLegend({ rep, cov, band }: { rep: FloorsReport; cov?: FloorCoverageT; band: Band }) {
  const fit = cov?.fits.find((f) => f.band === band);
  return (
    <div className="fl-legend" data-nopan="">
      <strong>{t("Estimate")}</strong> · {bandName[band]}
      {rep.levels.map((l, i) => (
        <span key={l.name} className="fl-legend-item" title={t("{quality}: {min} dBm or better", { quality: qualityText(l.name), min: l.min_dbm })}>
          <span className={`fl-swatch l${i}`} /> {l.min_dbm}
        </span>
      ))}
      <span className="fl-legend-item" title={t("weaker")}>
        <span className="fl-swatch lnone" /> {t("weaker")}
      </span>
      <span className="muted">
        {" "}
        · n = {fit?.exponent ?? "?"}
        {fit?.basis === "measured" ? ` (${tn(fit.samples, "{n} client", "{n} clients")})` : fit?.basis === "default" ? ` (${t("typical")})` : ""}
      </span>
    </div>
  );
}
type FloorCoverageT = FloorsReport["coverage"][number];

function Overview({
  floor,
  rep,
  traces,
  cov,
  onSelect,
}: {
  floor: Floor;
  rep: FloorsReport;
  traces: Map<string, Trace>;
  cov?: FloorCoverageT;
  onSelect: (id: number) => void;
}) {
  const jacks = floor.items.filter((i) => i.kind === "jack");
  const edits = useCanEdit();
  return (
    <div className="fl-panel">
      <h3>{floor.name}</h3>
      <p className="muted small">
        {m(floor.width_m)} × {m(floor.height_m)} · {tn(floor.items.length, "{n} item placed", "{n} items placed")} · {tn(floor.drawing.walls.length, "{n} wall", "{n} walls")}
      </p>
      <h4>{t("Wall jacks")}</h4>
      {jacks.length === 0 ? (
        <p className="muted small">{tc("floor plan", "None yet.")}{edits && <> {t("Use Place… → Wall jack.")}</>}</p>
      ) : (
        <ul className="fl-list">
          {jacks.map((j) =>
            (j.jack_ports ?? []).map((jp) => {
              const tr = traces.get(`${j.id}/${jp.port}`);
              return (
                <li key={`${j.id}/${jp.port}`}>
                  <button className="linklike" onClick={() => onSelect(j.id)}>
                    {tr?.jack ?? j.label}
                  </button>{" "}
                  {tr?.end ? (
                    <span className="small">
                      → {tr.end.name} {tr.end.label || tr.end.iface || ""} <span className={`dot ${tr.end.up ? "dot-up" : "dot-down"}`} />
                    </span>
                  ) : (
                    <span className="muted small">{tr?.problem ? traceProblem(tr.problem) : t("not wired")}</span>
                  )}
                </li>
              );
            }),
          )}
        </ul>
      )}
      <h4>{t("Access points")}</h4>
      {(cov?.aps.length ?? 0) === 0 ? (
        <p className="muted small">
          {edits ? t("Place an access point (Place… → a device) to see its estimated coverage. Its radios are read from the Wi-Fi controller (UniFi).") : tc("floor plan", "None yet.")}
        </p>
      ) : (
        <ul className="fl-list">
          {cov!.aps.map((a) => (
            <li key={a.item_id}>
              <button className="linklike" onClick={() => onSelect(a.item_id)}>
                {a.name}
              </button>{" "}
              <span className="muted small">
                {a.radios.map((r) => t("{band} ch {channel}", { band: bandName[r.band], channel: r.channel ?? "?" })).join(" · ")} · {tn(a.clients.length, "{n} client", "{n} clients")}
              </span>
            </li>
          ))}
        </ul>
      )}
      {(cov?.aps.length ?? 0) > 0 && <CoverageNote rep={rep} cov={cov!} />}
    </div>
  );
}

function CoverageNote({ rep, cov }: { rep: FloorsReport; cov: FloorCoverageT }) {
  return (
    <>
      <h4>{t("About the coverage")}</h4>
      <p className="muted small">
        {t("An estimate, not a survey: each access point's power and antenna, the distance, and the walls drawn ({loss} at 5 GHz). How fast the signal fades (n) is fitted to how well each access point hears the wireless clients placed on this plan, assuming a client sends at {power} dBm.", {
          loss: rep.materials.map((x) => `${materialName[x] ?? x} ${rep.wall_loss_db[x]["5"]} dB`).join(", "),
          power: rep.client_tx_dbm,
        })}
      </p>
      <ul className="fl-list small">
        {cov.fits.map((f) => (
          <li key={f.band}>
            {bandName[f.band]}: n = {f.exponent}{" "}
            <span className="muted">
              {f.basis === "measured"
                ? f.mae_db !== undefined
                  ? tn(f.samples, "from {n} placed client, off by {error} dB on average", "from {n} placed clients, off by {error} dB on average", { error: f.mae_db })
                  : tn(f.samples, "from {n} placed client", "from {n} placed clients")
                : f.basis === "other bands"
                  ? t("from placed clients on other bands")
                  : t("typical indoor value: place a few wireless clients to calibrate it")}
            </span>
          </li>
        ))}
      </ul>
    </>
  );
}

function FloorSettings({ floor, reload, onClose, onScale }: { floor: Floor; reload: () => void; onClose: () => void; onScale: () => void }) {
  const [name, setName] = useState(floor.name);
  const [w, setW] = useState(String(floor.width_m));
  const [h, setH] = useState(String(floor.height_m));
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  // Saves by itself (decision 0075).
  const saver = useSavedValue(
    { name: name.trim(), width_m: Number(w), height_m: Number(h) },
    async (v) => {
      await api.editFloor(floor.id, v);
      reload();
    },
    { delay: 900, valid: (v) => v.name !== "" && v.width_m > 0 && v.height_m > 0 },
  );
  const save = (e: React.FormEvent) => {
    e.preventDefault();
    void saver.flush().then(() => !saver.invalid && saver.state !== "error" && onClose());
  };
  const upload = (f: File | undefined) => {
    if (!f) return;
    setBusy(true);
    const width = Number(w) || floor.width_m;
    // The image covers the whole floor: keep the width, match the depth to the image.
    planDepth(f, width).then(
      (depth) =>
        api
          .floorImage(floor.id, f)
          .then(() => api.editFloor(floor.id, { name, width_m: width, height_m: depth }))
          .then(
            () => (reload(), setH(String(depth)), setErr("")),
            (x) => setErr(errText(x, t("Could not use that image."))),
          )
          .finally(() => setBusy(false)),
      () => (setBusy(false), setErr(t("That file isn't an image the browser can read."))),
    );
  };
  const remove = () => {
    if (!window.confirm(t("Remove {floor} and everything placed on it? Racks and their cables stay.", { floor: floor.name }))) return;
    api.removeFloor(floor.id).then(() => (reload(), navigate({ page: "floors" }, true)), (x) => setErr(errText(x, t("Could not remove the floor."))));
  };
  return (
    <div className="fl-panel">
      <h3>{t("Floor settings")}</h3>
      <form className="fl-form" onSubmit={save}>
        <label className="field">
          <span className="field-label">{t("Name")}</span>
          <input value={name} onChange={(e) => setName(e.target.value)} maxLength={80} />
        </label>
        <div className="row">
          <label className="field">
            <span className="field-label">{t("Width (m)")}</span>
            <input inputMode="decimal" value={w} onChange={(e) => setW(e.target.value)} />
          </label>
          <label className="field">
            <span className="field-label">{t("Depth (m)")}</span>
            <input inputMode="decimal" value={h} onChange={(e) => setH(e.target.value)} />
          </label>
        </div>
        <div className="form-actions">
          <button type="submit" className="primary">
            {t("Done")}
          </button>
          <SaveStatus state={saver.state} error={saver.error} />
          {saver.invalid && <span className="warn-text small">{t("Not saved until it has a name and a width and depth above 0.")}</span>}
        </div>
      </form>
      <h4>{t("Plan image")}</h4>
      <p className="muted small">
        {rich("A PNG, JPEG or WebP of the floor plan (up to 10 MB), stretched over the whole floor; the depth follows the image. Then use {scale} on a wall you know the length of.", {
          scale: <button className="linklike small" onClick={onScale}>{t("Set scale")}</button>,
        })}
      </p>
      <input type="file" accept="image/png,image/jpeg,image/webp,image/gif" disabled={busy} onChange={(e) => upload(takeFiles(e.target)[0])} />
      {floor.image_sha && (
        <button className="linklike small" onClick={() => api.removeFloorImage(floor.id).then(reload, (x) => setErr(errText(x, tc("floor plan", "Could not remove it."))))}>
          {t("Remove the image")}
        </button>
      )}
      <h4>{t("Remove")}</h4>
      <button className="danger" onClick={remove}>
        {t("Remove this floor")}
      </button>
      {err && <p className="error">{err}</p>}
    </div>
  );
}

function WallPanel({ wall, rep, onChange, onRemove }: { wall: Drawing["walls"][number]; rep: FloorsReport; onChange: (m: WallMaterial) => void; onRemove: () => void }) {
  return (
    <div className="fl-panel">
      <h3>{t("Wall")}</h3>
      <p className="muted small">{t("{length} long", { length: m(Math.hypot(wall.x2 - wall.x1, wall.y2 - wall.y1)) })}</p>
      <label className="field">
        <span className="field-label">{t("Material")}</span>
        <select value={wall.material} onChange={(e) => onChange(e.target.value as WallMaterial)}>
          {rep.materials.map((x) => (
            <option key={x} value={x}>
              {materialName[x] ?? x}
            </option>
          ))}
        </select>
      </label>
      <p className="muted small">
        {t("Takes {low} dB at 2.4 GHz, {mid} dB at 5 GHz, {high} dB at 6 GHz off the estimate.", {
          low: rep.wall_loss_db[wall.material]["2.4"], mid: rep.wall_loss_db[wall.material]["5"], high: rep.wall_loss_db[wall.material]["6"],
        })}
      </p>
      <button className="danger" onClick={onRemove}>
        {t("Remove wall")}
      </button>
    </div>
  );
}

/** A room's name, saved a moment after typing stops (decision 0075). */
function RoomPanel({ name, onRename, onRemove }: { name: string; onRename: (n: string) => void; onRemove: () => void }) {
  const [v, setV] = useState(name);
  const saver = useSavedValue(v.trim(), async (n) => onRename(n), { delay: 900, valid: (n) => n !== "" });
  return (
    <div className="fl-panel">
      <h3>{t("Room")}</h3>
      <form
        className="fl-form"
        onSubmit={(e) => {
          e.preventDefault();
          void saver.flush();
        }}
      >
        <label className="field">
          <span className="field-label">{t("Name")}</span>
          <input value={v} maxLength={60} onChange={(e) => setV(e.target.value)} />
        </label>
        <div className="form-actions">
          <SaveStatus state={saver.state} error={saver.error} />
          <span className="spacer" />
          <button type="button" className="danger" onClick={onRemove}>
            {t("Remove room")}
          </button>
        </div>
      </form>
    </div>
  );
}

// --- placing -----------------------------------------------------------------

function PlacePanel({
  floor,
  rep,
  devices,
  racks,
  placing,
  onPick,
}: {
  floor: Floor;
  rep: FloorsReport;
  devices: DeviceDTO[];
  racks: Rack[];
  placing: FloorItemInput | null;
  onPick: (it: FloorItemInput | null) => void;
}) {
  const placed = useMemo(() => {
    const s = new Set<string>();
    for (const f of rep.floors) for (const it of f.items) if (it.device_id) s.add(it.device_id);
    return s;
  }, [rep.floors]);
  const placedRacks = useMemo(() => new Set(rep.floors.flatMap((f) => f.items.map((i) => i.rack_id ?? 0))), [rep.floors]);
  const placedPanels = useMemo(() => new Set(rep.floors.flatMap((f) => f.items.map((i) => i.rack_item_id ?? 0))), [rep.floors]);
  const [q, setQ] = useState("");
  const [jack, setJack] = useState({ label: "", ports: "1" });
  const [other, setOther] = useState({ label: "", icon: "other" });
  const base = { floor_id: floor.id, x: 0, y: 0 };
  const order: Record<string, number> = { ap: 0, switch: 1, router: 2, server: 3, nas: 4, unmanaged: 5, other: 6, client: 7 };
  const list = devices
    .filter((d) => !d.parent_id && !placed.has(d.id) && d.present !== false)
    .filter((d) => !q || `${d.name} ${d.vendor ?? ""} ${d.model ?? ""} ${d.mgmt_ip ?? ""}`.toLowerCase().includes(q.toLowerCase()))
    .sort((a, b) => (order[a.kind] ?? 9) - (order[b.kind] ?? 9) || a.name.localeCompare(b.name))
    .slice(0, 60);
  const picked = (it: FloorItemInput) => placing && placing.kind === it.kind && placing.device_id === it.device_id && placing.rack_id === it.rack_id;
  return (
    <div className="fl-panel">
      <h3>{t("Place on {floor}", { floor: floor.name })}</h3>
      {placing && <p className="fl-placing small">{t("Now click on the plan where it is. Esc to cancel.")}</p>}
      <h4>{t("Wall jack")}</h4>
      <form
        className="row"
        onSubmit={(e) => {
          e.preventDefault();
          onPick({ ...base, kind: "jack", label: jack.label.trim(), ports: Number(jack.ports) || 1 });
        }}
      >
        <input placeholder={t("office 2")} value={jack.label} maxLength={80} required onChange={(e) => setJack({ ...jack, label: e.target.value })} />
        <select value={jack.ports} onChange={(e) => setJack({ ...jack, ports: e.target.value })} title={t("Ports")}>
          {[1, 2, 3, 4, 6, 8, 12, 24].map((n) => (
            <option key={n} value={n}>
              {tn(n, "{n} port", "{n} ports")}
            </option>
          ))}
        </select>
        <button type="submit">{tc("floor plan", "Place")}</button>
      </form>
      <h4>{t("A device")}</h4>
      <input className="wide" placeholder={t("Search devices")} value={q} onChange={(e) => setQ(e.target.value)} />
      <ul className="fl-pick">
        {list.map((d) => {
          const it = { ...base, kind: "device" as const, device_id: d.id };
          return (
            <li key={d.id}>
              <button className={picked(it) ? "sel" : ""} onClick={() => onPick(it)}>
                <span className={`dot ${d.status === "up" ? "dot-up" : "dot-down"}`} /> {d.name}
                <span className="muted small"> {kindLabel[d.kind] ?? d.kind}</span>
              </button>
            </li>
          );
        })}
        {list.length === 0 && <li className="muted small">{t("Every device is placed (or none match).")}</li>}
      </ul>
      {racks.length > 0 && (
        <>
          <h4>{t("A rack or patch panel")}</h4>
          <ul className="fl-pick">
            {racks
              .filter((r) => !placedRacks.has(r.id))
              .map((r) => {
                const it = { ...base, kind: "rack" as const, rack_id: r.id };
                return (
                  <li key={`r${r.id}`}>
                    <button className={picked(it) ? "sel" : ""} onClick={() => onPick(it)}>
                      {r.name} <span className="muted small">{isDin(r) ? rails(r.units) : isBox(r) ? tn(r.units, "media box, {n} hole", "media box, {n} holes") : t("{n}U rack", { n: r.units })}</span>
                    </button>
                  </li>
                );
              })}
            {racks.flatMap((r) =>
              r.items
                .filter((i) => i.kind === "patch" && !placedPanels.has(i.id))
                .map((i) => {
                  const it = { ...base, kind: "panel" as const, rack_item_id: i.id };
                  return (
                    <li key={`p${i.id}`}>
                      <button className={placing?.rack_item_id === i.id ? "sel" : ""} onClick={() => onPick(it)}>
                        {panelName(i, i.label || i.model || t("Patch panel"))} <span className="muted small">{t("in {rack} (if it's somewhere else)", { rack: r.name })}</span>
                      </button>
                    </li>
                  );
                }),
            )}
          </ul>
        </>
      )}
      <h4>{t("Something else")}</h4>
      <form
        className="row"
        onSubmit={(e) => {
          e.preventDefault();
          onPick({ ...base, kind: "other", label: other.label.trim(), icon: other.icon });
        }}
      >
        <input placeholder={t("smoke detector")} value={other.label} maxLength={80} required onChange={(e) => setOther({ ...other, label: e.target.value })} />
        <select value={other.icon} onChange={(e) => setOther({ ...other, icon: e.target.value })}>
          {rep.icons
            .filter((i) => i)
            .map((i) => (
              <option key={i} value={i}>
                {iconName[i] ?? i}
              </option>
            ))}
        </select>
        <button type="submit">{tc("floor plan", "Place")}</button>
      </form>
    </div>
  );
}

// --- what's selected -----------------------------------------------------------

interface ItemPanelProps {
  item: FloorItem;
  rep: FloorsReport;
  floor: Floor;
  devs: Map<string, DeviceDTO>;
  racks: Rack[];
  rooms: HomeRoom[];
  rackItems: Map<number, RackItem>;
  rackMap: Map<number, Rack>;
  traces: Map<string, Trace>;
  ap?: APCoverage;
  reload: () => void;
  onRemove: () => void;
}

function ItemPanel(p: ItemPanelProps) {
  const { item, devs } = p;
  const edits = useCanEdit();
  const d = item.device_id ? devs.get(item.device_id) : undefined;
  const title = itemTitle(item, devs, p.rackMap, p.rackItems);
  return (
    <div className="fl-panel">
      <h3>
        {d && <span className={`dot ${d.status === "up" ? "dot-up" : "dot-down"}`} />} {title}
      </h3>
      <p className="muted small">
        {item.kind === "jack" ? tn(item.ports ?? 1, "Wall jack · {n} port", "Wall jack · {n} ports")
          : item.kind === "rack" ? t("Rack") : item.kind === "panel" ? t("Patch panel")
          : d ? (kindLabel[d.kind] ?? d.kind) : (iconName[item.icon ?? ""] ?? item.icon ?? "")}
        {d?.mgmt_ip && ` · ${d.mgmt_ip}`} · {t("at {x}, {y}", { x: m(item.x), y: m(item.y) })}
      </p>
      {d && (
        <p>
          <a href={href({ page: "device", id: d.id })}>{t("Open the device page")}</a>
        </p>
      )}
      {item.kind === "rack" && (
        <p>
          <a href={href({ page: "racks", rack: item.rack_id })}>{t("Open the rack")}</a>
        </p>
      )}
      {item.kind === "jack" && <JackPanel {...p} />}
      {p.ap && <APPanel ap={p.ap} rep={p.rep} />}
      <ClientSignalNote {...p} />
      {edits && (item.kind === "other" || item.kind === "jack") && <RelabelForm key={item.id} item={item} maxPorts={p.rep.max_ports} reload={p.reload} />}
      {edits && (
        <button className="danger" onClick={p.onRemove}>
          {t("Remove from the plan")}
        </button>
      )}
    </div>
  );
}

/** A placed item's label (and a jack's ports), saved a moment after typing stops (decision 0075). */
function RelabelForm({ item, maxPorts, reload }: { item: FloorItem; maxPorts: number; reload: () => void }) {
  const [label, setLabel] = useState(item.label ?? "");
  const [ports, setPorts] = useState(String(item.ports ?? 1));
  const itemRef = useRef(item);
  itemRef.current = item;
  const saver = useSavedValue(
    { label: label.trim(), ports: item.kind === "jack" ? Number(ports) : undefined },
    async (v) => {
      const { jack_ports: _jp, id: _id, ...rest } = itemRef.current;
      await api.editPlaced(itemRef.current.id, { ...rest, ...v });
      reload();
    },
    { delay: 900, valid: (v) => v.ports === undefined || (Number.isInteger(v.ports) && v.ports >= 1 && v.ports <= maxPorts) },
  );
  return (
    <form
      className="fl-form"
      onSubmit={(e) => {
        e.preventDefault();
        void saver.flush();
      }}
    >
      <div className="row">
        <label className="field">
          <span className="field-label">{t("Label")}</span>
          <input value={label} maxLength={80} onChange={(e) => setLabel(e.target.value)} />
        </label>
        {item.kind === "jack" && (
          <label className="field">
            <span className="field-label">{t("Ports")}</span>
            <input inputMode="numeric" value={ports} onChange={(e) => setPorts(e.target.value)} style={{ width: "4em" }} />
          </label>
        )}
        <SaveStatus state={saver.state} error={saver.error} />
      </div>
      {saver.invalid && <p className="warn-text small">{t("Not saved until the ports are a whole number from 1 to {max}.", { max: maxPorts })}</p>}
    </form>
  );
}

function JackPanel(p: ItemPanelProps) {
  return (
    <div className="fl-jack">
      {(p.item.jack_ports ?? []).map((jp) => (
        <JackPortCard key={jp.port} {...p} jp={jp} trace={p.traces.get(`${p.item.id}/${jp.port}`)} />
      ))}
    </div>
  );
}

function JackPortCard(p: ItemPanelProps & { jp: JackPort; trace?: Trace }) {
  const { item, jp, trace, racks, rooms, rackItems, devs } = p;
  const edits = useCanEdit();
  const [editing, setEditing] = useState(!jp.cable_id && !jp.device_id);
  const [to, setTo] = useState<"rack" | "device">(jp.device_id ? "device" : "rack");
  const [rackItem, setRackItem] = useState<number>(jp.rack_item ?? 0);
  const patch = jackPatch(jp, p.rackMap, rackItems);
  const [rackPort, setRackPort] = useState(jp.rack_port ?? "");
  const [dev, setDev] = useState(jp.device_id ?? "");
  const [iface, setIface] = useState(jp.iface ?? "");
  const [label, setLabel] = useState(jp.label ?? "");
  const [live, setLive] = useState<Ports | undefined>();
  const [err, setErr] = useState("");
  const liveDev = to === "rack" ? rackItems.get(rackItem)?.device_id : dev;
  useEffect(() => {
    setLive(undefined);
    if (!liveDev) return;
    let alive = true;
    api.ports(liveDev).then((r) => alive && setLive(r), () => undefined);
    return () => {
      alive = false;
    };
  }, [liveDev]);
  const { lib } = useGear();
  const it = to === "rack" ? rackItems.get(rackItem) : undefined;
  const exact = !!it && (it.kind === "patch" ? !!it.panel_id : !!gearOf(it, live, lib)); // its ports are picked by name, never typed
  const options = to === "rack" ? rackPorts(rackItems.get(rackItem), live) : (live?.ports ?? []).filter((x) => x.physical).map((x) => ({ key: x.name, text: x.label ? `${x.name} (${x.label})` : x.name }));
  // Where a cable goes is saved when the form is left (a click elsewhere, Done, another item), not while a port
  // name is half typed (decision 0075).
  const wire: JackWire =
    to === "rack" ? { label, rack_item: rackItem || undefined, rack_port: rackItem ? rackPort.trim() : undefined } : { label, device_id: dev || undefined, iface: dev ? iface.trim() : undefined };
  const reloadRef = useRef(p.reload);
  reloadRef.current = p.reload;
  const saver = useSavedValue(
    wire,
    async (w) => {
      await api.wireJack(item.id, jp.port, w);
      setErr("");
      reloadRef.current();
    },
    { delay: -1, valid: (w) => !w.rack_item || !!w.rack_port },
  );
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    void saver.flush().then(() => saver.state !== "error" && !saver.invalid && setEditing(false));
  };
  const leave = (e: React.FocusEvent<HTMLFormElement>) => {
    if (!e.currentTarget.contains(e.relatedTarget as Node | null)) void saver.flush();
  };
  const sortedItems = holders(racks, rooms).flatMap((h) =>
    [...h.items].sort((a, b) => (a.kind === "patch" ? 0 : 1) - (b.kind === "patch" ? 0 : 1) || b.position - a.position).map((it) => ({ h, it })),
  );
  const devList = [...devs.values()].filter((d) => !d.parent_id && d.kind !== "client").sort((a, b) => a.name.localeCompare(b.name));
  const name = item.ports && item.ports > 1 ? t("Port {n}", { n: jp.port }) : t("The cable");

  return (
    <section className="fl-port">
      <h4>
        {item.ports && item.ports > 1 ? t("Port {n}", { n: jp.port }) : t("Cable")}
        {jp.label && <span className="muted small"> · {jp.label}</span>}
        {patch && <> · <a href={href({ page: "racks", item: jp.rack_item })}>{patch}</a></>}
      </h4>
      {trace && <TraceView trace={trace} />}
      {!edits ? null : !editing ? (
        <button className="linklike small" onClick={() => setEditing(true)}>
          {jp.cable_id || jp.device_id ? t("Change where it goes") : t("Say where it goes")}
        </button>
      ) : (
        <form className="fl-form" onSubmit={submit} onBlur={leave}>
          <div className="seg small">
            <button type="button" aria-pressed={to === "rack"} onClick={() => setTo("rack")} disabled={sortedItems.length === 0}>
              {rooms.length ? t("To hardware in a rack or a room") : t("Into a rack")}
            </button>
            <button type="button" aria-pressed={to === "device"} onClick={() => setTo("device")}>
              {t("Straight to a device")}
            </button>
          </div>
          {to === "rack" ? (
            <>
              <label className="field">
                <span className="field-label">{t("{name} runs to", { name })}</span>
                <select value={rackItem} onChange={(e) => (setRackItem(Number(e.target.value)), setRackPort(""))}>
                  <option value={0}>{t("— not wired —")}</option>
                  {sortedItems.map(({ h, it }) => (
                    <option key={it.id} value={it.id}>
                      {h.name} {h.rack ? spot(h.rack, it.position, 1) : it.spot} · {rackItemName(it, devs)}
                    </option>
                  ))}
                </select>
              </label>
              {rackItem > 0 && (
                <label className="field">
                  <span className="field-label">{t("Port")}</span>
                  {exact ? (
                    <select value={rackPort} onChange={(e) => setRackPort(e.target.value)} required>
                      {!options.some((o) => o.key === rackPort) && <option value={rackPort}>{rackPort || t("Choose…")}</option>}
                      {options.map((o) => (
                        <option key={o.key} value={o.key}>
                          {o.text}
                        </option>
                      ))}
                    </select>
                  ) : (
                  <input list={`fl-ports-${item.id}-${jp.port}`} value={rackPort} onChange={(e) => setRackPort(e.target.value)} placeholder={rackItems.get(rackItem)?.kind === "patch" ? t("r7 (back 7)") : t("port")} required />
                  )}
                  <datalist id={`fl-ports-${item.id}-${jp.port}`}>
                    {options.map((o) => (
                      <option key={o.key} value={o.key}>
                        {o.text}
                      </option>
                    ))}
                  </datalist>
                </label>
              )}
              {racks.length > 0 && rackItems.get(rackItem)?.kind === "patch" && (
                <p className="muted small">{it?.panel_id ? t("Choose a port on the back of the panel. Connect its front to the switch on the Racks page.") : t("An in-wall run usually ends on the panel's back (r1, r2…). Its front is cabled to the switch on the Racks page.")}</p>
              )}
            </>
          ) : (
            <>
              <label className="field">
                <span className="field-label">{t("{name} goes to", { name })}</span>
                <select value={dev} onChange={(e) => (setDev(e.target.value), setIface(""))}>
                  <option value="">{t("— not wired —")}</option>
                  {devList.map((d) => (
                    <option key={d.id} value={d.id}>
                      {d.name}
                    </option>
                  ))}
                </select>
              </label>
              {dev && (
                <label className="field">
                  <span className="field-label">{t("Port")}</span>
                  <input list={`fl-if-${item.id}-${jp.port}`} value={iface} onChange={(e) => setIface(e.target.value)} />
                  <datalist id={`fl-if-${item.id}-${jp.port}`}>
                    {options.map((o) => (
                      <option key={o.key} value={o.key}>
                        {o.text}
                      </option>
                    ))}
                  </datalist>
                </label>
              )}
            </>
          )}
          <label className="field">
            <span className="field-label">{t("Port label (optional)")}</span>
            <input value={label} maxLength={80} onChange={(e) => setLabel(e.target.value)} placeholder={t("data, phone, AP")} />
          </label>
          <div className="form-actions">
            <button type="submit" className="primary">
              {t("Done")}
            </button>
            <SaveStatus state={saver.state} error={saver.error} />
            {saver.invalid && <span className="warn-text small">{t("Not saved until it has a port.")}</span>}
          </div>
          {err && <p className="error">{err}</p>}
        </form>
      )}
    </section>
  );
}

// Standard trace messages from internal/floorplan/trace.go. Leave names and unknown text alone.
const traceProblems = new Map([
  ["not wired: say where its cable goes", t("not wired: say where its cable goes")],
  ["its in-wall cable is gone", t("its in-wall cable is gone")],
  ["the rack item it ends on is gone", t("the rack item it ends on is gone")],
  ["the cables go round in a loop", t("the cables go round in a loop")],
  ["too many patch panels in a row", t("too many patch panels in a row")],
]);
const panelSide = (side: string) => side === "front" ? tc("patch panel", "front") : tc("patch panel", "back");

function traceProblem(text: string): string {
  const unlinked = /^(.+) isn't linked to a device, so its port's state isn't known$/.exec(text);
  if (unlinked) return t("{item} isn't linked to a device, so its port's state isn't known", { item: unlinked[1]! });
  const loose = /^nothing is plugged into (.+)'s (front|back) port ([A-Z]{0,2}\d+)$/.exec(text);
  if (loose) return t("nothing is plugged into {item}'s {side} port {port}", { item: loose[1]!, side: panelSide(loose[2]!), port: loose[3]! });
  const exit = /^the cable leaves the rack again \((.+)\)$/.exec(text);
  return exit ? t("the cable leaves the rack again ({exit})", { exit: exit[1]! }) : (traceProblems.get(text) ?? text);
}

function hopText(h: Trace["hops"][number], trace: Trace): string {
  if (h.kind === "jack" && h.text === `Wall jack ${trace.jack} (${trace.floor})`) return t("Wall jack {jack} ({floor})", { jack: trace.jack, floor: trace.floor });
  if (h.kind === "run" && h.text === "In-wall cable") return t("In-wall cable");
  if (h.kind === "panel") {
    const m = /^(.+) port ([A-Z]{0,2}\d+) \((front|back)\)$/.exec(h.text);
    if (m) return t("{panel} port {port} ({side})", { panel: m[1]!, port: m[2]!, side: panelSide(m[3]!) });
  }
  if (h.kind === "cord") {
    const exit = /^Cable out of the rack to (.+)$/.exec(h.text);
    if (exit) return t("Cable out of the rack to {exit}", { exit: exit[1]! });
    const prefix = h.color ? `Patch cord (${h.color})` : "Patch cord";
    if (h.text === prefix || h.text.startsWith(prefix + " ")) {
      const color = h.color ? ` (${colorNames[h.color] ?? h.color})` : "";
      return t("Patch cord") + color + h.text.slice(prefix.length);
    }
  }
  return h.text;
}

export function TraceView({ trace }: { trace: Trace }) {
  const e = trace.end;
  return (
    <div className="fl-trace-view">
      <ol className="fl-hops">
        {trace.hops.map((h, i) => (
          <li key={i} className={`hop-${h.kind}`}>
            {h.color && <span className="fl-cord" style={{ background: cableHex[h.color] }} />}
            {h.kind === "port" && h.device_id ? (
              <a href={href({ page: "device", id: h.device_id, port: h.iface || undefined })}>{hopText(h, trace)}</a>
            ) : h.kind === "panel" || (h.kind === "port" && h.rack_id) ? (
              <a href={href(h.kind === "panel" && h.item_id ? { page: "racks", item: h.item_id } : { page: "racks", rack: h.rack_id })}>{hopText(h, trace)}</a>
            ) : (
              hopText(h, trace)
            )}
          </li>
        ))}
      </ol>
      {e && e.device_id && (
        <p className="small">
          <span className={`dot ${e.up ? "dot-up" : "dot-down"}`} /> {e.known ? (e.up ? (e.speed_mbps ? t("up at {speed}", { speed: e.speed_mbps >= 1000 ? `${e.speed_mbps / 1000} G` : `${e.speed_mbps} M` }) : tc("status", "up")) : tc("status", "down")) : t("port not reported by the device")}
          {e.poe_watts ? ` · PoE ${e.poe_watts} W` : ""}
          {e.peers.length > 0 && (
            <>
              {" · "}{t("plugged in now:")}{" "}
              {e.peers.map((pe, i) => (
                <span key={pe.device_id}>
                  {i > 0 && ", "}
                  <a href={href({ page: "device", id: pe.device_id })}>{pe.name}</a>
                </span>
              ))}
            </>
          )}
          {e.known && e.peers.length === 0 && <> · {t("nothing seen on it")}</>}
        </p>
      )}
      {trace.problem && <p className="small warn-text">{traceProblem(trace.problem)}</p>}
    </div>
  );
}

function APPanel({ ap, rep }: { ap: APCoverage; rep: FloorsReport }) {
  return (
    <div className="fl-ap">
      <h4>{t("Radios")}</h4>
      <table className="tbl small">
        <thead>
          <tr>
            <th>{t("Band")}</th>
            <th>{t("Channel")}</th>
            <th className="num">{tc("radio", "Power")}</th>
            <th className="num">{t("Clients")}</th>
            <th className="num">{t("Reach*")}</th>
          </tr>
        </thead>
        <tbody>
          {ap.radios.map((r) => (
            <tr key={r.band}>
              <td>{bandName[r.band]}</td>
              <td>
                {r.channel ?? t("auto")}
                {r.width_mhz ? ` · ${r.width_mhz} MHz` : ""}
              </td>
              <td className="num">
                {r.tx_dbm} dBm{r.assumed ? ` (${t("assumed")})` : ""}
              </td>
              <td className="num">{r.clients}</td>
              <td className="num">{m(r.reach_m)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="muted small">{t("* how far \"{quality}\" reaches in open space, before walls.", { quality: qualityText(rep.levels[2]?.name) })}</p>
      <h4>{t("Clients, weakest first")}</h4>
      {ap.clients.length === 0 ? (
        <p className="muted small">{t("No clients now.")}</p>
      ) : (
        <ul className="fl-list">
          {ap.clients.slice(0, 30).map((c) => (
            <li key={c.mac}>
              <span className={`fl-sig-chip l${levelOf(c.signal_dbm, rep.levels)}`}>{c.signal_dbm}</span>{" "}
              {c.device_id ? <a href={href({ page: "device", id: c.device_id })}>{c.name}</a> : c.name}
              <span className="muted small">
                {" "}
                {c.band ? bandName[c.band] : ""}
                {c.placed ? ` · ${t("placed")}` : ""}
              </span>
            </li>
          ))}
        </ul>
      )}
      <p className="muted small">{t("Signal is how well the access point hears each client (dBm). Placing clients on the plan calibrates the estimate.")}</p>
    </div>
  );
}

function ClientSignalNote({ item, rep, floor }: ItemPanelProps) {
  const cov = rep.coverage.find((c) => c.floor_id === floor.id);
  const s = cov?.clients.find((c) => c.item_id === item.id);
  if (!s) return null;
  return (
    <div className="fl-ap">
      <h4>{t("Wi-Fi")}</h4>
      <p className="small">
        {rich("On {ap} ({band}), heard at {signal}", {
          ap: <strong>{s.ap_name}</strong>, band: bandName[s.band], signal: <strong>{s.signal_dbm} dBm</strong>,
        })}
        {s.dist_m !== undefined && ` · ${t("{distance} away", { distance: m(s.dist_m) })}`}
        {s.walls_db ? ` ${t("through {loss} dB of walls", { loss: s.walls_db })}` : ""}.
      </p>
      {s.expected_dbm !== undefined ? (
        <p className="muted small">
          {t("The estimate expects {expected} dBm here ({error} dB off).", {
            expected: s.expected_dbm, error: Math.abs(Math.round((s.expected_dbm - s.signal_dbm) * 10) / 10),
          })}
        </p>
      ) : (
        <p className="muted small">{t("Place its access point on this floor to use it for the estimate.")}</p>
      )}
    </div>
  );
}
