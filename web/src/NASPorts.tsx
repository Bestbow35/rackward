// Confirm a NAS address only. The switch and its port still follow discovery.
import { useState, type FormEvent } from "react";
import { createPortal } from "react-dom";
import { api, type DeviceDetail, type DeviceDTO, type NASPort } from "./api";
import { t } from "./i18n";
import { Modal } from "./ManualTools";
import { useCanEdit } from "./role";
import { useDevices } from "./WifiForm";

type NAS = Pick<DeviceDetail, "id" | "kind" | "reported_kind" | "source" | "serial" | "name" | "nas_ports">;

export function NASPortsButton({ device, onChanged }: { device: NAS; onChanged: () => void }) {
  const edits = useCanEdit();
  const [open, setOpen] = useState(false);
  if (!edits || (device.reported_kind ?? device.kind) !== "nas" || device.source !== "synology" || !device.serial) return null;
  return (
    <>
      <button onClick={() => setOpen(true)}>{t("Match LAN ports…")}</button>
      {open && createPortal(
        <NASPortsForm key={device.serial} device={device} serial={device.serial} onClose={() => setOpen(false)} onChanged={onChanged} />,
        document.body,
      )}
    </>
  );
}

// The same address can be seen by more than one source.
export function observedAddresses(devices: DeviceDTO[], id: string) {
  const choices = new Map<string, string>();
  for (const d of devices) {
    if (!d.observed || !d.present || d.guest_kind || d.id === id) continue;
    for (const mac of d.macs ?? []) {
      choices.set(mac, [d.name, d.mgmt_ip, mac].filter(Boolean).join(" · "));
    }
  }
  return choices;
}

function canonicalMAC(value: string) {
  const mac = value.trim().toLowerCase().replaceAll("-", ":");
  if (/^[0-9a-f]{12}$/.test(mac) || /^([0-9a-f]{4}\.){2}[0-9a-f]{4}$/.test(mac)) {
    return mac.replaceAll(".", "").match(/../g)!.join(":");
  }
  return mac;
}

export function portError(rows: NASPort[]) {
  const macs = new Set<string>();
  const ports = new Set<number>();
  for (const row of rows) {
    const mac = canonicalMAC(row.mac);
    if (!/^([0-9a-f]{2}:){5}[0-9a-f]{2}$/.test(mac) || mac === "00:00:00:00:00:00" || (parseInt(mac, 16) & 1)) {
      return t("Enter a unicast MAC address such as 02:00:00:00:01:02.");
    }
    if (macs.has(mac)) return t("Use each MAC address only once.");
    if (row.port && ports.has(row.port)) return t("Use each LAN number only once.");
    macs.add(mac);
    ports.add(row.port);
  }
  return "";
}

function NASPortsForm({ device, serial, onClose, onChanged }: { device: NAS; serial: string; onClose: () => void; onChanged: () => void }) {
  const clients = observedAddresses(useDevices(), device.id);
  const [initial] = useState(device.nas_ports ?? []);
  const [rows, setRows] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const stale = JSON.stringify(initial) !== JSON.stringify(device.nas_ports ?? []);
  const change = (next: NASPort[]) => {
    setErr("");
    setRows(next);
  };
  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (busy || stale) return;
    const problem = portError(rows);
    if (problem) return setErr(problem);
    setBusy(true);
    try {
      await api.setNASPorts(device.id, serial, rows.map(({ mac, port }) => ({ mac: canonicalMAC(mac), port })));
      onClose();
      onChanged();
    } catch (x) {
      setErr((x as Error).message);
      setBusy(false);
    }
  };
  return (
    <Modal title={t("Match LAN ports on {name}", { name: device.name })} onClose={() => !busy && onClose()}>
      <p>{t("If DSM misses an interface, choose the network client that belongs to this NAS or enter its MAC address. Leave the LAN number blank if unsure.")}</p>
      <form className="ms-grid" onSubmit={save}>
        <div className="ms-wide nas-add">
          {clients.size > 0 && (
            <select aria-label={t("Observed client")} value="" disabled={busy} onChange={(e) => change([...rows, { mac: e.target.value, port: 0 }])}>
              <option value="" disabled>{t("Choose a client…")}</option>
              {Array.from(clients, ([mac, label]) => (
                <option key={mac} value={mac} disabled={rows.some((r) => canonicalMAC(r.mac) === mac)}>{label}</option>
              ))}
            </select>
          )}
          <button type="button" disabled={busy} onClick={() => change([...rows, { mac: "", port: 0 }])}>{t("Enter MAC address")}</button>
        </div>
        {rows.map((row, i) => (
          <div className="ms-wide nas-row" key={i}>
            <label>
              {t("MAC address")}
              <input className="mono" required disabled={busy} autoFocus={!row.mac} value={row.mac} placeholder="02:00:00:00:01:02"
                onChange={(e) => change(rows.map((r, n) => n === i ? { ...r, mac: e.target.value } : r))} />
            </label>
            <label>
              {t("LAN number")}
              <input type="number" min={1} max={256} placeholder={t("Unknown")} disabled={busy} value={row.port || ""}
                onChange={(e) => change(rows.map((r, n) => n === i ? { ...r, port: Number(e.target.value) } : r))} />
            </label>
            <button type="button" disabled={busy} aria-label={t("Remove address {mac}", { mac: row.mac })}
              onClick={() => change(rows.filter((_, n) => n !== i))}>{t("Remove")}</button>
          </div>
        ))}
        <p className="ms-wide muted small">{t("Rackward uses these matches from the next scan and skips any that conflict with discovery. Nothing changes in DSM or on the switch.")}</p>
        {(stale || err) && <p className="ms-wide error" role="alert">{stale ? t("The matches changed. Close this window and open it again.") : err}</p>}
        <div className="ms-wide svc-actions">
          <button type="submit" className="primary" disabled={busy || stale || JSON.stringify(initial) === JSON.stringify(rows)}>
            {busy ? t("Saving…") : rows.length ? t("Save") : t("Remove all matches")}
          </button>
          <button type="button" disabled={busy} onClick={onClose}>{t("Cancel")}</button>
        </div>
      </form>
    </Modal>
  );
}
