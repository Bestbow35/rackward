// Client-side copy of internal/faceplate place() for the layout editor's
// preview, plus the editor's edits (decision 0083). The server stays the
// authority: saving re-resolves on the server.
import { t } from "./i18n";
import type { Block, FaceplateGroup, Layout, PortSpec } from "./api";

/** The switch's own name for port n of a group ("1/1/{n}" → "1/1/12"). */
export function portNameFor(g: FaceplateGroup, n: number): string {
  return g.name_pattern ? g.name_pattern.replaceAll("{n}", String(n)) : "";
}

/** The position's name for people; mirrors title() in internal/faceplate/resolve.go. */
export function slotTitle(g: FaceplateGroup, spec: PortSpec | undefined, n: number, index: number): string {
  if (spec?.label) return spec.label;
  if (g.name_pattern) return portNameFor(g, n);
  if (g.label && g.count === 1) return g.label;
  if (g.label) return `${g.label} ${n}`;
  if (g.type === CONSOLE) return g.count === 1 ? t("Console") : t("Console {n}", { n });
  if (n !== index) return `${g.type.toUpperCase()} ${n}`;
  return "";
}

/** Sockets that aren't network ports (internal/faceplate.Console, decision 0083). */
export const CONSOLE = "console";

export function previewBlocks(l: Layout): Block[] {
  const out: Block[] = [];
  let slot = 0;
  let index = 0; // network port position: console groups don't count
  for (const g of l.groups) {
    const console = g.type === CONSOLE;
    const count = Math.max(0, Math.min(512, Math.floor(g.count || 0)));
    const rows = Math.max(1, Math.min(8, Math.floor(g.rows || 1)));
    const order = g.order || (rows > 1 ? "odd-top" : "sequential");
    const cols = Math.max(1, Math.ceil(count / rows));
    let clusterCols = 0;
    if (g.cluster && g.cluster > 0) {
      clusterCols = order === "odd-top" || order === "even-top" ? Math.max(1, Math.floor(g.cluster / rows)) : g.cluster;
      if (clusterCols >= cols) clusterCols = 0;
    }
    const start = g.start && g.start > 0 ? g.start : console ? 1 : index + 1;
    const b: Block = { type: g.type, label: g.label, rows, cols, cluster_cols: clusterCols || undefined, break: g.break, gap: g.gap, below: g.below, ports: [] };
    for (let i = 0; i < count; i++) {
      slot++;
      if (!console) index++;
      const portIndex = console ? undefined : g.port_indices?.[i] ?? index;
      const n = start + i;
      const [row, col] =
        order === "odd-top"
          ? [i % rows, Math.floor(i / rows)]
          : order === "even-top" // 2 above 1 (TP-Link), decision 0083
            ? [rows - 1 - (i % rows), Math.floor(i / rows)]
            : [order === "bottom-up" ? rows - 1 - Math.floor(i / cols) : Math.floor(i / cols), i % cols]; // from the lowest row (decision 0195)
      const spec = g.ports?.[i];
      b.ports.push({
        slot, index: portIndex, number: n, row, col, kind: g.type,
        label: console && spec?.label ? spec.label : g.label && count === 1 ? g.label : String(n),
        title: slotTitle(g, spec, n, portIndex ?? 0) || undefined,
        pinned: spec?.interface || undefined,
      });
    }
    out.push(b);
  }
  return out;
}

/** How switches name their ports: suggestions for a group's port names (decision 0083). */
export const namePatterns: { p: string; what: string }[] = [
  { p: "{n}", what: t("just the number") },
  { p: "Port {n}", what: t("UniFi, many smart switches") },
  { p: "ether{n}", what: t("MikroTik RouterOS, copper") },
  { p: "sfp-sfpplus{n}", what: "MikroTik RouterOS, SFP+" },
  { p: "1/1/{n}", what: t("Brocade / Ruckus ICX, front ports") },
  { p: "1/2/{n}", what: t("Brocade / Ruckus ICX, SFP+ uplinks") },
  { p: "Gi1/0/{n}", what: "Cisco, 1 Gb" },
  { p: "Te1/1/{n}", what: "Cisco, 10 Gb" },
  { p: "GigabitEthernet1/0/{n}", what: t("Cisco, full name") },
  { p: "ethernet1/1/{n}", what: "Dell OS10" },
  { p: "swp{n}", what: "Cumulus Linux" },
  { p: "lan{n}", what: "OpenWrt" },
  { p: "eth{n}", what: "Linux" },
];

