// Draws a device's front panel from /api/devices/{id}/ports (or an editor
// preview). Each port is a button; clicking one selects it.
import type { CSSProperties } from "react";
import type { Block, PortDTO, Slot } from "./api";
import { formatSpeed } from "./edges";
import { t } from "./i18n";
import { frontLook } from "./looks";

export const cage = (kind: string) => kind !== "rj45" && kind !== "ethernet" && kind !== "console";

/** Each port's lights start at their own point in the blink, so a switch doesn't flash in step (decision 0085). */
export function ledOffset(key: string | number): CSSProperties {
  let h = 0;
  for (const ch of String(key)) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return { ["--bd" as string]: `-${((h % 30) / 10).toFixed(1)}s` };
}

/** A port that draws PoE (discovered on it) blinks its PoE light. */
export const drawsPoE = (p: PortDTO | undefined) => !!p?.poe_watts && p.poe_watts > 0;

export type PortState = "up" | "linked" | "down" | "absent";

export function portState(p: PortDTO | undefined): PortState {
  if (!p || (p.controller_id && !p.links.length)) return "absent";
  if (!p.oper_up) return "down";
  return p.links.length > 0 ? "linked" : "up";
}

const stateText: Record<PortState, string> = {
  linked: t("up, connected device known"),
  up: t("up, nothing identified on it"),
  down: t("no link"),
  absent: t("not reported by the device"),
};

export function describe(s: Slot, p: PortDTO | undefined): string {
  const state = !p && s.kind === "console" ? t("not a network port") : stateText[portState(p)];
  const parts = [`${p?.display ?? s.title ?? s.name ?? t("Port {n}", { n: s.label })}`, state];
  if (p?.oper_up && p.speed_mbps) parts.push(formatSpeed(p.speed_mbps));
  if (p?.poe_watts) parts.push(`PoE ${p.poe_watts.toFixed(1)} W`);
  for (const l of p?.links ?? []) parts.push(`→ ${l.remote_name}${l.remote.label ? " " + l.remote.label : ""}`);
  return parts.join(" · ");
}

/** The panel's lines: a block with break starts a new one (decision 0083). */
export function panelLines<T extends { break?: boolean }>(blocks: T[]): { b: T; i: number }[][] {
  const out: { b: T; i: number }[][] = [];
  blocks.forEach((b, i) => {
    if (i === 0 || b.break) out.push([]);
    out[out.length - 1]!.push({ b, i });
  });
  return out;
}

/** A line's blocks, those drawn under one another together (decision 0195). */
export function stacks<T extends { b: { below?: boolean } }>(line: T[]): T[][] {
  const out: T[][] = [];
  for (const x of line) {
    if (x.b.below && out.length) out[out.length - 1]!.push(x);
    else out.push([x]);
  }
  return out;
}

/** The panel's lines for the small drawings, where blocks under one another are one block. */
export function panelRows(blocks: Block[]): Block[][] {
  return panelLines(blocks).map((line) =>
    stacks(line).map((stack) => {
      if (stack.length === 1) return stack[0]!.b;
      const all = stack.map((x) => x.b);
      let from = 0;
      const ports = all.flatMap((b) => {
        const at = from;
        from += b.rows;
        return b.ports.map((s) => ({ ...s, row: s.row + at }));
      });
      return { ...all[0]!, type: all.find((b) => cage(b.type))?.type ?? all[0]!.type, label: undefined, rows: from, cols: Math.max(...all.map((b) => b.cols)), ports };
    }),
  );
}

/** A tall panel, as on a DIN rail: its columns start at the top and every number is under its socket. */
const isUpright = (line: { b: Block }[]) => line.some(({ b }) => b.below || b.rows >= 4);

/** Whether a socket is drawn upside down, its number under it: every other row, but not in a tall column of sockets. */
export const flipped = (b: Block, s: Slot) => b.rows > 1 && b.rows <= 4 && s.row % 2 === 1;

