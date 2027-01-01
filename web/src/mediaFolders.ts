// The folders a media app needs, and how to give them to it (decision 0099). Pure. What is known comes from the mounts in
// the Proxmox container configs and the folders the apps name; a command is only filled in when another container has
// that very folder. Otherwise the steps have blanks. Rackward shows them and never runs them.
import { tr } from "./i18n";
import type { MediaAppFoldersDTO, MediaFoldersDTO, MediaGuestDTO } from "./api";
import { quote, type FixStep } from "./fix";
import { appName, isDownloader, isPlayer, KINDS } from "./mediaNames";

export type What = "downloads" | "movies" | "tv" | "music" | "books";

interface Need {
  what: What;
  write: boolean;
}

const rw = (...w: What[]): Need[] => w.map((what) => ({ what, write: true }));
const ro = (...w: What[]): Need[] => w.map((what) => ({ what, write: false }));

/** What each kind of app works on. Kinds that touch no files aren't here. */
export const NEEDS: Record<string, Need[]> = {
  radarr: rw("downloads", "movies"),
  sonarr: rw("downloads", "tv"),
  lidarr: rw("downloads", "music"),
  chaptarr: rw("downloads", "books"),
  holyarrs: rw("downloads", "movies", "tv"),
  qbittorrent: rw("downloads"),
  sabnzbd: rw("downloads"),
  bazarr: rw("movies", "tv"),
  fileflows: rw("movies", "tv"),
  plex: ro("movies", "tv"),
  emby: ro("movies", "tv"),
  jellyfin: ro("movies", "tv"),
  tofa: ro("movies", "tv"),
  navidrome: ro("music"),
  audiobookshelf: ro("books"),
};

const LABEL: Record<What, string> = { downloads: tr("Downloads"), movies: tr("Movies"), tv: tr("TV shows"), music: tr("Music"), books: tr("Books") };
const EXAMPLE: Record<What, string> = { downloads: "/mnt/downloads", movies: "/mnt/movies", tv: "/mnt/tv", music: "/mnt/music", books: "/mnt/books" };
const MANAGERS = ["radarr", "sonarr", "lidarr", "chaptarr", "holyarrs"];

export type FolderState = "there" | "missing" | "readonly" | "elsewhere" | "unknown";

export interface FolderNeed extends Need {
  label: string;
  state: FolderState;
  /** Where it is inside the container, when it has it. */
  at?: string;
  /** Where the others have it. */
  path?: string;
}

/** A folder on a Proxmox host that a container has, and what is kept in it. */
interface Shared {
  source: string;
  path: string;
  folders: { source: string; path: string }[];
  guest: MediaGuestDTO;
  app: string;
}

const under = (dir: string, p: string) => p === dir || p.startsWith(dir === "/" ? "/" : dir + "/");
const trim = (p: string) => (p.length > 1 ? p.replace(/\/+$/, "") : p);
const join = (dir: string, rest: string) => trim((dir === "/" ? "" : dir) + rest);

/** The mount a path in a container is on: the longest that holds it. */
function mountOf(g: MediaGuestDTO, p: string) {
  return g.mounts.filter((m) => under(trim(m.path), p)).sort((a, b) => b.path.length - a.path.length)[0];
}

/** Where a folder of the Proxmox host is inside a container. */
function seenAt(g: MediaGuestDTO, source: string) {
  const m = g.mounts.filter((x) => under(trim(x.source), source)).sort((a, b) => b.source.length - a.source.length)[0];
  return m && { path: join(trim(m.path), source.slice(trim(m.source).length)), mount: m };
}

