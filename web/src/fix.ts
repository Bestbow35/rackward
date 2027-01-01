// "How to fix this" for anything Rackward warns about (decision 0097): the steps for that very thing, with its own
// names, numbers and commands where they are known. Pure: what is known comes in as data. Rackward only shows the
// commands; it never runs them. Nothing is guessed: where the cause can't be known, the steps say how to find it.
import type { AlertDTO, DeviceDTO, HealthDTO, MediaDTO, MediaRequestDTO, ServiceDTO } from "./api";
import { ownSteps } from "./blocked";
import { tr } from "./i18n";
import { diskFix } from "./diskFix";
import { t } from "./i18n";
import { appName, isWhole } from "./mediaNames";
import { href } from "./route";

export interface FixStep {
  title: string;
  text: string;
  code?: string;
  /** Something that could go wrong if it is overlooked. */
  warn?: string;
  /** Where in Rackward, or in the app, to do it. */
  link?: { to: string; label: string };
}

export interface Fix {
  key: string;
  /** What it is about, when an alert has several. */
  about: string;
  steps: FixStep[];
  /** It is fine again by the latest reading. */
  fine?: string;
}

/** What is known now. A missing part (still loading, or refused) only makes the steps less exact. */
export interface Known {
  health?: HealthDTO[];
  devices?: DeviceDTO[];
  services?: ServiceDTO[];
  media?: MediaDTO;
}

/** For a shell: as it is when it's plain, else quoted. */
export const quote = (s: string) => (/^[\w./:@-]+$/.test(s) && !s.startsWith("-") ? s : `'${s.replace(/'/g, "'\\''")}'`);

const str = (x: unknown) => (typeof x === "string" ? x : "");
export const healthKey = (h: HealthDTO) => `health:${h.device_id}/${h.kind}/${h.name}`;
const tidy = (s: string) => s.trim().replace(/\.$/, "");

// --- health ---

/** A reason that says when it will be full (decision 0133), in the server's words (health.FullIn). */
export const isFullIn = (reason: string) => reason.startsWith("full in about ") || reason === "full within a day";
/** It is nearly full, or will be soon. */
export const runsFull = (reasons: string[]) => reasons.some((r) => r.endsWith("% full") || isFullIn(r));

