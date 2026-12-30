// The faceplate layout editor (M4, decision 0083): groups in a table and on a
// panel you can drag. Drag a group by its handle to reorder it; drag a port
// (or a port from the tray) onto a position to pin it there; click a position
// to name it. Tap a port in the tray, then a position, where dragging isn't
// possible (touch). It saves by itself a moment after each change (decision 0075).
import { useEffect, useMemo, useState, type DragEvent, type FormEvent } from "react";
import { api, type Block, type FaceplateGroup, type Layout, type LayoutTemplate, type PortDTO, type SavedLayout, type Slot } from "./api";
import { cage, columns, FaceplateView, panelLines, portState, Spacer, stacks } from "./Faceplate";
import {
  clearNames,
  clearPins,
  copyGroups,
  groupPresets,
  groupsFromPorts,
  groupTypes,
  locate,
  moveGroup,
  namePatterns,
  nameSlot,
  newGroup,
  pin,
  portCount,
  portNameFor,
  pinAll,
  previewBlocks,
  suggestCluster,
  swap,
} from "./layoutPreview";
import { SaveStatus, useSavedValue } from "./autosave";

const T_PORT = "application/x-rackward-port";
const T_SLOT = "application/x-rackward-slot";
const T_GROUP = "application/x-rackward-group";

type Drag = { kind: "port"; iface: string } | { kind: "slot"; slot: number; iface: string } | { kind: "group"; index: number };

function dragData(e: DragEvent): Drag | null {
  const t = e.dataTransfer;
  if (t.types.includes(T_GROUP)) return { kind: "group", index: Number(t.getData(T_GROUP)) };
  if (t.types.includes(T_SLOT)) {
    const [slot, iface] = t.getData(T_SLOT).split("\n");
    return { kind: "slot", slot: Number(slot), iface: iface ?? "" };
  }
  if (t.types.includes(T_PORT)) return { kind: "port", iface: t.getData(T_PORT) };
  return null;
}

const accepts = (e: DragEvent, ...types: string[]) => types.some((t) => e.dataTransfer.types.includes(t));

