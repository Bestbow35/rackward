// "How to update" for a row of the Updates page (decision 0183): the steps for that very thing, by what it is and how it
// is installed, as far as a source says. Pure. Rackward only shows the commands; it never runs them. What can't be known
// (how an app got into its container) is said as a choice, with a way to tell.
import { t } from "./i18n";
import type { Install, UpdateItem } from "./api";
import { quote, type FixStep } from "./fix";

const first = (v?: string) => /\d+/.exec(v ?? "")?.[0];
const isId = (s?: string): s is string => /^\d+$/.test(s ?? "");
const COMPOSE = "docker compose pull\ndocker compose up -d";

/** How a system is updated: a copy of its settings first, then the update. By product, or a firmware's name. */
const systems: Record<string, (x: UpdateItem, name: string) => FixStep[]> = {
  "proxmox-ve": (_, name) => [
    { title: t("Check your backups"), text: t("Backups shows whether every VM and container has a recent one."), link: { to: "#/backups", label: t("Open Backups") } },
    { title: t("Update it"), text: t("In Proxmox: {name} → Updates → Refresh, then Upgrade. Or in its shell:", { name }), code: "apt update\napt dist-upgrade", warn: t("Never use plain apt upgrade on Proxmox: it can leave packages behind that belong together.") },
    { title: t("Restart it if there is a new kernel"), text: t("The upgrade says so at its end. Every VM and container on it is off meanwhile. In a cluster, do one node at a time.") },
  ],
  truenas: () => [
    { title: t("Update it"), text: t("In TrueNAS: System → Update → Install Update. It offers to save its configuration first: do that, and keep the file somewhere else."), warn: t("It restarts: shares, apps and VMs on it are away for some minutes.") },
    { title: t("If something is wrong afterwards"), text: t("The version from before is still there: System → Boot, activate the earlier entry and restart.") },
  ],
  openwrt: (x, name) => [
    { title: t("Save its settings"), text: t("On {name}'s page: System → Backup / Flash Firmware → Generate archive. Or in its shell, then copy the file to another computer:", { name }), code: "sysupgrade -b /tmp/backup.tar.gz" },
    x.guest_kind === "lxc"
      ? { title: t("Make a new container"), text: t("It runs in a container, which can't flash firmware. Make a second one from the new version's rootfs image, with the same network cards, restore the settings there, and switch over when it works. Keep the old one until then."), link: { to: "https://openwrt.org/docs/guide-user/virtualization/lxc", label: t("OpenWrt's guide") } }
      : { title: t("Update it"), text: t("System → Attended Sysupgrade builds an image with the packages you have installed. If the menu isn't there, install luci-app-attendedsysupgrade first. A plain image from openwrt.org works too, but then extra packages have to be installed again."), link: { to: "https://openwrt.org/docs/guide-user/installation/attended.sysupgrade", label: t("OpenWrt's guide") } },
    { title: t("Pick a quiet moment"), text: t("Your network, or whatever goes through it, is away while it restarts. Check afterwards that VPN, firewall and port forwards still work."), warn: t("Don't skip a release line: go through each one in between (23.05, 24.10, 25.12). Within your line, the newest one is the smaller step.") },
  ],
  routeros: () => [
    { title: t("Save its settings"), text: t("In its terminal, then download the file under Files:"), code: "/export file=before-update" },
    { title: t("Update it"), text: t("System → Packages → Check For Updates → Download & Install. Or in its terminal:"), code: "/system package update check-for-updates\n/system package update install", warn: t("It restarts: everything behind it is offline for a minute or two.") },
  ],
  RouterBOOT: () => [
    { title: t("Update it"), text: t("Update RouterOS first: RouterBOOT comes with it. Then in its terminal:"), code: "/system routerboard upgrade" },
    { title: t("Restart it"), text: t("The new version counts after a restart. Everything behind it is offline meanwhile."), code: "/system reboot" },
  ],
  swos: () => [{ title: t("Update it"), text: t("On the switch's page: System → Save Backup first, then Upgrade. It restarts, and everything behind it is offline meanwhile.") }],
  edgeos: () => [
    { title: t("Save its settings"), text: t("On the router's page: System → Back Up Config → Download.") },
    { title: t("Update it"), text: t("Download the firmware for your exact model from Ubiquiti, then System → Upgrade System Image and choose the file. It asks for a restart at the end."), link: { to: "https://ui.com/download", label: t("Ubiquiti's downloads") }, warn: t("The internet is away while it restarts.") },
    { title: t("If something is wrong afterwards"), text: t("The version from before is kept beside the new one. In its shell, choose it and restart:"), code: "set system image default-boot\nreboot" },
  ],
  opnsense: () => [
    { title: t("Save its settings"), text: t("System → Configuration → Backups → Download configuration.") },
    { title: t("Update it"), text: t("System → Firmware → Status → Check for updates, then Updates."), warn: t("The internet is away while it restarts.") },
  ],
  pfsense: () => [
    { title: t("Save its settings"), text: t("Diagnostics → Backup & Restore → Download configuration as XML.") },
    { title: t("Update it"), text: t("System → Update."), warn: t("The internet is away while it restarts.") },
  ],
  fritzos: () => [{ title: t("Update it"), text: t("On fritz.box: System → Update. Save its settings first under System → Backup."), warn: t("Internet and phone are away while it restarts.") }],
  linksys: () => [{ title: t("Update it"), text: t("In the Linksys app, or on the router's page, look for the firmware update in the router's administration settings."), warn: t("Wi-Fi is away while it restarts.") }],
  dsm: () => [
    { title: t("Save its settings"), text: t("Control Panel → Update & Restore → Configuration Backup.") },
    { title: t("Update it"), text: t("Control Panel → Update & Restore → DSM Update."), warn: t("It restarts: shares and packages on it are away for some minutes.") },
  ],
  qnap: () => [
    { title: t("Save its settings"), text: t("Control Panel → System → Backup/Restore → Back up System Settings.") },
    { title: t("Update it"), text: t("Control Panel → System → Firmware Update → Live Update → Check for Update."), warn: t("It restarts: shares, containers and VMs on it are away for some minutes.") },
  ],
  unraid: () => [
    { title: t("Copy the flash drive"), text: t("Main → Flash → Flash Backup. It holds the whole configuration.") },
    { title: t("Update it"), text: t("Tools → Update OS. Stop the array before you restart."), warn: t("Shares, containers and VMs on it are away meanwhile.") },
  ],
  "unifi-os": () => [{ title: t("Update it"), text: t("In UniFi: Settings → Control Plane → Updates. Download a backup under Control Plane → Backups first."), warn: t("A gateway restarts, and the internet is away for some minutes.") }],
  "UniFi firmware": (_, name) => [{ title: t("Update it"), text: t("In UniFi Network: UniFi Devices → {name} → Update. Or everything at once under Settings → Control Plane → Updates.", { name }), warn: t("The device restarts: whatever is connected to it is offline for a few minutes.") }],
};

