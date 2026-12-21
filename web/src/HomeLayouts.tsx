// Layouts per screen (decision 0109): named layouts beside the main one (Desktop, Wall tablet, Phone), each with its
// own page settings, groups and each card's group, order, width, hidden and pinned. Names, icons, widgets, keys,
// links, bookmarks and the info strip are shared. This browser remembers its choice; #/home?layout=<slug> opens one
// in a tab without changing it.
import { useState } from "react";
import { api, type HomeLayoutInfo } from "./api";
import { CopyButton } from "./CopyButton";
import { Drawer, errText } from "./HomeDrawer";
import { Icon } from "./Icons";
import { href } from "./route";

/** The address that opens a layout, for a wall tablet's bookmark or a kiosk. */
export function layoutURL(base: string, slug: string): string {
  return base + href(slug === "main" ? { page: "home" } : { page: "home", layout: slug });
}

/** A name for a new layout that no layout has yet. */
export function freeLayoutName(layouts: HomeLayoutInfo[], base = "New layout"): string {
  const taken = new Set(layouts.map((l) => l.name.toLowerCase()));
  for (let n = 1; ; n++) {
    const name = n === 1 ? base : `${base} ${n}`;
    if (!taken.has(name.toLowerCase())) return name;
  }
}

/** The layout picker on Home: shown when there is more than one layout. */
export function LayoutPicker({ layouts, value, onPick }: { layouts: HomeLayoutInfo[]; value: string; onPick: (slug: string) => void }) {
  if (layouts.length < 2) return null;
  return (
    <label className="hl-pick" title="The layout this browser shows. Each browser keeps its own choice.">
      <Icon name="layout" size={15} />
      <select value={value} onChange={(e) => onPick(e.target.value)} aria-label="Layout">
        {layouts.map((l) => (
          <option key={l.slug} value={l.slug}>
            {l.name}
          </option>
        ))}
      </select>
    </label>
  );
}

