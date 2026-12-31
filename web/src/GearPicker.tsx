// Finding a device in the gear library (decision 0117): one search used by the
// racks, the map, a device's page and the suggestions. Exact models first, the
// most common on top; then what the page adds; then the NetBox library, whose
// port places aren't known.
import { useEffect, useState, type DragEvent, type ReactNode, type TouchEvent } from "react";
import { api, type CatalogEntry, type DeviceKind, type RackItemKind } from "./api";
import { allChecked, fitsRack, gearCategories, gearName, gearPreset, gearUnits, isNetwork, keepGear, loadGear, searchGear, sockets, useGear, type Gear, type GearCategory, type GearPreset } from "./gear";
import { GearForm } from "./GearForm";
import { kindNames } from "./hardware";
import { t, tn, tr } from "./i18n";
import { Icon } from "./Icons";
import { RackFace } from "./RackFace";

export interface GearPickerProps {
  onPick: (g: Gear) => void;
  /** Only these kinds of gear: the map leaves out shelves and panels. */
  only?: (g: Gear) => boolean;
  /** The rack it is for, 10 or 19 inches. */
  rack?: 10 | 19;
  /** Makes rows draggable (racks). */
  drag?: { start: (e: DragEvent, g: Gear) => void; touch: (e: TouchEvent, g: Gear) => void; end: () => void; enabled: boolean };
  /** What the page offers under the exact models, for this query; exact = how many of those it found. */
  more?: (q: string, category: GearCategory | "", exact: number) => ReactNode;
  /** Text already known: the model a device reports. */
  initial?: string;
  autoFocus?: boolean;
  /** Only choosing: no way in to the user's own gear (the form's "Start from" list). */
  plain?: boolean;
}

const PAGE = 40;

/** The list, and the user's own gear as steps in its place: describing a device, and choosing what to start from. */
export function GearPicker(p: GearPickerProps) {
  const [form, setForm] = useState<{ edit?: Gear } | null>(null);
  const [from, setFrom] = useState<Gear>();
  const [copying, setCopying] = useState(false);
  const [saved, setSaved] = useState<Gear>();
  if (p.plain) return <GearList {...p} />;
  if (!form)
    return (
      <>
        {saved && (
          <p className="ok small" role="status">
            {tr("Saved {name}.", { name: gearName(saved) })}
            {p.only && !p.only(saved) ? ` ${tr("It isn't in this list, which shows only what fits here.")}` : ""}
          </p>
        )}
        <GearList {...p} key={saved?.id} initial={saved ? gearName(saved) : p.initial} onOwn={(edit) => (setFrom(undefined), setForm({ edit }))} />
      </>
    );
  return (
    <>
      {copying && (
        <div className="pick-step">
          <h3>{tr("Start from which model?")}</h3>
          <GearList plain autoFocus onPick={(g) => (setFrom(g), setCopying(false))} />
          <button type="button" onClick={() => setCopying(false)}>
            {tr("Back")}
          </button>
        </div>
      )}
      <div style={copying ? { display: "none" } : undefined}>
        <GearForm edit={form.edit} from={from} onFrom={() => setCopying(true)} onSaved={(g) => (setSaved(g), setForm(null))} onCancel={() => setForm(null)} />
      </div>
    </>
  );
}

