// "How to fix this" for anything Rackward warns about (decision 0097): the steps for that very thing, with its own
// names, numbers and commands where they are known. Pure: what is known comes in as data. Rackward only shows the
// commands; it never runs them. Nothing is guessed: where the cause can't be known, the steps say how to find it.
import type { AlertDTO, DeviceDTO, HealthDTO, MediaDTO, MediaRequestDTO, ServiceDTO } from "./api";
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
          ? { title: "Read why it failed", text: `In Proxmox on ${h.device_name}: Datacenter → Backup for the job, and the task list at the bottom for its log. Or in its shell, the latest backup runs:`, code: "pvenode task list --typefilter vzdump --limit 10" }
          : { title: "Read why it failed", text: `Open the backup task on ${h.device_name} and read its log.` },
        { title: "Common causes", text: "The place it is written to is full or not reachable, or the job is switched off. Guests that are in no job are listed on Backups.", link: { to: href({ page: "backups" }), label: "Open Backups" } },
        { title: "Run it once by hand", text: "Start the job from its own page. The warning clears after a good run." },
      ];
    case "cert":
      return [
        { title: "See who should renew it", text: `${h.name} is served by ${h.device_name}. A proxy that gets its certificates itself renews them about 30 days ahead, so this usually means renewing has failed: its log says why.` },
        { title: "Check what renewal needs", text: "The name must still point at your address. For an HTTP check, port 80 must reach the proxy from the internet; for a DNS check, the API token must still work. What is served now:", code: `openssl s_client -connect ${quote(h.name)}:443 -servername ${quote(h.name)} </dev/null 2>/dev/null | openssl x509 -noout -issuer -dates` },
        { title: "Renew it", text: "Ask the proxy to renew it now, or put a new certificate in place and reload the proxy." },
      ];
    case "gateway":
      return [
        { title: "Is it your line or your router?", text: `From a computer on your network. If the first answers and the second doesn't, the trouble is further out, or in DNS:`, code: `${str(d.address) ? `ping -c 5 ${quote(str(d.address))}\n` : ""}ping -c 5 example.com` },
        { title: "Restart the modem", text: "Take its power away for 30 seconds. If it stays down, ask your provider whether there is an outage." },
      ];
    case "vpn":
      return [
        { title: "Is the other end there?", text: "Check the VPN server or provider first: a server that was retired, or an account that ended, looks just like this. Your own internet must work too." },
        { title: "Restart the tunnel", text: `On ${h.device_name}, stop and start ${h.name} in its VPN settings, then read its log for a refused key or a name that isn't found.`, warn: "Whatever is sent through this tunnel has no connection, or goes around it, while it is down." },
      ];
    case "vpn_key":
      if (h.source === "netbird")
        return h.name === "Rackward's API key"
          ? [
              { title: "Make a new token", text: "In NetBird: Team → Service Users → the one for Rackward → Create Access Token. Then put it in this source on the Sources page. The old one stops working by itself.", link: { to: href({ page: "sources" }), label: "Open Sources" } },
            ]
          : [
              { title: "Sign in again on that machine", text: `On ${h.name}: open the NetBird app and sign in. In a shell:`, code: "netbird up", warn: "Don't do this over the private network itself: you lose the connection if the sign-in doesn't go through." },
              { title: "Or let its sign-in last", text: `For a server nobody sits at. In NetBird: Peers → ${h.name} → switch off its session expiration.` },
              { title: "Not used any more?", text: "Delete it under Peers, and this goes away." },
            ];
      return h.name === "Rackward's API key"
        ? [
            { title: "Make a new key", text: "On the Headscale server. Then put it in this source on the Sources page. The old one stops working by itself.", code: "headscale apikeys create --expiration 365d", link: { to: href({ page: "sources" }), label: "Open Sources" } },
          ]
        : [
            { title: "Sign in again on that machine", text: `On ${h.name}: open the Tailscale app and sign in again. In a shell, with your Headscale server's address:`, code: "sudo tailscale up --force-reauth --login-server=https://headscale.example.com", warn: "Don't do this over the private network itself: the connection drops until the new sign-in is approved." },
            { title: "Or let its key last", text: "For a server nobody sits at. Its ID is in the first column of the list.", code: "headscale nodes list\nheadscale nodes expire --identifier <ID> --disable" },
            { title: "Not used any more?", text: "Delete it, and this goes away.", code: "headscale nodes delete --identifier <ID>" },
          ];
    case "container":
      return d.vmid || pve
        ? [{ title: "Read its log", text: `On ${h.device_name}, look at what ${h.name} logged last.` }]
        : [
            { title: "Read its log", text: `${h.name} on ${h.device_name} says what went wrong in its last lines. Where it runs in Docker:`, code: `docker logs --tail 50 ${quote(h.name)}` },
            { title: "Restart it", text: "If the log shows a passing trouble, such as a database that wasn't ready. One that keeps restarting has a setting, a folder or a permission to repair first.", code: `docker restart ${quote(h.name)}` },
          ];
    case "dns":
      return why.includes("blocking is off")
        ? [{ title: "Switch blocking on again", text: `On the web page of ${h.device_name}. Someone, or an app, paused it.` }]
        : [{ title: "Start the server again", text: `${h.device_name}: ${tidy(h.summary)}. Restart the service on it and read its log. Until then devices may not find names or get an address.` }];
    case "ups":
      return why.includes("overload")
        ? [{ title: "Take something off it", text: `${h.device_name} carries more than it can. Move a device to another outlet.` }]
        : why.includes("bypass")
          ? [{ title: "End the bypass", text: `On ${h.device_name} itself or its web page. Nothing is protected against a power cut until then.` }]
          : [
              { title: "Is there mains power?", text: `Check the breaker and the plug of ${h.device_name}. If the rest of the house has power, it is the outlet or the UPS.` },
              { title: "If it takes long", text: "Shut down what you can do without first, then the servers, before the battery is empty.", link: { to: href({ page: "power" }), label: "Open Power" } },
            ];
    case "battery":
      return why.includes("replac") || why.includes("test failed")
        ? [{ title: "Order a new battery", text: `The battery of ${h.device_name} is worn out and may not last through a power cut. Its model number is on the UPS; most can be changed while it runs.` }]
        : [{ title: "Shut down now", text: "The battery is low: shut down the servers on it properly before it is empty. It charges by itself once mains power is back.", link: { to: href({ page: "power" }), label: "Open Power" } }];
    case "sensor":
      return d.type === "fan"
        ? [{ title: "Look at the fan", text: `${h.name} in ${h.device_name} is slow or stopped. Clean out the dust and check its plug; replace it if it doesn't turn freely.` }]
        : [{ title: "Let it breathe", text: `${h.name} in ${h.device_name} is too warm. Check that its fans turn, that nothing blocks the air in front and behind, and that the room isn't hot. Clean out the dust.` }];
    case "restart":
      return [
        { title: "Restart it when it suits you", text: `${h.device_name} has installed updates that only count after a restart: usually a new kernel, or a library many programs use. Whatever runs on it is away for a moment.`, code: "sudo reboot" },
        { title: "See what asks for it", text: "On Debian and Ubuntu:", code: "cat /run/reboot-required.pkgs" },
      ];
    case "psu":
      return [
        { title: "Check its power", text: `${h.name} in ${h.device_name}: look at the cable, the outlet and the light on the power supply.` },
        { title: "Replace it if it has power", text: "With two power supplies the server keeps running on the other, and most can be changed while it runs. Until then a second failure takes it down." },
      ];
  }
  return [{ title: "Look at it on the device", text: `${h.device_name} reports: ${tidy(h.summary)}. Its own web page or log says more.` }];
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
  const on = `In the shell of ${h.device_name}`;
  const steps: FixStep[] = [{ title: "See which disk it is", text: `${on}. A failed one is marked "faulty", a missing one "removed":`, code: `sudo mdadm --detail /dev/${h.name.replace(/[^\w-]/g, "")}` }];
  if (why.includes("rebuilding")) steps.push({ title: "Let it finish", text: "It is rebuilding onto a disk. Don't restart or pull anything until it is done. How far it is:", code: "cat /proc/mdstat" });
  if (/missing|still in it|not running/.test(why) && !why.includes("rebuilding"))
    steps.push({
      title: "Replace the disk and add the new one",
      text: "Check its cable and power first. The new disk needs the same partitions; then add it, and the array rebuilds by itself:",
      code: `sudo mdadm --manage /dev/${h.name.replace(/[^\w-]/g, "")} --add /dev/<new-partition>`,
      warn: "Be sure which disk it is (compare the serial number) before pulling one. Make sure your backup is recent.",
    });
  return steps;
}

