import { useRef, type PointerEvent } from "react";
import { useReactFlow, type Node, type NodeProps } from "@xyflow/react";
import type { MapZone } from "./api";
import type { ZoneMotion } from "./mapZones";
import type { Box } from "./snap";
import { Icon } from "./Icons";
import { t, tn } from "./i18n";
import { useCanEdit } from "./role";
import "./mapZones.css";

export interface ZoneActions {
  edit: (zone: MapZone) => void;
  toggle: (zone: MapZone) => void;
  move: (motion: ZoneMotion | null, done: boolean) => void;
}

export type ZoneNode = Node<{
  zone: MapZone;
  frame: Box;
  actions: ZoneActions;
  count: number;
}, "zone"> & { type: "zone" };

/** Fit and the minimap both use the frame's bounds. Only its buttons take pointer events. */
export function ZoneNodeView({ data }: NodeProps<ZoneNode>) {
  const { zone: z, count, actions } = data;
  const edits = useCanEdit();
  const flow = useReactFlow();
  const drag = useRef<{ pointer: number; x: number; y: number; zoom: number; resize: boolean; frame: Box } | null>(null);
  const start = (e: PointerEvent, resize: boolean) => {
    if (e.button !== 0 || !e.isPrimary || !edits || z.locked) return;
    e.stopPropagation();
    e.currentTarget.setPointerCapture(e.pointerId);
    drag.current = { pointer: e.pointerId, x: e.clientX, y: e.clientY, zoom: flow.getZoom(), resize, frame: data.frame };
  };
  const change = (e: PointerEvent, done: boolean) => {
    const d = drag.current;
    if (!d || d.pointer !== e.pointerId) return;
    const dx = Math.round((e.clientX - d.x) / d.zoom);
    const dy = Math.round((e.clientY - d.y) / d.zoom);
    if (done) drag.current = null;
    actions.move({ id: z.id, resize: d.resize, start: d.frame, dx, dy }, done);
  };
  const grip = (resize: boolean) => {
    const label = resize ? t("Resize {name}", { name: z.name }) : t("Move {name}", { name: z.name });
    return (
      <button type="button" className={resize ? "zone-size" : "zone-grip"} aria-label={label} title={label}
        onPointerDown={(e) => start(e, resize)} onPointerMove={(e) => change(e, false)}
        onPointerUp={(e) => change(e, true)} onLostPointerCapture={(e) => {
          if (drag.current?.pointer === e.pointerId) {
            drag.current = null;
            actions.move(null, true);
          }
        }}
        onKeyDown={(e) => {
          const step = e.shiftKey ? 40 : 10;
          const dx = e.key === "ArrowRight" ? step : e.key === "ArrowLeft" ? -step : 0;
          const dy = e.key === "ArrowDown" ? step : e.key === "ArrowUp" ? -step : 0;
          if (!dx && !dy) return;
          e.preventDefault();
          e.stopPropagation();
          actions.move({ id: z.id, resize, start: data.frame, dx, dy }, true);
        }}>
        {!resize && <Icon name="grip" size={16} />}
      </button>
    );
  };
  const members = tn(count, "{n} device", "{n} devices");
  const lock = z.locked ? t("Unlock {name}", { name: z.name }) : t("Lock {name}", { name: z.name });
  const edit = t("Edit {name}", { name: z.name });
  return (
    <div className="zone-frame nopan nodrag" role="group" aria-label={z.name} style={{ ["--zc" as string]: `var(--zone-${z.color})` }}
      onClick={(e) => e.stopPropagation()}>
      <div className="zone-head">
        {edits && !z.locked && grip(false)}
        <span className="zone-name">{z.name}</span>
        <span className="zone-count"><span aria-hidden="true">{count}</span><span className="sr-only">{members}</span></span>
        {edits && <>
          <button type="button" aria-pressed={z.locked} aria-label={lock} title={lock} onClick={() => actions.toggle(z)}><Icon name="lock" size={14} /></button>
          {!z.locked && <button type="button" aria-label={edit} title={edit} onClick={() => actions.edit(z)}><Icon name="edit" size={14} /></button>}
        </>}
      </div>
      {edits && !z.locked && grip(true)}
    </div>
  );
}