/** The steps for a health item, [] when there is nothing to do. */
export function healthFix(h: HealthDTO): FixStep[] {
  if (h.kind === "filesystem") return diskFix(h);
  if (h.status !== "warning" && h.status !== "degraded") return [];
  const d = h.detail ?? {};
  const pve = h.source === "proxmox";
  const full = runsFull(h.reasons);
  const why = h.reasons.join(" ").toLowerCase();
  switch (h.kind) {
    case "printer":
      return printer(h);
    case "pool":
      return pool(h, pve, full, why);
    case "storage":
      return storage(h, pve, full, why);
    case "disk":
      return disk(h, pve, d);
    case "backup":
      return [
        pve
          ? { title: tr("Read why it failed"), text: tr("In Proxmox on {device}: Datacenter → Backup for the job, and the task list at the bottom for its log. Or in its shell, the latest backup runs:", { device: h.device_name }), code: "pvenode task list --typefilter vzdump --limit 10" }
          : { title: tr("Read why it failed"), text: tr("Open the backup task on {device} and read its log.", { device: h.device_name }) },
        { title: tr("Common causes"), text: tr("The place it is written to is full or not reachable, or the job is switched off. Guests that are in no job are listed on Backups."), link: { to: href({ page: "backups" }), label: tr("Open Backups") } },
        { title: tr("Run it once by hand"), text: tr("Start the job from its own page. The warning clears after a good run.") },
      ];
    case "cert":
      return [
        { title: tr("See who should renew it"), text: tr("{name} is served by {device}. A proxy that gets its certificates itself renews them about 30 days ahead, so this usually means renewing has failed: its log says why.", { name: h.name, device: h.device_name }) },
        { title: tr("Check what renewal needs"), text: tr("The name must still point at your address. For an HTTP check, port 80 must reach the proxy from the internet; for a DNS check, the API token must still work. What is served now:"), code: `openssl s_client -connect ${quote(h.name)}:443 -servername ${quote(h.name)} </dev/null 2>/dev/null | openssl x509 -noout -issuer -dates` },
        { title: tr("Renew it"), text: tr("Ask the proxy to renew it now, or put a new certificate in place and reload the proxy.") },
      ];
    case "gateway":
      return [
        { title: tr("Is it your line or your router?"), text: tr("From a computer on your network. If the first answers and the second doesn't, the trouble is further out, or in DNS:"), code: `${str(d.address) ? `ping -c 5 ${quote(str(d.address))}\n` : ""}ping -c 5 example.com` },
        { title: tr("Restart the modem"), text: tr("Take its power away for 30 seconds. If it stays down, ask your provider whether there is an outage.") },
      ];
    case "vpn":
      return [
        { title: tr("Is the other end there?"), text: tr("Check the VPN server or provider first: a server that was retired, or an account that ended, looks just like this. Your own internet must work too.") },
        { title: tr("Restart the tunnel"), text: tr("On {device}, stop and start {name} in its VPN settings, then read its log for a refused key or a name that isn't found.", { device: h.device_name, name: h.name }), warn: tr("Whatever is sent through this tunnel has no connection, or goes around it, while it is down.") },
      ];
    case "vpn_key":
      if (h.source === "netbird")
        return h.name === "Rackward's API key"
          ? [
              { title: tr("Make a new token"), text: tr("In NetBird: Team → Service Users → the one for Rackward → Create Access Token. Then put it in this source on the Sources page. The old one stops working by itself."), link: { to: href({ page: "sources" }), label: tr("Open Sources") } },
            ]
          : [
              { title: tr("Sign in again on that machine"), text: tr("On {name}: open the NetBird app and sign in. In a shell:", { name: h.name }), code: "netbird up", warn: tr("Don't do this over the private network itself: you lose the connection if the sign-in doesn't go through.") },
              { title: tr("Or let its sign-in last"), text: tr("For a server nobody sits at. In NetBird: Peers → {name} → switch off its session expiration.", { name: h.name }) },
              { title: tr("Not used any more?"), text: tr("Delete it under Peers, and this goes away.") },
            ];
      return h.name === "Rackward's API key"
        ? [
            { title: tr("Make a new key"), text: tr("On the Headscale server. Then put it in this source on the Sources page. The old one stops working by itself."), code: "headscale apikeys create --expiration 365d", link: { to: href({ page: "sources" }), label: tr("Open Sources") } },
          ]
        : [
            { title: tr("Sign in again on that machine"), text: tr("On {name}: open the Tailscale app and sign in again. In a shell, with your Headscale server's address:", { name: h.name }), code: "sudo tailscale up --force-reauth --login-server=https://headscale.example.com", warn: tr("Don't do this over the private network itself: the connection drops until the new sign-in is approved.") },
            { title: tr("Or let its key last"), text: tr("For a server nobody sits at. Its ID is in the first column of the list."), code: "headscale nodes list\nheadscale nodes expire --identifier <ID> --disable" },
            { title: tr("Not used any more?"), text: tr("Delete it, and this goes away."), code: "headscale nodes delete --identifier <ID>" },
          ];
    case "container":
      return d.vmid || pve
        ? [{ title: tr("Read its log"), text: tr("On {device}, look at what {name} logged last.", { device: h.device_name, name: h.name }) }]
        : [
            { title: tr("Read its log"), text: tr("{name} on {device} says what went wrong in its last lines. Where it runs in Docker:", { name: h.name, device: h.device_name }), code: `docker logs --tail 50 ${quote(h.name)}` },
            { title: tr("Restart it"), text: tr("If the log shows a passing trouble, such as a database that wasn't ready. One that keeps restarting has a setting, a folder or a permission to repair first."), code: `docker restart ${quote(h.name)}` },
          ];
    case "dns":
      return why.includes("blocking is off")
        ? [{ title: tr("Switch blocking on again"), text: tr("On the web page of {device}. Someone, or an app, paused it.", { device: h.device_name }) }]
        : [{ title: tr("Start the server again"), text: tr("{device}: {summary}. Restart the service on it and read its log. Until then devices may not find names or get an address.", { device: h.device_name, summary: tidy(h.summary) }) }];
    case "ups":
      return why.includes("overload")
        ? [{ title: tr("Take something off it"), text: tr("{device} carries more than it can. Move a device to another outlet.", { device: h.device_name }) }]
        : why.includes("bypass")
          ? [{ title: tr("End the bypass"), text: tr("On {device} itself or its web page. Nothing is protected against a power cut until then.", { device: h.device_name }) }]
          : [
              { title: tr("Is there mains power?"), text: tr("Check the breaker and the plug of {device}. If the rest of the house has power, it is the outlet or the UPS.", { device: h.device_name }) },
              { title: tr("If it takes long"), text: tr("Shut down what you can do without first, then the servers, before the battery is empty."), link: { to: href({ page: "power" }), label: tr("Open Power") } },
            ];
    case "battery":
      return why.includes("replac") || why.includes("test failed")
        ? [{ title: tr("Order a new battery"), text: tr("The battery of {device} is worn out and may not last through a power cut. Its model number is on the UPS; most can be changed while it runs.", { device: h.device_name }) }]
        : [{ title: tr("Shut down now"), text: tr("The battery is low: shut down the servers on it properly before it is empty. It charges by itself once mains power is back."), link: { to: href({ page: "power" }), label: tr("Open Power") } }];
    case "sensor":
      if (d.type === "part")
        return [
          { title: tr("See what it says"), text: tr("{name} of {device} isn't in order. Open the device's own management page: it says which part it is, often with a part number, and lights an LED on it.", { name: h.name, device: h.device_name }) },
          { title: tr("Reseat or replace it"), text: tr("If a cable or a part was moved lately, push it back in first. Check in the device's manual whether the part can be changed while it runs.") },
        ];
      return d.type === "fan"
        ? [{ title: tr("Look at the fan"), text: tr("{name} in {device} is slow or stopped. Clean out the dust and check its plug; replace it if it doesn't turn freely.", { name: h.name, device: h.device_name }) }]
        : [{ title: tr("Let it breathe"), text: tr("{name} in {device} is too warm. Check that its fans turn, that nothing blocks the air in front and behind, and that the room isn't hot. Clean out the dust.", { name: h.name, device: h.device_name }) }];
    case "restart":
      return [
        { title: tr("Restart it when it suits you"), text: tr("{device} has installed updates that only count after a restart: usually a new kernel, or a library many programs use. Whatever runs on it is away for a moment.", { device: h.device_name }), code: "sudo reboot" },
        { title: tr("See what asks for it"), text: tr("On Debian and Ubuntu:"), code: "cat /run/reboot-required.pkgs" },
      ];
    case "psu":
      return [
        { title: tr("Check its power"), text: tr("{name} in {device}: look at the cable, the outlet and the light on the power supply.", { name: h.name, device: h.device_name }) },
        { title: tr("Replace it if it has power"), text: tr("With two power supplies the server keeps running on the other, and most can be changed while it runs. Until then a second failure takes it down.") },
      ];
  }
  return [{ title: tr("Look at it on the device"), text: tr("{device} reports: {summary}. Its own web page or log says more.", { device: h.device_name, summary: tidy(h.summary) }) }];
}