/** Empty port widths before a block. */
export function Spacer({ n }: { n?: number }) {
  if (!n) return null;
  return <span className="fp-spacer" style={{ width: `calc(${n} * (var(--fp-rj45) + 4px))` }} aria-hidden="true" />;
}

export function columns(b: Block): string {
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
  const cls = `fp-port ${cage(s.kind) ? "cage" : "rj45"} ${s.kind === "console" ? "console" : ""} st-${st} ${fast ? "fast" : ""} ${selected ? "sel" : ""} ${s.row === 0 ? "top" : "bottom"}`;
  const lit = !!p?.oper_up && s.kind !== "console";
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
      style={{ gridRow, gridColumn, ...ledOffset(s.interface ?? s.slot) }}
      title={describe(s, p)}
      aria-label={describe(s, p)}
      aria-pressed={selected}
      disabled={!onSelect || !s.interface}
      onClick={() => s.interface && onSelect?.(s.interface)}
    >
      <span className="fp-socket">
        {lit && <i className="fp-led lk" />}
        {lit && !cage(s.kind) && <i className="fp-led ac" />}
        {drawsPoE(p) && !cage(s.kind) && <i className="fp-led pw" />}
      </span>
      {label}
    </button>
  );
}

export function FaceplateView({ blocks, extra = [], ports, selected, onSelect, compact, look, heightU = 1 }: {
  blocks: Block[];
  look?: string;
  heightU?: number;
  extra?: string[];
  ports?: Map<string, PortDTO>;
  selected?: string | null;
  onSelect?: (name: string) => void;
  compact?: boolean;
}) {
  const front = frontLook(look);
  // A rack unit is drawn full width and as tall as its units; a desktop box wraps its ports.
  const shape = front ? `fin-${front.finish} ${front.light ? "" : "dark"} ${front.desk ? "desk" : "rack"} at-${front.align} ${front.screen ? "has-screen" : ""}` : "";
  return (
    <div className={`fp ${compact ? "compact" : ""}`}>
      <div
        className={`fp-chassis ${front ? `fin ${shape}` : ""}`}
        style={front && !front.desk && heightU > 1 && !compact ? { minHeight: heightU * 76 } : undefined}
        role="group"
        aria-label={t("Front panel")}
      >
        {front?.screen && <span className="fp-screen" aria-hidden="true" />}
        {panelLines(blocks).map((line, li) => (
          <div key={li} className={`fp-line ${isUpright(line) ? "upright" : ""}`}>
            {stacks(line).map((stack) => {
              const drawn = stack.map(({ b, i: bi }) => {
              const colOf = (c: number) => c + 1 + (b.cluster_cols ? Math.floor(c / b.cluster_cols) : 0);
              return (
                <div key={bi} className="fp-block-wrap">
                  <Spacer n={b.gap} />
                  <div className="fp-block">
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
                </div>
              );
              });
              return stack.length > 1 ? <div key={stack[0]!.i} className="fp-stack">{drawn}</div> : drawn;
            })}
          </div>
        ))}
      </div>
      <ExtraPorts extra={extra} ports={ports} selected={selected} onSelect={onSelect} />
    </div>
  );
}

/** Ports the device has that aren't on its front. */
export function ExtraPorts({ extra, ports, selected, onSelect }: { extra: string[]; ports?: Map<string, PortDTO>; selected?: string | null; onSelect?: (name: string) => void }) {
  if (!extra.length) return null;
  return (
    <div className="fp-extra">
      <span className="muted">{t("Not on the layout:")}</span>
      {extra.map((name, i) => {
        const p = ports?.get(name);
        const s: Slot = { slot: -1 - i, number: 0, row: 0, col: i, label: p?.display ?? name, kind: p?.kind ?? "rj45", interface: name };
        return <PortButton key={name} s={s} p={p} selected={name === selected} onSelect={onSelect} gridRow={1} gridColumn={i + 1} />;
      })}
    </div>
  );
}
