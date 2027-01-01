// The rooms beside the racks (decision 0210): a small tile each, under its group, with what is in it. No cable to a room
// is drawn until something is picked; RoomCables then draws those of what is picked, behind the tiles.
import { useLayoutEffect, useRef, useState, type DragEvent, type FormEvent, type ReactNode } from "react";
import type { HomeRoom, Rack, RackItem, TopoNode } from "./api";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";
import { statusOf } from "./DeviceNodeView";
import { Icon } from "./Icons";
import { tc, tn, tr } from "./i18n";
import { Modal } from "./ManualTools";
import type { Wire, WireEnd } from "./RackCables";
import { toRoomPath, type Box } from "./rackPaths";
import { roomGroups } from "./rooms";

const FEW = 4;

export function RoomTiles({ rooms, racks, byId, nameOf, picked, details, linked, found, over, cabling, onRoom, onGear, onAdd, onOver, onLeave, onDrop }: {
  rooms: HomeRoom[];
  racks: Rack[];
  byId: Map<string, TopoNode>;
  nameOf: (it: RackItem) => string;
  picked?: number; // the room whose details are open
  details?: ReactNode; // shown under its group
  linked?: Set<number>; // the rooms that what is picked is wired to
  found?: number[]; // what a search found, rooms below zero: the rest fades
  over?: number; // something is dragged over this one
  cabling?: boolean; // a room, or gear in it, is a cable's end
  onRoom: (room: HomeRoom) => void;
  onGear?: (it: RackItem) => void;
  onAdd?: () => void; // absent for who may only look
  onOver?: (e: DragEvent, room: HomeRoom) => void;
  onLeave?: () => void;
  onDrop?: (e: DragEvent, room: HomeRoom) => void;
}) {
  const hit = (r: HomeRoom) => found?.includes(-r.id) || r.items.some((it) => found?.includes(it.id));
  return (
    <section className="rooms" aria-label={tr("Rooms")}>
      <header className="rooms-head">
        <h2>{tr("Rooms")}</h2>
        {onAdd && (
          <button className="small-btn" onClick={onAdd}>
            <Icon name="plus" size={15} /> {tr("Add a room")}
          </button>
        )}
      </header>
      {roomGroups(rooms).map((g) => (
        <div key={g.group.toLowerCase()} className="rooms-group">
          {g.group && <h3>{g.group}</h3>}
          <ul className="rooms-tiles">
            {g.rooms.map((r) => {
              const here = racks.filter((k) => k.room_id === r.id);
              // In Cabling every piece of gear is a button: a cable can start or end there.
              const shown = cabling ? r.items : r.items.slice(0, r.items.length > FEW ? FEW - 1 : FEW);
              return (
                <li
                  key={r.id}
                  data-room={r.id}
                  className={`room-tile ${picked === r.id ? "picked" : ""} ${linked?.has(r.id) ? "linked" : ""} ${over === r.id ? "drop-ok" : ""} ${found ? (hit(r) ? "found" : "missed") : ""}`}
                  onDragOver={onOver && ((e) => onOver(e, r))}
                  onDragLeave={onLeave && ((e) => !e.currentTarget.contains(e.relatedTarget as Node) && onLeave())}
                  onDrop={onDrop && ((e) => onDrop(e, r))}
                >
                  <button className="room-name" aria-expanded={cabling ? undefined : picked === r.id} onClick={() => onRoom(r)} title={cabling ? tr("End the cable in hand in this room") : undefined}>
                    {r.name}
                  </button>
                  {shown.map((it) => {
                    const n = it.device_id ? byId.get(it.device_id) : undefined;
                    const text = (
                      <>
                        {n && <span className={`dot dot-${statusOf(n)}`} />} {nameOf(it)}
                      </>
                    );
                    return cabling ? (
                      <button key={it.id} className="room-gear" data-gear={it.id} onClick={() => onGear?.(it)}>
                        {text}
                      </button>
                    ) : (
                      <span key={it.id} className="room-gear">
                        {text}
                      </span>
                    );
                  })}
                  {r.items.length > shown.length && <span className="room-gear">{tr("and {n} more", { n: r.items.length - shown.length })}</span>}
                  {here.map((k) => (
                    <span key={k.id} className="room-gear">
                      <Icon name="rack" size={12} /> {k.name}
                    </span>
                  ))}
                  {!r.items.length && !here.length && <span className="room-gear">{tr("Nothing in it yet")}</span>}
                </li>
              );
            })}
          </ul>
          {details && g.rooms.some((r) => r.id === picked) && details}
        </div>
      ))}
    </section>
  );
}

