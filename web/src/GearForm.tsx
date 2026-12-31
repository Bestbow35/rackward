// Your own gear (decision 0119): a device the library doesn't have, described
// once by its rows of sockets, with a live drawing. The server places the
// sockets and says what is wrong; nothing here decides where one sits. Saved by
// the button, not by itself: half a layout must not reach a rack.
import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, HttpError, type RackItemKind } from "./api";
import { DraftNote, useDraft } from "./autosave";
import {
  categoryFor, changeGroup, gearName, gearSlug, gearUnits, isNetworkType, loadGear, ownBody, ownFrom, socketGroups, typeName, useGear,
  type Gear, type GearSide, type OwnFace, type OwnGear, type OwnGroup,
} from "./gear";
import { GearFace } from "./GearFace";
import { kindNames } from "./hardware";
import { tc, tr } from "./i18n";

const empty: OwnGear = { brand: "", model: "", category: "network", kind: "switch", u: 1, mount: "rack19", front: { checked: true, groups: [{ type: "rj45", speed: "1G", count: 8 }] } };
const mounts: [Gear["mount"], string][] = [["rack19", tr("19″ rack")], ["rack10", tr("10″ rack")], ["desk", tr("Stands on a shelf")], ["wall", tr("Hangs on a wall")], ["din", tr("Clips on a DIN rail")]];
const speeds = ["100M", "1G", "2.5G", "5G", "10G", "25G", "40G", "100G"];
const speedName = (s: string) => (s === "100M" ? "100 Mb/s" : `${s.slice(0, -1)} Gb/s`);
const poes: [string, string][] = [["", tr("No")], ["poe", "PoE"], ["poe+", "PoE+"], ["poe++", "PoE++"], ["poe+++", "PoE+++"], ["poe-in", tr("Powers this device")]];
const text = (e: unknown) => (e instanceof Error ? e.message : String(e));
const num = (s: string) => (s === "" ? undefined : Math.max(0, Number(s)));

