// The panel beside the racks in View mode (decision 0111): the selected
// hardware (health, power, cables, guests), or what needs a look when nothing
// is selected. Only the selected server loads its guest list.
import { useEffect, useState } from "react";
import { api, guestWord, type DeviceDetail, type HomeRoom, type Ports, type PowerMeter, type PowerReport, type Rack, type RackItem, type TopoNode } from "./api";
import { hypervisorRole } from "./hostRoles";
import { statusOf } from "./DeviceNodeView";
import { speedText } from "./cables";
import { t, tc, tr } from "./i18n";
import { modelText, onShelf, panelName, sideOf, troubleOf, usedUnits } from "./rackView";
import type { Preset } from "./hardware";
import { isDin, rails, thingsOn } from "./boxView";
import { Icon } from "./Icons";
import { duration, watts } from "./PowerPage";
import type { Wire, WireEnd } from "./RackCables";
import { href, navigate } from "./route";
import { HardwareViews } from "./HardwareViews";
import { isGear } from "./gear";
import { useCanEdit } from "./role";

const statusText = { up: tc("status", "Up"), down: tc("status", "Down"), unknown: tr("Status unknown"), nodata: tr("No data"), gone: tr("Not seen any more") };
const upsText: Record<string, string> = { online: tr("On mains"), on_battery: tr("On battery"), bypass: tr("Bypass"), off: tr("Output off") };
const FEW = 8;

export function Hypervisor({ device }: { device: DeviceDetail }) {
  const role = hypervisorRole(device, device.guests);
  const [all, setAll] = useState(false);
  if (!role) return null;
  return (
    <section>
      <h4>{t("Hypervisor")}</h4>
      <a href={href({ page: "device", id: device.id })}>{[role.platform, device.name].filter(Boolean).join(" · ")}</a>
      {role.guests.length > 0 && (
        <ul className="rk-insp-rows">
          {(all ? role.guests : role.guests.slice(0, FEW)).map((g) => (
            <li key={g.id}>
              <a href={href({ page: "device", id: g.id })}>
                <span className={`dot dot-${g.status}`} /> {g.name}
              </a>
              <span className="muted">{guestWord[g.guest_kind ?? ""]}</span>
            </li>
          ))}
        </ul>
      )}
      {role.guests.length > FEW && (
        <button className="linklike small" onClick={() => setAll(!all)}>
          {all ? tr("Show fewer") : tr("Show all {n}", { n: role.guests.length })}
        </button>
      )}
    </section>
  );
}

function ServerGuests({ id, scan }: { id: string; scan: number }) {
  const [device, setDevice] = useState<DeviceDetail>();
  useEffect(() => {
    let current = true;
    api.device(id).then((d) => current && setDevice(d), () => current && setDevice(undefined));
    return () => { current = false; };
  }, [id, scan]);
  return device?.id === id ? <Hypervisor device={device} /> : null;
}

