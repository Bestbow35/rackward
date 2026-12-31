// What to do about a guest's disk that is filling up (decision 0091): the commands for that very guest, worked out
// from what Proxmox said about it. Rackward only shows them; it never runs them.
import type { HealthDTO } from "./api";
import { language, tr } from "./i18n";
import { href } from "./route";
import type { FixStep } from "./fix";

/** From here on the steps are shown although it is still fine, to make room in time. */
const EARLY = 70;

const GiB = 1024 ** 3;
function gib(n: number): string {
  const size = n >= 10 * GiB ? Math.round(n / GiB) : Number((n / GiB).toFixed(1)).toLocaleString(language, { minimumFractionDigits: 1 });
  return tr("{size} GiB", { size });
}

/** How much to add, in whole GiB, so that it is about 70% full afterwards; a quarter more for one that isn't that full
 * yet but soon will be (decision 0133). */
export function growBy(used: number, total: number): number {
  const add = Math.ceil((used / 0.7 - total) / GiB);
  return Math.max(2, add > 0 ? add : Math.ceil(total / 4 / GiB));
}

/** "/dev/sda1" → disk and partition number; undefined for LVM and whole disks. */
export function partition(dev: string): { disk: string; part: string } | undefined {
  const m = /^(\/dev\/(?:nvme\d+n\d+|mmcblk\d+))p(\d+)$/.exec(dev) ?? /^(\/dev\/(?:sd|vd|xvd|hd)[a-z]+)(\d+)$/.exec(dev);
  return m ? { disk: m[1]!, part: m[2]! } : undefined;
}

const str = (x: unknown) => (typeof x === "string" ? x : "");
const num = (x: unknown) => (typeof x === "number" ? x : 0);

function room(d: Record<string, unknown>, add: number): Pick<FixStep, "text" | "warn"> {
  const store = str(d.store);
  if (!store) return { text: tr("First make sure the Proxmox storage it is on has room.") };
  if (d.store_avail === undefined) return { text: tr("It is on the storage {store}. Make sure that has room first.", { store }) };
  const free = num(d.store_avail);
  return free > add * GiB * 1.2
    ? { text: tr("It is on the storage {store}, which has {free} free: enough.", { store, free: gib(free) }) }
    : {
        text: tr("It is on the storage {store}.", { store }),
        warn: tr("{store} has only {free} free. Make room there first, or move this disk to another storage.", { store, free: gib(free) }),
      };
}

const fillsUp = (h: HealthDTO, d: Record<string, unknown>) =>
  h.status === "warning" || h.status === "degraded" || (num(d.total) > 0 && (num(d.used) / num(d.total)) * 100 >= EARLY);

/** A Linux machine of its own (node_exporter): nothing is known of what it runs on, so only making room. */
function plainHost(h: HealthDTO): FixStep[] {
  const device = h.device_name;
  if (h.reasons.some((r) => r.startsWith("mounted read-only")))
    return [
      { title: tr("Read what the kernel says"), text: tr("In the shell of {device}. Look for errors that name the disk:", { device }), code: "sudo dmesg --level=err,warn | tail -50" },
      { title: tr("Back up what you can"), text: tr("Copy what matters off it before you restart: a disk that made this happen can fail for good."), link: { to: href({ page: "backups" }), label: tr("Open Backups") } },
      { title: tr("Check the disk"), text: tr("Restart it so that the filesystem is checked. If the errors come back, replace the disk.") },
    ];
  if (h.name.startsWith("/boot"))
    return [{ title: tr("Remove old kernels"), text: tr("In the shell of {device}. On Debian and Ubuntu this keeps the running kernel and removes those no longer needed:", { device }), code: "sudo apt autoremove --purge" }];
  return [
    { title: tr("See what takes the room"), text: tr("In the shell of {device}. The biggest folders are listed last:", { device }), code: `sudo du -xk ${quote(h.name)} 2>/dev/null | sort -n | tail -20` },
    { title: tr("Clear what can go"), text: tr("On Debian and Ubuntu: downloaded packages, and system logs beyond 100 MB."), code: "sudo apt-get clean\nsudo journalctl --vacuum-size=100M", warn: tr("The second line deletes older system logs for good.") },
    { title: tr("Or make it bigger"), text: tr("Move what is large to another disk, or give this one more space where the machine runs.") },
  ];
}