export function GearForm({ edit, from, onFrom, onSaved, onCancel }: {
  /** The user's own model to change; undefined = a new one. */
  edit?: Gear;
  /** The model picked to start from; the caller shows the picker. */
  from?: Gear;
  onFrom: () => void;
  onSaved: (g: Gear) => void;
  onCancel: () => void;
}) {
  const { lib } = useGear();
  const slug = edit?.id.slice(3);
  const [start] = useState<OwnGear>(() => (edit ? ownFrom(edit as Gear & OwnGear) : empty));
  const [d, setD] = useState(start);
  const [source, setSource] = useState("");
  const [drawn, setDrawn] = useState<Gear | null>(edit ?? null);
  const [wrong, setWrong] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const draft = useDraft(slug ? `gear-own:${slug}` : "gear-own", d, setD);
  const set = (x: Partial<OwnGear>) => setD((o) => ({ ...o, ...x }));

  // As wide as the place it's opened in: a window, or the racks' side panel.
  const view = useRef<HTMLElement>(null);
  const [w, setW] = useState(300);
  useEffect(() => {
    const el = view.current;
    if (!el) return;
    const o = new ResizeObserver(() => el.clientWidth && setW(Math.min(640, el.clientWidth)));
    o.observe(el);
    return () => o.disconnect();
  }, []);

  useEffect(() => {
    if (!from) return;
    let off = false;
    setErr("");
    api.gearCopy(from.id).then(
      (g) => !off && (setD(ownFrom(g)), setSource(gearName(from))),
      (e: unknown) => !off && setErr(text(e)),
    );
    return () => void (off = true);
  }, [from]);

  // Brand and model are only needed to save: the drawing doesn't wait for them.
  const body = JSON.stringify(ownBody(d));
  const looks = JSON.stringify({ ...ownBody(d), brand: "x", model: "x", name: undefined });
  useEffect(() => {
    let off = false;
    const t = window.setTimeout(() => {
      api.previewGear(JSON.parse(looks) as OwnGear).then(
        (g) => !off && (setDrawn(g), setWrong("")),
        (e: unknown) => !off && setWrong(text(e)), // the last good drawing stays
      );
    }, 400);
    return () => {
      off = true;
      window.clearTimeout(t);
    };
  }, [looks]);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    e.stopPropagation(); // it can stand inside another form's window
    setBusy(true);
    setErr("");
    try {
      const now = await loadGear(true); // another tab may have taken the id
      const g = await api.saveGear(slug ?? gearSlug(d.brand, d.model, (s) => now.byId.has(`my/${s}`)), JSON.parse(body) as OwnGear);
      draft.clear();
      await loadGear(true).catch(() => undefined); // it is saved; the list comes with the next load
      onSaved(g);
    } catch (x) {
      setErr(x instanceof HttpError || x instanceof Error ? x.message : String(x));
      setBusy(false);
    }
  };

  const dropSlot = (id: string) => setD((o) => ({ ...o, slots: o.slots?.filter((s) => s.id !== id) }));
  const rack = d.mount.startsWith("rack");
  const size = (i: number, v: string) => {
    const mm: [number, number, number] = [d.mm?.[0] ?? 0, d.mm?.[1] ?? 0, d.mm?.[2] ?? 0];
    mm[i] = num(v) ?? 0;
    set({ mm });
  };
  const sides: [string, GearSide | undefined][] = [[tr("Front"), drawn?.faces.front], [tc("side", "Back"), drawn?.faces.rear], [tr("Side"), drawn?.faces.side]];
  return (
    <form className="gear-form" onSubmit={save}>
      <h3>{edit ? tr("Edit {name}", { name: gearName(edit) }) : tr("Describe your own device")}</h3>
      {draft.restored && <DraftNote onDiscard={() => (draft.clear(), setD(start), setSource(""))} />}
      {!edit && (
        <p className="small">
          {source ? <>{tr("Started from {name}.", { name: source })} </> : `${tr("Is it like a model in the library?")} `}
          <button type="button" className="link-btn" onClick={onFrom}>
            {source ? tr("Start from another model") : tr("Start from that model")}
          </button>
        </p>
      )}
      <div className="ms-grid">
        <label>
          {tr("Brand")}
          <input required maxLength={60} value={d.brand} onChange={(e) => set({ brand: e.target.value })} />
        </label>
        <label>
          {tr("Model")}
          <input required maxLength={60} value={d.model} onChange={(e) => set({ model: e.target.value })} />
        </label>
        <label>
          {tr("Everyday name (optional)")}
          <input maxLength={80} value={d.name ?? ""} onChange={(e) => set({ name: e.target.value })} />
        </label>
        <label>
          {tr("Kind")}
          <select value={d.kind} onChange={(e) => set({ kind: e.target.value as RackItemKind, category: categoryFor(e.target.value as RackItemKind) })}>
            {Object.entries(kindNames).map(([k, n]) => (
              <option key={k} value={k}>
                {n}
              </option>
            ))}
          </select>
        </label>
        <label>
          {tr("Mounts in")}
          <select value={d.mount} onChange={(e) => set({ mount: e.target.value as Gear["mount"], u: d.u || 1 })}>
            {mounts.map(([m, n]) => (
              <option key={m} value={m}>
                {n}
              </option>
            ))}
            {d.mount === "board" && <option value="board">{tr("Bare board")}</option>}
          </select>
        </label>
        {rack && (
          <label>
            {tr("Rack units")}
            <input type="number" required min={0.5} max={50} step={0.5} value={d.u || ""} onChange={(e) => set({ u: num(e.target.value) ?? 0 })} />
          </label>
        )}
        <fieldset className="ms-wide gear-mm">
          <legend>{tr("Size in mm (optional)")}</legend>
          {[tr("Width"), tr("Depth"), tr("Height")].map((n, i) => (
            <label key={n}>
              {n}
              <input type="number" min={0} step="any" value={d.mm?.[i] || ""} onChange={(e) => size(i, e.target.value)} />
            </label>
          ))}
        </fieldset>
      </div>
      <Rows title={tr("Front")} gear={d} face={d.front} onChange={(front) => set({ front })} onSlot={dropSlot} />
      {d.kind === "patch" ? <p className="muted small">{tr("The back of a patch panel comes by itself: every socket has one.")}</p> : <Rows title={tc("side", "Back")} gear={d} face={d.rear} onChange={(rear) => set({ rear })} onSlot={dropSlot} />}
      {d.side && <Rows title={tr("Side")} gear={d} face={d.side} onChange={(side) => set({ side })} onSlot={dropSlot} />}

      <section ref={view} className="gear-back gear-preview" aria-label={tr("Preview")}>
        <h4>{tr("Preview")}</h4>
        {drawn &&
          sides.map(
            ([name, s]) =>
              s && (
                <div key={name}>
                  <p className="muted small">{name}</p>
                  <span className="hw t-switch s-generic">
                    <GearFace gear={drawn} side={s} lib={lib} itemId={0} w={w - 16} h={Math.max(1, gearUnits(drawn)) * 34} />
                  </span>
                </div>
              ),
          )}
        {drawn && sides.every(([, s]) => !s) && <p className="muted small">{tr("No sockets yet.")}</p>}
        {wrong && (
          <p className="error small" role="status">
            {wrong}
          </p>
        )}
      </section>
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
      <div className="gear-form-end">
        <button type="submit" className="primary" disabled={busy}>
          {busy ? tr("Saving…") : tr("Save")}
        </button>
        <button type="button" onClick={onCancel}>
          {tr("Cancel")}
        </button>
      </div>
      {edit && <p className="muted small">{tr("Cables keep their port numbers. If you change the order of the groups, check them.")}</p>}
    </form>
  );
}