const RESILVER = /resilver|rebuild|repair|expand/;

function pool(h: HealthDTO, pve: boolean, full: boolean, why: string): FixStep[] {
  if (raidType(h) === "mdraid") return mdraid(h, why);
  const zfs = pve || h.source === "truenas" || raidType(h) === "zfs";
  const on = h.source === "truenas" ? `In the shell of ${h.device_name} (System → Shell)` : `In the shell of ${h.device_name}`;
  const sudo = h.source === "truenas" ? "sudo " : "";
  const steps: FixStep[] = [];
  if (zfs) steps.push({ title: "See what is wrong with it", text: `${on}. It names the disk, and what ZFS advises:`, code: `${sudo}zpool status -v ${quote(h.name)}` });
  if (RESILVER.test(why)) steps.push({ title: "Let it finish", text: "It is rebuilding onto a disk. Don't restart or pull anything until it is done." });
  else if (/degraded|fault|offline|unavail|removed|failed|unhealthy/.test(why))
    steps.push({
      title: "Reseat or replace the disk",
      text: `Check the cable and power of the disk that is missing or faulted. If it stays that way, replace it ${zfs ? "and tell the pool" : `from the storage page of ${h.device_name}`}.`,
      warn: "Be sure which disk it is (compare the serial number) before pulling one. Pulling a good disk now can lose the pool. Make sure your backup is recent.",
    });
  if (/error/.test(why) && zfs)
    steps.push({ title: "Once the cause is gone", text: "Reset the error counts, then read everything once to be sure:", code: `${sudo}zpool clear ${quote(h.name)}\n${sudo}zpool scrub ${quote(h.name)}` });
  if (/scrub \d|scrub .* ago/.test(why) && zfs && !/error/.test(why))
    steps.push({ title: "Check it for errors", text: "It hasn't been read through for too long. This runs in the background and takes hours:", code: `${sudo}zpool scrub ${quote(h.name)}` });
  if (full) {
    if (zfs) steps.push({ title: "See what takes the room", text: "The biggest datasets are listed last. USEDSNAP is what only old snapshots still hold:", code: `${sudo}zfs list -r -o name,used,usedbysnapshots,avail -s used ${quote(h.name)}` });
    steps.push({ title: "Make room", text: `Delete what you no longer need, old snapshots included, or add disks.${zfs ? " ZFS gets slow when it is nearly full, so keep 10 to 20% free." : ""}`, warn: "Deleting is for good, snapshots too." });
  }
  if (steps.length === 0) steps.push({ title: "Look at it on the device", text: `${h.device_name} reports: ${tidy(h.summary)}. Its storage page says more.` });
  return steps;
}

