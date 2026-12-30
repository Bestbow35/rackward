// "How to update" for a row of the Updates page (decision 0183): the steps for that very thing, by what it is and how it
// is installed, as far as a source says. Pure. Rackward only shows the commands; it never runs them. What can't be known
// (how an app got into its container) is said as a choice, with a way to tell.
import type { Install, UpdateItem } from "./api";
import { quote, type FixStep } from "./fix";

const first = (v?: string) => /\d+/.exec(v ?? "")?.[0];
const isId = (s?: string): s is string => /^\d+$/.test(s ?? "");
const COMPOSE = "docker compose pull\ndocker compose up -d";

/** How a system is updated: a copy of its settings first, then the update. By product, or a firmware's name. */
const systems: Record<string, (x: UpdateItem, name: string) => FixStep[]> = {
  "proxmox-ve": (_, name) => [
    { title: "Check your backups", text: "Backups shows whether every VM and container has a recent one.", link: { to: "#/backups", label: "Open Backups" } },
    { title: "Update it", text: `In Proxmox: ${name} → Updates → Refresh, then Upgrade. Or in its shell:`, code: "apt update\napt dist-upgrade", warn: "Never use plain apt upgrade on Proxmox: it can leave packages behind that belong together." },
    { title: "Restart it if there is a new kernel", text: "The upgrade says so at its end. Every VM and container on it is off meanwhile. In a cluster, do one node at a time." },
  ],
  truenas: () => [
    { title: "Update it", text: "In TrueNAS: System → Update → Install Update. It offers to save its configuration first: do that, and keep the file somewhere else.", warn: "It restarts: shares, apps and VMs on it are away for some minutes." },
    { title: "If something is wrong afterwards", text: "The version from before is still there: System → Boot, activate the earlier entry and restart." },
  ],
  openwrt: (x, name) => [
    { title: "Save its settings", text: `On ${name}'s page: System → Backup / Flash Firmware → Generate archive. Or in its shell, then copy the file to another computer:`, code: "sysupgrade -b /tmp/backup.tar.gz" },
    x.guest_kind === "lxc"
      ? { title: "Make a new container", text: "It runs in a container, which can't flash firmware. Make a second one from the new version's rootfs image, with the same network cards, restore the settings there, and switch over when it works. Keep the old one until then.", link: { to: "https://openwrt.org/docs/guide-user/virtualization/lxc", label: "OpenWrt's guide" } }
      : { title: "Update it", text: "System → Attended Sysupgrade builds an image with the packages you have installed. If the menu isn't there, install luci-app-attendedsysupgrade first. A plain image from openwrt.org works too, but then extra packages have to be installed again.", link: { to: "https://openwrt.org/docs/guide-user/installation/attended.sysupgrade", label: "OpenWrt's guide" } },
    { title: "Pick a quiet moment", text: "Your network, or whatever goes through it, is away while it restarts. Check afterwards that VPN, firewall and port forwards still work.", warn: "Don't skip a release line: go through each one in between (23.05, 24.10, 25.12). Within your line, the newest one is the smaller step." },
  ],
  routeros: () => [
    { title: "Save its settings", text: "In its terminal, then download the file under Files:", code: "/export file=before-update" },
    { title: "Update it", text: "System → Packages → Check For Updates → Download & Install. Or in its terminal:", code: "/system package update check-for-updates\n/system package update install", warn: "It restarts: everything behind it is offline for a minute or two." },
  ],
  RouterBOOT: () => [
    { title: "Update it", text: "Update RouterOS first: RouterBOOT comes with it. Then in its terminal:", code: "/system routerboard upgrade" },
    { title: "Restart it", text: "The new version counts after a restart. Everything behind it is offline meanwhile.", code: "/system reboot" },
  ],
  swos: () => [{ title: "Update it", text: "On the switch's page: System → Save Backup first, then Upgrade. It restarts, and everything behind it is offline meanwhile." }],
  edgeos: () => [
    { title: "Save its settings", text: "On the router's page: System → Back Up Config → Download." },
    { title: "Update it", text: "Download the firmware for your exact model from Ubiquiti, then System → Upgrade System Image and choose the file. It asks for a restart at the end.", link: { to: "https://ui.com/download", label: "Ubiquiti's downloads" }, warn: "The internet is away while it restarts." },
    { title: "If something is wrong afterwards", text: "The version from before is kept beside the new one. In its shell, choose it and restart:", code: "set system image default-boot\nreboot" },
  ],
  opnsense: () => [
    { title: "Save its settings", text: "System → Configuration → Backups → Download configuration." },
    { title: "Update it", text: "System → Firmware → Status → Check for updates, then Updates.", warn: "The internet is away while it restarts." },
  ],
  pfsense: () => [
    { title: "Save its settings", text: "Diagnostics → Backup & Restore → Download configuration as XML." },
    { title: "Update it", text: "System → Update.", warn: "The internet is away while it restarts." },
  ],
  fritzos: () => [{ title: "Update it", text: "On fritz.box: System → Update. Save its settings first under System → Backup.", warn: "Internet and phone are away while it restarts." }],
  linksys: () => [{ title: "Update it", text: "In the Linksys app, or on the router's page, look for the firmware update in the router's administration settings.", warn: "Wi-Fi is away while it restarts." }],
  dsm: () => [
    { title: "Save its settings", text: "Control Panel → Update & Restore → Configuration Backup." },
    { title: "Update it", text: "Control Panel → Update & Restore → DSM Update.", warn: "It restarts: shares and packages on it are away for some minutes." },
  ],
  qnap: () => [
    { title: "Save its settings", text: "Control Panel → System → Backup/Restore → Back up System Settings." },
    { title: "Update it", text: "Control Panel → System → Firmware Update → Live Update → Check for Update.", warn: "It restarts: shares, containers and VMs on it are away for some minutes." },
  ],
  unraid: () => [
    { title: "Copy the flash drive", text: "Main → Flash → Flash Backup. It holds the whole configuration." },
    { title: "Update it", text: "Tools → Update OS. Stop the array before you restart.", warn: "Shares, containers and VMs on it are away meanwhile." },
  ],
  "unifi-os": () => [{ title: "Update it", text: "In UniFi: Settings → Control Plane → Updates. Download a backup under Control Plane → Backups first.", warn: "A gateway restarts, and the internet is away for some minutes." }],
  "UniFi firmware": (_, name) => [{ title: "Update it", text: `In UniFi Network: UniFi Devices → ${name} → Update. Or everything at once under Settings → Control Plane → Updates.`, warn: "The device restarts: whatever is connected to it is offline for a few minutes." }],
};

