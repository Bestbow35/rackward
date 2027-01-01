// What the Media page calls things (decision 0087): one name per app and per stage, on every view.
import { dateLocale, language, tr, tn } from "./i18n";
import type { MediaAppDTO, MediaScanDTO } from "./api";

/** Each kind of app: its name, its colour and a short mark for when Home has no icon for it. */
export const KINDS: Record<string, { name: string; color: string; mark: string }> = {
  seerr: { name: "Seerr", color: "#a78bfa", mark: "Se" },
  radarr: { name: "Radarr", color: "#f5b544", mark: "Ra" },
  sonarr: { name: "Sonarr", color: "#38bdf8", mark: "So" },
  lidarr: { name: "Lidarr", color: "#00a65b", mark: "Li" },
  navidrome: { name: "Navidrome", color: "#0084ff", mark: "Nv" },
  chaptarr: { name: "Chaptarr", color: "#e11d48", mark: "Ch" },
  audiobookshelf: { name: "Audiobookshelf", color: "#b08440", mark: "AB" },
  prowlarr: { name: "Prowlarr", color: "#f06a2c", mark: "Pr" },
  flaresolverr: { name: "FlareSolverr", color: "#a78bfa", mark: "FS" },
  qbittorrent: { name: "qBittorrent", color: "#3b82f6", mark: "qB" },
  sabnzbd: { name: "SABnzbd", color: "#facc15", mark: "SB" },
  bazarr: { name: "Bazarr", color: "#c026d3", mark: "Bz" },
  fileflows: { name: "FileFlows", color: "#22c55e", mark: "FF" },
  plex: { name: "Plex", color: "#e5a00d", mark: "Px" },
  emby: { name: "Emby", color: "#52b54b", mark: "Em" },
  jellyfin: { name: "Jellyfin", color: "#aa5cc3", mark: "Jf" },
  tofa: { name: "Tofa", color: "#14b8a6", mark: "Tf" },
  holyarrs: { name: "HolyArrs", color: "#d4a72c", mark: "HA" },
  custom: { name: tr("Custom app"), color: "#8b93f8", mark: "→" },
};

/** What a custom app's card shows for an icon: the first letters of its name ("Discord bot" is DB). */
export function initials(name: string): string {
  const words = name.split(/[\s_.-]+/).filter(Boolean);
  const two = words.length > 1 ? words[0]!.charAt(0) + words[1]!.charAt(0) : (words[0] ?? "").slice(0, 2);
  return two.toUpperCase();
}

/** The apps that download: torrents, Usenet (decision 0092). */
export const DOWNLOADERS = ["qbittorrent", "sabnzbd"];
export const isDownloader = (kind: string) => DOWNLOADERS.includes(kind);

/** What downloads a request: the client it is at, else the one set up, else "the download client". */
export function downloaderName(apps: Pick<MediaAppDTO, "name" | "kind">[], app?: string): string {
  const all = apps.filter((a) => isDownloader(a.kind));
  const one = all.find((a) => a.name === app) ?? (all.length === 1 ? all[0] : undefined);
  return one ? appName(one.name, one.kind) : tr("the download client");
}

/** Download speeds as the apps write them ("1.5 MiB/s"), added up. */
export function sumSpeeds(all: string[]): string {
  const units = ["B/s", "KiB/s", "MiB/s"];
  const total = all.reduce((n, s) => {
    const [v, u] = s.split(" ");
    return n + (Number(v) || 0) * 1024 ** Math.max(0, units.indexOf(u ?? ""));
  }, 0);
  return total >= 1024 ** 2 ? `${(total / 1024 ** 2).toFixed(1)} MiB/s` : total >= 1024 ? `${(total / 1024).toFixed(0)} KiB/s` : `${total.toFixed(0)} B/s`;
}

/** The apps that play the library, the last step of the route (decision 0089). */
export const PLAYERS = ["plex", "emby", "jellyfin", "tofa"];
export const isPlayer = (kind: string) => PLAYERS.includes(kind);

/** One app that people ask in, and that finds what they ask for, has it downloaded, and keeps the library (decision 0153). */
export const isWhole = (kind: string) => kind === "holyarrs";

/** The apps people ask for titles in: Seerr, HolyArrs, and a media server that takes requests itself (decision 0127). */
export const takesRequests = (a: Pick<MediaAppDTO, "kind" | "takes_requests">) => a.kind === "seerr" || !!a.takes_requests;

/** What the media server is called: "Jellyfin", "Plex and Jellyfin", or "the media server" when none is set up. With
 * app, the server a request is at, only that one. */
export function serverName(apps: Pick<MediaAppDTO, "name" | "kind">[], app?: string): string {
  const all = apps.filter((a) => isPlayer(a.kind));
  const one = all.filter((a) => a.name === app);
  const names = [...new Set((one.length ? one : all).map((a) => KINDS[a.kind]!.name))];
  return names.join(tr(" and ")) || tr("the media server");
}

