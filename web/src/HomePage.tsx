// Start page (M10, decision 0024): every web app Rackward found, with its own
// icon and live status, grouped by kind or by device. Edit mode renames,
// hides, pins and moves tiles and adds links; the choices are stored on the
// server and never overwritten by discovery.
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import { api, HttpError, type HomeData, type HomeTile } from "./api";
import { Icon } from "./Icons";
import { PageBar } from "./Shell";
import { fmtPct } from "./ServicesPage";
import { href } from "./route";
import { useStream } from "./useStream";

type GroupBy = "category" | "device";

function load(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}
function save(key: string, v: string) {
  try {
    localStorage.setItem(key, v);
  } catch {
    /* storage blocked: lasts for this page only */
  }
}

/** A stable hue per name, for tiles without an icon. */
function hue(s: string): number {
  let h = 0;
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return h % 360;
}

function initials(name: string): string {
  const words = name.replace(/[·:].*$/, "").trim().split(/[\s\-_.]+/).filter(Boolean);
  if (words.length >= 2) return (words[0]![0]! + words[1]![0]!).toUpperCase();
  return (words[0] ?? name).slice(0, 2).replace(/^./, (c) => c.toUpperCase());
}

function TileIcon({ t }: { t: HomeTile }) {
  const [broken, setBroken] = useState(false);
  useEffect(() => setBroken(false), [t.icon_hash]);
  if (t.icon_key && !broken) {
    return (
      <span className="tile-icon">
        <img src={api.homeIconURL(t.icon_key, t.icon_hash)} alt="" loading="lazy" onError={() => setBroken(true)} />
      </span>
    );
  }
  const name = t.app_name || t.name;
  return (
    <span className="tile-icon tile-letter" style={{ background: `hsl(${hue(name)} 52% 44%)` }} aria-hidden="true">
      {t.kind === "link" ? <Icon name="external" size={20} /> : initials(name)}
    </span>
  );
}

function statusLabel(t: HomeTile): string {
  switch (t.status) {
    case "up":
      return "up";
    case "down":
      return "down";
    case "paused":
      return "check paused";
    case "":
      return "";
    default:
      return "not checked yet";
  }
}

function tileTitle(t: HomeTile): string {
  const parts = [t.name];
  if (t.app_name && t.app_name !== t.name) parts.push(t.app_name);
  const s = statusLabel(t);
  if (s) parts.push(s + (t.uptime_24h !== null ? `, ${fmtPct(t.uptime_24h)} in 24 h` : ""));
  if (t.latency_ms !== null && t.status === "up") parts.push(`${Math.round(t.latency_ms)} ms`);
  if (t.insecure) parts.push("certificate not verified");
  for (const a of t.also ?? []) parts.push(`also ${a.label}: ${a.url}`);
  return parts.join("\n");
}

function matches(t: HomeTile, q: string): boolean {
  if (!q) return true;
  const hay = [t.name, t.app_name, t.device_name, t.address, t.category, t.url].join(" ").toLowerCase();
  return q
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => hay.includes(w));
}

interface Group {
  name: string;
  tiles: HomeTile[];
}

function groupTiles(tiles: HomeTile[], by: GroupBy, cats: string[]): Group[] {
  const m = new Map<string, HomeTile[]>();
  for (const t of tiles) {
    const g = by === "category" ? t.category || "Other" : t.kind === "link" ? "Links" : t.device_name || "Other";
    if (!m.has(g)) m.set(g, []);
    m.get(g)!.push(t);
  }
  const groups = [...m.entries()].map(([name, ts]) => ({ name, tiles: ts }));
  const idx = (n: string) => {
    const i = cats.indexOf(n);
    return i < 0 ? cats.length - 0.5 : i; // custom groups before "Other"'s neighbours at the end
  };
  if (by === "category") groups.sort((a, b) => idx(a.name) - idx(b.name) || a.name.localeCompare(b.name));
  else groups.sort((a, b) => (a.name === "Links" ? 1 : b.name === "Links" ? -1 : a.name.localeCompare(b.name)));
  return groups;
}