// The reasons are the server's words (collector/cups).
function printer(h: HealthDTO): FixStep[] {
  const steps: FixStep[] = [];
  const queues = Array.isArray(h.detail?.queues) ? h.detail.queues.map(str).filter(Boolean) : [];
  if (h.reasons.includes("queue is stopped"))
    steps.push({ title: t("Start the queue again"), text: t("Fix the cause first, such as paper, a jam or the cable. Then, on the print server:"), code: queues.map((q) => `cupsenable ${quote(q)}`).join("\n") });
  if (h.reasons.includes("offline"))
    steps.push({ title: t("Switch the printer on"), text: t("{name} is offline. Check that it is on, and that its cable is plugged in at both ends.", { name: h.device_name }) });
  // A supply by its level (" is low") or in the printer's words; "media empty" is paper.
  const low = h.reasons.filter((r) => r.endsWith(" is low") || /\b(toner|ink|marker|developer)\b.*\b(low|empty)$/.test(r));
  const rest = h.reasons.filter((r) => r !== "queue is stopped" && r !== "offline" && !low.includes(r));
  if (low.length > 0) steps.push({ title: t("Replace what is low"), text: t("On {name}: {what}. Have a new one ready.", { name: h.device_name, what: low.join(", ") }) });
  if (rest.length > 0 || steps.length === 0) steps.push({ title: t("Look at the printer"), text: t("{name} reports: {what}. Its screen or lights say more.", { name: h.device_name, what: (rest.length > 0 ? rest : h.reasons).join(", ") }) });
  return steps;
}

const raidType = (h: HealthDTO) => str(h.detail?.type);

/** A Linux software RAID (mdadm). */
function mdraid(h: HealthDTO, why: string): FixStep[] {
  const steps: FixStep[] = [{ title: tr("See which disk it is"), text: tr("In the shell of {device}. A failed one is marked \"faulty\", a missing one \"removed\":", { device: h.device_name }), code: `sudo mdadm --detail /dev/${h.name.replace(/[^\w-]/g, "")}` }];
  if (why.includes("rebuilding")) steps.push({ title: tr("Let it finish"), text: tr("It is rebuilding onto a disk. Don't restart or pull anything until it is done. How far it is:"), code: "cat /proc/mdstat" });
  if (/missing|still in it|not running/.test(why) && !why.includes("rebuilding"))
    steps.push({
      title: tr("Replace the disk and add the new one"),
      text: tr("Check its cable and power first. The new disk needs the same partitions; then add it, and the array rebuilds by itself:"),
      code: `sudo mdadm --manage /dev/${h.name.replace(/[^\w-]/g, "")} --add /dev/<new-partition>`,
      warn: tr("Be sure which disk it is (compare the serial number) before pulling one. Make sure your backup is recent."),
    });
  return steps;
}

const RESILVER = /resilver|rebuild|repair|expand/;

function pool(h: HealthDTO, pve: boolean, full: boolean, why: string): FixStep[] {
  if (raidType(h) === "mdraid") return mdraid(h, why);
  const zfs = pve || h.source === "truenas" || raidType(h) === "zfs";
  const on = h.source === "truenas" ? tr("In the shell of {device} (System → Shell)", { device: h.device_name }) : tr("In the shell of {device}", { device: h.device_name });
  const sudo = h.source === "truenas" ? "sudo " : "";
  const steps: FixStep[] = [];
  if (zfs) steps.push({ title: tr("See what is wrong with it"), text: tr("{where}. It names the disk, and what ZFS advises:", { where: on }), code: `${sudo}zpool status -v ${quote(h.name)}` });
  if (RESILVER.test(why)) steps.push({ title: tr("Let it finish"), text: tr("It is rebuilding onto a disk. Don't restart or pull anything until it is done.") });
  else if (/degraded|fault|offline|unavail|removed|failed|unhealthy/.test(why))
    steps.push({
      title: tr("Reseat or replace the disk"),
      text: zfs
        ? tr("Check the cable and power of the disk that is missing or faulted. If it stays that way, replace it and tell the pool.")
        : tr("Check the cable and power of the disk that is missing or faulted. If it stays that way, replace it from the storage page of {device}.", { device: h.device_name }),
      warn: tr("Be sure which disk it is (compare the serial number) before pulling one. Pulling a good disk now can lose the pool. Make sure your backup is recent."),
    });
  if (/error/.test(why) && zfs)
    steps.push({ title: tr("Once the cause is gone"), text: tr("Reset the error counts, then read everything once to be sure:"), code: `${sudo}zpool clear ${quote(h.name)}\n${sudo}zpool scrub ${quote(h.name)}` });
  if (/scrub \d|scrub .* ago/.test(why) && zfs && !/error/.test(why))
    steps.push({ title: tr("Check it for errors"), text: tr("It hasn't been read through for too long. This runs in the background and takes hours:"), code: `${sudo}zpool scrub ${quote(h.name)}` });
  if (full) {
    if (zfs) steps.push({ title: tr("See what takes the room"), text: tr("The biggest datasets are listed last. USEDSNAP is what only old snapshots still hold:"), code: `${sudo}zfs list -r -o name,used,usedbysnapshots,avail -s used ${quote(h.name)}` });
    steps.push({
      title: tr("Make room"),
      text: zfs
        ? tr("Delete what you no longer need, old snapshots included, or add disks. ZFS gets slow when it is nearly full, so keep 10 to 20% free.")
        : tr("Delete what you no longer need, old snapshots included, or add disks."),
      warn: tr("Deleting is for good, snapshots too."),
    });
  }
  if (steps.length === 0) steps.push({ title: tr("Look at it on the device"), text: tr("{device} reports: {summary}. Its storage page says more.", { device: h.device_name, summary: tidy(h.summary) }) });
  return steps;
}

