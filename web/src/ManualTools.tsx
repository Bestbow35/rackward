// Devices and cables added by hand, and suggested unmanaged switches (M8,
// decision 0017). Discovery never changes or removes what is added here.
import { useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { api, manualKinds, retypeKinds, type DeviceDetail, type DeviceDTO, type DeviceKind, type ManualDeviceInput, type SuggestionDTO, type TopoNode } from "./api";
import { gearLibrary, gearName, isNetwork, sockets, type Gear } from "./gear";
import { deviceKindOf, isDevice, PickStep } from "./GearPicker";
import { t, tc, tn } from "./i18n";
import { rich } from "./rich";
import { APPick, WifiForm, useDevices } from "./WifiForm";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";
import { forAdmins } from "./role";

const kindLabel: Record<string, string> = {
  unmanaged: t("unmanaged switch"),
  switch: t("switch"),
  router: t("router"),
  ap: t("access point"),
  server: t("server"),
  nas: "NAS",
  client: t("client"),
  other: tc("device", "other"),
};

export function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [onClose]);
  return (
    <div className="modal-back" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal card" role="dialog" aria-modal="true" aria-label={title}>
        <button className="close" onClick={onClose} aria-label={t("Close")}>
          ×
        </button>
        <h3>{title}</h3>
        {children}
      </div>
    </div>
  );
}

/** Asks before something that can't be taken back. action is the button's word. */
export function Confirm({ title, text, action, onYes, onClose }: { title: string; text: string; action: string; onYes: () => Promise<unknown>; onClose: () => void }) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  // On the page itself: a cable's card would cut it off.
  return createPortal(
    <Modal title={title} onClose={onClose}>
      <p>{text}</p>
      {err && <p className="error">{err}</p>}
      <div className="svc-actions">
        <button
          className="danger"
          disabled={busy}
          autoFocus
          onClick={() => {
            setBusy(true);
            onYes()
              .then(onClose)
              .catch((e: Error) => (setErr(e.message), setBusy(false)));
          }}
        >
          {busy ? t("Working…") : action}
        </button>
        <button onClick={onClose}>{t("Cancel")}</button>
      </div>
    </Modal>,
    document.body,
  );
}

/** Ports of a device to pick from ("" = port unknown). */
function usePorts(deviceID: string) {
  const [ports, setPorts] = useState<{ name: string; label: string }[]>([]);
  useEffect(() => {
    if (!deviceID) {
      setPorts([]);
      return;
    }
    let live = true;
    api
      .device(deviceID)
      .then((d) => {
        if (!live) return;
        const phys = d.interfaces.filter((i) => i.name && (i.port_index ?? 0) > 0);
        const list = (phys.length > 0 ? phys : d.interfaces.filter((i) => i.name)).map((i) => ({ name: i.name, label: i.display || i.name }));
        list.sort((a, b) => a.label.localeCompare(b.label, undefined, { numeric: true }));
        setPorts(list);
      })
      .catch(() => live && setPorts([]));
    return () => {
      live = false;
    };
  }, [deviceID]);
  return ports;
}

/** What a cable can go to: the devices on the map, and those that aren't because no cable to them is known yet. */
export function cableChoices(nodes: TopoNode[], all: DeviceDTO[], exclude?: string | ReadonlySet<string>) {
  const out = (id: string) => (typeof exclude === "string" ? id === exclude : !!exclude?.has(id));
  const by = (a: { id: string; name: string }, b: { id: string; name: string }) => (a.name || a.id).localeCompare(b.name || b.id, undefined, { numeric: true });
  const shown = new Set(nodes.map((n) => n.id));
  return {
    onMap: nodes.filter((n) => !out(n.id)).sort(by),
    others: all.filter((d) => !out(d.id) && !shown.has(d.id) && d.present && !d.guest_kind).sort(by),
  };
}

