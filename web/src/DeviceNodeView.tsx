import { useState } from "react";
import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import type { MapCard, TopoNode, WirelessLink } from "./api";
import { CardGrip, CardLists } from "./CardLists";
import { t, tn } from "./i18n";
import { Icon } from "./Icons";
import type { Front } from "./front";
import { ServerGearView } from "./ServerGearView";
import { ControllerRow, ServerPorts } from "./ServerPanelView";
import type { ServerPanel } from "./serverCards";
import { FrontView } from "./FrontView";
import { DeviceIcon } from "./DevicePictureView";
import { pictureName, pictureOf } from "./devicePicture";
import { KindIcon } from "./KindIcon";
import { bandText, qualityText, signalColor, wifiText } from "./wifi";
import { bmcKind, controllerKind, hostName } from "./bmc";
import type { CardDetails } from "./cardDetails";
import type { Mark, Problem } from "./mapLens";
import type { Fold } from "./fold";
import { formatSpeed } from "./edges";
import { noDataText, statusOf, statusText, statusWord } from "./status";
import { sinceText } from "./time";
import { useCanEdit } from "./role";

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
  server?: ServerPanel;
  thumbnail?: React.ReactNode;
  front?: Front; // a router or switch drawn as the hardware it is
  frontX?: number; // where that card starts, from the node's own left
  details?: CardDetails; // what's running on it, its pools and drives
  card?: MapCard; // its size and what is folded away, when not as usual
}

export type DeviceNode = Node<DeviceNodeData, "device">;

export const kindLabel: Record<string, string> = {
  router: t("Router"),
  switch: t("Switch"),
  ap: t("Access point"),
  server: t("Server"),
  nas: "NAS",
  unmanaged: t("Unmanaged switch"),
  client: t("Client"),
  other: t("Device"),
};

export { statusOf };

/** Leaf devices drawn as a compact pill; everything else as a card. */
export const compactKinds = new Set(["client"]);

/** What a card says when the map is zoomed out: what is wrong, else what it runs, else its address. */
function keyFact({ device: d, problem }: DeviceNodeData): string {
  if (statusOf(d) === "nodata") return t("no data"); // since when doesn't fit beside its port: closer up, pointed at and in the panel
  if (problem?.alerts) return tn(problem.alerts, "{n} alert", "{n} alerts");
  if (d.health?.degraded) return t("{n} degraded", { n: d.health.degraded });
  if (d.health?.warning) return tn(d.health.warning, "{n} warning", "{n} warnings");
  if (d.guests?.total) return t("{n} running", { n: d.guests.running });
  return d.mgmt_ip || d.model_name || d.model || (kindLabel[d.kind] ?? d.kind);
}

/** Whether a card can be its hardware: not one whose bottom row says something only it does. */
export const canFront = (d: TopoNode) => !d.bmc && !d.bmc_of && !d.guests?.total && !d.wifi_only;

/** Its model and address. The address is always whole; the model gives way (decision 0123). */
function ModelAndIP({ model, d }: { model?: string; d: TopoNode }) {
  if (!model && !d.mgmt_ip) return <>{kindLabel[d.kind] ?? d.kind}</>;
  return (
    <span className="node-addr" title={[model, d.mgmt_ip].filter(Boolean).join(" · ")}>
      {model && <span>{model}</span>}
      {d.mgmt_ip && <span>{d.mgmt_ip}</span>}
    </span>
  );
}

/** Said under the name instead of the model and address. */
const instead = (data: DeviceNodeData, wrong: string) => data.mark?.note || wrong || (statusOf(data.device) === "nodata" ? t("no data since {when}", { when: sinceText(data.device.no_data!.since) }) : "");

/** Under the name of a card with a front. */
export function frontText(data: DeviceNodeData): string {
  const d = data.device;
  return instead(data, trouble(data)) || [d.model_name || d.model || d.vendor, d.mgmt_ip].filter(Boolean).join(" · ") || (kindLabel[d.kind] ?? d.kind);
}