function storage(h: HealthDTO, pve: boolean, full: boolean, why: string): FixStep[] {
  const steps: FixStep[] = [];
  if (!full || why.includes("not active")) {
    steps.push({ title: tr("Is it reachable?"), text: tr("{device}: {summary}. If it is a share on another machine, check that that one is up and still shares it.", { device: h.device_name, summary: tidy(h.summary) }), code: pve ? `pvesm status --storage ${quote(h.name)}` : undefined });
    if (!full) return steps;
  }
  if (pve) {
    steps.push({ title: tr("See what takes the room"), text: tr("In the shell of {device}. It lists every disk, backup and image on it with its size and the guest's number:", { device: h.device_name }), code: `pvesm list ${quote(h.name)}` });
    steps.push({ title: tr("Clear what can go"), text: tr("In Proxmox, open {name}: old backups (Prune Group), ISO images and container templates can be fetched or made again. Disks of guests that no longer exist show as unused.", { name: h.name }), warn: tr("Deleting a guest's disk or your only backup is for good. Check its number first.") });
    steps.push({ title: tr("Keep it from filling again"), text: tr("Set how many backups are kept: Datacenter → Backup → the job → Retention.") });
  } else steps.push({ title: tr("Make room"), text: tr("On {device}, delete what you no longer need on {name}, empty its recycle bin and remove old snapshots, or make it bigger.", { device: h.device_name, name: h.name }), warn: tr("Deleting is for good.") });
  return steps;
}

function disk(h: HealthDTO, pve: boolean, d: Record<string, unknown>): FixStep[] {
  const serial = str(d.serial);
  return [
    { title: tr("Back up what is on it"), text: tr("Do this first: a disk with these signs can fail without further warning. Check that your latest backup is good."), link: { to: href({ page: "backups" }), label: tr("Open Backups") } },
    pve || h.source === "node_exporter"
      ? { title: tr("Look at its own report"), text: tr("In the shell of {device}:", { device: h.device_name }), code: `smartctl -a /dev/${h.name.replace(/^\/dev\//, "").replace(/[^\w/-]/g, "")}` }
      : { title: tr("Look at its own report"), text: tr("On the storage page of {device}: its SMART values, and a long self-test.", { device: h.device_name }) },
    {
      title: tr("Replace it"),
      text: [
        serial ? tr("Its serial number is {serial}: compare it with the label before pulling it.", { serial }) : tr("Compare its serial number with the label before pulling it."),
        str(d.pool) ? tr("It is in the pool {pool}, which rebuilds onto the new one.", { pool: str(d.pool) }) : "",
        tr("A few read errors can also come from a loose cable: check that first."),
      ].filter(Boolean).join(" "),
    },
  ];
}

// --- devices, services, links ---

const isProxmox = (d?: DeviceDTO) => !!d && d.sources.includes("proxmox") && (d.guest_kind === "vm" || d.guest_kind === "lxc") && /^\d+$/.test(d.guest_id ?? "");
const tool = (d: DeviceDTO) => (d.guest_kind === "lxc" ? "pct" : "qm");

function hostOf(d: DeviceDTO, k: Known): string {
  return k.devices?.find((x) => x.id === d.parent_id)?.name || tr("its Proxmox host");
}

function guestDown(d: DeviceDTO, k: Known): FixStep[] {
  if (isProxmox(d))
    return [
      { title: tr("Start it"), text: tr("In the shell of {host}. If it can't start, the answer says why:", { host: hostOf(d, k) }), code: `${tool(d)} status ${d.guest_id}\n${tool(d)} start ${d.guest_id}` },
      { title: tr("If it keeps stopping"), text: tr("Look for a full disk, or a host out of memory (it then stops guests by itself):"), code: `journalctl --since "2 hours ago" | grep -iE "oom|out of memory|${tool(d) === "pct" ? "lxc|pve-container" : "kvm|qemu"}" | tail -20` },
      { title: tr("If you stopped it on purpose"), text: tr("Nothing to do. Set “Start at boot” off in Proxmox if it should stay off.") },
    ];
  const where = k.devices?.find((x) => x.id === d.parent_id)?.name;
  const steps: FixStep[] = [{ title: tr("Start it"), text: where ? tr("On {host}, start {name} again and read its log if it stops once more.", { host: where, name: d.name }) : tr("start {name} again and read its log if it stops once more.", { name: d.name }), code: d.guest_kind === "container" ? `docker logs --tail 50 ${quote(d.guest_id || d.name)}\ndocker start ${quote(d.guest_id || d.name)}` : undefined }];
  return steps;
}

/** A VM, container or app that its system doesn't list any more, or whose system can't be asked. */
function guestGone(d: DeviceDTO, k: Known): FixStep[] {
  const host = k.devices?.find((x) => x.id === d.parent_id);
  const docker = d.guest_kind === "container" && d.source !== "kubernetes";
  const steps: FixStep[] = [
    {
      title: tr("Does it still exist?"),
      text: docker
        ? tr("On {host}. It is listed when it does, stopped or not:", { host: host?.name ?? tr("its Docker host") })
        : host ? tr("Look for {name} on {host}.", { name: d.name, host: host.name }) : tr("Look for {name} in the system it runs on.", { name: d.name }),
      code: docker ? `docker ps -a --filter ${quote(`name=^/${d.guest_id || d.name}$`)}` : undefined,
    },
    {
      title: tr("Can Rackward still ask its host?"),
      text: tr("When {host} is off, or the source that reads it has a problem, nothing on it is seen.", { host: host?.name ?? tr("the host") }),
      link: { to: href({ page: "sources" }), label: tr("Open Sources") },
    },
  ];
  steps.push({ title: tr("If you removed it on purpose"), text: tr("Nothing is broken. Press “I removed it” and it leaves Rackward, and this alert closes.") });
  return steps;
}

