// Media → Library & storage (decision 0046): how much Sonarr, Radarr and the media server
// hold and how much room it takes, side by side with the NAS datasets that
// store it; what differs between them; and the torrents by state. Everything
// shown here is chosen in its settings.
import { language, tr, tn } from "./i18n";
import { rich } from "./rich";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  api,
  HttpError,
  type MediaAreaDTO,
  type MediaCategory,
  type MediaComparisonDTO,
  type MediaDiffEntry,
  type MediaDiffList,
  type MediaLibraryDTO,
  type MediaSettingsDTO,
  type MediaTorrentsDTO,
} from "./api";
import { Icon } from "./Icons";
import { SaveStatus, useSavedValue } from "./autosave";
import { appName, bytes as size, isPlayer, isWhole, nameIn, PLAYERS, plural, scanning, serverName } from "./mediaNames";
import { href } from "./route";
import { timeAgo } from "./time";
import { AdminLink, useCanEdit } from "./role";

const CATEGORIES: { id: MediaCategory; label: string }[] = [
  { id: "movies", label: tr("Movies") },
  { id: "tv", label: tr("TV shows") },
  { id: "music", label: tr("Music") },
  { id: "books", label: tr("Books") },
  { id: "downloads", label: tr("Downloads") },
];

/** The categories shown: Music and Books once an app here has to do with them, or a place was chosen for them. */
const categories = (d: MediaLibraryDTO) => CATEGORIES.filter((c) => (c.id !== "music" && c.id !== "books") || d[c.id] || d.settings.storage[c.id]);

/** What a category is counted in, the apps that count it, and what their totals' episodes are. */
const COUNTS: Record<Exclude<MediaCategory, "downloads">, { noun: "movie" | "show" | "artist" | "author"; kinds: string[]; of: "movies" | "shows" | "music" | "books"; part?: "episode" | "track" | "book"; missing: string; add: string }> = {
  movies: { noun: "movie", kinds: ["radarr", "holyarrs", ...PLAYERS], of: "movies", missing: tr("not found yet"), add: tr("Add Radarr (or HolyArrs) and your media server under Set up apps.") },
  tv: { noun: "show", kinds: ["sonarr", "holyarrs", ...PLAYERS], of: "shows", part: "episode", missing: tr("with episodes missing"), add: tr("Add Sonarr (or HolyArrs) and your media server under Set up apps.") },
  music: { noun: "artist", kinds: ["lidarr", "holyarrs"], of: "music", part: "track", missing: tr("with tracks missing"), add: tr("Add Lidarr (or HolyArrs) under Set up apps to count your artists and tracks.") },
  books: { noun: "author", kinds: ["chaptarr", "audiobookshelf"], of: "books", part: "book", missing: tr("with books missing"), add: tr("Add Audiobookshelf or Chaptarr under Set up apps to count your books.") },
};
// The card puts the number and its unit on separate lines.
function titleUnit(n: number, kind: "movie" | "show" | "artist" | "author" | "book") {
  switch (kind) {
    case "movie": return tn(n, "movie", "movies");
    case "show": return tn(n, "show", "shows");
    case "artist": return tn(n, "artist", "artists");
    case "author": return tn(n, "author", "authors");
    case "book": return tn(n, "book", "books");
  }
}

/** It plays what it counts; the others fetch it. */
const plays = (kind: string) => isPlayer(kind) || kind === "audiobookshelf";

const everyText = (m: number) => (m < 60 ? `${m} min` : m < 1440 ? `${m / 60} h` : tr("day"));

const areaName = (a: MediaAreaDTO) => `${a.name}${a.device_name ? tr(" on {deviceName}", { deviceName: a.device_name }) : ""}`;

