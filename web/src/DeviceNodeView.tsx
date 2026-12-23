import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import type { TopoNode, WirelessLink } from "./api";
import { Icon } from "./Icons";
import type { Front } from "./front";
import { FrontView } from "./FrontView";
import { bandText, signalColor, wifiText } from "./wifi";
import { bmcKind, controllerKind, hostName } from "./bmc";
import { MAX_SERVICES, type CardDetails, type PoolBlock } from "./cardDetails";
import type { Mark, Problem } from "./mapLens";
import type { Fold } from "./fold";
import { formatSpeed } from "./edges";
import { noDataText, statusOf, statusText } from "./status";
import { sinceText } from "./time";

export interface DeviceNodeData extends Record<string, unknown> {
  device: TopoNode;
  flash: boolean; // changed in a recent event
  cables?: number; // links touching it
  wifi?: WirelessLink; // the access point it's on
  topSpeed?: number; // its fastest link that is up, Mb/s
  dim?: boolean; // not matching the map's search, or not what the map points out
  mark?: Mark; // part of what the map points out
  problem?: Problem; // what is wrong with it
  port?: { tag: string; title: string }; // where it is plugged in
  fold?: Fold; // not a device: the clients of one
  front?: Front; // a router or switch drawn as the hardware it is
  frontX?: number; // where that card starts, from the node's own left
  details?: CardDetails; // what's running on it, its pools and drives
}

export type DeviceNode = Node<DeviceNodeData, "device">;

export const kindLabel: Record<string, string> = {
  router: "Router",
  switch: "Switch",
  ap: "Access point",
  server: "Server",
  nas: "NAS",
  unmanaged: "Unmanaged switch",
  client: "Client",
  other: "Device",
};

// Small line icons per kind (stroke = currentColor).
export function KindIcon({ kind }: { kind: string }) {
  const p = { fill: "none", stroke: "currentColor", strokeWidth: 1.6, strokeLinecap: "round" as const, strokeLinejoin: "round" as const };
  switch (kind) {
    case "router":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <circle cx="12" cy="12" r="8" {...p} />
          <path d="M8 12h8M12 8v8M9.5 9.5 12 7l2.5 2.5M9.5 14.5 12 17l2.5-2.5" {...p} />
        </svg>
      );
    case "switch":
    case "unmanaged":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="3" y="8" width="18" height="8" rx="1.5" {...p} />
          <path d="M6.5 12h1M9.5 12h1M12.5 12h1M15.5 12h1" {...p} />
        </svg>
      );
    case "ap":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M5 10a10 10 0 0 1 14 0M8 13a6 6 0 0 1 8 0M11 16a2 2 0 0 1 2 0" {...p} />
          <circle cx="12" cy="18.5" r="0.8" {...p} />
        </svg>
      );
    case "server":
    case "nas":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="5" y="4" width="14" height="7" rx="1.2" {...p} />
          <rect x="5" y="13" width="14" height="7" rx="1.2" {...p} />
          <path d="M8 7.5h.01M8 16.5h.01" {...p} />
        </svg>
      );
    case "client":
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="4" y="5" width="16" height="11" rx="1.2" {...p} />
          <path d="M9 19h6M12 16v3" {...p} />
        </svg>
      );
    default:
      return (
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="5" y="5" width="14" height="14" rx="2" {...p} />
        </svg>
      );
  }
}

export { statusOf };

/** Leaf devices drawn as a compact pill; everything else as a card. */
export const compactKinds = new Set(["client"]);

function Pool({ pool }: { pool: PoolBlock }) {
  const bad = pool.status === "degraded" ? "degraded" : pool.status === "warning" || (pool.used ?? 0) >= 80 ? "warning" : "";
  return (
    <div className={`nd-pool ${bad}`}>
      <div className="nd-pool-head">
        <strong>{pool.name}</strong>
        <small>{pool.about}</small>
        {pool.status && pool.status !== "ok" && pool.status !== "unknown" && <span className="nd-state">{pool.status}</span>}
        {pool.used !== undefined && <span className="nd-used">{Math.round(pool.used)}%</span>}
      </div>
      {pool.used !== undefined && (
        <div className="nd-bar">
          <i style={{ width: `${Math.min(100, Math.max(0, pool.used))}%` }} />
        </div>
      )}
      {pool.drives.length > 0 && (
        <>
          <div className="nd-drives">
            {pool.drives.map((d) => (
              <span key={d.name} className={`nd-drive ${d.status}`} title={d.title} aria-label={d.name}>
                <svg viewBox="0 0 16 20" aria-hidden="true">
                  <rect x="1.5" y="1.5" width="13" height="17" rx="2" />
                  <circle cx="8" cy="8" r="3.6" />
                  <path d="M8 8h.01M5 15.5h6" />
                </svg>
              </span>
            ))}
          </div>
          <small className="nd-note">{pool.drivesAbout}</small>
        </>
      )}
    </div>
  );
}