export function FaceplateEditor({ deviceID, initial, ports, resolved, manual, onSave, onClose }: {
  deviceID: string;
  initial: Layout;
  ports: Map<string, PortDTO>;
  /** The saved layout as the server placed it (refreshed after each save). */
  resolved: Block[];
  /** A device added by hand: how many ports it has, and a way to add more. */
  manual?: { ports: number; grow: (n: number) => Promise<void> };
  onSave: (l: Layout) => Promise<void>;
  onClose: () => void;
}) {
  const [l, setL] = useState<Layout>(() => JSON.parse(JSON.stringify(initial)) as Layout);
  const [sel, setSel] = useState<number | null>(null);
  const [hold, setHold] = useState<string | null>(null); // a port picked up from the tray (tap, then tap a position)
  const [over, setOver] = useState<string>("");
  const [growErr, setGrowErr] = useState("");
  // Layouts to start from: built in, and saved on other devices (decision 0083).
  const [library, setLibrary] = useState<{ builtin: LayoutTemplate[]; saved: SavedLayout[] } | null>(null);
  useEffect(() => {
    let live = true;
    api
      .faceplateLayouts()
      .then((x) => live && setLibrary({ builtin: x.builtin, saved: x.saved.filter((d) => d.device_id !== deviceID) }))
      .catch(() => live && setLibrary({ builtin: [], saved: [] }));
    return () => {
      live = false;
    };
  }, [deviceID]);
  const saver = useSavedValue(l, onSave, {
    delay: 900,
    valid: (x) => x.groups.length > 0 && x.groups.every((g) => g.count > 0 && (g.count === 1 || !g.name_pattern || g.name_pattern.includes("{n}"))),
  });
  const blocks = useMemo(() => previewBlocks(l), [l]);
  const total = portCount(l); // network positions: console groups aren't ports
  const phys = useMemo(() => [...ports.values()].filter((p) => p.physical), [ports]);

  // What each position holds now: its pin, else where the server last put a
  // port (until the next save catches up), never a port pinned elsewhere.
  const shown = useMemo(() => {
    const pinned = new Set<string>();
    for (const b of blocks) for (const s of b.ports) if (s.pinned) pinned.add(s.pinned.toLowerCase());
    const server = new Map<number, string>();
    for (const b of resolved) for (const s of b.ports) if (s.interface && !s.pinned) server.set(s.slot, s.interface);
    const byLower = new Map(phys.map((p) => [p.name.toLowerCase(), p.name]));
    const out = new Map<number, string>();
    const used = new Set<string>();
    for (const b of blocks)
      for (const s of b.ports) {
        const iface = s.pinned ? byLower.get(s.pinned.toLowerCase()) ?? "" : server.get(s.slot) ?? "";
        if (iface && (s.pinned || !pinned.has(iface.toLowerCase())) && !used.has(iface)) {
          out.set(s.slot, iface);
          used.add(iface);
        }
      }
    return out;
  }, [blocks, resolved, phys]);
  const placedAt = useMemo(() => new Map([...shown].map(([slot, iface]) => [iface, slot])), [shown]);
  const slotByNum = useMemo(() => new Map(blocks.flatMap((b) => b.ports.map((s) => [s.slot, s] as const))), [blocks]);
  const unplaced = phys.filter((p) => !placedAt.has(p.name));
  const empty = blocks.reduce((n, b) => n + b.ports.filter((x) => x.index && !shown.has(x.slot)).length, 0);
  const badPattern = l.groups.find((g) => g.count > 1 && g.name_pattern && !g.name_pattern.includes("{n}"));
  const patternProblem = badPattern ? `Port names “${badPattern.name_pattern}” need {n} where the number goes, e.g. 1/1/{n}. Not saved until then.` : "";

  // Changing a group's shape suggests blocks of 12 where a real switch would have them, unless "Ports per
  // block" was set (0 = cleared on purpose), decision 0083.
  const setG = (i: number, patch: Partial<FaceplateGroup>) =>
    setL((x) => ({
      ...x,
      groups: x.groups.map((g, j) => {
        if (j !== i) return g;
        const next = { ...g, ...patch };
        if (next.port_indices && (next.type === "console" || next.port_indices.length !== next.count)) delete next.port_indices;
        if (!("cluster" in patch) && next.cluster === undefined && ("count" in patch || "rows" in patch || "type" in patch)) {
          next.cluster = suggestCluster(next);
        }
        return next;
      }),
    }));
  const unblocked = l.groups.map((g, i) => ({ g, i })).filter(({ g }) => g.cluster === undefined && suggestCluster(g));
  const num = (v: string) => (v === "" ? undefined : Math.max(0, Math.floor(Number(v))));

  const done = async (e?: FormEvent) => {
    e?.preventDefault();
    await saver.flush();
    if (!saver.invalid) onClose();
  };

  /** Puts a port at a slot; whatever was there goes where the port came from (if it was placed). */
  const place = (iface: string, slot: number) => {
    const from = placedAt.get(iface);
    const there = shown.get(slot) ?? "";
    if (from === slot) return;
    setL((x) => (from !== undefined ? swap(x, from, iface, slot, there) : pin(x, slot, iface)));
    setSel(slot);
  };

  const dropOnSlot = (e: DragEvent, slot: number) => {
    const d = dragData(e);
    setOver("");
    if (!d || d.kind === "group") return;
    e.preventDefault();
    if (d.kind === "port") place(d.iface, slot);
    else if (d.slot !== slot) {
      const there = shown.get(slot) ?? "";
      if (!d.iface && !there) return;
      setL((x) => swap(x, d.slot, d.iface, slot, there));
      setSel(slot);
    }
  };

  const dropGroup = (e: DragEvent, to: number) => {
    const d = dragData(e);
    setOver("");
    if (d?.kind !== "group") return;
    e.preventDefault();
    setL((x) => moveGroup(x, d.index, to));
    setSel(null);
  };

  const clickSlot = (slot: number) => {
    if (hold) {
      place(hold, slot);
      setHold(null);
      return;
    }
    setSel(sel === slot ? null : slot);
  };

  const startFrom = (groups: FaceplateGroup[], from?: Layout) => {
    if (l.groups.some((g) => g.ports?.length || g.label || g.name_pattern) && !window.confirm("Replace the groups, port names and pins you have?")) return;
    // A placeholder model ("generic", none) takes the chosen layout's.
    const model = from && (!l.model.trim() || l.model === "generic") ? from.model : l.model;
    setL((x) => ({ ...x, groups, model, height_u: from?.height_u || x.height_u }));
    setSel(null);
  };

  const selSlot = sel !== null ? slotByNum.get(sel) : undefined;
  const selAt = sel !== null ? locate(l, sel) : null;
  const selIface = sel !== null ? shown.get(sel) ?? "" : "";
  const selSpec = selAt ? l.groups[selAt.g]?.ports?.[selAt.i] : undefined;

  return (
    <form className="card editor fpe" onSubmit={(e) => void done(e)}>
      <h4>Edit the faceplate layout</h4>
      <p className="muted small">
        Lay out the panel in groups, then drag ports where they really are. Ports go in by position, left to right across the
        groups, until you drag one somewhere: it stays pinned there. <em>First #</em> is the number printed on the panel; each port is
        also listed by its group and number (say <em>1gb 12</em>), or by the name you give it, wherever you pick or see a port.
      </p>

      <div className="fpe-bar">
        <span className="muted small">Start from</span>
        <button type="button" onClick={() => startFrom(groupsFromPorts(phys))} disabled={phys.length === 0} title="One group per run of the same kind of port">
          The device's {phys.length} ports
        </button>
        <button type="button" onClick={() => startFrom([newGroup()])}>An empty panel</button>
        <select
          value=""
          disabled={!library || library.builtin.length + library.saved.length === 0}
          onChange={(e) => {
            const [kind, i] = e.target.value.split(":");
            const from = kind === "b" ? library?.builtin[Number(i)]?.layout : library?.saved[Number(i)]?.layout;
            if (!from) return;
            startFrom(copyGroups(from), from);
          }}
          aria-label="Start from a layout"
          title="A built-in layout of a real switch, or one saved on another device: its groups, port names and console sockets"
        >
          <option value="">{library ? "A layout…" : "Loading layouts…"}</option>
          {library && library.builtin.length > 0 && (
            <optgroup label="Built in (checked against the real switch)">
              {library.builtin.map((t, i) => (
                <option key={`b${i}`} value={`b:${i}`}>
                  {t.name} · {t.ports} ports{t.source === "local-hint" ? " (your hint file)" : ""}
                </option>
              ))}
            </optgroup>
          )}
          {library && library.saved.length > 0 && (
            <optgroup label="Saved on another device">
              {library.saved.map((t, i) => (
                <option key={`s${i}`} value={`s:${i}`}>
                  {t.name} ({t.layout.model}) · {t.ports} ports
                </option>
              ))}
            </optgroup>
          )}
        </select>
        <span className="spacer" />
        <label className="small">
          Add group{" "}
          <select
            value=""
            onChange={(e) => {
              const p = groupPresets.find((x) => x.name === e.target.value);
              if (p) setL((x) => ({ ...x, groups: [...x.groups, { ...p.group }] }));
            }}
            aria-label="Add a group"
          >
            <option value="">choose…</option>
            {groupPresets.map((p) => (
              <option key={p.name}>{p.name}</option>
            ))}
          </select>
        </label>
        <button type="button" onClick={() => setL({ ...l, groups: [...l.groups, newGroup(l.groups[l.groups.length - 1])] })}>
          Add group
        </button>
      </div>

      <div className="row">
        <label>
          Model <input value={l.model} onChange={(e) => setL({ ...l, model: e.target.value })} />
        </label>
        <label>
          Height (U){" "}
          <input type="number" min={0} max={50} step={0.5} value={l.height_u} onChange={(e) => setL({ ...l, height_u: Number(e.target.value) || 0 })} className="num" />
        </label>
      </div>

      <table className="tbl editor-tbl">
        <thead>
          <tr>
            <th aria-label="Drag" />
            <th>Type</th>
            <th>Ports</th>
            <th>Rows</th>
            <th>Order</th>
            <th title="The number printed on the first port (default: its position)">First #</th>
            <th title="Split the group into blocks of this many ports, with a gap between: 12 on most 24- and 48-port switches">Ports per block</th>
            <th>Label</th>
            <th title="How the switch itself names these ports: {n} is the printed number">Port names</th>
            <th title="Start this group on a new line of the panel">New line</th>
            <th title="Draw this group under the one before it, as on a tall switch for a DIN rail">Below</th>
            <th title="Empty port widths before this group">Space</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {l.groups.map((g, i) => (
            <tr
              key={i}
              className={over === `row${i}` ? "fpe-over" : ""}
              onDragOver={(e) => accepts(e, T_GROUP) && (e.preventDefault(), setOver(`row${i}`))}
              onDragLeave={() => setOver("")}
              onDrop={(e) => dropGroup(e, i)}
            >
              <td>
                <span
                  className="fpe-handle"
                  draggable
                  onDragStart={(e) => (e.dataTransfer.setData(T_GROUP, String(i)), (e.dataTransfer.effectAllowed = "move"))}
                  title="Drag to reorder"
                  aria-hidden="true"
                >
                  ⠿
                </span>
              </td>
              <td>
                <select value={g.type} onChange={(e) => setG(i, { type: e.target.value })} aria-label="Type">
                  {groupTypes.map((t) => (
                    <option key={t} value={t}>
                      {t === "console" ? "console (not a port)" : t}
                    </option>
                  ))}
                </select>
              </td>
              <td>
                <input className="num" type="number" min={1} max={512} value={g.count} onChange={(e) => setG(i, { count: num(e.target.value) ?? 1 })} aria-label="Ports" />
              </td>
              <td>
                <input className="num" type="number" min={1} max={8} value={g.rows ?? 1} onChange={(e) => setG(i, { rows: num(e.target.value) ?? 1 })} aria-label="Rows" />
              </td>
              <td>
                <select value={g.order ?? ((g.rows ?? 1) > 1 ? "odd-top" : "sequential")} onChange={(e) => setG(i, { order: e.target.value as FaceplateGroup["order"] })} aria-label="Order">
                  <option value="sequential">1 2 3 … per row</option>
                  <option value="odd-top">odd on top</option>
                  <option value="even-top">even on top</option>
                  <option value="bottom-up">per row, from the bottom</option>
                </select>
              </td>
              <td>
                <input className="num" type="number" min={0} value={g.start ?? ""} placeholder="auto" onChange={(e) => setG(i, { start: num(e.target.value) })} aria-label="First port number" />
              </td>
              <td>
                <input className="num" type="number" min={0} value={g.cluster || ""} placeholder="—" onChange={(e) => setG(i, { cluster: num(e.target.value) ?? 0 })} aria-label="Ports per block" />
              </td>
              <td>
                <input value={g.label ?? ""} maxLength={40} onChange={(e) => setG(i, { label: e.target.value || undefined })} aria-label="Label" />
              </td>
              <td>
                <input
                  className="fpe-pattern"
                  list="fpe-patterns"
                  value={g.name_pattern ?? ""}
                  maxLength={80}
                  placeholder="1/1/{n}"
                  onChange={(e) => setG(i, { name_pattern: e.target.value || undefined })}
                  aria-label="Port names"
                  title={g.name_pattern ? `Port ${g.start || 1} is ${portNameFor(g, g.start || 1)}` : "How the switch names these ports"}
                />
              </td>
              <td className="center">
                <input type="checkbox" checked={!!g.break} disabled={i === 0} onChange={(e) => setG(i, { break: e.target.checked || undefined })} aria-label="Start on a new line" />
              </td>
              <td className="center">
                <input type="checkbox" checked={!!g.below} disabled={i === 0 || !!g.break} onChange={(e) => setG(i, { below: e.target.checked || undefined })} aria-label="Under the group before it" />
              </td>
              <td>
                <input className="num" type="number" min={0} max={24} value={g.gap ?? ""} placeholder="—" onChange={(e) => setG(i, { gap: Math.min(24, num(e.target.value) ?? 0) || undefined })} aria-label="Space before" />
              </td>
              <td className="nowrap">
                <button type="button" onClick={() => setL((x) => moveGroup(x, i, i - 1))} disabled={i === 0} aria-label="Move up">↑</button>
                <button type="button" onClick={() => setL((x) => moveGroup(x, i, i + 2))} disabled={i === l.groups.length - 1} aria-label="Move down">↓</button>
                <button type="button" onClick={() => (setL({ ...l, groups: l.groups.filter((_, j) => j !== i) }), setSel(null))} disabled={l.groups.length === 1} aria-label="Remove group">×</button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <datalist id="fpe-patterns">
        {namePatterns.map((x) => (
          <option key={x.p} value={x.p} label={x.what} />
        ))}
      </datalist>
      {patternProblem && <p className="warn-text small">{patternProblem}</p>}
      {unblocked.length > 0 && (
        <p className="small">
          {unblocked.map(({ g }) => `${g.label || g.type} (${g.count} ports)`).join(", ")} {unblocked.length === 1 ? "is" : "are"} one long
          block. Most switches group ports like these in blocks of 12.{" "}
          <button
            type="button"
            onClick={() => setL((x) => ({ ...x, groups: x.groups.map((g) => (g.cluster === undefined && suggestCluster(g) ? { ...g, cluster: 12 } : g)) }))}
          >
            Use blocks of 12
          </button>
        </p>
      )}
      <p className="muted small">
        A <strong>console</strong> group is for sockets that aren't network ports (a serial console, USB): drawn on the panel, but no
        port goes there unless you drag one, and it isn't counted. <strong>Port names</strong> are how the switch itself names the ports, with <code>{"{n}"}</code> where the number goes: the
        printed number, counted from <em>First #</em>. A Brocade ICX 6450-48P, say, has <code>1/1/{"{n}"}</code> for its 48 front ports and{" "}
        <code>1/2/{"{n}"}</code> for its 4 SFP+ ports. Ports are then listed by those names, as on the switch, and when the device reports
        its ports by them they go to the right place by themselves, no dragging needed.
      </p>

      <h4>Panel</h4>
      <p className="muted small">
        Drag a group by its name bar to move it. Drag a port onto another position to swap them; click a position to name it or choose its port.
      </p>
      <div className="fp fpe-panel">
        <div className="fp-chassis" role="group" aria-label="Front panel being edited">
          {panelLines(blocks).map((line, li) => (
            <div key={li} className="fp-line">
              {stacks(line).map((stack) => {
                const drawn = stack.map(({ b, i: bi }) => (
                <div
                  key={bi}
                  className={`fp-block-wrap ${over === `blk${bi}` ? "fpe-over" : ""}`}
                  onDragOver={(e) => accepts(e, T_GROUP) && (e.preventDefault(), setOver(`blk${bi}`))}
                  onDragLeave={() => setOver("")}
                  onDrop={(e) => dropGroup(e, bi)}
                >
                  <Spacer n={b.gap} />
                  <div className="fp-block">
                    <div
                      className="fpe-grip"
                      draggable
                      onDragStart={(e) => (e.dataTransfer.setData(T_GROUP, String(bi)), (e.dataTransfer.effectAllowed = "move"))}
                      title="Drag to move this group"
                    >
                      ⠿ {b.label || `${b.type} ×${b.ports.length}`}
                    </div>
                    <div className="fp-grid" style={{ gridTemplateColumns: columns(b), gridTemplateRows: `repeat(${b.rows}, auto)` }}>
                      {b.ports.map((s) => (
                        <EditSlot
                          key={s.slot}
                          s={s}
                          iface={shown.get(s.slot) ?? ""}
                          p={ports.get(shown.get(s.slot) ?? "")}
                          selected={sel === s.slot}
                          over={over === `slot${s.slot}`}
                          col={s.col + 1 + (b.cluster_cols ? Math.floor(s.col / b.cluster_cols) : 0)}
                          onClick={() => clickSlot(s.slot)}
                          onDragOver={(e) => accepts(e, T_PORT, T_SLOT) && (e.preventDefault(), setOver(`slot${s.slot}`))}
                          onDragLeave={() => setOver("")}
                          onDrop={(e) => dropOnSlot(e, s.slot)}
                        />
                      ))}
                    </div>
                  </div>
                </div>
                ));
                return stack.length > 1 ? <div key={stack[0]!.i} className="fp-stack">{drawn}</div> : drawn;
              })}
            </div>
          ))}
        </div>
      </div>
      <div
        className={`fpe-end ${over === "end" ? "fpe-over" : ""}`}
        onDragOver={(e) => accepts(e, T_GROUP) && (e.preventDefault(), setOver("end"))}
        onDragLeave={() => setOver("")}
        onDrop={(e) => dropGroup(e, l.groups.length)}
      >
        drop a group here to put it last
      </div>

      {selSlot && selAt && (
        <div className="fpe-inspect">
          <strong>
            Position {selSlot.slot}
            {selSlot.title ? ` · ${selSlot.title}` : ` · printed ${selSlot.label}`}
          </strong>
          <label>
            Name{" "}
            <input
              value={selSpec?.label ?? ""}
              maxLength={40}
              placeholder={selSlot.title || "e.g. Uplink, NAS"}
              onChange={(e) => setL((x) => nameSlot(x, selSlot.slot, e.target.value))}
            />
          </label>
          <label>
            Port{" "}
            <select
              value={selSlot.pinned ? selIface || selSlot.pinned : ""}
              onChange={(e) => (e.target.value ? place(e.target.value, selSlot.slot) : setL((x) => pin(x, selSlot.slot, "")))}
            >
              <option value="">{selIface && !selSlot.pinned ? `automatic (${ports.get(selIface)?.name ?? selIface})` : "automatic"}</option>
              {selSlot.pinned && !ports.has(selSlot.pinned) && !selIface && <option value={selSlot.pinned}>{selSlot.pinned} (not reported)</option>}
              {phys.map((p) => (
                <option key={p.name} value={p.name}>
                  {p.name}
                  {placedAt.has(p.name) && placedAt.get(p.name) !== selSlot.slot ? ` (now at ${slotByNum.get(placedAt.get(p.name)!)?.title || "position " + placedAt.get(p.name)})` : ""}
                </option>
              ))}
            </select>
          </label>
          {selSlot.pinned && <span className="muted small">pinned</span>}
          <button type="button" onClick={() => setSel(null)}>Close</button>
        </div>
      )}

      <div className="fpe-tray">
        <div className="fpe-tray-head">
          <strong>The device's ports</strong>
          <span className="muted small">
            {hold ? `Now click the position where ${hold} goes.` : "Drag one onto the panel, or click it and then a position."}
          </span>
          <span className="spacer" />
          <button type="button" onClick={() => setL((x) => pinAll(x, shown))} title="Pin every port where it is shown now, so changing groups won't move them">
            Pin all as shown
          </button>
          <button type="button" onClick={() => setL(clearPins)}>Unpin all</button>
          <button type="button" onClick={() => setL(clearNames)}>Clear names</button>
        </div>
        {phys.length === 0 ? (
          <p className="muted small">The device reports no ports yet.</p>
        ) : (
          <div className="fpe-chips">
            {[...unplaced, ...phys.filter((p) => placedAt.has(p.name))].map((p) => {
              const at = placedAt.get(p.name);
              const where = at !== undefined ? slotByNum.get(at)?.title || `position ${at}` : "";
              return (
                <button
                  type="button"
                  key={p.name}
                  className={`fpe-chip st-${portState(p)} ${at === undefined ? "loose" : ""} ${hold === p.name ? "held" : ""}`}
                  draggable
                  onDragStart={(e) => (e.dataTransfer.setData(T_PORT, p.name), (e.dataTransfer.effectAllowed = "move"))}
                  onClick={() => setHold(hold === p.name ? null : p.name)}
                  title={at === undefined ? "Not on the panel" : `At ${where}`}
                  aria-pressed={hold === p.name}
                >
                  {p.name}
                  {where && <small>{where}</small>}
                </button>
              );
            })}
          </div>
        )}
      </div>

      <p className="small">
        The device has <strong>{phys.length}</strong> ports; this layout has <strong>{total}</strong> positions.
        {empty > 0 && ` ${empty} position${empty === 1 ? " has" : "s have"} no port on the device, so ${empty === 1 ? "it's" : "they're"} greyed out.`}
        {unplaced.length > 0 && ` ${unplaced.length} port${unplaced.length === 1 ? " isn't" : "s aren't"} on the panel and show${unplaced.length === 1 ? "s" : ""} below it.`}
        {manual && total > manual.ports && (
          <>
            {" "}
            <button
              type="button"
              onClick={() => {
                setGrowErr("");
                manual.grow(total).catch((e: Error) => setGrowErr(e.message));
              }}
              disabled={total > 96}
              title={total > 96 ? "A device added by hand can have at most 96 ports" : ""}
            >
              Add {total - manual.ports} port{total - manual.ports === 1 ? "" : "s"} to this device
            </button>
          </>
        )}
        {growErr && <span className="error"> {growErr}</span>}
      </p>

      <details>
        <summary className="small">How it looks on the device page</summary>
        <FaceplateView blocks={blocks.map((b) => ({ ...b, ports: b.ports.map((s) => ({ ...s, interface: shown.get(s.slot) })) }))} ports={ports} compact />
      </details>

      <div className="row">
        <button type="submit" className="primary">
          Done
        </button>
        <SaveStatus state={saver.state} error={saver.error} />
        {saver.invalid && <span className="warn-text small">Not saved until every group has at least one port{patternProblem ? " and port names with {n}" : ""}.</span>}
        <span className="muted small">Changes save by themselves.</span>
      </div>
    </form>
  );
}

function EditSlot({ s, iface, p, selected, over, col, onClick, onDragOver, onDragLeave, onDrop }: {
  s: Slot;
  iface: string;
  p?: PortDTO;
  selected: boolean;
  over: boolean;
  col: number;
  onClick: () => void;
  onDragOver: (e: DragEvent) => void;
  onDragLeave: () => void;
  onDrop: (e: DragEvent) => void;
}) {
  const st = iface ? portState(p) : "absent";
  const none = s.kind === "console" ? "not a network port" : "no port on the device";
  const what = [s.title || `Position ${s.slot}`, iface ? `${iface}${s.pinned ? " (pinned)" : ""}` : s.pinned ? `${s.pinned} (pinned, not reported)` : none].join(" · ");
  return (
    <button
      type="button"
      className={`fp-port fpe-slot ${cage(s.kind) ? "cage" : "rj45"} ${s.kind === "console" ? "console" : ""} st-${st} ${selected ? "sel" : ""} ${over ? "fpe-over" : ""} ${s.pinned ? "pinned" : ""} ${s.row === 0 ? "top" : "bottom"}`}
      style={{ gridRow: s.row + 1, gridColumn: col }}
      title={what}
      aria-label={what}
      aria-pressed={selected}
      draggable={!!iface}
      onDragStart={(e) => (e.dataTransfer.setData(T_SLOT, `${s.slot}\n${iface}`), (e.dataTransfer.effectAllowed = "move"))}
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
      onClick={onClick}
    >
      <span className="fp-socket" />
      <span className="fp-num">{s.label}</span>
    </button>
  );
}
