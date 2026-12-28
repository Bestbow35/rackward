import { controllerKind } from "./bmc";
import { JACK_Y, type ServerPanel } from "./serverCards";
import { href } from "./route";
import { noDataText, statusOf, statusText } from "./status";

// A network-only strip in faceplate order where known. The same equal-width columns
// are used by jackX when cables enter the card, including during a resize.
export function ServerPorts({ panel }: { panel: ServerPanel }) {
  const { jacks } = panel;
  if (!jacks.length) return null;
  return (
    <div className="server-ports">
      {jacks.length > 8 ? <span title={jacks.map((j) => j.title).join("\n")}>{jacks.length} connected interfaces</span> : jacks.map((j) => (
        <div key={j.id || j.label} title={j.title}>
          <svg width="20" height="16" viewBox="0 0 20 16" aria-hidden="true" style={{ marginTop: JACK_Y - 9 }}>
            <rect width="20" height="16" rx="2" fill="#232936" />
            {j.management && <rect x="1" y="1" width="18" height="14" rx="2" fill="none" stroke="#7c5cd6" strokeWidth="2" />}
            <path d="M3 3h14v8h-4v2H7v-2H3Z" fill={j.color || "#0c121c"} />
            <path d="M6 3v3m2-3v3m2-3v3m2-3v3m2-3v3" stroke="#151b28" strokeOpacity=".6" />
          </svg>
          <span className={j.management ? "bmc-tag" : undefined}>{j.label}</span>
        </div>
      ))}
    </div>
  );
}

export function ControllerRow({ panel }: { panel: ServerPanel }) {
  const c = panel.controller;
  if (!c?.bmc_of) return null;
  const kind = controllerKind(c.bmc_of, c);
  const st = statusOf(c);
  return (
    <a className="server-controller nodrag nokey" href={href({ page: "device", id: c.id })}
      title={[kind, c.name, c.mgmt_ip, noDataText(c) || statusText[st]].filter(Boolean).join(" · ")}
      onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()}>
      <i className={`node-dot dot-${st}`} aria-label={statusText[st]} />
      <strong>{kind}</strong>
      <span>{c.name}</span>
      {c.mgmt_ip && <small>{c.mgmt_ip}</small>}
    </a>
  );
}
