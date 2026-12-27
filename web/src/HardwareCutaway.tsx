// Interactive hardware interior view for physical devices.
// Built solely from the DeviceDetail data Rackward already collects (interfaces,
// storage/sensor/PSU health, BMC, and hosted guests) using Rackward theme tokens.
import { useEffect, useMemo, useState } from "react";
import type { DeviceDetail, HealthDTO, InterfaceDTO } from "./api";
import { formatSpeed } from "./edges";

type PartTone = "ok" | "warn" | "down" | "unknown";

interface HardwarePart {
  id: string;
  slot: "system" | "nic" | "storage" | "power";
  title: string;
  subtitle: string;
  badge: string;
  tone: PartTone;
  usedPct?: number;
  details: { label: string; value: string }[];
}

interface HardwareModel {
  vendorAccent: string;
  vendorLabel: string;
  system: HardwarePart[];
  nics: HardwarePart[];
  storage: HardwarePart[];
  power: HardwarePart[];
  all: HardwarePart[];
}

const STORAGE_KINDS = new Set(["disk", "pool", "storage", "filesystem"]);
const POWER_KINDS = new Set(["psu", "sensor", "ups", "battery"]);

function vendorAccent(vendor?: string, model?: string): string {
  const s = `${vendor ?? ""} ${model ?? ""}`.toLowerCase();
  if (s.includes("lenovo") || s.includes("thinkstation") || s.includes("thinkpad")) return "#e11d48";
  if (s.includes("dell") || s.includes("poweredge") || s.includes("optiplex")) return "#007db8";
  if (s.includes("hpe") || s.includes("hewlett") || s.includes("proliant")) return "#01a982";
  if (s.includes("supermicro")) return "#2563eb";
  if (s.includes("synology") || s.includes("truenas") || s.includes("qnap")) return "#0284c7";
  if (s.includes("apple")) return "#64748b";
  return "var(--accent)";
}

function toneColor(tone: PartTone): string {
  if (tone === "ok") return "var(--ok)";
  if (tone === "warn") return "var(--warn)";
  if (tone === "down") return "var(--down)";
  return "var(--unknown)";
}

function healthTone(status: HealthDTO["status"]): PartTone {
  if (status === "ok") return "ok";
  if (status === "warning") return "warn";
  if (status === "degraded") return "down";
  return "unknown";
}

function truncate(text: string, max: number): string {
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}

function pickInterfaces(ifaces: InterfaceDTO[]): InterfaceDTO[] {
  const physical = ifaces.filter((i) => !/^(lo|veth|docker|br-|cni|flannel|cali|wg|tailscale)/i.test(i.name));
  const pool = physical.length > 0 ? physical : ifaces;
  return [...pool]
    .sort((a, b) => {
      if (a.oper_up !== b.oper_up) return a.oper_up ? -1 : 1;
      const sa = a.speed_mbps ?? 0;
      const sb = b.speed_mbps ?? 0;
      if (sa !== sb) return sb - sa;
      return (a.display || a.name).localeCompare(b.display || b.name, undefined, { numeric: true });
    })
    .slice(0, 6);
}