/** Rows without a product of their own, by the name they carry (UniFi's devices, and QNAP's two systems). */
const byName: Record<string, string> = { UniFi: "UniFi firmware", QTS: "qnap", "QuTS hero": "qnap", "QNAP QTS": "qnap", "QNAP QuTS hero": "qnap" };

/** Apps with an update button or command of their own. */
const own: Record<string, string> = {
  sonarr: t("In Sonarr: System → Updates → Install Latest."),
  radarr: t("In Radarr: System → Updates → Install Latest."),
  lidarr: t("In Lidarr: System → Updates → Install Latest."),
  prowlarr: t("In Prowlarr: System → Updates → Install Latest."),
  adguard: t("In AdGuard Home: the dashboard offers Update now."),
  nextcloud: t("In Nextcloud: Administration settings → Overview → Open updater."),
  "home-assistant": t("In Home Assistant: Settings → System → Updates. Tick the backup it offers."),
  pihole: t("In the shell of the machine it runs on: pihole -up"),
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
  if (to) return [{ title: t("Change the version"), text: t("In {file}, replace {image} by:", { file, image: tag ? `${repo}:${tag}` : repo }), code: `${repo}:${to}` }];
  if (x.kind !== "container" && pinned(tag)) return [{ title: t("Change the version"), text: t("Its image is set to {repo}:{tag}. In {file}, write the tag of the new version instead, or nothing changes. The app's release notes or image page name it.", { repo, tag, file }) }];
  return [];
}

