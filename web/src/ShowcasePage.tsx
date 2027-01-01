// Showcase (M25, decision 0132): any tab as it really looks, with every name
// and address replaced, to post or to share by a link. The preview is the real
// page in a frame that only gets scrubbed data (showing.ts); the picture is
// taken from that frame (capture.ts), so what you see is what you post. Links
// serve frozen pictures and are off until turned on here.
import { dateLocale, tn, tr } from "./i18n";
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type RefObject } from "react";
import { api, HttpError, statsCard, type SharePicture, type ShareLink, type ShowcaseReport, type ShowSize, type ShowSpec } from "./api";
import { boxOf, hidden, MAX_HEIGHT, paint, settled, shoot, type Box, type Shot } from "./capture";
import { rails } from "./boxView";
import { CopyButton } from "./CopyButton";
import { Icon } from "./Icons";
import { pageInfo } from "./pages";
import { navigate } from "./route";
import { PageBar, PageHeader } from "./Shell";
import { SHOW_PATH, type ShowGo } from "./showing";
import { timeAgo } from "./time";

/** The tabs a picture can show, in the sidebar's order. Left out: pages of free
 *  text (notes, logs, configs, the recovery plan) and floor plans, which show a home. */
export const showTabs = [
  "home", "map", "racks", "media", "services", "health", "power", "backups", "updates", "ipam", "exposure", "domains", "alerts", "assets", "models",
] as const;

export const sizes: Record<ShowSize, { label: string; width: number; height: number }> = {
  desktop: { label: tr("Desktop"), width: 1600, height: 1000 },
  large: { label: tr("Large screen"), width: 2200, height: 1300 },
  phone: { label: tr("Phone"), width: 390, height: 844 },
};

/** Tabs that are long lists: one screen of them says enough. */
const longTabs = ["services", "health", "ipam", "assets", "domains", "alerts"];

/** The choices this browser keeps. */
export interface Look {
  hide_names: boolean;
  models: boolean;
  addresses: boolean;
  titles: boolean;
  dark: boolean;
  size: ShowSize;
  sidebar: boolean;
  title: string;
  /** From top to bottom, by tab, where it isn't the usual. */
  whole: Record<string, boolean>;
}

const LOOK_KEY = "rackward.showcase";
const MAX_PICTURES = 24; // the server's limit for one link

export function readLook(s: string | null): Look {
  let o: Partial<Look> = {};
  try {
    o = (JSON.parse(s ?? "{}") ?? {}) as Partial<Look>;
  } catch {
    /* start afresh */
  }
  return {
    hide_names: !!o.hide_names,
    models: o.models !== false,
    addresses: !!o.addresses,
    titles: !!o.titles,
    dark: !!o.dark,
    size: o.size && o.size in sizes ? o.size : "desktop",
    sidebar: o.sidebar !== false,
    title: typeof o.title === "string" ? o.title : "",
    whole: o.whole && typeof o.whole === "object" ? o.whole : {},
  };
}

const isWhole = (l: Look, item: string) => item.startsWith("rack:") || (l.whole[item] ?? !longTabs.includes(item));

/** The frame's address for an item. real = without replacing anything. */
export function frameSrc(item: string, l: Look, real = false): string {
  const q = new URLSearchParams();
  if (l.hide_names) q.set("names", "kinds");
  if (!l.models) q.set("models", "0");
  if (l.addresses) q.set("addresses", "1");
  if (l.titles) q.set("titles", "1");
  if (real) q.set("real", "1");
  q.set("theme", l.dark ? "dark" : "light");
  q.set("sidebar", l.sidebar && !item.startsWith("rack:") ? "1" : "0");
  return `${SHOW_PATH}?${q}#/${item.startsWith("rack:") ? `racks?rack=${item.slice(5)}` : item}`;
}

