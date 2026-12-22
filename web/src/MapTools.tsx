// The map's own controls (decision 0112): the View menu, the bar that says
// what the map is pointing out, and the card of a clicked cable.
import { useEffect, useState, type ReactNode } from "react";
import { api, type IPAMReport, type RackItem, type TopoNode, type VLANDTO } from "./api";
import { formatSpeed, type LinkEdgeData } from "./edges";
import { Icon } from "./Icons";
import { Tip } from "./LinkEdgeView";
import { RemoveCableButton } from "./ManualTools";
import { sourceHelp } from "./linkText";
import { Menu } from "./Menu";
import { href } from "./route";
import { timeAgo } from "./time";
import { KindIcon } from "./DeviceNodeView";
import { noDataText, statusOf } from "./status";

/** One thing the View menu switches; the menu stays open, so several can be. */
export interface Switch {
  label: string;
  about?: string;
  on: boolean;
  toggle: () => void;
}

export function ViewMenu({ switches, vlans, vlan, onVLAN, children }: {
  switches: Switch[];
  vlans: VLANDTO[] | null; // null: no switch reports port VLANs
  vlan: number; // the one shown, 0 = none
  onVLAN: (id: number) => void;
  children?: ReactNode;
}) {
  return (
    <Menu
      title="What the map shows"
      className="ghost map-btn"
      label={
        <>
          <Icon name="eye" size={16} /> <span className="mb-label">View</span> <Icon name="chevronDown" size={14} className="menu-chev" />
        </>
      }
    >
      <div className="map-view" onClick={(e) => e.stopPropagation()}>
        <div className="dropdown-title">Show</div>
        {switches.map((s) => (
          <button key={s.label} type="button" role="menuitemcheckbox" aria-checked={s.on} onClick={s.toggle}>
            <span className={`mv-box ${s.on ? "on" : ""}`}>{s.on && <Icon name="check" size={13} />}</span>
            <span>
              {s.label}
              {s.about && <small>{s.about}</small>}
            </span>
          </button>
        ))}
        {vlans && (
          <>
            <div className="dropdown-title">Follow a VLAN</div>
            <div className="mv-vlans">
              {vlans.map((v) => (
                <button key={v.id} type="button" role="menuitemradio" aria-checked={vlan === v.id} onClick={() => onVLAN(vlan === v.id ? 0 : v.id)}>
                  <span className={`mv-box round ${vlan === v.id ? "on" : ""}`} />
                  <span>
                    {vlanName(v)}
                    {!!v.subnets?.length && <small>{v.subnets.join(", ")}</small>}
                  </span>
                </button>
              ))}
            </div>
          </>
        )}
        {children}
      </div>
    </Menu>
  );
}

export const vlanName = (v: VLANDTO) => (v.name ? `${v.name} (${v.id})` : `VLAN ${v.id}`);

/** Says what the map is pointing out, with a way to step through it and to stop. */
export function LensBar({ tone, title, children, onStep, at, of, onClose }: {
  tone: "bad" | "warn" | "on";
  title: ReactNode;
  children?: ReactNode;
  onStep?: (by: 1 | -1) => void;
  at?: number;
  of?: number;
  onClose: () => void;
}) {
  return (
    <section className={`lens floating lens-${tone}`} aria-label="What the map is showing">
      <div className="lens-text" role="status">
        <strong>{title}</strong>
        {children && <span className="lens-about">{children}</span>}
      </div>
      {onStep && (of ?? 0) > 1 && (
        <span className="lens-step">
          <button className="ghost icon-btn" onClick={() => onStep(-1)} aria-label="Previous" title="Previous">
            <Icon name="arrowLeft" size={16} />
          </button>
          <span className="muted small">
            {(at ?? 0) + 1} of {of}
          </span>
          <button className="ghost icon-btn" onClick={() => onStep(1)} aria-label="Next" title="Next">
            <Icon name="arrowRight" size={16} />
          </button>
        </span>
      )}
      <button className="ghost icon-btn" onClick={onClose} aria-label="Show the whole map again" title="Show the whole map again (Esc)">
        <Icon name="close" size={16} />
      </button>
    </section>
  );
}

/** "untagged 30 · tagged 1, 20" for one end of a cable, "" when its device doesn't report VLANs. */
function vlansAt(r: IPAMReport | null, device: string, iface: string, bond?: string): string {
  const ports = r?.switches.find((s) => s.id === device)?.ports;
  const p = ports?.find((x) => x.name === iface) ?? (bond ? ports?.find((x) => x.name === bond) : undefined);
  if (!p) return "";
  return [p.native ? `untagged ${p.native}` : "", p.all ? "every VLAN tagged" : p.tagged?.length ? `tagged ${p.tagged.join(", ")}` : ""].filter(Boolean).join(" · ");
}

