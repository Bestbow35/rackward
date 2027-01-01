// A switch's many clients as one card (decision 0116), so a large network still fits a screen. No React here.
import type { DeviceKind, Topology, TopoNode } from "./api";
import { tn } from "./i18n";
import type { Join } from "./layout";

/** A device with more clients than this shows them as one card. */
export const FOLD_OVER = 8;

export interface Fold {
  id: string; // "fold:<device>", its card on the map
  on: string; // the device they are plugged into
  ids: string[]; // the clients in it, by port
  at: string; // the one whose saved place is the card's
  more: boolean; // some of the device's clients are on the map themselves
}

/** The clients to fold: those with one cable (and nothing over Wi-Fi or USB), all to a device that has more than FOLD_OVER of them. Those in keep (they
 * have a problem) stay on the map, and so does one that would be alone in its card. */
export function foldClients(t: Topology, keep: ReadonlySet<string>): Fold[] {
  const byId = new Map(t.nodes.map((n) => [n.id, n]));
  const onAir = new Set(t.wireless.map((w) => w.device_id));
  const usb = new Set((t.attached ?? []).flatMap((a) => [a.device_id, a.host_id]));
  const far = new Map<string, Map<string, string>>(); // client → device → its port there
  for (const l of t.links)
    for (const [me, it] of [[l.a, l.b], [l.b, l.a]] as const) {
      if (byId.get(me.device_id)?.kind !== "client") continue;
      const m = far.get(me.device_id) ?? new Map<string, string>();
      if (!m.has(it.device_id)) m.set(it.device_id, it.label || it.interface);
      far.set(me.device_id, m);
    }
  const on = new Map<string, { n: TopoNode; port: string }[]>();
  for (const [id, to] of far) {
    const n = byId.get(id)!;
    const [dev, port] = [...to][0]!;
    if (to.size !== 1 || n.wifi_only || n.bmc_of || onAir.has(id) || usb.has(id) || !byId.has(dev) || byId.get(dev)!.kind === "client") continue;
    on.set(dev, [...(on.get(dev) ?? []), { n, port }]);
  }
  const out: Fold[] = [];
  for (const [dev, all] of on) {
    const rest = all.filter((x) => !keep.has(x.n.id));
    if (all.length <= FOLD_OVER || rest.length < 2) continue;
    rest.sort((a, b) => a.port.localeCompare(b.port, undefined, { numeric: true }) || a.n.name.localeCompare(b.n.name, undefined, { numeric: true }));
    out.push({ id: `fold:${dev}`, on: dev, ids: rest.map((x) => x.n.id), at: (rest.find((x) => x.n.position) ?? rest[0]!).n.id, more: rest.length < all.length });
  }
  return out;
}

/** The map as it is drawn: each fold's clients replaced by its card. */
export function folded(t: Topology, folds: Fold[]): { nodes: TopoNode[]; joins: Join[] } {
  const inside = new Set(folds.flatMap((f) => f.ids));
  const byId = new Map(t.nodes.map((n) => [n.id, n]));
  const cards = folds.map((f): TopoNode => ({
    id: f.id, name: f.more ? tn(f.ids.length, "{n} more client", "{n} more clients") : tn(f.ids.length, "{n} client", "{n} clients"), kind: "client" as DeviceKind, status: "up", present: true,
    source: "", sources: [], ports: 0, position: byId.get(f.at)?.position ?? null,
    no_data: f.ids.map((id) => byId.get(id)?.no_data).find(Boolean), // amber when one of them is
  }));
  return { nodes: [...t.nodes.filter((n) => !inside.has(n.id)), ...cards], joins: folds.map((f) => ({ a: { device_id: f.on }, b: { device_id: f.id } })) };
}
