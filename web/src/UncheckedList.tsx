// Running containers that aren't checked, and ports added by hand (decision
// 0125): the list under the Services table, and the device page's part of it.
import { useEffect, useState, type FormEvent } from "react";
import { api, type AddedPortDTO, type RemovedService, type UncheckedDTO } from "./api";
import { tc, tn, tr } from "./i18n";
import { href } from "./route";
import { addedText, canCheckPort, uncheckedDetail, uncheckedGroups } from "./unchecked";
import { forAdmins, useCanEdit } from "./role";

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** While a port added just now is being looked at, ask again: nothing else may change on the page. */
export function useLooking(looking: boolean, reload: () => void) {
  useEffect(() => {
    if (!looking) return;
    const t = window.setInterval(reload, 5000);
    return () => window.clearInterval(t);
  }, [looking, reload]);
}

/** A button that asks for a port; Rackward looks there within half a minute. */
export const CheckPort = forAdmins(AskPort);
function AskPort({ deviceId, name, label, onChanged }: { deviceId: string; name: string; label: string; onChanged: () => void }) {
  const [open, setOpen] = useState(false);
  const [port, setPort] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const close = () => (setOpen(false), setPort(""), setErr(""));
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      await api.addServicePort(deviceId, Number(port));
      close();
      onChanged();
    } catch (x) {
      setErr(message(x));
    } finally {
      setBusy(false);
    }
  };
  if (!open) {
    return (
      <button type="button" className="linklike small" onClick={() => setOpen(true)}>
        {label}
      </button>
    );
  }
  return (
    <form className="svc-port" onSubmit={(e) => void submit(e)} onKeyDown={(e) => e.key === "Escape" && close()}>
      <input
        type="number"
        min={1}
        max={65535}
        required
        autoFocus
        placeholder={tr("Port")}
        aria-label={tr("Port of {name}", { name })}
        value={port}
        onChange={(e) => setPort(e.target.value)}
      />
      <button className="primary" disabled={busy}>
        {tc("button", "Check")}
      </button>
      <button type="button" onClick={close}>
        {tr("Cancel")}
      </button>
      {err && <span className="error small">{err}</span>}
    </form>
  );
}

/** Ports added by hand where no service was found (yet), each with a way out. */
export function AddedPorts({ deviceId, ports, onChanged }: { deviceId: string; ports: AddedPortDTO[]; onChanged: () => void }) {
  const edits = useCanEdit();
  const [err, setErr] = useState("");
  const remove = async (port: number) => {
    try {
      await api.removeServicePort(deviceId, port);
      setErr("");
      onChanged();
    } catch (e) {
      setErr(message(e));
    }
  };
  return (
    <>
      {ports.map((p) => (
        <span key={p.port} className="svc-added small">
          <span className="muted">{addedText(p)}</span>
          {edits && (
            <button type="button" className="linklike small" aria-label={tr("Remove port {port}", { port: p.port })} onClick={() => void remove(p.port)}>
              {tr("Remove")}
            </button>
          )}
        </span>
      ))}
      {err && <span className="error small">{err}</span>}
    </>
  );
}

/** Running containers without a service: closed, since most are meant to have none. */
export function Unchecked({ list, filter, canAdd, onChanged }: { list: UncheckedDTO[]; filter: string; canAdd: boolean; onChanged: () => void }) {
  const groups = uncheckedGroups(list, filter);
  const n = groups.reduce((sum, g) => sum + g.items.length, 0);
  if (n === 0) return null;
  return (
    <details className="svc-unchecked">
      <summary>{tn(n, "{n} running container isn't checked", "{n} running containers aren't checked")}</summary>
      {groups.map((g) => (
        <div key={g.reason}>
          <p className="small">{g.why}</p>
          <ul>
            {g.items.map((u) => (
              <li key={u.device_id}>
                <a className="linklike" href={href({ page: "device", id: u.device_id })}>
                  {u.name}
                </a>
                <span className="muted small">{[u.host_name, uncheckedDetail(u)].filter(Boolean).join(" · ")}</span>
                <AddedPorts deviceId={u.device_id} ports={u.added ?? []} onChanged={onChanged} />
                {canAdd && canCheckPort(u) && <CheckPort deviceId={u.device_id} name={u.name} label={tr("Check a port…")} onChanged={onChanged} />}
              </li>
            ))}
          </ul>
        </div>
      ))}
    </details>
  );
}

/** Services removed by hand (decision 0135): discovery leaves them alone until they're brought back. */
export const RemovedServices = forAdmins(Removed);
function Removed({ list, filter, onChanged }: { list: RemovedService[]; filter: string; onChanged: () => void }) {
  const [err, setErr] = useState("");
  const [back, setBack] = useState("");
  const q = filter.trim().toLowerCase();
  const shown = list.filter((r) => q === "" || [r.device_name, r.name, String(r.port)].some((x) => x.toLowerCase().includes(q)));
  const restore = async (r: RemovedService) => {
    try {
      await api.restoreService(r.device_id, r.port, r.host);
      setErr("");
      setBack(tr("{name} on {device} is back in the list once it answers, usually within a minute.", { name: r.name, device: r.device_name }));
      onChanged();
    } catch (e) {
      setErr(message(e));
    }
  };
  return (
    <>
      {shown.length > 0 && (
        <details className="svc-unchecked">
          <summary>{tn(shown.length, "{n} removed service", "{n} removed services")}</summary>
          <p className="small">{tr("You removed these, so Rackward doesn't look for them any more.")}</p>
          <ul>
            {shown.map((r) => (
              <li key={`${r.device_id}:${r.port}:${r.host ?? ""}`}>
                <a className="linklike" href={href({ page: "device", id: r.device_id })}>
                  {r.device_name}
                </a>
                <span className="muted small">{r.host || r.name.includes(String(r.port)) ? r.name : tr("{name} · port {port}", { name: r.name, port: r.port })}</span>
                <button type="button" className="linklike small" onClick={() => void restore(r)}>
                  {tr("Bring back")}
                </button>
              </li>
            ))}
          </ul>
        </details>
      )}
      {back && (
        <p className="muted small" role="status">
          {back}
        </p>
      )}
      {err && <p className="error small">{err}</p>}
    </>
  );
}
