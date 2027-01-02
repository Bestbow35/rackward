import type { ReactNode } from "react";
import { UNKNOWN_SPEED } from "./cables";
import { Artwork } from "./faces/SocketArt";
import { isNetwork } from "./gear";
import { NODE_W } from "./layout";
import { serverGearLayout, type ServerPanel } from "./serverCards";

// Use the same projection as the cable router. The card border is outside
// this strip, so its origin is one pixel inside the router's coordinates.
export function ServerGearView({ panel, width = NODE_W }: { panel: ServerPanel; width?: number }) {
  const box = serverGearLayout(panel, width);
  if (!panel.artwork || !box) return null;
  const { plan, preset, live, sockets } = panel.artwork;
  const { scale, height } = box;
  const left = box.x - 1, top = box.y - 1;
  const plugs = new Map<string, string>();
  const labels: ReactNode[] = [];
  const holes = plan.holes.map(hole => {
    const { socket } = hole;
    if (!isNetwork(socket)) return hole;
    const index = sockets.get(socket.key);
    const jack = index === undefined ? undefined : panel.jacks[index];
    const mgmt = socket.key === "bmc";
    const stale = plan.stale || (mgmt && panel.controller?.no_data);
    const down = jack?.color === "var(--down)";
    if (jack?.id && jack.color) plugs.set(socket.key, stale && !down ? UNKNOWN_SPEED : jack.color);

    // Keep the printed number legible even when the chassis shrinks to a
    // single column. The full interface and peer remain available on hover.
    const x = left + (hole.x + hole.w / 2) * scale;
    const y = top + hole.y * scale;
    const w = hole.w * scale, h = hole.h * scale;
    const size = scale < .7 ? 8 : 9;
    const line = size + 1;
    const label = mgmt ? jack?.label || socket.label : socket.label;
    const below = Math.min(y + h + 1, height - 1 - line);
    const clear = below >= y + h / 2 && !plan.holes.some(other =>
      other.y > hole.y && top + other.y * scale < below + line &&
      other.x < hole.x + hole.w && other.x + other.w > hole.x);
    if (clear) {
      const connected = mgmt || !!jack?.id;
      labels.push(
        <div key={socket.key} title={jack?.title || socket.label}
          style={{ position: "absolute", left: x, top: y, transform: "translateX(-50%)", width: mgmt ? "max-content" : w, height: below - y + line }}>
          <span className={mgmt ? "bmc-tag" : undefined} style={{
            marginTop: below - y, lineHeight: line + "px", fontSize: size, fontWeight: 750,
            color: connected ? "#fff" : "#182835", borderRadius: 2,
            background: mgmt ? "#7140c7" : !connected ? "#c6d0d6" : down ? "var(--down)" : "#124178",
          }}>{label}</span>
        </div>,
      );
    }
    const controller = mgmt ? { name: panel.controller?.name, on: !!jack?.id && !down && !stale } : undefined;
    return { ...hole, label: !clear, controller };
  });
  return (
    <div className="server-ports" style={{ position: "relative", height, padding: 0, overflow: "hidden" }}>
      <div style={{ position: "absolute", left, top, width: plan.w * scale, height: plan.h * scale }}>
        <Artwork plan={{ ...plan, holes }} preset={preset} live={live} plugs={plugs} />
      </div>
      {labels}
    </div>
  );
}