/** The name in an area key ("<source>|<name>"). */
const keyName = (k: string) => k.slice(k.indexOf("|") + 1);

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function MediaLibrary({
  tick,
  onChanged,
  onLoggedOut,
}: {
  tick: number;
  onChanged: () => void; // settings saved: the stage cards show some of them
  onLoggedOut: () => void;
}) {
  const [d, setD] = useState<MediaLibraryDTO | null>(null);
  const [err, setErr] = useState("");
  const [settings, setSettings] = useState(false);
  const [asked, setAsked] = useState(false);
  const edits = useCanEdit();
  const fail = useCallback(
    (e: unknown) => {
      if (e instanceof HttpError && e.status === 401) onLoggedOut();
      else setErr(errText(e));
    },
    [onLoggedOut],
  );
  const load = useCallback(() => {
    api
      .mediaLibrary()
      .then((x) => (setD(x), setErr("")))
      .catch(fail);
  }, [fail]);
  useEffect(load, [load, tick]);
  // "Read now" is done when a newer reading (or failure) arrives.
  const newest = Math.max(0, ...(d?.apps ?? []).map((a) => Date.parse(a.tried_at ?? "") || 0));
  useEffect(() => setAsked(false), [newest]);

  if (!d) return err ? <p className="error">{err}</p> : <p className="muted">{tr("Loading…")}</p>;
  const off = d.settings.library_off;
  const readAt = d.apps
    .map((a) => a.read_at)
    .filter((x): x is string => !!x)
    .sort()[0];
  const readNow = () => {
    setAsked(true);
    api.readMediaLibrary().catch(fail);
  };
  // keys null: back to finding it automatically.
  const choose = (cat: MediaCategory, keys: string[] | null) => {
    const storage = { ...d.settings.storage };
    if (keys) storage[cat] = keys;
    else delete storage[cat];
    api
      .saveMediaSettings({ ...d.settings, storage })
      .then(() => (load(), onChanged()))
      .catch(fail);
  };

  return (
    <>
      <div className="ml-bar">
        <span className="muted small">
          {off
            ? tr("Reading the libraries is switched off.")
            : d.apps.length === 0
              ? tr("No app that looks after a library set up yet.")
              : tr("{value} · read every {everyText}", { value: readAt ? tr("Libraries read {timeAgo}", { timeAgo: timeAgo(readAt) }) : tr("Libraries not read yet"), everyText: everyText(d.settings.library_minutes) })}
        </span>
        {edits && !off && d.apps.length > 0 && (
          <button onClick={readNow} disabled={asked}>
            {asked ? tr("Reading…") : tr("Read now")}
          </button>
        )}
        {edits && (
          <button onClick={() => setSettings((x) => !x)} aria-expanded={settings}>
            {settings ? tr("Close settings") : tr("Settings")}
          </button>
        )}
      </div>
      {err && <p className="error">{err}</p>}
      {settings && (
        <LibrarySettings
          d={d}
          onClose={() => setSettings(false)}
          onSaved={() => {
            load();
            onChanged();
          }}
          onError={fail}
        />
      )}
      {d.apps
        .filter((a) => a.error)
        .map((a) => (
          <p className="error" key={a.name}>
            {tr("Couldn't read what {appName} holds ({value}):", { appName: appName(a.name, a.kind), value: a.tried_at ? timeAgo(a.tried_at) : tr("last try") })} {a.error}
            {a.read_at ? tr(" The figures below are from {timeAgo}.", { timeAgo: timeAgo(a.read_at) }) : ""}
          </p>
        ))}
      <div className={`ml-grid ${categories(d).length >= 4 ? "pairs" : ""}`}>
        {categories(d).map((c) => (
          <CategoryCard key={c.id} d={d} cat={c.id} label={c.label} onChoose={choose} onSettings={() => setSettings(true)} />
        ))}
      </div>
      {!off && <Differences d={d} />}
    </>
  );
}

