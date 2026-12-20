import { describe, expect, it } from "vitest";
import type { HealthDTO } from "./api";
import { diskFix, growBy, partition } from "./diskFix";

const GiB = 1024 ** 3;
const h = (detail: Record<string, unknown>, extra: Partial<HealthDTO> = {}): HealthDTO =>
  ({ device_id: "d", device_name: "g", kind: "filesystem", name: "/", status: "warning", summary: "", reasons: [], source: "proxmox", since: "", read_at: "", detail: { vmid: 109, node: "pve1", ...detail }, ...extra }) as HealthDTO;
const code = (x: HealthDTO) => diskFix(x).map((s) => s.code ?? "").join("\n");

describe("diskFix", () => {
  const ct = { guest: "lxc", used: 3.5 * GiB, total: 4 * GiB, volume: "rootfs", store: "local-zfs", store_avail: 200 * GiB };
  it("grows a container's disk in one command", () => {
    expect(code(h(ct))).toContain("pct resize 109 rootfs +2G");
    expect(diskFix(h(ct)).at(-1)!.warn).toBeUndefined();
  });
  it("says when the storage has no room", () => {
    expect(diskFix(h({ ...ct, store_avail: GiB })).at(-1)!.warn).toContain("only 1.0 GiB free");
  });
  it("has nothing to say about a disk that is fine, or another kind", () => {
    expect(diskFix(h({ ...ct, used: GiB }, { status: "ok" }))).toEqual([]);
    expect(code(h({ ...ct, used: 3 * GiB }, { status: "ok" }))).toContain("pct resize"); // 75%: in time
    expect(diskFix(h(ct, { kind: "storage" }))).toEqual([]);
  });
  const vm = { guest: "qemu", used: 45 * GiB, total: 50 * GiB, fs: "ext4", fs_name: "sda1", dev: "/dev/sda1" };
  it("goes on inside a VM", () => {
    expect(code(h({ ...vm, volume: "scsi0" }))).toContain("qm resize 109 scsi0 +15G");
    expect(code(h(vm))).toContain("sudo growpart /dev/sda 1\nsudo resize2fs /dev/sda1");
    expect(code(h({ ...vm, fs: "xfs" }))).toContain("xfs_growfs /");
    expect(code(h(vm))).toContain("<disk>"); // several disks: not guessed
  });
  it("doesn't guess at LVM", () => {
    const c = code(h({ ...vm, fs_name: "dm-0", dev: "/dev/sda3" }));
    expect(c).toContain("lsblk");
    expect(c).not.toContain("growpart");
  });
  it("explains the guest agent when it is off", () => {
    expect(code(h({ guest: "qemu", agent: "off" }, { status: "unknown", name: "disks" }))).toContain("qm set 109 --agent enabled=1");
    expect(code(h({ guest: "qemu", agent: "silent" }, { status: "unknown", name: "disks" }))).not.toContain("qm set");
  });
  it("works out sizes and partitions", () => {
    expect(growBy(95 * GiB, 100 * GiB)).toBe(36);
    expect(partition("/dev/nvme0n1p2")).toEqual({ disk: "/dev/nvme0n1", part: "2" });
    expect(partition("/dev/mapper/vg-root")).toBeUndefined();
  });
});