/** Rows without a product of their own, by the name they carry (UniFi's devices, and QNAP's two systems). */
const byName: Record<string, string> = { UniFi: "UniFi firmware", QTS: "qnap", "QuTS hero": "qnap", "QNAP QTS": "qnap", "QNAP QuTS hero": "qnap" };

/** Apps with an update button or command of their own. */
const own: Record<string, string> = {
  sonarr: "In Sonarr: System → Updates → Install Latest.",
  radarr: "In Radarr: System → Updates → Install Latest.",
  lidarr: "In Lidarr: System → Updates → Install Latest.",
  prowlarr: "In Prowlarr: System → Updates → Install Latest.",
  adguard: "In AdGuard Home: the dashboard offers Update now.",
  nextcloud: "In Nextcloud: Administration settings → Overview → Open updater.",
  "home-assistant": "In Home Assistant: Settings → System → Updates. Tick the backup it offers.",
  pihole: "In the shell of the machine it runs on: pihole -up",
};

/** An image without its tag and digest, and its tag. */
function image(x: UpdateItem): { repo: string; tag: string } {
  const ref = (x.image || (x.kind === "container" ? x.version : "")).replace(/@.*$/, "");
  const m = /^(.*):([^/:]+)$/.exec(ref);
  return { repo: m?.[1] ?? ref, tag: m?.[2] ?? "" };
}
/** The image to change to, when a newer tag is known. A newer image under the same tag needs no change. */
const newer = (x: UpdateItem) => (x.kind === "container" && /^[\w.-]+$/.test(x.latest ?? "") ? x.latest : undefined);
/** A tag that names one version: nothing newer ever comes under it. */
const pinned = (tag: string) => /\d+\.\d/.test(tag);

