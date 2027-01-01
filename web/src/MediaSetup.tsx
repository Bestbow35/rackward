// Media app setup (decision 0014): the apps Rackward reads, suggestions found
// on discovered services, and a form to add or edit one with its API key.
// Keys are sent to the server once and never shown again: the server stores
// them encrypted and only says "key set".
import { sourceDiagnostic } from "./sourceDiagnostic";
import { tr } from "./i18n";
import { rich } from "./rich";
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { api, HttpError, type DeviceDTO, type HomeTile, type MediaAppInfo, type MediaAppInput, type MediaSuggestion, type MediaTestResult } from "./api";
import { MediaFolders } from "./MediaFoldersView";
import { takeFiles } from "./files";
import { IconPicker } from "./HomeWidgets";
import { Icon } from "./Icons";
import { appName } from "./mediaNames";
import { href } from "./route";

// Each app's setup steps (decision 0027): where its key is and what Rackward reads.
const KINDS: { kind: string; label: string; key: string; port: string; steps: string[] }[] = [
  {
    kind: "seerr",
    label: "Seerr / Overseerr / Jellyseerr",
    key: tr("Settings → General → API Key"),
    port: "5055",
    steps: [tr("Open Seerr → Settings → General."), tr("Copy the API Key at the top."), tr("Rackward reads the requests, their state and their titles.")],
  },
  {
    kind: "sonarr",
    label: "Sonarr",
    key: tr("Settings → General → Security → API Key"),
    port: "8989",
    steps: [tr("Open Sonarr → Settings → General (Show Advanced isn't needed)."), tr("Under Security, copy the API Key."), tr("Rackward reads the queue and why something in it waits, health warnings, and the list of series (how many, their episodes and size).")],
  },
  {
    kind: "radarr",
    label: "Radarr",
    key: tr("Settings → General → Security → API Key"),
    port: "7878",
    steps: [tr("Open Radarr → Settings → General."), tr("Under Security, copy the API Key."), tr("Rackward reads the queue and why something in it waits, health warnings, and the list of movies (how many, downloaded or missing, and size).")],
  },
  {
    kind: "lidarr",
    label: "Lidarr",
    key: tr("Settings → General → Security → API Key"),
    port: "8686",
    steps: [tr("Open Lidarr → Settings → General."), tr("Under Security, copy the API Key."), tr("Rackward reads the queue and why something in it waits, health warnings, and the list of artists (how many, their tracks and size).")],
  },
  {
    kind: "navidrome",
    label: "Navidrome",
    key: "",
    port: "4533",
    steps: [
      tr("In Navidrome, open Settings → Users and add a user named rackward with its own password. It doesn't need to be an administrator."),
      tr("Enter that user and password here. Rackward never sends the password itself, only a code made from it that is new each time."),
      tr("Navidrome 0.65 and newer can give an API key instead: leave the user empty and enter the key as the password."),
      tr("Rackward reads how many songs there are, whether it scans its folder, and how many are playing. It never reads who listens to what."),
    ],
  },
  {
    kind: "chaptarr",
    label: "Chaptarr",
    key: tr("Settings → General → Security → API Key"),
    port: "8789",
    steps: [tr("Open Chaptarr → Settings → General."), tr("Under Security, copy the API Key."), tr("Rackward reads the queue and why something in it waits, health warnings, and the list of authors (how many, their books and size).")],
  },
  {
    kind: "audiobookshelf",
    label: "Audiobookshelf",
    key: tr("Settings → API Keys"),
    port: "13378",
    steps: [
      tr("In Audiobookshelf, open Settings → Users and add a user named rackward that can see all libraries. Turn off download, update, delete and upload."),
      tr("Open Settings → API Keys, add a key that acts for that user, and copy it: it is shown only once. Versions before 2.26 have no API keys: use the API token on the user's page."),
      tr("To see how many people are listening, that user has to be an administrator: Audiobookshelf tells nobody else. Everything else works without."),
      tr("Rackward reads how many books and podcasts there are, their size and hours, whether a library is being scanned, and items that lost their files. It never reads who listens to what."),
    ],
  },
  {
    kind: "prowlarr",
    label: "Prowlarr",
    key: tr("Settings → General → Security → API Key"),
    port: "9696",
    steps: [tr("Open Prowlarr → Settings → General."), tr("Under Security, copy the API Key."), tr("Rackward reads which indexers work and which fail.")],
  },
  {
    kind: "qbittorrent",
    label: "qBittorrent",
    key: tr("No key. In qBittorrent: Settings → Web UI → “Bypass authentication for clients in whitelisted IP subnets”, add this Rackward host only."),
    port: "8080",
    steps: [
      tr("Open qBittorrent → Settings (gear) → Web UI."),
      tr("Tick “Bypass authentication for clients in whitelisted IP subnets” and enter the Rackward host's IP with /32 (only this host)."),
      tr("Save. Rackward reads the torrents' state, progress and size; it never adds or removes one."),
    ],
  },
  {
    kind: "sabnzbd",
    label: "SABnzbd",
    key: tr("Config → General → API Key (not the NZB Key)"),
    port: "8080",
    steps: [
      tr("Open SABnzbd → Config (wrench) → General."),
      tr("Copy the API Key. The NZB Key below it can only add downloads, so it doesn't work here."),
      tr("Use the port you open it with: 8080, or 7777 from the Proxmox community script. If only its own machine can open it, set SABnzbd Host to 0.0.0.0 on the same page and restart it."),
      tr("Rackward reads the queue, what is being unpacked, the last downloads and whether your news servers work. It never pauses, adds or removes one."),
    ],
  },
  {
    kind: "bazarr",
    label: "Bazarr",
    key: tr("Settings → Application → General → Security → API Key"),
    port: "6767",
    steps: [
      tr("Open Bazarr → Settings → Application → General (before 1.6: Settings → General)."),
      tr("Under Security, copy the API Key."),
      tr("Rackward reads how many movies and episodes miss subtitles, whether your subtitle providers work, and Bazarr's health warnings. It never downloads or removes one."),
    ],
  },
  {
    kind: "flaresolverr",
    label: "FlareSolverr / Byparr",
    key: tr("No key needed."),
    port: "8191",
    steps: [tr("Nothing to set up: Rackward only checks that it answers.")],
  },
  {
    kind: "fileflows",
    label: "FileFlows",
    key: tr("Optional: the token of FileFlows' Fenrus Dashboard Endpoint. It adds the space saved."),
    port: "19200",
    steps: [
      tr("Nothing to set up: Rackward reads how many files wait, are being processed, are done and failed from FileFlows' own page. FileFlows doesn't say which files."),
      tr("To see the space saved as well, or when FileFlows asks for a sign-in, turn on the Fenrus Dashboard Endpoint in its settings. It's off by default and needs no license."),
      tr("Copy its Token. The address above stays FileFlows' own, without /webhook/fenrus."),
    ],
  },
  {
    kind: "plex",
    label: "Plex",
    key: tr("Your Plex token: Plex Web → any item → ⋯ → Get Info → View XML; the URL ends in X-Plex-Token=…"),
    port: "32400",
    steps: [
      tr("In Plex Web, open any movie or episode → ⋯ → Get Info → View XML."),
      tr("A new tab opens: its address ends in X-Plex-Token=… — copy what follows the =."),
      tr("Use the server's own address (http://<ip>:32400). Rackward reads the libraries and what's in them (titles, files, sizes), and how many are playing."),
    ],
  },
  {
    kind: "jellyfin",
    label: "Jellyfin",
    key: tr("Dashboard → API Keys"),
    port: "8096",
    steps: [
      tr("In Jellyfin, open Dashboard → API Keys (under Advanced)."),
      tr("Add a key named Rackward and copy it."),
      tr("Use the server's own address, with its base URL if you set one. Rackward reads the libraries and what's in them (titles, files, sizes), and how many are playing. It never reads who watches what."),
    ],
  },
  {
    kind: "emby",
    label: "Emby",
    key: tr("Settings → Advanced → API Keys"),
    port: "8096",
    steps: [
      tr("In Emby, open Settings → Advanced → API Keys."),
      tr("Add a key named Rackward and copy it."),
      tr("Use the server's own address (http://<ip>:8096). Rackward reads the libraries and what's in them (titles, files, sizes), and how many are playing. It never reads who watches what."),
    ],
  },
  {
    kind: "tofa",
    label: "Tofa",
    key: tr("Admin → Settings → API → API keys"),
    port: "33333",
    steps: [
      tr("In Tofa, open Admin → Settings → API."),
      tr("Create an API key named Rackward and set its Access to Read only (Tofa 0.13.2 or newer). Copy it: it is shown only once."),
      tr("Use the server's own address (http://<ip>:33333), not its relay address: the key doesn't work there."),
      tr("Rackward reads the libraries and what's in them (titles and which episodes), and how many are playing. It never reads who watches what."),
      tr("Requests made in Tofa are followed too, when it takes them: that needs its Supporter plan, with Show Discover and Allow requests on. Rackward reads their titles and how far they are, not who asked."),
    ],
  },
  {
    kind: "holyarrs",
    label: "HolyArrs",
    key: tr("Settings → API keys"),
    port: "6262",
    steps: [
      tr("One app for requests, movies, TV shows, and music: it takes the place of Seerr, Radarr, Sonarr, and Lidarr on the diagram."),
      tr("Sign in to HolyArrs with the owner's account, or one that may change settings and manage the library, and make an API key named Rackward."),
      tr("A read-only key is enough. HolyArrs' own page makes keys that can do everything; the setup guide shows how to make a read-only one. Rackward only reads with either."),
      tr("Rackward reads the requests and how far each is, the downloads, the library, the health checks, and which download clients, indexers, and media servers it uses. It never reads who asked."),
    ],
  },
  {
    kind: "custom",
    label: tr("Custom app (no login)"),
    key: "",
    port: "8080",
    steps: [
      tr("For an app Rackward doesn't know that sends requests to Seerr, HolyArrs or Tofa, like a Discord bot."),
      tr("Its card stands in front of that app on the diagram."),
      tr("Rackward shows it as down when what it runs on stops, or when its address doesn't answer."),
      tr("Rackward doesn't know which requests came through it."),
    ],
  },
];