function storage(h: HealthDTO, pve: boolean, full: boolean, why: string): FixStep[] {
  const steps: FixStep[] = [];
  if (!full || why.includes("not active")) {
    steps.push({ title: "Is it reachable?", text: `${h.device_name}: ${tidy(h.summary)}. If it is a share on another machine, check that that one is up and still shares it.`, code: pve ? `pvesm status --storage ${quote(h.name)}` : undefined });
    if (!full) return steps;
  }
  if (pve) {
    steps.push({ title: "See what takes the room", text: `In the shell of ${h.device_name}. It lists every disk, backup and image on it with its size and the guest's number:`, code: `pvesm list ${quote(h.name)}` });
    steps.push({ title: "Clear what can go", text: `In Proxmox, open ${h.name}: old backups (Prune Group), ISO images and container templates can be fetched or made again. Disks of guests that no longer exist show as unused.`, warn: "Deleting a guest's disk or your only backup is for good. Check its number first." });
    steps.push({ title: "Keep it from filling again", text: "Set how many backups are kept: Datacenter → Backup → the job → Retention." });
  } else steps.push({ title: "Make room", text: `On ${h.device_name}, delete what you no longer need on ${h.name}, empty its recycle bin and remove old snapshots, or make it bigger.`, warn: "Deleting is for good." });
  return steps;
}