/** One side's rows of sockets, left to right. */
function Rows({ title, gear, face, onChange, onSlot }: { title: string; gear: OwnGear; face?: OwnFace; onChange: (f: OwnFace) => void; onSlot: (gone: string) => void }) {
  const list = face?.groups ?? [];
  const put = (groups: OwnGroup[]) => onChange({ checked: true, groups });
  // Rows have no id of their own; a key each keeps the cursor where it is when they move.
  const ids = useRef<number[]>([]);
  const next = useRef(0);
  while (ids.current.length < list.length) ids.current.push(next.current++);
  ids.current.length = list.length;
  const move = (i: number, to: number) => {
    const g = [...list];
    [g[i], g[to]] = [g[to]!, g[i]!];
    [ids.current[i], ids.current[to]] = [ids.current[to]!, ids.current[i]!];
    put(g);
  };
  const remove = (i: number) => {
    ids.current.splice(i, 1);
    put(list.filter((_, j) => j !== i));
    if (list[i]?.slot) onSlot(list[i].slot);
  };
  return (
    <fieldset className="gear-rows">
      <legend>{title}</legend>
      {list.length === 0 && <p className="muted small">{tr("No sockets on this side.")}</p>}
      <ol>
        {list.map((g, i) => (
          <li key={ids.current[i]}>
            <Row g={g} first={i === 0} gear={gear} onChange={(x) => put(list.map((o, j) => (j === i ? x : o)))} />
            <span className="gear-row-tools">
              <button type="button" disabled={i === 0} onClick={() => move(i, i - 1)} aria-label={tr("Move row {n} up", { n: i + 1 })}>
                {tc("direction", "Up")}
              </button>
              <button type="button" disabled={i === list.length - 1} onClick={() => move(i, i + 1)} aria-label={tr("Move row {n} down", { n: i + 1 })}>
                {tc("direction", "Down")}
              </button>
              <button type="button" onClick={() => remove(i)} aria-label={tr("Remove row {n}", { n: i + 1 })}>
                {tr("Remove")}
              </button>
            </span>
          </li>
        ))}
      </ol>
      <button type="button" onClick={() => put([...list, { type: "rj45", speed: "1G", count: 1 }])}>
        {tr("Add ports")}
      </button>
    </fieldset>
  );
}