// Kinds whose key can be left out.
const optionalKey = (kind: string) => kind === "fileflows";

// Kinds that never have one.
const KEYLESS = ["qbittorrent", "flaresolverr", "custom"];

const kindLabel = (k: string) => KINDS.find((x) => x.kind === k)?.label ?? k;

interface Draft {
  editing?: string; // name of the app being edited
  name: string;
  kind: string;
  url: string;
  key: string;
  /** Navidrome: the user; its password is key. Stored together. */
  user: string;
  insecure: boolean;
  needsKey: boolean;
  /** A custom app's (decision 0134): the device it runs on, and the app it sends requests to. */
  runsOn: string;
  sendsTo: string;
  /** Its icon (decision 0138): a bundled one's name, "upload" for the image it has, or "" for its letters. */
  icon: string;
}

// freeName is kind, or kind-2, kind-3… if taken.
function freeName(kind: string, taken: string[]): string {
  const t = new Set(taken.map((x) => x.toLowerCase()));
  let name = kind;
  for (let n = 2; t.has(name); n++) name = `${kind}-${n}`;
  return name;
}

/** The name the form proposes: a custom app's is for the user to say. */
const proposed = (kind: string, taken: string[]) => (kind === "custom" ? "" : freeName(kind, taken));

function newDraft(taken: string[], s?: Pick<MediaSuggestion, "kind" | "url"> & { name?: string }): Draft {
  const kind = s?.kind ?? "sonarr";
  const url = s?.url ?? "";
  return {
    name: s?.name ?? proposed(kind, taken),
    kind,
    url,
    key: "",
    user: "",
    // Plex certificates are issued for its plex.direct name, not the IP.
    insecure: kind === "plex" && /^https:\/\/\d+\.\d+\.\d+\.\d+/.test(url),
    needsKey: !KEYLESS.includes(kind) && !optionalKey(kind),
    runsOn: "",
    sendsTo: "",
    icon: "",
  };
}

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