/** What RoomCables draws: a cable from a port in a rack to a room's tile. */
export interface RoomWire {
  key: string;
  from: WireEnd;
  rack: number;
  room: number;
  color: string;
  media: Wire["media"];
}

/** The cables of what is picked, from the racks to the rooms' tiles. It measures in its parent's own coordinates, like
 * CableOverlay, and again on every scroll: the tiles can scroll apart from the racks. */
export function RoomCables({ wires, layoutKey }: { wires: RoomWire[]; layoutKey: string }) {
  const ref = useRef<SVGSVGElement>(null);
  const [lines, setLines] = useState<{ w: RoomWire; d: string }[]>([]);
  const key = wires.map((w) => `${w.key}:${w.from.item}:${w.from.port}:${w.room}`).join("|");
  useLayoutEffect(() => {
    const root = ref.current?.parentElement;
    if (!root) return;
    const measure = () => {
      const base = root.getBoundingClientRect();
      const k = root.offsetWidth ? base.width / root.offsetWidth : 1;
      const rel = (el: Element): Box => {
        const r = el.getBoundingClientRect();
        return { l: (r.left - base.left) / k, r: (r.right - base.left) / k, t: (r.top - base.top) / k, b: (r.bottom - base.top) / k };
      };
      const cabs = new Map([...root.querySelectorAll<HTMLElement>("[data-rack]")].map((el) => [Number(el.dataset.rack), rel(el.querySelector(".rk-cab") ?? el)]));
      const pane = root.querySelector(".rk-side");
      const seen = pane && rel(pane); // a tile scrolled out of it: the cable goes to the pane's edge
      const left = Math.min(...[...root.querySelectorAll("[data-room]")].map((el) => rel(el).l));
      const at = (k: string) => root.querySelector(`[data-pk="${CSS.escape(k)}"]`);
      const into = new Map<number, number>();
      const out: { w: RoomWire; d: string }[] = [];
      wires.forEach((w, i) => {
        const tileEl = root.querySelector(`[data-room="${w.room}"]`);
        const itemEl = root.querySelector(`[data-item="${w.from.item}"]`);
        const cab = cabs.get(w.rack);
        if (!tileEl || !itemEl || !cab) return;
        const [tile, box] = [rel(tileEl), rel(itemEl)];
        if (tile.l < cab.r) return; // the rooms are below the racks: the written list tells it
        const back = /^r\d+$/.test(w.from.port);
        const direct = at(`${w.from.item}:${w.from.port}`);
        const jack = direct ?? (back ? at(`${w.from.item}:${w.from.port.slice(1)}`) : null);
        const j = jack ? rel(jack) : { l: box.r - 20, r: box.r - 8, t: box.t, b: box.b };
        const rear = back && !direct;
        const p = { x: (j.l + j.r) / 2, y: rear ? box.t + 1 : (j.t + j.b) / 2 };
        const n = into.get(w.room) ?? 0;
        into.set(w.room, n + 1);
        const y = Math.min(tile.b - 8, tile.t + 16 + n * 5);
        const end = { x: tile.l, y: seen ? Math.max(seen.t + 4, Math.min(seen.b - 4, y)) : y };
        const between = [...cabs.values()].filter((c) => c.l >= cab.r && c.l < tile.l);
        const top = between.length ? Math.min(cab.t, ...between.map((c) => c.t)) - 8 : undefined;
        const edge = (itemEl as HTMLElement).dataset.edge as "top" | undefined;
        out.push({ w, d: toRoomPath({ p, box, rear, edge }, cab, end, left, (i % 7) * 3, top) });
      });
      setLines(out);
    };
    measure();
    let frame = 0;
    const soon = () => (window.cancelAnimationFrame(frame), (frame = window.requestAnimationFrame(measure)));
    const ro = new ResizeObserver(soon);
    ro.observe(root);
    root.querySelectorAll("[data-rack], [data-room], [data-item]").forEach((x) => ro.observe(x));
    window.addEventListener("scroll", soon, { passive: true, capture: true });
    const late = window.setTimeout(measure, 400); // fonts and live ports move things after the first paint
    return () => (ro.disconnect(), window.cancelAnimationFrame(frame), window.clearTimeout(late), window.removeEventListener("scroll", soon, true));
  }, [key, layoutKey]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <svg ref={ref} className="room-wires" aria-hidden="true">
      {lines.map(({ w, d }) => (
        <g key={w.key} className={`wire m-${w.media || "copper"}`}>
          <path className="shade" d={d} />
          <path className="core" d={d} style={{ stroke: w.color }} />
          {w.media === "fiber" && <path className="glass" d={d} />}
        </g>
      ))}
    </svg>
  );
}

