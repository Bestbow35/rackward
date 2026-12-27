import { describe, expect, it } from "vitest";
import type { MediaAppFoldersDTO, MediaFoldersDTO, MediaGuestDTO } from "./api";
import { folderPlan, FOLDER_ISSUE, guestAt } from "./mediaFolders";

const ct = (id: string, mounts: [string, string, string, boolean?][] = [], x: Partial<MediaGuestDTO> = {}): MediaGuestDTO => ({
  device_id: "d" + id, name: "ct-" + id, kind: "lxc", id, host_id: "pve", host: "pve-01", ips: ["10.0.1." + id], known: true,
  mounts: mounts.map(([key, source, path, read_only]) => ({ key, source, path, read_only })), ...x,
});
const app = (kind: string, guest: string, x: Partial<MediaAppFoldersDTO> = {}): MediaAppFoldersDTO => ({ app: kind, kind, device_id: "d" + guest, downloads: [], movies: [], tv: [], music: [], books: [], ...x });
const DL = "/mnt/pve/downloads";
const lab = (...guests: MediaGuestDTO[]): MediaFoldersDTO => ({
  guests: [ct("7", [["mp0", DL, "/mnt/Downloads"]]), ct("9", [["mp0", DL, "/mnt/Downloads"], ["mp1", "/mnt/pve/movies", "/mnt/Movies"]]), ...guests],
  apps: [app("qbittorrent", "7", { downloads: ["/mnt/Downloads/radarr", "/mnt/Downloads/sonarr"] }), app("radarr", "9", { movies: ["/mnt/Movies"] })],
});
const plan = (kind: string, g: MediaGuestDTO | undefined, d = lab(...(g ? [g] : []))) => folderPlan(kind, g, d)!;
const states = (p: { needs: { what: string; state: string }[] }) => Object.fromEntries(p.needs.map((n) => [n.what, n.state]));
const code = (p: { steps: { code?: string }[] }) => p.steps.map((s) => s.code ?? "").join("\n");

