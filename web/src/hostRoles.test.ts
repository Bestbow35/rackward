import { describe, expect, it } from "vitest";
import type { DeviceDTO } from "./api";
import { hypervisorRole } from "./hostRoles";

const server = { id: "host", kind: "server" } as const;
const guest = (id: string, guest_kind: DeviceDTO["guest_kind"], fields: Partial<DeviceDTO> = {}) =>
  ({ id, name: id, parent_id: server.id, guest_kind, present: true, status: "up", ...fields }) as DeviceDTO;

describe("a physical server's hypervisor", () => {
  it.each(["Proxmox VE", "VMware ESXi", "Microsoft Hyper-V Server", "Nutanix AHV"])(
    "keeps %s visible without a controller or any guests", (os) => {
      expect(hypervisorRole({ ...server, os, os_version: "1.2" })).toEqual({ platform: os + " 1.2", guests: [] });
    },
  );

  it("uses only present, direct VMs and LXCs, including stopped guests, without guessing a product", () => {
    const vm = guest("vm", "vm", { guest_id: "10" });
    const stopped = guest("ct", "lxc", { guest_id: "2", status: "down" });
    const devices = [
      vm, stopped, guest("gone", "vm", { present: false }), guest("nested", "vm", { parent_id: vm.id }),
      guest("moved", "lxc", { parent_id: "another" }), guest("app", "app"), guest("docker", "container"),
    ];
    expect(hypervisorRole({ ...server, os: "Linux" }, devices)).toEqual({ guests: [stopped, vm] });
    expect(devices[0]).toBe(vm);
  });

  it("does not turn a name, backup server, package or container into a hypervisor", () => {
    const named = { ...server, name: "Proxmox VE", os: "Proxmox Backup Server" };
    expect(hypervisorRole(named, [guest("a", "app"), guest("b", "container")])).toBeUndefined();
    expect(hypervisorRole({ ...server, os: "Hyper-V Manager" })).toBeUndefined();
    expect(hypervisorRole({ ...server, kind: "nas" }, [guest("vm", "vm")])).toBeUndefined();
  });

  it("never promotes a guest to physical hardware", () => {
    const nested = { ...server, os: "VMware ESXi" };
    expect(hypervisorRole({ ...nested, guest_kind: "vm" }, [guest("vm", "vm")])).toBeUndefined();
    expect(hypervisorRole({ ...nested, parent_id: "other" })).toBeUndefined();
  });
});