function deviceDown(d: DeviceDTO | undefined, gone: boolean, k: Known): FixStep[] {
  if (d?.guest_kind) return gone ? guestGone(d, k) : guestDown(d, k);
  const name = d?.name ?? tr("it");
  const steps: FixStep[] = [
    { title: tr("Does it have power?"), text: tr("Look at the lights on {name}. If it is powered over the network cable (PoE), the switch port it is on gives it its power.", { name }) },
    { title: tr("Does it answer?"), text: tr("From a computer on your network:"), code: d?.mgmt_ip ? `ping -c 4 ${quote(d.mgmt_ip)}` : undefined },
    { title: tr("Check the cable"), text: tr("Try another cable or another port. Where it was connected is on its page."), link: d ? { to: href({ page: "device", id: d.id }), label: tr("Open {name}", { name: d.name }) } : undefined },
  ];
  if (!d?.mgmt_ip) steps.splice(1, 1);
  const controller = { unifi: "UniFi", omada: "Omada" }[d?.source ?? ""];
  if (d && controller && ["switch", "ap", "router"].includes(d.kind))
    steps.push({ title: tr("If you removed it on purpose"), text: tr("Remove it in {controller} too. It then leaves Rackward by itself after about 15 minutes, and this alert closes.", { controller }) });
  else if (gone) steps.push({ title: tr("If you removed it on purpose"), text: tr("Nothing is broken. Press “I removed it” and it leaves Rackward, and this alert closes.") });
  return steps;
}

function serviceDown(s: ServiceDTO | undefined, d: DeviceDTO | undefined, k: Known): FixStep[] {
  const steps: FixStep[] = [];
  if (isProxmox(d) && d) {
    if (d.status === "down") return guestDown(d, k);
    steps.push(
      d.guest_kind === "lxc"
        ? { title: tr("See what stopped inside"), text: tr("In the shell of {host}. The first shows services that failed, the second the latest errors:", { host: hostOf(d, k) }), code: `pct exec ${d.guest_id} -- systemctl --failed\npct exec ${d.guest_id} -- journalctl -p err -n 30 --no-pager` }
        : { title: tr("See what stopped inside"), text: tr("Inside {name}. The first shows services that failed, the second the latest errors:", { name: d.name }), code: "systemctl --failed\njournalctl -p err -n 30 --no-pager" },
    );
    const full = fullest(d.id, k.health);
    if (full && (full.used_pct ?? 0) >= 85)
      steps.unshift({ title: tr("Its disk is nearly full"), text: tr("{name} is {percent}% full, and apps stop when they can't write. Fix this first.", { name: full.name, percent: Math.round(full.used_pct!) }), link: { to: href({ page: "health", tab: "space" }), label: tr("Open Disk space") } });
    steps.push({ title: tr("Restart it"), text: tr("When the log doesn't help, restarting the whole guest often does. Everything on it is away for a moment."), code: `${tool(d)} reboot ${d.guest_id}` });
  } else if (d?.guest_kind === "container") {
    steps.push({ title: tr("Read its log and restart it"), text: tr("Where {name} runs:", { name: d.name }), code: `docker logs --tail 50 ${quote(d.guest_id || d.name)}\ndocker restart ${quote(d.guest_id || d.name)}` });
  } else steps.push({ title: tr("Is it running?"), text: tr("On {device}, check that {service} is started, and read its log.", { device: d?.name ?? s?.device_name ?? tr("the machine it runs on"), service: s?.name ?? tr("the service") }) });
  if (s) steps.push({
    title: tr("If it works for you"),
    text: s.check.last_detail
      ? tr("Rackward checks {target} and got: {detail}. If the address or port changed, change the check.", { target: s.check.target, detail: tidy(s.check.last_detail) })
      : tr("Rackward checks {target}. If the address or port changed, change the check.", { target: s.check.target }),
    link: { to: href({ page: "services", id: s.id }), label: tr("Open the check") },
  });
  return steps;
}

/** The disk of a device to show in one number: the fullest inside it, else its fullest pool or storage. */
export function fullest(device: string | undefined, health?: HealthDTO[]): HealthDTO | undefined {
  if (!device) return undefined;
  const mine = (health ?? []).filter((h) => h.device_id === device && h.used_pct !== undefined);
  const most = (l: HealthDTO[]) => l.reduce<HealthDTO | undefined>((a, b) => (a && a.used_pct! >= b.used_pct! ? a : b), undefined);
  return most(mine.filter((h) => h.kind === "filesystem")) ?? most(mine.filter((h) => h.kind === "pool" || h.kind === "storage"));
}

const fullSoon = (h: HealthDTO) => (h.full_at && h.reasons.some(isFullIn) ? Date.parse(h.full_at) : Infinity);

/** Everything with a fill level: what will be full soon by date, then the fullest first; then what can't be seen into. */
export function diskSpace(items: HealthDTO[]): HealthDTO[] {
  return items
    .filter((h) => h.kind === "filesystem" || ((h.kind === "pool" || h.kind === "storage") && h.used_pct !== undefined))
    .sort((a, b) => (fullSoon(a) === fullSoon(b) ? 0 : fullSoon(a) - fullSoon(b)) || (b.used_pct ?? -1) - (a.used_pct ?? -1) || a.device_name.localeCompare(b.device_name));
}

