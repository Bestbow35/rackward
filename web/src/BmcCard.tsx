// The "Management" section for a device (decision 0019): its iLO / iDRAC, or
// the server it is the iLO / iDRAC of, and the pickers to say so. Used by the
// map's side panel and the device page.
import { useEffect, useState } from "react";
import { api, type BMCHost, type BMCRef, type RackItem, type TopoNode } from "./api";
import { bmcKind, controllerCandidates, controllerKind, hostCandidates, hostName, type HostChoice } from "./bmc";
import { useGear } from "./gear";
import { href } from "./route";
import { useCanEdit } from "./role";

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
const looksLikeBmcVendor = (v?: string) => /dell|hewlett|\bhpe?\b|super ?micro|lenovo|cisco/i.test(v ?? "");

/** Whether its management is worth a section near the top; for any other device it is a question at the end. */
export const showsBmc = (d: BmcSubject) => serverish(d.kind) || !!d.bmc || !!d.bmc_of || looksLikeBmcVendor(d.vendor);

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
    if (pick === "host")
      api
        .racks()
        .then((r) => setItems(r.racks.flatMap((rk) => rk.items.map((it) => ({ it, rack: rk.name })))))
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
      setErr(x instanceof Error ? x.message : String(x));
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

  const ctlChoices = pick === "ctl" ? controllerCandidates({ id: d.id, vendor: d.vendor, name: d.name, model: d.model }, nodes) : [];
  const rackOf = new Map(items.map((x) => [x.it.id, x.rack]));
  const hostChoices: HostChoice[] =
    pick === "host"
      ? hostCandidates(d, nodes, items.map((x) => x.it), (it) => rackOf.get(it.id) ?? "a rack")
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
      <h3>Management</h3>
      {d.bmc ? (
        <div className="bmc-row">
          <span className="bmc-chip">{kindHere}</span>
          <span className="bmc-what">
            {link(d.bmc.device_id, d.bmc.name)}
            <small className="muted">
              <span className={`dot dot-${d.bmc.status}`} /> {d.bmc.status}
              {d.bmc.mgmt_ip && d.bmc.mgmt_ip !== d.bmc.name ? ` · ${d.bmc.mgmt_ip}` : ""}
            </small>
          </span>
          <span className="bmc-actions">
            {d.bmc.mgmt_ip && (
              <a className="button small" href={`https://${d.bmc.mgmt_ip}`} target="_blank" rel="noreferrer noopener" title={`Open the ${kindHere} web page`}>
                Open {kindHere} ↗
              </a>
            )}
            {edits && (
              <>
                <button className="small" onClick={() => (setPick("ctl"), setChoice(d.bmc!.device_id))}>
                  Change
                </button>
                <button className="small" disabled={busy} onClick={() => void run(() => api.clearBmc(d.bmc!.device_id))}>
                  Remove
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
              The {kindHere} of {d.bmc_of.device_id ? link(d.bmc_of.device_id, hostName(d.bmc_of)) : <strong>{hostName(d.bmc_of)}</strong>}
            </span>
            {!d.bmc_of.device_id && <small className="muted">a server in a rack that isn't on the network</small>}
          </span>
          {edits && <span className="bmc-actions">
            <button className="small" onClick={() => setPick("host")}>
              Change
            </button>
            <button className="small" disabled={busy} onClick={() => void run(() => api.clearBmc(d.id))} title="This device isn't a management controller">
              Not a controller
            </button>
          </span>}
        </div>
      ) : serverish(d.kind) ? (
        <div className="bmc-row empty">
          <span className="muted">No {kindHere === "BMC" ? "iLO / iDRAC" : kindHere} set for this server.</span>
          {!pick && <button onClick={() => setPick("ctl")}>Set its {kindHere === "BMC" ? "iLO / iDRAC" : kindHere}…</button>}
        </div>
      ) : (
        <div className="bmc-row empty">
          {looksLikeBmcVendor(d.vendor) && <span className="muted">{d.vendor}: this may be a server's {kindHere}.</span>}
          {!pick && (
            <button className={looksLikeBmcVendor(d.vendor) ? "" : "linklike small"} onClick={() => setPick("host")}>
              {looksLikeBmcVendor(d.vendor) ? `It's the ${kindHere} of…` : "Is this an iLO / iDRAC? Say whose…"}
            </button>
          )}
        </div>
      )}

      {pick && (
        <div className="bmc-pick">
          <label>
            {pick === "ctl" ? `Which device is this server's ${kindHere === "BMC" ? "iLO / iDRAC" : kindHere}?` : `Which server is this the ${kindHere} of?`}
            <select value={choice} onChange={(e) => setChoice(e.target.value)} autoFocus>
              <option value="">Choose…</option>
              {pick === "ctl" ? (
                <>
                  {ctlChoices.some((c) => c.suggested) && (
                    <optgroup label="Likely">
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
                  <optgroup label="Other devices">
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
                    <optgroup label="Likely">
                      {hostChoices
                        .filter((c) => c.suggested)
                        .map((c) => (
                          <option key={c.key} value={c.key}>
                            {c.label}
                          </option>
                        ))}
                    </optgroup>
                  )}
                  <optgroup label="Servers">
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
              ? "Pick the device the switch sees on the management port (often a client with the server's brand)."
              : "A server that's off still counts: pick it from your racks. Its rack drawing gets this as its management port."}
          </p>
          {err && (
            <p className="error" role="alert">
              {err}
            </p>
          )}
          <span className="row">
            <button className="primary" disabled={busy || !choice} onClick={() => void save()}>
              Save
            </button>
            <button onClick={() => (setPick(""), setChoice(""), setErr(""))}>Cancel</button>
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
