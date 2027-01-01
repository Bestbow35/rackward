import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, type DeviceDetail, type Ports, type RackItem, type TopoNode } from "./api";
import { bmcKind } from "./bmc";
import { holders, placeOf } from "./rooms";
import { planFor } from "./faces/catalogue";
import { Artwork } from "./faces/SocketArt";
import { socketMap } from "./gear";
import { chassisSize } from "./DetailedChassis";
import { GearFace, sideRows, sideWidth } from "./GearFace";
import { gearOf, isGear, useGear, wantGear, type GearLibrary } from "./gear";
import { kindForDevice, matchPreset, presetFor, type Preset } from "./hardware";
import { tr } from "./i18n";
import { RackBack, RackFace, type FaceProps } from "./RackFace";
import "./HardwareViews.css";

type View = "front" | "rear" | "side" | "ports";
const viewLabels = () => ({ front: tr("Front"), rear: tr("Rear"), side: tr("Side"), ports: tr("Network ports") });

// Reuse the device page's placement lookup. A late reply cannot supply the next device's artwork.
export function usePlacement(id?: string) {
  const [mount, setMount] = useState<{ item: RackItem; where: string; room: boolean }>();
  useEffect(() => {
    if (!id) return;
    let current = true;
    api.racks().then(({ racks, rooms }) => {
      if (!current) return;
      for (const h of holders(racks, rooms ?? [])) {
        const item = h.items.find((it) => it.device_id === id);
        if (item) return setMount({ item, where: placeOf(h, item), room: !!h.room });
      }
      setMount(undefined);
    }, () => current && setMount(undefined));
    return () => { current = false; };
  }, [id]);
  return id && mount?.item.device_id === id ? mount : undefined;
}

type Drawing = Pick<FaceProps, "item" | "preset" | "node" | "live" | "mgmt" | "ups">;

export function deviceDrawing(device: DeviceDetail, live: Ports | undefined, mount: RackItem | undefined, lib: GearLibrary): Drawing | undefined {
  if (device.guest_kind || device.bmc_of || (live && live.device_id !== device.id)) return;
  const fp = live?.faceplate;
  // A hand-positioned layout has priority, even when the API still reports a gear ID.
  if (fp?.override?.layout) return;
  const placed = mount?.device_id === device.id ? mount : undefined;
  const gear = fp?.gear || placed?.gear;
  const exact = gearOf({ gear, parts: placed?.parts }, live, lib);
  if (gear && !exact) return; // still loading, unavailable or removed from the library
  const match = matchPreset([device.vendor, device.model, device.model_name].filter(Boolean).join(" "));
  const kind = exact?.kind ?? placed?.kind ?? match?.kind ?? kindForDevice(device.kind);
  const height = exact?.height ?? placed?.height ?? match?.height ?? (fp?.height_u || (kind === "server" || kind === "storage" ? 2 : 1));
  if (!exact && !placed && !match && !["server", "storage", "router", "switch"].includes(kind)) return;
  if (!exact && !placed && !match && (kind === "router" || kind === "switch") && !fp?.groups.length) return;
  const preset = exact ?? (!placed?.preset && match?.kind === kind && match.height === height ? match : presetFor(kind, placed?.preset, height));
  const item: RackItem = {
    rack_id: 0, position: 1, ...placed, model: placed?.model || device.model || device.model_name,
    id: 0, device_id: device.id, height, gear, kind,
  };
  const node: TopoNode = { ...device, position: null, health: device.health_badge, ports: live?.ports.length ?? 0, guests: undefined };
  const ctl = device.bmc;
  const mgmt = ctl && { kind: bmcKind(preset.vendor, item.model, device.vendor, ctl.vendor), name: ctl.name, on: ctl.status === "up" };
  return { item, preset, node, live, mgmt };
}

interface Actions {
  children?: ReactNode; // the existing interactive network panel, including unplaced ports
  selected?: string | null;
  onSelect?: (name: string) => void;
}

export function DeviceHardware({ device, mount, live, children, ...actions }: Actions & {
  device: DeviceDetail; mount?: RackItem; live?: Ports;
}) {
  const { lib } = useGear();
  const id = live?.faceplate?.gear || mount?.gear;
  useEffect(() => {
    if (id?.startsWith("nb/")) void wantGear([id], api.gearFromNetBox).catch(() => undefined);
  }, [id]);
  const drawing = deviceDrawing(device, live, mount, lib);
  if (!drawing) return children;
  return <HardwareViews key={device.id + drawing.preset.id} {...drawing} {...actions}>{children}</HardwareViews>;
}