/** What to write in a file first, when its image names a version. */
function retag(x: UpdateItem, file: string): FixStep[] {
  const { repo, tag } = image(x);
  const to = newer(x);
  if (to) return [{ title: "Change the version", text: `In ${file}, replace ${repo}${tag ? `:${tag}` : ""} by:`, code: `${repo}:${to}` }];
  if (x.kind !== "container" && pinned(tag)) return [{ title: "Change the version", text: `Its image is set to ${repo}:${tag}. In ${file}, write the tag of the new version instead, or nothing changes. The app's release notes or image page name it.` }];
  return [];
}

/** Folders inside a manager's own storage: the stack is updated there. */
const managers: [RegExp, string][] = [
  [/^\/data\/compose\//, "Portainer"],
  [/^\/etc\/komodo\//, "Komodo"],
  [/^\/app\/data\//, "the Docker manager that made it (Arcane, Dockhand…)"],
];

function compose(x: UpdateItem, i: Install): FixStep[] {
  const host = x.host_name || "its host";
  const by = managers.find(([re]) => re.test(i.dir ?? ""))?.[1];
  if (by) return [...retag(x, "the stack's compose file"), { title: "Pull and redeploy the stack", text: `The stack “${i.project}” belongs to ${by}: open it there, and pull the images and redeploy. Started by hand, it would get out of step.` }];
  const base = (i.dir ?? "").split("/").pop()!.toLowerCase().replace(/[^a-z0-9_-]/g, "").replace(/^[_-]+/, "");
  const opts = [...(i.files ?? []).map((f) => `-f ${quote(f)}`), ...(i.project && i.project !== base ? [`-p ${quote(i.project)}`] : [])];
  const dc = ["docker compose", ...opts].join(" ");
  const s = i.service ? ` ${quote(i.service)}` : "";
  const cd = i.dir ? `cd ${quote(i.dir)}\n` : "";
  return [
    ...retag(x, i.files ? i.files.join(" or ") : `the compose file in ${i.dir || "its folder"} on ${host}`),
    { title: "Get the new image and start it", text: `In the shell of ${host}. Its data stays as long as it is in volumes or folders of the host.`, code: `${cd}${dc} pull${s}\n${dc} up -d${s}`, warn: "Update the parts of an app that belong together at the same time (a server and its workers): leave the name at the end away to take the whole project." },
    { title: "Look at its log", text: "Whether it started well:", code: `${cd}${dc} logs --tail 50${s}` },
    { title: "You use Portainer, Dockge, Komodo or the like?", text: "Then do it there instead: open the stack, and pull and redeploy it." },
  ];
}

function run(x: UpdateItem): FixStep[] {
  const { repo, tag } = image(x);
  const n = quote(x.guest_id || x.device_name || "NAME");
  const to = newer(x);
  return [
    { title: "Get the new image", text: `In the shell of ${x.host_name || "its host"}:`, code: `docker pull ${quote(`${repo}${to || tag ? `:${to ?? tag}` : ""}`)}` },
    { title: "Make the container again", text: "It has no compose file, so it has to be made again with the options it has now. In Portainer: open the container → Recreate. By hand: note its volumes, ports and settings, put the old one aside, and start it again with your docker run command.", code: `docker inspect ${n}\ndocker stop ${n}\ndocker rename ${n} ${quote(`${x.guest_id || x.device_name || "NAME"}-old`)}`, warn: "Data that isn't in a volume or a folder of the host is lost with the old container." },
    { title: "When it works, remove the old one", text: "If it doesn't, remove the new one, rename the old one back and start it.", code: `docker rm ${quote(`${x.guest_id || x.device_name || "NAME"}-old`)}` },
  ];
}

function docker(x: UpdateItem): FixStep[] {
  const i = x.install;
  if (i?.by === "compose") return compose(x, i);
  if (i?.by === "run") return run(x);
  if (i?.by === "swarm") return [...retag(x, "the stack's file"), { title: "Update the service", text: "On a manager of the swarm:", code: i.service ? `docker service update --image ${quote(`${image(x).repo}:${newer(x) ?? (image(x).tag || "latest")}`)} ${quote(i.service)}` : `docker stack services ${quote(i.project ?? "")}` }];
  return [
    ...retag(x, "its compose file"),
    { title: "Get the new image", text: `In the folder with its compose file${x.host_name ? ` on ${x.host_name}` : ""}:`, code: COMPOSE },
    { title: "You use Portainer, Dockge, Komodo or the like?", text: "Do it there instead: open the stack, and pull and redeploy it. Then it still knows what runs." },
  ];
}

function kubernetes(x: UpdateItem): FixStep[] {
  const i = x.install;
  const ns = `-n ${quote(i?.namespace || "default")}`;
  const where = i?.k3s ? "On a k3s server, put sudo in front." : "Where you use kubectl:";
  if (i?.by === "k3s")
    return [
      { title: "Update k3s", text: "This is a part of k3s: it comes with it, and k3s puts back any other version. On each server, one at a time, then on the agents:", code: "curl -sfL https://get.k3s.io | sh -", warn: "Give it the same options as at the first installation (INSTALL_K3S_EXEC, K3S_URL, K3S_TOKEN), or they are gone. What is in /etc/rancher/k3s/config.yaml stays. Don't skip a minor version (1.36, 1.37, …)." },
      { title: "Already on the newest k3s?", text: "Then there is nothing to do: the next k3s brings it. Ignore → Until something newer hides this row." },
    ];
  if (i?.by === "gitops") return [{ title: "Change it in Git", text: "Argo CD or Flux keeps it as it is in your Git repository: change the image tag or chart version there. Changed in the cluster, it is put back." }];
  if (i?.by === "helm" && i.release) {
    const r = quote(i.release);
    return [
      { title: "Keep your settings", text: `It is the Helm release “${i.release}”. ${where}`, code: `helm get values ${r} ${ns} -o yaml > values.yaml\nhelm list ${ns}` },
      { title: "Update the release", text: "Write the repository and chart you installed it from for REPO/CHART. A chart sets the image itself; only a tag in your values.yaml has to be changed there.", code: `helm repo update\nhelm upgrade ${r} REPO/CHART ${ns} -f values.yaml` },
      { title: "If it doesn't work, go back", text: "To the revision before:", code: `helm rollback ${r} ${ns}` },
    ];
  }
  const w = i?.by === "kubectl" && i.workload && /^(deployment|statefulset|daemonset)\//.test(i.workload) ? quote(i.workload) : undefined;
  if (!w) return [{ title: "Change its version", text: "Write the new image tag where the workload is defined (its manifest, its operator's resource or your Git repository) and apply it." }];
  const { repo, tag } = image(x);
  const to = newer(x);
  const check: FixStep = { title: "Wait until it runs", text: "If it doesn't come up, the second command goes back to the version before.", code: `kubectl rollout status ${ns} ${w}\nkubectl rollout undo ${ns} ${w}` };
  if (!to && x.kind !== "container" && pinned(tag))
    return [{ title: "Change the version", text: `Its image is set to ${repo}:${tag}. Write the tag of the new version in its manifest and apply it, or change it here. ${where}`, code: `kubectl set image ${ns} ${w} ${quote(i?.container || "CONTAINER")}=${repo}:NEW_TAG` }, check];
  if (to)
    return [
      { title: "Change the version", text: `Best in its manifest, then kubectl apply. Or straight in the cluster. ${where}`, code: `kubectl set image ${ns} ${w} ${quote(i?.container || "CONTAINER")}=${quote(`${repo}:${to}`)}`, warn: "Write it in the manifest too, or the next apply brings the old version back." },
      check,
    ];
  return [
    { title: "Restart it with the new image", text: `Its tag${tag ? ` “${tag}”` : ""} stays, only the image behind it is newer. ${where}`, code: `kubectl rollout restart ${ns} ${w}`, warn: tag && tag !== "latest" ? "This only gets the new image when the manifest has imagePullPolicy: Always. Without it, the node keeps the one it has." : undefined },
    check,
  ];
}

/** An app, or a container: by where it runs. */
function app(x: UpdateItem, name: string): FixStep[] {
  const pve = x.host_os === "Proxmox VE" && isId(x.guest_id);
  const ct = pve && x.guest_kind === "lxc";
  const vm = pve && x.guest_kind === "vm";
  const self = x.product ? own[x.product] : undefined;
  if (x.host_os === "Kubernetes") return kubernetes(x);
  if (x.host_os === "Unraid" && x.guest_kind === "container")
    return [{ title: "Update it", text: `In Unraid: Docker → Check for Updates, then “apply update” beside ${name}.` }];
  if (x.host_os === "TrueNAS" && x.guest_kind === "app")
    return [
      { title: "Update it", text: `In TrueNAS: Apps → ${name} → Update.` },
      { title: "If it doesn't work afterwards", text: "Apps → the app → Roll Back goes to the version before, and can bring its data back with it." },
    ];
  if (x.host_os === "DSM" && x.guest_kind === "app") return [{ title: "Update it", text: `In DSM: Package Center → ${name} → Update.` }];
  if (x.host_os === "DSM" && x.guest_kind === "container") return [{ title: "Update it", text: `In DSM: Container Manager → Image → select its image → Update, where it says that one is available. Made as a project: Project → select it → Action → Build, after changing the version in its compose file.` }];
  if (x.guest_kind === "container" || x.kind === "container") return docker(x);

  const steps: FixStep[] = [];
  if (ct || vm) {
    const tool = ct ? "pct" : "qm";
    steps.push({ title: "Make a snapshot", text: `In Proxmox: ${x.guest_id} (${name}) → Snapshots → Take Snapshot. Or in the shell of ${x.host_name || "its node"}:`, code: `${tool} snapshot ${x.guest_id} before-update`, warn: "If it says snapshots aren't available, its storage or a mounted folder doesn't allow them: make a backup under Backup → Backup now." });
  } else steps.push({ title: "Make a backup", text: `Of ${x.device_name || "the machine"}, or at least of the app's data.` });
  const script = ct && x.install?.by === "script";
  if (ct)
    steps.push({ title: script ? "Update it" : "Made with a Proxmox helper script?", text: `${script ? "A Proxmox helper script made this container, and left a command in it" : "Then the container has a command"} that updates it. In the shell of ${x.host_name || "its node"}, go into the container and start it:`, code: `pct enter ${x.guest_id}\nupdate`, warn: "It can stay on an older big version on purpose, until the new one has been tried." });
  if (self) steps.push({ title: ct ? "No update command there?" : "Update it", text: ct ? `Then try the app itself. ${self}` : self });
  if (!script) steps.push({ title: "Runs in Docker?", text: `In the folder with its compose file${x.device_name ? ` on ${x.device_name}` : ""}:`, code: COMPOSE });
  if (!script) steps.push({ title: "Installed another way?", text: "Update it the way it was installed: with the system's packages (on Debian and Ubuntu: apt update, then apt upgrade), or as the app's own guide says." });
  if (ct || vm)
    steps.push({ title: "When it works, remove the snapshot", text: "It grows with everything that changes. If it doesn't work, go back to it with rollback instead of delsnapshot.", code: `${ct ? "pct" : "qm"} delsnapshot ${x.guest_id} before-update` });
  return steps;
}

/** The steps to update it, [] when nothing is known to need updating. */
export function updateSteps(x: UpdateItem): FixStep[] {
  const cves = (x.cves?.length ?? 0) > 0;
  if (x.status !== "outdated" && !cves) return [];
  const name = x.device_name || x.name;
  const from = first(x.version);
  const to = first(x.latest);
  const big = x.kind !== "container" && from && to && from !== to;
  const steps: FixStep[] = [];
  if (x.url || big)
    steps.push({
      title: "Read what is new",
      text: big ? `From ${from} to ${to} is a big step: look for “breaking changes” in the release notes, and for what has to be done before.` : "The release notes say when something has to be done by hand.",
      link: x.url ? { to: x.url, label: "Release notes" } : undefined,
    });
  const how = systems[x.product ?? ""] ?? (x.kind === "app" || x.kind === "media" ? undefined : systems[byName[x.name] ?? x.name]);
  if (how) return [...steps, ...how(x, name)];
  if (x.kind === "os" && x.packages) return [...steps, { title: "Install the waiting packages", text: `In the shell of ${name}, on Debian, Ubuntu and their relatives:`, code: "sudo apt update\nsudo apt upgrade" }];
  if (x.kind === "os" || x.kind === "firmware") return [...steps, { title: "Update it", text: `On ${name}'s own page or app, usually under System, Administration or Firmware. Save its settings first.`, warn: "It probably restarts." }];
  return [...steps, ...app(x, name)];
}