export function MediaSetup({ demo, prefill, onChanged }: {
  demo: boolean;
  /** Open the form for this app at this address: a Home card's (decision 0079). */
  prefill?: { kind: string; url: string };
  onChanged: () => void;
}) {
  const [apps, setApps] = useState<MediaAppInfo[] | null>(null);
  const [sug, setSug] = useState<MediaSuggestion[] | null>(null);
  const [looking, setLooking] = useState(false);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [err, setErr] = useState("");
  // Servers set up as sources: media apps are found on their guests (decision 0027).
  const [servers, setServers] = useState<number | null>(null);
  useEffect(() => {
    if (demo) return; // its sources are built in
    api
      .sources()
      .then((r) => {
        const cat = (k: string) => r.kinds.find((x) => x.kind === k)?.category;
        setServers(r.sources.filter((x) => cat(x.kind) === "servers" || cat(x.kind) === "storage").length);
      })
      .catch(() => setServers(-1));
  }, [demo]);

  const load = useCallback(() => {
    api
      .mediaApps()
      .then((r) => (setApps(r.apps), setErr("")))
      .catch((e) => setErr(errText(e)));
  }, []);
  const look = useCallback((again = false) => {
    setLooking(true);
    api
      .mediaSuggestions(again)
      .then((r) => setSug(r.suggestions))
      .catch((e) => setErr(errText(e)))
      .finally(() => setLooking(false));
  }, []);
  useEffect(() => {
    load();
    look();
  }, [load, look]);

  const [allFound, setAllFound] = useState(false); // the hidden ones too
  const found = sug?.filter((s) => !s.hidden) ?? [];
  const hidden = (sug?.length ?? 0) - found.length;
  const hide = (s: MediaSuggestion, on: boolean) =>
    api
      .hideMediaSuggestion(s.url, on)
      .then(() => setSug((list) => list && list.map((x) => (x.url === s.url ? { ...x, hidden: on } : x))))
      .catch((e) => setErr(errText(e)));

  const names = (apps ?? []).map((a) => a.name);
  const devices = useDevices((apps ?? []).some((a) => a.kind === "custom"));
  const filled = useRef("");
  useEffect(() => {
    const k = prefill && `${prefill.kind} ${prefill.url}`;
    if (!prefill || !k || !apps || filled.current === k || !KINDS.some((x) => x.kind === prefill.kind)) return;
    filled.current = k;
    setDraft(newDraft(names, prefill));
    window.setTimeout(() => document.querySelector(".ms-form")?.scrollIntoView({ block: "start", behavior: "smooth" }), 50);
  }, [prefill?.kind, prefill?.url, apps === null]); // eslint-disable-line react-hooks/exhaustive-deps
  const saved = () => {
    setDraft(null);
    load();
    look();
    onChanged();
  };

  return (
    <section className="card ms">
      <h3>{tr("Media apps")}</h3>
      {servers === 0 && (
        <div className="callout callout-warn" role="note">
          <Icon name="sources" />
          <div>
            <p>
              {rich("{label} Rackward finds Seerr, Sonarr, Radarr, Lidarr, qBittorrent, SABnzbd, Bazarr, Plex, Emby, Jellyfin, Tofa, HolyArrs, Navidrome, Audiobookshelf and the rest on the VMs and containers it already knows. Right now it knows none: on the Sources page, add your router or switches, then the servers the apps run on (Proxmox, TrueNAS, Unraid, Synology, QNAP or UniFi NAS).", { label: <strong>{tr("Add your network and servers first.")}</strong> })}
            </p>
            <p>
              {rich("After the first scan (about a minute) the apps show up below under {label}, with their address filled in; you only add each one's API key.", { label: <em>{tr("Found on your network")}</em> })}
              <a href={href({ page: "start" })}>{tr("Get started")}</a> · <a href={href({ page: "sources", add: "servers" })}>{tr("Add a server")}</a>
            </p>
          </div>
        </div>
      )}
      {servers !== null && servers > 0 && (
        <div className="callout" role="note">
          <Icon name="media" />
          <p className="small">
            {rich("Apps on the servers you added are found by themselves and listed under {label}. If one is missing, check that its server is a source (Sources page) and its VM or container is running, then {label2}. You can also add it by hand.", { label: <em>{tr("Found on your network")}</em>, label2: <em>{tr("look again")}</em> })}
          </p>
        </div>
      )}
      <p className="muted small">
        {rich("Rackward reads each app with GET requests only. Keys are stored encrypted and never shown again. Apps from {code} are listed too, and are edited there.", { code: <code>config.yaml</code> })}
      </p>
      {err && <p className="error">{err}</p>}
      {apps && apps.length > 0 && (
        <table className="tbl">
          <thead>
            <tr>
              <th>{tr("App")}</th>
              <th>{tr("Address")}</th>
              <th>{tr("Key")}</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {apps.map((a) => (
              <AppRow
                key={a.name}
                a={a}
                on={a.runs_on ? (devices.find((x) => x.id === a.runs_on)?.name ?? (a.from === "config" ? a.runs_on : "")) : ""}
                to={a.sends_to ? appName(a.sends_to, (apps ?? []).find((x) => x.name === a.sends_to)?.kind ?? "") : ""}
                onEdit={() =>
                  setDraft({
                    editing: a.name,
                    name: a.name,
                    kind: a.kind,
                    url: a.url,
                    key: "",
                    user: "",
                    insecure: a.insecure,
                    needsKey: a.needs_key,
                    runsOn: a.runs_on ?? "",
                    sendsTo: a.sends_to ?? "",
                    icon: a.icon ?? "",
                  })
                }
                onChanged={saved}
                onError={setErr}
              />
            ))}
          </tbody>
        </table>
      )}
      {apps && apps.length === 0 && <p className="muted">{tr("No media apps yet.")}</p>}

      <h4>
        {tr("Found on your network")}
        <button className="linklike small" onClick={() => look(true)} disabled={looking}>
          {looking ? tr("looking…") : tr("look again")}
        </button>
      </h4>
      {sug === null && looking && <p className="muted small">{tr("Checking the services Rackward discovered…")}</p>}
      {sug && found.length === 0 && (
        <p className="muted small">
          {rich("Nothing new. Rackward looks at the web services it discovered on your guests. Just installed it? {label} scans them now. An app that only answers on its own machine can't be found: let it listen on the network (SABnzbd: Config → General → SABnzbd Host {code}).", { label: <em>{tr("Look again")}</em>, code: <code>0.0.0.0</code> })}
        </p>
      )}
      {new Set(found.map((s) => s.kind)).size < found.length && (
        <p className="muted small">
          {tr("Some apps show up at more than one address and Rackward can't tell for sure whether they're one app or two. If one is a router's port forward, set up the app's own address (on its own guest); Rackward then learns the forwarded address and stops suggesting it.")}
        </p>
      )}
      {sug && (allFound ? sug : found).length > 0 && (
        <ul className="plain ms-sug">
          {(allFound ? sug : found).map((s) => (
            <li key={s.url}>
              <span>
                <strong>{kindLabel(s.kind)}</strong>
                {s.version && <span className="muted"> {s.version}</span>} <span className="mono small">{s.url}</span>
                {s.device && <span className="muted small"> {tr("· on {device}", { device: s.device })}</span>}
                {s.also_at && s.also_at.length > 0 && (
                  <span className="muted small ms-also" title={tr("The same app, reached through another host that forwards this port to it")}>
                    {" "}
                    {tr("· also at")}
                    {s.also_at.map((f, i) => (
                      <span key={f.url}>
                        {i > 0 && ", "}
                        <span className="mono">{f.url.replace(/^https?:\/\//, "")}</span>
                        {f.device ? tr(" (port forward on {device})", { device: f.device }) : tr(" (port forward)")}
                      </span>
                    ))}
                  </span>
                )}
              </span>
              <span className="ms-actions">
                <button onClick={() => setDraft(newDraft(names, s))}>{tr("Set up")}</button>
                <button onClick={() => hide(s, !s.hidden)} title={s.hidden ? tr("Offer it again") : tr("It is set up already under another address, or you don't want it here")}>
                  {s.hidden ? tr("Show again") : tr("Hide")}
                </button>
              </span>
            </li>
          ))}
        </ul>
      )}
      {hidden > 0 && (
        <p className="muted small">
          {tr("{hidden} hidden.", { hidden })}
          <button className="linklike" onClick={() => setAllFound(!allFound)}>
            {allFound ? tr("Hide again") : tr("Show")}
          </button>
        </p>
      )}
      {!draft && (
        <p>
          <button onClick={() => setDraft(newDraft(names))}>{tr("Add an app by hand")}</button>{" "}
          <button onClick={() => setDraft(newDraft(names, { kind: "custom", url: "" }))} title={tr("An app Rackward doesn't know, like a Discord bot that sends requests to Seerr")}>
            {tr("Add a custom app")}
          </button>
        </p>
      )}
      {draft && <AppForm draft={draft} apps={apps ?? []} taken={names} onCancel={() => setDraft(null)} onSaved={saved} />}
    </section>
  );
}

/** The devices Rackward sees, by name; read only when something needs them. */
function useDevices(needed: boolean): DeviceDTO[] {
  const [list, setList] = useState<DeviceDTO[]>([]);
  useEffect(() => {
    if (!needed) return;
    api
      .deviceList()
      .then((all) => setList(all.filter((d) => d.present).sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))))
      .catch(() => setList([]));
  }, [needed]);
  return list;
}