function Details({ details }: { details: CardDetails }) {
  const { services, stopped, pools } = details;
  return (
    <>
      {pools.length > 0 && (
        <div className="node-detail">
          <div className="nd-title">Pools and drives</div>
          {pools.map((p) => (
            <Pool key={p.name} pool={p} />
          ))}
        </div>
      )}
      {(services.length > 0 || stopped.length > 0) && (
        <div className="node-detail">
          <div className="nd-title">
            Running <span>{services.length}</span>
          </div>
          <ul className="nd-services">
            {services.slice(0, MAX_SERVICES).map((s) => (
              <li key={s.key} title={s.title}>
                <i className={`node-dot dot-${s.status}`} aria-label={statusText[s.status]} />
                <span className="nd-name">{s.name}</span>
              </li>
            ))}
          </ul>
          {services.length > MAX_SERVICES && (
            <small className="nd-note" title={services.slice(MAX_SERVICES).map((s) => s.name).join("\n")}>
              +{services.length - MAX_SERVICES} more
            </small>
          )}
          {stopped.length > 0 && (
            <small className="nd-note" title={stopped.join("\n")}>
              {stopped.length} not running
            </small>
          )}
        </div>
      )}
    </>
  );
}

/** What a card says when the map is zoomed out: what is wrong, else what it runs, else its address. */
function keyFact({ device: d, problem }: DeviceNodeData): string {
  if (statusOf(d) === "nodata") return "no data"; // since when doesn't fit beside its port: closer up, pointed at and in the panel
  if (problem?.alerts) return `${problem.alerts} alert${problem.alerts === 1 ? "" : "s"}`;
  if (d.health?.degraded) return `${d.health.degraded} degraded`;
  if (d.health?.warning) return `${d.health.warning} warning${d.health.warning === 1 ? "" : "s"}`;
  if (d.guests?.total) return `${d.guests.running} running`;
  return d.mgmt_ip || d.model_name || d.model || (kindLabel[d.kind] ?? d.kind);
}

/** Whether a card can be its hardware: not one whose bottom row says something only it does. */
export const canFront = (d: TopoNode) => !d.bmc && !d.bmc_of && !d.guests?.total && !d.wifi_only;

/** Under the name of a card with a front. */
export function frontText(data: DeviceNodeData): string {
  const d = data.device;
  return data.mark?.note || trouble(data) || (statusOf(d) === "nodata" && `no data since ${sinceText(d.no_data!.since)}`) || [d.model_name || d.model || d.vendor, d.mgmt_ip].filter(Boolean).join(" · ") || (kindLabel[d.kind] ?? d.kind);
}