/** A clicked cable: both ends, how it was found, its VLANs, and where to go from it. */
export function CableCard({ data, at, color, from, to, ipam, onOpen, onRemoved, onClose }: {
  data: LinkEdgeData;
  at: { x: number; y: number };
  color: string;
  from: TopoNode;
  to: TopoNode;
  ipam: IPAMReport | null;
  onOpen: (id: string) => void;
  onRemoved: () => void;
  onClose: () => void;
}) {
  const [items, setItems] = useState<RackItem[]>([]);
  useEffect(() => {
    let live = true;
    api
      .racks()
      .then((r) => live && setItems(r.racks.flatMap((x) => x.items).filter((i) => i.device_id === from.id || i.device_id === to.id)))
      .catch(() => undefined); // no racks: no links to them
    return () => {
      live = false;
    };
  }, [from.id, to.id]);
  const state = data.down ? "Down" : [formatSpeed(data.speedMbps) || "Speed not reported", data.partial ? `${data.downs} of its ${data.links.length} cables are down` : "", noDataText({ no_data: data.noData })].filter(Boolean).join(", ");
  const evidence = [...new Set(data.links.flatMap((l) => l.evidence ?? []))];
  const first = data.links[0]!;
  const vlans = [
    [from, vlansAt(ipam, from.id, first.a.interface, first.a.bond)],
    [to, vlansAt(ipam, to.id, first.b.interface, first.b.bond)],
  ] as const;
  const since = data.links.reduce((s, l) => (l.first_seen < s ? l.first_seen : s), first.first_seen);
  const name = (n: TopoNode) => n.name || n.mgmt_ip || "Device";
  return (
    <Tip at={at} color={color} open>
      <div className="cc" role="dialog" aria-label={`Cable between ${name(from)} and ${name(to)}`}>
        <button className="close" onClick={onClose} aria-label="Close" title="Close (Esc)">
          <Icon name="close" size={16} />
        </button>
        <div className="lt-ends">
          <button className="linklike" onClick={() => onOpen(from.id)}>
            {name(from)}
          </button>
          <span />
          <button className="linklike" onClick={() => onOpen(to.id)}>
            {name(to)}
          </button>
          {data.links.map((l) => (
            <div key={l.id} className={`lt-row ${l.status === "down" ? "down" : ""}`}>
              <span className="lt-port">{l.a.label || l.a.interface || "—"}</span>
              <span className="lt-join" />
              <span className="lt-port">{l.b.label || l.b.interface || "—"}</span>
            </div>
          ))}
        </div>
        <dl className="cc-facts">
          <div>
            <dt>{data.down ? "State" : "Speed"}</dt>
            <dd className={data.down ? "bad" : ""}>{state}</dd>
          </div>
          {vlans.map(
            ([n, text]) =>
              text && (
                <div key={n.id}>
                  <dt>VLANs on {name(n)}</dt>
                  <dd>{text}</dd>
                </div>
              ),
          )}
          <div>
            <dt>Known</dt>
            <dd>
              {sourceHelp[data.source] ?? data.source}. First seen {timeAgo(since)}.
              {evidence.length > 0 && data.source !== "manual" && (
                <details>
                  <summary>What says so</summary>
                  <ul>
                    {evidence.map((e) => (
                      <li key={e}>{e}</li>
                    ))}
                  </ul>
                </details>
              )}
            </dd>
          </div>
        </dl>
        {(items.length > 0 || data.source === "manual") && (
          <div className="cc-actions">
            {items.map((i) => (
              <a key={i.id} className="button small" href={href({ page: "racks", item: i.id })}>
                <Icon name="rack" size={14} /> {name(i.device_id === from.id ? from : to)} in Racks
              </a>
            ))}
            {data.source === "manual" && data.links.map((l) => <RemoveCableButton key={l.id} id={l.id} onDone={onRemoved} />)}
          </div>
        )}
      </div>
    </Tip>
  );
}

/** What is in a card of folded clients, in the side panel's place: each one's port, and its own panel on a click. */
export function FoldPanel({ on, rows, onOpen, onAll, onClose }: {
  on: string; // the device they are plugged into
  rows: { n: TopoNode; port: string }[];
  onOpen: (id: string) => void;
  onAll: () => void;
  onClose: () => void;
}) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === "Escape" && !(e.target as HTMLElement).closest?.("input, select, textarea, .modal") && onClose();
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [onClose]);
  return (
    <aside className="panel" aria-label={`Clients on ${on}`}>
      <button className="close" onClick={onClose} aria-label="Close" title="Close (Esc)">
        <Icon name="close" size={18} />
      </button>
      <header className="sp-head">
        <span className="sp-icon node-client">
          <KindIcon kind="client" />
        </span>
        <div className="sp-title">
          <h2>{rows.length} clients</h2>
          <div className="sp-sub">plugged into {on}</div>
        </div>
      </header>
      <ul className="fold-list">
        {rows.map(({ n, port }) => (
          <li key={n.id}>
            <button onClick={() => onOpen(n.id)}>
              <span className="mono">{port || "—"}</span>
              <span className="name">{n.name || n.mgmt_ip}</span>
              <span className={`dot dot-${statusOf(n)}`} />
            </button>
          </li>
        ))}
      </ul>
      <button onClick={onAll}>
        Show every client on the map
      </button>
    </aside>
  );
}