/** What is wrong, short, for a card without the row that says it; "" when nothing is. */
function trouble({ device: d, problem }: DeviceNodeData): string {
  return [
    problem?.alerts ? tn(problem.alerts, "{n} alert", "{n} alerts") : "",
    d.health?.degraded ? t("{n} degraded", { n: d.health.degraded }) : "",
    d.health?.warning ? tn(d.health.warning, "{n} warning", "{n} warnings") : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

export function DeviceNodeView({ data, selected }: NodeProps<DeviceNode>) {
  const d = data.device;
  const edits = useCanEdit();
  const [live, setLive] = useState<MapCard | null>(null); // while its corner is dragged
  const card = live ?? data.card;
  const st = statusOf(d);
  const picture = pictureOf(d);
  const what = (picture && pictureName[picture]) || (kindLabel[d.kind] ?? d.kind);
  const model = data.server?.artwork?.preset.gear.model || d.model_name || d.model || d.vendor;
  const cls = `node node-${d.kind} ${data.server ? "server-card" : ""} st-${st} ${selected ? "sel" : ""} ${data.flash ? "flash" : ""} ${data.dim ? "dim" : ""} ${data.mark ? `mark-${data.mark.tone}` : ""}`;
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
      <div className={`${cls} compact fold`} title={t("{name}: click to list them", { name: d.name })}>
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
      <div className={`${cls} compact bmc`} title={[t("{kind} of {host}", { kind: k, host: hostName(d.bmc_of) }), statusText[st], d.mgmt_ip].filter(Boolean).join(" · ")}>
        {handles}
        <span className="node-icon">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <rect x="6" y="6" width="12" height="12" rx="1.5" fill="none" stroke="currentColor" strokeWidth="1.6" />
            <path d="M9 3v3M12 3v3M15 3v3M9 18v3M12 18v3M15 18v3M3 9h3M3 12h3M3 15h3M18 9h3M18 12h3M18 15h3" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
          </svg>
        </span>
        <span className="node-name">
          <span className="bmc-tag">{k}</span> <span className="bmc-host">{hostName(d.bmc_of)}</span>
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
        title={`${d.name} · ${what}, ${statusText[st]}${model ? ` · ${model}` : ""}${d.mgmt_ip ? ` · ${d.mgmt_ip}` : ""}${data.wifi ? `\n${t("On {ap}: {how}", { ap: data.wifi.ap_name, how: wifiText(data.wifi) })}` : ""}${data.mark?.note ? `\n${data.mark.note}` : ""}${wrong}`}
      >
        {handles}
        {port}
        {/* Its port on the switch says more than the icon every client has. */}
        {(!port || picture) && <DeviceIcon d={d} />}
        <span className="node-name">{d.name || d.mgmt_ip}</span>
        {data.wifi && (
          <span className="node-air" style={{ color: signalColor(data.wifi.quality) }} aria-label={t("Wi-Fi, {quality} signal", { quality: qualityText(data.wifi.quality) })}>
            <Icon name="wifi" size={13} />
          </span>
        )}
        {d.vpn?.online && (
          <span className="net-tag" title={d.vpn.address ? t("In the private network {net} as {address}", { net: d.vpn.source, address: d.vpn.address }) : t("In the private network {net}", { net: d.vpn.source })}>
            VPN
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
            <DeviceIcon d={d} />
            <div className="node-body">
              <div className="node-name">
                <span className={`node-dot dot-${st}`} role="img" aria-label={statusText[st]} />
                <span>{d.name || d.mgmt_ip}</span>
                {st !== "up" && st !== "nodata" && <span className={`node-state s-${st}`}>{st === "unknown" ? "?" : statusText[st]}</span>}
              </div>
              <div className={`node-far ${data.mark?.note ? "said" : bad}`}>
                {port}
                {data.mark?.note || keyFact(data)}
              </div>
              <div className={`node-sub ${data.mark?.note ? "said" : bad}`}>{instead(data, trouble(data)) || <ModelAndIP model={model} d={d} />}</div>
            </div>
          </div>
          <FrontView id={d.id} front={front} />
        </div>
      </div>
    );
  }
  return (
    <div className={cls} style={(data.details || data.server) && { width: card?.w, maxHeight: data.server && card?.h ? Math.max(card.h, 214) : card?.h }} title={`${what}, ${statusText[st]}${wrong}`}>
      {handles}
      {data.server && (data.server.artwork
        ? <ServerGearView panel={data.server} width={card?.w} />
        : <ServerPorts panel={data.server} width={card?.w} />)}
      <div className="node-top">
        {data.thumbnail ?? <DeviceIcon d={d} />}
        <div className="node-body">
          <div className="node-name">{d.name || d.mgmt_ip}</div>
          {/* Zoomed out, only the one fact that matters most. */}
          <div className={`node-far ${data.mark?.note ? "said" : ""}`}>
            {port}
            {data.mark?.note || keyFact(data)}
          </div>
          <div className={`node-sub ${data.mark?.note ? "said" : ""}`}>{instead(data, "") || <ModelAndIP model={model} d={d} />}</div>
        </div>
        {/* Quiet when it's fine (decision 0112): a dot; anything else is said. */}
        {st === "up" || st === "nodata" ? <span className={`node-dot dot-${st}`} role="img" aria-label={statusText[st]} /> : <span className={`node-state s-${st}`}>{st === "unknown" ? "?" : statusText[st]}</span>}
      </div>
      <div className="node-foot">
        {/* A device that's only on Wi-Fi has no cable count to show. */}
        {(!data.wifi || !!data.cables) && (
          <span className="nf" title={t("Cables to this device")}>
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <path d="M3 6h10M3 10h10M6 3v3M10 3v3M6 10v3M10 10v3" />
            </svg>
            {data.cables ?? 0}
          </span>
        )}
        {data.wifi && (
          <span className="nf wifi" style={{ color: signalColor(data.wifi.quality) }} title={t("On {ap}: {how}", { ap: data.wifi.ap_name, how: wifiText(data.wifi) })}>
            <Icon name="wifi" size={12} />
            {bandText(data.wifi)}
          </span>
        )}
        {(data.topSpeed ?? 0) > 0 && (
          <span className={`nf speed ${(data.topSpeed ?? 0) >= 10000 ? "fast" : ""}`} title={t("Fastest link that is up")}>
            {formatSpeed(data.topSpeed!)}
          </span>
        )}
        {d.guests && d.guests.total > 0 && (
          <span className="nf" title={t("{n} of {all} guests running", { n: d.guests.running, all: d.guests.total })}>
            {t("{n}/{all} guests", { n: d.guests.running, all: d.guests.total })}
          </span>
        )}
        {d.health && (d.health.degraded > 0 || d.health.warning > 0) && (
          <span
            className={`nf health-${d.health.degraded > 0 ? "degraded" : "warning"}`}
            title={t("Health: {bad} degraded, {warn} need a look, {ok} ok", { bad: d.health.degraded, warn: d.health.warning, ok: d.health.ok })}
          >
            {d.health.degraded > 0 ? t("{n} degraded", { n: d.health.degraded }) : tn(d.health.warning, "{n} warning", "{n} warnings")}
          </span>
        )}
        {!!data.problem?.alerts && (
          <span className="nf alert" title={data.problem.lines.join("\n")}>
            <Icon name="alerts" size={12} /> {tn(data.problem.alerts, "{n} alert", "{n} alerts")}
          </span>
        )}
        {d.vpn && (
          <span className={`nf net ${d.vpn.online ? "" : "off"}`} title={`${d.vpn.address ? t("In the private network {net} as {address}", { net: d.vpn.source, address: d.vpn.address }) : t("In the private network {net}", { net: d.vpn.source })}, ${d.vpn.online ? t("connected") : t("not connected")}`}>
            VPN
          </span>
        )}
        {d.bmc && !data.server?.controller && (
          <span className={`nf bmc s-${d.bmc.status}`} title={`${bmcKind(d.vendor, d.model, d.bmc.vendor)}: ${d.bmc.name}${d.bmc.mgmt_ip ? ` (${d.bmc.mgmt_ip})` : ""}, ${statusWord(d.bmc.status)}`}>
            <i className={`node-dot dot-${d.bmc.status}`} />
            {bmcKind(d.vendor, d.model, d.bmc.vendor)}
          </span>
        )}
        <span className="nf kind">{what}</span>
      </div>
      {data.server && <ControllerRow panel={data.server} />}
      {data.details && <CardLists id={d.id} details={data.details} card={card} />}
      {edits && data.details && <CardGrip id={d.id} name={d.name || d.mgmt_ip || t("the card")} card={data.card} onLive={setLive} />}
    </div>
  );
}