function disk(h: HealthDTO, pve: boolean, d: Record<string, unknown>): FixStep[] {
  const serial = str(d.serial);
  return [
    { title: "Back up what is on it", text: "Do this first: a disk with these signs can fail without further warning. Check that your latest backup is good.", link: { to: href({ page: "backups" }), label: "Open Backups" } },
    pve || h.source === "node_exporter"
      ? { title: "Look at its own report", text: `In the shell of ${h.device_name}:`, code: `smartctl -a /dev/${h.name.replace(/^\/dev\//, "").replace(/[^\w/-]/g, "")}` }
      : { title: "Look at its own report", text: `On the storage page of ${h.device_name}: its SMART values, and a long self-test.` },
    { title: "Replace it", text: `${serial ? `Its serial number is ${serial}: compare it with the label before pulling it.` : "Compare its serial number with the label before pulling it."}${str(d.pool) ? ` It is in the pool ${str(d.pool)}, which rebuilds onto the new one.` : ""} A few read errors can also come from a loose cable: check that first.` },
  ];
}

// --- devices, services, links ---

const isProxmox = (d?: DeviceDTO) => !!d && d.sources.includes("proxmox") && (d.guest_kind === "vm" || d.guest_kind === "lxc") && /^\d+$/.test(d.guest_id ?? "");
const tool = (d: DeviceDTO) => (d.guest_kind === "lxc" ? "pct" : "qm");

function hostOf(d: DeviceDTO, k: Known): string {
  return k.devices?.find((x) => x.id === d.parent_id)?.name || "its Proxmox host";
}

function guestDown(d: DeviceDTO, k: Known): FixStep[] {
  if (isProxmox(d))
    return [
      { title: "Start it", text: `In the shell of ${hostOf(d, k)}. If it can't start, the answer says why:`, code: `${tool(d)} status ${d.guest_id}\n${tool(d)} start ${d.guest_id}` },
      { title: "If it keeps stopping", text: "Look for a full disk, or a host out of memory (it then stops guests by itself):", code: `journalctl --since "2 hours ago" | grep -iE "oom|out of memory|${tool(d) === "pct" ? "lxc|pve-container" : "kvm|qemu"}" | tail -20` },
      { title: "If you stopped it on purpose", text: "Nothing to do. Set “Start at boot” off in Proxmox if it should stay off." },
    ];
  const where = k.devices?.find((x) => x.id === d.parent_id)?.name;
  const steps: FixStep[] = [{ title: "Start it", text: `${where ? `On ${where}, ` : ""}start ${d.name} again and read its log if it stops once more.`, code: d.guest_kind === "container" ? `docker logs --tail 50 ${quote(d.guest_id || d.name)}\ndocker start ${quote(d.guest_id || d.name)}` : undefined }];
  return steps;
}

/** A VM, container or app that its system doesn't list any more, or whose system can't be asked. */
function guestGone(d: DeviceDTO, k: Known): FixStep[] {
  const host = k.devices?.find((x) => x.id === d.parent_id);
  const docker = d.guest_kind === "container" && d.source !== "kubernetes";
  const steps: FixStep[] = [
    {
      title: "Does it still exist?",
      text: docker ? `${host ? `On ${host.name}` : "On its Docker host"}. It is listed when it does, stopped or not:` : `Look for ${d.name} ${host ? `on ${host.name}` : "in the system it runs on"}.`,
      code: docker ? `docker ps -a --filter ${quote(`name=^/${d.guest_id || d.name}$`)}` : undefined,
    },
    {
      title: "Can Rackward still ask its host?",
      text: `${host ? `When ${host.name}` : "When the host"} is off, or the source that reads it has a problem, nothing on it is seen.`,
      link: { to: href({ page: "sources" }), label: "Open Sources" },
    },
  ];
  steps.push({ title: "If you removed it on purpose", text: "Nothing is broken. Press “I removed it” and it leaves Rackward, and this alert closes." });
  return steps;
}