/** Who says where something is kept: the app that fills it first, then the ones that only read it. */
function sharedFor(d: MediaFoldersDTO, what: What): Shared[] {
  const fills = (a: MediaAppFoldersDTO) => (what === "downloads" ? isDownloader(a.kind) : MANAGERS.includes(a.kind));
  const read = (apps: MediaAppFoldersDTO[]) => {
    const out: Shared[] = [];
    for (const a of apps) {
      const g = d.guests.find((x) => x.device_id === a.device_id && x.known);
      if (!g) continue;
      for (const f of a[what].map(trim)) {
        const m = mountOf(g, f);
        if (!m?.source.startsWith("/")) continue; // on the container's own disk: no other can have it
        const folder = { source: join(trim(m.source), f.slice(trim(m.path).length)), path: f };
        const same = out.find((x) => x.source === trim(m.source));
        if (!same) out.push({ source: trim(m.source), path: trim(m.path), folders: [folder], guest: g, app: appName(a.app, a.kind) });
        else if (!same.folders.some((x) => x.source === folder.source)) same.folders.push(folder);
      }
    }
    return out;
  };
  const first = read(d.apps.filter(fills));
  const all = first.length > 0 ? first : read(d.apps.filter((a) => !fills(a)));
  if (what === "downloads") return all;
  // Some keep a second library folder inside the downloads. The library proper is elsewhere: only that one is asked for.
  const dl = sharedFor(d, "downloads").flatMap((s) => s.folders.map((f) => f.source));
  const proper = all.map((s) => ({ ...s, folders: s.folders.filter((f) => !dl.some((x) => under(x, f.source))) })).filter((s) => s.folders.length > 0);
  return proper.length > 0 ? proper : all;
}

/** Whether everything that needs to share it with this app is in the same container, where nothing has to be mounted. */
function ownDisk(d: MediaFoldersDTO, kind: string, device: string, what: What): boolean {
  if (what !== "downloads") return d.apps.some((a) => a.device_id === device && a[what].length > 0);
  const others = d.apps.filter((a) => (isDownloader(kind) ? MANAGERS.includes(a.kind) : isDownloader(a.kind)));
  return others.length > 0 && others.every((a) => a.device_id === device);
}

export interface FolderPlan {
  needs: FolderNeed[];
  steps: FixStep[];
  /** Something is known to be missing or wrong. */
  trouble: boolean;
}

const list = (w: string[]) => w.join(", ").replace(/, ([^,]+)$/, tr(" and ") + "$1");

/** What an app has and lacks, and the steps. guest: the Proxmox guest it runs on, when it is one; device: any machine. */
export function folderPlan(kind: string, guest: MediaGuestDTO | undefined, d: MediaFoldersDTO, device = guest?.device_id): FolderPlan | undefined {
  const wants = NEEDS[kind];
  if (!wants) return undefined;
  const name = KINDS[kind]?.name ?? kind;
  const lxc = guest?.kind === "lxc" && guest.known ? guest : undefined;
  const needs: FolderNeed[] = [];
  const toMount = new Map<string, { s: Shared; what: What[]; write: boolean }>();
  const steps: FixStep[] = [];

  for (const n of wants) {
    const shared = sharedFor(d, n.what);
    const need: FolderNeed = { ...n, label: LABEL[n.what], state: "unknown", path: shared[0]?.folders[0]?.path };
    needs.push(need);
    if (!lxc) {
      // Its mounts aren't seen. A folder the app itself names is there.
      if (device && ownDisk(d, kind, device, n.what)) {
        need.state = "there";
        need.path = d.apps.find((a) => a.device_id === device && a[n.what].length > 0)?.[n.what][0];
      }
      continue;
    }
    if (ownDisk(d, kind, lxc.device_id, n.what) && !shared.some((s) => s.folders.some((f) => seenAt(lxc, f.source)))) {
      need.state = "there";
      continue;
    }
    for (const s of shared) {
      const seen = s.folders.map((f) => ({ f, at: seenAt(lxc, f.source) }));
      if (seen.some((x) => !x.at)) {
        need.state = "missing";
        need.path = s.path; // the mount, not a folder in it
        const t = toMount.get(s.source);
        if (t) (t.what.push(n.what), (t.write ||= n.write));
        else toMount.set(s.source, { s, what: [n.what], write: n.write });
        continue;
      }
      const { f, at } = seen.find((x) => n.what === "downloads" && x.at!.path !== x.f.path) ?? seen[0]!;
      if (need.state === "missing") continue;
      need.at = s.folders.length > 1 ? trim(at!.mount.path) : at!.path; // several folders: what holds them
      if (n.write && at!.mount.read_only) {
        need.state = "readonly";
        if (at!.mount.key)
          steps.push({
            title: tr("Let it write to {value}", { value: LABEL[n.what] }),
            text: tr("{value} is mounted read-only, and {name} has to change files in it. In the shell of {value2}:", { value: at!.mount.path, name, value2: lxc.host || tr("the Proxmox host") }),
            code: `pct set ${lxc.id} -${at!.mount.key} ${quote(at!.mount.source)},mp=${quote(at!.mount.path)}\npct reboot ${lxc.id}`,
            warn: tr("The second line restarts the container."),
          });
      } else if (n.what === "downloads" && !isDownloader(kind) && at!.path !== f.path) {
        need.state = "elsewhere";
        need.path = f.path;
        steps.push({
          title: tr("Tell it where the downloads are"),
          text: tr("{app} calls the folder {path}, but here it is {value}. If finished downloads aren't picked up, open Settings → Download Clients → Remote Path Mappings in {name} and add one: remote path {path}, local path {value}.", { app: s.app, path: f.path, value: at!.path, name }),
        });
      } else if (need.state === "unknown") need.state = "there";
    }
  }

  const keys = guest ? freeKeys(guest) : undefined; // one count for all commands: a number used twice would replace a mount
  if (lxc && toMount.size > 0) steps.unshift(...mountSteps(lxc, name, [...toMount.values()], keys!));
  const unknown = needs.filter((n) => n.state === "unknown");
  if (unknown.length > 0) steps.push(...(guest?.kind === "lxc" ? blankContainer(guest, unknown, keys!) : machine(unknown, guest)));
  const changed = needs.filter((n) => n.state === "missing" || n.state === "unknown");
  if (changed.length > 0) steps.push(...after(kind, name, guest, changed));
  return { needs, steps, trouble: needs.some((n) => n.state === "missing" || n.state === "readonly" || n.state === "elsewhere") };
}