// What an app can run on, in the order they're offered. Switches, access points and the like aren't.
const RUNS_ON: { label: string; is: (d: DeviceDTO) => boolean }[] = [
  { label: tr("Containers"), is: (d) => d.guest_kind === "container" || d.guest_kind === "lxc" },
  { label: tr("Virtual machines"), is: (d) => d.guest_kind === "vm" },
  { label: tr("Apps on a NAS"), is: (d) => d.guest_kind === "app" },
  { label: tr("Other machines"), is: (d) => !d.guest_kind && ["server", "nas", "client", "other"].includes(d.kind) },
];

function AppRow({
  a,
  on,
  to,
  onEdit,
  onChanged,
  onError,
}: {
  a: MediaAppInfo;
  /** A custom app: the names of what it runs on and of the app it sends requests to, where known. */
  on: string;
  to: string;
  onEdit: () => void;
  onChanged: () => void;
  onError: (s: string) => void;
}) {
  const toggle = async () => {
    try {
      await api.editMediaApp(a.name, { url: a.url, insecure: a.insecure, enabled: !a.enabled });
      onChanged();
    } catch (e) {
      onError(errText(e));
    }
  };
  const remove = async () => {
    if (!window.confirm(tr("Remove {appName}? {value}", { appName: appName(a.name, a.kind), value: a.kind === "custom" ? tr("It is taken off the Media page.") : tr("Its key is deleted; Rackward stops reading it.") }))) return;
    try {
      await api.removeMediaApp(a.name);
      onChanged();
    } catch (e) {
      onError(errText(e));
    }
  };
  return (
    <tr>
      <td>
        <strong>{appName(a.name, a.kind)}</strong>
        {appName(a.name, a.kind) === a.name && a.name.toLowerCase() !== a.kind && <span className="badge">{a.kind === "custom" ? tr("Custom app") : kindLabel(a.kind)}</span>}
        {a.from === "config" && <span className="badge">config.yaml</span>}
        {!a.enabled && <span className="badge badge-warn">{tr("off")}</span>}
      </td>
      <td className="small">
        {a.url && <span className="mono">{a.url}</span>}
        {(on || to) && <span className="muted">{[on && tr("on {on}", { on }), to && tr("sends requests to {to}", { to })].filter(Boolean).map((x) => (a.url ? " · " : "") + x).join(a.url ? "" : " · ")}</span>}
      </td>
      <td className="small">
        {a.key_error ? (
          <span className="bad">{sourceDiagnostic(a.key_error)}</span>
        ) : a.key_set ? (
          tr("set ✓")
        ) : !a.needs_key ? (
          <span className="muted">{optionalKey(a.kind) ? tr("no token") : tr("not needed")}</span>
        ) : (
          <span className="bad">{tr("missing")}</span>
        )}
      </td>
      <td className="ms-actions">
        {a.from === "ui" && (
          <>
            <button onClick={onEdit}>{tr("Edit")}</button>
            <button onClick={toggle}>{a.enabled ? tr("Turn off") : tr("Turn on")}</button>
            <button onClick={remove}>{tr("Remove")}</button>
          </>
        )}
      </td>
    </tr>
  );
}