function TileEditor({ t, cats, onClose, onSaved }: {
  t: HomeTile;
  cats: string[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [name, setName] = useState(t.renamed || t.kind === "link" ? t.name : "");
  const [cat, setCat] = useState(t.category);
  const [url, setUrl] = useState(t.url);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const allCats = cats.includes(t.category) ? cats : [...cats, t.category];

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      await api.saveTile(t.key, {
        name,
        category: cat !== t.category || t.custom_category ? cat : "",
        url: t.kind === "link" ? url : undefined,
        hidden: t.kind !== "link" && t.hidden === !!t.auto_hidden ? null : t.hidden,
        pinned: t.pinned,
      });
      onSaved();
      onClose();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not save.");
    } finally {
      setBusy(false);
    }
  };
  const reset = async () => {
    setBusy(true);
    try {
      await api.resetTile(t.key);
      onSaved();
      onClose();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not reset.");
      setBusy(false);
    }
  };

  return (
    <form className="tile-editor" onSubmit={submit} onClick={(e) => e.stopPropagation()}>
      <label>
        Name
        <input value={name} onChange={(e) => setName(e.target.value)} placeholder={t.app_name || t.name} autoFocus maxLength={80} />
      </label>
      {t.kind === "link" && (
        <label>
          Address
          <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://" required maxLength={2000} />
        </label>
      )}
      <label>
        Group
        <select value={cat} onChange={(e) => setCat(e.target.value)}>
          {allCats.map((c) => (
            <option key={c}>{c}</option>
          ))}
        </select>
      </label>
      {err && <p className="error small">{err}</p>}
      <div className="tile-editor-actions">
        <button type="submit" className="primary" disabled={busy}>
          Save
        </button>
        <button type="button" onClick={onClose}>
          Cancel
        </button>
        <span className="spacer" />
        <button type="button" className={t.kind === "link" ? "danger" : ""} onClick={reset} disabled={busy}
          title={t.kind === "link" ? "Remove this link" : "Forget every change to this tile"}>
          {t.kind === "link" ? "Remove" : "Reset"}
        </button>
      </div>
    </form>
  );
}

function Tile({ t, edit, cats, first, last, onMove, onChanged, onError }: {
  t: HomeTile;
  edit: boolean;
  cats: string[];
  first: boolean;
  last: boolean;
  onMove: (t: HomeTile, dir: -1 | 1) => void;
  onChanged: () => void;
  onError: (msg: string) => void;
}) {
  const [editing, setEditing] = useState(false);
  const dot = t.status === "up" ? "up" : t.status === "down" ? "down" : t.status ? "gone" : "";
  const sub = [t.device_name, t.address].filter((x, i, a) => x && a.indexOf(x) === i).join(" · ");

  const toggle = async (field: "pinned" | "hidden") => {
    const next = { ...t, [field]: !t[field] };
    try {
      await api.saveTile(t.key, {
        name: t.renamed || t.kind === "link" ? t.name : "",
        category: t.custom_category || t.kind === "link" ? t.category : "",
        url: t.kind === "link" ? t.url : undefined,
        hidden: next.hidden === !!t.auto_hidden && t.kind !== "link" ? null : next.hidden,
        pinned: next.pinned,
      });
      onChanged();
    } catch (x) {
      onError(x instanceof HttpError ? x.message : "Could not save.");
    }
  };

  const body = (
    <>
      <TileIcon t={t} />
      <span className="tile-text">
        <span className="tile-name">{t.name}</span>
        <span className="tile-sub">{sub || t.url}</span>
      </span>
      {dot && <span className={`dot dot-${dot}`} aria-label={statusLabel(t)} />}
    </>
  );

  if (!edit) {
    return (
      <a className={`tile tile-${t.status || "link"}`} href={t.url} target="_blank" rel="noopener noreferrer" title={tileTitle(t)}>
        {body}
        {t.uptime_24h !== null && t.status === "down" && <span className="tile-badge">down</span>}
      </a>
    );
  }
  return (
    <div className={`tile tile-edit tile-${t.status || "link"} ${t.hidden ? "tile-hidden" : ""}`} title={tileTitle(t)}>
      <div className="tile-row">{body}</div>
      <div className="tile-tools">
        <button className="icon-btn ghost" onClick={() => onMove(t, -1)} disabled={first} aria-label="Move left" title="Move left">
          <Icon name="arrowLeft" size={15} />
        </button>
        <button className="icon-btn ghost" onClick={() => onMove(t, 1)} disabled={last} aria-label="Move right" title="Move right">
          <Icon name="arrowRight" size={15} />
        </button>
        <span className="spacer" />
        <button className="icon-btn ghost" aria-pressed={t.pinned} onClick={() => toggle("pinned")} title={t.pinned ? "Unpin" : "Pin to Favorites"} aria-label={t.pinned ? "Unpin" : "Pin"}>
          <Icon name="pin" size={15} />
        </button>
        <button className="icon-btn ghost" onClick={() => toggle("hidden")} title={t.hidden ? "Show" : "Hide"} aria-label={t.hidden ? "Show" : "Hide"}>
          <Icon name={t.hidden ? "eye" : "eyeOff"} size={15} />
        </button>
        <button className="icon-btn ghost" onClick={() => setEditing(true)} title="Rename, regroup" aria-label="Edit">
          <Icon name="edit" size={15} />
        </button>
      </div>
      {editing && <TileEditor t={t} cats={cats} onClose={() => setEditing(false)} onSaved={onChanged} />}
    </div>
  );
}

