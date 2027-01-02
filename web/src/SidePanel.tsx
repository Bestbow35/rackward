// The map's side panel for one device: who it is, its live front panel (for
// anything with ports), its facts, its connections, guests and recent changes.
import { hypervisorRole } from "./hostRoles";
import { useEffect, useState } from "react";
import { api, guestIdShown, guestWord, type DeviceDetail, type DeviceLink, type Ports, type SuggestionDTO, type TopoNode, type WirelessLink } from "./api";
import { dateLocale, t, tc } from "./i18n";
import { rich } from "./rich";
import { bandText, originText, qualityText, rateText, signalColor, signalText, wifiText } from "./wifi";
import { WifiByHand } from "./WifiForm";
import { ManualDeviceActions, RemoveCableButton, RenameButton, TypeButton } from "./ManualTools";
import { formatSpeed } from "./edges";
import { sinceText, timeAgo } from "./time";
import { href } from "./route";
import { kindLabel } from "./DeviceNodeView";
import { DeviceIcon } from "./DevicePictureView";
import { KindIcon } from "./KindIcon";
import { DeviceHardware, usePlacement } from "./HardwareViews";
import { managementPort, PortPanel } from "./PortPanel";
import { speedColor, UNKNOWN_SPEED } from "./cables";
import { Icon } from "./Icons";
import { BmcCard, showsBmc } from "./BmcCard";
import { sourceHelp, sourceName } from "./linkText";
import { healthWord, statusOf, statusText } from "./status";
import { Usb, usbKnown } from "./Usb";
import { ImpactSection } from "./ImpactCard";
import { controllerKind, hostName } from "./bmc";
import { useCanEdit } from "./role";
import { usageLine } from "./usage";
import { ZoneField, type DeviceZone } from "./ZoneField";

function Connection({ l, onSelect, onChanged }: { l: DeviceLink; onSelect: (id: string) => void; onChanged?: () => void }) {
  const down = l.status === "down";
  const color = down ? "var(--down)" : l.speed_mbps ? speedColor(l.speed_mbps) : UNKNOWN_SPEED;
  return (
    <li className={`sp-link ${down ? "down" : ""}`} style={{ ["--lc" as string]: color }}>
      <span className="sp-port" title={l.local.label ? t("This device's port {port}", { port: l.local.label }) : t("This device's port isn't reported")}>
        {l.local.label || <span className="muted">—</span>}
      </span>
      <span className="sp-wire" aria-hidden="true" />
      <span className="sp-remote">
        <button className="linklike" onClick={() => onSelect(l.remote.device_id)}>
          {l.remote_name}
        </button>
        <span className="sp-remote-port">{l.remote.label ? l.remote.label : t("port not reported")}</span>
      </span>
      <span className="sp-meta">
        <span className={`sp-speed ${down ? "bad" : ""}`}>{down ? tc("status", "down") : formatSpeed(l.speed_mbps ?? 0) || "—"}</span>
        <span className={`src src-${l.source}`} title={[sourceHelp[l.source], ...(l.evidence ?? [])].filter(Boolean).join("\n")}>
          {sourceName[l.source] ?? l.source}
        </span>
        {l.source === "manual" && onChanged && <RemoveCableButton id={l.id} onDone={onChanged} />}
      </span>
    </li>
  );
}

/** An access point's Wi-Fi devices; one on the map can be picked. */
function OnThisAP({ clients, onMap, onSelect }: { clients: WirelessLink[]; onMap: TopoNode[]; onSelect: (id: string) => void }) {
  const [all, setAll] = useState(false);
  const here = new Set(onMap.map((n) => n.id));
  // Those on the map first.
  const sorted = [...clients].sort((a, b) => Number(here.has(b.device_id)) - Number(here.has(a.device_id)));
  const shown = all ? sorted : sorted.slice(0, 8);
  return (
    <section className="sp-sec">
      <h3>
        {t("On Wi-Fi here")} <span className="count">{clients.length}</span>
      </h3>
      <ul className="sp-wifi">
        {shown.map((w) => (
          <li key={w.device_id} title={wifiText(w)}>
            <span className="wifi-dot" style={{ background: signalColor(w.quality) }} aria-hidden="true" />
            <span className="name">
              {here.has(w.device_id) ? (
                <button className="linklike" onClick={() => onSelect(w.device_id)}>
                  {w.device_name}
                </button>
              ) : (
                <a href={href({ page: "device", id: w.device_id })}>{w.device_name}</a>
              )}
            </span>
            <span className="muted small">
              {w.band ? `${w.band} GHz · ` : ""}
              {signalText(w) || originText(w)}
            </span>
          </li>
        ))}
      </ul>
      {clients.length > 8 && (
        <button className="linklike small" onClick={() => setAll(!all)}>
          {all ? t("Show fewer") : t("Show all {n}", { n: clients.length })}
        </button>
      )}
    </section>
  );
}