/** Folders inside a manager's own storage: the stack is updated there. */
const managers: [RegExp, string][] = [
  [/^\/data\/compose\//, "Portainer"],
  [/^\/etc\/komodo\//, "Komodo"],
  [/^\/app\/data\//, t("the Docker manager that made it (Arcane, Dockhand…)")],
];

function compose(x: UpdateItem, i: Install): FixStep[] {
  const host = x.host_name || t("its host");
  const by = managers.find(([re]) => re.test(i.dir ?? ""))?.[1];
  if (by) return [...retag(x, t("the stack's compose file")), { title: t("Pull and redeploy the stack"), text: t("The stack “{project}” belongs to {by}: open it there, and pull the images and redeploy. Started by hand, it would get out of step.", { project: i.project ?? "", by }) }];
  const base = (i.dir ?? "").split("/").pop()!.toLowerCase().replace(/[^a-z0-9_-]/g, "").replace(/^[_-]+/, "");
  const opts = [...(i.files ?? []).map((f) => `-f ${quote(f)}`), ...(i.project && i.project !== base ? [`-p ${quote(i.project)}`] : [])];
  const dc = ["docker compose", ...opts].join(" ");
  const s = i.service ? ` ${quote(i.service)}` : "";
  const cd = i.dir ? `cd ${quote(i.dir)}\n` : "";
  return [
    ...retag(x, i.files ? i.files.join(" " + t("or") + " ") : t("the compose file in {folder} on {host}", { folder: i.dir || t("its folder"), host })),
    { title: t("Get the new image and start it"), text: t("In the shell of {host}. Its data stays as long as it is in volumes or folders of the host.", { host }), code: `${cd}${dc} pull${s}\n${dc} up -d${s}`, warn: t("Update the parts of an app that belong together at the same time (a server and its workers): leave the name at the end away to take the whole project.") },
    { title: t("Look at its log"), text: t("Whether it started well:"), code: `${cd}${dc} logs --tail 50${s}` },
    { title: t("You use Portainer, Dockge, Komodo or the like?"), text: t("Then do it there instead: open the stack, and pull and redeploy it.") },
  ];
}

function run(x: UpdateItem): FixStep[] {
  const { repo, tag } = image(x);
  const n = quote(x.guest_id || x.device_name || "NAME");
  const to = newer(x);
  return [
    { title: t("Get the new image"), text: t("In the shell of {host}:", { host: x.host_name || t("its host") }), code: `docker pull ${quote(`${repo}${to || tag ? `:${to ?? tag}` : ""}`)}` },
    { title: t("Make the container again"), text: t("It has no compose file, so it has to be made again with the options it has now. In Portainer: open the container → Recreate. By hand: note its volumes, ports and settings, put the old one aside, and start it again with your docker run command."), code: `docker inspect ${n}\ndocker stop ${n}\ndocker rename ${n} ${quote(`${x.guest_id || x.device_name || "NAME"}-old`)}`, warn: t("Data that isn't in a volume or a folder of the host is lost with the old container.") },
    { title: t("When it works, remove the old one"), text: t("If it doesn't, remove the new one, rename the old one back and start it."), code: `docker rm ${quote(`${x.guest_id || x.device_name || "NAME"}-old`)}` },
  ];
}

function docker(x: UpdateItem): FixStep[] {
  const i = x.install;
  if (i?.by === "compose") return compose(x, i);
  if (i?.by === "run") return run(x);
  if (i?.by === "swarm") return [...retag(x, t("the stack's file")), { title: t("Update the service"), text: t("On a manager of the swarm:"), code: i.service ? `docker service update --image ${quote(`${image(x).repo}:${newer(x) ?? (image(x).tag || "latest")}`)} ${quote(i.service)}` : `docker stack services ${quote(i.project ?? "")}` }];
  return [
    ...retag(x, t("its compose file")),
    { title: t("Get the new image"), text: x.host_name ? t("In the folder with its compose file on {host}:", { host: x.host_name }) : t("In the folder with its compose file:"), code: COMPOSE },
    { title: t("You use Portainer, Dockge, Komodo or the like?"), text: t("Do it there instead: open the stack, and pull and redeploy it. Then it still knows what runs.") },
  ];
}

function kubernetes(x: UpdateItem): FixStep[] {
  const i = x.install;
  const ns = `-n ${quote(i?.namespace || "default")}`;
  const where = i?.k3s ? t("On a k3s server, put sudo in front.") : t("Where you use kubectl:");
  if (i?.by === "k3s")
    return [
      { title: t("Update k3s"), text: t("This is a part of k3s: it comes with it, and k3s puts back any other version. On each server, one at a time, then on the agents:"), code: "curl -sfL https://get.k3s.io | sh -", warn: t("Give it the same options as at the first installation (INSTALL_K3S_EXEC, K3S_URL, K3S_TOKEN), or they are gone. What is in /etc/rancher/k3s/config.yaml stays. Don't skip a minor version (1.36, 1.37, …).") },
      { title: t("Already on the newest k3s?"), text: t("Then there is nothing to do: the next k3s brings it. Ignore → Until something newer hides this row.") },
    ];
  if (i?.by === "gitops") return [{ title: t("Change it in Git"), text: t("Argo CD or Flux keeps it as it is in your Git repository: change the image tag or chart version there. Changed in the cluster, it is put back.") }];
  if (i?.by === "helm" && i.release) {
    const r = quote(i.release);
    return [
      { title: t("Keep your settings"), text: t("It is the Helm release “{release}”. {where}", { release: i.release, where }), code: `helm get values ${r} ${ns} -o yaml > values.yaml\nhelm list ${ns}` },
      { title: t("Update the release"), text: t("Write the repository and chart you installed it from for REPO/CHART. A chart sets the image itself; only a tag in your values.yaml has to be changed there."), code: `helm repo update\nhelm upgrade ${r} REPO/CHART ${ns} -f values.yaml` },
      { title: t("If it doesn't work, go back"), text: t("To the revision before:"), code: `helm rollback ${r} ${ns}` },
    ];
  }
  const w = i?.by === "kubectl" && i.workload && /^(deployment|statefulset|daemonset)\//.test(i.workload) ? quote(i.workload) : undefined;
  if (!w) return [{ title: t("Change its version"), text: t("Write the new image tag where the workload is defined (its manifest, its operator's resource or your Git repository) and apply it.") }];
  const { repo, tag } = image(x);
  const to = newer(x);
  const check: FixStep = { title: t("Wait until it runs"), text: t("If it doesn't come up, the second command goes back to the version before."), code: `kubectl rollout status ${ns} ${w}\nkubectl rollout undo ${ns} ${w}` };
  if (!to && x.kind !== "container" && pinned(tag))
    return [{ title: t("Change the version"), text: t("Its image is set to {repo}:{tag}. Write the tag of the new version in its manifest and apply it, or change it here. {where}", { repo, tag, where }), code: `kubectl set image ${ns} ${w} ${quote(i?.container || "CONTAINER")}=${repo}:NEW_TAG` }, check];
  if (to)
    return [
      { title: t("Change the version"), text: t("Best in its manifest, then kubectl apply. Or straight in the cluster. {where}", { where }), code: `kubectl set image ${ns} ${w} ${quote(i?.container || "CONTAINER")}=${quote(`${repo}:${to}`)}`, warn: t("Write it in the manifest too, or the next apply brings the old version back.") },
      check,
    ];
  return [
    { title: t("Restart it with the new image"), text: t("Its tag{tag} stays, only the image behind it is newer. {where}", { tag: tag ? ` “${tag}”` : "", where }), code: `kubectl rollout restart ${ns} ${w}`, warn: tag && tag !== "latest" ? t("This only gets the new image when the manifest has imagePullPolicy: Always. Without it, the node keeps the one it has.") : undefined },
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
    return [{ title: t("Update it"), text: t("In Unraid: Docker → Check for Updates, then “apply update” beside {name}.", { name }) }];
  if (x.host_os === "TrueNAS" && x.guest_kind === "app")
    return [
      { title: t("Update it"), text: t("In TrueNAS: Apps → {name} → Update.", { name }) },
      { title: t("If it doesn't work afterwards"), text: t("Apps → the app → Roll Back goes to the version before, and can bring its data back with it.") },
    ];
  if (x.host_os === "DSM" && x.guest_kind === "app") return [{ title: t("Update it"), text: t("In DSM: Package Center → {name} → Update.", { name }) }];
  if (x.host_os === "DSM" && x.guest_kind === "container") return [{ title: t("Update it"), text: t("In DSM: Container Manager → Image → select its image → Update, where it says that one is available. Made as a project: Project → select it → Action → Build, after changing the version in its compose file.") }];
  if (x.guest_kind === "container" || x.kind === "container") return docker(x);

  const steps: FixStep[] = [];
  if (ct || vm) {
    const tool = ct ? "pct" : "qm";
    steps.push({ title: t("Make a snapshot"), text: t("In Proxmox: {id} ({name}) → Snapshots → Take Snapshot. Or in the shell of {host}:", { id: x.guest_id ?? "", name, host: x.host_name || t("its node") }), code: `${tool} snapshot ${x.guest_id} before-update`, warn: t("If it says snapshots aren't available, its storage or a mounted folder doesn't allow them: make a backup under Backup → Backup now.") });
  } else steps.push({ title: t("Make a backup"), text: t("Of {device}, or at least of the app's data.", { device: x.device_name || t("the machine") }) });
  const script = ct && x.install?.by === "script";
  if (ct)
    steps.push({ title: script ? t("Update it") : t("Made with a Proxmox helper script?"), text: script
      ? t("A Proxmox helper script made this container, and left a command in it that updates it. In the shell of {host}, go into the container and start it:", { host: x.host_name || t("its node") })
      : t("Then the container has a command that updates it. In the shell of {host}, go into the container and start it:", { host: x.host_name || t("its node") }), code: `pct enter ${x.guest_id}\nupdate`, warn: t("It can stay on an older big version on purpose, until the new one has been tried.") });
  if (self) steps.push({ title: ct ? t("No update command there?") : t("Update it"), text: ct ? t("Then try the app itself. {steps}", { steps: self }) : self });
  if (!script) steps.push({ title: t("Runs in Docker?"), text: x.device_name ? t("In the folder with its compose file on {host}:", { host: x.device_name }) : t("In the folder with its compose file:"), code: COMPOSE });
  if (!script) steps.push({ title: t("Installed another way?"), text: t("Update it the way it was installed: with the system's packages (on Debian and Ubuntu: apt update, then apt upgrade), or as the app's own guide says.") });
  if (ct || vm)
    steps.push({ title: t("When it works, remove the snapshot"), text: t("It grows with everything that changes. If it doesn't work, go back to it with rollback instead of delsnapshot."), code: `${ct ? "pct" : "qm"} delsnapshot ${x.guest_id} before-update` });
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
      title: t("Read what is new"),
      text: big ? t("From {from} to {to} is a big step: look for “breaking changes” in the release notes, and for what has to be done before.", { from, to }) : t("The release notes say when something has to be done by hand."),
      link: x.url ? { to: x.url, label: t("Release notes") } : undefined,
    });
  const how = systems[x.product ?? ""] ?? (x.kind === "app" || x.kind === "media" ? undefined : systems[byName[x.name] ?? x.name]);
  if (how) return [...steps, ...how(x, name)];
  if (x.kind === "os" && x.packages) return [...steps, { title: t("Install the waiting packages"), text: t("In the shell of {name}, on Debian, Ubuntu and their relatives:", { name }), code: "sudo apt update\nsudo apt upgrade" }];
  if (x.kind === "os" || x.kind === "firmware") return [...steps, { title: t("Update it"), text: t("On {name}'s own page or app, usually under System, Administration or Firmware. Save its settings first.", { name }), warn: t("It probably restarts.") }];
  // An application of a UniFi console (decision 0210): the console updates it.
  if (x.kind === "app" && x.from === "device" && x.name.startsWith("UniFi "))
    return [...steps, { title: t("Update it"), text: t("In UniFi on {name}: Settings → Control Plane → Updates, then Update beside {app}. Download a backup under Control Plane → Backups first.", { name, app: x.name.slice(6) }), warn: t("The app is away for some minutes. Your network keeps running.") }];
  return [...steps, ...app(x, name)];
}