// --- media ---

/** What Radarr, Sonarr, Lidarr and Chaptarr say when they can't import, and what to do about it. */
const IMPORT: { says: RegExp; title: string; text: string; warn?: string }[] = [
  { says: /executable|dangerous/i, title: tr("Remove it and block it"), text: tr("The download holds a program or an odd archive where the video should be: almost always a fake. In Activity → Queue, remove it, delete it from the download client too, and choose to blocklist it so it isn't fetched again."), warn: tr("Don't open the file on any computer.") },
  { says: /not enough (free )?space|disk full|no space left/i, title: tr("Make room"), text: tr("The disk it is moved to is full. See Disk space for which one, and how to make it bigger.") },
  { says: /permission|access to the path|denied|not writable/i, title: tr("Give it the rights"), text: tr("The app may not read the download or write to the library folder. Both folders must belong to, or be writable for, the user the app runs as.") },
  { says: /path does not exist|remote path|not exist or is not accessible|does not appear to exist|directory not found/i, title: tr("Let it see the download folder"), text: tr("The app can't find the folder the download client names. Mount the same folder in both at the same path: click the app in the diagram on the Media page, and Folders it needs shows the commands.") },
  { says: /matched to (series|movie|artist|album|author|book) by id|manual import|unknown (series|movie|artist|album|author|book)|match is not close enough|similar album|missing tracks|unmatched tracks|unable to parse|title mismatch|was not found in the grabbed/i, title: tr("Import it by hand"), text: tr("It isn't sure which title the files belong to. In Activity → Queue, press the person icon (Manual Import) on the line, check the match and import.") },
  { says: /sample|no files found|no video files|eligible for import|invalid video|unsupported extension/i, title: tr("Look at what was downloaded"), text: tr("There is no usable video in it: it may still be packed, or be a fake. Remove it from Activity → Queue and blocklist it, then search again.") },
  { says: /upgrade|already (exists|imported)|existing file|quality (cutoff|profile)|custom format/i, title: tr("Remove it from the queue"), text: tr("The library already has the same or a better file, so it won't be imported. Remove it from Activity → Queue.") },
  { says: /stalled|no seed|metadata|missing.?files/i, title: tr("Try another release"), text: tr("Nobody shares it at the moment. Remove it from the queue and blocklist it, then search again.") },
];

function requestFix(r: MediaRequestDTO, k: Known): FixStep[] {
  const name = r.blocked || r.stage_app || r.manager;
  const app = name || "the app"; // Keep the lookup independent of the display language.
  const label = name || tr("the app");
  // The queue and the search are in Radarr / Sonarr, also when the download client is what it waits for.
  const at = k.media?.apps.find((a) => a.name === (r.manager || app));
  const open = at?.url ? { to: at.url, label: tr("Open {name}", { name: at.name }) } : { to: href({ page: "media" }), label: tr("Open Media") };
  if (r.blocked) return [{ title: tr("Get {app} going first", { app: r.blocked }), text: tr("The request waits for it, and goes on by itself once {app} answers again.", { app: r.blocked }), link: { to: href({ page: "media" }), label: tr("Open Media") } }];
  const said = [r.reason, r.detail].filter(Boolean).join(" ");
  const steps: FixStep[] = [];
  const known = IMPORT.find((x) => x.says.test(said));
  const full = at?.device_id ? fullest(at.device_id, k.health) : undefined;
  if (full?.kind === "filesystem" && (full.used_pct ?? 0) >= 85)
    steps.push({ title: tr("The disk of {app} is nearly full", { app: label }), text: tr("{name} is {percent}% full, which can be the reason by itself.", { name: full.name, percent: Math.round(full.used_pct!) }), link: { to: href({ page: "health", tab: "space" }), label: tr("Open Disk space") } });
  // HolyArrs has other pages than Radarr and Sonarr, and says itself what it needs (decision 0153).
  if (at && isWhole(at.kind)) steps.push({ title: tr("Look at it in {app}", { app: appName(at.name, at.kind) }), text: tr("Its page there says what holds it up, and has the buttons to search again, choose another copy, or import it by hand."), link: { ...open, to: open.to.replace(/\/+$/, "") + (r.manager_path ?? "") } });
  else if (known) steps.push({ title: known.title, text: known.text, warn: known.warn, link: open });
  else if (r.stage === "searching")
    steps.push(
      { title: tr("See what there is"), text: tr("Open the title and press Interactive Search. It lists every release found, and why each was turned down: often the quality profile asks for something nobody offers."), link: open },
      { title: tr("If the list is empty"), text: tr("It may not be out yet, or your indexers don't have it. Check under System → Status that the indexers work, and add another one for older or rarer titles.") },
    );
  else steps.push({ title: tr("Look at it in {app}", { app: label }), text: r.stage === "importing" || r.stage === "downloading" ? tr("Under Activity → Queue, hold the mouse over the coloured icon on its line: it says what it waits for.") : tr("Its own page or log there says what it waits for."), link: open });
  return steps;
}

// --- alerts ---

/** Kinds that tell you something and need nothing done. */
export const NOTHING_TO_FIX = ["media_request_available", "exposure_gone", "ip_conflict_cleared", "own_unblocked", "wifi_roamed", "source_answers", "port_up"];