/** A room's name and group. An existing room saves by itself (decision 0075). */
export function RoomForm({ room, groups, onClose, onSave, onStore, onRemove }: {
  room: HomeRoom | null;
  groups: string[]; // the ones in use, to choose from
  onClose: () => void;
  onSave: (name: string, group: string) => Promise<void>;
  onStore: (name: string, group: string) => Promise<void>;
  onRemove?: () => Promise<void>;
}) {
  const [name, setName] = useState(room?.name ?? "");
  const [group, setGroup] = useState(room?.group ?? "");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const valid = name.trim() !== "";
  const saver = useSavedValue({ name: name.trim(), group: group.trim() }, (v) => onStore(v.name, v.group), { delay: 800, enabled: !!room, valid: () => valid });
  const draft = useDraft(room ? null : "room-new", { name, group }, (d) => (setName(d.name), setGroup(d.group)));
  const run = async (f: () => Promise<void>) => {
    setBusy(true);
    setErr("");
    try {
      await f();
    } catch (x) {
      setErr(x instanceof Error ? x.message : String(x));
    } finally {
      setBusy(false);
    }
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (room) void saver.flush().then(() => saver.state !== "error" && onClose());
    else void run(async () => (await onSave(name.trim(), group.trim()), draft.clear()));
  };
  const close = () => {
    if (room) void saver.flush();
    onClose();
  };
  return (
    <Modal title={room ? tr("Edit {name}", { name: room.name }) : tr("New room")} onClose={close}>
      {draft.restored && <DraftNote onDiscard={() => (draft.clear(), setName(""), setGroup(""))} />}
      <form onSubmit={submit}>
        <div className="form-grid">
          <label className="wide">
            {tr("Name")}
            <input autoFocus value={name} maxLength={80} placeholder={tr("e.g. Living room, Hall, Terrace")} onChange={(e) => setName(e.target.value)} />
          </label>
          <label className="wide">
            <span>
              {tr("Group")} <span className="muted">{tr("(optional)")}</span>
            </span>
            <input value={group} maxLength={80} list="room-groups" placeholder={tr("e.g. Upstairs, Outside")} onChange={(e) => setGroup(e.target.value)} />
            <datalist id="room-groups">
              {groups.map((g) => (
                <option key={g} value={g} />
              ))}
            </datalist>
            <span className="muted small">{tr("Rooms with the same group are shown together.")}</span>
          </label>
        </div>
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        <div className="form-actions">
          {onRemove && (
            <button type="button" className="danger" disabled={busy} onClick={() => void run(onRemove)}>
              <Icon name="trash" size={15} /> {tr("Remove room")}
            </button>
          )}
          <span className="spacer" />
          {room ? (
            <>
              <SaveStatus state={saver.state} error={saver.error} />
              {!valid && <span className="warn-text small">{tr("Not saved until it has a name.")}</span>}
              <button type="submit" className="primary">
                {tc("button", "Done")}
              </button>
            </>
          ) : (
            <>
              <button type="button" onClick={() => (draft.clear(), onClose())} title={tr("Close and forget what was typed")}>
                {tr("Discard")}
              </button>
              <button type="submit" className="primary" disabled={busy || !valid}>
                {busy ? tr("Saving…") : tr("Add room")}
              </button>
            </>
          )}
        </div>
      </form>
    </Modal>
  );
}

/** "7 rooms". */
export const roomCount = (rooms: HomeRoom[]): string => (rooms.length ? tn(rooms.length, "{n} room", "{n} rooms") : "");