export function LayoutsDrawer({ layouts, current, onChanged, onPick, onClose }: {
  layouts: HomeLayoutInfo[];
  current: string;
  /** Something changed: reload Home (its list of layouts). */
  onChanged: () => void;
  /** Show this layout in this browser (a new one, after making it). */
  onPick: (slug: string) => void;
  onClose: () => void;
}) {
  const [names, setNames] = useState<Record<string, string>>({});
  const [newName, setNewName] = useState(() => freeLayoutName(layouts));
  const [confirm, setConfirm] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const shown = layouts.find((l) => l.slug === current) ?? layouts[0] ?? { slug: "main", name: "Main" };
  const base = window.location.origin + window.location.pathname;

  const run = async (what: string, f: () => Promise<unknown>) => {
    setBusy(true);
    setErr("");
    try {
      await f();
      onChanged();
      return true;
    } catch (x) {
      setErr(errText(x, `Could not ${what}.`));
      return false;
    } finally {
      setBusy(false);
    }
  };
  const rename = (l: HomeLayoutInfo) => {
    const name = (names[l.slug] ?? l.name).trim();
    if (name === l.name) return;
    void run("rename it", () => api.saveHomeLayout(l.slug, { name, new_cards: l.new_cards })).then((ok) => {
      if (ok) setNames(({ [l.slug]: _, ...rest }) => rest);
    });
  };
  const move = (i: number, by: number) => {
    const others = layouts.slice(1).map((l) => l.slug);
    const j = i + by;
    if (j < 0 || j >= others.length) return;
    [others[i], others[j]] = [others[j]!, others[i]!];
    void run("order the layouts", () => api.orderHomeLayouts(others));
  };
  const add = async () => {
    const name = newName.trim();
    if (!name) return;
    setBusy(true);
    setErr("");
    try {
      const made = await api.addHomeLayout(name, current);
      onPick(made.slug);
      setNewName(freeLayoutName([...layouts, made]));
    } catch (x) {
      setErr(errText(x, "Could not make the layout."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Drawer title="Layouts"
      sub="A layout for each screen: its own look, groups and card places. Names, icons, widgets and keys are the same on every layout."
      onClose={onClose}
      footer={
        <button type="button" className="primary" onClick={onClose}>
          Done
        </button>
      }>
      {err && <p className="error small">{err}</p>}
      <ul className="hl-list">
        {layouts.map((l, i) => {
          const main = l.slug === "main";
          return (
            <li key={l.slug} className={l.slug === current ? "hl-current" : ""}>
              <div className="hl-row">
                <input value={names[l.slug] ?? l.name} maxLength={40} aria-label={`Name of the ${l.name} layout`} disabled={busy}
                  onChange={(e) => setNames((m) => ({ ...m, [l.slug]: e.target.value }))} onBlur={() => rename(l)}
                  onKeyDown={(e) => e.key === "Enter" && rename(l)} />
                {l.slug === current ? (
                  <span className="badge">shown here</span>
                ) : (
                  <button type="button" onClick={() => onPick(l.slug)}>
                    Show
                  </button>
                )}
                {!main && (
                  <span className="hl-move">
                    <button type="button" className="icon-btn" aria-label={`Move ${l.name} up`} disabled={busy || i === 1} onClick={() => move(i - 1, -1)}>
                      <Icon name="chevronUp" size={14} />
                    </button>
                    <button type="button" className="icon-btn" aria-label={`Move ${l.name} down`} disabled={busy || i === layouts.length - 1}
                      onClick={() => move(i - 1, 1)}>
                      <Icon name="chevronDown" size={14} />
                    </button>
                  </span>
                )}
              </div>
              <div className="hl-detail small">
                {main ? (
                  <span className="muted">The main layout: every card Rackward finds shows here.</span>
                ) : (
                  <label className="hl-new">
                    Cards found later
                    <select value={l.new_cards ?? "show"} disabled={busy} aria-label={`Cards found later on ${l.name}`}
                      onChange={(e) => void run("change it", () => api.saveHomeLayout(l.slug, { name: l.name, new_cards: e.target.value as "show" | "hide" }))}>
                      <option value="show">show at the end of their group</option>
                      <option value="hide">stay hidden until you show them</option>
                    </select>
                  </label>
                )}
                <span className="hl-url">
                  <code>{href(main ? { page: "home" } : { page: "home", layout: l.slug })}</code>
                  <CopyButton text={layoutURL(base, l.slug)} label="Copy link" title={`the address that opens ${l.name}`} />
                </span>
                {!main &&
                  (confirm === l.slug ? (
                    <span className="hl-confirm">
                      Remove {l.name}? A version is saved first, so it can come back.
                      <button type="button" className="danger" disabled={busy}
                        onClick={() => void run("remove it", () => api.removeHomeLayout(l.slug)).then((ok) => ok && (setConfirm(null), l.slug === current && onPick("main")))}>
                        Remove
                      </button>
                      <button type="button" onClick={() => setConfirm(null)}>
                        Cancel
                      </button>
                    </span>
                  ) : (
                    <button type="button" className="link-btn" onClick={() => setConfirm(l.slug)}>
                      <Icon name="trash" size={13} /> Remove
                    </button>
                  ))}
              </div>
            </li>
          );
        })}
      </ul>
      {layouts.length < 10 ? (
        <div className="hl-add">
          <label>
            <span className="small">A new layout, a copy of {shown.name}</span>
            <input value={newName} maxLength={40} onChange={(e) => setNewName(e.target.value)} placeholder="Wall tablet"
              onKeyDown={(e) => e.key === "Enter" && void add()} />
          </label>
          <button type="button" disabled={busy || !newName.trim()} onClick={() => void add()}>
            <Icon name="plus" size={14} /> Make it
          </button>
        </div>
      ) : (
        <p className="muted small">Home has 10 layouts, the most it can have.</p>
      )}
    </Drawer>
  );
}