/** An app's name as shown: "radarr" and "radarr-2", the names setup proposes, as Radarr writes itself; any other as given. */
export function appName(name: string, kind: string): string {
  const k = KINDS[kind];
  const m = k && new RegExp(`^${kind}(?:-(\\d+))?$`, "i").exec(name);
  return m ? k.name + (m[1] ? ` ${m[1]}` : "") : name;
}

/** appName for the name alone, looked up in the apps. */
export function nameIn(apps: Pick<MediaAppDTO, "name" | "kind">[], name: string): string {
  const a = apps.find((x) => x.name === name);
  return a ? appName(a.name, a.kind) : name;
}

/** The first letter as a capital: what an app says, as a sentence. */
export const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** Counts used in the diagram and the library. Keep the whole phrase for each unit. */
export function plural(n: number, unit: "app" | "queue error" | "problem" | "indexer" | "error" | "movie" | "show" | "artist" | "author" | "song" | "book" | "podcast" | "album" | "episode" | "track" | "download" | "torrent" | "day") {
  const vars = { n: n.toLocaleString(language) };
  switch (unit) {
    case "app": return tn(n, "{n} app", "{n} apps", vars);
    case "queue error": return tn(n, "{n} queue error", "{n} queue errors", vars);
    case "problem": return tn(n, "{n} problem", "{n} problems", vars);
    case "indexer": return tn(n, "{n} indexer", "{n} indexers", vars);
    case "error": return tn(n, "{n} error", "{n} errors", vars);
    case "movie": return tn(n, "{n} movie", "{n} movies", vars);
    case "show": return tn(n, "{n} show", "{n} shows", vars);
    case "artist": return tn(n, "{n} artist", "{n} artists", vars);
    case "author": return tn(n, "{n} author", "{n} authors", vars);
    case "song": return tn(n, "{n} song", "{n} songs", vars);
    case "book": return tn(n, "{n} book", "{n} books", vars);
    case "podcast": return tn(n, "{n} podcast", "{n} podcasts", vars);
    case "album": return tn(n, "{n} album", "{n} albums", vars);
    case "episode": return tn(n, "{n} episode", "{n} episodes", vars);
    case "track": return tn(n, "{n} track", "{n} tracks", vars);
    case "download": return tn(n, "{n} download", "{n} downloads", vars);
    case "torrent": return tn(n, "{n} torrent", "{n} torrents", vars);
    case "day": return tn(n, "{n} day", "{n} days", vars);
  }
}

/** Bytes in the binary units the apps and the NAS use. */
export function bytes(n: number): string {
  if (!(n > 0)) return "0 B";
  const u = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) (n /= 1024), i++;
  return `${n >= 100 || i === 0 ? n.toFixed(0) : n.toFixed(1)} ${u[i]}`;
}

/** A day as a date reads in a line of text: "Oct 16", with the year when it isn't this one. */
export function day(iso: string, now: number): string {
  const d = new Date(iso);
  if (!Number.isFinite(d.getTime())) return "";
  const year = d.getFullYear() === new Date(now).getFullYear() ? undefined : ("numeric" as const);
  return d.toLocaleDateString(dateLocale, { month: "short", day: "numeric", year });
}

/** "11 days", "3 h", "<1 min": how long ago something began. */
export function ago(fromIso: string | undefined, now: number): string {
  if (!fromIso) return "";
  const s = (now - new Date(fromIso).getTime()) / 1000;
  if (!(s >= 0)) return "";
  if (s < 60) return "<1 min";
  if (s < 5400) return `${Math.round(s / 60)} min`;
  if (s < 172800) return `${Math.round(s / 3600)} h`;
  return plural(Math.floor(s / 86400), "day");
}

/** "scanning 34%" while a media server scans its libraries, "" otherwise. */
export const scanning = (s: MediaScanDTO | undefined): string => (!s?.running ? "" : s.percent === undefined ? tr("scanning") : tr("scanning {percent}%", { percent: s.percent }));

/** The library scan in a sentence, for the app's details; "" when the server doesn't say. */
export function scanText(s: MediaScanDTO | undefined, now: number): string {
  if (!s) return "";
  if (s.running) return s.percent === undefined ? tr("Scanning its libraries now.") : tr("Scanning its libraries now: {percent}%.", { percent: s.percent });
  if (!s.ended_at) return "";
  const when = tr("{ago} ago", { ago: ago(s.ended_at, now) });
  if (s.result === "failed") return tr("The last library scan failed, {when}.", { when });
  return s.result === "cancelled" ? tr("The last library scan was cancelled, {when}.", { when }) : tr("Libraries last scanned {when}.", { when });
}