function CategoryCard({
  d,
  cat,
  label,
  onChoose,
  onSettings,
}: {
  d: MediaLibraryDTO;
  cat: MediaCategory;
  label: string;
  onChoose: (cat: MediaCategory, keys: string[] | null) => void;
  onSettings: () => void;
}) {
  const edits = useCanEdit();
  const c = cat === "downloads" ? COUNTS.movies : COUNTS[cat];
  // Sonarr / Radarr first, then the media server: what was fetched, then what can be watched.
  const apps = d.apps.filter((a) => c.kinds.includes(a.kind) && !(isWhole(a.kind) && !a[c.of] && a.read_at)).sort((a, b) => Number(plays(a.kind)) - Number(plays(b.kind)));
  return (
    <section className="card ml-card">
      <h3>{label}</h3>
      {cat === "downloads" ? (
        <>
          {d.downloads.length === 0 && (
            <p className="muted small">{tr("No torrent counts yet. Add qBittorrent or SABnzbd under Set up apps.")}</p>
          )}
          {d.downloads.map((x) => (
            <Torrents key={x.app} app={appName(x.app, x.kind)} usenet={x.kind === "sabnzbd"} t={x.torrents} />
          ))}
        </>
      ) : d.settings.library_off ? (
        <p className="muted small">{edits ? tr("Switch library reading on in Settings to count and size what the apps hold.") : tr("What the apps hold isn't read.")}</p>
      ) : (
        <>
          {apps.length === 0 && (
            <p className="muted small">
              {edits ? c.add : tr("No app for these is set up.")}
            </p>
          )}
          <ul className="plain ml-rows">
            {apps.map((a) => {
              const t = a[c.of];
              const server = plays(a.kind);
              const own = a.kind === "audiobookshelf"; // it counts the books themselves
              const noun = own ? "book" : c.noun;
              const n = t ? (server ? t.titles : t.with_file) : 0;
              const compared = d.sections.filter((s) => s.app === a.name && s.compared && s.type === (cat === "movies" ? "movie" : "show"));
              return (
                <li key={a.name}>
                  <span className="ml-who">
                    <strong>{appName(a.name, a.kind)}</strong>
                    <small>{!server ? tr("downloaded") : compared.length > 1 ? tr("can play, in {libraries}", { libraries: compared.map((s) => s.title).join(tr(" and ")) }) : tr("can play")}</small>
                  </span>
                  {!t ? (
                    <span className="muted small ml-wait">{a.error ? tr("not read") : tr("waiting for the first read")}</span>
                  ) : (
                    <>
                      <span className="ml-n">
                        <b>{n.toLocaleString(language)}</b>
                        <small>{titleUnit(n, noun)}</small>
                      </span>
                      {(t.size > 0 || t.with_file === 0) && <span className="ml-size">{size(t.size)}</span>}
                      <span className="ml-sub">
                        {[
                          c.part && !own && plural(t.episodes, c.part),
                          !server && t.titles > t.with_file && tr("{plural} wanted in all", { plural: plural(t.titles, noun) }),
                          !server && t.missing > 0 && `${t.missing.toLocaleString(language)} ${c.missing}`,
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </span>
                    </>
                  )}
                </li>
              );
            })}
          </ul>
        </>
      )}
      <OnNAS d={d} cat={cat} onChoose={onChoose} onSettings={onSettings} />
    </section>
  );
}

const KIND: Record<MediaAreaDTO["kind"], string> = {
  dataset: tr("dataset"),
  share: tr("share"),
  volume: tr("volume"),
  array: tr("array"),
  pool: tr("pool"),
};

/** What an area takes, next to the room left beside it. */
function AreaBar({ a }: { a: MediaAreaDTO }) {
  const snapshots = Math.min(a.snapshots ?? 0, a.used);
  const all = a.used + (a.available ?? 0);
  return (
    <span className="ml-split">
      {!!a.available && all > 0 && (
        <span className="ml-meter" aria-hidden="true">
          <i className="files" style={{ width: `${((a.used - snapshots) / all) * 100}%` }} />
          <i className="snaps" style={{ width: `${(snapshots / all) * 100}%` }} />
        </span>
      )}
      <span className="muted">
        {snapshots > 0 ? tr("{size} of files · {size2} of snapshots", { size: size(a.used - snapshots), size2: size(snapshots) }) : tr("{size} used", { size: size(a.used) })}
        {!!a.available && tr(" · {size} free", { size: size(a.available) })}
      </span>
    </span>
  );
}

// The category's size as the NAS counts it: found automatically, or chosen.
function OnNAS({
  d,
  cat,
  onChoose,
  onSettings,
}: {
  d: MediaLibraryDTO;
  cat: MediaCategory;
  onChoose: (cat: MediaCategory, keys: string[] | null) => void;
  onSettings: () => void;
}) {
  const edits = useCanEdit();
  const s = d.storage[cat];
  if (!s) return null;
  const areas = new Map(d.areas.map((a) => [a.key, a]));
  const holder = (a: MediaAreaDTO) => d.areas.find((x) => x.source === a.source && x.name === a.in);
  const picks = s.picks.flatMap((p) => {
    const a = areas.get(p.key);
    return a ? [{ ...p, a }] : [];
  });
  const readAt = picks
    .map((p) => p.a.read_at)
    .filter((x): x is string => !!x)
    .sort()[0];
  const nothing = picks.length === 0 && s.ambiguous.length === 0;
  return (
    <div className="ml-nas">
      <div className="ml-nas-head">
        <span>{tr("On the NAS")}</span>
        {s.counted > 0 && <span className="ml-size">{size(s.used)}</span>}
      </div>
      {picks.length > 0 && (
        <ul className="plain">
          {picks.map(({ a, inside, nested }) => {
            const on = a.in ? holder(a) : undefined;
            return (
              <li key={a.key} className={inside ? "ml-aside" : ""}>
                {inside ? (
                  // A folder has no size of its own: say so once, quietly.
                  <span className="muted" title={a.unsized ? undefined : tr("Everything in {name} takes {size}", { name: a.name, size: size(a.used) })}>
                    {rich("Not counted: a folder inside {label}, which has no size of its own.", { label: <span className="mono">{areaName(a)}</span> })}
                  </span>
                ) : (
                  <span className="mono">{areaName(a)}</span>
                )}
                {nested && !inside && <span className="muted">{tr("counted in its parent")}</span>}
                {!inside && !nested && !a.unsized && <AreaBar a={a} />}
                {!inside && a.unsized && (
                  <span className="muted ml-split">
                    {tr("The NAS gives this {value} no size of its own.", { value: KIND[a.kind] })}
                    {on && tr(" Its {value} {name} takes {size} for everything on it.", { value: KIND[on.kind], name: on.name, size: size(on.used) })}
                  </span>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {s.ambiguous.map((m) => (
        <div className="small ml-suggest" key={m.folder}>
          <p>
            {rich("Several places could hold {folder}.", { folder: <span className="mono">{m.folder}</span> })}{edits && tr(" Which is it?")}
          </p>
          <div className="ml-actions">
            {m.keys.map((k) => {
              const a = areas.get(k);
              return (
                a && (
                  <button key={k} disabled={!edits} onClick={() => onChoose(cat, [...new Set([...picks.filter((p) => !p.inside).map((p) => p.key), k])])}>
                    {areaName(a)} {a.unsized ? "" : `(${size(a.used)})`}
                  </button>
                )
              );
            })}
          </div>
        </div>
      ))}
      {nothing &&
        (d.areas.length === 0 ? (
          <p className="small muted">
            {rich("No NAS sizes yet. Add a TrueNAS, Unraid, Synology, QNAP or UniFi NAS on the {link}: this fills in by itself after its first scan.", { link: <AdminLink to={{ page: "sources", add: "storage" }}>{tr("Sources page")}</AdminLink> })}
          </p>
        ) : !s.auto ? (
          <p className="small muted">{tr("Nothing chosen.")}</p>
        ) : (
          <p className="small muted">
            {s.unmatched.length > 0
              ? tr("Nothing on the NAS matches {unmatched}.", { unmatched: s.unmatched.join(", ") })
              : tr("No app says where this is kept yet.")}
          </p>
        ))}
      {!nothing && s.unmatched.length > 0 && <p className="small muted">{tr("Not found on the NAS: {unmatched}.", { unmatched: s.unmatched.join(", ") })}</p>}
      {s.gone.length > 0 && <p className="small bad">{tr("No longer on the NAS: {gone}.", { gone: s.gone.map(keyName).join(", ") })}</p>}
      {d.areas.length > 0 && (
        <p className="muted small">
          <span title={picks.map((p) => p.why && `${p.a.name}: ${p.why}`).filter(Boolean).join("\n")}>
            {s.auto ? tr("Found automatically") : tr("Chosen by you")}
          </span>
          {readAt && tr(" · read {timeAgo}", { timeAgo: timeAgo(readAt) })}
          {edits && (
            <>
              {" · "}
              <button className="linklike" onClick={onSettings}>
                {tr("change")}
              </button>
            </>
          )}
          {edits && !s.auto && (
            <>
              {" · "}
              <button className="linklike" onClick={() => onChoose(cat, null)}>
                {tr("find automatically")}
              </button>
            </>
          )}
        </p>
      )}
    </div>
  );
}

// Torrent states in the order shown; the first three always.
const STATES: { key: keyof MediaTorrentsDTO; label: string; bad?: boolean; always?: boolean; help: string }[] = [
  { key: "downloading", label: tr("downloading"), always: true, help: tr("data is coming in right now") },
  { key: "stalled", label: tr("stalled"), bad: true, always: true, help: tr("wants data, but nobody is sending it") },
  { key: "completed", label: tr("completed"), always: true, help: tr("fully downloaded, whatever it is doing now") },
  { key: "seeding", label: tr("seeding"), help: tr("complete and shared") },
  { key: "queued", label: tr("queued"), help: tr("waiting its turn") },
  { key: "stopped", label: tr("stopped"), help: tr("paused or stopped") },
  { key: "metadata", label: tr("metadata"), help: tr("still fetching what the torrent holds") },
  { key: "checking", label: tr("checking"), help: tr("checking, allocating or moving files") },
  { key: "errored", label: tr("errored"), bad: true, help: tr("an error, or files are missing") },
  { key: "other", label: tr("other"), help: tr("a state Rackward doesn't know") },
];

// SABnzbd has a queue, not torrents: nothing is shared, stalls or stays once it is done.
const USENET: typeof STATES = [
  { key: "downloading", label: tr("downloading"), always: true, help: tr("data is coming in right now; SABnzbd takes one at a time") },
  { key: "queued", label: tr("queued"), always: true, help: tr("waiting its turn") },
  { key: "checking", label: tr("unpacking"), always: true, help: tr("checking, repairing or unpacking") },
  { key: "stopped", label: tr("paused"), help: tr("paused") },
];

function Torrents({ app, usenet, t }: { app: string; usenet: boolean; t: MediaTorrentsDTO }) {
  return (
    <div className="ml-torrents">
      <div className="ml-who">
        <strong>{app}</strong>
        <small>{plural(t.total, usenet ? "download" : "torrent")}</small>
      </div>
      <div className="ml-states">
        {(usenet ? USENET : STATES).filter((s) => s.always || (t[s.key] as number) > 0).map((s) => (
          <div key={s.key} className={`mp-fig ${s.bad && (t[s.key] as number) > 0 ? "bad" : ""}`} title={s.help}>
            <span className="v">{(t[s.key] as number).toLocaleString(language)}</span>
            <span className="l">{s.label}</span>
          </div>
        ))}
      </div>
      <p className="muted small">
        {usenet
          ? t.size > t.done
            ? tr("{size} still to download", { size: size(t.size - t.done) })
            : tr("Nothing left to download")
          : tr("{size} in completed torrents{value}", { size: size(t.completed_size), value: t.size - t.done > t.size / 1000 ? tr(" · {size} still to download", { size: size(t.size - t.done) }) : "" })}
      </p>
    </div>
  );
}

const LISTS: { key: MediaDiffList; title: (arr: string, server: string) => string; help: (arr: string, server: string) => string; bad?: boolean }[] = [
  {
    key: "missing_in_plex",
    title: (_, server) => tr("Downloaded, but not in {server}", { server }),
    help: (arr, server) =>
      tr("{arr} has a file that {server} doesn't list. Check that one of its libraries includes the folder shown, then scan it. Something imported just now may not be scanned yet.", { arr, server }),
    bad: true,
  },
  {
    key: "episodes",
    title: () => tr("Different episode counts"),
    help: (arr, server) => tr("{arr} and {server} have the show with a different number of episodes. Fewer in {server}: scan the library. More: {arr} may need a rescan of the show.", { arr, server }),
    bad: true,
  },
  {
    key: "no_file_in_arr",
    title: (arr, server) => tr("In {server}, but {arr} says it isn't downloaded", { server, arr }),
    help: (arr) => tr("Rescan it in {arr}, or check that its path there is where the file really is.", { arr }),
    bad: true,
  },
  {
    key: "only_in_plex",
    title: (arr, server) => tr("In {server} only: {arr} doesn't list it", { server, arr }),
    help: (_, server) => tr("Added by hand, removed from the app, or matched to a different title in {server}. Leave a library out in Settings if the apps aren't meant to manage it.", { server }),
  },
  {
    key: "duplicates",
    title: (_, server) => tr("Listed twice in one {server} library", { server }),
    help: (_, server) => tr("{server} shows the same title as two entries. Merge them there, or remove the extra copy.", { server }),
  },
];

function Differences({ d }: { d: MediaLibraryDTO }) {
  if (d.apps.every((a) => ["lidarr", "chaptarr", "audiobookshelf"].includes(a.kind))) return null; // music and books aren't compared
  const has = (k: string) => d.apps.some((a) => a.kind === k);
  const fetchers = !has("holyarrs") ? tr("Sonarr and Radarr") : has("sonarr") || has("radarr") ? tr("Sonarr, Radarr, and HolyArrs") : "HolyArrs";
  return (
    <section className="card">
      <h3>{tr("What {serverName} shows of it", { serverName: serverName(d.apps) })}</h3>
      <p className="muted small">{tr("Titles {fetchers} downloaded, checked against the libraries in {serverName}.", { fetchers, serverName: serverName(d.apps) })}</p>
      {d.comparisons.length === 0 && (
        <p className="muted small">
          {!d.apps.some((a) => isPlayer(a.kind))
            ? tr("Add your media server (Plex, Emby, Jellyfin or Tofa) under Set up apps to compare.")
            : !has("radarr") && !has("sonarr") && !has("holyarrs")
              ? tr("Add Radarr, Sonarr, or HolyArrs under Set up apps to compare.")
              : tr("Nothing to compare yet: both sides have to be read first, and at least one library of the media server has to be included (Settings).")}
        </p>
      )}
      {d.comparisons.map((c) => (
        <Compared key={c.type + c.plex} c={c} apps={d.apps} />
      ))}
    </section>
  );
}

function Compared({ c, apps }: { c: MediaComparisonDTO; apps: MediaLibraryDTO["apps"] }) {
  const arr = c.arrs.map((x) => nameIn(apps, x)).join(" + ");
  const server = nameIn(apps, c.plex);
  const noun = c.type === "movie" ? "movie" : "show";
  const total = (k: MediaDiffList) => c[k].length + (c.more[k] ?? 0);
  const scan = scanning(apps.find((a) => a.name === c.plex)?.scan);
  const differ = LISTS.filter((l) => total(l.key) > 0);
  return (
    <div className="ml-cmp">
      <h4>
        {c.type === "movie" ? tr("Movies") : tr("TV shows")} <span className="muted">· {tr("{arr} and {server}", { arr, server })}</span>
      </h4>
      <p className="small">
        <strong>
          {tr("{matched} of {arrHas}", { matched: c.matched.toLocaleString(language), arrHas: c.arr_has.toLocaleString(language) })}
        </strong>{" "}
        {noun === "movie" ? tr("downloaded movies are in {server}", { server }) : tr("downloaded shows are in {server}", { server })}
        <span className="muted" title={tr("Read {timeAgo}", { timeAgo: timeAgo(c.read_at) })}>
          {" "}
          ({c.sections.length === 1 ? tr("library") : tr("libraries")} {c.sections.join(", ")}: {plural(c.plex_has, noun)})
        </span>
      </p>
      {scan && (
        <p className="small">
          <strong>
            {tr("{server} is {scan}.", { server, scan })}
          </strong>{" "}
          {tr("What it hasn't reached yet is listed as missing.")}
        </p>
      )}
      {differ.length === 0 && <p className="ml-same small">{tr("✓ Everything matches.")}</p>}
      {differ.map((l) => (
        <details key={l.key} className={`ml-diff ${l.bad ? "ml-warn" : ""}`}>
          <summary>
            <span className="ml-count">{total(l.key).toLocaleString(language)}</span> {l.title(arr, server)}
          </summary>
          <p className="muted small">{l.help(arr, server)}</p>
          <DiffTable list={c[l.key]} apps={apps} arr={arr} server={server} episodes={l.key === "episodes"} showWhere={l.key !== "episodes"} />
          {(c.more[l.key] ?? 0) > 0 && <p className="muted small">{tr("…and {value} more.", { value: c.more[l.key]!.toLocaleString(language) })}</p>}
        </details>
      ))}
    </div>
  );
}

function DiffTable({ list, apps, arr, server, episodes, showWhere }: {
  list: MediaDiffEntry[];
  arr: string;
  server: string;
  apps: MediaLibraryDTO["apps"];
  episodes: boolean;
  showWhere: boolean;
}) {
  return (
    <div className="ml-scroll">
      <table className="tbl no-stack">
        <thead>
          <tr>
            <th>{tr("Title")}</th>
            {showWhere && <th>{tr("Where")}</th>}
            {episodes && <th className="num">{arr}</th>}
            {episodes && <th className="num">{server}</th>}
          </tr>
        </thead>
        <tbody>
          {list.map((e, i) => (
            <tr key={i}>
              <td>
                {e.title}
                {e.year ? ` (${e.year})` : ""}
              </td>
              {showWhere && (
                <td className="small muted">
                  <span className="ml-where">
                    {nameIn(apps, e.app)}
                    {e.where ? ` · ${e.where}` : ""}
                  </span>
                </td>
              )}
              {episodes && <td className="num">{e.arr ?? 0}</td>}
              {episodes && <td className="num">{e.plex ?? 0}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function LibrarySettings({
  d,
  onClose,
  onSaved,
  onError,
}: {
  d: MediaLibraryDTO;
  onClose: () => void;
  onSaved: () => void;
  onError: (e: unknown) => void;
}) {
  const [s, setS] = useState<MediaSettingsDTO>(d.settings);
  // Saves by itself (decision 0075).
  const saver = useSavedValue(s, async (v) => {
    await api.saveMediaSettings(v);
    onSaved();
  }, { delay: 600 });
  const save = (e: FormEvent) => {
    e.preventDefault();
    void saver.flush().then(() => (saver.state === "error" ? onError(new Error(saver.error)) : onClose()));
  };
  const toggle = (list: string[], x: string, on: boolean) => (on ? [...list.filter((v) => v !== x), x] : list.filter((v) => v !== x));
  return (
    <form className="card ml-settings" onSubmit={save}>
      <h3>{tr("Library and storage settings")}</h3>
      <h4>{tr("Reading the libraries")}</h4>
      <label className="ml-check">
        <input type="checkbox" checked={!s.library_off} onChange={(e) => setS({ ...s, library_off: !e.target.checked })} />
        {tr("Count and compare what Sonarr, Radarr, Lidarr, Chaptarr, HolyArrs and the media server hold")}
      </label>
      <label className="ml-check">
        {tr("Read it every")}
        <select
          value={s.library_minutes}
          disabled={s.library_off}
          onChange={(e) => setS({ ...s, library_minutes: Number(e.target.value) })}
        >
          {d.intervals.map((m) => (
            <option key={m} value={m}>
              {everyText(m)}
            </option>
          ))}
        </select>
      </label>
      <p className="muted small">{tr("The whole library is read each time. With a very large one, read it less often.")}</p>

      <h4>{tr("Media server libraries to compare")}</h4>
      {d.sections.length === 0 ? (
        <p className="muted small">{tr("They show up here after the media server's libraries are first read.")}</p>
      ) : (
        d.sections.map((x) => (
          <label className="ml-check" key={x.id + x.type}>
            <input
              type="checkbox"
              checked={!s.skip_sections.includes(x.id)}
              onChange={(e) => setS({ ...s, skip_sections: toggle(s.skip_sections, x.id, !e.target.checked) })}
            />
            {x.title}
            <span className="muted small">
              {nameIn(d.apps, x.app)} · {plural(x.totals.titles, x.type === "movie" ? "movie" : "show")}
              {(x.totals.size > 0 || x.totals.with_file === 0) && ` · ${size(x.totals.size)}`}
            </span>
          </label>
        ))
      )}

      <h4>{tr("Where it's stored on the NAS")}</h4>
      {d.areas.length === 0 ? (
        <p className="muted small">
          {rich("No NAS sizes read yet. Add a TrueNAS, Unraid, Synology, QNAP or UniFi NAS on the {link}; this then fills in by itself.", { link: <a href={href({ page: "sources", add: "storage" })}>{tr("Sources page")}</a> })}
        </p>
      ) : (
        <>
          <p className="muted small">
            {rich("Found automatically from the folders Radarr, Sonarr, Lidarr, Chaptarr, HolyArrs, Audiobookshelf, the media server and the download client use. Untick {label} to pick yourself. A plain folder inside a dataset or share has no size of its own.", { label: <em>{tr("automatic")}</em> })}
          </p>
          <div className="ml-pickers">
            {categories(d).map((c) => {
              const chosen = s.storage[c.id];
              const auto = chosen === undefined;
              const found = d.storage[c.id]?.auto ? d.storage[c.id]!.picks.filter((p) => !p.inside).map((p) => p.key) : [];
              const on = chosen ?? found;
              const set = (keys: string[] | null) => {
                const storage = { ...s.storage };
                if (keys) storage[c.id] = keys;
                else delete storage[c.id];
                setS({ ...s, storage });
              };
              // Ticked first, then by name.
              const rank = (a: MediaAreaDTO) => ((d.settings.storage[c.id] ?? found).includes(a.key) ? 0 : 1);
              const gone = on.filter((k) => !d.areas.some((a) => a.key === k));
              return (
                <fieldset key={c.id}>
                  <legend>{c.label}</legend>
                  <label className="ml-check ml-auto">
                    <input type="checkbox" checked={auto} onChange={(e) => set(e.target.checked ? null : on)} />
                    {tr("automatic")}
                  </label>
                  {gone.map((k) => (
                    <label className="ml-check" key={k}>
                      <input type="checkbox" checked onChange={() => set(toggle(on, k, false))} />
                      <span className="mono small">{keyName(k)}</span>
                      <span className="bad small">{tr("no longer on the NAS")}</span>
                    </label>
                  ))}
                  {[...d.areas]
                    .sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name))
                    .map((a) => (
                      <label className="ml-check ml-area" key={a.key}>
                        <input type="checkbox" disabled={auto} checked={on.includes(a.key)} onChange={(e) => set(toggle(on, a.key, e.target.checked))} />
                        <span className="mono small">{a.name}</span>
                        <span className="muted small">
                          {KIND[a.kind]} · {a.unsized ? tr("no size") : size(a.used)}
                          {a.device_name ? ` · ${a.device_name}` : ""}
                        </span>
                      </label>
                    ))}
                </fieldset>
              );
            })}
          </div>
        </>
      )}
      {d.areas.length > 0 && (
        <p className="muted small ml-hint">
          <Icon name="health" size={14} /> {tr("Sizes are read with health, every 15 minutes unless changed in config.yaml.")}
        </p>
      )}
      <div className="svc-actions">
        <button type="submit" className="primary">
          {tr("Done")}
        </button>
        <SaveStatus state={saver.state} error={saver.error} />
      </div>
    </form>
  );
}