export function DevicePick({ id, nodes, value, onChange, exclude, optional }: { id: string; nodes: TopoNode[]; value: string; onChange: (v: string, name: string) => void; exclude?: string | ReadonlySet<string>; optional?: boolean }) {
  const all = useDevices();
  const { onMap, others } = useMemo(() => cableChoices(nodes, all, exclude), [nodes, all, exclude]);
  const option = (d: TopoNode | DeviceDTO) => {
    const name = d.name || d.mgmt_ip || d.id;
    return (
      <option key={d.id} value={d.id}>
        {name} ({kindLabel[d.kind] ?? d.kind}
        {d.mgmt_ip && d.mgmt_ip !== name ? `, ${d.mgmt_ip}` : ""})
      </option>
    );
  };
  const pick = (v: string) => {
    const d = [...onMap, ...others].find((x) => x.id === v);
    onChange(v, d ? d.name || d.mgmt_ip || d.id : "");
  };
  return (
    <select id={id} value={value} onChange={(e) => pick(e.target.value)} required={!optional}>
      <option value="">{t("Choose a device…")}</option>
      {others.length === 0 ? (
        onMap.map(option)
      ) : (
        <>
          <optgroup label={t("On the map")}>{onMap.map(option)}</optgroup>
          <optgroup label={t("Not on the map yet")}>{others.map(option)}</optgroup>
        </>
      )}
    </select>
  );
}

export function PortPick({ id, deviceID, value, onChange }: { id: string; deviceID: string; value: string; onChange: (v: string) => void }) {
  const ports = usePorts(deviceID);
  return (
    <select id={id} value={value} onChange={(e) => onChange(e.target.value)} disabled={!deviceID}>
      <option value="">{t("port unknown")}</option>
      {ports.map((p) => (
        <option key={p.name} value={p.name}>
          {p.label}
        </option>
      ))}
    </select>
  );
}

/** The devices one added by hand can be: those Rackward only knows from what others see of them (decision 0217). */
export function foundChoices(all: DeviceDTO[]): DeviceDTO[] {
  const name = (d: DeviceDTO) => d.name || d.mgmt_ip || d.id;
  return all
    .filter((d) => d.source !== "manual" && d.observed && !d.guest_kind && (d.macs?.length ?? 0) > 0)
    .sort((a, b) => Number(b.present) - Number(a.present) || name(a).localeCompare(name(b), undefined, { numeric: true }));
}

/** Says which found device this one is. Typing an address one of them has offers that one. */
export function SameAs({ all, value, ip, onChange }: { all: DeviceDTO[]; value: string; ip: string; onChange: (d: DeviceDTO | undefined) => void }) {
  const list = useMemo(() => foundChoices(all), [all]);
  const name = (d: DeviceDTO) => d.name || d.mgmt_ip || d.id;
  const hit = value || !ip.trim() ? undefined : list.find((d) => d.mgmt_ip === ip.trim());
  return (
    <div className="ms-wide">
      <label htmlFor="md-same">
        {t("Same as a device Rackward found")}
        <select id="md-same" value={value} onChange={(e) => onChange(list.find((d) => d.id === e.target.value))}>
          <option value="">{t("No, or not found yet")}</option>
          {list.map((d) => (
            <option key={d.id} value={d.id}>
              {name(d)}
              {d.mgmt_ip && d.mgmt_ip !== name(d) ? ` (${d.mgmt_ip})` : ""}
            </option>
          ))}
        </select>
      </label>
      {hit && (
        <p className="row" role="status">
          <span className="warn-text small">{t("Rackward already found a device with this address: {name}.", { name: name(hit) })}</span>
          <button type="button" className="small" onClick={() => onChange(hit)}>
            {t("It's this one")}
          </button>
        </p>
      )}
      <span className="muted small">
        {t("Then it's on the map once: the name, type and ports are yours, its address and whether it's on come from the scans.")}
      </span>
    </div>
  );
}

/** A device the form has added, and what it was added with. */
export interface Added {
  id: string;
  as: string;
}
/** Adds the device. When an earlier try did and only its cable failed, it is the same one, with what was changed since. */
export async function addOnce(added: Added | null, d: ManualDeviceInput): Promise<Added> {
  const as = JSON.stringify(d);
  if (!added) return { id: (await api.addDevice(d)).id, as };
  if (added.as !== as) await api.editDevice(added.id, d);
  return { id: added.id, as };
}

/** Add (or edit) a device by hand, optionally cabled to a port right away. */
/** A device added by hand. Editing one saves by itself; a new one is added with Add, and what was typed is kept as
 *  a draft until then (decision 0075). */
