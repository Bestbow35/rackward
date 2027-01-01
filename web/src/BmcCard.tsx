// The "Management" section for a device (decision 0019): its iLO / iDRAC, or
// the server it is the iLO / iDRAC of, and the pickers to say so. Used by the
// map's side panel and the device page.
import { useEffect, useState } from "react";
import { api, type BMCHost, type BMCRef, type RackItem, type TopoNode } from "./api";
import { bmcKind, controllerCandidates, controllerKind, hostCandidates, hostName, maybeBmc, type HostChoice } from "./bmc";
import { useGear } from "./gear";
import { placementMessage } from "./RackPlacement";
import { tr } from "./i18n";
import { rich } from "./rich";
import { holders } from "./rooms";
import { href } from "./route";
import { useCanEdit } from "./role";
import { statusWord } from "./status";

export interface BmcSubject {
  id: string;
  name: string;
  kind: string;
  vendor?: string;
  model?: string;
  model_name?: string;
  bmc?: BMCRef;
  bmc_of?: BMCHost;
}

const serverish = (kind: string) => kind === "server" || kind === "nas";

/** Whether its management is worth a section near the top; for any other device it is a question at the end. */
export const showsBmc = (d: BmcSubject) => serverish(d.kind) || !!d.bmc || !!d.bmc_of || maybeBmc(d);