function AppForm({
  draft,
  apps,
  taken,
  onCancel,
  onSaved,
}: {
  draft: Draft;
  apps: MediaAppInfo[];
  taken: string[];
  onCancel: () => void;
  onSaved: () => void;
}) {
  const [d, setD] = useState(draft);
  const [test, setTest] = useState<MediaTestResult | null>(null);
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  // An image picked for a custom app: sent once the app is saved, so there is something to put it on.
  const [image, setImage] = useState<File | null>(null);
  useEffect(() => (setD(draft), setTest(null), setErr(""), setImage(null)), [draft]);
  const k = KINDS.find((x) => x.kind === d.kind);
  const needsKey = !KEYLESS.includes(d.kind) && !optionalKey(d.kind);
  const custom = d.kind === "custom";
  const devices = useDevices(custom);
  // The apps people's requests can go to; the only one is taken unless another is chosen.
  const askable = apps.filter((a) => a.kind === "seerr" || a.kind === "tofa" || a.kind === "holyarrs");
  const sendsTo = d.sendsTo || (askable.length === 1 ? askable[0]!.name : "");
  const editing = d.editing !== undefined;

  const input = (): MediaAppInput => {
    const out: MediaAppInput = { name: d.name.trim(), kind: d.kind, url: d.url.trim(), insecure: d.insecure };
    const key = d.kind === "navidrome" && d.user.trim() && d.key ? `${d.user.trim()}:${d.key}` : d.key.trim();
    if (custom) return { ...out, insecure: !!out.url && d.insecure, runs_on: d.runsOn, sends_to: sendsTo, icon: d.icon };
    if (key !== "" || (!editing && needsKey)) out.api_key = key;
    return out;
  };
  const runTest = async () => {
    setBusy("test");
    setErr("");
    try {
      setTest(await api.testMediaApp(input()));
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy("");
    }
  };
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy("save");
    setErr("");
    try {
      if (editing) await api.editMediaApp(d.editing!, input());
      else await api.addMediaApp(input());
      if (custom && image) {
        try {
          await api.uploadMediaIcon(d.editing ?? d.name.trim(), image);
        } catch (x) {
          // The app itself is saved: the form goes on as an edit of it, so Save doesn't add it twice.
          setD({ ...d, name: d.editing ?? d.name.trim(), editing: d.editing ?? d.name.trim() });
          setImage(null);
          setErr(tr("The app is saved, its icon isn't: {errText}", { errText: errText(x) }));
          return;
        }
      }
      onSaved();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : errText(x));
    } finally {
      setBusy("");
    }
  };

  return (
    <form className="card ms-form" onSubmit={save}>
      <h4>{editing ? tr("Edit {appName}", { appName: appName(d.editing!, d.kind) }) : tr("Add a media app")}</h4>
      <div className="ms-grid">
        <label>
          {tr("Kind")}
          <select
            value={d.kind}
            disabled={editing}
            onChange={(e) =>
              setD({ ...d, kind: e.target.value, name: d.name === proposed(d.kind, taken) ? proposed(e.target.value, taken) : d.name })
            }
          >
            {KINDS.map((x) => (
              <option key={x.kind} value={x.kind}>
                {x.label}
              </option>
            ))}
          </select>
        </label>
        <label>
          {tr("Name")}
          <input value={d.name} disabled={editing} placeholder={custom ? tr("Discord bot") : undefined} onChange={(e) => setD({ ...d, name: e.target.value })} required />
        </label>
        {custom && (
          <>
            <label>
              {tr("Runs on")}
              <select value={d.runsOn} onChange={(e) => setD({ ...d, runsOn: e.target.value })}>
                <option value="">{tr("not chosen")}</option>
                {d.runsOn && !devices.some((x) => x.id === d.runsOn) && <option value={d.runsOn}>{devices.length > 0 ? tr("no longer seen") : "…"}</option>}
                {RUNS_ON.map((g) => ({ ...g, list: devices.filter(g.is) })).filter((g) => g.list.length > 0).map((g) => (
                  <optgroup key={g.label} label={g.label}>
                    {g.list.map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.name}
                        {x.status === "down" ? tr(" (stopped)") : ""}
                      </option>
                    ))}
                  </optgroup>
                ))}
              </select>
              <span className="muted small">{tr("The app counts as down when this stops.")}</span>
            </label>
            <label>
              {tr("Sends requests to")}
              <select value={sendsTo} onChange={(e) => setD({ ...d, sendsTo: e.target.value })}>
                {askable.length !== 1 && <option value="">{askable.length === 0 ? tr("no Seerr, HolyArrs or Tofa set up yet") : tr("not chosen")}</option>}
                {d.sendsTo && !askable.some((a) => a.name === d.sendsTo) && <option value={d.sendsTo}>{tr("{sendsTo} (removed)", { sendsTo: d.sendsTo })}</option>}
                {askable.map((a) => (
                  <option key={a.name} value={a.name}>
                    {appName(a.name, a.kind)}
                  </option>
                ))}
              </select>
              {askable.length === 0 && <span className="muted small">{tr("Save it now if you like: it is connected once you add one.")}</span>}
            </label>
          </>
        )}
        <label className="ms-wide">
          {custom ? tr("Address (optional)") : tr("Address")}
          <input
            value={d.url}
            placeholder={`http://10.0.1.26:${k?.port ?? "8080"}`}
            onChange={(e) => setD({ ...d, url: e.target.value })}
            required={!custom}
          />
          <span className="muted small">
            {custom
              ? tr("Only if it has a web page: Rackward then checks that something answers there. A bot usually has none.")
              : tr("The app's own address (its IP, not a port forward), so Rackward can place it on its guest.")}
          </span>
        </label>
        {custom && (
          <div className="ms-wide ms-icon">
            <IconPicker
              t={{ key: "media" } as HomeTile}
              choice={image ? "upload" : d.icon}
              onChoice={(icon) => (setImage(null), setD({ ...d, icon }))}
              onChanged={() => undefined}
              bundledOnly
              automatic={tr("Its letters")}
            />
            <label className="small">
              {image ? tr("Your image: {name}", { name: image.name }) : d.icon === "upload" ? tr("It has your image. Replace it:") : tr("Or your own image")}
              <input
                type="file"
                accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml,.ico"
                onChange={(e) => {
                  const f = takeFiles(e.target)[0];
                  if (f) setImage(f);
                }}
              />
            </label>
          </div>
        )}
        {d.kind === "navidrome" && (
          <label className="ms-wide">
            {tr("User")}
            <input autoComplete="off" value={d.user} onChange={(e) => setD({ ...d, user: e.target.value })} />
            <span className="muted small">{editing ? tr("To change the login, enter the user and the password again.") : tr("Leave it empty to use an API key.")}</span>
          </label>
        )}
        {(needsKey || optionalKey(d.kind)) && (
          <label className="ms-wide">
            {d.kind === "plex" ? tr("Plex token") : d.kind === "fileflows" ? tr("Token (newer versions)") : d.kind === "navidrome" ? tr("Password, or API key") : tr("API key")}
            <input
              type="password"
              autoComplete="off"
              value={d.key}
              placeholder={editing ? tr("leave empty to keep the current one") : ""}
              onChange={(e) => setD({ ...d, key: e.target.value })}
              required={!editing && needsKey}
            />
            {k?.key && <span className="muted small">{k.key}</span>}
          </label>
        )}
        {k && (
          <div className="sp-guide ms-wide">
            <h4>
              <Icon name="book" size={16} /> {custom ? tr("What a custom app shows") : tr("Setting up {label}", { label: k.label })}
            </h4>
            <ol className="sp-steps small">
              {k.steps.map((st) => (
                <li key={st}>{st}</li>
              ))}
            </ol>
            <MediaFolders kind={d.kind} url={d.url} />
          </div>
        )}
        {(!custom || d.url.trim().startsWith("https:")) && (
          <label className="small ms-wide">
            <input type="checkbox" checked={d.insecure} onChange={(e) => setD({ ...d, insecure: e.target.checked })} /> {tr("Don't verify the TLS certificate ({value})", { value: custom ? tr("self-signed") : tr("self-signed, or Plex's plex.direct certificate on an IP address") })}
          </label>
        )}
      </div>
      {test && (
        <p className={test.ok ? "ok" : "bad"} role="status">
          {test.ok ? custom ? tr("Something answers there.") : tr("Connected{value}.", { value: test.version ? tr(": version {version}", { version: test.version }) : "" }) : tr("Didn't work: {error}", { error: sourceDiagnostic(test.error ?? "") })}
          {test.ok && test.issues && test.issues.filter((i) => i.level === "error").length > 0 && (
            <span className="muted"> {tr("It reports problems of its own; they'll show in its details.")}</span>
          )}
        </p>
      )}
      {err && <p className="error">{err}</p>}
      <div className="svc-actions">
        {(!custom || d.url.trim() !== "") && (
          <button type="button" onClick={runTest} disabled={busy !== "" || d.url.trim() === ""}>
            {busy === "test" ? tr("Testing…") : tr("Test")}
          </button>
        )}
        <button type="submit" className="primary" disabled={busy !== ""}>
          {busy === "save" ? tr("Saving…") : tr("Save")}
        </button>
        <button type="button" onClick={onCancel}>
          {tr("Cancel")}
        </button>
      </div>
    </form>
  );
}
