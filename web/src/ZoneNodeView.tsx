import { useRef, type PointerEvent } from "react";
import { Handle, Position, useReactFlow, type Node, type NodeProps } from "@xyflow/react";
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
  fold: (zone: MapZone) => void;
  move: (motion: ZoneMotion | null, done: boolean) => void;
}

export type ZoneNode = Node<{
  zone: MapZone;
  frame: Box;
  actions: ZoneActions;
  collapsed: boolean;
  count: number;
  issues: number;
  links: number;
  cables: number;
}, "zone"> & { type: "zone" };

/** Fit and the minimap both use the frame's bounds. Only its buttons take pointer events. */
export function ZoneNodeView({ data }: NodeProps<ZoneNode>) {
  const { zone: z, count, issues, links, cables, collapsed, actions } = data;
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
  const fold = collapsed ? t("Expand {name}", { name: z.name }) : t("Collapse {name}", { name: z.name });
  const health = issues ? t("{n} to check", { n: issues }) : t("No issues");
  const lock = z.locked ? t("Unlock {name}", { name: z.name }) : t("Lock {name}", { name: z.name });
  const edit = t("Edit {name}", { name: z.name });
  return (
    <div className={`zone-frame nopan nodrag${collapsed ? " closed" : ""}`} role="group" aria-label={z.name} style={{ ["--zc" as string]: `var(--zone-${z.color})` }}
      onClick={(e) => e.stopPropagation()}>
      <Handle type="target" position={Position.Top} className="hidden-handle" isConnectable={false} />
      <Handle type="source" position={Position.Bottom} className="hidden-handle" isConnectable={false} />
      <div className="zone-head">
        {edits && !z.locked && grip(false)}
        <button type="button" className="zone-name" aria-expanded={!collapsed} aria-label={fold} title={fold} onClick={() => actions.fold(z)}>
          <Icon name={collapsed ? "chevronRight" : "chevronDown"} size={16} />
          <span>{z.name}</span>
        </button>
        {!collapsed && (
          <span className={issues ? "zone-count stat-warn" : "zone-count"}>
            <span aria-hidden="true">{count}</span>
            <span className="sr-only">{members}{issues > 0 && `, ${health}`}</span>
          </span>
        )}
        {edits && <>
          <button type="button" aria-pressed={z.locked} aria-label={lock} title={lock} onClick={() => actions.toggle(z)}><Icon name="lock" size={14} /></button>
          {!z.locked && <button type="button" aria-label={edit} title={edit} onClick={() => actions.edit(z)}><Icon name="edit" size={14} /></button>}
        </>}
      </div>
      {collapsed ? (
        <div className="zone-summary">
          <div>
            <strong>{members}</strong>
            {count > 0 && <span className={issues ? "stat-warn" : "zone-ok"}>
              <Icon name={issues ? "alerts" : "check"} size={14} />{health}
            </span>}
          </div>
          <div>
            <Icon name="cable" size={14} />{tn(links, "{n} external link", "{n} external links")}
            {cables > links && <span>{tn(cables, "{n} cable", "{n} cables")}</span>}
          </div>
        </div>
      ) : edits && !z.locked && grip(true)}
    </div>
  );
}