export function RackInspector({ scan, item, rack, node, preset, wires, routeText, power, ups, mgmt, place, endText, onPick, onClose, onEdit, onMove, onDuplicate, onMap, live }: {
  scan: number;
  item: RackItem;
  rack: Pick<Rack, "name" | "items">; // or the room it is in
  node?: TopoNode;
  live?: Ports;
  preset: Preset;
  wires: Wire[]; // every wire drawn
  routeText: (w: Wire) => string; // the whole run a wire belongs to, in one line
  power: PowerReport | null;
  ups?: PowerMeter;
  mgmt?: { kind: string; on: boolean; name?: string }; // its iLO / iDRAC, when one is set
  place: string; // "U4–U5", "TV stand"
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
  const hardware = node?.kind === "server" && (item.model || node.model_name || node.model);
  const name = panelName(item, item.label || hardware || node?.name || item.model || preset.name);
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
    m.kind === "server" || m.kind === "ups" ? [] : (m.powers ?? []).filter(is).map((t) => ({ from: t.outlet ? tr("{name}, outlet {n}", { name: m.device_name, n: t.outlet }) : m.device_name, watts: t.watts })),
  );
  const behind = (draw?.ups ?? []).map((k) => power?.ups?.find((u) => `ups:${u.device_id}/${u.name}` === k)?.device_name).filter(Boolean);
  const out = ups?.draw_w ?? power?.meters?.find((m) => m.kind !== "server" && !!node && m.device_id === node.id)?.draw_w;
  const load = draw?.watts ?? out;
  return (
    <aside className="card rk-insp sel" aria-label={tr("Details of {name}", { name })}>
      <header>
        <div>
          <h3>{name}</h3>
          <p className="muted small">
            {hardware && name === hardware ? node.name : vendor + model}
            {node?.mgmt_ip ? ` · ${node.mgmt_ip}` : ""}
          </p>
        </div>
        <button className="icon-btn ghost" onClick={onClose} title={tr("Close (Esc)")} aria-label={tr("Close")}>
          <Icon name="close" size={16} />
        </button>
      </header>
      {st ? (
        <p className="rk-insp-state">
          <span className={`dot dot-${st}`} /> {statusText[st]}
          {trouble && st === "up" && <span className="badge badge-warn">{trouble}</span>}
        </p>
      ) : (
        <p className="muted small">{tr("Not linked to a device, so it isn't on the map and there is no live status.")}
          {edits && ` ${onMap ? tr("Edit it to link one, or add it to the map.") : tr("Edit it to link one.")}`}</p>
      )}
      {/* A plain drawing looks like something in a rack: in a room only a chosen look or model is shown. */}
      {(!item.room_id || item.preset || item.gear || isGear(preset)) && <HardwareViews item={item} node={node} preset={preset} live={live} mgmt={mgmt} ups={ups}
        onSelect={node ? (port) => navigate({ page: "device", id: node.id, port }) : undefined} />}
      <dl className="rk-insp-tiles">
        <div>
          <dd>{place || rack.name}</dd>
          <dt>
            {place ? rack.name : tr("room")}
            {item.shelf_id ? `, ${tr("on a shelf")}` : sideOf(item) === "rear" ? `, ${tr("rear")}` : ""}
          </dt>
        </div>
        {load !== undefined && (
          <div>
            <dd>{watts(load, draw?.watts !== undefined ? draw.estimated : ups?.estimated)}</dd>
            <dt>{draw?.watts !== undefined ? tr("drawn now") : tr("delivered now")}</dt>
          </div>
        )}
        {node?.guests && (
          <div>
            <dd>
              {node.guests.running} / {node.guests.total}
            </dd>
            <dt>{tr("guests running")}</dt>
          </div>
        )}
      </dl>
      {on.length > 0 && (
        <section>
          <h4>{tr("On it ({n})", { n: on.length })}</h4>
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
          <h4>{tr("Cables ({n})", { n: mine.length })}</h4>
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
                    {w.down ? ` · ${tc("cable", "down")}` : w.speed ? ` · ${speedText(w.speed)}` : ""}
                  </span>
                </li>
              );
            })}
          </ul>
          {mine.length > FEW && (
            <button className="linklike small" onClick={() => setAll(!all)}>
              {all ? tr("Show fewer") : tr("Show all {n}", { n: mine.length })}
            </button>
          )}
        </section>
      )}
      {(ups || feeds.length > 0 || behind.length > 0) && (
        <section>
          <h4>{tr("Power")}</h4>
          <ul className="rk-insp-rows">
            {ups && (
              <li>
                <span>{upsText[ups.state ?? ""] ?? tr("UPS state unknown")}</span>
                <span className="muted">
                  {[ups.charge_pct !== undefined && tr("battery {n}%", { n: Math.round(ups.charge_pct) }), ups.runtime_s !== undefined && tr("{time} left", { time: duration(ups.runtime_s) })].filter(Boolean).join(" · ")}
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
                <span>{tr("Behind UPS")}</span>
                <span className="muted">{behind.join(", ")}</span>
              </li>
            )}
          </ul>
        </section>
      )}
      {mgmt?.name && (
        <section>
          <h4>{tr("Management")}</h4>
          <ul className="rk-insp-rows">
            <li>
              <span>{mgmt.kind}</span>
              <span className="muted">
                {mgmt.name} · {mgmt.on ? tc("status", "up") : tr("not up")}
              </span>
            </li>
          </ul>
        </section>
      )}
      {node?.kind === "server" && <ServerGuests key={node.id} id={node.id} scan={scan} />}
      <div className="rk-insp-acts">
        {node && (
          <a className="button primary" href={href({ page: "device", id: node.id })}>
            {tr("Open device")}
          </a>
        )}
        {edits && !node && !item.device_id && onMap && (
          <button className="primary" onClick={onMap} title={tr("Make it a device, so cables can go to it on the map")}>
            {tr("Add to map…")}
          </button>
        )}
        {edits && (
          <>
            <button onClick={onEdit}>{tr("Edit")}</button>
            <button onClick={onMove} title={tr("Switch to Arrange, where hardware can be dragged")}>
              {tr("Move")}
            </button>
            <button onClick={onDuplicate} title={tr("Another one like it, not linked to a device")}>
              {tr("Duplicate")}
            </button>
          </>
        )}
      </div>
    </aside>
  );
}

/** With nothing selected: each rack's space and power, and what needs a look. */
export function RackOverview({ racks, rooms, byId, ups, power, nameOf, onPick }: {
  racks: Rack[];
  rooms: HomeRoom[];
  byId: Map<string, TopoNode>;
  ups: Map<string, PowerMeter>;
  power: PowerReport | null;
  nameOf: (it: RackItem) => string;
  onPick: (item: number) => void;
}) {
  const trouble = [...racks, ...rooms].flatMap((r) =>
    r.items.flatMap((it) => {
      const n = it.device_id ? byId.get(it.device_id) : undefined;
      const t = n ? troubleOf(n, ups.get(n.id)) : "";
      return n && t ? [{ it, t, bad: !n.present || n.status === "down" }] : [];
    }),
  );
  const linked = [...racks, ...rooms].some((r) => r.items.some((it) => it.device_id));
  return (
    <aside className="card rk-insp" aria-label={tr("Racks at a glance")}>
      <h3>{tr("At a glance")}</h3>
      <ul className="rk-insp-rows">
        {racks.map((r) => {
          const w = power?.racks?.find((x) => x.id === r.id)?.total;
          return (
            <li key={r.id}>
              <span>{r.name}</span>
              <span className="muted">
                {isDin(r) ? tr("{n} on {rails}", { n: thingsOn(r), rails: rails(r.units) }) : r.form === "box" ? tr("{n} of {total} holes free", { n: r.units - usedUnits(r), total: r.units }) : tr("{n} of {total} U free", { n: r.units - usedUnits(r), total: r.units })}
                {w && w.meters > 0 ? ` · ${watts(w.watts, w.estimated)}` : ""}
              </span>
            </li>
          );
        })}
      </ul>
      {linked && (
        <section>
          <h4>{tr("Needs a look")}</h4>
          {trouble.length === 0 ? (
            <p className="muted small">{tr("Nothing: no linked device is down or has a warning.")}</p>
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
      <p className="rk-hint">{tr("Point at a cable to see its whole route. Click any hardware to see its health, power and cables. Click a lit port to open it.")}</p>
    </aside>
  );
}