const NOTICES: Record<string, (a: AlertDTO, d: DeviceDTO | undefined) => FixStep[]> = {
  backup_missing: () => [{ title: tr("Put it in a backup job"), text: tr("In Proxmox: Datacenter → Backup → Add, or edit the job and tick it. On a NAS, add it to a snapshot or replication task."), link: { to: href({ page: "backups" }), label: tr("Open Backups") } }],
  backup_failed: () => [
    { title: tr("Read why"), text: tr("The reason is in the alert, and in full in the job's log on the machine that runs it. Most often the place it writes to is full or not reachable."), link: { to: href({ page: "backups" }), label: tr("Open Backups") } },
    { title: tr("Run it again"), text: tr("Start the job once by hand, so you don't wait for the next night to know.") },
  ],
  ip_conflict: (a) => [
    { title: tr("Find both devices"), text: tr("The alert names them. Two devices with one address take turns at being unreachable."), link: { to: href({ page: "ipam" }), label: tr("Open IP addresses") } },
    { title: tr("Give one another address"), text: tr("Change the one with a fixed address to one outside your router's DHCP range, or make a DHCP reservation for it. To see who answers now:"), code: /^ip:[\da-fA-F.:]+$/.test(a.subject) && !a.subject.slice(3).includes(":") ? `for i in 1 2 3; do ping -c 1 ${a.subject.slice(3)} >/dev/null; ip neigh show ${a.subject.slice(3)}; sleep 2; done` : undefined },
    { title: tr("Meant to move?"), text: tr("A virtual IP (keepalived, VRRP, a cluster) is meant to be on more than one device. Press “It's a virtual IP” beside it on IP addresses."), link: { to: href({ page: "ipam" }), label: tr("Open IP addresses") } },
  ],
  own_blocked: (a) => {
    const [first, ...rest] = ownSteps({ value: a.subject.replace(/^blocked:/, "") });
    return [{ ...first!, link: { to: href({ page: "exposure" }), label: tr("Open Exposure") } }, ...rest];
  },
  exposure_new: () => [
    { title: tr("Did you do this?"), text: tr("If you opened it yourself, nothing is wrong. Exposure shows what it leads to."), link: { to: href({ page: "exposure" }), label: tr("Open Exposure") } },
    { title: tr("If not, close it"), text: tr("Remove the port forward on your router or the name from your tunnel. If it came from UPnP, a program on your network opened it: switch UPnP off on the router.") },
  ],
  login_failures: () => [
    { title: tr("Do you know the address?"), text: tr("One in your own network is usually an app with an old password. Logs shows which names it tried and where."), link: { to: href({ page: "logs" }), label: tr("Open Logs") } },
    { title: tr("If it comes from outside"), text: tr("Close that login to the internet, or put it behind a VPN. For SSH, allow keys only (PasswordAuthentication no).") },
  ],
  port_flapping: () => [
    { title: tr("Swap the cable"), text: tr("A port that keeps going up and down nearly always has a worn cable or a loose plug. Try another cable first, then another port."), link: { to: href({ page: "map" }), label: tr("Open the map") } },
    { title: tr("If it goes on"), text: tr("Look at the device at the other end: a computer that goes to sleep and wakes up, or a power supply that is failing, does the same.") },
  ],
  port_down: (_, d) => [{ title: tr("Was something switched off?"), text: tr("Then nothing is wrong. If not, press the plug in at both ends and look at the port's light, then try another cable."), link: d ? { to: href({ page: "device", id: d.id }), label: tr("Open {name}", { name: d.name }) } : undefined }],
  port_speed: (_, d) => [{ title: tr("Is it slower than it should be?"), text: tr("A port that falls from 1 Gbit to 100 Mbit usually has a damaged cable: swap it. A computer that sleeps also lowers its speed, and goes back up by itself."), link: d ? { to: href({ page: "device", id: d.id }), label: tr("Open {name}", { name: d.name }) } : undefined }],
  source_failing: () => [
    { title: tr("Is the device on?"), text: tr("If the device itself is off or can't be reached, bring that back first.") },
    { title: tr("Check its access"), text: tr("The alert says what it answered. After “401”, “403” or “unauthorized”, its password or key has changed or expired: enter the new one under Sources and press Test."), link: { to: href({ page: "sources" }), label: tr("Open Sources") } },
  ],
  update_available: () => [{ title: tr("Read what is new, then update"), text: tr("Make a backup or a snapshot first. On Updates, How to update beside it has the steps for that very thing."), link: { to: href({ page: "updates" }), label: tr("Open Updates") } }],
  security_issue: () => [
    { title: tr("Update it"), text: tr("The alert names the version that fixes it, when there is one. Updates has the details of the hole."), link: { to: href({ page: "updates" }), label: tr("Open Updates") } },
    { title: tr("No fix yet?"), text: tr("Make sure it can't be reached from the internet until there is one."), link: { to: href({ page: "exposure" }), label: tr("Open Exposure") } },
  ],
  restore_test_due: () => [
    { title: tr("Bring something back"), text: tr("One file, or one container under another number, is enough. Look whether it opens or starts. Don't overwrite what is running.") },
    { title: tr("Write it down"), text: tr("Under Restores you have tried, so the next reminder counts from today."), link: { to: href({ page: "backups" }), label: tr("Open Backups") } },
  ],
  warranty_ending: () => [{ title: tr("Decide before it ends"), text: tr("Claim anything that is wrong with it now, or extend the warranty. Change the date under Assets if it is wrong."), link: { to: href({ page: "assets" }), label: tr("Open Assets") } }],
  config_changed: () => [{ title: tr("Was it you?"), text: tr("Configs shows the exact lines that changed. If it wasn't meant, put the old values back on the device."), link: { to: href({ page: "configs" }), label: tr("Open Configs") } }],
  version_changed: () => [{ title: tr("Does it still work?"), text: tr("An update was installed. If something broke since, read its release notes, or go back to the earlier version from a backup."), link: { to: href({ page: "updates" }), label: tr("Open Updates") } }],
  device_new: (_, d) => [{ title: tr("Do you know it?"), text: tr("Give it a name if you do. If not, look at its maker and where it is connected, and change your Wi-Fi password if it shouldn't be there."), link: d ? { to: href({ page: "device", id: d.id }), label: tr("Open {name}", { name: d.name }) } : undefined }],
  ip_changed: (_, d) => [{ title: tr("Should it keep one address?"), text: tr("If other things reach it by its address, make a DHCP reservation for it on your router. Then correct the address wherever the old one was entered, Rackward's sources included."), link: d ? { to: href({ page: "device", id: d.id }), label: tr("Open {name}", { name: d.name }) } : undefined }],
  link_moved: (_, d) => [{ title: tr("Did you move the cable?"), text: tr("Then nothing is wrong. If not, check that it is on the port you meant: another port can have another network or speed."), link: { to: href({ page: "map", device: d?.id }), label: tr("Open the map") } }],
};