function GearList({ onPick, only, rack, drag, more, initial = "", autoFocus, onOwn }: GearPickerProps & { onOwn?: (edit?: Gear) => void }) {
  const { lib, ready, error } = useGear();
  const [q, setQ] = useState(initial);
  const [category, setCategory] = useState<GearCategory | "">("");
  const [brand, setBrand] = useState("");
  const [minPorts, setMinPorts] = useState(0);
  const [checked, setChecked] = useState(false);
  const [showWide, setShowWide] = useState(false);
  const [filters, setFilters] = useState(false);
  const [shown, setShown] = useState(PAGE);
  const [failed, setFailed] = useState("");
  const remove = async (g: Gear) => {
    if (!window.confirm(tr("Remove {name} from your own gear?", { name: gearName(g) }))) return;
    setFailed("");
    try {
      await api.removeGear(g.id.slice(3));
      await loadGear(true);
    } catch (e) {
      setFailed(e instanceof Error ? e.message : String(e));
    }
  };
  const all = only ? lib.gear.filter(only) : lib.gear;
  // Apply width last so the count includes only models matching the other filters.
  const matches = searchGear(all, q, { category, brand, minPorts, checked });
  const list = rack === 10 && !showWide ? matches.filter((g) => fitsRack(g, rack)) : matches;
  const hidden = matches.length - list.length;
  const brands = [...new Set(all.map((g) => g.brand))].sort((a, b) => a.localeCompare(b));
  const active = Number(!!brand) + Number(!!minPorts) + Number(checked);
  useEffect(() => setShown(PAGE), [q, category, brand, minPorts, checked, rack, showWide]);
  return (
    <div className="gear-picker">
      <div className="rk-search">
        <Icon name="search" size={15} />
        <input type="search" placeholder={tr("Search: UDM Pro, R730, RB5009…")} value={q} onChange={(e) => setQ(e.target.value)} aria-label={tr("Search gear")} autoFocus={autoFocus} />
      </div>
      <div className="chips">
        <button type="button" aria-pressed={category === ""} onClick={() => setCategory("")}>
          {tr("All")}
        </button>
        {gearCategories
          .filter((c) => !only || all.some((g) => g.category === c.id))
          .map((c) => (
            <button type="button" key={c.id} aria-pressed={category === c.id} onClick={() => setCategory(category === c.id ? "" : c.id)}>
              {c.label}
            </button>
          ))}
        <button type="button" aria-expanded={filters} onClick={() => setFilters(!filters)}>
          {active ? tr("Filters ({n})", { n: active }) : tr("Filters")}
        </button>
      </div>
      {filters && (
        <div className="gear-filters">
          <label>
            {tr("Brand")}
            <select value={brand} onChange={(e) => setBrand(e.target.value)}>
              <option value="">{tr("Any")}</option>
              {brands.map((b) => (
                <option key={b}>{b}</option>
              ))}
            </select>
          </label>
          <label>
            {tr("Network ports")}
            <select value={minPorts} onChange={(e) => setMinPorts(Number(e.target.value))}>
              <option value={0}>{tr("Any")}</option>
              {[2, 5, 8, 16, 24, 48].map((n) => (
                <option key={n} value={n}>
                  {tr("{n} or more", { n })}
                </option>
              ))}
            </select>
          </label>
          <label className="check">
            <input type="checkbox" checked={checked} onChange={(e) => setChecked(e.target.checked)} /> {tr("Checked layouts only")}
          </label>
        </div>
      )}
      {error && !ready && <p className="error small">{tr("Couldn't load the exact models: {error}", { error })}</p>}
      {failed && (
        <p className="error small" role="alert">
          {failed}
        </p>
      )}
      {rack === 10 && (hidden > 0 || showWide) && (
        <div className="gear-width small">
          <span role="status">
            <strong>{t("10″ rack")}</strong>{" · "}
            {showWide
              ? t("19″ models may not fit this rack.")
              : list.length === 0
                ? tn(hidden, "The only match is a 19″ model.", "{n} matches, all 19″ models.")
                : tn(hidden, "1 matching 19″ model hidden.", "{n} matching 19″ models hidden.")}
          </span>
          <button type="button" onClick={() => setShowWide(!showWide)}>
            {showWide ? t("Hide 19″ models") : t("Show 19″ models")}
          </button>
        </div>
      )}
      <ul className="rk-list lib">
        {list.slice(0, shown).map((g) => (
          <li
            key={g.id}
            className="rk-dev"
            draggable={drag?.enabled}
            onDragStart={drag && ((e) => drag.start(e, g))}
            onDragEnd={drag?.end}
            onTouchStart={drag && ((e) => drag.touch(e, g))}
            onClick={() => onPick(g)}
            onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && (e.preventDefault(), onPick(g))}
            tabIndex={0}
            role="button"
            aria-label={g.own ? `${gearName(g)}, ${gearLine(g, rack)}` : undefined} // without its Edit and Remove
          >
            <GearThumb g={g} />
            <span className="rk-dev-text">
              <span className="rk-dev-name">{gearName(g)}</span>
              <span className="rk-dev-sub">
                {gearLine(g, rack)}
                {!allChecked(g) && <em title={tr("The number and type of its ports are right. Where they sit wasn't checked on every side.")}> {tr("· layout not checked")}</em>}
              </span>
              {g.own && onOwn && (
                <span className="gear-own" onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
                  <button type="button" className="link-btn" onClick={() => onOwn(g)} aria-label={tr("Edit {name}", { name: gearName(g) })}>
                    {tr("Edit")}
                  </button>
                  <button type="button" className="link-btn" onClick={() => void remove(g)} aria-label={tr("Remove {name}", { name: gearName(g) })}>
                    {tr("Remove")}
                  </button>
                </span>
              )}
            </span>
            <span className="u">{g.mount.startsWith("rack") ? tr("{n}U", { n: gearUnits(g) }) : ""}</span>
          </li>
        ))}
      </ul>
      {list.length > shown && (
        <button type="button" onClick={() => setShown(shown + PAGE)}>
          {tr("Show more ({n})", { n: list.length - shown })}
        </button>
      )}
      {more?.(q, category, list.length)}
      {ready && matches.length === 0 && !more && <p className="muted small">{tr("No exact model matches.")}</p>}
      {!category && <FromNetBox q={q} rack={rack} known={new Set(all.flatMap((g) => (g.netbox ? [g.netbox] : [])))} onPick={onPick} />}
      {onOwn && (
        <p className="gear-own-new">
          {tr("Not in the list?")}{" "}
          <button type="button" onClick={() => onOwn()}>
            {tr("Describe your own device")}
          </button>
        </p>
      )}
    </div>
  );
}

