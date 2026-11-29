// Showcase (M25, decision 0041): a picture of the map, a rack or a stats card
// to show the lab off, scrubbed by default (the server draws and checks it),
// downloaded as SVG or PNG, and optional public links to a frozen, scrubbed
// snapshot served by this Rackward. Links are off until turned on here.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, HttpError, showcaseSVG, type ShareLink, type ShowcaseReport, type ShowSpec } from "./api";
import { Icon } from "./Icons";
import { PageBar } from "./Shell";
import { timeAgo } from "./time";

type Opts = Omit<ShowSpec, "items">;

const OPTS_KEY = "rackward.showcase";

function loadOpts(): Opts {
  try {
    const o = JSON.parse(localStorage.getItem(OPTS_KEY) ?? "{}") as Opts;
    return { hide_names: !!o.hide_names, models: o.models !== false, addresses: !!o.addresses, dark: !!o.dark, title: o.title ?? "" };
  } catch {
    return { models: true, title: "" };
  }
}
function keepOpts(o: Opts) {
  try {
    // Scrubbing is never remembered off: every visit starts scrubbed.
    localStorage.setItem(OPTS_KEY, JSON.stringify({ ...o, scrub: undefined }));
  } catch {
    /* private mode */
  }
}

function svgDataURL(svg: string): string {
  return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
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

/** The SVG drawn on a canvas at twice its size: the same picture the server checked. */
function toPNG(svg: string): Promise<Blob> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.onload = () => {
      const scale = 2;
      const c = document.createElement("canvas");
      c.width = Math.max(1, Math.round(img.naturalWidth * scale));
      c.height = Math.max(1, Math.round(img.naturalHeight * scale));
      const ctx = c.getContext("2d");
      if (!ctx) return reject(new Error("no canvas"));
      ctx.scale(scale, scale);
      ctx.drawImage(img, 0, 0);
      c.toBlob((b) => (b ? resolve(b) : reject(new Error("no PNG"))), "image/png");
    };
    img.onerror = () => reject(new Error("the image could not be drawn"));
    img.src = svgDataURL(svg);
  });
}

function itemName(it: string, rep: ShowcaseReport | null): string {
  if (it === "map") return "Map";
  if (it === "card") return "Stats card";
  const id = Number(it.slice(5));
  return rep?.racks.find((r) => r.id === id)?.name ?? "A rack";
}