/** The first free mount points of a container. */
function* freeKeys(g: MediaGuestDTO): Generator<string, string> {
  for (let i = 0; ; i++) if (!g.mounts.some((m) => m.key === `mp${i}`)) yield `mp${i}`;
}

function mountSteps(g: MediaGuestDTO, name: string, all: { s: Shared; what: What[]; write: boolean }[], keys: Generator<string>): FixStep[] {
  const host = g.host || tr("the Proxmox host");
  const taken = all.filter(({ s }) => g.mounts.some((m) => trim(m.path) === s.path));
  const ok = all.filter((x) => !taken.includes(x) && !x.s.source.includes(",") && !x.s.path.includes(","));
  const out: FixStep[] = [];
  const far = ok.filter(({ s }) => s.guest.host_id !== g.host_id);
  if (far.length > 0)
    out.push({
      title: tr("See that {host} has the folder", { host }),
      text: tr("{list} runs on {list2}. This has to list the same files on {host}; if it doesn't, add the storage there first (Datacenter → Storage).", { list: list([...new Set(far.map(({ s }) => s.app))]), list2: list([...new Set(far.map(({ s }) => s.guest.host || tr("another host")))]), host }),
      code: far.map(({ s }) => `ls ${quote(s.source)}`).join("\n"),
    });
  if (ok.length > 0) {
    const whose = list([...new Set(ok.map(({ s }) => s.app))]);
    out.push({
      title: tr("Mount {list} in the container", { list: list(ok.flatMap((x) => x.what.map((w) => LABEL[w]))) }),
      text: tr("In the shell of {host}. It is the same folder at the same path as {whose} has.", { host, whose }),
      code: [...ok.map(({ s, write }) => `pct set ${g.id} -${keys.next().value} ${quote(s.source)},mp=${quote(s.path)}${write ? "" : ",ro=1"}`), `pct reboot ${g.id}`].join("\n"),
      warn: tr("The last line restarts the container{value}.", { value: g.name ? ` ${g.name}` : "" }),
    });
  }
  for (const { s, what } of taken)
    out.push({ title: tr("{path} is taken", { path: s.path }), text: tr("Another folder is mounted there. {name} needs {source} of {host} for {list}: mount it at another path, or change what is there now.", { name, source: s.source, host, list: list(what.map((w) => LABEL[w])) }) });
  return out;
}

function blankContainer(g: MediaGuestDTO, needs: FolderNeed[], keys: Generator<string>): FixStep[] {
  const host = g.host || tr("the Proxmox host");
  const what = list(needs.map((n) => n.label));
  return [
    { title: tr("Have {what} on the Proxmox host", { what }), text: tr("For a folder on a NAS: Datacenter → Storage → Add → NFS or SMB/CIFS. It then is under /mnt/pve/ on {host}. What is there now:", { host }), code: "ls /mnt/pve/" },
    {
      title: tr("Mount {what} in the container", { what }),
      text: tr("In the shell of {host}. Put your own folder where it says <folder>. Use the same path in every app.", { host }),
      code: [...needs.map((n) => `pct set ${g.id} -${g.known ? keys.next().value : "mp<free number>"} /mnt/pve/<folder>,mp=${quote(n.path ?? EXAMPLE[n.what])}${n.write ? "" : ",ro=1"}`), `pct reboot ${g.id}`].join("\n"),
      warn: tr("The last line restarts the container."),
    },
  ];
}

