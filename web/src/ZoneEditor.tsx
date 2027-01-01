import { useEffect, useMemo, useRef, useState } from "react";
import type { MapZone, TopoNode } from "./api";
import { t, tn } from "./i18n";
import { Icon } from "./Icons";
import { KindIcon } from "./KindIcon";
import { ancestors, zonePath, zoneTree } from "./mapZones";
import "./zoneEditor.css";

const colors = {
  blue: t("Blue"), teal: t("Teal"), amber: t("Amber"),
  purple: t("Purple"), rose: t("Rose"), slate: t("Slate"),
};

interface Props {
  draft: MapZone; // with only the devices put in it by hand
  out?: string[]; // unchecked the last time, though they follow their switch
  zones: MapZone[];
  follows: ReadonlyMap<string, string>; // devices that follow their switch, and the zone that puts them in (decision 0205)
  devices: TopoNode[];
  error?: string; // why it wasn't saved the last time
  onSave: (zone: MapZone, out: string[]) => void; // `out` follow their switch into it, and were unchecked
  onRemove: () => void;
  onClose: () => void;
}

/** Only direct members are edited here. Keep assignments that the current map filters hide. */
export function ZoneEditor({ draft, out: wasOut = [], zones, follows, devices, error, onSave, onRemove, onClose }: Props) {
  const [zone, setZone] = useState(draft);
  const [out, setOut] = useState(new Set(wasOut));
  const [query, setQuery] = useState("");
  const [removing, setRemoving] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);

  const original = zones.find((z) => z.id === draft.id);
  const parent = zones.find((z) => z.id === original?.parent);
  const title = removing ? t("Remove {zone}?", { zone: draft.name }) : original ? t("Edit zone") : t("Create zone");
  const parents = useMemo(() => zones.flatMap((z) => {
    const path = [z, ...ancestors(zones, z.id)];
    return path.some((p) => p.id === draft.id) ? [] : [{ ...z, path: zonePath(zones, z) }];
  }), [zones, draft.id]);
  const owner = useMemo(() => zoneTree(zones).owner, [zones]);
  const selected = new Set(zone.members.filter((id) => !owner.get(id)?.locked));
  const comes = (id: string) => !!zone.follow && follows.get(id) === draft.id;
  const checked = new Set([...selected, ...[...follows.keys()].filter((id) => comes(id) && !out.has(id))]);
  const rows = useMemo(() => {
    // Keep the list still while checking boxes, even under a search.
    const first = new Set([...draft.members, ...[...follows].filter(([, z]) => z === draft.id).map(([id]) => id)]);
    return [...devices].sort((a, b) => Number(first.has(b.id)) - Number(first.has(a.id))
      || a.name.localeCompare(b.name, undefined, { numeric: true }));
  }, [devices, draft, follows]);
  const q = query.trim().toLowerCase();
  const matches = q ? rows.filter((d) => [d.name, d.mgmt_ip, d.model, d.kind, owner.get(d.id)?.name].some((s) => s?.toLowerCase().includes(q))) : rows;
  const toggle = (id: string) => {
    const on = !checked.has(id);
    if (comes(id)) setOut(new Set(on ? [...out].filter((k) => k !== id) : [...out, id]));
    if (on && !comes(id)) selected.add(id);
    else selected.delete(id);
    setZone({ ...zone, members: [...selected] });
  };

  return (
    <dialog className="card modal zone-editor" ref={dialog} aria-label={title} onCancel={onClose}
      onKeyDown={(e) => e.stopPropagation()} onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div>
        <h3>{title}</h3>
        {removing ? (
          <>
            <p>{parent
              ? t("Only the zone will be removed. Its devices and nested zones will move up to {name}.", { name: parent.name })
              : t("Only the zone will be removed. Its devices and nested zones will stay on the map.")}</p>
            <div className="form-actions">
              <button type="button" autoFocus onClick={() => setRemoving(false)}>{t("Cancel")}</button>
              <button type="button" className="danger" disabled={!original || original.locked} onClick={onRemove}>{t("Remove zone")}</button>
            </div>
          </>
        ) : (
          <form onSubmit={(e) => {
            e.preventDefault();
            if (zone.name.trim() && !original?.locked) onSave({ ...zone, name: zone.name.trim(), members: [...selected] }, [...out]);
          }}>
            <div className="form-grid">
              <label className={parents.length ? "" : "wide"}>
                {t("Zone name")}
                <input autoFocus required maxLength={64} value={zone.name} placeholder={t("e.g. Rack 01")}
                  onChange={(e) => setZone({ ...zone, name: e.target.value })} />
              </label>
              {parents.length > 0 && (
                <label>
                  {t("Parent zone")}
                  <select value={zone.parent ?? ""} onChange={(e) => setZone({ ...zone, parent: e.target.value || undefined })}>
                    <option value="">{t("No parent")}</option>
                    {parents.map((p) => (
                      <option key={p.id} value={p.id} disabled={p.locked}>
                        {p.locked ? t("{name} (locked)", { name: p.path }) : p.path}
                      </option>
                    ))}
                  </select>
                  <small className="muted">{t("For a rack, choose its room.")}</small>
                </label>
              )}
            </div>
            <fieldset className="zone-palette">
              <legend>{t("Color")}</legend>
              {Object.entries(colors).map(([color, label]) => (
                <label key={color} title={label}>
                  <input type="radio" name="color" aria-label={label} checked={zone.color === color}
                    onChange={() => setZone({ ...zone, color })} />
                  <span style={{ background: `var(--zone-${color})` }} />
                </label>
              ))}
            </fieldset>

            <div className="zone-search">
              <label htmlFor="zone-search">{t("Devices")}</label>
              <span className="small muted" aria-live="polite">{tn(checked.size, "{n} device selected", "{n} devices selected")}</span>
            </div>
            <p className="small muted zone-hint" id="zone-members-help">
              {t("Check the devices that belong here. Dragging a device across a border keeps it in its original zone. Wi-Fi-only devices follow their access point.")}
            </p>
            <input id="zone-search" type="search" value={query} aria-describedby="zone-members-help" placeholder={t("Search devices or zones")}
              onKeyDown={(e) => e.key === "Enter" && e.preventDefault()} onChange={(e) => setQuery(e.target.value)} />
            <div className="zone-members">
              {matches.length === 0 && <p className="small muted">{q
                ? t("No matches. Try a device name or IP address.")
                : t("You can add devices later with the pencil on the zone.")}</p>}
              {matches.map((d) => {
                const from = owner.get(d.id);
                const name = d.name || d.mgmt_ip || d.id;
                return (
                  <label key={d.id}>
                    <input type="checkbox" checked={checked.has(d.id)} disabled={from?.locked} onChange={() => toggle(d.id)} />
                    <KindIcon kind={d.kind} />
                    <span>{name}{d.mgmt_ip && d.mgmt_ip !== name && <small className="muted">{d.mgmt_ip}</small>}</span>
                    {comes(d.id) && !selected.has(d.id) && <small className="muted">{t("Follows its switch")}</small>}
                    {from && from.id !== draft.id && (
                      <small className="muted">
                        {from.locked ? t("{name} (locked)", { name: from.name }) :
                          selected.has(d.id) ? t("Move from {name}", { name: from.name }) : from.name}
                      </small>
                    )}
                  </label>
                );
              })}
            </div>
            <label className="zone-follow">
              <input type="checkbox" checked={!!zone.follow} aria-describedby="zone-follow-help" onChange={(e) => setZone({ ...zone, follow: e.target.checked })} />
              <span>{t("Devices plugged into this zone's switches belong to it too")}
                <small className="muted" id="zone-follow-help">{t("Also those you plug in later. Only clients with a cable straight to a switch, and a zone you choose for a device always wins.")}</small></span>
            </label>
            <details className="small zone-help">
              <summary>{t("How to arrange zones")}</summary>
              <ul>
                <li>{t("Select the zone name on the map to collapse or expand it. Select a cable leaving a collapsed zone to see both ends. Choose Previous view to return.")}</li>
                <li>{t("Drag the grip beside the name to move a zone and its contents. Drag the bottom-right corner to resize it.")}</li>
                <li>{t("Lock a zone to keep it in place. Unlock it before editing it or moving its devices.")}</li>
                <li>{t("Removing a zone moves its contents up one level. Choose Undo on the map to reverse the last change.")}</li>
              </ul>
            </details>
            {error && <p className="error" role="alert">{error}</p>}
            <div className="form-actions">
              {original && <button type="button" className="danger" disabled={original.locked} onClick={() => setRemoving(true)}>
                <Icon name="trash" size={15} />{t("Remove zone")}
              </button>}
              <span className="spacer" />
              <button type="button" onClick={onClose}>{t("Cancel")}</button>
              <button className="primary" type="submit" disabled={!zone.name.trim() || original?.locked}>
                {original ? t("Save changes") : t("Create zone")}
              </button>
            </div>
          </form>
        )}
        <button type="button" className="close" aria-label={t("Close")} onClick={onClose}><Icon name="close" size={18} /></button>
      </div>
    </dialog>
  );
}