function Row({ g, first, gear, onChange }: { g: OwnGroup; first: boolean; gear: OwnGear; onChange: (g: OwnGroup) => void }) {
  const set = (x: Partial<OwnGroup>) => onChange(changeGroup(g, x));
  const line = !first && (
    <label className="check">
      <input type="checkbox" checked={!!g.break} onChange={(e) => set({ break: e.target.checked || undefined })} /> {tr("New line")}
    </label>
  );
  if (g.slot)
    return (
      <div className="gear-row">
        <span>{tr("{name} (a slot for a part)", { name: gear.slots?.find((s) => s.id === g.slot)?.name ?? g.slot })}</span>
        {line}
      </div>
    );
  const one = (g.count ?? 1) <= 1;
  const rows = g.rows ?? 1;
  return (
    <div className="gear-row">
      <label>
        {tr("How many")}
        <input type="number" required min={1} max={256} value={g.count ?? ""} onChange={(e) => set({ count: num(e.target.value) })} />
      </label>
      <label className="wide">
        {tr("Socket")}
        <select value={g.type} onChange={(e) => set({ type: e.target.value })}>
          {socketGroups.map((x) => (
            <optgroup key={x.label} label={x.label}>
              {x.types.map((t) => (
                <option key={t} value={t}>
                  {typeName(t)}
                </option>
              ))}
            </optgroup>
          ))}
        </select>
      </label>
      {isNetworkType(g.type) && gear.kind !== "patch" && (
        <label>
          {tr("Speed")}
          <select value={g.speed ?? ""} onChange={(e) => set({ speed: e.target.value || undefined })}>
            <option value="">{tr("Not known")}</option>
            {speeds.map((s) => (
              <option key={s} value={s}>
                {speedName(s)}
              </option>
            ))}
          </select>
        </label>
      )}
      {g.type === "rj45" && gear.kind !== "patch" && (
        <label>
          PoE
          <select value={g.poe ?? ""} onChange={(e) => set({ poe: e.target.value || undefined })}>
            {poes.map(([v, n]) => (
              <option key={v} value={v}>
                {n}
              </option>
            ))}
          </select>
        </label>
      )}
      {(!one || rows > 1) && (
        <label>
          {tr("Rows")}
          <select value={rows} onChange={(e) => set({ rows: Number(e.target.value) })}>
            {[...new Set([1, 2, 3, 4, rows])].map((n) => (
              <option key={n}>{n}</option>
            ))}
          </select>
        </label>
      )}
      {rows > 1 && (
        <label>
          {tr("Order")}
          <select value={g.order === "odd-top" ? "" : (g.order ?? "")} onChange={(e) => set({ order: e.target.value || undefined })}>
            <option value="">{tr("1 above 2")}</option>
            <option value="even-top">{tr("2 above 1")}</option>
            <option value="sequential">{tr("Row by row")}</option>
            <option value="bottom-up">{tr("Row by row, from the bottom")}</option>
          </select>
        </label>
      )}
      <label>
        {tr("First number")}
        <input type="number" min={1} max={9999} placeholder={tr("next")} value={g.start || ""} onChange={(e) => set({ start: num(e.target.value) || undefined })} />
      </label>
      {one && (
        <label>
          {tr("Printed name")}
          <input maxLength={40} value={g.labels?.[0] ?? g.label ?? ""} onChange={(e) => set({ label: e.target.value || undefined })} />
        </label>
      )}
      {one && g.type === "rj45" && gear.kind !== "patch" && (
        <label className="check" title={tr("For managing the device itself, such as iDRAC or iLO")}>
          <input type="checkbox" checked={g.role === "mgmt"} onChange={(e) => set({ role: e.target.checked ? "mgmt" : undefined })} /> {tr("Management port")}
        </label>
      )}
      {line}
    </div>
  );
}