function deviceDown(d: DeviceDTO | undefined, gone: boolean, k: Known): FixStep[] {
  if (d?.guest_kind) return gone ? guestGone(d, k) : guestDown(d, k);
  const name = d?.name ?? "it";
  const steps: FixStep[] = [
    { title: "Does it have power?", text: `Look at the lights on ${name}. If it is powered over the network cable (PoE), the switch port it is on gives it its power.` },
    { title: "Does it answer?", text: "From a computer on your network:", code: d?.mgmt_ip ? `ping -c 4 ${quote(d.mgmt_ip)}` : undefined },
    { title: "Check the cable", text: "Try another cable or another port. Where it was connected is on its page.", link: d ? { to: href({ page: "device", id: d.id }), label: `Open ${d.name}` } : undefined },
  ];
  if (!d?.mgmt_ip) steps.splice(1, 1);
  const controller = { unifi: "UniFi", omada: "Omada" }[d?.source ?? ""];
  if (d && controller && ["switch", "ap", "router"].includes(d.kind))
    steps.push({ title: "If you removed it on purpose", text: `Remove it in ${controller} too. It then leaves Rackward by itself after about 15 minutes, and this alert closes.` });
  else if (gone) steps.push({ title: "If you removed it on purpose", text: "Nothing is broken. Press “I removed it” and it leaves Rackward, and this alert closes." });
  return steps;
}

function serviceDown(s: ServiceDTO | undefined, d: DeviceDTO | undefined, k: Known): FixStep[] {
  const steps: FixStep[] = [];
  if (isProxmox(d) && d) {
    if (d.status === "down") return guestDown(d, k);
    steps.push(
      d.guest_kind === "lxc"
        ? { title: "See what stopped inside", text: `In the shell of ${hostOf(d, k)}. The first shows services that failed, the second the latest errors:`, code: `pct exec ${d.guest_id} -- systemctl --failed\npct exec ${d.guest_id} -- journalctl -p err -n 30 --no-pager` }
        : { title: "See what stopped inside", text: `Inside ${d.name}. The first shows services that failed, the second the latest errors:`, code: "systemctl --failed\njournalctl -p err -n 30 --no-pager" },
    );
    const full = fullest(d.id, k.health);
    if (full && (full.used_pct ?? 0) >= 85)
      steps.unshift({ title: "Its disk is nearly full", text: `${full.name} is ${Math.round(full.used_pct!)}% full, and apps stop when they can't write. Fix this first.`, link: { to: href({ page: "health", tab: "space" }), label: "Open Disk space" } });
    steps.push({ title: "Restart it", text: "When the log doesn't help, restarting the whole guest often does. Everything on it is away for a moment.", code: `${tool(d)} reboot ${d.guest_id}` });
  } else if (d?.guest_kind === "container") {
    steps.push({ title: "Read its log and restart it", text: `Where ${d.name} runs:`, code: `docker logs --tail 50 ${quote(d.guest_id || d.name)}\ndocker restart ${quote(d.guest_id || d.name)}` });
  } else steps.push({ title: "Is it running?", text: `On ${d?.name ?? s?.device_name ?? "the machine it runs on"}, check that ${s?.name ?? "the service"} is started, and read its log.` });
  if (s) steps.push({ title: "If it works for you", text: `Rackward checks ${s.check.target}${s.check.last_detail ? ` and got: ${tidy(s.check.last_detail)}` : ""}. If the address or port changed, change the check.`, link: { to: href({ page: "services", id: s.id }), label: "Open the check" } });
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
  { says: /executable|dangerous/i, title: "Remove it and block it", text: "The download holds a program or an odd archive where the video should be: almost always a fake. In Activity → Queue, remove it, delete it from the download client too, and choose to blocklist it so it isn't fetched again.", warn: "Don't open the file on any computer." },
  { says: /not enough (free )?space|disk full|no space left/i, title: "Make room", text: "The disk it is moved to is full. See Disk space for which one, and how to make it bigger." },
  { says: /permission|access to the path|denied|not writable/i, title: "Give it the rights", text: "The app may not read the download or write to the library folder. Both folders must belong to, or be writable for, the user the app runs as." },
  { says: /path does not exist|remote path|not exist or is not accessible|does not appear to exist|directory not found/i, title: "Let it see the download folder", text: "The app can't find the folder the download client names. Mount the same folder in both at the same path: click the app in the diagram on the Media page, and Folders it needs shows the commands." },
  { says: /matched to (series|movie|artist|album|author|book) by id|manual import|unknown (series|movie|artist|album|author|book)|match is not close enough|similar album|missing tracks|unmatched tracks|unable to parse|title mismatch|was not found in the grabbed/i, title: "Import it by hand", text: "It isn't sure which title the files belong to. In Activity → Queue, press the person icon (Manual Import) on the line, check the match and import." },
  { says: /sample|no files found|no video files|eligible for import|invalid video|unsupported extension/i, title: "Look at what was downloaded", text: "There is no usable video in it: it may still be packed, or be a fake. Remove it from Activity → Queue and blocklist it, then search again." },
  { says: /upgrade|already (exists|imported)|existing file|quality (cutoff|profile)|custom format/i, title: "Remove it from the queue", text: "The library already has the same or a better file, so it won't be imported. Remove it from Activity → Queue." },
  { says: /stalled|no seed|metadata|missing.?files/i, title: "Try another release", text: "Nobody shares it at the moment. Remove it from the queue and blocklist it, then search again." },
];