/** What is wrong, short, for a card without the row that says it; "" when nothing is. */
function trouble({ device: d, problem }: DeviceNodeData): string {
  return [
    problem?.alerts ? `${problem.alerts} alert${problem.alerts === 1 ? "" : "s"}` : "",
    d.health?.degraded ? `${d.health.degraded} degraded` : "",
    d.health?.warning ? `${d.health.warning} warning${d.health.warning === 1 ? "" : "s"}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

export function DeviceNodeView({ data, selected }: NodeProps<DeviceNode>) {
  const d = data.device;
  const st = statusOf(d);
  const model = d.model_name || d.model || d.vendor;
  const cls = `node node-${d.kind} st-${st} ${selected ? "sel" : ""} ${data.flash ? "flash" : ""} ${data.dim ? "dim" : ""} ${data.mark ? `mark-${data.mark.tone}` : ""}`;
  const wrong = [noDataText(d), ...(data.problem?.lines ?? [])].filter((x, i, all) => x && all.indexOf(x) === i).map((x) => `\n${x}`).join("");
  const handles = (
    <>
      {/* Edges float between node borders; these handles only satisfy React Flow. */}
      <Handle type="target" position={Position.Top} className="hidden-handle" isConnectable={false} />
      <Handle type="source" position={Position.Bottom} className="hidden-handle" isConnectable={false} />
    </>
  );
  const port = data.port && (
    <span className="node-port" title={data.port.title}>
      {data.port.tag}
    </span>
  );
  if (data.fold) {
    return (
      <div className={`${cls} compact fold`} title={`${d.name}: click to list them`}>
        {handles}
        <span className="node-icon">
          <KindIcon kind="client" />
        </span>
        <span className="node-name">{d.name}</span>
        {data.mark?.note && <span className="said">{data.mark.note}</span>}
        {st !== "up" && <span className={`node-dot dot-${st}`} aria-label={statusText[st]} />}
        <Icon name="chevronRight" size={14} />
      </div>
    );
  }
  if (d.bmc_of) {
    // A management controller: named after its server, with its kind.
    const k = controllerKind(d.bmc_of, d);
    return (
      <div className={`${cls} compact bmc`} title={`${k} of ${hostName(d.bmc_of)} · ${statusText[st]}${d.mgmt_ip ? ` · ${d.mgmt_ip}` : ""}`}>
        {handles}
        <span className="node-icon">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <rect x="6" y="6" width="12" height="12" rx="1.5" fill="none" stroke="currentColor" strokeWidth="1.6" />
            <path d="M9 3v3M12 3v3M15 3v3M9 18v3M12 18v3M15 18v3M3 9h3M3 12h3M3 15h3M18 9h3M18 12h3M18 15h3" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
          </svg>
        </span>
        <span className="node-name">
          <span className="bmc-tag">{k}</span> {hostName(d.bmc_of)}
          {d.mgmt_ip && <small>{d.mgmt_ip}</small>}
        </span>
        <span className={`node-dot dot-${st}`} aria-label={statusText[st]} />
      </div>
    );
  }
  if (compactKinds.has(d.kind) || d.wifi_only) {
    return (
      <div
        className={`${cls} compact ${d.wifi_only ? "air" : ""}`}
        title={`${d.name} · ${kindLabel[d.kind] ?? d.kind}, ${statusText[st]}${model ? ` · ${model}` : ""}${d.mgmt_ip ? ` · ${d.mgmt_ip}` : ""}${data.wifi ? `\nOn ${data.wifi.ap_name}: ${wifiText(data.wifi)}` : ""}${data.mark?.note ? `\n${data.mark.note}` : ""}${wrong}`}
      >
        {handles}
        {/* Its port on the switch says more than a client's icon. */}
        {port || (
          <span className="node-icon">
            <KindIcon kind={d.kind} />
          </span>
        )}
        <span className="node-name">{d.name || d.mgmt_ip}</span>
        {data.wifi && (
          <span className="node-air" style={{ color: signalColor(data.wifi.quality) }} aria-label={`Wi-Fi, ${data.wifi.quality} signal`}>
            <Icon name="wifi" size={13} />
          </span>
        )}
        <span className={`node-dot dot-${st}`} aria-label={statusText[st]} />
      </div>
    );
  }
  const front = data.front;
  if (front) {
    const bad = !data.mark?.note && trouble(data) ? (data.problem?.alerts || d.health?.degraded ? "bad" : "warn") : "";
    // Wider than its place on the map, which stays an ordinary card's, so nothing that was placed moves.
    return (
      <div className="node-slot">
        {handles}
        <div className={`${cls} fronted`} style={{ width: front.w, marginLeft: data.frontX }} title={`${kindLabel[d.kind] ?? d.kind}, ${statusText[st]}${wrong}`}>
          <div className="node-top">
            <div className="node-icon">
              <KindIcon kind={d.kind} />
            </div>
            <div className="node-body">
              <div className="node-name">
                <span className={`node-dot dot-${st}`} role="img" aria-label={statusText[st]} />
                <span>{d.name || d.mgmt_ip}</span>
                {st !== "up" && st !== "nodata" && <span className={`node-state s-${st}`}>{st === "unknown" ? "?" : st}</span>}
              </div>
              <div className={`node-far ${data.mark?.note ? "said" : bad}`}>
                {port}
                {data.mark?.note || keyFact(data)}
              </div>
              <div className={`node-sub ${data.mark?.note ? "said" : bad}`}>{frontText(data)}</div>
            </div>
          </div>
          <FrontView id={d.id} front={front} />
        </div>
      </div>
    );
  }
  return (
    <div className={cls} title={`${kindLabel[d.kind] ?? d.kind}, ${statusText[st]}${wrong}`}>
      {handles}
      <div className="node-top">
        <div className="node-icon">
          <KindIcon kind={d.kind} />
        </div>
        <div className="node-body">
          <div className="node-name">{d.name || d.mgmt_ip}</div>
          {/* Zoomed out, only the one fact that matters most. */}
          <div className={`node-far ${data.mark?.note ? "said" : ""}`}>
            {port}
            {data.mark?.note || keyFact(data)}
          </div>
          <div className={`node-sub ${data.mark?.note ? "said" : ""}`}>{data.mark?.note || (st === "nodata" && `no data since ${sinceText(d.no_data!.since)}`) || [model, d.mgmt_ip].filter(Boolean).join(" · ") || kindLabel[d.kind]}</div>
        </div>
        {/* Quiet when it's fine (decision 0112): a dot; anything else is said. */}
        {st === "up" || st === "nodata" ? <span className={`node-dot dot-${st}`} role="img" aria-label={statusText[st]} /> : <span className={`node-state s-${st}`}>{st === "unknown" ? "?" : st}</span>}
      </div>
      <div className="node-foot">
        {/* A device that's only on Wi-Fi has no cable count to show. */}
        {(!data.wifi || !!data.cables) && (
          <span className="nf" title="Cables to this device">
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <path d="M3 6h10M3 10h10M6 3v3M10 3v3M6 10v3M10 10v3" />
            </svg>
            {data.cables ?? 0}
          </span>
        )}
        {data.wifi && (
          <span className="nf wifi" style={{ color: signalColor(data.wifi.quality) }} title={`On ${data.wifi.ap_name}: ${wifiText(data.wifi)}`}>
            <Icon name="wifi" size={12} />
            {bandText(data.wifi)}
          </span>
        )}
        {(data.topSpeed ?? 0) > 0 && (
          <span className={`nf speed ${(data.topSpeed ?? 0) >= 10000 ? "fast" : ""}`} title="Fastest link that is up">
            {formatSpeed(data.topSpeed!)}
          </span>
        )}
        {d.guests && d.guests.total > 0 && (
          <span className="nf" title={`${d.guests.running} of ${d.guests.total} guests running`}>
            {d.guests.running}/{d.guests.total} guests
          </span>
        )}
        {d.health && (d.health.degraded > 0 || d.health.warning > 0) && (
          <span
            className={`nf health-${d.health.degraded > 0 ? "degraded" : "warning"}`}
            title={`Health: ${d.health.degraded} degraded, ${d.health.warning} need a look, ${d.health.ok} ok`}
          >
            {d.health.degraded > 0 ? `${d.health.degraded} degraded` : `${d.health.warning} warning`}
          </span>
        )}
        {!!data.problem?.alerts && (
          <span className="nf alert" title={data.problem.lines.join("\n")}>
            <Icon name="alerts" size={12} />
            {data.problem.alerts} alert{data.problem.alerts === 1 ? "" : "s"}
          </span>
        )}
        {d.bmc && (
          <span className={`nf bmc s-${d.bmc.status}`} title={`${bmcKind(d.vendor, d.model, d.bmc.vendor)}: ${d.bmc.name}${d.bmc.mgmt_ip ? ` (${d.bmc.mgmt_ip})` : ""}, ${d.bmc.status}`}>
            <i className={`node-dot dot-${d.bmc.status}`} />
            {bmcKind(d.vendor, d.model, d.bmc.vendor)}
          </span>
        )}
        <span className="nf kind">{kindLabel[d.kind] ?? d.kind}</span>
      </div>
      {data.details && <Details details={data.details} />}
    </div>
  );
}