export function buildHardwareModel(d: DeviceDetail): HardwareModel | null {
  if (d.guest_kind) return null;

  const modelName = d.model_name || d.model || "";
  const hasSignals = Boolean(
    modelName ||
      d.vendor ||
      d.os ||
      d.bmc ||
      d.interfaces.length > 0 ||
      d.health.length > 0 ||
      d.guests.length > 0,
  );
  if (!hasSignals) return null;

  const sysDetails: { label: string; value: string }[] = [];
  if (d.vendor) sysDetails.push({ label: "Vendor", value: d.vendor });
  if (modelName) sysDetails.push({ label: "Model", value: modelName });
  if (d.os) sysDetails.push({ label: "OS", value: d.os_version ? `${d.os} ${d.os_version}` : d.os });
  if (d.serial) sysDetails.push({ label: "Serial", value: d.serial });
  if (d.mgmt_ip) sysDetails.push({ label: "Management IP", value: d.mgmt_ip });
  if (d.sources.length > 0) sysDetails.push({ label: "Sources", value: d.sources.join(", ") });

  const system: HardwarePart[] = [
    {
      id: "sys-main",
      slot: "system",
      title: modelName || d.name,
      subtitle: d.os ? (d.os_version ? `${d.os} ${d.os_version}` : d.os) : d.kind,
      badge: d.present ? (d.status === "up" ? "Online" : d.status) : "Gone",
      tone: d.present ? (d.status === "up" ? "ok" : d.status === "down" ? "down" : "unknown") : "down",
      details: sysDetails,
    },
  ];

  if (d.bmc) {
    const bmcDetails: { label: string; value: string }[] = [{ label: "Controller", value: d.bmc.name }];
    if (d.bmc.vendor) bmcDetails.push({ label: "Vendor", value: d.bmc.vendor });
    if (d.bmc.mgmt_ip) bmcDetails.push({ label: "Address", value: d.bmc.mgmt_ip });
    bmcDetails.push({ label: "Status", value: d.bmc.status });
    system.push({
      id: "sys-bmc",
      slot: "system",
      title: d.bmc.name,
      subtitle: d.bmc.mgmt_ip ?? "Out-of-band BMC",
      badge: d.bmc.status === "up" ? "BMC up" : `BMC ${d.bmc.status}`,
      tone: d.bmc.status === "up" ? "ok" : d.bmc.status === "down" ? "down" : "unknown",
      details: bmcDetails,
    });
  }

  const nics: HardwarePart[] = pickInterfaces(d.interfaces).map((iface, idx) => {
    const details: { label: string; value: string }[] = [
      { label: "Interface", value: iface.display || iface.name },
      { label: "Link", value: iface.oper_up ? "Up" : "Down" },
    ];
    if (iface.speed_mbps) details.push({ label: "Speed", value: formatSpeed(iface.speed_mbps) });
    if (iface.mac) details.push({ label: "MAC", value: iface.mac });
    if (iface.native_vlan) details.push({ label: "VLAN", value: String(iface.native_vlan) });
    if (iface.poe_watts !== undefined) details.push({ label: "PoE", value: `${iface.poe_watts.toFixed(1)} W` });
    if (iface.dom?.temp_c !== undefined) details.push({ label: "Optic temp", value: `${iface.dom.temp_c.toFixed(0)}°C` });
    if (iface.dom?.part) details.push({ label: "Transceiver", value: iface.dom.part });

    return {
      id: `nic-${idx}-${iface.name}`,
      slot: "nic",
      title: iface.display || iface.name,
      subtitle: iface.mac ?? (iface.native_vlan ? `VLAN ${iface.native_vlan}` : iface.source),
      badge: iface.speed_mbps ? formatSpeed(iface.speed_mbps) : iface.oper_up ? "Up" : "Down",
      tone: iface.oper_up ? "ok" : "unknown",
      details,
    };
  });

  const storage: HardwarePart[] = d.health
    .filter((h) => STORAGE_KINDS.has(h.kind))
    .slice(0, 6)
    .map((h, idx) => {
      const details: { label: string; value: string }[] = [
        { label: "Type", value: h.kind },
        { label: "Status", value: h.status },
      ];
      if (h.summary) details.push({ label: "Summary", value: h.summary });
      if (h.used_pct !== undefined) details.push({ label: "Used", value: `${h.used_pct.toFixed(0)}%` });
      if (h.temp_c !== undefined) details.push({ label: "Temperature", value: `${h.temp_c.toFixed(0)}°C` });
      if (h.life_left_pct !== undefined) details.push({ label: "Life left", value: `${h.life_left_pct.toFixed(0)}%` });
      if (h.full_in) details.push({ label: "Forecast", value: h.full_in });
      if (h.reasons.length > 0) details.push({ label: "Notes", value: h.reasons.join("; ") });

      const badgeParts: string[] = [];
      if (h.used_pct !== undefined) badgeParts.push(`${h.used_pct.toFixed(0)}%`);
      if (h.temp_c !== undefined) badgeParts.push(`${h.temp_c.toFixed(0)}°C`);
      return {
        id: `sto-${idx}-${h.name}`,
        slot: "storage",
        title: h.name,
        subtitle: h.summary || h.kind,
        badge: badgeParts.join(" · ") || h.status,
        tone: healthTone(h.status),
        usedPct: h.used_pct,
        details,
      };
    });

  const power: HardwarePart[] = d.health
    .filter((h) => POWER_KINDS.has(h.kind))
    .slice(0, 3)
    .map((h, idx) => {
      const details: { label: string; value: string }[] = [
        { label: "Type", value: h.kind },
        { label: "Status", value: h.status },
      ];
      if (h.summary) details.push({ label: "Summary", value: h.summary });
      if (h.temp_c !== undefined) details.push({ label: "Temperature", value: `${h.temp_c.toFixed(0)}°C` });
      if (h.reasons.length > 0) details.push({ label: "Notes", value: h.reasons.join("; ") });
      return {
        id: `pwr-${idx}-${h.name}`,
        slot: "power",
        title: h.name,
        subtitle: h.summary || h.kind,
        badge: h.temp_c !== undefined ? `${h.temp_c.toFixed(0)}°C` : h.status,
        tone: healthTone(h.status),
        details,
      };
    });

  if (d.guests.length > 0) {
    const running = d.guests.filter((g) => g.present && g.status === "up").length;
    const label = d.guests.some((g) => g.guest_kind === "app") ? "Apps & guests" : "Guests";
    power.push({
      id: "pwr-guests",
      slot: "power",
      title: label,
      subtitle: `${running} running of ${d.guests.length}`,
      badge: `${running}/${d.guests.length}`,
      tone: running > 0 ? "ok" : "unknown",
      details: [
        { label: "Running", value: String(running) },
        { label: "Total", value: String(d.guests.length) },
        {
          label: "Sample",
          value: d.guests
            .slice(0, 5)
            .map((g) => g.name)
            .join(", "),
        },
      ],
    });
  }

  const all = [...system, ...nics, ...storage, ...power];
  return {
    vendorAccent: vendorAccent(d.vendor, modelName),
    vendorLabel: [d.vendor, modelName].filter(Boolean).join(" ") || d.kind,
    system,
    nics,
    storage,
    power,
    all,
  };
}