function requestFix(r: MediaRequestDTO, k: Known): FixStep[] {
  const app = r.blocked || r.stage_app || r.manager || "the app";
  // The queue and the search are in Radarr / Sonarr, also when the download client is what it waits for.
  const at = k.media?.apps.find((a) => a.name === (r.manager || app));
  const open = at?.url ? { to: at.url, label: `Open ${at.name}` } : { to: href({ page: "media" }), label: "Open Media" };
  if (r.blocked) return [{ title: `Get ${r.blocked} going first`, text: `The request waits for it, and goes on by itself once ${r.blocked} answers again.`, link: { to: href({ page: "media" }), label: "Open Media" } }];
  const said = [r.reason, r.detail].filter(Boolean).join(" ");
  const steps: FixStep[] = [];
  const known = IMPORT.find((x) => x.says.test(said));
  const full = at?.device_id ? fullest(at.device_id, k.health) : undefined;
  if (full?.kind === "filesystem" && (full.used_pct ?? 0) >= 85)
    steps.push({ title: `The disk of ${app} is nearly full`, text: `${full.name} is ${Math.round(full.used_pct!)}% full, which can be the reason by itself.`, link: { to: href({ page: "health", tab: "space" }), label: "Open Disk space" } });
  // HolyArrs has other pages than Radarr and Sonarr, and says itself what it needs (decision 0153).
  if (at && isWhole(at.kind)) steps.push({ title: `Look at it in ${appName(at.name, at.kind)}`, text: "Its page there says what holds it up, and has the buttons to search again, choose another copy, or import it by hand.", link: { ...open, to: open.to.replace(/\/+$/, "") + (r.manager_path ?? "") } });
  else if (known) steps.push({ title: known.title, text: known.text, warn: known.warn, link: open });
  else if (r.stage === "searching")
    steps.push(
      { title: "See what there is", text: "Open the title and press Interactive Search. It lists every release found, and why each was turned down: often the quality profile asks for something nobody offers.", link: open },
      { title: "If the list is empty", text: "It may not be out yet, or your indexers don't have it. Check under System → Status that the indexers work, and add another one for older or rarer titles." },
    );
  else steps.push({ title: `Look at it in ${app}`, text: r.stage === "importing" || r.stage === "downloading" ? "Under Activity → Queue, hold the mouse over the coloured icon on its line: it says what it waits for." : "Its own page or log there says what it waits for.", link: open });
  return steps;
}

// --- alerts ---

/** Kinds that tell you something and need nothing done. */
export const NOTHING_TO_FIX = ["media_request_available", "exposure_gone", "ip_conflict_cleared", "wifi_roamed", "source_answers", "port_up"];