describe("folderPlan", () => {
  it("fills in the command from a container that has the folder", () => {
    const p = plan("lidarr", ct("24"));
    expect(states(p)).toEqual({ downloads: "missing", music: "unknown" });
    expect(p.steps[0]!.code).toBe(`pct set 24 -mp0 ${DL},mp=/mnt/Downloads\npct reboot 24`);
    expect(code(p)).toContain("pct set 24 -mp1 /mnt/pve/<folder>,mp=/mnt/music\n"); // nobody has music yet: blanks, no guess
  });
  it("has nothing to say when all is there", () => {
    const d = lab();
    expect(folderPlan("radarr", d.guests[1], d)).toMatchObject({ steps: [], trouble: false });
  });
  it("uses the next free mount point, and read-only for what only plays", () => {
    const g = ct("30", [["mp0", "/mnt/pve/other", "/mnt/other"]]);
    const p = plan("jellyfin", g);
    expect(p.steps[0]!.code).toBe("pct set 30 -mp1 /mnt/pve/movies,mp=/mnt/Movies,ro=1\npct reboot 30");
  });
  it("gives one command for a folder that holds it all", () => {
    const all: [string, string, string][] = [["mp0", "/tank/data", "/data"]];
    const d: MediaFoldersDTO = { guests: [ct("1", all), ct("2", all), ct("3")], apps: [app("sabnzbd", "1", { downloads: ["/data/usenet"] }), app("sonarr", "2", { tv: ["/data/tv"] })] };
    const p = folderPlan("sonarr", d.guests[2], d)!;
    expect(p.steps.map((s) => s.title)[0]).toBe("Mount Downloads and TV shows in the container");
    expect(p.steps[0]!.code!.match(/pct set/g)).toHaveLength(1);
  });
  it("takes a container that mounts just the folder inside as having it", () => {
    const d: MediaFoldersDTO = { guests: [ct("2", [["mp0", "/tank/data", "/data"]]), ct("3", [["mp0", "/tank/data/movies", "/films"]])], apps: [app("radarr", "2", { movies: ["/data/movies"] })] };
    expect(folderPlan("plex", d.guests[1], d)!.needs[0]).toMatchObject({ state: "there", at: "/films" });
  });
  it("sees a folder it may not write to, and one at another path", () => {
    const r = plan("radarr", ct("31", [["mp0", DL, "/mnt/Downloads"], ["mp1", "/mnt/pve/movies", "/mnt/Movies", true]]));
    expect(states(r)).toEqual({ downloads: "there", movies: "readonly" });
    expect(code(r)).toContain("pct set 31 -mp1 /mnt/pve/movies,mp=/mnt/Movies\n");
    const e = plan("radarr", ct("32", [["mp0", DL, "/dl"], ["mp1", "/mnt/pve/movies", "/mnt/Movies"]]));
    expect(states(e).downloads).toBe("elsewhere");
    expect(e.steps[0]!.text).toContain("local path /dl/radarr");
  });
  it("mounts nothing over another folder, and checks a folder on another host first", () => {
    const t = plan("radarr", ct("33", [["mp0", "/x", "/mnt/Downloads"]]));
    expect(t.steps.find((s) => s.title.includes("taken"))).toBeTruthy();
    expect(code(t)).not.toContain(DL);
    const f = plan("qbittorrent", ct("34", [], { host_id: "pve2", host: "pve-02" }));
    expect(f.steps[0]!.code).toBe(`ls ${DL}`);
  });
  it("leaves apps in one container alone, and those on their own disk", () => {
    const d: MediaFoldersDTO = { guests: [ct("5")], apps: [app("qbittorrent", "5", { downloads: ["/downloads"] }), app("radarr", "5", { movies: ["/movies"] })] };
    for (const k of ["radarr", "qbittorrent"]) expect(folderPlan(k, d.guests[0], d)!.steps).toEqual([]);
  });
  it("gives general steps for a VM, an unread container and a machine it doesn't know", () => {
    const vm = plan("plex", ct("40", [], { kind: "vm", known: false }));
    expect(vm.trouble).toBe(false);
    expect(code(vm)).toContain("/etc/fstab");
    expect(code(vm)).not.toContain("pct ");
    expect(code(plan("plex", undefined))).toContain("/mnt/Movies nfs ro");
    expect(code(plan("radarr", ct("41", [], { known: false })))).toContain("-mp<free number>");
  });
  it("doesn't ask a player for a library folder kept inside the downloads", () => {
    const d = lab(ct("20", [["mp0", "/mnt/pve/movies", "/media/Movies"]]));
    d.apps[1]!.movies.push("/mnt/Downloads/radarr");
    expect(folderPlan("emby", d.guests[2], d)!.needs[0]).toMatchObject({ what: "movies", state: "there", at: "/media/Movies" });
  });
  it("believes an app in a VM about the folders it names", () => {
    const vm = ct("14", [], { kind: "vm", known: false });
    const d = lab(vm);
    d.apps.push(app("plex", "14", { movies: ["/media/Movies"], tv: ["/media/TV"] }));
    expect(folderPlan("plex", vm, d)).toMatchObject({ steps: [], needs: [{ state: "there", path: "/media/Movies" }, { state: "there", path: "/media/TV" }] });
  });
  it("quotes odd paths", () => {
    const d = lab(ct("50"));
    d.guests[0]!.mounts[0]!.source = "/mnt/pve/My Files";
    expect(folderPlan("sabnzbd", d.guests[2], d)!.steps[0]!.code).toContain("'/mnt/pve/My Files',mp=/mnt/Downloads");
  });
  it("is silent for apps that touch no files", () => expect(folderPlan("seerr", ct("1"), lab())).toBeUndefined());
});

it("finds the guest at a typed address", () => {
  const d = lab();
  expect(guestAt("http://10.0.1.9:7878", d)?.id).toBe("9");
  expect(guestAt("http://", d)).toBeUndefined();
});
it("knows the apps' own words", () => {
  for (const s of ["Remote download client qBittorrent places downloads in /mnt/Downloads but this directory does not appear to exist.", "Missing root folder: /mnt/Movies"]) expect(FOLDER_ISSUE.test(s)).toBe(true);
  expect(FOLDER_ISSUE.test("No download client is available")).toBe(false);
});

it("asks for HolyArrs what it does: the downloads and both libraries", () => {
  expect(Object.keys(states(plan("holyarrs", ct("31"))))).toEqual(["downloads", "movies", "tv"]);
});