/** What a link remembers of a look, and back. */
export const specOf = (items: string[], l: Look, title: string): ShowSpec => ({
  items, title, hide_names: l.hide_names, models: l.models, addresses: l.addresses, titles: l.titles, dark: l.dark, size: l.size, sidebar: l.sidebar,
  whole: items.filter((i) => i !== "card" && isWhole(l, i)),
});
export const lookOf = (s: ShowSpec): Look => ({
  ...readLook(JSON.stringify({ ...s, whole: undefined })),
  // Links made before decision 0132 have no size: their pages are shown whole.
  whole: Object.fromEntries(s.items.map((i) => [i, s.size ? !!s.whole?.includes(i) : true])),
});

const rackSelector = (item: string) => (item.startsWith("rack:") ? `[data-rack="${Number(item.slice(5))}"]` : undefined);

function itemName(item: string, rep: ShowcaseReport | null): string {
  if (item === "card") return tr("Stats card");
  if (!item.startsWith("rack:")) return pageInfo(item)?.label ?? item;
  return rep?.racks.find((r) => `rack:${r.id}` === item)?.name ?? tr("A rack");
}

function save(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 10000);
}

/** The page in the frame, ready to be looked at. box: the part of it that is shown. */
interface Ready {
  height: number;
  box: Box;
}

/** Waits for the frame's page, and makes the frame as tall as a whole page needs. */
async function prepare(frame: HTMLIFrameElement, item: string, l: Look, gone: () => boolean): Promise<Ready> {
  const win = frame.contentWindow!;
  const base = sizes[l.size];
  await settled(win);
  if (isWhole(l, item)) {
    for (let i = 0; i < 4 && !gone(); i++) {
      const more = hidden(win);
      const h = Math.min(MAX_HEIGHT, win.innerHeight + more);
      if (more <= 1 || h === win.innerHeight) break;
      frame.style.height = `${h}px`;
      await settled(win, 150);
    }
  }
  const sel = rackSelector(item);
  const box = sel ? boxOf(win, sel) : { x: 0, y: 0, width: base.width, height: win.innerHeight };
  if (!box) throw new Error(tr("This rack isn't there any more."));
  return { height: win.innerHeight, box };
}