export const groupTypes = ["rj45", "sfp", "sfp+", "sfp28", "qsfp", "qsfp+", "qsfp28", CONSOLE];

/** Network positions in a layout (console groups aren't ports). */
export function portCount(l: Layout): number {
  return l.groups.reduce((n, g) => n + (g.type === CONSOLE ? 0 : g.count || 0), 0);
}

/** Blocks of 12 (6 columns) for a 2-row copper group of 24, 36, 48 …, as on most switches; mirrors
 *  genericBlock in internal/faceplate/resolve.go (decision 0083). undefined when it doesn't apply. */
export function suggestCluster(g: FaceplateGroup): number | undefined {
  return g.type === "rj45" && (g.rows ?? 1) === 2 && g.count >= 24 && g.count % 12 === 0 ? 12 : undefined;
}

export function newGroup(prev?: FaceplateGroup): FaceplateGroup {
  return { type: prev?.type ?? "rj45", count: 4, rows: 1, order: "sequential" };
}

/** Groups to start a custom panel from, one click each. */
export const groupPresets: { name: string; group: FaceplateGroup }[] = [
  {
    name: t("Console + management (stacked)"),
    group: { type: CONSOLE, count: 2, rows: 2, order: "odd-top", ports: [{ label: "Mgmt" }, { label: "Console" }] },
  },
  { name: t("Console ×1"), group: { type: CONSOLE, count: 1, rows: 1, order: "sequential" } },
  { name: t("Management ×1"), group: { type: "rj45", count: 1, rows: 1, order: "sequential", label: "Mgmt" } },
  { name: t("Management ×2"), group: { type: "rj45", count: 2, rows: 2, order: "odd-top", start: 1, label: "Mgmt" } },
  { name: "RJ45 ×8", group: { type: "rj45", count: 8, rows: 1, order: "sequential" } },
  { name: t("RJ45 ×24 (2 rows)"), group: { type: "rj45", count: 24, rows: 2, order: "odd-top", cluster: 12 } },
  { name: t("RJ45 ×48 (2 rows)"), group: { type: "rj45", count: 48, rows: 2, order: "odd-top", cluster: 12 } },
  { name: "SFP ×4", group: { type: "sfp", count: 4, rows: 1, order: "sequential", start: 1, label: "SFP" } },
  { name: "SFP+ ×2", group: { type: "sfp+", count: 2, rows: 1, order: "sequential", start: 1, label: "SFP+" } },
  { name: "SFP+ ×4", group: { type: "sfp+", count: 4, rows: 1, order: "sequential", start: 1, label: "SFP+" } },
  { name: "QSFP ×2", group: { type: "qsfp+", count: 2, rows: 1, order: "sequential", start: 1, label: "QSFP" } },
];

/** Where a slot (1-based across the panel) is: its group and index in it. */
export function locate(l: Layout, slot: number): { g: number; i: number } | null {
  let n = slot;
  for (let g = 0; g < l.groups.length; g++) {
    const c = l.groups[g]!.count || 0;
    if (n <= c) return { g, i: n - 1 };
    n -= c;
  }
  return null;
}

function setSpec(l: Layout, at: { g: number; i: number }, patch: PortSpec): Layout {
  const groups = l.groups.map((g, gi) => {
    if (gi !== at.g) return g;
    const ports = [...(g.ports ?? [])];
    while (ports.length <= at.i) ports.push({});
    const next = { ...ports[at.i], ...patch };
    if (!next.interface) delete next.interface;
    if (!next.label) delete next.label;
    ports[at.i] = next;
    while (ports.length > 0 && !ports[ports.length - 1]!.interface && !ports[ports.length - 1]!.label) ports.pop();
    return { ...g, ports: ports.length ? ports : undefined };
  });
  return { ...l, groups };
}

