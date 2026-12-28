// The panel beside the racks in View mode (decision 0111): the selected
// hardware (health, power, cables, guests), or what needs a look when nothing
// is selected. It only shows data the page already has.
import { useState } from "react";
import type { PowerMeter, PowerReport, Rack, RackItem, TopoNode } from "./api";
import { statusOf } from "./DeviceNodeView";
import { speedText } from "./cables";
import { modelText, onShelf, sideOf, troubleOf, usedUnits } from "./rackView";
import type { Preset } from "./hardware";
import { Icon } from "./Icons";
import { duration, watts } from "./PowerPage";
import type { Wire, WireEnd } from "./RackCables";
import { href } from "./route";
import { useCanEdit } from "./role";

const statusText = { up: "Up", down: "Down", unknown: "Status unknown", nodata: "No data", gone: "Not seen any more" };
const upsText: Record<string, string> = { online: "On mains", on_battery: "On battery", bypass: "Bypass", off: "Output off" };
const FEW = 8;

export function RackInspector({ item, rack, node, preset, wires, routeText, power, ups, mgmt, place, endText, onPick, onClose, onEdit, onMove, onDuplicate, onMap }: {
  item: RackItem;
  rack: Rack;
  node?: TopoNode;
  preset: Preset;
  wires: Wire[]; // every wire drawn
  routeText: (w: Wire) => string; // the whole run a wire belongs to, in one line
  power: PowerReport | null;
  ups?: PowerMeter;
  mgmt?: { kind: string; on: boolean; name?: string }; // its iLO / iDRAC, when one is set
  place: string; // "U4–U5"
  endText: (e: WireEnd) => { name: string; port: string };
  onPick: (item: number) => void;
  onClose: () => void;
  onEdit: () => void;
  onMove: () => void;
  onDuplicate: () => void;
  /** Make it a device on the map; absent for what can't be one (a shelf, a panel). */
  onMap?: () => void;
}) {
  const [all, setAll] = useState(false);
  const edits = useCanEdit();
  const name = item.label || node?.name || item.model || preset.name;
  const st = node ? statusOf(node) : undefined;
  const trouble = node ? troubleOf(node, ups) : "";
  const model = modelText(item, preset, node);
  const vendor = !item.model && node?.vendor && !model.toLowerCase().startsWith(node.vendor.toLowerCase()) ? `${node.vendor} ` : "";
  const mine = wires
    .filter((w) => w.a.item === item.id || w.b?.item === item.id)
    .map((w) => (w.a.item === item.id ? { w, here: w.a, there: w.b } : { w, here: w.b!, there: w.a as WireEnd | undefined }))
    .map((x) => ({ ...x, port: endText(x.here).port }))
    .sort((x, y) => x.port.localeCompare(y.port, undefined, { numeric: true }));
  const on = onShelf(rack, item.id);
  const is = (x: { device_id?: string; rack_item_id?: number }) => (!!node && x.device_id === node.id) || x.rack_item_id === item.id;
  const draw = power?.devices?.find(is);
  const feeds = [...(power?.ups ?? []), ...(power?.meters ?? [])].flatMap((m) =>
    m.kind === "server" || m.kind === "ups" ? [] : (m.powers ?? []).filter(is).map((t) => ({ from: `${m.device_name}${t.outlet ? `, outlet ${t.outlet}` : ""}`, watts: t.watts })),
  );
  const behind = (draw?.ups ?? []).map((k) => power?.ups?.find((u) => `ups:${u.device_id}/${u.name}` === k)?.device_name).filter(Boolean);
  const out = ups?.draw_w ?? power?.meters?.find((m) => m.kind !== "server" && !!node && m.device_id === node.id)?.draw_w;
  const load = draw?.watts ?? out;
  return (
    <aside className="card rk-insp sel" aria-label={`Details of ${name}`}>
      <header>
        <div>
          <h3>{name}</h3>
          <p className="muted small">
            {vendor}
            {model}
            {node?.mgmt_ip ? ` · ${node.mgmt_ip}` : ""}
          </p>
        </div>
        <button className="icon-btn ghost" onClick={onClose} title="Close (Esc)" aria-label="Close">
          <Icon name="close" size={16} />
        </button>
      </header>
      {st ? (
        <p className="rk-insp-state">
          <span className={`dot dot-${st}`} /> {statusText[st]}
          {trouble && st === "up" && <span className="badge badge-warn">{trouble}</span>}
        </p>
      ) : (
        <p className="muted small">Not linked to a device, so it isn't on the map and there is no live status.{edits && (onMap ? " Edit it to link one, or add it to the map." : " Edit it to link one.")}</p>
      )}
      <dl className="rk-insp-tiles">
        <div>
          <dd>{place}</dd>
          <dt>
            {rack.name}
            {item.shelf_id ? ", on a shelf" : sideOf(item) === "rear" ? ", rear" : ""}
          </dt>
        </div>
        {load !== undefined && (
          <div>
            <dd>{watts(load, draw?.watts !== undefined ? draw.estimated : ups?.estimated)}</dd>
            <dt>{draw?.watts !== undefined ? "drawn now" : "delivered now"}</dt>
          </div>
        )}
        {node?.guests && (
          <div>
            <dd>
              {node.guests.running} / {node.guests.total}
            </dd>
            <dt>guests running</dt>
          </div>
        )}
      </dl>
      {on.length > 0 && (
        <section>
          <h4>On it ({on.length})</h4>
          <ul className="rk-insp-rows">
            {on.map((it) => (
              <li key={it.id}>
                <button className="linklike" onClick={() => onPick(it.id)}>
                  {endText({ item: it.id, port: "" }).name}
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {mine.length > 0 && (
        <section>
          <h4>Cables ({mine.length})</h4>
          <ul className="rk-insp-rows">
            {(all ? mine : mine.slice(0, FEW)).map(({ w, port, there }) => {
              const to = there && endText(there);
              return (
                <li key={w.key} title={routeText(w)}>
                  <span>{port}</span>
                  <span className={w.down ? "bad" : "muted"}>
                    {there && to ? (
                      <button className="linklike" onClick={() => onPick(there.item)}>
                        {to.name}
                      </button>
                    ) : (
                      w.exit
                    )}
                    {to ? ` ${to.port}` : ""}
                    {w.down ? " · down" : w.speed ? ` · ${speedText(w.speed)}` : ""}
                  </span>
                </li>
              );
            })}
          </ul>
          {mine.length > FEW && (
            <button className="linklike small" onClick={() => setAll(!all)}>
              {all ? "Show fewer" : `Show all ${mine.length}`}
            </button>
          )}
        </section>
      )}
      {(ups || feeds.length > 0 || behind.length > 0) && (
        <section>
          <h4>Power</h4>
          <ul className="rk-insp-rows">
            {ups && (
              <li>
                <span>{upsText[ups.state ?? ""] ?? "UPS state unknown"}</span>
                <span className="muted">
                  {[ups.charge_pct !== undefined && `battery ${Math.round(ups.charge_pct)}%`, ups.runtime_s !== undefined && `${duration(ups.runtime_s)} left`].filter(Boolean).join(" · ")}
                </span>
              </li>
            )}
            {feeds.map((f) => (
              <li key={f.from}>
                <span>{f.from}</span>
                <span className="muted">{watts(f.watts)}</span>
              </li>
            ))}
            {behind.length > 0 && (
              <li>
                <span>Behind UPS</span>
                <span className="muted">{behind.join(", ")}</span>
              </li>
            )}
          </ul>
        </section>
      )}
      {mgmt?.name && (
        <section>
          <h4>Management</h4>
          <ul className="rk-insp-rows">
            <li>
              <span>{mgmt.kind}</span>
              <span className="muted">
                {mgmt.name} · {mgmt.on ? "up" : "not up"}
              </span>
            </li>
          </ul>
        </section>
      )}
      <div className="rk-insp-acts">
        {node && (
          <a className="button primary" href={href({ page: "device", id: node.id })}>
            Open device
          </a>
        )}
        {edits && !node && !item.device_id && onMap && (
          <button className="primary" onClick={onMap} title="Make it a device, so cables can go to it on the map">
            Add to map…
          </button>
        )}
        {edits && (
          <>
            <button onClick={onEdit}>Edit</button>
            <button onClick={onMove} title="Switch to Arrange, where hardware can be dragged">
              Move
            </button>
            <button onClick={onDuplicate} title="Another one like it, not linked to a device">
              Duplicate
            </button>
          </>
        )}
      </div>
    </aside>
  );
}

/** With nothing selected: each rack's space and power, and what needs a look. */
export function RackOverview({ racks, byId, ups, power, nameOf, onPick }: {
  racks: Rack[];
  byId: Map<string, TopoNode>;
  ups: Map<string, PowerMeter>;
  power: PowerReport | null;
  nameOf: (it: RackItem) => string;
  onPick: (item: number) => void;
}) {
  const trouble = racks.flatMap((r) =>
    r.items.flatMap((it) => {
      const n = it.device_id ? byId.get(it.device_id) : undefined;
      const t = n ? troubleOf(n, ups.get(n.id)) : "";
      return n && t ? [{ it, t, bad: !n.present || n.status === "down" }] : [];
    }),
  );
  const linked = racks.some((r) => r.items.some((it) => it.device_id));
  return (
    <aside className="card rk-insp" aria-label="Racks at a glance">
      <h3>At a glance</h3>
      <ul className="rk-insp-rows">
        {racks.map((r) => {
          const w = power?.racks?.find((x) => x.id === r.id)?.total;
          return (
            <li key={r.id}>
              <span>{r.name}</span>
              <span className="muted">
                {r.units - usedUnits(r)} of {r.units} {r.form === "box" ? "holes" : "U"} free
                {w && w.meters > 0 ? ` · ${watts(w.watts, w.estimated)}` : ""}
              </span>
            </li>
          );
        })}
      </ul>
      {linked && (
        <section>
          <h4>Needs a look</h4>
          {trouble.length === 0 ? (
            <p className="muted small">Nothing: no linked device is down or has a warning.</p>
          ) : (
            <ul className="rk-insp-rows">
              {trouble.map(({ it, t, bad }) => (
                <li key={it.id}>
                  <button className="linklike" onClick={() => onPick(it.id)}>
                    {nameOf(it)}
                  </button>
                  <span className={bad ? "bad" : "warn-text"}>{t}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
      <p className="rk-hint">Point at a cable to see its whole route. Click any hardware to see its health, power and cables. Click a lit port to open it.</p>
    </aside>
  );
}