/**
 * Where a Wi-Fi device is placed on the map (decision 0062): in its access point's Wi-Fi group, taken out of it,
 * placed by hand, or under its access point as the map places it. onBack: Add back to the Wi-Fi group (out), or
 * Put back under the access point (placed by hand).
 */
export interface WiFiPlace {
  apName: string;
  place: "group" | "out" | "hand" | "auto";
  onBack?: () => void;
  /** In the group: take it out (the one way to split a group outside editing it). */
  onTakeOut?: () => void;
}

const placeText: Record<WiFiPlace["place"], (ap: string) => string> = {
  group: (ap) => t("Part of {ap}'s Wi-Fi group.", { ap }),
  out: (ap) => t("Taken out of {ap}'s Wi-Fi group: it stays where it was put.", { ap }),
  hand: (ap) => t("Placed by hand: it stays there while it's on {ap}.", { ap }),
  auto: (ap) => t("Placed under {ap}: it follows when it moves to another access point.", { ap }),
};

export function SidePanel({ id, version, nodes, onClose, onSelect, onChanged, onBmcSet, onImpact, arrange, arranged, wifiPlace, zone }: {
  id: string;
  version: number;
  nodes: TopoNode[];
  onClose: () => void;
  onSelect: (id: string) => void;
  onChanged: () => void; // a manual change: reload the map
  onBmcSet?: (set: { ctl: string; host?: string }) => void; // a controller was given a host
  onImpact?: () => void; // show what goes down with it on the map
  // An access point on the map: set out its Wi-Fi devices as its Wi-Fi group (decisions 0059, 0062).
  arrange?: () => void;
  arranged?: boolean; // it has a Wi-Fi group
  // A Wi-Fi device on the map: how it is placed, and how to put it back (decision 0062).
  wifiPlace?: WiFiPlace;
  zone?: DeviceZone; // the map zone it is in (decision 0191)
}) {
  const [d, setD] = useState<DeviceDetail | null>(null);
  const [ports, setPorts] = useState<Ports | null>(null);
  const [portsErr, setPortsErr] = useState("");
  const [behind, setBehind] = useState<Map<string, SuggestionDTO>>();
  const [err, setErr] = useState("");
  const [mine, setMine] = useState(0);
  const edits = useCanEdit();
  const changed = () => {
    setMine((x) => x + 1);
    onChanged();
  };
  const node = nodes.find((n) => n.id === id);
  const placement = usePlacement(node && !node.bmc_of ? id : undefined);
  const hasPorts = (node?.ports ?? 0) > 0 || !!placement?.item.gear || !!(node?.model && !node.bmc_of);

  useEffect(() => {
    let live = true;
    api
      .device(id)
      .then((x) => live && (setD(x), setErr("")))
      .catch((e: Error) => live && setErr(e.message));
    return () => {
      live = false;
    };
  }, [id, version, mine]);
  useEffect(() => {
    let live = true;
    if (!hasPorts) {
      setPorts(null);
      setPortsErr("");
      return;
    }
    api
      .ports(id)
      .then((p) => live && (setPorts(p), setPortsErr("")))
      .catch((e: Error) => live && (setPorts(null), setPortsErr(e.message)));
    // Ports that look like they lead to an unmanaged switch say what is behind them. Without it they say less.
    if (edits) api
      .suggestions()
      .then((r) => live && setBehind(new Map(r.suggestions.filter((s) => s.state === "open" && s.switch.device_id === id).map((s) => [s.switch.interface, s]))))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [id, version, hasPorts, edits]);
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === "Escape" && !(e.target as HTMLElement).closest?.("input, select, textarea, .modal, .dropdown-list") && onClose();
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [onClose]);

  const close = (
    <button className="close" onClick={onClose} aria-label={t("Close")} title={t("Close (Esc)")}>
      <Icon name="close" size={18} />
    </button>
  );
  if (err) {
    return (
      <aside className="panel">
        {close}
        <p className="error">{err}</p>
      </aside>
    );
  }
  if (!d || d.id !== id) {
    return (
      <aside className="panel">
        {close}
        <div className="sp-skeleton" aria-label={t("Loading")}>
          <i />
          <i />
          <i />
        </div>
      </aside>
    );
  }

  const st = statusOf(d);
  const model = d.model_name || [d.vendor, d.model || d.model_code].filter(Boolean).join(" ");
  const ctlKind = d.bmc_of ? controllerKind(d.bmc_of, d) : "";
  const role = hypervisorRole(d, d.guests);
  const facts: [string, string | undefined, boolean?][] = [
    [t("Type"), d.bmc_of ? t("Management controller ({kind})", { kind: ctlKind }) : d.guest_kind ? (guestWord[d.guest_kind] ?? d.guest_kind) : (kindLabel[d.kind] ?? d.kind)],
    [t("Management IP"), d.mgmt_ip, true],
    [t("Hostname"), d.hostname],
    [d.guest_kind === "app" ? t("App") : role?.platform ? t("Hypervisor") : t("OS"), [d.os, d.os_version].filter(Boolean).join(" ") || undefined],
    [t("In use now"), usageLine(d.usage) || undefined],
    [t("Serial"), d.serial, true],
    ["MAC", d.macs?.[0], true],
    [t("Runs on"), d.parent_name],
    [t("Seen by"), d.sources.join(", ")],
    [t("First seen"), new Date(d.first_seen).toLocaleDateString(dateLocale)],
    [t("Last seen"), timeAgo(d.last_seen)],
  ];
  const running = d.guests.filter((g) => g.present && g.status === "up").length;
  const jack = managementPort(ports, d);
  const links = [...d.links, ...(jack?.links ?? [])].sort(
    (a, b) => (a.local.label || "~").localeCompare(b.local.label || "~", undefined, { numeric: true }) || a.remote_name.localeCompare(b.remote_name),
  );
  const down = links.filter((l) => l.status === "down").length;
  const wifi = d.wireless.find((w) => w.device_id === d.id);
  const clients = d.wireless.filter((w) => w.ap_id === d.id);
  const onUSB = d.attached?.some((a) => a.device_id === d.id);
  const usb = usbKnown(d.id, d.attached, d.health);

  const management = (
    <BmcCard
      d={d}
      nodes={nodes}
      onDevice={onSelect}
      onChanged={(set) => {
        changed();
        if (set) onBmcSet?.(set);
      }}
    />
  );
  const isSwitch = ["switch", "router", "unmanaged"].includes(d.kind);
  const panel =
    ports?.device_id === id && (jack || ports.faceplate?.groups.length || ports.ports.some((p) => p.physical)) ? (
      <section className="sp-sec">
        <h3>
          {isSwitch ? t("Front panel") : t("Network ports")} <span className="live-tag">{t("live")}</span>
          {ports.faceplate?.approximate && (
            <span className="badge badge-warn" title={t("The layout of this model isn't known for certain. Choose the model on the device page.")}>
              {t("approximate")}
            </span>
          )}
        </h3>
        <PortPanel key={d.id} device={d} mount={placement?.item} data={ports} behind={behind} onDevice={onSelect} />
      </section>
    ) : portsErr ? (
      <section className="sp-sec">
        <h3>{t("Ports")}</h3>
        <p className="error small">{t("Couldn't read its ports: {error}", { error: portsErr })}</p>
      </section>
    ) : !d.guest_kind && !d.bmc_of ? (
      <DeviceHardware key={d.id} device={d} mount={placement?.item} live={ports?.device_id === id ? ports : undefined} />
    ) : null;
  const details = (
    <section className="sp-sec">
      <h3>{t("Details")}</h3>
      <dl className="sp-facts">
        {facts
          .filter(([, v]) => v)
          .map(([k, v, mono]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd className={mono ? "mono" : ""}>{v}</dd>
            </div>
          ))}
      </dl>
    </section>
  );
  const connections = (
    <section className="sp-sec">
      <h3>
        {t("Connections")} <span className="count">{links.length + (wifi ? 1 : 0) + (onUSB ? 1 : 0)}</span>
        {down > 0 && <span className="count bad">{t("{n} down", { n: down })}</span>}
      </h3>
      <Usb id={d.id} attached={d.attached} health={d.health} onSelect={onSelect} />
      {links.length === 0 && !wifi ? (
        !usb && (
          <p className="muted">{t("No connection known.")}{edits && ` ${t("Add a cable or Wi-Fi here if discovery can't see it.")}`}</p>
        )
      ) : (
        <ul className="sp-links">
          {wifi && (
            <li className="sp-link on-wifi" style={{ ["--lc" as string]: signalColor(wifi.quality) }}>
              <span className="sp-port">
                <Icon name="wifi" size={13} /> {t("Wi-Fi")}
              </span>
              <span className="sp-wire" aria-hidden="true" />
              <span className="sp-remote">
                <button className="linklike" onClick={() => onSelect(wifi.ap_id)}>
                  {wifi.ap_name}
                </button>
                <span className="sp-remote-port">
                  {wifi.band ? bandText(wifi) : ""}
                  {wifi.channel ? ` · ${t("channel {n}", { n: wifi.channel })}` : ""}
                </span>
              </span>
              <span className="sp-meta">
                {wifi.signal_dbm ? (
                  <span className="sp-speed" title={rateText(wifi) || undefined}>
                    {signalText(wifi)}
                  </span>
                ) : null}
                {wifi.by_hand ? (
                  <>
                    <span className="src src-manual" title={sourceHelp.manual}>
                      {sourceName.manual}
                    </span>
                    <WifiByHand device={{ id: d.id, name: d.name }} ap={wifi.ap_id} onDone={changed} />
                  </>
                ) : (
                  <span className="src" title={wifi.quality ? t("Signal as {ap} hears it, from {source}", { ap: wifi.ap_name, source: wifi.source }) : t("From {source}", { source: wifi.source })}>
                    {qualityText(wifi.quality) || wifi.source}
                  </span>
                )}
              </span>
            </li>
          )}
          {links.map((l) => (
            <Connection key={l.id} l={l} onSelect={onSelect} onChanged={l.local.device_id === d.id ? changed : undefined} />
          ))}
        </ul>
      )}
    </section>
  );

  return (
    <aside className="panel" aria-label={t("{name} details", { name: d.name })}>
      {close}
      <header className="sp-head">
        {d.bmc_of || d.guest_kind ? (
          <span className={`sp-icon node-${d.kind} ${d.bmc_of ? "bmc" : ""}`}>
            <KindIcon kind={d.bmc_of ? "other" : d.kind} />
          </span>
        ) : (
          <DeviceIcon d={d} className={`sp-icon node-${d.kind}`} />
        )}
        <div className="sp-title">
          <h2>{d.name}</h2>
          <div className="sp-sub">
            {d.bmc_of && (
              <>
                {rich("{kind} of {host}", { kind: <span className="bmc-tag">{ctlKind}</span>, host: hostName(d.bmc_of) })} ·{" "}
              </>
            )}
            {[model || d.vendor, d.mgmt_ip].filter(Boolean).join(" · ") || (d.guest_kind ? guestWord[d.guest_kind] : kindLabel[d.kind])}
          </div>
        </div>
      </header>
      <div className="sp-status">
        <span className={`pill s-${st}`}>
          <span className={`dot dot-${st}`} /> {st === "nodata" ? t("no data since {when}", { when: sinceText(d.no_data!.since) }) : statusText[st]}
        </span>
        <span className="muted small">{t("seen {when}", { when: timeAgo(d.last_seen) })}</span>
        {d.health_badge && d.health_badge.status !== "unknown" && (
          <span className={`pill ${d.health_badge.status === "ok" ? "s-up" : d.health_badge.status === "degraded" ? "s-down" : "warn"}`}>
            {t("health {state}", { state: healthWord(d.health_badge.status) })}
          </span>
        )}
      </div>
      {st === "nodata" && (
        <p className="small sp-nodata">
          {t("{name} doesn't answer: this is what it said last.", { name: d.no_data!.source })} {edits && <a href={href({ page: "sources" })}>{t("Open Sources")}</a>}
        </p>
      )}
      <div className="sp-actions">
        <a className="button primary" href={href({ page: "device", id: d.id })}>
          {t("Open device page")}
        </a>
        {d.source !== "manual" && <RenameButton d={d} onDone={changed} />}
        <TypeButton d={d} onDone={changed} />
        {!d.guest_kind && <ManualDeviceActions d={d} nodes={nodes} onChanged={changed} onRemoved={() => (onChanged(), onClose())} />}
        {edits && arrange && (
          <button onClick={arrange} title={arranged ? t("Change how its Wi-Fi group is set out") : t("Set out its Wi-Fi devices in a grid by name, kept as its Wi-Fi group")}>
            {arranged ? t("Edit Wi-Fi group") : t("Arrange Wi-Fi devices")}
          </button>
        )}
        {edits && wifiPlace?.onBack && wifiPlace.place === "out" && (
          <button onClick={wifiPlace.onBack} title={t("Set it out in {ap}'s Wi-Fi group again", { ap: wifiPlace.apName })}>
            {t("Add back to {ap}'s Wi-Fi group", { ap: wifiPlace.apName })}
          </button>
        )}
        {edits && wifiPlace?.onTakeOut && (
          <button onClick={wifiPlace.onTakeOut} title={t(`It is placed apart from the group and can then be moved on its own; Add back puts it in again`)}>
            {t("Take out of {ap}'s Wi-Fi group", { ap: wifiPlace.apName })}
          </button>
        )}
        {edits && wifiPlace?.onBack && wifiPlace.place === "hand" && (
          <button onClick={wifiPlace.onBack} title={t("Forget where it was put: it is placed under {ap} again and follows it", { ap: wifiPlace.apName })}>
            {t("Put back under {ap}", { ap: wifiPlace.apName })}
          </button>
        )}
      </div>
      {wifiPlace && <p className="muted small sp-note">{placeText[wifiPlace.place](wifiPlace.apName)}</p>}
      {zone && <ZoneField {...zone} />}

      {/* Of a client, what it is plugged into matters most; of the rest, their ports. */}
      {d.kind === "client" && connections}
      {showsBmc(d) && management}
      {panel}
      {d.kind !== "client" && connections}
      {details}

      {clients.length > 0 && <OnThisAP clients={clients} onMap={nodes} onSelect={onSelect} />}

      <ImpactSection deviceId={d.id} refresh={`${version}-${d.last_seen}`} onShow={onImpact} />

      {d.guests.length > 0 && (
        <section className="sp-sec">
          <h3>
            {role && role.guests.length === d.guests.length && <>{role.platform || t("Hypervisor")} · </>}
            {t("Guests")} <span className="count">{t("{n}/{all} running", { n: running, all: d.guests.length })}</span>
          </h3>
          <ul className="sp-guests">
            {d.guests.map((g) => (
              <li key={g.id} className={g.present && g.status === "up" ? "" : "off"}>
                <span className={`dot dot-${g.present ? g.status : "gone"}`} />
                <span className="mono muted">{guestIdShown(g)}</span>
                <span className="name">{g.name}</span>
                <span className="tag">{guestWord[g.guest_kind ?? ""] ?? g.guest_kind}</span>
              </li>
            ))}
          </ul>
        </section>
      )}

      {d.events.length > 0 && (
        <section className="sp-sec">
          <h3>{t("Recent changes")}</h3>
          <ul className="events compact">
            {d.events.slice(0, 10).map((e) => (
              <li key={e.id}>
                <span className={`ev ev-${e.kind}`}>{e.kind.replace(/_/g, " ")}</span>
                <span className="ev-sum">{e.summary}</span>
                <time className="muted">{timeAgo(e.ts)}</time>
              </li>
            ))}
          </ul>
        </section>
      )}
      {!showsBmc(d) && management}
    </aside>
  );
}