/** Unpins a port wherever it is pinned. */
export function unpin(l: Layout, iface: string): Layout {
  const k = iface.toLowerCase();
  let out = l;
  l.groups.forEach((g, gi) =>
    (g.ports ?? []).forEach((p, i) => {
      if (p.interface?.toLowerCase() === k) out = setSpec(out, { g: gi, i }, { interface: "" });
    }),
  );
  return out;
}

/** Pins a live port to a slot ("" = place it automatically again). */
export function pin(l: Layout, slot: number, iface: string): Layout {
  const at = locate(l, slot);
  if (!at) return l;
  return setSpec(iface ? unpin(l, iface) : l, at, { interface: iface });
}

/** Names a slot ("" = the group's name and number). */
export function nameSlot(l: Layout, slot: number, label: string): Layout {
  const at = locate(l, slot);
  return at ? setSpec(l, at, { label: label.slice(0, 40) }) : l;
}

/** Swaps what two slots hold (their ports, as shown now), pinning both. Names stay with the position. */
export function swap(l: Layout, a: number, aIface: string, b: number, bIface: string): Layout {
  let out = l;
  if (aIface) out = unpin(out, aIface);
  if (bIface) out = unpin(out, bIface);
  out = pin(out, b, aIface);
  return pin(out, a, bIface);
}

/** Pins every port where it is shown now. */
export function pinAll(l: Layout, shown: Map<number, string>): Layout {
  let out = l;
  for (const [slot, iface] of shown) if (iface) out = pin(out, slot, iface);
  return out;
}

export function clearPins(l: Layout): Layout {
  return { ...l, groups: l.groups.map((g) => trimPorts({ ...g, ports: g.ports?.map((p) => ({ label: p.label })) })) };
}

export function clearNames(l: Layout): Layout {
  return { ...l, groups: l.groups.map((g) => trimPorts({ ...g, ports: g.ports?.map((p) => ({ interface: p.interface })) })) };
}

function trimPorts(g: FaceplateGroup): FaceplateGroup {
  const ports = (g.ports ?? []).map((p) => {
    const q: PortSpec = {};
    if (p.interface) q.interface = p.interface;
    if (p.label) q.label = p.label;
    return q;
  });
  while (ports.length > 0 && !ports[ports.length - 1]!.interface && !ports[ports.length - 1]!.label) ports.pop();
  return { ...g, ports: ports.length ? ports : undefined };
}

/** Moves group from → before index to (to = length: last). */
export function moveGroup(l: Layout, from: number, to: number): Layout {
  if (from === to || from + 1 === to) return l;
  const gs = [...l.groups];
  const [g] = gs.splice(from, 1);
  gs.splice(to > from ? to - 1 : to, 0, g!);
  return { ...l, groups: gs };
}

/** A starting layout from the device's own ports: one group per run of the same kind. */
export function groupsFromPorts(ports: { kind?: string }[]): FaceplateGroup[] {
  const media = (k?: string) => (k && groupTypes.includes(k) ? k : "rj45");
  const out: FaceplateGroup[] = [];
  for (const p of ports) {
    const t = media(p.kind);
    const last = out[out.length - 1];
    if (last && last.type === t) last.count++;
    else out.push({ type: t, count: 1, rows: 1, order: "sequential" });
  }
  for (const g of out) if (g.count > 12) Object.assign(g, { rows: 2, order: "odd-top", cluster: suggestCluster({ ...g, rows: 2 }) });
  return out;
}

/** Another layout's groups for this device: its shape, port names and console sockets' names, but no pins and
 *  no names of ports (those belong to the device it came from), decision 0083. */
export function copyGroups(from: Layout): FaceplateGroup[] {
  return from.groups.map((g) => {
    const c: FaceplateGroup = { ...g };
    const ports = g.type === CONSOLE ? (g.ports ?? []).map((p) => (p.label ? { label: p.label } : {})) : [];
    if (ports.some((p) => p.label)) c.ports = ports;
    else delete c.ports;
    return c;
  });
}