export function BmcCard({ d, nodes: given, onChanged, onDevice }: {
  d: BmcSubject;
  nodes?: TopoNode[];
  onChanged: (set?: { ctl: string; host?: string }) => void;
  onDevice?: (id: string) => void; // show a device (on the map); else link to its page
}) {
  useGear(); // which rack hardware has a management port
  const [pick, setPick] = useState<"" | "ctl" | "host">("");
  const [nodes, setNodes] = useState<TopoNode[]>(given ?? []);
  const [items, setItems] = useState<{ it: RackItem; rack: string }[]>([]);
  const [choice, setChoice] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const edits = useCanEdit();

  // Load what the pickers need the first time one opens.
  useEffect(() => {
    if (!pick) return;
    if (!given) api.topology().then((t) => setNodes(t.nodes)).catch(() => undefined);
    api
      .racks()
      .then((r) => setItems(holders(r.racks, r.rooms ?? []).flatMap((h) => h.items.map((it) => ({ it, rack: h.name })))))
      .catch(() => undefined);
  }, [pick, given]);
  useEffect(() => setNodes(given ?? []), [given]);

  const run = async (f: () => Promise<unknown>, set?: { ctl: string; host?: string }) => {
    setBusy(true);
    setErr("");
    try {
      await f();
      setPick("");
      setChoice("");
      onChanged(set);
    } catch (x) {
      setErr(x instanceof Error ? placementMessage(x.message) : String(x));
    } finally {
      setBusy(false);
    }
  };

  const kindHere = d.bmc ? bmcKind(d.vendor, d.model, d.bmc.vendor) : d.bmc_of ? controllerKind(d.bmc_of, d) : bmcKind(d.vendor, d.model, d.name);
  const link = (id: string, text: string) =>
    onDevice ? (
      <button className="linklike" onClick={() => onDevice(id)}>
        {text}
      </button>
    ) : (
      <a href={href({ page: "device", id })}>{text}</a>
    );

  const mounted = new Set(items.map(({ it }) => it.device_id));
  const ctlChoices = pick === "ctl"
    ? controllerCandidates({ id: d.id, vendor: d.vendor, name: d.name, model: d.model }, nodes.filter((n) => !mounted.has(n.id) || n.id === d.bmc?.device_id))
    : [];
  const rackOf = new Map(items.map((x) => [x.it.id, x.rack]));
  const hostChoices: HostChoice[] =
    pick === "host"
      ? hostCandidates(d, nodes, items.map((x) => x.it), (it) => rackOf.get(it.id) ?? tr("a rack"))
      : [];

  const save = () => {
    if (pick === "ctl" && choice) return run(() => api.setBmc(choice, { host_device_id: d.id }), { ctl: choice, host: d.id });
    const h = hostChoices.find((c) => c.key === choice);
    if (pick === "host" && h)
      return run(() => api.setBmc(d.id, h.host), { ctl: d.id, host: "host_device_id" in h.host ? h.host.host_device_id : undefined });
  };

  if (!edits && !d.bmc && !d.bmc_of) return null; // only the question whose it is
  return (
    <section className="sp-sec bmc-sec">
      <h3>{tr("Management")}</h3>
      {d.bmc ? (
        <div className="bmc-row">
          <span className="bmc-chip">{kindHere}</span>
          <span className="bmc-what">
            {link(d.bmc.device_id, d.bmc.name)}
            <small className="muted">
              <span className={`dot dot-${d.bmc.status}`} /> {statusWord(d.bmc.status)}
              {d.bmc.mgmt_ip && d.bmc.mgmt_ip !== d.bmc.name ? ` · ${d.bmc.mgmt_ip}` : ""}
            </small>
          </span>
          <span className="bmc-actions">
            {d.bmc.mgmt_ip && (
              <a className="button small" href={`https://${d.bmc.mgmt_ip}`} target="_blank" rel="noreferrer noopener" title={tr("Open the {kind} web page", { kind: kindHere })}>
                {tr("Open {what}", { what: kindHere })} ↗
              </a>
            )}
            {edits && (
              <>
                <button className="small" onClick={() => (setPick("ctl"), setChoice(d.bmc!.device_id))}>
                  {tr("Change")}
                </button>
                <button className="small" disabled={busy} onClick={() => void run(() => api.clearBmc(d.bmc!.device_id))}>
                  {tr("Remove")}
                </button>
              </>
            )}
          </span>
        </div>
      ) : d.bmc_of ? (
        <div className="bmc-row">
          <span className="bmc-chip">{kindHere}</span>
          <span className="bmc-what">
            <span>
              {rich("The {kind} of {host}", { kind: kindHere, host: d.bmc_of.device_id ? link(d.bmc_of.device_id, hostName(d.bmc_of)) : <strong>{hostName(d.bmc_of)}</strong> })}
            </span>
            {!d.bmc_of.device_id && <small className="muted">{tr("a server in a rack that isn't on the network")}</small>}
          </span>
          {edits && <span className="bmc-actions">
            <button className="small" onClick={() => setPick("host")}>
              {tr("Change")}
            </button>
            <button className="small" disabled={busy} onClick={() => void run(() => api.clearBmc(d.id))} title={tr("This device isn't a management controller")}>
              {tr("Not a controller")}
            </button>
          </span>}
        </div>
      ) : serverish(d.kind) ? (
        <div className="bmc-row empty">
          <span className="muted">{tr("No {kind} set for this server.", { kind: kindHere === "BMC" ? "iLO / iDRAC" : kindHere })}</span>
          {!pick && <button onClick={() => setPick("ctl")}>{tr("Set its {kind}…", { kind: kindHere === "BMC" ? "iLO / iDRAC" : kindHere })}</button>}
        </div>
      ) : (
        <div className="bmc-row empty">
          {maybeBmc(d) && <span className="muted">{tr("{vendor}: this may be a server's {kind}.", { vendor: d.vendor ?? "", kind: kindHere })}</span>}
          {!pick && (
            <button className={maybeBmc(d) ? "" : "linklike small"} onClick={() => setPick("host")}>
              {maybeBmc(d) ? tr("It's the {kind} of…", { kind: kindHere }) : tr("Is this an iLO / iDRAC? Say whose…")}
            </button>
          )}
        </div>
      )}

      {pick && (
        <div className="bmc-pick">
          <label>
            {pick === "ctl" ? tr("Which device is this server's {kind}?", { kind: kindHere === "BMC" ? "iLO / iDRAC" : kindHere }) : tr("Which server is this the {kind} of?", { kind: kindHere })}
            <select value={choice} onChange={(e) => setChoice(e.target.value)} autoFocus>
              <option value="">{tr("Choose…")}</option>
              {pick === "ctl" ? (
                <>
                  {ctlChoices.some((c) => c.suggested) && (
                    <optgroup label={tr("Likely")}>
                      {ctlChoices
                        .filter((c) => c.suggested)
                        .map(({ n }) => (
                          <option key={n.id} value={n.id}>
                            {n.name}
                            {n.mgmt_ip && n.mgmt_ip !== n.name ? ` · ${n.mgmt_ip}` : ""}
                            {n.vendor ? ` · ${n.vendor}` : ""}
                          </option>
                        ))}
                    </optgroup>
                  )}
                  <optgroup label={tr("Other devices")}>
                    {ctlChoices
                      .filter((c) => !c.suggested)
                      .map(({ n }) => (
                        <option key={n.id} value={n.id}>
                          {n.name}
                          {n.mgmt_ip && n.mgmt_ip !== n.name ? ` · ${n.mgmt_ip}` : ""}
                          {n.vendor ? ` · ${n.vendor}` : ""}
                        </option>
                      ))}
                  </optgroup>
                </>
              ) : (
                <>
                  {hostChoices.some((c) => c.suggested) && (
                    <optgroup label={tr("Likely")}>
                      {hostChoices
                        .filter((c) => c.suggested)
                        .map((c) => (
                          <option key={c.key} value={c.key}>
                            {c.label}
                          </option>
                        ))}
                    </optgroup>
                  )}
                  <optgroup label={tr("Servers")}>
                    {hostChoices
                      .filter((c) => !c.suggested)
                      .map((c) => (
                        <option key={c.key} value={c.key}>
                          {c.label}
                        </option>
                      ))}
                  </optgroup>
                </>
              )}
            </select>
          </label>
          <p className="muted small">
            {pick === "ctl"
              ? tr("Pick the device the switch sees on the management port (often a client with the server's brand).")
              : tr("A server that's off still counts: pick it from your racks. Its rack drawing gets this as its management port.")}
          </p>
          {err && (
            <p className="error" role="alert">
              {err}
            </p>
          )}
          <span className="row">
            <button className="primary" disabled={busy || !choice} onClick={() => void save()}>
              {tr("Save")}
            </button>
            <button onClick={() => (setPick(""), setChoice(""), setErr(""))}>{tr("Cancel")}</button>
          </span>
        </div>
      )}
      {!pick && err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
    </section>
  );
}