export function modelViews(preset: Preset, special: boolean): View[] {
  const views: View[] = [];
  if (isGear(preset)) {
    const { front, rear, side } = preset.faces;
    if (front || planFor(preset, "front") || (preset.look.t === "server" && preset.look.bays) || preset.look.t === "shelf") views.push("front");
    if (rear || preset.kind === "patch") views.push("rear");
    if (side) views.push("side");
  } else {
    views.push("front");
    if (special || ["server", "blade", "pc", "patch", "ups"].includes(preset.look.t)) views.push("rear");
  }
  return views;
}

// One face at a time in the inspector, side panel and device page. Standalone
// drawings use item 0, never registering themselves as cable targets.
export function HardwareViews({ children, selected, onSelect, ...drawing }: Drawing & Actions) {
  const { preset, live } = drawing;
  const { lib } = useGear();
  const ref = useRef<HTMLDivElement>(null);
  const [available, setAvailable] = useState(600);
  const [choice, setChoice] = useState<View>();
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => setAvailable(el.clientWidth);
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    measure();
    return () => ro.disconnect();
  }, []);
  const item = { ...drawing.item, id: 0 };
  const mgmt = drawing.mgmt ?? { kind: bmcKind(preset.vendor, item.model, item.preset, drawing.node?.vendor), on: false };
  const base = { ...drawing, item, mgmt, narrow: preset.width === 10 };
  const special = chassisSize({ ...base, widthPx: available, heightPx: 90 });
  const labels = viewLabels();
  const views = modelViews(preset, !!special);
  if (children) views.push("ports");
  const key = selected && socketMap(live).socket.get(selected);
  const linked = key && isGear(preset) ? views.find(v => v !== "ports" && preset.faces[v]?.lines.some(line => line.some(b => b.ports.some(s => s.key === key)))) : undefined;
  const view = choice && views.includes(choice) ? choice : linked ?? views[0];
  if (!view) return children;
  const gear = isGear(preset) ? preset : undefined;
  const side = view !== "ports" ? gear?.faces[view] : undefined;
  const plan = gear && view !== "ports" ? planFor(gear, view, false, base) : undefined;
  const mm = gear?.gear.mm;
  const ratio = plan ? plan.h / plan.w : special ? special.height / special.width : mm && mm[2] && mm[view === "side" ? 1 : 0]
    ? mm[2] / mm[view === "side" ? 1 : 0] : Math.max(1, item.height) * 1.75 / (preset.width || 19);
  // Narrow towers and wall units need a legible socket bank. Their enclosure
  // is represented horizontally here, without the ears of a rack-mounted unit.
  const standalone = gear && !gear.gear.mount.startsWith("rack");
  const socketsOnly = view === "side" || (standalone && !special &&
    !(view === "front" && preset.look.t === "server" && preset.look.bays));
  const widthPx = plan ? Math.max(1, Math.min(available, 920, (available < 530 ? 330 : 480) / ratio)) : Math.max(1, Math.min(available, 920, Math.max(socketsOnly ? 260 : 1, Math.floor(280 / ratio))));
  const heightPx = plan ? widthPx * ratio : Math.max(special ? 1 : 44, Math.min(280, Math.round(widthPx * ratio)), side ? sideRows(side) * 18 : 0);
  // Keep the entire dense socket bank reachable even in a narrow side panel.
  const share = socketsOnly ? 1 : base.narrow ? 0.6 : 0.68;
  const canvas = side && !special && !plan ? Math.max(widthPx, Math.ceil((sideWidth(side) * 8 + 24) / share)) : widthPx;
  const onPort = onSelect ? (_: string, iface?: string) => { if (iface) onSelect(iface); } : undefined;
  const props: FaceProps = { ...base, widthPx: canvas, heightPx, selected: selected ?? undefined, onPort };
  const approx = side ? !side.checked : !gear && !chassisSize(props, view === "rear");
  return (
    <div className="hardware-views" ref={ref}>
      <div className="hardware-tabs">
        {views.length > 1 && <div className="seg">
          {views.map((v) => <button type="button" key={v} aria-pressed={view === v} onClick={() => setChoice(v)}>{labels[v]}</button>)}
        </div>}
        {view !== "ports" && approx && <span className="muted small">{tr("approximate")}</span>}
      </div>
      {view === "ports" ? children : (
        <div className="hardware-preview" style={{ width: widthPx, height: heightPx }}>
          <div className="hardware-face" style={{ width: canvas }}>
            {plan && gear ? <Artwork plan={plan} preset={gear} live={live} selected={props.selected} onPort={onPort} /> : socketsOnly && side && gear ? (
              <span className="hw t-switch s-generic">
                <GearFace gear={gear.gear} side={side} lib={lib} parts={gear.parts} live={live} itemId={0} w={canvas} h={heightPx} selected={props.selected} onPort={onPort} />
              </span>
            ) : view === "rear" ? <RackBack {...props} /> : <RackFace {...props} />}
          </div>
        </div>
      )}
    </div>
  );
}
