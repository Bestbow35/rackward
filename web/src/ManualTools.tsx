// Devices and cables added by hand, and suggested unmanaged switches (M8,
// decision 0017). Discovery never changes or removes what is added here.
import { useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react";
import { api, manualKinds, type DeviceDetail, type DeviceKind, type ManualDeviceInput, type SuggestionDTO, type TopoNode } from "./api";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";

const kindLabel: Record<string, string> = {
  unmanaged: "unmanaged switch",
  switch: "switch",
  router: "router",
  ap: "access point",
  server: "server",
  nas: "NAS",
  client: "client",
  other: "other",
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
        <button className="close" onClick={onClose} aria-label="Close">
          ×
        </button>
        <h3>{title}</h3>
        {children}
      </div>
    </div>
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

function DevicePick({ id, nodes, value, onChange, exclude }: { id: string; nodes: TopoNode[]; value: string; onChange: (v: string) => void; exclude?: string }) {
  const list = useMemo(
    () => [...nodes].filter((n) => n.id !== exclude).sort((a, b) => (a.name || a.id).localeCompare(b.name || b.id, undefined, { numeric: true })),
    [nodes, exclude],
  );
  return (
    <select id={id} value={value} onChange={(e) => onChange(e.target.value)} required>
      <option value="">Choose a device…</option>
      {list.map((n) => (
        <option key={n.id} value={n.id}>
          {n.name || n.id} ({kindLabel[n.kind] ?? n.kind})
        </option>
      ))}
    </select>
  );
}

function PortPick({ id, deviceID, value, onChange }: { id: string; deviceID: string; value: string; onChange: (v: string) => void }) {
  const ports = usePorts(deviceID);
  return (
    <select id={id} value={value} onChange={(e) => onChange(e.target.value)} disabled={!deviceID}>
      <option value="">port unknown</option>
      {ports.map((p) => (
        <option key={p.name} value={p.name}>
          {p.label}
        </option>
      ))}
    </select>
  );
}

/** Add (or edit) a device by hand, optionally cabled to a port right away. */
/** A device added by hand. Editing one saves by itself; a new one is added with Add, and what was typed is kept as
 *  a draft until then (decision 0075). */
export function DeviceForm({ nodes, edit, onClose, onDone, onStored }: {
  nodes: TopoNode[];
  edit?: DeviceDetail;
  onClose: () => void;
  onDone: (id: string) => void;
  /** An edit was saved; the form stays open. */
  onStored?: () => void;
}) {
  const [d, setD] = useState<ManualDeviceInput>(() =>
    edit
      ? { name: edit.name, kind: edit.kind, vendor: edit.vendor ?? "", model: edit.model ?? "", mgmt_ip: edit.mgmt_ip ?? "",
          ports: edit.interfaces.filter((i) => i.source === "manual" && /^Port\d+$/.test(i.name)).length }
      : { name: "", kind: "unmanaged", vendor: "", model: "", mgmt_ip: "", ports: 8 },
  );
  const [to, setTo] = useState("");
  const [toPort, setToPort] = useState("");
  const [myPort, setMyPort] = useState("Port1");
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
  const draft = useDraft(edit ? null : "manual-device-new", { d, to, toPort, myPort }, (x) => (setD(x.d), setTo(x.to), setToPort(x.toPort), setMyPort(x.myPort)));
  const close = () => {
    if (edit) void saver.flush();
    onClose();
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
      const { id } = await api.addDevice(d);
      draft.clear();
      if (to) {
        try {
          await api.addCable({ device_id: to, interface: toPort || undefined }, { device_id: id, interface: d.ports > 0 ? myPort : undefined });
        } catch (x) {
          setErr(`The device was added, but not the cable: ${(x as Error).message}`);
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
    <Modal title={edit ? `Edit ${edit.name}` : "Add a device by hand"} onClose={close}>
      <p className="muted small">
        For things no source can see: a dumb switch, a patch panel's far end, a device without an API. Discovery never changes or removes it.
      </p>
      {draft.restored && (
        <DraftNote
          onDiscard={() => (draft.clear(), setD({ name: "", kind: "unmanaged", vendor: "", model: "", mgmt_ip: "", ports: 8 }), setTo(""), setToPort(""), setMyPort("Port1"))}
        />
      )}
      <form className="ms-grid" onSubmit={save}>
        <label className="ms-wide" htmlFor="md-name">
          Name *
          <input id="md-name" value={d.name} onChange={(e) => setD({ ...d, name: e.target.value })} required maxLength={100} autoFocus />
        </label>
        <label htmlFor="md-kind">
          Kind
          <select id="md-kind" value={d.kind} onChange={(e) => setD({ ...d, kind: e.target.value as DeviceKind })}>
            {manualKinds.map((k) => (
              <option key={k} value={k}>
                {kindLabel[k] ?? k}
              </option>
            ))}
          </select>
        </label>
        <label htmlFor="md-ports">
          Ports
          <input id="md-ports" type="number" min={0} max={96} value={d.ports} onChange={(e) => setD({ ...d, ports: Math.max(0, Math.min(96, Number(e.target.value) || 0)) })} />
          <span className="muted small">0 = not known. Named Port1…PortN.</span>
        </label>
        <label htmlFor="md-vendor">
          Vendor
          <input id="md-vendor" value={d.vendor} onChange={(e) => setD({ ...d, vendor: e.target.value })} maxLength={100} />
        </label>
        <label htmlFor="md-model">
          Model
          <input id="md-model" value={d.model} onChange={(e) => setD({ ...d, model: e.target.value })} maxLength={100} />
        </label>
        <label className="ms-wide" htmlFor="md-ip">
          Management IP
          <input id="md-ip" value={d.mgmt_ip} onChange={(e) => setD({ ...d, mgmt_ip: e.target.value })} placeholder="optional" />
        </label>
        {!edit && (
          <>
            <h4 className="ms-wide">Cable it to (optional)</h4>
            <label htmlFor="md-to">
              Device
              <DevicePick id="md-to" nodes={nodes} value={to} onChange={(v) => (setTo(v), setToPort(""))} />
            </label>
            <label htmlFor="md-to-port">
              Its port
              <PortPick id="md-to-port" deviceID={to} value={toPort} onChange={setToPort} />
            </label>
            {d.ports > 0 && to && (
              <label htmlFor="md-my-port">
                Port on this device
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
                Done
              </button>
              <SaveStatus state={saver.state} error={saver.error} />
              {saver.invalid && <span className="warn-text small">Not saved until it has a name.</span>}
            </>
          ) : (
            <>
              <button type="submit" className="primary" disabled={busy || !d.name.trim()}>
                {busy ? "Saving…" : "Add"}
              </button>
              <button type="button" onClick={() => (draft.clear(), onClose())} title="Close and forget what was typed">
                Discard
              </button>
            </>
          )}
        </div>
      </form>
    </Modal>
  );
}

/** Add a cable by hand between two known devices. */
export function CableForm({ nodes, from, onClose, onDone }: { nodes: TopoNode[]; from?: string; onClose: () => void; onDone: () => void }) {
  const [a, setA] = useState(from ?? "");
  const [ap, setAp] = useState("");
  const [b, setB] = useState("");
  const [bp, setBp] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  // Closed before Add: what was picked is put back next time (decision 0075).
  const draft = useDraft(`cable-new:${from ?? ""}`, { a, ap, b, bp }, (x) => (setA(x.a), setAp(x.ap), setB(x.b), setBp(x.bp)));
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      await api.addCable({ device_id: a, interface: ap || undefined }, { device_id: b, interface: bp || undefined });
      draft.clear();
      onDone();
    } catch (x) {
      setErr((x as Error).message);
      setBusy(false);
    }
  };
  return (
    <Modal title="Add a cable by hand" onClose={onClose}>
      <p className="muted small">
        A cable added by hand wins its ports: discovery won't put another link there, and never removes it. Leave a port unknown if you don't know it.
      </p>
      {draft.restored && <DraftNote onDiscard={() => (draft.clear(), setA(from ?? ""), setAp(""), setB(""), setBp(""))} />}
      <form className="ms-grid" onSubmit={save}>
        <label htmlFor="mc-a">
          From
          <DevicePick id="mc-a" nodes={nodes} value={a} onChange={(v) => (setA(v), setAp(""))} />
        </label>
        <label htmlFor="mc-ap">
          Port
          <PortPick id="mc-ap" deviceID={a} value={ap} onChange={setAp} />
        </label>
        <label htmlFor="mc-b">
          To
          <DevicePick id="mc-b" nodes={nodes} value={b} onChange={(v) => (setB(v), setBp(""))} exclude={a} />
        </label>
        <label htmlFor="mc-bp">
          Port
          <PortPick id="mc-bp" deviceID={b} value={bp} onChange={setBp} />
        </label>
        {err && <p className="error ms-wide">{err}</p>}
        <div className="svc-actions ms-wide">
          <button type="submit" className="primary" disabled={busy || !a || !b}>
            {busy ? "Saving…" : "Add cable"}
          </button>
          <button type="button" onClick={() => (draft.clear(), onClose())} title="Close and forget what was picked">
            Discard
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** Ports that look like they lead to an unmanaged switch: accept or dismiss. */
export function SuggestionsCard({ version, onChanged, onSelect }: { version: number; onChanged: () => void; onSelect: (id: string) => void }) {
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
        const { id } = await api.acceptSuggestion(s.id, names[s.id] ?? "");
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
    <section className="suggest" aria-label="Suggested unmanaged switches">
      <button className="feed-head" onClick={toggle} aria-expanded={open}>
        Possible unmanaged switch{list.length > 1 ? "es" : ""} <span className="muted">({list.length})</span>
        <span className="chev">{open ? "▾" : "▸"}</span>
      </button>
      {open && (
        <ul className="sug-list">
          {list.map((s) => {
            const what = [...s.devices.map((d) => d.name), ...(s.unknown > 0 ? [`${s.unknown} unknown MAC${s.unknown > 1 ? "s" : ""}`] : [])];
            return (
              <li key={s.id}>
                <div>
                  <button className="linklike" onClick={() => onSelect(s.switch.device_id)}>
                    {s.switch_name}
                  </button>{" "}
                  <span className="mono">{s.switch.label}</span> holds {what.join(", ")}, with no cable or LLDP to any of them.
                </div>
                <div className="row">
                  <input
                    aria-label="Name for the unmanaged switch"
                    placeholder={`Unmanaged switch (${s.switch_name} ${s.switch.interface})`}
                    value={names[s.id] ?? ""}
                    onChange={(e) => setNames({ ...names, [s.id]: e.target.value })}
                    maxLength={100}
                  />
                  <button className="primary" disabled={busy !== ""} onClick={() => void act(s, true)}>
                    Accept
                  </button>
                  <button disabled={busy !== ""} onClick={() => void act(s, false)} title="Not a switch (e.g. a device with two MACs): don't suggest this port again">
                    Dismiss
                  </button>
                </div>
              </li>
            );
          })}
          {err && <li className="error">{err}</li>}
        </ul>
      )}
    </section>
  );
}

/** Edit / remove buttons for a device added by hand (side panel, device page). */
export function ManualDeviceActions({ d, nodes, onChanged, onRemoved }: { d: DeviceDetail; nodes: TopoNode[]; onChanged: () => void; onRemoved: () => void }) {
  const [editing, setEditing] = useState(false);
  const [cable, setCable] = useState(false);
  const [err, setErr] = useState("");
  const manual = d.source === "manual";
  const remove = async () => {
    if (!window.confirm(`Remove ${d.name}? Its cables added by hand go with it.`)) return;
    try {
      await api.removeDevice(d.id);
      onRemoved();
    } catch (x) {
      setErr((x as Error).message);
    }
  };
  return (
    <>
      <div className="row">
        {manual && <span className="tag">added by hand</span>}
        {manual && <button onClick={() => setEditing(true)}>Edit</button>}
        <button onClick={() => setCable(true)}>Add cable…</button>
        {manual && (
          <button className="danger" onClick={() => void remove()}>
            Remove
          </button>
        )}
      </div>
      {err && <p className="error">{err}</p>}
      {editing && <DeviceForm nodes={nodes} edit={d} onClose={() => setEditing(false)} onDone={() => (setEditing(false), onChanged())} onStored={onChanged} />}
      {cable && <CableForm nodes={nodes} from={d.id} onClose={() => setCable(false)} onDone={() => (setCable(false), onChanged())} />}
    </>
  );
}

/** Remove a cable added by hand. */
export function RemoveCableButton({ id, onDone }: { id: string; onDone: () => void }) {
  const [busy, setBusy] = useState(false);
  return (
    <button
      className="small"
      disabled={busy}
      title="Remove this cable (added by hand)"
      onClick={() => {
        if (!window.confirm("Remove this cable?")) return;
        setBusy(true);
        api
          .removeCable(id)
          .then(onDone)
          .catch((e: Error) => window.alert(e.message))
          .finally(() => setBusy(false));
      }}
    >
      Remove
    </button>
  );
}
