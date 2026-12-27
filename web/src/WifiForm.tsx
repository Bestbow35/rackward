// Wi-Fi connections said by hand (decision 0136): which access point a device
// is on, for brands no source reads. What a source reports is believed first.
import { useEffect, useMemo, useState, type FormEvent } from "react";
import { api, type DeviceDTO } from "./api";
import { DraftNote, useDraft } from "./autosave";
import { Confirm, Modal } from "./ManualTools";
import { forAdmins } from "./role";

/** Every device that can be on Wi-Fi or give it: also those not on the map, like a phone without a cable. */
function useDevices() {
  const [list, setList] = useState<DeviceDTO[]>([]);
  useEffect(() => {
    let live = true;
    api
      .deviceList()
      .then((l) => live && setList(l.filter((d) => !d.guest_kind)))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, []);
  return list;
}

const byName = (a: DeviceDTO, b: DeviceDTO) => (a.name || a.id).localeCompare(b.name || b.id, undefined, { numeric: true });

function Groups({ groups }: { groups: [string, DeviceDTO[]][] }) {
  return groups.map(
    ([label, list]) =>
      list.length > 0 && (
        <optgroup key={label} label={label}>
          {[...list].sort(byName).map((d) => (
            <option key={d.id} value={d.id}>
              {d.name || d.mgmt_ip || d.id}
            </option>
          ))}
        </optgroup>
      ),
  );
}

/** The access point to be on: access points and routers first, then the rest (one found only by its address is a client). */
export function APPick({ id, value, onChange, exclude, optional }: { id: string; value: string; onChange: (v: string) => void; exclude?: string; optional?: boolean }) {
  const all = useDevices();
  const groups = useMemo((): [string, DeviceDTO[]][] => {
    const list = all.filter((d) => d.id !== exclude);
    return [
      ["Access points", list.filter((d) => d.kind === "ap")],
      ["Routers", list.filter((d) => d.kind === "router")],
      ["Other devices", list.filter((d) => d.kind !== "ap" && d.kind !== "router")],
    ];
  }, [all, exclude]);
  return (
    <select id={id} value={value} onChange={(e) => onChange(e.target.value)} required={!optional}>
      <option value="">Choose an access point…</option>
      <Groups groups={groups} />
    </select>
  );
}

function ClientPick({ id, value, onChange }: { id: string; value: string; onChange: (v: string) => void }) {
  const all = useDevices();
  const groups = useMemo(
    (): [string, DeviceDTO[]][] => [
      ["Clients and other things", all.filter((d) => d.kind === "client" || d.kind === "other")],
      ["Access points (a mesh)", all.filter((d) => d.kind === "ap")],
      ["Other devices", all.filter((d) => !["client", "other", "ap"].includes(d.kind))],
    ],
    [all],
  );
  return (
    <select id={id} value={value} onChange={(e) => onChange(e.target.value)} required>
      <option value="">Choose a device…</option>
      <Groups groups={groups} />
    </select>
  );
}

/** Put a device on an access point. With device, it is the one; ap is where it is now. */
export function WifiForm({ device, ap, onClose, onDone }: { device?: { id: string; name: string }; ap?: string; onClose: () => void; onDone: () => void }) {
  const [who, setWho] = useState(device?.id ?? "");
  const [on, setOn] = useState(ap ?? "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const draft = useDraft(`wifi-new:${device?.id ?? ""}`, { who, on }, (x) => (setWho(x.who), setOn(x.on)));
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      await api.setWiFi(who, on);
      draft.clear();
      onDone();
    } catch (x) {
      setErr((x as Error).message);
      setBusy(false);
    }
  };
  return (
    <Modal title={device ? `${device.name} is on Wi-Fi` : "Add a Wi-Fi connection by hand"} onClose={onClose}>
      <p className="muted small">
        It stays on the access point you choose until you change it. If a source sees the device on Wi-Fi, the map shows what the source says.
      </p>
      {draft.restored && <DraftNote onDiscard={() => (draft.clear(), setWho(device?.id ?? ""), setOn(ap ?? ""))} />}
      <form className="ms-grid" onSubmit={save}>
        {!device && (
          <label htmlFor="mw-dev">
            Device
            <ClientPick id="mw-dev" value={who} onChange={setWho} />
          </label>
        )}
        <label htmlFor="mw-ap" className={device ? "ms-wide" : undefined}>
          Access point
          <APPick id="mw-ap" value={on} onChange={setOn} exclude={who} />
        </label>
        {err && <p className="error ms-wide">{err}</p>}
        <div className="svc-actions ms-wide">
          <button type="submit" className="primary" disabled={busy || !who || !on}>
            {busy ? "Saving…" : "Save"}
          </button>
          <button type="button" onClick={() => (draft.clear(), onClose())} title="Close and forget what was picked">
            Discard
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** Change or remove a connection said by hand. */
export const WifiByHand = forAdmins(ByHand);
function ByHand({ device, ap, onDone }: { device: { id: string; name: string }; ap: string; onDone: () => void }) {
  const [mode, setMode] = useState<"" | "change" | "remove">("");
  return (
    <>
      <button className="small" title="Put it on another access point" onClick={() => setMode("change")}>
        Change
      </button>
      <button className="small" title="Remove this Wi-Fi connection (added by hand)" onClick={() => setMode("remove")}>
        Remove
      </button>
      {mode === "change" && <WifiForm device={device} ap={ap} onClose={() => setMode("")} onDone={() => (setMode(""), onDone())} />}
      {mode === "remove" && (
        <Confirm title="Remove this Wi-Fi connection?" text={`${device.name} itself stays.`} action="Remove" onYes={() => api.removeWiFi(device.id).then(onDone)} onClose={() => setMode("")} />
      )}
    </>
  );
}