/** The picker as a step of a form: the form hides while it's open, so there is never a window over a window. */
export function PickStep({ onBack, ...p }: GearPickerProps & { onBack: () => void }) {
  return (
    <div className="pick-step">
      <GearPicker {...p} autoFocus />
      <button type="button" onClick={onBack}>
        {tr("Back")}
      </button>
    </div>
  );
}

/** What can be a device on the map: not a shelf, a panel or a cable tray. */
export const isDevice = (g: Pick<Gear, "kind">) => !["shelf", "patch", "cable", "blank", "fan"].includes(g.kind);

/** The device kind to start with; the user can change it. A switch nothing reads is an unmanaged one. */
export function deviceKindOf(g: Pick<Gear, "kind"> & Partial<Pick<Gear, "category">>): DeviceKind {
  if (g.category === "wifi") return "ap";
  const kinds: Partial<Record<RackItemKind, DeviceKind>> = { switch: "unmanaged", router: "router", server: "server", storage: "nas", computer: "server" };
  return kinds[g.kind] ?? "other";
}

/** "UDM-Pro · Router · 11 ports". */
export function gearLine(g: Gear, rack?: number): string {
  const n = sockets(g.faces).filter(isNetwork).length;
  // NetBox assigns rack19 to every model with a height in U, regardless of width.
  const wide = !fitsRack(g, rack) && !g.id.startsWith("nb/");
  const width = g.mount === "rack10" ? "10″" : wide ? "19″" : "";
  return [g.name ? g.model : "", g.category === "wifi" ? tr("Access point") : kindNames[g.kind], n ? tn(n, "{n} port", "{n} ports") : "", width, g.own ? tr("yours") : ""].filter(Boolean).join(" · ");
}

export function GearThumb({ g, w = 92 }: { g: Gear; w?: number }) {
  const { lib } = useGear();
  const units = Math.min(gearUnits(g), 2);
  const preset = gearPreset(g, undefined, lib);
  const back = !g.faces.front && g.faces.rear; // all its ports are on the back: show that
  return (
    <span className="lib-thumb gear" style={{ width: w }} aria-hidden="true">
      <span className="rk-item" style={{ height: units * 16 }}>
        <RackFace
          item={{ id: 0, rack_id: 0, kind: g.kind, position: 1, height: units, ports: preset.ports, label: "" }}
          preset={back ? { ...preset, faces: { front: back } } as GearPreset : preset}
          narrow={false}
          widthPx={w}
          heightPx={units * 16}
          thumb
        />
      </span>
    </span>
  );
}

/** The rest of the world: types of the NetBox library the app carries. */
function FromNetBox({ q, rack, known, onPick }: { q: string; rack?: 10 | 19; known: Set<string>; onPick: (g: Gear) => void }) {
  const [found, setFound] = useState<CatalogEntry[]>([]);
  const [err, setErr] = useState("");
  const text = q.trim();
  useEffect(() => {
    setErr("");
    if (text.length < 3) return setFound([]);
    let off = false;
    const t = window.setTimeout(() => {
      api.catalogSearch(text).then(
        (r) => !off && setFound(r.types ?? []),
        (e: unknown) => !off && setErr(e instanceof Error ? e.message : String(e)),
      );
    }, 300);
    return () => {
      off = true;
      window.clearTimeout(t);
    };
  }, [text]);
  const rest = found.filter((t) => !known.has(t.slug)).slice(0, 12);
  if (!rest.length && !err) return null;
  return (
    <>
      <h4 className="gear-more">{tr("More models, places of the ports not checked")}</h4>
      {rack === 10 && rest.length > 0 && <p className="muted small">{t("NetBox results are not filtered by rack width.")}</p>}
      {err && <p className="error small">{err}</p>}
      <ul className="rk-list lib">
        {rest.map((t) => (
          <li key={t.slug} className="rk-dev">
            <button type="button" className="link" onClick={() => api.gearFromNetBox(t.slug).then((g) => (keepGear(g), onPick(g)), (e: unknown) => setErr(e instanceof Error ? e.message : String(e)))}>
              {t.manufacturer} {t.model}
            </button>
            <span className="rk-dev-sub">
              {tn(t.ports, "{n} port", "{n} ports")}
              {t.u_height ? ` · ${tr("{n}U", { n: t.u_height })}` : ""}
            </span>
          </li>
        ))}
      </ul>
    </>
  );
}