const NOTICES: Record<string, (a: AlertDTO, d: DeviceDTO | undefined) => FixStep[]> = {
  backup_missing: () => [{ title: "Put it in a backup job", text: "In Proxmox: Datacenter → Backup → Add, or edit the job and tick it. On a NAS, add it to a snapshot or replication task.", link: { to: href({ page: "backups" }), label: "Open Backups" } }],
  backup_failed: () => [
    { title: "Read why", text: "The reason is in the alert, and in full in the job's log on the machine that runs it. Most often the place it writes to is full or not reachable.", link: { to: href({ page: "backups" }), label: "Open Backups" } },
    { title: "Run it again", text: "Start the job once by hand, so you don't wait for the next night to know." },
  ],
  ip_conflict: (a) => [
    { title: "Find both devices", text: "The alert names them. Two devices with one address take turns at being unreachable.", link: { to: href({ page: "ipam" }), label: "Open IP addresses" } },
    { title: "Give one another address", text: "Change the one with a fixed address to one outside your router's DHCP range, or make a DHCP reservation for it. To see who answers now:", code: /^ip:[\da-fA-F.:]+$/.test(a.subject) && !a.subject.slice(3).includes(":") ? `for i in 1 2 3; do ping -c 1 ${a.subject.slice(3)} >/dev/null; ip neigh show ${a.subject.slice(3)}; sleep 2; done` : undefined },
  ],
  exposure_new: () => [
    { title: "Did you do this?", text: "If you opened it yourself, nothing is wrong. Exposure shows what it leads to.", link: { to: href({ page: "exposure" }), label: "Open Exposure" } },
    { title: "If not, close it", text: "Remove the port forward on your router or the name from your tunnel. If it came from UPnP, a program on your network opened it: switch UPnP off on the router." },
  ],
  login_failures: () => [
    { title: "Do you know the address?", text: "One in your own network is usually an app with an old password. Logs shows which names it tried and where.", link: { to: href({ page: "logs" }), label: "Open Logs" } },
    { title: "If it comes from outside", text: "Close that login to the internet, or put it behind a VPN. For SSH, allow keys only (PasswordAuthentication no)." },
  ],
  port_flapping: () => [
    { title: "Swap the cable", text: "A port that keeps going up and down nearly always has a worn cable or a loose plug. Try another cable first, then another port.", link: { to: href({ page: "map" }), label: "Open the map" } },
    { title: "If it goes on", text: "Look at the device at the other end: a computer that goes to sleep and wakes up, or a power supply that is failing, does the same." },
  ],
  port_down: (_, d) => [{ title: "Was something switched off?", text: "Then nothing is wrong. If not, press the plug in at both ends and look at the port's light, then try another cable.", link: d ? { to: href({ page: "device", id: d.id }), label: `Open ${d.name}` } : undefined }],
  port_speed: (_, d) => [{ title: "Is it slower than it should be?", text: "A port that falls from 1 Gbit to 100 Mbit usually has a damaged cable: swap it. A computer that sleeps also lowers its speed, and goes back up by itself.", link: d ? { to: href({ page: "device", id: d.id }), label: `Open ${d.name}` } : undefined }],
  source_failing: () => [
    { title: "Is the device on?", text: "If the device itself is off or can't be reached, bring that back first." },
    { title: "Check its access", text: "The alert says what it answered. After “401”, “403” or “unauthorized”, its password or key has changed or expired: enter the new one under Sources and press Test.", link: { to: href({ page: "sources" }), label: "Open Sources" } },
  ],
  update_available: () => [{ title: "Read what is new, then update", text: "Make a backup or a snapshot first. On Updates, How to update beside it has the steps for that very thing.", link: { to: href({ page: "updates" }), label: "Open Updates" } }],
  security_issue: () => [
    { title: "Update it", text: "The alert names the version that fixes it, when there is one. Updates has the details of the hole.", link: { to: href({ page: "updates" }), label: "Open Updates" } },
    { title: "No fix yet?", text: "Make sure it can't be reached from the internet until there is one.", link: { to: href({ page: "exposure" }), label: "Open Exposure" } },
  ],
  restore_test_due: () => [
    { title: "Bring something back", text: "One file, or one container under another number, is enough. Look whether it opens or starts. Don't overwrite what is running." },
    { title: "Write it down", text: "Under Restores you have tried, so the next reminder counts from today.", link: { to: href({ page: "backups" }), label: "Open Backups" } },
  ],
  warranty_ending: () => [{ title: "Decide before it ends", text: "Claim anything that is wrong with it now, or extend the warranty. Change the date under Assets if it is wrong.", link: { to: href({ page: "assets" }), label: "Open Assets" } }],
  config_changed: () => [{ title: "Was it you?", text: "Configs shows the exact lines that changed. If it wasn't meant, put the old values back on the device.", link: { to: href({ page: "configs" }), label: "Open Configs" } }],
  version_changed: () => [{ title: "Does it still work?", text: "An update was installed. If something broke since, read its release notes, or go back to the earlier version from a backup.", link: { to: href({ page: "updates" }), label: "Open Updates" } }],
  device_new: (_, d) => [{ title: "Do you know it?", text: "Give it a name if you do. If not, look at its maker and where it is connected, and change your Wi-Fi password if it shouldn't be there.", link: d ? { to: href({ page: "device", id: d.id }), label: `Open ${d.name}` } : undefined }],
  ip_changed: (_, d) => [{ title: "Should it keep one address?", text: "If other things reach it by its address, make a DHCP reservation for it on your router. Then correct the address wherever the old one was entered, Rackward's sources included.", link: d ? { to: href({ page: "device", id: d.id }), label: `Open ${d.name}` } : undefined }],
  link_moved: (_, d) => [{ title: "Did you move the cable?", text: "Then nothing is wrong. If not, check that it is on the port you meant: another port can have another network or speed.", link: { to: href({ page: "map", device: d?.id }), label: "Open the map" } }],
};