export function ShowcasePage({ what, onLoggedOut }: { what?: string; onLoggedOut: () => void }) {
  const [rep, setRep] = useState<ShowcaseReport | null>(null);
  const [err, setErr] = useState("");
  const [item, setItem] = useState(what || "map");
  const [opts, setOpts] = useState<Opts>(loadOpts);
  const [scrub, setScrub] = useState(true);
  const [svg, setSvg] = useState("");
  const [perr, setPerr] = useState("");
  const [busy, setBusy] = useState(false);
  const seq = useRef(0);

  const fail = useCallback(
    (x: unknown, fallback: string, set: (s: string) => void) => {
      if (x instanceof HttpError && x.status === 401) onLoggedOut();
      set(x instanceof HttpError ? x.message : fallback);
    },
    [onLoggedOut],
  );
  const reload = useCallback(() => {
    api
      .showcase()
      .then((r) => (setRep(r), setErr("")))
      .catch((x: unknown) => fail(x, "Could not load the showcase.", setErr));
  }, [fail]);
  useEffect(reload, [reload]);
  useEffect(() => {
    if (what) setItem(what);
  }, [what]);

  const set = (o: Partial<Opts>) =>
    setOpts((prev) => {
      const next = { ...prev, ...o };
      keepOpts(next);
      return next;
    });
  const spec: Opts = useMemo(() => ({ ...opts, scrub, title: item === "card" ? opts.title : undefined }), [opts, scrub, item]);

  // The preview, redrawn shortly after the last change.
  useEffect(() => {
    if (item.startsWith("rack:") && rep && !rep.racks.some((r) => `rack:${r.id}` === item)) return;
    const n = ++seq.current;
    const t = window.setTimeout(() => {
      showcaseSVG(item, spec)
        .then((s) => n === seq.current && (setSvg(s), setPerr("")))
        .catch((x: unknown) => n === seq.current && (setSvg(""), fail(x, "Could not draw the picture.", setPerr)));
    }, 200);
    return () => window.clearTimeout(t);
  }, [item, spec, rep, fail]);

  const fileBase = `rackward-${item.replace(":", "-")}-${new Date().toISOString().slice(0, 10)}`;
  const downloadSVG = () => svg && save(new Blob([svg], { type: "image/svg+xml" }), fileBase + ".svg");
  const downloadPNG = async () => {
    if (!svg) return;
    setBusy(true);
    try {
      save(await toPNG(svg), fileBase + ".png");
    } catch (x) {
      setPerr(x instanceof Error ? x.message : "Could not make the PNG.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="page">
      <PageBar current="showcase" />
      <main className="page-body">
        <header className="dev-head">
          <div className="dev-head-text">
            <h1>Showcase</h1>
            <div className="muted dev-head-sub">
              A picture of your map, a rack or your lab in numbers, to post anywhere. Names, addresses, MACs, serials and domains are
              replaced unless you say otherwise.
            </div>
          </div>
          <div className="dev-head-actions">
            <button onClick={downloadSVG} disabled={!svg}>
              <Icon name="download" size={16} /> SVG
            </button>
            <button className="primary" onClick={() => void downloadPNG()} disabled={!svg || busy}>
              <Icon name="download" size={16} /> PNG
            </button>
          </div>
        </header>
        {err && <p className="error">{err}</p>}
        {!rep && !err && <p className="muted">Loading…</p>}
        {rep && (
          <>
            <div className="sc-body">
              <section className="card sc-settings">
                <div className="seg" role="tablist" aria-label="What to show">
                  {(
                    [
                      ["map", "Map"],
                      ["rack", "Rack"],
                      ["card", "Stats card"],
                    ] as const
                  ).map(([k, txt]) => {
                    const on = k === "rack" ? item.startsWith("rack:") : item === k;
                    return (
                      <button
                        key={k}
                        role="tab"
                        aria-selected={on}
                        aria-pressed={on}
                        disabled={k === "rack" && rep.racks.length === 0}
                        title={k === "rack" && rep.racks.length === 0 ? "No rack drawn yet: draw one on the Racks page" : undefined}
                        onClick={() => setItem(k === "rack" ? `rack:${rep.racks[0]?.id}` : k)}
                      >
                        {txt}
                      </button>
                    );
                  })}
                </div>
                {item.startsWith("rack:") && (
                  <label>
                    Rack
                    <select value={item} onChange={(e) => setItem(e.target.value)}>
                      {rep.racks.map((r) => (
                        <option key={r.id} value={`rack:${r.id}`}>
                          {r.name} ({r.units}U)
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                {item === "map" && rep.map_devices === 0 && <p className="small muted">Nothing on the map yet: add a source first.</p>}
                {item === "card" && (
                  <label>
                    Title
                    <input value={opts.title ?? ""} maxLength={80} placeholder={rep.defaults.title} onChange={(e) => set({ title: e.target.value })} />
                  </label>
                )}
                <fieldset className="sc-opts">
                  <legend>Privacy</legend>
                  <label>
                    <input type="checkbox" checked={scrub} onChange={(e) => setScrub(e.target.checked)} /> Replace names and addresses
                  </label>
                  {scrub && (
                    <label>
                      <input type="checkbox" checked={!!opts.hide_names} onChange={(e) => set({ hide_names: e.target.checked })} /> No device names at
                      all, only kinds
                    </label>
                  )}
                  <label>
                    <input type="checkbox" checked={opts.models !== false} onChange={(e) => set({ models: e.target.checked })} /> Show models and
                    vendors
                  </label>
                  {item !== "card" && (
                    <label>
                      <input type="checkbox" checked={!!opts.addresses} onChange={(e) => set({ addresses: e.target.checked })} /> Show addresses
                      {scrub && <span className="muted"> (made up, same subnets)</span>}
                    </label>
                  )}
                </fieldset>
                <fieldset className="sc-opts">
                  <legend>Look</legend>
                  <label>
                    <input type="checkbox" checked={!!opts.dark} onChange={(e) => set({ dark: e.target.checked })} /> Dark
                  </label>
                </fieldset>
                {!scrub && (
                  <div className="callout callout-warn" role="alert">
                    <Icon name="alerts" size={16} />
                    <p>
                      This picture shows your real device names{opts.addresses ? " and addresses" : ""}. Fine for your own notes; don&apos;t post it
                      publicly. Public links are always scrubbed.
                    </p>
                  </div>
                )}
              </section>
              <section className="card sc-preview" aria-live="polite">
                {perr && (
                  <div className="callout callout-warn" role="alert">
                    <Icon name="shield" size={16} />
                    <p>{perr}</p>
                  </div>
                )}
                {svg && !perr && <img src={svgDataURL(svg)} alt={`Preview: ${itemName(item, rep)}`} className={opts.dark ? "sc-img sc-dark" : "sc-img"} />}
                {!svg && !perr && <p className="muted">Drawing…</p>}
              </section>
            </div>
            <ShareLinks rep={rep} opts={opts} current={item} onChange={reload} fail={fail} />
          </>
        )}
      </main>
    </div>
  );
}

function ShareLinks({
  rep,
  opts,
  current,
  onChange,
  fail,
}: {
  rep: ShowcaseReport;
  opts: Opts;
  current: string;
  onChange: () => void;
  fail: (x: unknown, fallback: string, set: (s: string) => void) => void;
}) {
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const [title, setTitle] = useState("");
  const [items, setItems] = useState<Set<string>>(() => new Set([current === "card" ? "card" : current, "card"]));
  const [days, setDays] = useState(0);
  const [made, setMade] = useState<string>("");
  const [copied, setCopied] = useState("");
  const base = (rep.base_url || window.location.origin).replace(/\/$/, "");
  const choices = ["map", "card", ...rep.racks.map((r) => `rack:${r.id}`)];

  const run = async (f: () => Promise<unknown>, fallback: string) => {
    setBusy(true);
    setErr("");
    try {
      await f();
      onChange();
    } catch (x) {
      fail(x, fallback, setErr);
    } finally {
      setBusy(false);
    }
  };
  const toggleSharing = (on: boolean) => {
    if (!on && rep.shares.length > 0 && !window.confirm("Turn public links off? Every link stops working until you turn them on again.")) return;
    void run(() => api.showcaseSettings(on), "Could not change the setting.");
  };
  const create = () =>
    void run(async () => {
      const r = await api.addShare({
        items: choices.filter((c) => items.has(c)),
        title: title.trim(),
        hide_names: opts.hide_names,
        models: opts.models,
        addresses: opts.addresses,
        dark: opts.dark,
        expires_days: days,
      });
      setMade(base + r.path);
    }, "Could not make the link.");
  const copy = (url: string) =>
    void navigator.clipboard?.writeText(url).then(
      () => (setCopied(url), window.setTimeout(() => setCopied(""), 1500)),
      () => setErr("Copy failed: select the link and copy it by hand."),
    );
  const revoke = (s: ShareLink) => {
    if (!window.confirm(`Revoke "${s.title}"? The link stops working at once, for everyone.`)) return;
    void run(() => api.revokeShare(s.id), "Could not revoke the link.");
  };

  return (
    <section className="card sc-share">
      <header className="sc-share-head">
        <div>
          <h2>Public links</h2>
          <p className="small muted">
            Anyone with a link sees a scrubbed snapshot of the pictures you pick, served by this Rackward. No login, nothing else of Rackward
            behind it, no live data. Revoke a link and it stops working at once.
          </p>
        </div>
        <label className="sc-switch">
          <input type="checkbox" checked={rep.sharing} disabled={busy} onChange={(e) => toggleSharing(e.target.checked)} /> Allow public links
        </label>
      </header>
      {err && <p className="error">{err}</p>}
      {!rep.sharing && (
        <p className="small muted">
          Off{rep.shares.length > 0 ? `: your ${rep.shares.length} link${rep.shares.length === 1 ? "" : "s"} answer “not found” until you turn this on` : ""}.
          {" "}This Rackward must be reachable from where people open the link.
        </p>
      )}
      {rep.sharing && (
        <div className="sc-new">
          <label>
            Title
            <input value={title} maxLength={80} placeholder={rep.defaults.title} onChange={(e) => setTitle(e.target.value)} />
          </label>
          <div className="sc-items" role="group" aria-label="Pictures on the page">
            {choices.map((c) => (
              <label key={c}>
                <input
                  type="checkbox"
                  checked={items.has(c)}
                  onChange={() =>
                    setItems((prev) => {
                      const n = new Set(prev);
                      if (n.has(c)) n.delete(c);
                      else n.add(c);
                      return n;
                    })
                  }
                />{" "}
                {itemName(c, rep)}
              </label>
            ))}
          </div>
          <label>
            Expires
            <select value={days} onChange={(e) => setDays(Number(e.target.value))}>
              <option value={0}>Never</option>
              <option value={1}>In a day</option>
              <option value={7}>In a week</option>
              <option value={30}>In 30 days</option>
            </select>
          </label>
          <button className="primary" onClick={create} disabled={busy || items.size === 0}>
            <Icon name="share" size={16} /> Make a link
          </button>
          <p className="small muted sc-note">Uses the options above (names, models, addresses, theme), always scrubbed.</p>
        </div>
      )}
      {made && (
        <div className="callout">
          <Icon name="share" size={16} />
          <p>
            <a href={made} target="_blank" rel="noreferrer noopener">
              {made}
            </a>{" "}
            <button className="linklike small" onClick={() => copy(made)}>
              {copied === made ? "Copied" : "Copy"}
            </button>
          </p>
        </div>
      )}
      {rep.shares.length > 0 && (
        <table className="sc-links">
          <thead>
            <tr>
              <th>Link</th>
              <th>Pictures</th>
              <th>Made</th>
              <th>Expires</th>
              <th>Views</th>
              <th aria-label="Actions" />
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
                  <td className="small">{s.items.map((i) => itemName(i, rep)).join(", ")}</td>
                  <td className="small" title={s.updated_at !== s.created_at ? `Redrawn ${timeAgo(s.updated_at)}` : undefined}>
                    {timeAgo(s.created_at)}
                  </td>
                  <td className="small">{s.expires_at ? (s.expired ? "expired" : new Date(s.expires_at).toLocaleDateString()) : "never"}</td>
                  <td className="small">
                    {s.views}
                    {s.last_viewed && <span className="muted"> · last {timeAgo(s.last_viewed)}</span>}
                  </td>
                  <td className="sc-actions">
                    <button className="linklike small" onClick={() => copy(url)}>
                      {copied === url ? "Copied" : "Copy"}
                    </button>
                    <button
                      className="linklike small"
                      title="Draw the pictures again from the lab as it is now, same link"
                      onClick={() => void run(() => api.refreshShare(s.id), "Could not redraw the link.")}
                      disabled={busy}
                    >
                      Redraw
                    </button>
                    <button className="linklike small danger" onClick={() => revoke(s)} disabled={busy}>
                      Revoke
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
