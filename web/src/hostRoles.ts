import type { DeviceDTO } from "./api";

type Host = Pick<DeviceDTO, "id" | "kind" | "os" | "os_version" | "guest_kind" | "parent_id">;

export interface HypervisorRole {
  platform?: string;
  guests: DeviceDTO[];
}

// Proxmox and the ESXi SNMP agent report the platform as the host's OS.
// Only an explicit OS identifies a product, including on an empty host.
const platformName = /^(?:Proxmox VE|(?:VMware )?ESXi|(?:Microsoft )?Hyper-V(?: Server)?|(?:Nutanix )?AHV)(?: \d[\w.-]*)?$/i;

/** The virtualization role of one physical server, independent of its controller. */
export function hypervisorRole(host: Host, devices: readonly DeviceDTO[] = []): HypervisorRole | undefined {
  if (host.kind !== "server" || host.parent_id || host.guest_kind) return;
  const os = host.os?.trim();
  const platform = os && platformName.test(os) ? [os, host.os_version?.trim()].filter(Boolean).join(" ") : undefined;
  const guests = devices.filter((g) =>
    g.present && g.parent_id === host.id && g.id !== host.id && (g.guest_kind === "vm" || g.guest_kind === "lxc"),
  );
  if (!platform && !guests.length) return;
  guests.sort((a, b) => (a.guest_id ?? "").localeCompare(b.guest_id ?? "", undefined, { numeric: true }) || a.name.localeCompare(b.name));
  return { platform, guests };
}