/** The steps for one alert. device is its incident's, for subjects that don't name one. */
export function alertFix(a: AlertDTO, k: Known, device?: string): Fix {
  const out: Fix = { key: a.subject || String(a.id), about: a.summary, steps: [] };
  const dev = (id?: string) => k.devices?.find((d) => d.id === id);
  const rest = a.subject.slice(a.subject.indexOf(":") + 1);
  const kind = a.subject.slice(0, a.subject.indexOf(":"));
  if (kind === "health") {
    const h = k.health?.find((x) => healthKey(x) === a.subject);
    if (h?.status === "ok") out.fine = h.used_pct !== undefined ? `It is fine again: ${Math.round(h.used_pct)}% used at the latest reading.` : "It is fine again at the latest reading.";
    if (h && !out.fine) out.steps = healthFix(h);
    else if (!h && k.health) out.steps = [{ title: "It is no longer there", text: "The latest reading doesn't have it: it was removed, renamed, or its source can't be read at the moment.", link: { to: href({ page: "sources" }), label: "Open Sources" } }];
    return out;
  }
  if (NOTHING_TO_FIX.includes(a.kind)) return out;
  if (a.recovered_at) return { ...out, fine: "It is working again." };
  const notice = NOTICES[a.kind];
  if (notice) return { ...out, steps: notice(a, dev(kind === "device" ? rest : device)) };
  switch (a.kind) {
    case "service_down": {
      const s = k.services?.find((x) => String(x.id) === rest);
      if (s?.check.status === "up") out.fine = "It answers again.";
      else out.steps = serviceDown(s, dev(s?.device_id ?? device), k);
      return out;
    }
    case "guest_stopped":
    case "device_down":
    case "device_gone": {
      const d = dev(kind === "device" ? rest : device);
      if (d?.status === "up" && d.present) out.fine = "It is back.";
      else out.steps = deviceDown(d, a.kind === "device_gone", k);
      return out;
    }
    case "link_down":
      out.steps = [
        { title: "Is the device at the other end on?", text: "A device that is switched off takes its link down with it. Then start that one." },
        { title: "Check the cable", text: "Press both plugs in until they click, look at the port lights, then try another cable and another port.", link: { to: href({ page: "map", device }), label: "Open the map" } },
        { title: "Check the port's settings", text: "On the switch: the port is enabled, and its PoE is on if it powers the device." },
        { title: "If you unplugged it on purpose", text: "Nothing is broken. The alert closes when the link is back." },
      ];
      return out;
    case "media_stage_down": {
      const app = k.media?.apps.find((x) => x.name === rest);
      if (app?.status === "up") return { ...out, fine: "It answers again." };
      const refused = /401|403|key|unauthor/i.test(app?.error ?? "");
      out.steps = refused
        ? [{ title: "Enter its API key again", text: `${rest} answers but refuses the key${app?.error ? ` (${tidy(app.error)})` : ""}. Copy it from the app's settings.`, link: { to: href({ page: "media", setup: true }), label: "Open Set up apps" } }]
        : serviceDown(k.services?.find((x) => x.id === app?.service_id), dev(app?.device_id ?? device), k);
      return out;
    }
    case "media_request_stuck": {
      const r = k.media?.requests.find((x) => x.key === rest);
      if (r) {
        if (r.stuck) out.steps = requestFix(r, k);
        else out.fine = r.stage === "available" ? "It is ready to watch." : "It is moving again.";
      } else if (k.media) out.fine = "It is no longer waiting.";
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
