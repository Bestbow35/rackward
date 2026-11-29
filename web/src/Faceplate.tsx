// Draws a device's front panel from /api/devices/{id}/ports (or an editor
// preview). Each port is a button; clicking one selects it.
import type { Block, PortDTO, Slot } from "./api";
import { formatSpeed } from "./edges";

export const cage = (kind: string) => kind !== "rj45" && kind !== "ethernet";

export type PortState = "up" | "linked" | "down" | "absent";

export function portState(p: PortDTO | undefined): PortState {
  if (!p) return "absent";
  if (!p.oper_up) return "down";
  return p.links.length > 0 ? "linked" : "up";
}

const stateText: Record<PortState, string> = {
  linked: "up, connected device known",
  up: "up, nothing identified on it",
  down: "no link",
  absent: "not reported by the device",
};

export function describe(s: Slot, p: PortDTO | undefined): string {
  const parts = [`${p?.display ?? s.name ?? "Port " + s.label}`, stateText[portState(p)]];
  if (p?.oper_up && p.speed_mbps) parts.push(formatSpeed(p.speed_mbps));
  if (p?.poe_watts) parts.push(`PoE ${p.poe_watts.toFixed(1)} W`);
  for (const l of p?.links ?? []) parts.push(`→ ${l.remote_name}${l.remote.interface ? " " + l.remote.label : ""}`);
  return parts.join(" · ");
}

function columns(b: Block): string {
  const cell = cage(b.type) ? "var(--fp-cage)" : "var(--fp-rj45)";
  const out: string[] = [];
  for (let c = 0; c < b.cols; c++) {
    out.push(cell);
    if (b.cluster_cols && (c + 1) % b.cluster_cols === 0 && c + 1 < b.cols) out.push("var(--fp-gap)");
  }
  return out.join(" ");
}

function PortButton({ s, p, selected, onSelect, gridRow, gridColumn }: {
  s: Slot;
  p?: PortDTO;
  selected: boolean;
  onSelect?: (name: string) => void;
  gridRow: number;
  gridColumn: number;
}) {
  const st = portState(p);
  const fast = (p?.speed_mbps ?? 0) >= 10000 && p?.oper_up;
  const cls = `fp-port ${cage(s.kind) ? "cage" : "rj45"} st-${st} ${fast ? "fast" : ""} ${selected ? "sel" : ""} ${s.row === 0 ? "top" : "bottom"}`;
  const label = (
    <span className="fp-num">
      {s.label}
      {s.poe && <span className="fp-poe" aria-hidden="true">ϟ</span>}
    </span>
  );
  return (
    <button
      type="button"
      className={cls}
      style={{ gridRow, gridColumn }}
      title={describe(s, p)}
      aria-label={describe(s, p)}
      aria-pressed={selected}
      disabled={!onSelect || !s.interface}
      onClick={() => s.interface && onSelect?.(s.interface)}
    >
      <span className="fp-socket" />
      {label}
    </button>
  );
}

export function FaceplateView({ blocks, extra = [], ports, selected, onSelect, compact }: {
  blocks: Block[];
  extra?: string[];
  ports?: Map<string, PortDTO>;
  selected?: string | null;
  onSelect?: (name: string) => void;
  compact?: boolean;
}) {
  return (
    <div className={`fp ${compact ? "compact" : ""}`}>
      <div className="fp-chassis" role="group" aria-label="Front panel">
        {blocks.map((b, bi) => {
          const colOf = (c: number) => c + 1 + (b.cluster_cols ? Math.floor(c / b.cluster_cols) : 0);
          return (
            <div key={bi} className="fp-block">
              {b.label && b.ports.length > 1 && <div className="fp-block-label">{b.label}</div>}
              <div className="fp-grid" style={{ gridTemplateColumns: columns(b), gridTemplateRows: `repeat(${b.rows}, auto)` }}>
                {b.ports.map((s) => (
                  <PortButton
                    key={s.slot}
                    s={s}
                    p={s.interface ? ports?.get(s.interface) : undefined}
                    selected={!!s.interface && s.interface === selected}
                    onSelect={onSelect}
                    gridRow={s.row + 1}
                    gridColumn={colOf(s.col)}
                  />
                ))}
              </div>
            </div>
          );
        })}
      </div>
      {extra.length > 0 && (
        <div className="fp-extra">
          <span className="muted">Not on the layout:</span>
          {extra.map((name, i) => {
            const p = ports?.get(name);
            const s: Slot = { slot: -1 - i, number: 0, row: 0, col: i, label: p?.display ?? name, kind: p?.kind ?? "rj45", interface: name };
            return (
              <PortButton key={name} s={s} p={p} selected={name === selected} onSelect={onSelect} gridRow={1} gridColumn={i + 1} />
            );
          })}
        </div>
      )}
    </div>
  );
}