export function HardwareCutaway({ device }: { device: DeviceDetail }) {
  const model = useMemo(() => buildHardwareModel(device), [device]);
  const [selectedId, setSelectedId] = useState<string>("sys-main");

  useEffect(() => {
    if (model && !model.all.some((p) => p.id === selectedId)) {
      setSelectedId(model.all[0]?.id ?? "sys-main");
    }
  }, [model, selectedId]);

  if (!model) return null;
  const active = model.all.find((p) => p.id === selectedId) ?? model.all[0];

  const onKey = (id: string) => (e: React.KeyboardEvent) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      setSelectedId(id);
    }
  };

  const partStroke = (id: string) => ({
    stroke: selectedId === id ? model.vendorAccent : "var(--line-strong)",
    strokeWidth: selectedId === id ? 2 : 1,
  });

  const renderTile = (p: HardwarePart, x: number, y: number, w: number, h: number) => (
    <g
      key={p.id}
      role="button"
      tabIndex={0}
      aria-label={`${p.title}: ${p.badge}`}
      aria-pressed={selectedId === p.id}
      onClick={() => setSelectedId(p.id)}
      onKeyDown={onKey(p.id)}
      style={{ cursor: "pointer" }}
    >
      <rect
        x={x}
        y={y}
        width={w}
        height={h}
        rx={4}
        fill={selectedId === p.id ? "var(--accent-soft)" : "var(--panel)"}
        {...partStroke(p.id)}
      />
      <circle cx={x + w - 9} cy={y + 11} r={3.2} fill={toneColor(p.tone)} />
      <text x={x + 8} y={y + 16} fill="var(--ink)" fontSize={10.5} fontWeight={700} fontFamily="system-ui,sans-serif">
        {truncate(p.title, Math.max(8, Math.floor((w - 26) / 6.2)))}
      </text>
      <text x={x + 8} y={y + 30} fill="var(--muted)" fontSize={8.5} fontFamily="monospace">
        {truncate(p.subtitle, Math.max(8, Math.floor((w - 16) / 5.4)))}
      </text>
      <text x={x + 8} y={y + h - 8} fill={toneColor(p.tone)} fontSize={9} fontWeight={700} fontFamily="monospace">
        {truncate(p.badge, Math.max(8, Math.floor((w - 16) / 5.6)))}
      </text>
      {p.usedPct !== undefined && (
        <>
          <rect x={x + 8} y={y + h - 4} width={w - 16} height={2.5} rx={1} fill="var(--line)" />
          <rect
            x={x + 8}
            y={y + h - 4}
            width={Math.max(2, ((w - 16) * Math.min(100, Math.max(0, p.usedPct))) / 100)}
            height={2.5}
            rx={1}
            fill={toneColor(p.tone)}
          />
        </>
      )}
    </g>
  );

  return (
    <section className="card">
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 12, marginBottom: 10 }}>
        <h3 style={{ margin: 0 }}>Hardware overview</h3>
        <span className="muted small">{model.vendorLabel}</span>
      </div>

      <svg
        viewBox="0 0 640 224"
        role="img"
        aria-label={`Hardware overview for ${device.name}`}
        style={{ width: "100%", height: "auto", display: "block", borderRadius: 8, background: "var(--panel-2)", border: "1px solid var(--line)" }}
      >
        {/* Subtle vendor accent stripe on the chassis left edge */}
        <rect x={4} y={8} width={4} height={208} rx={2} fill={model.vendorAccent} />

        {/* TOP ROW: System & BMC (left) + Power / Sensors / Workloads (right) */}
        <text x={18} y={20} fill="var(--muted)" fontSize={8.5} fontWeight={700} fontFamily="monospace">
          SYSTEM
        </text>
        {model.system.map((p, i) => {
          const w = model.system.length > 1 ? 146 : 300;
          return renderTile(p, 18 + i * (w + 8), 26, w, 54);
        })}

        <text x={332} y={20} fill="var(--muted)" fontSize={8.5} fontWeight={700} fontFamily="monospace">
          POWER, SENSORS &amp; WORKLOADS
        </text>
        {model.power.length > 0 ? (
          model.power.map((p, i) => {
            const count = model.power.length;
            const gap = 6;
            const w = Math.floor((294 - gap * (count - 1)) / count);
            return renderTile(p, 332 + i * (w + gap), 26, w, 54);
          })
        ) : (
          <g>
            <rect x={332} y={26} width={294} height={54} rx={4} fill="var(--panel)" stroke="var(--line)" strokeDasharray="3 3" />
            <text x={344} y={56} fill="var(--muted)" fontSize={9.5} fontFamily="system-ui,sans-serif">
              No PSU, sensor, or guest telemetry reported
            </text>
          </g>
        )}

        {/* MIDDLE ROW: Network Interfaces */}
        <text x={18} y={98} fill="var(--muted)" fontSize={8.5} fontWeight={700} fontFamily="monospace">
          NETWORK INTERFACES ({device.interfaces.length})
        </text>
        {model.nics.length > 0 ? (
          model.nics.map((p, i) => {
            const count = model.nics.length;
            const gap = 6;
            const w = Math.floor((608 - gap * (count - 1)) / count);
            return renderTile(p, 18 + i * (w + gap), 104, w, 48);
          })
        ) : (
          <g>
            <rect x={18} y={104} width={608} height={48} rx={4} fill="var(--panel)" stroke="var(--line)" strokeDasharray="3 3" />
            <text x={30} y={132} fill="var(--muted)" fontSize={9.5} fontFamily="system-ui,sans-serif">
              No network interfaces reported
            </text>
          </g>
        )}

        {/* BOTTOM ROW: Storage & Drive Bays */}
        <text x={18} y={168} fill="var(--muted)" fontSize={8.5} fontWeight={700} fontFamily="monospace">
          STORAGE &amp; DRIVE BAYS ({model.storage.length})
        </text>
        {model.storage.length > 0 ? (
          model.storage.map((p, i) => {
            const count = model.storage.length;
            const gap = 6;
            const w = Math.floor((608 - gap * (count - 1)) / count);
            return renderTile(p, 18 + i * (w + gap), 174, w, 44);
          })
        ) : (
          <g>
            <rect x={18} y={174} width={608} height={44} rx={4} fill="var(--panel)" stroke="var(--line)" strokeDasharray="3 3" />
            <text x={30} y={199} fill="var(--muted)" fontSize={9.5} fontFamily="system-ui,sans-serif">
              No disk, pool, or storage health reported
            </text>
          </g>
        )}
      </svg>

      {active && (
        <div
          style={{
            marginTop: 10,
            padding: "10px 12px",
            borderRadius: 6,
            background: "var(--panel-2)",
            border: "1px solid var(--line)",
            display: "flex",
            flexWrap: "wrap",
            gap: "6px 18px",
            alignItems: "baseline",
          }}
        >
          <strong style={{ fontSize: 13 }}>{active.title}</strong>
          <span className="mono small" style={{ color: toneColor(active.tone), fontWeight: 700 }}>
            {active.badge}
          </span>
          {active.details.map((row) => (
            <span key={row.label} className="small">
              <span className="muted">{row.label}: </span>
              <span className="mono">{row.value}</span>
            </span>
          ))}
        </div>
      )}
    </section>
  );
}