/** The page in a frame, scaled to the room there is. */
function Frame({ item, look, real, frame, onReady, onError }: {
  item: string;
  look: Look;
  real: boolean;
  frame: RefObject<HTMLIFrameElement | null>;
  onReady: (r: Ready | null) => void;
  onError: (msg: string) => void;
}) {
  const base = sizes[look.size];
  const src = frameSrc(item, look, real);
  const whole = isWhole(look, item);
  const [ready, setReady] = useState<Ready | null>(null);
  const [room, setRoom] = useState(0);
  const holder = useRef<HTMLDivElement>(null);
  const turn = useRef(0);
  const tell = useRef({ onReady, onError });
  tell.current = { onReady, onError };

  useEffect(() => {
    const el = holder.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setRoom(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // A frame of its own for every look: it reads how to draw itself once, at its start.
  const key = `${src}|${look.size}|${whole}`;
  useEffect(() => {
    turn.current++;
    setReady(null);
    tell.current.onReady(null);
    tell.current.onError("");
  }, [key]);
  const loaded = () => {
    const mine = turn.current;
    const gone = () => mine !== turn.current;
    prepare(frame.current!, item, look, gone).then(
      (r) => {
        if (gone()) return;
        setReady(r);
        tell.current.onReady(r);
      },
      (x: unknown) => !gone() && tell.current.onError(x instanceof Error ? x.message : tr("The page could not be drawn.")),
    );
  };
  useEffect(() => {
    const go = (e: MessageEvent<ShowGo>) => {
      if (e.source !== frame.current?.contentWindow || e.data?.rackwardShowcase !== "go") return;
      if ((showTabs as readonly string[]).includes(e.data.page)) navigate({ page: "showcase", what: e.data.page });
    };
    window.addEventListener("message", go);
    return () => window.removeEventListener("message", go);
  }, [frame]);

  const box = ready?.box ?? { x: 0, y: 0, width: base.width, height: base.height };
  const k = room ? Math.min(1, room / box.width) : 0;
  const view: CSSProperties = { width: box.width * k, height: box.height * k };
  return (
    <div className="sc-holder" ref={holder}>
      <div className={`sc-view ${ready ? "" : "loading"}`} style={view}>
        <iframe
          key={key}
          ref={frame}
          src={src}
          title={tr("Preview: {item}", { item: itemName(item, null) })}
          onLoad={loaded}
          style={{ width: base.width, height: base.height, transform: `scale(${k}) translate(${-box.x}px, ${-box.y}px)` }}
        />
        {!ready && <p className="muted sc-wait">{tr("Drawing the page…")}</p>}
      </div>
    </div>
  );
}

/** Takes a picture of an item in a frame nobody sees. */
async function takeAside(item: string, look: Look): Promise<Shot> {
  const frame = document.createElement("iframe");
  frame.className = "sc-aside";
  frame.tabIndex = -1;
  frame.setAttribute("aria-hidden", "true");
  frame.style.width = `${sizes[look.size].width}px`;
  frame.style.height = `${sizes[look.size].height}px`;
  try {
    await new Promise((resolve) => {
      frame.onload = resolve;
      frame.src = frameSrc(item, look);
      document.body.append(frame);
    });
    const r = await prepare(frame, item, look, () => false);
    return await shoot(frame.contentWindow!, r.box, rackSelector(item));
  } finally {
    frame.remove();
  }
}

/** Every picture of a link, a few at a time. */
async function takeAll(spec: ShowSpec, step: (done: number, of: number) => void): Promise<SharePicture[]> {
  const items = spec.items.filter((i) => i !== "card");
  const look = lookOf(spec);
  const out: SharePicture[] = [];
  let next = 0;
  let done = 0;
  step(0, items.length);
  const worker = async () => {
    while (next < items.length) {
      const i = next++;
      const name = items[i]!;
      const shot = await takeAside(name, look);
      out[i] = { item: name, png: shot.png, text: shot.text, width: shot.width };
      step(++done, items.length);
    }
  };
  await Promise.all([worker(), worker(), worker()]);
  return out;
}

export function ShowcasePage({ what, onLoggedOut }: { what?: string; onLoggedOut: () => void }) {
  const [rep, setRep] = useState<ShowcaseReport | null>(null);
  const [err, setErr] = useState("");
  const item = what && (what === "card" || what.startsWith("rack:") || (showTabs as readonly string[]).includes(what)) ? what : "map";
  const setItem = (x: string) => navigate({ page: "showcase", what: x });
  const [look, setLook] = useState<Look>(() => {
    try {
      return readLook(localStorage.getItem(LOOK_KEY));
    } catch {
      return readLook(null);
    }
  });
  const [real, setReal] = useState(false); // never remembered: every visit starts with names replaced
  const [ready, setReady] = useState<Ready | null>(null);
  const [card, setCard] = useState("");
  const [perr, setPerr] = useState("");
  const [busy, setBusy] = useState("");
  const [copied, setCopied] = useState(false);
  const [again, setAgain] = useState(0);
  const frame = useRef<HTMLIFrameElement>(null);

  const fail = useCallback(
    (x: unknown, fallback: string, set: (s: string) => void) => {
      if (x instanceof HttpError && x.status === 401) onLoggedOut();
      set(x instanceof Error && x.message ? x.message : fallback);
    },
    [onLoggedOut],
  );
  const reload = useCallback(() => {
    api
      .showcase()
      .then((r) => (setRep(r), setErr("")))
      .catch((x: unknown) => fail(x, tr("Could not load the showcase."), setErr));
  }, [fail]);
  useEffect(reload, [reload]);

  const set = (o: Partial<Look>) => {
    const next = { ...look, ...o };
    setLook(next);
    try {
      localStorage.setItem(LOOK_KEY, JSON.stringify(next));
    } catch {
      /* storage blocked: the choice lasts for this visit */
    }
  };

  const cardTitle = look.title;
  useEffect(() => {
    if (item !== "card") return;
    let gone = false;
    const t = window.setTimeout(() => {
      statsCard(look.dark, cardTitle)
        .then((s) => !gone && (setCard(s), setPerr("")))
        .catch((x: unknown) => !gone && (setCard(""), fail(x, tr("Could not draw the card."), setPerr)));
    }, 200);
    return () => {
      gone = true;
      window.clearTimeout(t);
    };
  }, [item, look.dark, cardTitle, again, fail]);
  useEffect(() => setPerr(""), [item]);

  const fileBase = `rackward-${item.replace(":", "-")}-${new Date().toISOString().slice(0, 10)}`;
  /** The picture as shown now, looked at once more before anybody gets it. */
  const picture = async (): Promise<Blob> => {
    if (item === "card") {
      const size = /viewBox="0 0 ([\d.]+) ([\d.]+)"/.exec(card);
      return paint(card, { x: 0, y: 0, width: Number(size?.[1] ?? 760), height: Number(size?.[2] ?? 250) }, 2);
    }
    const win = frame.current!.contentWindow!;
    // Something opened since makes a whole page taller.
    const r = isWhole(look, item) && hidden(win) > 1 ? await prepare(frame.current!, item, look, () => false) : ready!;
    if (r !== ready) setReady(r);
    const shot = await shoot(win, r.box, rackSelector(item));
    if (!real) await api.checkShown(shot.text);
    return shot.png;
  };
  const run = (name: string, f: () => Promise<void>) => {
    setBusy(name);
    setPerr("");
    f()
      .catch((x: unknown) => fail(x, tr("Could not make the picture."), setPerr))
      .finally(() => setBusy(""));
  };
  const download = () => run("png", async () => save(await picture(), fileBase + ".png"));
  const copy = () =>
    run("copy", async () => {
      await navigator.clipboard.write([new ClipboardItem({ "image/png": picture() })]);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    });
  const canCopy = window.isSecureContext && "ClipboardItem" in window;
  const have = item === "card" ? !!card : !!ready;
  const rack = item.startsWith("rack:");
  const tab = rack ? "racks" : item;
  const noRack = rack && !!rep && !rep.racks.some((r) => `rack:${r.id}` === item);

  return (
    <div className="page">
      <PageBar current="showcase" />
      <main className="page-body">
        <PageHeader title={tr("Showcase")} sub={tr("Any tab as it really looks, with names and addresses replaced, to post anywhere or share by a link.")}>
          {canCopy && (
            <button onClick={copy} disabled={!have || !!busy}>
              <Icon name={copied ? "check" : "copy"} size={16} /> {copied ? tr("Copied") : busy === "copy" ? tr("Copying…") : tr("Copy")}
            </button>
          )}
          <button className="primary" onClick={download} disabled={!have || !!busy}>
            <Icon name="download" size={16} /> {busy === "png" ? tr("Taking the picture…") : tr("Download picture")}
          </button>
        </PageHeader>
        {err && <p className="error">{err}</p>}
        {!rep && !err && <p className="muted">{tr("Loading…")}</p>}
        {rep && (
          <>
            <div className="sc-tabs" role="group" aria-label={tr("What to show")}>
              {showTabs.map((p) => (
                <button key={p} className="sc-tab" aria-pressed={tab === p} onClick={() => setItem(p)}>
                  <Icon name={pageInfo(p)!.icon} size={15} /> {pageInfo(p)!.label}
                </button>
              ))}
              <button className="sc-tab" aria-pressed={item === "card"} onClick={() => setItem("card")}>
                <Icon name="tag" size={15} /> {tr("Stats card")}
              </button>
            </div>
            <div className="sc-body">
              <section className="card sc-settings">
                {tab === "racks" && rep.racks.length > 0 && (
                  <label>
                    {tr("Show")}
                    <select value={item} onChange={(e) => setItem(e.target.value)}>
                      <option value="racks">{tr("The whole tab")}</option>
                      {rep.racks.map((r) => (
                        <option key={r.id} value={`rack:${r.id}`}>
                          {tr("Only {name}", { name: r.name })} ({r.form === "din" ? rails(r.units) : r.form === "box" ? tn(r.units, "{n} hole", "{n} holes") : `${r.units}U`})
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                {item === "card" && (
                  <label>
                    {tr("Title")}
                    <input value={look.title} maxLength={80} placeholder={rep.title} onChange={(e) => set({ title: e.target.value })} />
                  </label>
                )}
                <Options look={look} set={set} item={item} real={real} setReal={setReal} />
                {item !== "card" && (
                  <button onClick={() => setAgain((n) => n + 1)} title={tr("Draw the page again with the lab as it is now")}>
                    <Icon name="refresh" size={15} /> {tr("Draw again")}
                  </button>
                )}
              </section>
              <section className="card sc-preview" aria-live="polite">
                {perr && (
                  <div className="callout callout-warn" role="alert">
                    <Icon name="shield" size={16} />
                    <p>{perr}</p>
                  </div>
                )}
                {noRack && <p className="muted">{tr("This rack isn't there any more. Pick another one.")}</p>}
                {item === "card"
                  ? card && <img src={"data:image/svg+xml;charset=utf-8," + encodeURIComponent(card)} alt={tr("Preview: stats card")} className="sc-img" />
                  : !noRack && <Frame key={again} item={item} look={look} real={real} frame={frame} onReady={setReady} onError={setPerr} />}
              </section>
            </div>
            <ShareLinks rep={rep} look={look} current={item} onChange={reload} fail={fail} />
          </>
        )}
      </main>
    </div>
  );
}

function Options({ look, set, item, real, setReal }: {
  look: Look;
  set: (o: Partial<Look>) => void;
  item: string;
  real: boolean;
  setReal: (on: boolean) => void;
}) {
  const check = (label: string, on: boolean, change: (on: boolean) => void, hint?: string) => (
    <label title={hint}>
      <input type="checkbox" checked={on} onChange={(e) => change(e.target.checked)} /> {label}
    </label>
  );
  const about = item === "ipam" || item === "exposure"; // these pages are nothing without addresses
  return (
    <>
      {item !== "card" && (
        <fieldset className="sc-opts">
          <legend>{tr("Privacy")}</legend>
          {!real && (
            <>
              <label>
                <input type="radio" name="sc-names" checked={!look.hide_names} onChange={() => set({ hide_names: false })} /> {tr("Made-up names (switch-01)")}
              </label>
              <label>
                <input type="radio" name="sc-names" checked={look.hide_names} onChange={() => set({ hide_names: true })} /> {tr("No names, only kinds (Switch)")}
              </label>
              {about ? (
                <p className="small muted">{tr("Addresses on this tab are made up: the same networks with other numbers.")}</p>
              ) : (
                check(tr("Made-up addresses"), look.addresses, (on) => set({ addresses: on }), tr("Off: addresses are left out. On: the same networks with other numbers."))
              )}
              {check(tr("Makers and models"), look.models, (on) => set({ models: on }))}
              {(item === "media" || item === "home") && check(tr("Film and series titles"), look.titles, (on) => set({ titles: on }))}
            </>
          )}
          {check(tr("Keep my real names"), real, setReal, tr("For your own use: nothing is replaced"))}
        </fieldset>
      )}
      {real && item !== "card" && (
        <div className="callout callout-warn" role="alert">
          <Icon name="alerts" size={16} />
          <p>{tr("This picture shows your real names and addresses. Keep it to yourself. Public links never do.")}</p>
        </div>
      )}
      <fieldset className="sc-opts">
        <legend>{tr("Look")}</legend>
        {item !== "card" && (
          <div className="seg" role="group" aria-label={tr("Screen")}>
            {(Object.keys(sizes) as ShowSize[]).map((s) => (
              <button key={s} aria-pressed={look.size === s} onClick={() => set({ size: s })}>
                {sizes[s].label}
              </button>
            ))}
          </div>
        )}
        {check(tr("Dark"), look.dark, (on) => set({ dark: on }))}
        {item !== "card" && !item.startsWith("rack:") && (
          <>
            {item !== "map" &&
              check(tr("Whole page"), isWhole(look, item), (on) => set({ whole: { ...look.whole, [item]: on } }), tr("From top to bottom, not one screen of it"))}
            {check(look.size === "phone" ? tr("Top bar") : tr("Sidebar"), look.sidebar, (on) => set({ sidebar: on }))}
          </>
        )}
      </fieldset>
    </>
  );
}

function ShareLinks({ rep, look, current, onChange, fail }: {
  rep: ShowcaseReport;
  look: Look;
  current: string;
  onChange: () => void;
  fail: (x: unknown, fallback: string, set: (s: string) => void) => void;
}) {
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState("");
  const [title, setTitle] = useState("");
  const [items, setItems] = useState<Set<string>>(() => new Set([current, "card"]));
  const [days, setDays] = useState(0);
  const [made, setMade] = useState("");
  const base = (rep.base_url || window.location.origin).replace(/\/$/, "");
  const choices = useMemo(() => [...showTabs, ...rep.racks.map((r) => `rack:${r.id}`), "card"], [rep.racks]);
  const picked = choices.filter((c) => items.has(c));

  const run = async (f: () => Promise<unknown>, fallback: string) => {
    setBusy(tr("Working…"));
    setErr("");
    try {
      await f();
      onChange();
    } catch (x) {
      fail(x, fallback, setErr);
    } finally {
      setBusy("");
    }
  };
  const taking = (done: number, of: number) => setBusy(done < of ? tr("Taking pictures: {done} of {of}", { done, of }) : tr("Saving…"));
  const toggleSharing = (on: boolean) => {
    if (!on && rep.shares.length > 0 && !window.confirm(tr("Turn public links off? Every link stops working until you turn them on again."))) return;
    void run(() => api.showcaseSettings(on), tr("Could not change the setting."));
  };
  const create = () =>
    void run(async () => {
      const spec = specOf(picked, look, title.trim());
      const r = await api.addShare({ ...spec, expires_days: days }, await takeAll(spec, taking));
      setMade(base + r.path);
    }, tr("Could not make the link."));
  const refresh = (s: ShareLink) => void run(async () => api.refreshShare(s.id, await takeAll(s.show, taking)), tr("Could not take the pictures again."));
  const revoke = (s: ShareLink) => {
    if (!window.confirm(tr('Revoke "{title}"? The link stops working at once, for everyone.', { title: s.title }))) return;
    void run(() => api.revokeShare(s.id), tr("Could not revoke the link."));
  };

  return (
    <section className="card sc-share">
      <header className="sc-share-head">
        <div>
          <h2>{tr("Public links")}</h2>
          <p className="small muted">
            {tr("Anyone with a link sees the pictures you pick, with names and addresses replaced. No login, and nothing else of Rackward behind it. Pictures stay as they were taken until you take them again. Revoke a link and it stops working at once.")}
          </p>
        </div>
        <label className="sc-switch">
          <input type="checkbox" checked={rep.sharing} disabled={!!busy} onChange={(e) => toggleSharing(e.target.checked)} /> {tr("Allow public links")}
        </label>
      </header>
      {err && <p className="error">{err}</p>}
      {!rep.sharing && (
        <p className="small muted">
          {rep.shares.length > 0
            ? tn(rep.shares.length, "Off: your {n} link answers “not found” until you turn this on.", "Off: your {n} links answer “not found” until you turn this on.")
            : tr("Off.")}
          {" "}{tr("This Rackward must be reachable from where people open the link.")}
        </p>
      )}
      {rep.sharing && (
        <div className="sc-new">
          <label>
            {tr("Title")}
            <input value={title} maxLength={80} placeholder={rep.title} onChange={(e) => setTitle(e.target.value)} />
          </label>
          <label>
            {tr("Expires")}
            <select value={days} onChange={(e) => setDays(Number(e.target.value))}>
              <option value={0}>{tr("Never")}</option>
              <option value={1}>{tr("In a day")}</option>
              <option value={7}>{tr("In a week")}</option>
              <option value={30}>{tr("In 30 days")}</option>
            </select>
          </label>
          <div className="sc-items" role="group" aria-label={tr("Pictures on the page")}>
            {choices.map((c) => (
              <label key={c}>
                <input
                  type="checkbox"
                  checked={items.has(c)}
                  onChange={() => {
                    const n = new Set(items);
                    if (!n.delete(c)) n.add(c);
                    setItems(n);
                  }}
                />{" "}
                {c.startsWith("rack:") ? tr("Only {name}", { name: itemName(c, rep) }) : itemName(c, rep)}
              </label>
            ))}
          </div>
          <button className="primary" onClick={create} disabled={!!busy || picked.length === 0 || picked.length > MAX_PICTURES}>
            <Icon name="share" size={16} /> {tr("Make a link")}
          </button>
          <p className="small muted sc-note" role="status">
            {busy || (picked.length > MAX_PICTURES ? tr("At most {max} pictures on one link.", { max: MAX_PICTURES }) : tr("Uses the choices above. Real names are always replaced."))}
          </p>
        </div>
      )}
      {made && (
        <div className="callout">
          <Icon name="share" size={16} />
          <p>
            <a href={made} target="_blank" rel="noreferrer noopener">
              {made}
            </a>{" "}
            <CopyButton text={made} title={tr("Copy the link")} className="small" />
          </p>
        </div>
      )}
      {rep.shares.length > 0 && (
        <table className="sc-links">
          <thead>
            <tr>
              <th>{tr("Link")}</th>
              <th>{tr("Pictures")}</th>
              <th>{tr("Taken")}</th>
              <th>{tr("Expires")}</th>
              <th>{tr("Views")}</th>
              <th aria-label={tr("Actions")} />
            </tr>
          </thead>
          <tbody>
            {rep.shares.map((s) => {
              const url = base + s.path;
              return (
                <tr key={s.id} className={s.expired || !rep.sharing ? "muted" : undefined}>
                  <td>
                    <strong>{s.title}</strong>
                    <div className="small">
                      <a href={url} target="_blank" rel="noreferrer noopener">
                        {s.path.slice(0, 18)}…
                      </a>
                    </div>
                  </td>
                  <td className="small">{s.show.items.map((i) => itemName(i, rep)).join(", ")}</td>
                  <td className="small" title={tr("Link made {when}", { when: timeAgo(s.created_at) })}>
                    {timeAgo(s.updated_at)}
                  </td>
                  <td className="small">{s.expires_at ? (s.expired ? tr("expired") : new Date(s.expires_at).toLocaleDateString(dateLocale)) : tr("never")}</td>
                  <td className="small">
                    {s.views}
                    {s.last_viewed && <span className="muted"> · {tr("last {when}", { when: timeAgo(s.last_viewed) })}</span>}
                  </td>
                  <td className="sc-actions">
                    <CopyButton text={url} title={tr("Copy the link")} className="small" />
                    <button className="linklike small" title={tr("New pictures of the lab as it is now, same link")} onClick={() => refresh(s)} disabled={!!busy}>
                      {tr("Take again")}
                    </button>
                    <button className="linklike small danger" onClick={() => revoke(s)} disabled={!!busy}>
                      {tr("Revoke")}
                    </button>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </section>
  );
}