function AddLink({ cats, onDone }: { cats: string[]; onDone: () => void }) {
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const [cat, setCat] = useState("Other");
  const [pinned, setPinned] = useState(false);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      await api.addLink({ name, url, category: cat, pinned });
      setName("");
      setUrl("");
      onDone();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not add the link.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="card home-add" onSubmit={submit}>
      <h3>Add a link</h3>
      <div className="home-add-row">
        <label>
          Name
          <input value={name} onChange={(e) => setName(e.target.value)} required maxLength={80} placeholder="Router admin" />
        </label>
        <label className="grow">
          Address
          <input value={url} onChange={(e) => setUrl(e.target.value)} required maxLength={2000} placeholder="https://10.0.0.1" />
        </label>
        <label>
          Group
          <select value={cat} onChange={(e) => setCat(e.target.value)}>
            {cats.map((c) => (
              <option key={c}>{c}</option>
            ))}
          </select>
        </label>
        <label className="check">
          <input type="checkbox" checked={pinned} onChange={(e) => setPinned(e.target.checked)} /> Favorite
        </label>
        <button type="submit" className="primary" disabled={busy}>
          Add
        </button>
      </div>
      {err && <p className="error small">{err}</p>}
    </form>
  );
}

export function HomePage({ defaultPage, onDefaultPage, onLoggedOut }: {
  defaultPage: "map" | "home";
  onDefaultPage: (p: "map" | "home") => void;
  onLoggedOut: () => void;
}) {
  const [data, setData] = useState<HomeData | null>(null);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const [by, setBy] = useState<GroupBy>(() => (load("rackward.home.group") === "device" ? "device" : "category"));
  const [edit, setEdit] = useState(false);
  const [showHidden, setShowHidden] = useState(false);
  const search = useRef<HTMLInputElement>(null);

  const reload = useCallback(() => {
    api
      .home()
      .then((d) => (setData(d), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : "Could not load the start page.");
      });
  }, [onLoggedOut]);
  useEffect(reload, [reload]);
  // "N things need updating" (M19): from the Updates page's count.
  const [outdated, setOutdated] = useState(0);
  const reloadUpdates = useCallback(() => {
    api
      .updates()
      .then((u) => setOutdated(u.summary.outdated))
      .catch(() => undefined);
  }, []);
  useEffect(reloadUpdates, [reloadUpdates]);
  const stream = useStream({
    onEvents: reload,
    onCycle: () => (reload(), reloadUpdates()),
    onChecks: reload,
    onHome: reload,
    onUpdates: reloadUpdates,
    onError: () => undefined,
  });

  // "/" focuses the search.
  useEffect(() => {
    const k = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (e.key === "/" && !(el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT"))) {
        e.preventDefault();
        search.current?.focus();
      }
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, []);

  const pickGroup = (g: GroupBy) => {
    setBy(g);
    save("rackward.home.group", g);
  };

  const cats = data?.categories ?? [];
  const tiles = useMemo(() => data?.tiles ?? [], [data]);
  const shown = tiles.filter((t) => !t.hidden && matches(t, q));
  const hidden = tiles.filter((t) => t.hidden && matches(t, q));
  const pinned = shown.filter((t) => t.pinned);
  const groups = groupTiles(
    shown.filter((t) => !t.pinned),
    by,
    cats,
  );

  const move = async (t: HomeTile, dir: -1 | 1) => {
    const list = t.pinned ? pinned : groups.find((g) => g.tiles.some((x) => x.key === t.key))?.tiles ?? [];
    const i = list.findIndex((x) => x.key === t.key);
    const j = i + dir;
    if (i < 0 || j < 0 || j >= list.length) return;
    // The new order of every tile: the page as shown, with the two swapped.
    const flat = [...pinned, ...groups.flatMap((g) => g.tiles), ...tiles.filter((x) => x.hidden || !matches(x, q))];
    const a = flat.findIndex((x) => x.key === t.key);
    const b = flat.findIndex((x) => x.key === list[j]!.key);
    [flat[a], flat[b]] = [flat[b]!, flat[a]!];
    try {
      await api.orderTiles(flat.map((x) => x.key));
      reload();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not move the tile.");
    }
  };

  const makeDefault = async (p: "map" | "home") => {
    try {
      await api.saveSettings({ default_page: p });
      onDefaultPage(p);
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not save.");
    }
  };
  const refresh = async () => {
    try {
      await api.refreshHome();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not start reading.");
    }
  };
  const onSearchKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape") setQ("");
    if (e.key === "Enter") {
      const first = pinned[0] ?? groups[0]?.tiles[0];
      if (first && !edit) window.open(first.url, "_blank", "noopener,noreferrer");
    }
  };

  const grid = (list: HomeTile[]) => (
    <div className="tile-grid">
      {list.map((t, i) => (
        <Tile key={t.key} t={t} edit={edit} cats={cats} first={i === 0} last={i === list.length - 1} onMove={move}
          onChanged={reload} onError={setErr} />
      ))}
    </div>
  );

  const s = data?.summary;
  return (
    <div className="page">
      <PageBar stream={stream} current="home" />
      <main className="page-body home">
        <header className="dev-head">
          <div className="dev-head-text">
            <h1>Home</h1>
            {s && (
              <div className="muted dev-head-sub">
                {shown.length} apps
                {s.up > 0 && <> · <span className="good">{s.up} up</span></>}
                {s.down > 0 && <> · <span className="bad">{s.down} down</span></>}
                {outdated > 0 && (
                  <>
                    {" · "}
                    <a className="warn-text" href={href({ page: "updates" })}>
                      {outdated} {outdated === 1 ? "thing needs" : "things need"} updating
                    </a>
                  </>
                )}
              </div>
            )}
          </div>
          <div className="dev-head-actions">
            <label className="home-search">
              <Icon name="search" size={16} />
              <input ref={search} type="search" value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={onSearchKey}
                placeholder="Search apps  /" aria-label="Search apps" />
            </label>
            <span className="seg" role="group" aria-label="Group by">
              <button aria-pressed={by === "category"} onClick={() => pickGroup("category")}>
                Kind
              </button>
              <button aria-pressed={by === "device"} onClick={() => pickGroup("device")}>
                Device
              </button>
            </span>
            <button aria-pressed={edit} onClick={() => setEdit(!edit)}>
              <Icon name={edit ? "close" : "edit"} size={15} /> {edit ? "Done" : "Edit"}
            </button>
          </div>
        </header>

        {err && <p className="error">{err}</p>}

        {defaultPage !== "home" && data && tiles.length > 0 && !edit && (
          <div className="home-hint">
            <span>Open Rackward on this page instead of the map?</span>
            <button className="primary" onClick={() => makeDefault("home")}>
              Make this my start page
            </button>
          </div>
        )}

        {edit && (
          <div className="home-hint">
            <span className="muted">
              Rename, regroup, pin, hide or move tiles. Your changes stay when Rackward scans again.
            </span>
            <span className="spacer" />
            {data?.identify && (
              <button onClick={refresh} title="Read every app's page and icon again">
                <Icon name="refresh" size={15} /> Read apps again
              </button>
            )}
            {defaultPage === "home" ? (
              <button onClick={() => makeDefault("map")}>Open on the map instead</button>
            ) : (
              <button onClick={() => makeDefault("home")}>Make this my start page</button>
            )}
          </div>
        )}
        {edit && <AddLink cats={cats} onDone={reload} />}

        {data && tiles.length === 0 && (
          <section className="card home-empty">
            <h3>No web apps found yet</h3>
            <p className="muted">
              Rackward finds web apps on your running VMs and containers, and adds your sources' own pages. Add a
              source on the <a href={href({ page: "sources" })}>Sources</a> page, or wait for the first scan to
              finish. You can also add a link by hand under <b>Edit</b>.
            </p>
          </section>
        )}
        {data && tiles.length > 0 && shown.length === 0 && q && <p className="muted">Nothing matches “{q}”.</p>}

        {pinned.length > 0 && (
          <section className="home-group">
            <h2>
              <Icon name="pin" size={15} /> Favorites
            </h2>
            {grid(pinned)}
          </section>
        )}
        {groups.map((g) => (
          <section className="home-group" key={g.name}>
            <h2>
              {g.name} <span className="count">{g.tiles.length}</span>
            </h2>
            {grid(g.tiles)}
          </section>
        ))}

        {hidden.length > 0 && (
          <section className="home-group home-hidden">
            <button className="link-btn" onClick={() => setShowHidden(!showHidden)} aria-expanded={showHidden}>
              <Icon name={showHidden ? "chevronDown" : "chevronRight"} size={15} /> Hidden ({hidden.length})
            </button>
            {showHidden && (
              <>
                <p className="muted small">
                  Metrics endpoints (like Node Exporter) start hidden. Use <b>Edit</b> to show one.
                </p>
                {grid(hidden)}
              </>
            )}
          </section>
        )}
      </main>
    </div>
  );
}