/** A VM or a computer of its own: what is mounted inside isn't known. */
function machine(needs: FolderNeed[], guest?: MediaGuestDTO): FixStep[] {
  const paths = needs.map((n) => n.path ?? EXAMPLE[n.what]);
  return [
    { title: tr("See what it has already"), text: tr("Rackward can't look inside {value}. On it:", { value: guest?.kind === "vm" ? tr("a VM") : tr("this machine") }), code: "findmnt -t nfs,nfs4,cifs" },
    {
      title: tr("Mount what is missing"),
      text: tr("For a folder a NAS shares over NFS, on Debian or Ubuntu. Put your NAS and its folder where it says so. Use the same path in every app."),
      code: [
        "sudo apt install nfs-common",
        `sudo mkdir -p ${paths.map(quote).join(" ")}`,
        ...needs.map((n, i) => `echo '<NAS address>:<folder on the NAS> ${paths[i]!.replace(/ /g, "\\040").replace(/'/g, "'\\''")} nfs ${n.write ? "rw" : "ro"},_netdev,nofail 0 0' | sudo tee -a /etc/fstab`),
        "sudo mount -a",
      ].join("\n"),
      warn: tr("Run each echo line once: it adds a line to /etc/fstab."),
    },
    { title: tr("If the app runs in Docker"), text: tr("Its container needs the folder too: add it as a volume with the same path on both sides, and make the container again.") },
  ];
}

/** What is left to do in the app, and the rights. */
function after(kind: string, name: string, guest: MediaGuestDTO | undefined, needs: FolderNeed[]): FixStep[] {
  const out: FixStep[] = [];
  const lib = needs.filter((n) => n.what !== "downloads");
  const paths = lib.map((n) => n.path ?? EXAMPLE[n.what]);
  if (lib.length > 0) {
    if (MANAGERS.includes(kind)) out.push({ title: tr("Choose it in {name}", { name }), text: tr("Settings → Media Management → Add Root Folder: {list}.", { list: list(paths) }) });
    else if (kind === "navidrome") out.push({ title: tr("Choose it in Navidrome"), text: tr("Set MusicFolder to {list} in its configuration file (often /etc/navidrome/navidrome.toml) and restart Navidrome.", { list: list(paths) }) });
    else if (kind === "audiobookshelf") out.push({ title: tr("Choose it in Audiobookshelf"), text: tr("Settings → Libraries: add a library, or a folder to a library, with {list}.", { list: list(paths) }) });
    else if (isPlayer(kind)) out.push({ title: tr("Choose it in {name}", { name }), text: tr("Add a library, or a folder to a library, with {list}.", { list: list(paths) }) });
  }
  const write = needs.filter((n) => n.write).map((n) => n.path ?? EXAMPLE[n.what]);
  if (write.length > 0)
    out.push({
      title: tr("Let it write there"),
      text: tr("The user {name} runs as needs write access. If it says it may not, compare the owner shown here with the one in a container where it works{value}:", { name, value: guest?.kind === "lxc" ? tr("; an owner of 65534 means the NAS has to give the rights") : "" }),
      code: `${guest?.kind === "lxc" ? `pct exec ${guest.id} -- ` : ""}ls -ldn ${write.map(quote).join(" ")}`,
    });
  return out;
}

/** The guest at an address typed into the form. */
export function guestAt(url: string, d: MediaFoldersDTO): MediaGuestDTO | undefined {
  try {
    const host = new URL(url.trim()).hostname;
    return d.guests.find((g) => g.ips.includes(host));
  } catch {
    return undefined;
  }
}

/** An app's own message that it can't see a folder. */
export const FOLDER_ISSUE = /does not appear to exist|remote path mapping|missing root folder|root folder.*(missing|not exist|not accessible)|path does not exist|not exist or is not accessible|found no (songs|books)|lost (its|their) files/i;
