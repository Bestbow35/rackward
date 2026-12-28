import { describe, expect, it } from "vitest";

import type { DeviceDTO, ServiceDTO, TopoNode } from "./api";
import { cardDetails, detailsHeight, listedGuests, MAX_SERVICES } from "./cardDetails";
import { NODE_H } from "./layout";

const server = { id: "host", kind: "server" } as TopoNode;
const device = (id: string, fields: Partial<DeviceDTO> = {}) =>
  ({ id, name: id, present: true, status: "up", ...fields }) as DeviceDTO;
const service = (id: number, device_id: string, status = "up") =>
  ({ id, device_id, name: `service-${id}`, port: 8000 + id, check: { status } }) as ServiceDTO;
const vm = device("vm", { parent_id: "host", guest_kind: "vm", guest_id: "10" });
const lxc = device("lxc", { parent_id: "host", guest_kind: "lxc", guest_id: "2", status: "down", fine_off: true });

describe("server map cards", () => {
  it("keeps the existing flat lists by default", () => {
    const d = cardDetails([server], [vm, lxc], [service(1, "vm", "down")], []).get("host")!;
    expect(d.host).toBeUndefined();
    expect(d.services).toMatchObject([{ key: "vm", status: "down", ports: ":8001" }]);
    expect(d.stopped).toEqual(["lxc"]);
  });

  it("lists present VM and LXC guests by ID, keeping their own status separate from service checks", () => {
    const host = device("host", { os: "Proxmox VE", os_version: "9.0" });
    const nested = device("nested", { parent_id: "vm", guest_kind: "container" });
    const gone = device("gone", { parent_id: "host", guest_kind: "vm", present: false });
    const other = device("other", { parent_id: "elsewhere", guest_kind: "lxc" });
    const services = [service(1, "host"), service(2, "vm", "down"), service(3, "nested")];
    const d = cardDetails([server], [host, vm, lxc, nested, gone, other], services, [], true).get("host")!;
    expect(d.host).toEqual({ os: "Proxmox VE 9.0", guests: [lxc, vm] });
    expect(d.host!.guests[1]!.status).toBe("up");
    expect(d.stopped).toEqual([]);
    expect(detailsHeight(d, { look: ["no-running"] })).toBe(36);
    expect(d.services).toHaveLength(3);
    expect(d.services).toEqual(expect.arrayContaining([
      expect.objectContaining({ key: "s1", status: "up" }),
      expect.objectContaining({ key: "s2", status: "down" }),
      expect.objectContaining({ key: "nested", ports: ":8003" }),
    ]));
  });

  it("does not infer an OS, promote nested VMs or turn other devices into hosts", () => {
    const d = cardDetails([server], [lxc], [], [], true).get("host")!;
    expect(d.host?.os).toBeUndefined();
    expect(d.host?.guests).toEqual([lxc]);
    const host = device("host", { os: "ESXi" });
    expect(cardDetails([server], [host, vm], [], [], true).get("host")?.host?.os).toBe("ESXi");
    expect(cardDetails([{ ...server, kind: "nas" }], [vm], [], [], true).get("host")?.host).toBeUndefined();
    const app = device("app", { parent_id: "host", guest_kind: "app" });
    expect(cardDetails([server], [app, { ...vm, parent_id: "app" }], [], [], true).get("host")?.host).toBeUndefined();
  });

  it("keeps stale readings and follows a guest to its current parent without changing its identity", () => {
    const next = { ...server, id: "next" };
    const moved = { ...vm, parent_id: next.id, no_data: { source: "pve", since: "2026-01-01T00:00:00Z" } };
    const cards = cardDetails([server, next], [moved], [], [], true);
    expect(cards.has(server.id)).toBe(false);
    expect(cards.get(next.id)?.host?.guests).toEqual([moved]);
  });

  it("sizes the guest list for collapsed, limited, expanded and fixed-height cards", () => {
    const guests = Array.from({ length: MAX_SERVICES + 1 }, (_, i) => ({ ...vm, id: `vm-${i}`, guest_id: String(i) }));
    const d = cardDetails([server], guests, [], [], true).get("host")!;
    expect(listedGuests(d)).toBe(MAX_SERVICES);
    expect(detailsHeight(d)).toBe(36 + MAX_SERVICES * 25 + 18);
    expect(detailsHeight(d, { look: ["all"] })).toBe(36 + guests.length * 25 + 18);
    expect(listedGuests(d, { h: 240 })).toBe(guests.length);
    expect(detailsHeight(d, { h: 240 })).toBe(240 - NODE_H);
    expect(detailsHeight(d, { look: ["no-running"] })).toBe(36);
  });
});
