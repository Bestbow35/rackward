// What is in a room and how it is wired (decision 0213), opened under the room's group on the Racks page.
import type { DragEvent, TouchEvent } from "react";
import type { HomeRoom, Rack, RackCable, RackItem, TopoNode } from "./api";
import { statusOf } from "./DeviceNodeView";
import { Icon } from "./Icons";
import { tn, tr } from "./i18n";
import { RunSteps, runText, type RunNames } from "./RackRoute";
import type { Run } from "./rackView";
import { href } from "./route";
import { statusWord } from "./status";

/** More runs than this are folded up: one line each, opened by a click. */
const OPEN = 3;

export function RoomDetails({ room, racks, byId, nameOf, runs, names, panels, text, onGear, onAdd, onEdit, onLink, onClose, onDrag, onTouchDrag, onDragEnd }: {
  room: HomeRoom;
  racks: Rack[]; // those standing in it
  byId: Map<string, TopoNode>;
  nameOf: (it: RackItem) => string;
  runs: Run[];
  names: RunNames;
  panels: Set<number>;
  text: RackCable[]; // cables that only say the room's name
  onGear: (it: RackItem) => void;
  onAdd?: () => void; // these are absent for who may only look
  onEdit?: () => void;
  onLink?: () => void;
  onClose: () => void;
  onDrag?: (e: DragEvent, it: RackItem) => void;
  onTouchDrag?: (e: TouchEvent, it: RackItem) => void;
  onDragEnd?: () => void;
}) {
  return (
    <div className="card room-card" role="region" aria-label={tr("Details of {name}", { name: room.name })}>
      <header>
        <h3>{room.name}</h3>
        {onEdit && (
          <button className="icon-btn ghost" onClick={onEdit} title={tr("Rename or remove this room")} aria-label={tr("Edit {name}", { name: room.name })}>
            <Icon name="edit" size={16} />
          </button>
        )}
        <button className="icon-btn ghost" onClick={onClose} title={tr("Close (Esc)")} aria-label={tr("Close")}>
          <Icon name="close" size={16} />
        </button>
      </header>
      {room.items.length + racks.length === 0 && (
        <p className="muted small">{onAdd ? tr("Nothing in this room yet. Add a TV, a speaker or a switch, linked to a device on your network or not.") : tr("Nothing in this room yet.")}</p>
      )}
      <ul className="rk-insp-rows">
        {room.items.map((it) => {
          const n = it.device_id ? byId.get(it.device_id) : undefined;
          return (
            <li
              key={it.id}
              draggable={!!onDrag}
              onDragStart={onDrag && ((e) => onDrag(e, it))}
              onDragEnd={onDragEnd}
              onTouchStart={onTouchDrag && ((e) => onTouchDrag(e, it))}
            >
              <span>
                {onDrag && <Icon name="grip" size={13} className="grip" />}
                {n && <span className={`dot dot-${statusOf(n)}`} role="img" aria-label={statusWord(statusOf(n))} />}{" "}
                <button className="linklike" onClick={() => onGear(it)}>
                  {nameOf(it)}
                </button>
              </span>
              <span className="muted">{it.spot}</span>
            </li>
          );
        })}
        {racks.map((r) => (
          <li key={`r${r.id}`}>
            <a href={href({ page: "racks", rack: r.id })}>{r.name}</a>
            <span className="muted">{tn(r.items.length, "{n} thing in it", "{n} things in it")}</span>
          </li>
        ))}
      </ul>
      {onAdd && (
        <button className="small-btn" onClick={onAdd}>
          <Icon name="plus" size={15} /> {tr("Add hardware here")}
        </button>
      )}
      {runs.length > 0 && (
        <section>
          <h4>{tr("How it's wired")}</h4>
          {runs.map((run) => (
            <details key={run.legs[0]!.key} open={runs.length <= OPEN} className="room-run">
              <summary>{runText(run, names)}</summary>
              <RunSteps run={run} names={names} panels={panels} />
            </details>
          ))}
        </section>
      )}
      {onLink && text.length > 0 && (
        <p className="room-offer">
          {tn(text.length, "{n} cable goes to “{name}” as text only.", "{n} cables go to “{name}” as text only.", { name: room.name })}{" "}
          <button className="linklike" onClick={onLink}>
            {tn(text.length, "End it in this room", "End them in this room")}
          </button>
        </p>
      )}
    </div>
  );
}