export function DeviceForm({ nodes, edit, from, onClose, onDone, onStored }: {
  nodes: TopoNode[];
  edit?: DeviceDetail;
  /** Hardware in a rack to make a device of (decision 0172): what the form starts with. */
  from?: { item: number; device: ManualDeviceInput };
  onClose: () => void;
  onDone: (id: string) => void;
  /** An edit was saved; the form stays open. */
  onStored?: () => void;
}) {
  const fresh: ManualDeviceInput = from?.device ?? { name: "", kind: "unmanaged", vendor: "", model: "", mgmt_ip: "", ports: 8 };
  const [d, setD] = useState<ManualDeviceInput>(() =>
    edit
      ? { name: edit.name, kind: edit.kind, vendor: edit.vendor ?? "", model: edit.model ?? "", mgmt_ip: edit.mgmt_ip ?? "",
          ports: edit.interfaces.filter((i) => i.source === "manual" && /^Port\d+$/.test(i.name)).length }
      : fresh,
  );
  const [to, setTo] = useState("");
  const [toPort, setToPort] = useState("");
  const [air, setAir] = useState(false); // on Wi-Fi, not a cable (decision 0136)
  const [on, setOn] = useState("");
  const [myPort, setMyPort] = useState("Port1");
  const [picking, setPicking] = useState(false);
  const [exact, setExact] = useState(() => {
    const g = fresh.gear && gearLibrary().byId.get(fresh.gear);
    return g ? gearName(g) : "";
  }); // the name of the model that was picked
  const pick = (g: Gear) => {
    const ports = sockets(g.faces).filter((s) => isNetwork(s) && !(s.shared && s.type !== "rj45")).length;
    setD({ ...d, gear: g.id, kind: deviceKindOf(g), vendor: g.brand === "Generic" ? "" : g.brand, model: g.model, ports, name: d.name || g.name || g.model });
    setExact(gearName(g));
    setMyPort("Port1");
    setPicking(false);
  };
  const all = useDevices();
  const [joined, setJoined] = useState(!!edit && (edit.macs?.length ?? 0) > 0); // it is a found device already
  const join = (f: DeviceDTO | undefined) => {
    if (!edit) {
      setD({ ...d, same_as: f?.id, mgmt_ip: f ? f.mgmt_ip ?? "" : d.mgmt_ip });
      return;
    }
    setErr("");
    setBusy(true);
    saver
      .flush()
      .then(() => api.sameDevice(edit.id, f?.id ?? ""))
      .then(
        () => (setJoined(!!f), setD((x) => ({ ...x, mgmt_ip: f?.mgmt_ip ?? "" })), onStored?.()),
        (x: Error) => setErr(x.message),
      )
      .finally(() => setBusy(false));
  };
  const noModel = () => (setD({ ...d, gear: undefined }), setExact(""));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const saver = useSavedValue(
    d,
    async (v) => {
      if (!edit) return;
      await api.editDevice(edit.id, v);
      onStored?.();
    },
    { delay: 800, enabled: !!edit, valid: (v) => v.name.trim() !== "" },
  );
  const [added, setAdded] = useState<Added | null>(null); // it is there, but not its cable or Wi-Fi yet
  const draft = useDraft(edit || added ? null : from ? `manual-device-rack-${from.item}` : "manual-device-new", { d, to, toPort, myPort, air, on }, (x) => (setD(x.d), setTo(x.to), setToPort(x.toPort), setMyPort(x.myPort), setAir(!!x.air), setOn(x.on ?? "")));
  const close = () => {
    if (edit) void saver.flush();
    if (added) onDone(added.id);
    else onClose();
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (edit) {
      await saver.flush();
      if (saver.state !== "error" && !saver.invalid) onDone(edit.id);
      return;
    }
    setBusy(true);
    setErr("");
    try {
      const now = await addOnce(added, d);
      const { id } = now;
      draft.clear();
      setAdded(now);
      if (air && on) {
        try {
          await api.setWiFi(id, on);
        } catch (x) {
          setErr(t("The device was added, but not its Wi-Fi: {error}", { error: (x as Error).message }));
          setBusy(false);
          return;
        }
      } else if (!air && to) {
        try {
          await api.addCable({ device_id: to, interface: toPort || undefined }, { device_id: id, interface: d.ports > 0 ? myPort : undefined });
        } catch (x) {
          setErr(t("The device was added, but not the cable: {error}", { error: (x as Error).message }));
          setBusy(false);
          return;
        }
      }
      onDone(id);
    } catch (x) {
      setErr((x as Error).message);
      setBusy(false);
    }
  };

  return (
    <Modal title={edit ? t("Edit {name}", { name: edit.name }) : from ? t("Add to the map") : t("Add a device by hand")} onClose={close}>
      <p className="muted small">
        {t("For things no source can see: a dumb switch, a patch panel's far end, a device without an API. Discovery never changes or removes it.")}
        {from && ` ${t("Can a source read it? Then add it under Sources instead, and pick it as this hardware's linked device: added here too, it would be on the map twice.")}`}
      </p>
      {draft.restored && (
        <DraftNote
          onDiscard={() => (draft.clear(), setD(fresh), setTo(""), setToPort(""), setMyPort("Port1"), setAir(false), setOn(""))}
        />
      )}
      {picking && <PickStep only={isDevice} initial={d.model} onPick={pick} onBack={() => setPicking(false)} />}
      <form className="ms-grid" onSubmit={save} style={picking ? { display: "none" } : undefined}>
        {!edit && (
          <div className="ms-wide gear-model">
            {d.gear ? (
              <p>
                <strong>{exact || d.gear}</strong> <span className="muted">{d.ports === 1 ? t("1 port, in its place") : t("{n} ports, in their places", { n: d.ports })}</span>
              </p>
            ) : (
              <p className="muted small">{t("With its exact model, every port is drawn where it is. No model? Fill in the number of ports.")}</p>
            )}
            <span className="row">
              <button type="button" onClick={() => setPicking(true)}>
                {d.gear ? t("Change model") : t("Choose the exact model")}
              </button>
              {d.gear ? (
                <button type="button" onClick={noModel}>
                  {t("Without a model")}
                </button>
              ) : (
                [5, 8, 16, 24].map((n) => (
                  <button type="button" key={n} aria-pressed={d.kind === "unmanaged" && d.ports === n} onClick={() => setD({ ...d, kind: "unmanaged", ports: n })}>
                    {t("{n}-port switch", { n })}
                  </button>
                ))
              )}
            </span>
          </div>
        )}
        <label className="ms-wide" htmlFor="md-name">
          {t("Name *")}
          <input id="md-name" value={d.name} onChange={(e) => setD({ ...d, name: e.target.value })} required maxLength={100} autoFocus />
        </label>
        <label htmlFor="md-kind">
          {t("Type")}
          <select id="md-kind" value={d.kind} onChange={(e) => setD({ ...d, kind: e.target.value as DeviceKind })}>
            {manualKinds.map((k) => (
              <option key={k} value={k}>
                {kindLabel[k] ?? k}
              </option>
            ))}
          </select>
        </label>
        <label htmlFor="md-ports">
          {t("Ports")}
          <input id="md-ports" type="number" min={0} max={96} value={d.ports} disabled={!!d.gear} onChange={(e) => setD({ ...d, ports: Math.max(0, Math.min(96, Number(e.target.value) || 0)) })} />
          <span className="muted small">{t("0 = not known. Named Port1…PortN.")}</span>
        </label>
        <label htmlFor="md-vendor">
          {t("Vendor")}
          <input id="md-vendor" value={d.vendor} onChange={(e) => setD({ ...d, vendor: e.target.value })} maxLength={100} />
        </label>
        <label htmlFor="md-model">
          {t("Model")}
          <input id="md-model" value={d.model} onChange={(e) => setD({ ...d, model: e.target.value })} maxLength={100} />
        </label>
        <label className="ms-wide" htmlFor="md-ip">
          {t("Management IP")}
          <input id="md-ip" value={d.mgmt_ip} disabled={joined || !!d.same_as} onChange={(e) => setD({ ...d, mgmt_ip: e.target.value })} placeholder={t("optional")} />
        </label>
        {joined ? (
          <p className="ms-wide row">
            <span className="muted small">{t("It's a device Rackward found: its address and whether it's on come from the scans.")}</span>
            <button type="button" className="small" disabled={busy} onClick={() => join(undefined)}>
              {t("They're two devices")}
            </button>
          </p>
        ) : (
          <SameAs all={all} value={d.same_as ?? ""} ip={d.mgmt_ip ?? ""} onChange={join} />
        )}
        {!edit && !from && (
          <>
            <h4 className="ms-wide ms-join">
              {t("Connect it (optional)")}
              <span className="seg" role="group" aria-label={t("Connected by")}>
                <button type="button" aria-pressed={!air} onClick={() => setAir(false)}>
                  {t("Cable")}
                </button>
                <button type="button" aria-pressed={air} onClick={() => setAir(true)}>
                  {t("Wi-Fi")}
                </button>
              </span>
            </h4>
            {air ? (
              <label htmlFor="md-ap" className="ms-wide">
                {t("Access point")}
                <APPick optional id="md-ap" value={on} onChange={setOn} />
              </label>
            ) : (
              <>
                <label htmlFor="md-to">
                  {t("To device")}
                  <DevicePick optional id="md-to" nodes={nodes} value={to} onChange={(v) => (setTo(v), setToPort(""))} />
                </label>
                <label htmlFor="md-to-port">
                  {t("Its port")}
                  <PortPick id="md-to-port" deviceID={to} value={toPort} onChange={setToPort} />
                </label>
              </>
            )}
            {!air && d.ports > 0 && to && (
              <label htmlFor="md-my-port">
                {t("Port on this device")}
                <select id="md-my-port" value={myPort} onChange={(e) => setMyPort(e.target.value)}>
                  {Array.from({ length: d.ports }, (_, i) => `Port${i + 1}`).map((p) => (
                    <option key={p}>{p}</option>
                  ))}
                </select>
              </label>
            )}
          </>
        )}
        {err && <p className="error ms-wide">{err}</p>}
        <div className="svc-actions ms-wide">
          {edit ? (
            <>
              <button type="submit" className="primary">
                {tc("button", "Done")}
              </button>
              <SaveStatus state={saver.state} error={saver.error} />
              {saver.invalid && <span className="warn-text small">{t("Not saved until it has a name.")}</span>}
            </>
          ) : (
            <>
              <button type="submit" className="primary" disabled={busy || !d.name.trim()}>
                {busy ? t("Saving…") : added ? t("Try again") : t("Add")}
              </button>
              {added ? (
                <button type="button" onClick={close} disabled={busy}>
                  {t("Close")}
                </button>
              ) : (
                <button type="button" onClick={() => (draft.clear(), onClose())} title={t("Close and forget what was typed")}>
                  {t("Discard")}
                </button>
              )}
            </>
          )}
        </div>
      </form>
    </Modal>
  );
}