/** The steps for one alert. device is its incident's, for subjects that don't name one. */
export function alertFix(a: AlertDTO, k: Known, device?: string): Fix {
  const out: Fix = { key: a.subject || String(a.id), about: a.summary, steps: [] };
  const dev = (id?: string) => k.devices?.find((d) => d.id === id);
  const rest = a.subject.slice(a.subject.indexOf(":") + 1);
  const kind = a.subject.slice(0, a.subject.indexOf(":"));
  if (kind === "health") {
    const h = k.health?.find((x) => healthKey(x) === a.subject);
    if (h?.status === "ok") out.fine = h.used_pct !== undefined ? tr("It is fine again: {percent}% used at the latest reading.", { percent: Math.round(h.used_pct) }) : tr("It is fine again at the latest reading.");
    if (h && !out.fine) out.steps = healthFix(h);
    else if (!h && k.health) out.steps = [{ title: tr("It is no longer there"), text: tr("The latest reading doesn't have it: it was removed, renamed, or its source can't be read at the moment."), link: { to: href({ page: "sources" }), label: tr("Open Sources") } }];
    return out;
  }
  if (NOTHING_TO_FIX.includes(a.kind)) return out;
  if (a.recovered_at) return { ...out, fine: tr("It is working again.") };
  const notice = NOTICES[a.kind];
  if (notice) return { ...out, steps: notice(a, dev(kind === "device" ? rest : device)) };
  switch (a.kind) {
    case "service_down": {
      const s = k.services?.find((x) => String(x.id) === rest);
      if (s?.check.status === "up") out.fine = tr("It answers again.");
      else out.steps = serviceDown(s, dev(s?.device_id ?? device), k);
      return out;
    }
    case "guest_stopped":
    case "device_down":
    case "device_gone": {
      const d = dev(kind === "device" ? rest : device);
      if (d?.status === "up" && d.present) out.fine = tr("It is back.");
      else out.steps = deviceDown(d, a.kind === "device_gone", k);
      return out;
    }
    case "link_down":
      out.steps = [
        { title: tr("Is the device at the other end on?"), text: tr("A device that is switched off takes its link down with it. Then start that one.") },
        { title: tr("Check the cable"), text: tr("Press both plugs in until they click, look at the port lights, then try another cable and another port."), link: { to: href({ page: "map", device }), label: tr("Open the map") } },
        { title: tr("Check the port's settings"), text: tr("On the switch: the port is enabled, and its PoE is on if it powers the device.") },
        { title: tr("If you unplugged it on purpose"), text: tr("Nothing is broken. The alert closes when the link is back.") },
      ];
      return out;
    case "media_stage_down": {
      const app = k.media?.apps.find((x) => x.name === rest);
      if (app?.status === "up") return { ...out, fine: tr("It answers again.") };
      const refused = /401|403|key|unauthor/i.test(app?.error ?? "");
      out.steps = refused
        ? [{
            title: tr("Enter its API key again"),
            text: app?.error
              ? tr("{app} answers but refuses the key ({error}). Copy it from the app's settings.", { app: rest, error: tidy(app.error) })
              : tr("{app} answers but refuses the key. Copy it from the app's settings.", { app: rest }),
            link: { to: href({ page: "media", setup: true }), label: tr("Open Set up apps") },
          }]
        : serviceDown(k.services?.find((x) => x.id === app?.service_id), dev(app?.device_id ?? device), k);
      return out;
    }
    case "media_request_stuck": {
      const r = k.media?.requests.find((x) => x.key === rest);
      if (r) {
        if (r.stuck) out.steps = requestFix(r, k);
        else out.fine = r.stage === "available" ? tr("It is ready to watch.") : tr("It is moving again.");
      } else if (k.media) out.fine = tr("It is no longer waiting.");
      return out;
    }
  }
  return out;
}

/** The fixes for an incident: its causes, the same advice said once. */
export function fixes(alerts: AlertDTO[], k: Known, device?: string): (Fix & { more: string[] })[] {
  const causes = alerts.filter((a) => a.state !== "dropped" && a.state !== "suppressed");
  const out: (Fix & { more: string[] })[] = [];
  const seen = new Set<string>();
  for (const a of causes.length > 0 ? causes : alerts.filter((x) => x.state !== "dropped")) {
    if (seen.has(a.subject + a.kind)) continue;
    seen.add(a.subject + a.kind);
    const f = alertFix(a, k, device);
    if (f.steps.length === 0 && !f.fine) continue;
    const same = out.find((x) => x.fine === f.fine && JSON.stringify(x.steps) === JSON.stringify(f.steps));
    if (same) same.more.push(f.about);
    else out.push({ ...f, more: [] });
  }
  // What still needs doing comes first.
  return out.sort((a, b) => Number(a.steps.length === 0) - Number(b.steps.length === 0));
}