/** The steps, [] when there is nothing to fix. */
export function diskFix(h: HealthDTO): FixStep[] {
  if (h.kind !== "filesystem") return [];
  const d = h.detail ?? {};
  const id = num(d.vmid);
  const node = str(d.node) || tr("the Proxmox host");
  if (!id) return h.source === "node_exporter" && fillsUp(h, d) ? plainHost(h) : [];
  if (d.agent === "silent")
    return [
      { title: tr("Install and start the agent inside the VM"), text: tr("It is switched on in Proxmox, but nothing answers inside. On Debian or Ubuntu:"), code: "sudo apt install qemu-guest-agent\nsudo systemctl start qemu-guest-agent" },
      { title: tr("If it is installed already"), text: tr("Shut the VM down and start it again from Proxmox: the agent's connection is only added at a full start.") },
    ];
  if (d.agent === "off")
    return [
      { title: tr("Install the agent inside the VM"), text: tr("On Debian or Ubuntu (other systems name the package the same; Windows has it on the virtio-win CD):"), code: "sudo apt install qemu-guest-agent" },
      { title: tr("Switch it on in Proxmox"), text: tr("In the shell of {node}. Then shut the VM down and start it again: a restart from inside isn't enough.", { node }), code: `qm set ${id} --agent enabled=1` },
    ];
  if (!fillsUp(h, d)) return [];
  const add = growBy(num(d.used), num(d.total));
  const volume = str(d.volume);
  const { text, warn } = room(d, add);
  const noShrink = tr("Growing is safe while it runs. Making a disk smaller again is not, so add what you need and no more.");

  if (d.guest === "lxc") {
    const steps: FixStep[] = [
      { title: tr("See what takes the room"), text: tr("In the shell of {device}. The biggest folders are listed last:", { device: node }), code: `pct exec ${id} -- sh -c 'du -xk / 2>/dev/null | sort -n | tail -20'` },
      {
        title: tr("Clear what can go"),
        text: tr("On Debian and Ubuntu containers: downloaded packages, and system logs beyond 100 MB."),
        code: `pct exec ${id} -- apt-get clean\npct exec ${id} -- journalctl --vacuum-size=100M`,
        warn: tr("The second line deletes older system logs for good."),
      },
    ];
    if (volume)
      steps.push({ title: tr("Or make the disk bigger"), text: tr("{storage} This adds {add} GiB, which the container can use right away. {warning}", { storage: text, add, warning: noShrink }), code: `pct resize ${id} ${volume} +${add}G`, warn });
    else steps.push({ title: tr("Or make the disk bigger"), text: tr("Its disk isn't a volume Proxmox can resize: make room where it is stored.") });
    return steps;
  }

  const windows = /^[A-Z]:/i.test(h.name);
  const steps: FixStep[] = [
    windows
      ? { title: tr("See what can go"), text: tr("In Windows: Settings → System → Storage → Cleanup recommendations.") }
      : { title: tr("See what takes the room"), text: tr("Inside the VM. The biggest folders are listed last:"), code: `sudo du -xk ${quote(h.name)} 2>/dev/null | sort -n | tail -20` },
    {
      title: tr("Or make the virtual disk bigger"),
      text: [
        tr("{storage} In the shell of {node}; this adds {add} GiB. {warning}", { storage: text, node, add, warning: noShrink }),
        volume ? "" : tr("This VM has several disks: look up the right one under Hardware and put its name (such as scsi0) in the command."),
      ].filter(Boolean).join(" "),
      code: `qm resize ${id} ${volume || "<disk>"} +${add}G`,
      warn,
    },
  ];
  steps.push(windows ? { title: tr("Let Windows use it"), text: tr("In Disk Management, right-click the volume → Extend Volume. If that is greyed out, a recovery partition is in the way.") } : inside(h.name, str(d.fs), str(d.dev), str(d.fs_name)));
  return steps;
}

const quote = (s: string) => (/^[\w./-]+$/.test(s) ? s : `'${s.replace(/'/g, "'\\''")}'`);

/** Inside a Linux VM: the partition, then the filesystem. Skipping this is why a bigger disk "does nothing". */
function inside(mount: string, fs: string, dev: string, name: string): FixStep {
  const title = tr("Let the VM use it");
  const p = partition(dev);
  const lvm = /^dm-/.test(name) || /^\/dev\/(dm-|mapper\/)/.test(dev);
  if (p && !lvm && (/^ext[234]$/.test(fs) || fs === "xfs"))
    return {
      title,
      text: tr("Inside the VM: the partition, then the filesystem. The disk is bigger at once, but the space isn't used until then. growpart is in the package cloud-guest-utils."),
      code: `sudo growpart ${p.disk} ${p.part}\n${fs === "xfs" ? `sudo xfs_growfs ${quote(mount)}` : `sudo resize2fs ${dev}`}`,
      warn: tr("It works only when this is the last partition on the disk. Check with lsblk first, and take a backup or snapshot."),
    };
  return {
    title,
    text: lvm
      ? tr("Inside the VM. It uses LVM, so there are three steps: the partition (growpart), the physical volume (pvresize), then the logical volume with its filesystem (lvextend -r). See how it is laid out first:")
      : tr("Inside the VM the partition and the filesystem have to grow too; how depends on the layout. See it first:"),
    code: "lsblk -f",
    warn: tr("Take a backup or snapshot before changing partitions."),
  };
}