const CABLE_SPEEDS: { label: string; mbps: number }[] = [
  { label: t("Unknown / from ports"), mbps: 0 },
  { label: "100 Mbps", mbps: 100 },
  { label: "1 Gbps", mbps: 1000 },
  { label: "2.5 Gbps", mbps: 2500 },
  { label: "5 Gbps", mbps: 5000 },
  { label: "10 Gbps", mbps: 10000 },
  { label: "25 Gbps", mbps: 25000 },
  { label: "40 Gbps", mbps: 40000 },
  { label: "100 Gbps", mbps: 100000 },
];

/** Add a cable by hand between two known devices. */
export function CableForm({ nodes, from, onClose, onDone }: { nodes: TopoNode[]; from?: string; onClose: () => void; onDone: () => void }) {
  const [a, setA] = useState(from ?? "");
  const [ap, setAp] = useState("");
  const [b, setB] = useState("");
  const [bp, setBp] = useState("");
  const [speedMbps, setSpeedMbps] = useState(0);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  // Closed before Add: what was picked is put back next time (decision 0075).
  const draft = useDraft(`cable-new:${from ?? ""}`, { a, ap, b, bp, speedMbps }, (x) => (setA(x.a), setAp(x.ap), setB(x.b), setBp(x.bp), setSpeedMbps(x.speedMbps ?? 0)));
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      await api.addCable({ device_id: a, interface: ap || undefined }, { device_id: b, interface: bp || undefined }, speedMbps || undefined);
      draft.clear();
      onDone();
    } catch (x) {
      setErr((x as Error).message);
      setBusy(false);
    }
  };
  return (
    <Modal title={t("Add a cable by hand")} onClose={onClose}>
      <p className="muted small">
        {t("A cable added by hand wins its ports: discovery won't put another link there, and never removes it. Leave a port unknown if you don't know it.")}
      </p>
      {draft.restored && <DraftNote onDiscard={() => (draft.clear(), setA(from ?? ""), setAp(""), setB(""), setBp(""), setSpeedMbps(0))} />}
      <form className="ms-grid" onSubmit={save}>
        <label htmlFor="mc-a">
          {t("From")}
          <DevicePick id="mc-a" nodes={nodes} value={a} onChange={(v) => (setA(v), setAp(""))} />
        </label>
        <label htmlFor="mc-ap">
          {t("Port")}
          <PortPick id="mc-ap" deviceID={a} value={ap} onChange={setAp} />
        </label>
        <label htmlFor="mc-b">
          {t("To")}
          <DevicePick id="mc-b" nodes={nodes} value={b} onChange={(v) => (setB(v), setBp(""))} exclude={a} />
        </label>
        <label htmlFor="mc-bp">
          {t("Port")}
          <PortPick id="mc-bp" deviceID={b} value={bp} onChange={setBp} />
        </label>
        <label htmlFor="mc-speed" className="ms-wide">
          {t("Link speed (optional)")}
          <select id="mc-speed" value={speedMbps} onChange={(e) => setSpeedMbps(Number(e.target.value))}>
            {CABLE_SPEEDS.map((s) => (
              <option key={s.mbps} value={s.mbps}>
                {s.label}
              </option>
            ))}
          </select>
        </label>
        {err && <p className="error ms-wide">{err}</p>}
        <div className="svc-actions ms-wide">
          <button type="submit" className="primary" disabled={busy || !a || !b}>
            {busy ? t("Saving…") : t("Add cable")}
          </button>
          <button type="button" onClick={() => (draft.clear(), onClose())} title={t("Close and forget what was picked")}>
            {t("Discard")}
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** Ports that look like they lead to an unmanaged switch: accept or dismiss. */
export const SuggestionsCard = forAdmins(Suggestions);
function Suggestions({ version, onChanged, onSelect }: { version: number; onChanged: () => void; onSelect: (id: string) => void }) {
  const [list, setList] = useState<SuggestionDTO[]>([]);
  // Folded until opened, so it never hides devices on the map; the choice is kept.
  const [open, setOpen] = useState(() => {
    try {
      return localStorage.getItem("rackward.suggestions") === "open";
    } catch {
      return false;
    }
  });
  const toggle = () => {
    setOpen(!open);
    try {
      localStorage.setItem("rackward.suggestions", open ? "closed" : "open");
    } catch {
      /* storage blocked: the choice holds for this page */
    }
  };
  const [names, setNames] = useState<Record<string, string>>({});
  const [models, setModels] = useState<Record<string, Gear>>({});
  const [picking, setPicking] = useState("");
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  useEffect(() => {
    let live = true;
    api
      .suggestions()
      .then((r) => live && setList(r.suggestions))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [version]);
  if (list.length === 0) return null;

  const act = async (s: SuggestionDTO, accept: boolean) => {
    setBusy(s.id);
    setErr("");
    try {
      if (accept) {
        const { id } = await api.acceptSuggestion(s.id, names[s.id] ?? "", models[s.id]?.id);
        onSelect(id);
      } else {
        await api.dismissSuggestion(s.id);
      }
      setList((l) => l.filter((x) => x.id !== s.id));
      onChanged();
    } catch (x) {
      setErr((x as Error).message);
    } finally {
      setBusy("");
    }
  };

  return (
    <section className="suggest" aria-label={t("Suggested unmanaged switches")}>
      <button className="feed-head" onClick={toggle} aria-expanded={open}>
        {tn(list.length, "Possible unmanaged switch", "Possible unmanaged switches")} <span className="muted">({list.length})</span>
        <span className="chev">{open ? "▾" : "▸"}</span>
      </button>
      {open && (
        <ul className="sug-list">
          {list.map((s) => {
            const what = [...s.devices.map((d) => d.name), ...(s.unknown > 0 ? [tn(s.unknown, "{n} unknown MAC", "{n} unknown MACs")] : [])];
            return (
              <li key={s.id}>
                <div>
                  {rich("{port} holds {what}, with no cable or LLDP to any of them.", {
                    port: (
                      <>
                        <button className="linklike" onClick={() => onSelect(s.switch.device_id)}>
                          {s.switch_name}
                        </button>{" "}
                        <span className="mono">{s.switch.label}</span>
                      </>
                    ),
                    what: what.join(", "),
                  })}
                </div>
                <div className="row">
                  <input
                    aria-label={t("Name for the unmanaged switch")}
                    placeholder={t("Unmanaged switch ({name} {port})", { name: s.switch_name, port: s.switch.interface })}
                    value={names[s.id] ?? ""}
                    onChange={(e) => setNames({ ...names, [s.id]: e.target.value })}
                    maxLength={100}
                  />
                  <button disabled={busy !== ""} onClick={() => setPicking(s.id)} title={t("Its exact model, if you know it")}>
                    {models[s.id] ? gearName(models[s.id]!) : t("Which model?")}
                  </button>
                  <button className="primary" disabled={busy !== ""} onClick={() => void act(s, true)}>
                    {t("Accept")}
                  </button>
                  <button disabled={busy !== ""} onClick={() => void act(s, false)} title={t("Not a switch (e.g. a device with two MACs): don't suggest this port again")}>
                    {tc("suggestion", "Dismiss")}
                  </button>
                </div>
              </li>
            );
          })}
          {err && <li className="error">{err}</li>}
          {picking && (
            <Modal title={t("Which switch is it?")} onClose={() => setPicking("")}>
              <PickStep only={(g) => g.kind === "switch"} onPick={(g) => (setModels({ ...models, [picking]: g }), setPicking(""))} onBack={() => setPicking("")} />
            </Modal>
          )}
        </ul>
      )}
    </section>
  );
}

/** The user named it: discovery leaves the name alone (decision 0142). */
export const isRenamed = (d: Pick<DeviceDetail, "source" | "manual_fields">) => d.source !== "manual" && d.manual_fields.includes("name");

export function RenameForm({ d, onClose, onDone }: { d: DeviceDetail; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState(d.name);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const save = (v: string) => {
    setBusy(true);
    setErr("");
    api
      .renameDevice(d.id, v)
      .then(onDone)
      .catch((e: Error) => (setErr(e.message), setBusy(false)));
  };
  return (
    <Modal title={t("Rename {name}", { name: d.name })} onClose={onClose}>
      <p className="muted small">{t("Only Rackward uses this name. Nothing changes on the device, and scans keep it.")}</p>
      <form
        className="ms-grid"
        onSubmit={(e) => {
          e.preventDefault();
          save(name.trim());
        }}
      >
        <label className="ms-wide">
          {t("Name")}
          <input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} required autoFocus />
        </label>
        {isRenamed(d) && (
          <p className="ms-wide muted small">{d.reported_name ? t("Its source calls it “{name}”.", { name: d.reported_name }) : t("Its source gives it no name.")}</p>
        )}
        {err && <p className="error ms-wide">{err}</p>}
        <div className="svc-actions ms-wide">
          <button className="primary" disabled={busy || !name.trim() || name.trim() === d.name}>
            {busy ? t("Saving…") : t("Save")}
          </button>
          {isRenamed(d) && (
            <button type="button" disabled={busy} onClick={() => save("")}>
              {t("Use the source's name")}
            </button>
          )}
          <button type="button" onClick={onClose}>
            {t("Cancel")}
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** Gives any device the user's own name (side panel, device page). */
export const RenameButton = forAdmins(Rename);
function Rename({ d, onDone }: { d: DeviceDetail; onDone: () => void }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button onClick={() => setOpen(true)}>{t("Rename…")}</button>
      {open && createPortal(<RenameForm d={d} onClose={() => setOpen(false)} onDone={() => (setOpen(false), onDone())} />, document.body)}
    </>
  );
}

/** The user chose what it is: discovery leaves its type alone (decision 0209). */
export const isRetyped = (d: Pick<DeviceDetail, "source" | "manual_fields">) => d.source !== "manual" && d.manual_fields.includes("kind");

export function TypeForm({ d, onClose, onDone }: { d: DeviceDetail; onClose: () => void; onDone: () => void }) {
  const [kind, setKind] = useState<DeviceKind>(d.kind);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const save = (v: DeviceKind | "") => {
    setBusy(true);
    setErr("");
    api
      .setDeviceKind(d.id, v)
      .then(onDone)
      .catch((e: Error) => (setErr(e.message), setBusy(false)));
  };
  return (
    <Modal title={t("What is {name}?", { name: d.name })} onClose={onClose}>
      <p className="muted small">{t("For a device its source takes for something else, like your provider's router listed as a client. Nothing changes on the device, and scans keep your choice.")}</p>
      <form
        className="ms-grid"
        onSubmit={(e) => {
          e.preventDefault();
          save(kind);
        }}
      >
        <label className="ms-wide">
          {t("Type")}
          <select value={kind} onChange={(e) => setKind(e.target.value as DeviceKind)} autoFocus>
            {retypeKinds.map((k) => (
              <option key={k} value={k}>
                {kindLabel[k] ?? k}
              </option>
            ))}
          </select>
        </label>
        <p className="ms-wide muted small">
          {kind === "client"
            ? t("A client is on the map only while its cable or access point is known, and you aren't told when it leaves.")
            : t("It is on the map even when its cable isn't known, and you can be told when it is gone. Choose Client for what comes and goes, like a phone or a laptop.")}
        </p>
        {isRetyped(d) && d.reported_kind && <p className="ms-wide muted small">{t("Its source says: {type}.", { type: kindLabel[d.reported_kind] ?? d.reported_kind })}</p>}
        {err && <p className="error ms-wide">{err}</p>}
        <div className="svc-actions ms-wide">
          <button className="primary" disabled={busy || kind === d.kind}>
            {busy ? t("Saving…") : t("Save")}
          </button>
          {isRetyped(d) && (
            <button type="button" disabled={busy} onClick={() => save("")}>
              {t("Use the source's type")}
            </button>
          )}
          <button type="button" onClick={onClose}>
            {t("Cancel")}
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** Says what a device a source found really is (side panel, device page). One added by hand has Edit; a guest's host knows. */
export const TypeButton = forAdmins(ChangeType);
function ChangeType({ d, onDone }: { d: DeviceDetail; onDone: () => void }) {
  const [open, setOpen] = useState(false);
  if (d.source === "manual" || d.guest_kind) return null;
  return (
    <>
      <button onClick={() => setOpen(true)}>{t("Change type…")}</button>
      {open && createPortal(<TypeForm d={d} onClose={() => setOpen(false)} onDone={() => (setOpen(false), onDone())} />, document.body)}
    </>
  );
}

/** Edit / remove buttons for a device added by hand (side panel, device page). */
export const ManualDeviceActions = forAdmins(ManualActions);
function ManualActions({ d, nodes, onChanged, onRemoved }: { d: DeviceDetail; nodes: TopoNode[]; onChanged: () => void; onRemoved: () => void }) {
  const [editing, setEditing] = useState(false);
  const [cable, setCable] = useState(false);
  const [wifi, setWifi] = useState(false);
  const [removing, setRemoving] = useState(false);
  const manual = d.source === "manual";
  return (
    <>
      <div className="row">
        {manual && <span className="tag">{t("added by hand")}</span>}
        {manual && <button onClick={() => setEditing(true)}>{t("Edit")}</button>}
        <button onClick={() => setCable(true)}>{t("Add cable…")}</button>
        {!d.wireless.some((w) => w.device_id === d.id) && <button onClick={() => setWifi(true)}>{t("Add Wi-Fi…")}</button>}
        {manual && (
          <button className="danger" onClick={() => setRemoving(true)}>
            {t("Remove")}
          </button>
        )}
      </div>
      {removing && (
        <Confirm
          title={t("Remove {name}?", { name: d.name })}
          text={t("Its cables on the map and Wi-Fi added by hand go with it. If it is in a rack, its gear stays there, with the cables on it.")}
          action={t("Remove")}
          onYes={() => api.removeDevice(d.id).then(onRemoved)}
          onClose={() => setRemoving(false)}
        />
      )}
      {editing && <DeviceForm nodes={nodes} edit={d} onClose={() => setEditing(false)} onDone={() => (setEditing(false), onChanged())} onStored={onChanged} />}
      {wifi && <WifiForm device={{ id: d.id, name: d.name }} onClose={() => setWifi(false)} onDone={() => (setWifi(false), onChanged())} />}
      {cable && <CableForm nodes={nodes} from={d.id} onClose={() => setCable(false)} onDone={() => (setCable(false), onChanged())} />}
    </>
  );
}

/** Remove a cable added by hand. */
export const RemoveCableButton = forAdmins(RemoveCable);
function RemoveCable({ id, onDone }: { id: string; onDone: () => void }) {
  const [asking, setAsking] = useState(false);
  return (
    <>
      <button className="small" title={t("Remove this cable (added by hand)")} onClick={() => setAsking(true)}>
        {t("Remove")}
      </button>
      {asking && (
        <Confirm title={t("Remove this cable?")} text={t("It was added by hand: discovery won't bring it back.")} action={t("Remove")} onYes={() => api.removeCable(id).then(onDone)} onClose={() => setAsking(false)} />
      )}
    </>
  );
}
