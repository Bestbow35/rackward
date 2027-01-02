// Start page (M10, decision 0024): every web app Rackward found, with its own
// icon and live status, grouped by kind or by device. M32 (decision 0065):
// cards carry a description, a bundled or uploaded icon, a guest's status line
// and widgets with live numbers; groups have their own columns and fold. M36
// (decision 0072): the info strip, tabs, each group's style, icon and tab,
// bookmarks, the page's layout and appearance, quick launch, Homepage import
// and export, and what a container's homepage.* labels suggest.
//
// Decision 0073: edit mode is the page itself. Cards keep their widgets and
// status; cards, groups, bookmarks and the info strip's items are dragged into
// place (or moved with the arrow keys on their grip); a card's corner drags to
// make it wider; clicking anything opens it in a drawer where every change
// shows at once and saves itself. Moves can be undone from the note they leave.
//
// Decision 0101: a card also shows what Rackward already holds about its app
// (HomeLive.tsx) and what needs looking at; a card may have no app at all
// (HomeAddCard.tsx): the weather, a calendar, a clock, a note…
//
// Decision 0082: groups take a width of their row (homeFlow.ts) and flow left
// to right; a group's right edge drags to a width. A group can sit inside
// another, a section, one level deep, with its own rows. "Edit as YAML"
// (HomeYAML.tsx) shows and changes all of it as one document.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import {
  api,
  HttpError,
  lookOf,
  type HomeBookmark,
  type HomeData,
  type HomeGroup,
  type HomeInfo,
  type HomeLook,
  type HomeTile,
  type InfoKind,
  type Summary,
  type WidgetConfig,
  type WidgetDefs,
  type WidgetValues,
  chosenHomeLayout,
  setHomeLayout,
} from "./api";
import { allSuggested, CardIcon, IconPicker, WidgetBlocks } from "./HomeWidgets";
import { AddCardDrawer, cardGlyph } from "./HomeAddCard";
import { TileFacts, TileProblems } from "./HomeLive";
import { AttentionContext, AttentionList } from "./HomeOwn";
import { InfoDrawer, infoDefaults, InfoStrip, kindName } from "./HomeInfo";
import { BookmarkDrawer, BookmarkList, type BookmarkDraft } from "./HomeBookmarks";
import { LookDrawer } from "./HomeLook";
import { HomeImport } from "./HomeImport";
import { HomeYAML } from "./HomeYAML";
import { VersionsDrawer } from "./HomeVersions";
import { ArrangeDrawer, arrangeSuggestions } from "./HomeArrange";
import { LayoutPicker, LayoutsDrawer } from "./HomeLayouts";
import { ImportShareDrawer, ShareDrawer } from "./HomeShare";
import { tc, tn, tr } from "./i18n";
import { rich } from "./rich";
import { timeAgo } from "./time";
import { AddLinkDrawer, CardDrawer } from "./HomeCardEditor";
import { Choice, errText, SaveStatus, Toggle, type SaveState } from "./HomeDrawer";
import { arrange, arrowStep, dndItem, dndList, placeAmong, swallowClick, useDrag, type DragKind, type DragState } from "./homeDrag";
import { addressesShown, addressPref, applyTilePatch, cardLines, cardSub, removal, sentPatch, serviceIDs, settleAddresses, tileEdit, toggleAddresses, type AddressPref, type TilePatch } from "./homeModel";
import { flowRows, rowTemplate, snapWidth, widthLabel, WIDTHS } from "./homeFlow";
import { Menu } from "./Menu";
import { Icon } from "./Icons";
import { PageBar, PageHeader } from "./Shell";
import { inkOn, useReportBackdrop, wallpaperOf } from "./backdrop";
import { fmtPct } from "./ServicesPage";
import { href, navigate, useViewState, type Route } from "./route";
import { useStream } from "./useStream";
import { AdminLink, useCanEdit } from "./role";

type GroupBy = "category" | "device";

function load(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}
function save(key: string, v: string | null) {
  try {
    if (v === null) localStorage.removeItem(key);
    else localStorage.setItem(key, v);
  } catch {
    /* storage blocked: lasts for this page only */
  }
}

/** Where this browser keeps its Hide IPs choice (decision 0104: over the page's show_address). */
const addressKey = "rackward.home.addresses";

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

// The icon order (decision 0065) is the server's: uploaded → bundled → the
// app's own → a letter.
function TileIcon({ t }: { t: HomeTile }) {
  const name = t.app_name || t.name;
  const letter = (
    <span className={`tile-icon ${t.kind === "card" ? "tile-glyph" : "tile-letter"}`} style={t.kind === "card" ? undefined : { background: `hsl(${hue(name)} 52% 44%)` }} aria-hidden="true">
      {t.kind === "card" ? <Icon name={cardGlyph(t.widgets[0]?.slug)} size={20} /> : t.kind === "link" ? <Icon name="external" size={20} /> : initials(name)}
    </span>
  );
  return <CardIcon t={t} letter={letter} />;
}

function guestLine(t: HomeTile): string {
  const g = t.guest;
  if (!g) return "";
  const kind = g.kind === "vm" ? "VM" : g.kind === "lxc" ? "LXC" : tr("Container");
  const guest = `${kind} ${g.status === "running" ? tr("running") : g.status === "stopped" ? tr("stopped") : g.status}`;
  return g.host ? tr("{guest} on {host}", { guest, host: g.host }) : guest;
}

function statusLabel(t: HomeTile): string {
  switch (t.status) {
    case "up":
      return tc("status", "up");
    case "down":
      // A source's card says how its last scan went: the device itself may well be up.
      return t.kind === "source" ? tr("last scan failed") : tc("status", "down");
    case "paused":
      return tr("check paused");
    case "":
      return "";
    default:
      return tr("not checked yet");
  }
}

function tileTitle(t: HomeTile, showAddr: boolean): string {
  const parts = [t.name];
  if (t.app_name && t.app_name !== t.name) parts.push(t.app_name);
  const s = statusLabel(t);
  if (s) parts.push(s + (t.uptime_24h !== null ? `, ${tr("{share} in 24 h", { share: fmtPct(t.uptime_24h) })}` : ""));
  if (t.latency_ms !== null && t.status === "up") parts.push(`${Math.round(t.latency_ms)} ms`);
  if (t.insecure) parts.push(tr("certificate not verified"));
  if (showAddr) for (const a of t.also ?? []) parts.push(tr("also {name}: {url}", { name: a.label, url: a.url }));
  return parts.join("\n");
}

function words(q: string): string[] {
  return q.toLowerCase().split(/\s+/).filter(Boolean);
}

function matches(t: HomeTile, q: string): boolean {
  if (!q) return true;
  const hay = [t.name, t.app_name, t.device_name, t.address, t.category, t.url, t.description].join(" ").toLowerCase();
  return words(q).every((w) => hay.includes(w));
}

function bookmarkMatches(b: HomeBookmark, q: string): boolean {
  if (!q) return true;
  const hay = [b.name, b.description, b.url, b.group, b.abbr].join(" ").toLowerCase();
  return words(q).every((w) => hay.includes(w));
}

interface Group {
  name: string;
  tiles: HomeTile[];
  bookmarks: HomeBookmark[];
}

function groupOf(t: HomeTile, by: GroupBy): string {
  return by === "category" ? t.category || "Other" : t.kind === "card" ? tr("Cards") : t.kind === "link" ? tr("Links") : t.device_name || tr("Other");
}

function groupTiles(tiles: HomeTile[], by: GroupBy, cats: string[]): Group[] {
  const m = new Map<string, HomeTile[]>();
  for (const t of tiles) {
    const g = groupOf(t, by);
    if (!m.has(g)) m.set(g, []);
    m.get(g)!.push(t);
  }
  const groups = [...m.entries()].map(([name, ts]) => ({ name, tiles: ts, bookmarks: [] as HomeBookmark[] }));
  const idx = (n: string) => {
    const i = cats.indexOf(n);
    return i < 0 ? cats.length - 0.5 : i; // custom groups before "Other"'s neighbours at the end
  };
  if (by === "category") groups.sort((a, b) => idx(a.name) - idx(b.name) || a.name.localeCompare(b.name));
  else {
    const last = (n: string) => (n === tr("Links") ? 1 : n === tr("Cards") ? 2 : 0);
    groups.sort((a, b) => last(a.name) - last(b.name) || a.name.localeCompare(b.name));
  }
  return groups;
}

const fallbackLook: HomeLook = lookOf(undefined);

/** The page's card colour and opacity as CSS variables (decision 0074). */
function cardLook(l: HomeLook): { cls: string; style?: React.CSSProperties } {
  const color = l.card_color;
  if (!color && l.card_opacity >= 100) return { cls: "" };
  const ink = color ? inkOn(color) : "";
  const style = {
    "--card-base": color || "var(--panel)",
    "--card-alpha": `${l.card_opacity}%`,
    ...(ink ? { "--card-ink": ink } : {}),
  } as React.CSSProperties;
  return { cls: `home-card-custom ${ink ? "home-card-ink" : ""}`, style };
}

/** A card's own colour as a class and CSS variables (decision 0074). */
function tilePaint(t: HomeTile): { cls: string; vars?: Record<string, string> } {
  if (!t.color) return { cls: "" };
  const style = t.color_style || "tint";
  const vars: Record<string, string> = { "--tile-color": t.color };
  if (style === "solid") vars["--tile-ink"] = inkOn(t.color);
  return { cls: `tile-color tile-color-${style}`, vars };
}

const blankGroup = (name: string): HomeGroup => ({
  name, position: 0, columns: 0, collapsed: false, own: false, style: "", icon: "", tab: "", hide_header: false, parent: "", width: 0,
});

/** A grid of cards that knows how many columns it has (a card is never wider than its grid). */
function TileGrid({ list, columns, stacked, equal, edit, children }: {
  list: string;
  columns: number;
  stacked: boolean;
  equal: boolean;
  edit: boolean;
  children: (cols: number) => ReactNode;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [cols, setCols] = useState(stacked ? 1 : columns || 4);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => {
      const n = getComputedStyle(el).gridTemplateColumns.split(" ").filter(Boolean).length || 1;
      setCols((c) => (c === n ? c : n));
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [columns, stacked]);
  return (
    <div ref={ref} className={`tile-grid ${columns ? "tile-grid-cols" : ""} ${stacked ? "tile-grid-stack" : ""} ${equal ? "tile-grid-equal" : ""}`}
      style={columns && !stacked ? ({ "--cols": columns } as React.CSSProperties) : undefined} {...(edit ? dndList("tile", list) : {})}>
      {children(cols)}
    </div>
  );
}

interface TileProps {
  t: HomeTile;
  look: HomeLook;
  /** This browser's Hide IPs choice, over the page's (decision 0104). */
  addresses: AddressPref;
  edit: boolean;
  list: string;
  index: number;
  span: number;
  placeholder: boolean;
  editing: boolean;
  resizing: boolean;
  canResize: boolean;
  start: (e: React.PointerEvent, kind: DragKind, id: string, handle?: boolean) => void;
  onOpen: (t: HomeTile) => void;
  onPatch: (t: HomeTile, p: TilePatch, note?: string) => void;
  onKeyMove: (key: string, step: -1 | 1) => void;
  onResizeStart: (e: React.PointerEvent, t: HomeTile) => void;
}

function Tile({ t, look, addresses, edit, list, index, span, placeholder, editing, resizing, canResize, start, onOpen, onPatch, onKeyMove, onResizeStart }: TileProps) {
  const dot = look.status === "off" ? "" : t.status === "up" ? "up" : t.status === "down" ? "down" : t.status ? "gone" : "";
  // The lines under the name, each as the card or the page chooses (decision 0104): the description, or the
  // device's name in its place (when it isn't the card's); the full address; a guest's line.
  const lines = cardLines(t, look, addresses);
  const sub = cardSub(t, lines);
  const addr = lines.address ? t.address || t.url.replace(/^https?:\/\//i, "").replace(/\/$/, "") : "";
  const guest = lines.guest ? guestLine(t) : "";
  const paint = tilePaint(t);
  const style = span > 1 || paint.vars ? ({ ...(span > 1 ? { gridColumn: `span ${span}` } : {}), ...paint.vars } as React.CSSProperties) : undefined;
  const cls = `tile tile-${t.status || "link"} ${t.url ? "tile-open" : ""} ${t.widgets.length ? "tile-wide" : ""} ${span > 1 ? "tile-spanned" : ""} ${paint.cls}`;
  const content = (
    <>
      <span className="tile-row">
        <TileIcon t={t} />
        <span className="tile-text">
          <span className="tile-head">
            <span className="tile-name">{t.name}</span>
            {(dot || (look.stats && t.status === "up" && t.latency_ms !== null)) && (
              <span className="tile-status">
                {look.stats && t.status === "up" && t.latency_ms !== null && <span className="tile-ms">{Math.round(t.latency_ms)} ms</span>}
                {dot && look.status === "dot" && <span className={`dot dot-${dot}`} aria-label={statusLabel(t)} />}
                {dot && look.status === "text" && <span className={`tile-status-text tile-status-${dot}`}>{statusLabel(t)}</span>}
              </span>
            )}
          </span>
          {sub && <span className="tile-sub">{sub}</span>}
          {addr && <span className="tile-addr">{addr}</span>}
          {guest && <span className={`tile-guest tile-guest-${t.guest!.status}`}>{guest}</span>}
        </span>
      </span>
      {t.uptime_24h !== null && t.status === "down" && look.status !== "off" && <span className="tile-badge">{tc("status", "down")}</span>}
      {look.stats && t.uptime_24h !== null && t.status !== "down" && <span className="tile-uptime small muted">{tr("{share} up in 24 h", { share: fmtPct(t.uptime_24h) })}</span>}
      {look.problems && <TileProblems t={t} />}
      <WidgetBlocks t={t} />
      {look.live && <TileFacts t={t} />}
    </>
  );

  if (!edit) {
    return (
      // The link covers the card; what can be clicked in it (a problem, a calendar's days, a feed's items) lies above it.
      <div className={cls} style={style}>
        {t.url && <a className="tile-cover" href={t.url} target={look.target} rel="noopener noreferrer" title={tileTitle(t, lines.address)} aria-label={t.name} />}
        {content}
      </div>
    );
  }
  const keyMove = (e: KeyboardEvent) => {
    const s = arrowStep(e);
    if (s) (e.preventDefault(), onKeyMove(t.key, s));
  };
  return (
    <div className={`${cls} tile-editing ${t.hidden ? "tile-hidden" : ""} ${placeholder ? "dnd-placeholder" : ""} ${editing ? "is-editing" : ""}
      ${resizing ? "is-resizing" : ""}`} style={style} {...dndItem("tile", list, t.key, index, "x")}
      role="button" tabIndex={0} aria-label={tr("{name}: open its settings", { name: t.name })} title={tr("Drag to move · click to change")}
      onPointerDown={(e) => start(e, "tile", t.key)} onClick={() => onOpen(t)}
      onKeyDown={(e) => {
        if (e.target !== e.currentTarget) return;
        if (e.key === "Enter" || e.key === " ") (e.preventDefault(), onOpen(t));
      }}>
      {content}
      <span className="tile-ov" data-no-drag="">
        <button type="button" className="icon-btn ghost dnd-grip" aria-label={tr("Move {name} (drag, or the arrow keys)", { name: t.name })} title={tr("Drag to move")}
          onPointerDown={(e) => start(e, "tile", t.key, true)} onClick={(e) => e.stopPropagation()} onKeyDown={keyMove}>
          <Icon name="grip" size={15} />
        </button>
        <button type="button" className="icon-btn ghost" aria-pressed={t.pinned} title={t.pinned ? tr("Take out of Favorites") : tr("Pin to Favorites")}
          aria-label={t.pinned ? tr("Unpin {name}", { name: t.name }) : tr("Pin {name}", { name: t.name })}
          onClick={(e) => (e.stopPropagation(), onPatch(t, { pinned: !t.pinned }, t.pinned ? tr("{name} is out of Favorites", { name: t.name }) : tr("{name} is in Favorites", { name: t.name })))}>
          <Icon name="pin" size={15} />
        </button>
        <button type="button" className="icon-btn ghost" title={t.hidden ? tr("Show") : tr("Hide")} aria-label={t.hidden ? tr("Show {name}", { name: t.name }) : tr("Hide {name}", { name: t.name })}
          onClick={(e) => (e.stopPropagation(), onPatch(t, { hidden: !t.hidden }, t.hidden ? tr("{name} is shown", { name: t.name }) : tr("{name} is hidden", { name: t.name })))}>
          <Icon name={t.hidden ? "eye" : "eyeOff"} size={15} />
        </button>
        <button type="button" className="icon-btn ghost" title={tr("Change it")} aria-label={tr("Change {name}", { name: t.name })} onClick={(e) => (e.stopPropagation(), onOpen(t))}>
          <Icon name="edit" size={15} />
        </button>
      </span>
      {t.suggest && (
        <span className="tile-suggest" title={tr("Its container's homepage labels suggest changes: open it to see")}>
          <Icon name="tag" size={12} /> {tr("labels")}
        </span>
      )}
      {canResize && (
        <span className="tile-resize" data-no-drag="" title={tr("Drag to make it wider or narrower")} aria-hidden="true"
          onPointerDown={(e) => onResizeStart(e, t)} onClick={(e) => e.stopPropagation()} />
      )}
      {resizing && <span className="tile-span-badge">{span === 1 ? tn(1, "{n} column", "{n} columns") : tn(span, "{n} column", "{n} columns")}</span>}
    </div>
  );
}

/** A group's settings, under its heading in edit mode; each choice shows at once. */
function GroupSettings({ name, gl, tabs, sections, hasKids, canRename, canRemove, onChange, onRename, onRemove, onClose }: {
  name: string;
  gl: HomeGroup;
  tabs: string[];
  /** The groups it can go inside (decision 0082): those on the page, not itself. */
  sections: string[];
  /** Groups sit inside it: it stays on the page. */
  hasKids: boolean;
  canRename: boolean;
  canRemove: boolean;
  onChange: (c: Partial<HomeGroup>) => void;
  onRename: (n: string) => void;
  onRemove: () => void;
  onClose: () => void;
}) {
  const [icon, setIcon] = useState(false);
  const [newName, setNewName] = useState(name);
  const stacked = gl.style === "column";
  return (
    <div className="card home-group-settings" onPointerDown={(e) => e.stopPropagation()}>
      {canRename && (
        <label className="hd-field">
          <span className="hd-label">{tr("Name")}</span>
          <span className="hd-inline">
            <input value={newName} onChange={(e) => setNewName(e.target.value)} maxLength={40}
              onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), onRename(newName))} onBlur={() => newName.trim() !== name && onRename(newName)} />
          </span>
        </label>
      )}
      <div className="hd-field">
        <span className="hd-label">{tr("Width")}</span>
        <Choice label={tr("Width")} value={gl.width} onChange={(v) => onChange({ width: v })}
          options={[
            { value: 0, label: tr("Auto"), title: tr("Stacked groups share a row; others take all of it") },
            ...WIDTHS.map((w) => ({ value: w as number, label: widthLabel(w), title: w === 12 ? tr("The whole row") : tr("{share} of the row", { share: widthLabel(w) }) })),
          ]} />
        <span className="muted small">{tr("Groups go left to right and wrap when the next doesn't fit. Drag the group's right edge to change it too.")}</span>
      </div>
      {canRename && (sections.length > 0 || gl.parent) && (
        <label className="hd-field">
          <span className="hd-label">{tr("Sits in")}</span>
          {hasKids ? (
            <span className="muted small">{tr("The page: groups sit inside this one, and sections go one level deep.")}</span>
          ) : (
            <select value={gl.parent} onChange={(e) => onChange({ parent: e.target.value })}>
              <option value="">{tr("the page")}</option>
              {[...new Set([...sections, ...(gl.parent ? [gl.parent] : [])])].map((t) => (
                <option key={t} value={t}>
                  {tr("the group {name}", { name: t })}
                </option>
              ))}
            </select>
          )}
        </label>
      )}
      <div className="hd-field">
        <span className="hd-label">{tr("Cards")}</span>
        <Choice label={tr("Layout")} value={stacked ? "column" : "row"} onChange={(v) => onChange({ style: v === "column" ? "column" : "" })}
          options={[
            { value: "row", label: tr("Side by side"), title: tr("Cards in a grid across the page") },
            { value: "column", label: tr("Stacked"), title: tr("Cards in one column; stacked groups sit next to each other") },
          ]} />
      </div>
      {!stacked && (
        <div className="hd-field">
          <span className="hd-label">{tr("Columns")}</span>
          <Choice label={tr("Columns")} value={gl.columns} onChange={(v) => onChange({ columns: v })}
            options={[{ value: 0, label: tr("Auto"), title: tr("As many as fit") }, ...[1, 2, 3, 4, 5, 6].map((n) => ({ value: n, label: String(n) }))]} />
        </div>
      )}
      {tabs.length > 0 && !gl.parent && (
        <label className="hd-field">
          <span className="hd-label">{tr("Tab")}</span>
          <select value={gl.tab} onChange={(e) => onChange({ tab: e.target.value })}>
            <option value="">{tr("every tab")}</option>
            {tabs.map((t) => (
              <option key={t}>{t}</option>
            ))}
          </select>
        </label>
      )}
      <Toggle checked={!gl.hide_header} onChange={(v) => onChange({ hide_header: !v })}>{tr("Show the heading")}</Toggle>
      <Toggle checked={gl.collapsed} onChange={(v) => onChange({ collapsed: v })}>{tr("Folded (click the heading to open it)")}</Toggle>
      <div className="hd-inline">
        <button type="button" onClick={() => setIcon(!icon)} aria-expanded={icon}>
          <Icon name="tag" size={14} /> {gl.icon ? tr("Change the icon") : tr("Give it an icon")}
        </button>
        {gl.icon && (
          <button type="button" className="link-btn" onClick={() => onChange({ icon: "" })}>
            {tr("No icon")}
          </button>
        )}
        <span className="spacer" />
        {canRemove && (
          <button type="button" className="danger" onClick={onRemove}>
            <Icon name="trash" size={14} /> {tr("Remove the empty group")}
          </button>
        )}
        <button type="button" className="primary" onClick={onClose}>
          {tr("Done")}
        </button>
      </div>
      {icon && (
        <IconPicker t={{ key: "group", app: gl.icon } as unknown as HomeTile} choice={gl.icon} bundledOnly automatic={tr("None")}
          onChoice={(v) => onChange({ icon: v })} onChanged={() => undefined} />
      )}
    </div>
  );
}

type DrawerState =
  | { kind: "card"; key: string; setup?: string; made?: boolean } // made: just added for a widget, which setup names while it has none (decision 0101)
  | { kind: "card-new"; group?: string }
  | { kind: "link-new"; group?: string }
  | { kind: "look" }
  | { kind: "versions" } // decision 0105
  | { kind: "arrange" } // decision 0106
  | { kind: "layouts" } // decision 0109
  | { kind: "share" } // decision 0110
  | { kind: "share-import" }
  | { kind: "info"; id: number }
  | { kind: "info-widget" }
  | { kind: "bookmark"; id: number }
  | { kind: "bookmark-new"; group?: string }
  | null;

interface Toast {
  id: number;
  msg: string;
  undo?: () => void;
}

/** What other pages want looked at, each leading there (decision 0141). Nothing to look at: nothing said. */
function FoundElsewhere({ s }: { s: Summary }) {
  const out = s.exposures.fix + s.exposures.check;
  const eol = s.assets.eol_soon + s.assets.eol_past;
  const list: [number, boolean, Route, string][] = [
    [out, s.exposures.fix > 0, { page: "exposure" }, tn(out, "{n} exposure to check", "{n} exposures to check")],
    [s.certificates.expiring, s.certificates.expired > 0, { page: "domains" }, tn(s.certificates.expiring, "{n} certificate running out", "{n} certificates running out")],
    [eol, false, { page: "assets" }, s.assets.eol_soon ? tn(eol, "{n} thing near end of life", "{n} things near end of life") : tn(eol, "{n} thing past end of life", "{n} things past end of life")],
  ];
  return list
    .filter(([k]) => k > 0)
    .map(([, bad, to, text]) => (
      <span key={text}>
        {" · "}
        <a className={bad ? "bad" : "warn-text"} href={href(to)}>
          {text}
        </a>
      </span>
    ));
}

export function HomePage({ onLoggedOut, layout }: { onLoggedOut: () => void; layout?: string }) {
  // Decision 0109: a layout opened by URL is this tab's; otherwise this browser's choice.
  const [picked, setPicked] = useState(() => layout ?? chosenHomeLayout());
  useEffect(() => setPicked(layout ?? chosenHomeLayout()), [layout]);
  const [data, setDataState] = useState<HomeData | null>(null);
  const dataRef = useRef<HomeData | null>(null);
  const setData = useCallback((f: (d: HomeData | null) => HomeData | null) => {
    setDataState((d) => {
      const n = f(d);
      dataRef.current = n;
      return n;
    });
  }, []);
  const [err, setErr] = useState("");
  // A view-only user (decision 0145) looks at Home; what they fold is theirs until the page is left.
  const edits = useCanEdit();
  const [ownFolds, setOwnFolds] = useState<Map<string, boolean>>(new Map());
  const [q, setQ] = useState("");
  const [by, setBy] = useState<GroupBy>(() => (load("rackward.home.group") === "device" ? "device" : "category"));
  // The addresses under the cards: the page's setting, unless this browser chose otherwise with Hide IPs, for a
  // screenshot or a screen others see (decision 0104).
  const [addrPref, setAddrPref] = useState<AddressPref>(() => addressPref(load(addressKey)));
  const [edit, setEdit] = useState(false);
  const [attnOpen, setAttnOpen] = useState(false);
  const [showHidden, setShowHidden] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [yamlOpen, setYamlOpen] = useState(false);
  const [tab, setTab] = useViewState("tab", () => load("rackward.home.tab") ?? "");
  const [drawer, setDrawer] = useState<DrawerState>(null);
  const [groupOpen, setGroupOpen] = useState<string | null>(null);
  const [newGroup, setNewGroup] = useState<string | null>(null);
  const [resize, setResize] = useState<{ key: string; span: number } | null>(null);
  const [gResize, setGResize] = useState<{ name: string; width: number } | null>(null);
  const [toast, setToast] = useState<Toast | null>(null);
  const [saveState, setSaveState] = useState<SaveState>("idle");
  const [saveErr, setSaveErr] = useState("");
  // Drafts drawn while something is edited in the drawer.
  const [lookDraft, setLookDraft] = useState<HomeLook | null>(null);
  const [bgDraft, setBgDraft] = useState<string | null | undefined>(undefined);
  const [infoDrafts, setInfoDrafts] = useState<Map<number, Record<string, string>>>(new Map());
  const [bmDrafts, setBmDrafts] = useState<Map<number, BookmarkDraft>>(new Map());
  const [previews, setPreviews] = useState<Map<string, WidgetValues>>(new Map());
  const search = useRef<HTMLInputElement>(null);
  const refocus = useRef<{ kind: DragKind; id: string } | null>(null);
  // The edit mode's widget catalog and settings (never on the page otherwise).
  const [defs, setDefs] = useState<WidgetDefs | null>(null);
  const [configs, setConfigs] = useState<WidgetConfig[]>([]);

  // Card changes waiting to be sent (and sent but not yet answered): a reload keeps drawing them.
  const pend = useRef(new Map<string, { patch: TilePatch; timer: number; v: number }>());
  const inflight = useRef(new Map<string, { patch: TilePatch; v: number }>());
  const ver = useRef(0);
  const running = useRef(0);

  const withPending = useCallback((d: HomeData): HomeData => {
    if (!pend.current.size && !inflight.current.size) return d;
    return {
      ...d,
      tiles: d.tiles.map((t) => {
        let n = t;
        const a = inflight.current.get(t.key);
        if (a) n = applyTilePatch(n, a.patch);
        const b = pend.current.get(t.key);
        if (b) n = applyTilePatch(n, b.patch);
        return n;
      }),
    };
  }, []);

  const reload = useCallback(() => {
    setHomeLayout(picked);
    api
      .home()
      .then((d) => {
        // The layout asked for is gone: back to the main one, and this browser forgets it.
        if ((picked || "main") !== d.layout && !layout) setHomeLayout("", true);
        setData(() => withPending(d));
        setErr("");
      })
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : tr("Could not load the start page."));
      });
  }, [onLoggedOut, setData, withPending, picked, layout]);
  useEffect(reload, [reload]);
  /** Shows a layout in this browser, from now on (a tab opened on one by URL comes back to plain Home). */
  const pickLayout = (slug: string) => {
    setHomeLayout(slug, true);
    setPicked(slug === "main" ? "" : slug);
    if (layout !== undefined) navigate({ page: "home" }, true);
  };
  const layoutName = data && data.layouts.length > 1 ? data.layouts.find((l) => l.slug === data.layout)?.name : undefined;
  const reloadWidgets = useCallback(() => {
    api
      .widgets()
      .then(setConfigs)
      .catch(() => undefined);
  }, []);
  useEffect(() => {
    if (!edit || !data?.widgets) return;
    api
      .widgetDefs()
      .then(setDefs)
      .catch((x) => setErr(x instanceof HttpError ? x.message : tr("Could not load the widgets.")));
    reloadWidgets();
  }, [edit, data?.widgets, reloadWidgets]);
  // Home is open: widgets are read at their own pace (not every 5 minutes).
  useEffect(() => {
    const beat = () => {
      if (document.visibilityState === "visible") api.watchHome().catch(() => undefined);
    };
    const id = window.setInterval(beat, 60_000);
    document.addEventListener("visibilitychange", beat);
    return () => (window.clearInterval(id), document.removeEventListener("visibilitychange", beat));
  }, []);
  // New values from the stream go straight onto their cards.
  const onWidgets = useCallback(
    (ws: WidgetValues[]) => {
      setData((d) => {
        if (!d) return d;
        const byId = new Map(ws.map((w) => [w.id, w]));
        return {
          ...d,
          info: d.info.map((it) => (it.widget && byId.has(it.widget.id) ? { ...it, widget: { ...byId.get(it.widget.id)!, tile: it.widget.tile } } : it)),
          tiles: d.tiles.map((t) =>
            t.widgets.some((w) => byId.has(w.id))
              ? { ...t, widgets: t.widgets.map((w) => (byId.has(w.id) ? { ...byId.get(w.id)!, tile: w.tile } : w)) }
              : t,
          ),
        };
      });
    },
    [setData],
  );
  const changed = useCallback(() => (reload(), reloadWidgets()), [reload, reloadWidgets]);
  // "N things need updating" (M19): from the Updates page's count.
  const [outdated, setOutdated] = useState(0);
  const reloadUpdates = useCallback(() => {
    api
      .updates()
      .then((u) => setOutdated(u.summary.outdated))
      .catch(() => undefined);
  }, []);
  useEffect(reloadUpdates, [reloadUpdates]);
  // What the Exposure, Domains and Assets pages want looked at (decision 0141).
  const [found, setFound] = useState<Summary | null>(null);
  const pages = data?.look.pages;
  const reloadFound = useCallback(() => {
    if (!pages) return setFound(null);
    api
      .summary()
      .then(setFound)
      .catch(() => undefined);
  }, [pages]);
  useEffect(reloadFound, [reloadFound]);
  // "N notes due for review" (M29): only the notes that are due come back.
  const [dueNotes, setDueNotes] = useState(0);
  useEffect(() => {
    if (!edits) return;
    api
      .notes({ due: true })
      .then((r) => setDueNotes(r.due_count))
      .catch(() => undefined);
  }, [edits]);
  const stream = useStream({
    onEvents: reload,
    onCycle: () => (reload(), reloadUpdates(), reloadFound()),
    onChecks: reload,
    onHome: reload,
    onMedia: reload,
    onUpdates: reloadUpdates,
    onWidgets,
    onError: () => undefined,
  });

  // --- saving ---

  const showToast = useCallback((msg: string, undo?: () => void) => {
    setToast({ id: Date.now(), msg, undo });
  }, []);
  useEffect(() => {
    if (!toast) return;
    const id = window.setTimeout(() => setToast((x) => (x?.id === toast.id ? null : x)), toast.undo ? 7000 : 3500);
    return () => window.clearTimeout(id);
  }, [toast]);

  /** Tracks a save: "Saving…", then "Saved", or the error and a reload to show what's really stored. */
  const run = useCallback(
    (p: Promise<unknown>, what = tr("Could not save.")) => {
      running.current++;
      setSaveState("saving");
      return p
        .then(
          () => true,
          (x) => {
            const m = errText(x, what);
            setSaveErr(m);
            setErr(m);
            setSaveState("error");
            reload();
            return false;
          },
        )
        .finally(() => {
          running.current--;
          if (!running.current && !pend.current.size) setSaveState((s) => (s === "error" ? s : "saved"));
        });
    },
    [reload],
  );

  const flushTile = useCallback(
    (key: string) => {
      const e = pend.current.get(key);
      if (!e) return Promise.resolve(true);
      window.clearTimeout(e.timer);
      pend.current.delete(key);
      const t = dataRef.current?.tiles.find((x) => x.key === key);
      if (!t) return Promise.resolve(true);
      inflight.current.set(key, { patch: e.patch, v: e.v });
      return run(api.saveTile(key, tileEdit(t, sentPatch(e.patch)))).finally(() => {
        if (inflight.current.get(key)?.v === e.v) inflight.current.delete(key);
      });
    },
    [run],
  );
  const flushAll = useCallback(() => Promise.all([...pend.current.keys()].map(flushTile)), [flushTile]);
  // Leaving Home, hiding the tab or closing it saves what is still waiting (decision 0075).
  const flushAllRef = useRef(flushAll);
  flushAllRef.current = flushAll;
  useEffect(() => {
    const away = () => {
      if (document.visibilityState === "hidden") void flushAllRef.current();
    };
    const leave = () => void flushAllRef.current();
    document.addEventListener("visibilitychange", away);
    window.addEventListener("pagehide", leave);
    return () => {
      document.removeEventListener("visibilitychange", away);
      window.removeEventListener("pagehide", leave);
      void flushAllRef.current();
    };
  }, []);

  /** A change to a card: drawn now, saved after `delay` ms (merged with any change still waiting). */
  const patchTile = useCallback(
    (key: string, p: TilePatch, delay = 0) => {
      setData((d) => d && { ...d, tiles: d.tiles.map((t) => (t.key === key ? applyTilePatch(t, p) : t)) });
      const cur = pend.current.get(key);
      if (cur) window.clearTimeout(cur.timer);
      const v = ++ver.current;
      pend.current.set(key, { patch: { ...cur?.patch, ...p }, v, timer: window.setTimeout(() => void flushTile(key), delay) });
      setSaveState("saving");
    },
    [flushTile, setData],
  );

  /** Pin or hide from the card's toolbar, with an Undo. */
  const quickPatch = (t: HomeTile, p: TilePatch, note?: string) => {
    const back: TilePatch = {};
    if (p.pinned !== undefined) back.pinned = t.pinned;
    if (p.hidden !== undefined) back.hidden = t.hidden;
    patchTile(t.key, p);
    if (note) showToast(note, () => patchTile(t.key, back));
  };

  // --- what's shown ---

  const look: HomeLook = lookDraft ?? data?.look ?? fallbackLook;
  const quick = look.quick_launch;
  // A picked image is drawn until the server's address for it (or its removal) arrives.
  useEffect(() => setBgDraft(undefined), [data?.background]);
  const bg = bgDraft === null ? undefined : bgDraft ?? data?.background;
  // The app frame draws the background behind every page (decision 0074).
  useReportBackdrop(data ? { background: bg, look } : undefined);

  // "/" focuses the search; with quick launch (M36), typing anywhere starts it.
  useEffect(() => {
    const k = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT" || el.isContentEditable)) return;
      if (e.key === "/") {
        e.preventDefault();
        search.current?.focus();
      } else if (quick && !edit && e.key.length === 1 && e.key !== " " && !e.ctrlKey && !e.metaKey && !e.altKey) {
        e.preventDefault();
        setQ((x) => x + e.key);
        search.current?.focus();
      }
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [quick, edit]);

  const addrShown = addressesShown(addrPref, look.show_address);
  const toggleAddr = () => {
    const n = toggleAddresses(addrPref, look.show_address);
    setAddrPref(n);
    save(addressKey, n);
  };
  // Once the page's setting is known, a saved choice it already makes is dropped.
  const savedShowAddress = data?.look?.show_address;
  useEffect(() => {
    if (savedShowAddress === undefined) return;
    setAddrPref((p) => {
      const n = settleAddresses(p, savedShowAddress);
      if (n !== p) save(addressKey, n);
      return n;
    });
  }, [savedShowAddress]);
  const pickGroup = (g: GroupBy) => {
    setBy(g);
    save("rackward.home.group", g);
  };

  const cats = useMemo(() => data?.categories ?? [], [data]);
  const tiles = useMemo(() => data?.tiles ?? [], [data]);
  const tileMap = useMemo(() => new Map(tiles.map((t) => [t.key, t])), [tiles]);
  const allBookmarks = useMemo(
    () =>
      (data?.bookmarks ?? []).map((b) => {
        const d = bmDrafts.get(b.id);
        if (!d) return b;
        const icon = d.icon !== b.icon ? (d.icon ? `/api/home/icons/bundled/${encodeURIComponent(d.icon)}` : undefined) : b.icon_url;
        return { ...b, ...d, icon_url: icon, icon_dark: d.icon !== b.icon ? icon : b.icon_dark };
      }),
    [data, bmDrafts],
  );
  const bmMap = useMemo(() => new Map(allBookmarks.map((b) => [String(b.id), b])), [allBookmarks]);
  // A widget's test values replace its values on the card while it's edited (decision 0073).
  const withPreview = useCallback(
    (t: HomeTile): HomeTile => {
      if (!previews.size) return t;
      const ws = t.widgets.map((w) => previews.get(`${t.key}:${w.id}`) ?? w);
      const added = previews.get(`${t.key}:-1`);
      return { ...t, widgets: added ? [...ws, added] : ws };
    },
    [previews],
  );
  const shown = tiles.filter((t) => !t.hidden && matches(t, q));
  const hidden = tiles.filter((t) => t.hidden && matches(t, q));
  const pinned = shown.filter((t) => t.pinned);
  const looks = new Map<string, HomeGroup>((data?.groups ?? []).map((g) => [g.name, g]));
  const allGroups = groupTiles(
    shown.filter((t) => !t.pinned),
    by,
    cats,
  );
  // Bookmark groups (M36) sit among the card groups; one with a card group's name joins it.
  for (const b of allBookmarks.filter((b) => bookmarkMatches(b, q))) {
    let g = allGroups.find((x) => x.name === b.group);
    if (!g) {
      g = { name: b.group, tiles: [], bookmarks: [] };
      allGroups.push(g);
    }
    g.bookmarks.push(b);
  }
  // Groups made in edit mode (decision 0073) show there while empty, as places to drop into.
  if (edit && by === "category" && !q) {
    for (const g of data?.groups ?? []) {
      if (g.own && !allGroups.some((x) => x.name === g.name)) allGroups.push({ name: g.name, tiles: [], bookmarks: [] });
    }
  }
  // Sections (decision 0082): a group sits inside the group its parent names, one level deep, when cards are
  // grouped by category. A section shows whenever a group inside it does, even with nothing of its own.
  const parentOf = (name: string): string => {
    const p = by === "category" ? looks.get(name)?.parent ?? "" : "";
    return p && p !== name && !looks.get(p)?.parent ? p : "";
  };
  for (const g of [...allGroups]) {
    const p = parentOf(g.name);
    if (p && !allGroups.some((x) => x.name === p)) allGroups.push({ name: p, tiles: [], bookmarks: [] });
  }
  // A group's own place, when someone moved it, comes before the usual order.
  allGroups.sort((a, b) => (looks.get(a.name)?.position || 1e6) - (looks.get(b.name)?.position || 1e6));
  // Tabs (M36): a group without a tab shows on every tab; searching shows them all. A group in a section goes with it.
  const tabs = look.tabs;
  const curTab = tabs.includes(tab) ? tab : tabs[0] ?? "";
  const tabOf = (name: string) => looks.get(parentOf(name) || name)?.tab;
  const groups = allGroups.filter((g) => !curTab || q || !tabOf(g.name) || tabOf(g.name) === curTab);
  const byName = new Map(groups.map((g) => [g.name, g]));
  const topGroups = groups.filter((g) => !byName.has(parentOf(g.name)));
  const kidsOf = (name: string) => groups.filter((g) => parentOf(g.name) === name).map((g) => g.name);
  const hasKids = (name: string) => groups.some((g) => parentOf(g.name) === name);
  const groupNames = [...new Set([...cats, ...tiles.map((t) => t.category), ...(data?.groups ?? []).filter((g) => g.own).map((g) => g.name)])].filter(Boolean);
  const bookmarkGroups = [...new Set([...allBookmarks.map((b) => b.group), ...allGroups.map((g) => g.name)])];
  const pickTab = (t: string) => {
    setTab(t);
    save("rackward.home.tab", t);
  };

  // The lists as drawn before a drag: what a drop is worked out from.
  const lists = new Map<string, string[]>();
  lists.set("__pinned", pinned.map((t) => t.key));
  lists.set("__hidden", hidden.map((t) => t.key));
  for (const g of groups) lists.set(`g:${g.name}`, g.tiles.map((t) => t.key));
  for (const g of groups) lists.set(`b:${g.name}`, g.bookmarks.map((b) => String(b.id)));
  lists.set("groups", topGroups.map((g) => g.name));
  for (const g of topGroups) if (hasKids(g.name)) lists.set(`sec:${g.name}`, kidsOf(g.name));
  lists.set("info", (data?.info ?? []).map((i) => String(i.id)));
  const listsRef = useRef(lists);
  listsRef.current = lists;
  const allGroupsRef = useRef(allGroups);
  allGroupsRef.current = allGroups;
  const hasKidsRef = useRef(hasKids);
  hasKidsRef.current = hasKids;

  // --- moving things (drag and drop, and the arrow keys) ---

  const tileGroupOf = (key: string) => {
    const t = dataRef.current?.tiles.find((x) => x.key === key);
    return t ? groupOf(t, by) : "";
  };
  const accepts = (kind: DragKind, id: string, list: string) => {
    switch (kind) {
      case "tile":
        return list === "__pinned" || list === "__hidden" || (list.startsWith("g:") && (by === "category" || list === `g:${tileGroupOf(id)}`));
      case "bookmark":
        return list.startsWith("b:");
      case "group":
        // Into a section only when it has none of its own (one level), and never into itself.
        return list === "groups" || (list.startsWith("sec:") && list.slice(4) !== id && !hasKidsRef.current(id));
      case "info":
        return list === "info";
    }
  };

  const dropTile = (d: DragState) => {
    const cur = dataRef.current;
    const t = cur?.tiles.find((x) => x.key === d.id);
    if (!cur || !t) return;
    const to = d.over.list;
    const p: TilePatch = {};
    let note = tr("Moved {name}", { name: t.name });
    if (to === "__pinned") {
      if (!t.pinned) (p.pinned = true), (note = tr("{name} is in Favorites", { name: t.name }));
      if (t.hidden) p.hidden = false;
    } else if (to === "__hidden") {
      if (!t.hidden) (p.hidden = true), (note = tr("{name} is hidden", { name: t.name }));
      if (t.pinned) p.pinned = false;
    } else {
      const g = to.slice(2);
      if (t.pinned) p.pinned = false;
      if (t.hidden) p.hidden = false;
      if (by === "category" && g !== t.category) p.category = g;
      if (p.category || t.pinned || t.hidden) note = tr("Moved {name} to {group}", { name: t.name, group: g });
    }
    const before = cur.tiles.map((x) => x.key);
    const order = placeAmong(before, t.key, arrange(to, listsRef.current.get(to) ?? [], d));
    const reorder = (keys: string[], patch?: TilePatch, back?: HomeTile) =>
      setData((x) => {
        if (!x) return x;
        const m = new Map(x.tiles.map((y) => [y.key, y]));
        if (patch) m.set(t.key, applyTilePatch(m.get(t.key)!, patch));
        if (back) m.set(t.key, { ...m.get(t.key)!, pinned: back.pinned, hidden: back.hidden, category: back.category, custom_category: back.custom_category });
        return { ...x, tiles: keys.map((k) => m.get(k)!).filter(Boolean) };
      });
    reorder(order, p);
    const changes = Object.keys(p).length > 0;
    void run(
      (async () => {
        if (changes) await api.saveTile(t.key, tileEdit(t, p));
        await api.orderTiles(order);
      })(),
      tr("Could not move the card."),
    );
    showToast(note, () => {
      reorder(before, undefined, t);
      void run(
        (async () => {
          if (changes) await api.saveTile(t.key, tileEdit(t, {}));
          await api.orderTiles(before);
        })(),
      );
    });
  };

  const dropGroup = (d: DragState) => {
    const before = allGroupsRef.current.map((g) => g.name);
    const order = placeAmong(before, d.id, arrange(d.over.list, listsRef.current.get(d.over.list) ?? [], d));
    const was = dataRef.current?.groups.find((g) => g.name === d.id)?.parent ?? "";
    const parent = d.over.list.startsWith("sec:") ? d.over.list.slice(4) : "";
    const setOrder = (names: string[], parentNow: string) =>
      setData((x) => {
        if (!x) return x;
        const m = new Map(x.groups.map((g) => [g.name, g]));
        for (const n of names) if (!m.has(n)) m.set(n, blankGroup(n));
        m.set(d.id, { ...m.get(d.id)!, parent: parentNow });
        return { ...x, groups: [...m.values()].map((g) => ({ ...g, position: names.includes(g.name) ? names.indexOf(g.name) + 1 : g.position })) };
      });
    const save = (names: string[], parentNow: string) => async () => {
      if (parentNow !== was || parent !== was) {
        const g = { ...(dataRef.current?.groups.find((y) => y.name === d.id) ?? blankGroup(d.id)) };
        await api.saveGroup(d.id, { columns: g.columns, collapsed: g.collapsed, parent: parentNow });
      }
      await api.orderGroups(names);
    };
    setOrder(order, parent);
    void run(save(order, parent)(), tr("Could not move the group."));
    const note = parent !== was ? (parent ? tr("Moved {name} into {group}", { name: d.id, group: parent }) : tr("Moved {name} out of {group}", { name: d.id, group: was })) : tr("Moved the group {name}", { name: d.id });
    showToast(note, () => {
      setOrder(before, was);
      void run(save(before, was)());
    });
  };

  const dropBookmark = (d: DragState) => {
    const cur = dataRef.current;
    const b = cur?.bookmarks.find((x) => String(x.id) === d.id);
    if (!cur || !b) return;
    const g = d.over.list.slice(2);
    const before = cur.bookmarks.map((x) => String(x.id));
    const order = placeAmong(before, d.id, arrange(d.over.list, listsRef.current.get(d.over.list) ?? [], d));
    const apply = (ids: string[], group: string) =>
      setData((x) => {
        if (!x) return x;
        const m = new Map(x.bookmarks.map((y) => [String(y.id), y]));
        m.set(d.id, { ...m.get(d.id)!, group });
        return { ...x, bookmarks: ids.map((k) => m.get(k)!).filter(Boolean) };
      });
    apply(order, g);
    const fields = { group: b.group, name: b.name, abbr: b.abbr, icon: b.icon, url: b.url, description: b.description };
    void run(
      (async () => {
        if (g !== b.group) await api.saveBookmark(b.id, { ...fields, group: g });
        await api.orderBookmarks(order.map(Number));
      })(),
      tr("Could not move the bookmark."),
    );
    showToast(g !== b.group ? tr("Moved {name} to {group}", { name: b.name, group: g }) : tr("Moved {name}", { name: b.name }), () => {
      apply(before, b.group);
      void run(
        (async () => {
          if (g !== b.group) await api.saveBookmark(b.id, fields);
          await api.orderBookmarks(before.map(Number));
        })(),
      );
    });
  };

  const dropInfo = (d: DragState) => {
    const before = listsRef.current.get("info") ?? [];
    const order = arrange("info", before, d);
    const apply = (ids: string[]) =>
      setData((x) => {
        if (!x) return x;
        const m = new Map(x.info.map((i) => [String(i.id), i]));
        return { ...x, info: ids.map((k) => m.get(k)!).filter(Boolean) };
      });
    apply(order);
    void run(api.orderInfo(order.map(Number)), tr("Could not move it."));
  };

  const onDrop = (d: DragState) => {
    switch (d.kind) {
      case "tile":
        return dropTile(d);
      case "group":
        return dropGroup(d);
      case "bookmark":
        return dropBookmark(d);
      case "info":
        return dropInfo(d);
    }
  };
  const { drag, start } = useDrag({ accepts, onDrop });

  /** The arrow keys on a grip: one place earlier or later in its list. */
  const keyMove = (kind: DragKind, id: string, step: -1 | 1) => {
    let list = "";
    for (const [name, ids] of listsRef.current) {
      const groupList = name === "groups" || name.startsWith("sec:");
      if (ids.includes(id) && (kind === "tile" ? name.startsWith("g:") || name.startsWith("__") : kind === "bookmark" ? name.startsWith("b:") : kind === "group" ? groupList : name === "info")) {
        list = name;
        break;
      }
    }
    const ids = listsRef.current.get(list) ?? [];
    const i = ids.indexOf(id);
    const j = i + step;
    if (i < 0 || j < 0 || j >= ids.length) return;
    refocus.current = { kind, id };
    onDrop({ kind, id, from: { list, index: i }, over: { list, index: j } });
  };
  useEffect(() => {
    const r = refocus.current;
    if (!r) return;
    refocus.current = null;
    document.querySelector<HTMLElement>(`[data-dnd-kind="${r.kind}"][data-dnd-id="${CSS.escape(r.id)}"] .dnd-grip`)?.focus();
  });

  // A card's corner: drag to make it wider or narrower.
  const startResize = (e: React.PointerEvent, t: HomeTile) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const tileEl = (e.currentTarget as HTMLElement).closest<HTMLElement>(".tile");
    const grid = tileEl?.closest<HTMLElement>(".tile-grid");
    if (!tileEl || !grid) return;
    const cs = getComputedStyle(grid);
    const cols = cs.gridTemplateColumns.split(" ").filter(Boolean).length || 1;
    const gap = parseFloat(cs.columnGap) || 0;
    const colW = (grid.clientWidth - gap * (cols - 1)) / cols;
    const startW = tileEl.getBoundingClientRect().width;
    const x0 = e.clientX;
    const most = Math.min(4, cols);
    let span = Math.min(Math.max(1, t.span ?? 0), most);
    setResize({ key: t.key, span });
    document.body.classList.add("dnd-resizing");
    const mv = (ev: PointerEvent) => {
      const n = Math.max(1, Math.min(most, Math.round((startW + ev.clientX - x0 + gap) / (colW + gap))));
      if (n !== span) (span = n), setResize({ key: t.key, span: n });
    };
    const end = () => {
      window.removeEventListener("pointermove", mv);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
      document.body.classList.remove("dnd-resizing");
      swallowClick();
      setResize(null);
      const v = span > 1 ? span : 0;
      if ((t.span ?? 0) !== v) {
        patchTile(t.key, { span: v });
        const was = t.span ?? 0;
        showToast(tn(Math.max(1, v), "{name} is {n} column wide", "{name} is {n} columns wide", { name: t.name }), () => patchTile(t.key, { span: was }));
      }
    };
    window.addEventListener("pointermove", mv);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
  };

  // A group's right edge: drag to set its width in its row (decision 0082), rounded to ¼ ⅓ ½ ⅔ ¾ or all of it.
  const startGroupResize = (e: React.PointerEvent, name: string) => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const el = (e.currentTarget as HTMLElement).closest<HTMLElement>(".home-group");
    const row = el?.closest<HTMLElement>(".home-row");
    if (!el || !row) return;
    const left = el.getBoundingClientRect().left;
    const whole = row.clientWidth;
    const was = looks.get(name)?.width ?? 0;
    let width = was || snapWidth((el.getBoundingClientRect().width / whole) * 12);
    setGResize({ name, width });
    document.body.classList.add("dnd-resizing");
    const mv = (ev: PointerEvent) => {
      const w = snapWidth(((ev.clientX - left) / whole) * 12);
      if (w !== width) (width = w), setGResize({ name, width: w });
    };
    const end = () => {
      window.removeEventListener("pointermove", mv);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
      document.body.classList.remove("dnd-resizing");
      swallowClick();
      setGResize(null);
      if (width !== was) {
        saveGroupLook(name, { width });
        showToast(width === 12 ? tr("{name} takes the whole row", { name }) : tr("{name} takes {share} of its row", { name, share: widthLabel(width) }), () => saveGroupLook(name, { width: was }));
      }
    };
    window.addEventListener("pointermove", mv);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
  };

  // --- groups ---

  const groupBody = (g: HomeGroup) => ({
    columns: g.columns, collapsed: g.collapsed, style: g.style, icon: g.icon, tab: g.tab, hide_header: g.hide_header, parent: g.parent, width: g.width,
  });
  const saveGroupLook = (name: string, change: Partial<HomeGroup>) => {
    const g = { ...(looks.get(name) ?? blankGroup(name)), ...change };
    setData((x) => x && { ...x, groups: x.groups.some((y) => y.name === name) ? x.groups.map((y) => (y.name === name ? g : y)) : [...x.groups, g] });
    void run(api.saveGroup(name, groupBody(g)), tr("Could not save the group."));
  };
  const addGroup = (raw: string) => {
    const name = raw.trim();
    setNewGroup(null);
    if (!name) return;
    if (!allGroups.some((g) => g.name === name)) {
      const pos = Math.max(0, ...(data?.groups ?? []).map((g) => g.position)) + 1;
      setData((x) => x && { ...x, groups: [...x.groups, { ...blankGroup(name), own: true, position: pos }] });
      void run(api.saveGroup(name, { columns: 0, collapsed: false, own: true }), tr("Could not make the group."));
    }
    window.setTimeout(() => document.querySelector(`[data-dnd-kind="group"][data-dnd-id="${CSS.escape(name)}"]`)?.scrollIntoView({ block: "center", behavior: "smooth" }), 50);
    showToast(tr("Made the group {name}: drag cards or bookmarks into it", { name }));
  };
  const renameGroup = (old: string, raw: string) => {
    const name = raw.trim();
    if (!name || name === old || !data) return;
    setGroupOpen(name);
    const gl = looks.get(old);
    const moving = data.tiles.filter((t) => t.category === old);
    const bms = data.bookmarks.filter((b) => b.group === old);
    const kids = data.groups.filter((g) => g.parent === old);
    const order = allGroups.map((g) => (g.name === old ? name : g.name)).filter((n, i, a) => a.indexOf(n) === i);
    setData((x) =>
      x && {
        ...x,
        tiles: x.tiles.map((t) => (t.category === old ? applyTilePatch(t, { category: name }) : t)),
        bookmarks: x.bookmarks.map((b) => (b.group === old ? { ...b, group: name } : b)),
        groups: [
          ...x.groups.filter((g) => g.name !== old && g.name !== name).map((g) => (g.parent === old ? { ...g, parent: name } : g)),
          { ...(gl ?? blankGroup(name)), name, position: order.indexOf(name) + 1 },
        ],
      },
    );
    void run(
      (async () => {
        for (const t of moving) await api.saveTile(t.key, tileEdit(t, { category: name }));
        for (const b of bms) await api.saveBookmark(b.id, { group: name, name: b.name, abbr: b.abbr, icon: b.icon, url: b.url, description: b.description });
        if (gl) await api.saveGroup(name, { ...groupBody(gl), own: gl.own });
        for (const k of kids) await api.saveGroup(k.name, { ...groupBody(k), parent: name });
        await api.orderGroups(order);
        if (gl) await api.removeGroup(old).catch(() => undefined);
      })(),
      tr("Could not rename the group."),
    );
    showToast(tr("Renamed {old} to {name}", { old, name }));
  };
  const removeGroup = (name: string) => {
    setGroupOpen(null);
    // The groups inside it go back on the page, as the server does.
    setData((x) => x && { ...x, groups: x.groups.filter((g) => g.name !== name).map((g) => (g.parent === name ? { ...g, parent: "" } : g)) });
    void run(api.removeGroup(name), tr("Could not remove the group."));
  };

  // --- the drawer ---

  const openDrawer = (d: DrawerState) => {
    void flushAll();
    if (!(d?.kind === "card" && drawer?.kind === "card" && d.key === drawer.key)) dropEmpty(drawer);
    else if (drawer.made) return; // a click on the card being set up
    setDrawer(d);
    if (d?.kind === "card") {
      window.setTimeout(() => document.querySelector(`[data-dnd-kind="tile"][data-dnd-id="${CSS.escape(d.key)}"]`)?.scrollIntoView({ block: "nearest", behavior: "smooth" }), 30);
    }
  };
  /** A card added for a widget that was never set up goes again (decision 0101). */
  const dropEmpty = (d: DrawerState) => {
    if (d?.kind !== "card" || !d.made) return;
    const key = d.key;
    // A widget that could be read is being added as the editor closes: look a moment later.
    window.setTimeout(() => {
      void api.widgets().then(async (ws) => {
        const t = dataRef.current?.tiles.find((x) => x.key === key);
        if (!t || t.url || ws.some((w) => w.tile === key)) return;
        await api.resetTile(key);
        setData((x) => x && { ...x, tiles: x.tiles.filter((y) => y.key !== key) });
        showToast(tr("Removed the empty card {name}: nothing was set up on it", { name: t.name }));
      }, () => undefined);
    }, 2500);
  };
  const closeDrawer = () => {
    void flushAll();
    dropEmpty(drawer);
    setDrawer(null);
  };
  const setPreview = useCallback((key: string, v: WidgetValues | null) => {
    setPreviews((m) => {
      if (!v && !m.has(key)) return m;
      const n = new Map(m);
      if (v) n.set(key, v);
      else n.delete(key);
      return n;
    });
  }, []);

  const addInfo = async (kind: InfoKind) => {
    if (kind === "widget") return openDrawer({ kind: "info-widget" });
    try {
      const r = await api.addInfo(kind, infoDefaults[kind]);
      setData((x) => x && { ...x, info: [...x.info, { id: r.id, kind, settings: infoDefaults[kind] }] });
      openDrawer({ kind: "info", id: r.id });
      reload();
    } catch (x) {
      setErr(errText(x, tr("Could not add it.")));
    }
  };
  const removeInfo = (it: HomeInfo) => {
    const at = (data?.info ?? []).findIndex((x) => x.id === it.id);
    setData((x) => x && { ...x, info: x.info.filter((y) => y.id !== it.id) });
    if (drawer?.kind === "info" && drawer.id === it.id) setDrawer(null);
    void run(api.removeInfo(it.id), tr("Could not remove it."));
    if (it.kind === "widget") return showToast(tr("Removed the widget"));
    showToast(tr("Removed: {name}", { name: kindName[it.kind] }), () => {
      void run(
        (async () => {
          const r = await api.addInfo(it.kind, it.settings);
          const ids = (dataRef.current?.info ?? []).map((x) => x.id).filter((x) => x !== r.id);
          ids.splice(Math.max(0, at), 0, r.id);
          await api.orderInfo(ids);
          reload();
        })(),
      );
    });
  };
  const removeBookmark = (b: HomeBookmark) => {
    setData((x) => x && { ...x, bookmarks: x.bookmarks.filter((y) => y.id !== b.id) });
    setDrawer(null);
    void run(api.removeBookmark(b.id), tr("Could not remove the bookmark."));
    showToast(tr("Removed {name}", { name: b.name }), () => {
      void run(
        (async () => {
          const before = (data?.bookmarks ?? []).map((x) => x.id);
          const r = await api.addBookmark({ group: b.group, name: b.name, abbr: b.abbr, icon: b.icon, url: b.url, description: b.description });
          await api.orderBookmarks(before.map((x) => (x === b.id ? r.id : x)));
          reload();
        })(),
      );
    });
  };
  const resetTile = async (t: HomeTile) => {
    pend.current.delete(t.key);
    await api.resetTile(t.key);
    setDrawer(null);
    showToast(tr("{name} is back to what Rackward found", { name: t.name }));
    changed();
  };
  /** Remove card, by what it is (decision 0129). */
  const removeTile = async (t: HomeTile) => {
    const how = removal(t);
    if (how === "hide") {
      setDrawer(null);
      quickPatch(t, { hidden: true }, tr("{name} is off Home. It's under Hidden", { name: t.name }));
      return;
    }
    pend.current.delete(t.key);
    if (how === "check") {
      for (const id of serviceIDs(t)) {
        await api.removeService(id, true).catch((x: unknown) => {
          if (!(x instanceof HttpError && x.status === 404)) throw x; // 404: gone in the meantime
        });
      }
      showToast(tr("Removed {name}", { name: t.name }));
    } else {
      await api.resetTile(t.key);
      if (t.kind === "card") showToast(tr("Removed {name}", { name: t.name })); // its widgets are gone too: nothing to put back
      else showToast(tr("Removed {name}", { name: t.name }), () => {
        void run(api.addLink({ name: t.name, url: t.url, category: t.category, pinned: t.pinned, description: t.description, icon: t.icon_choice }).then(reload));
      });
    }
    setDrawer(null);
    setData((x) => x && { ...x, tiles: x.tiles.filter((y) => y.key !== t.key) });
    changed();
  };

  const finishEdit = async () => {
    await flushAll();
    dropEmpty(drawer);
    setDrawer(null);
    setGroupOpen(null);
    setNewGroup(null);
    setImportOpen(false);
    setYamlOpen(false);
    setEdit(false);
  };

  const suggestions = defs && data ? allSuggested(tiles, defs, configs) : [];
  // The offer after a new install's first scan, answered once either way (decision 0106).
  const [offerDone, setOfferDone] = useState(false);
  const answerOffer = (show: boolean) => {
    setOfferDone(true);
    api.arrangeOffered().catch(() => undefined);
    if (show) {
      setEdit(true);
      setDrawer({ kind: "arrange" });
    }
  };
  const addSuggested = async () => {
    let failed = 0;
    for (const w of suggestions) {
      try {
        await api.addWidget(w);
      } catch {
        failed++;
      }
    }
    if (failed) setErr(tr("{failed} of {n} widgets could not be added: add them one by one to see why.", { failed, n: suggestions.length }));
    else showToast(tn(suggestions.length, "Added {n} widget", "Added {n} widgets"));
    changed();
  };
  const refresh = async () => {
    try {
      await api.refreshHome();
      showToast(tr("Reading every app's page and icon again"));
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : tr("Could not start reading."));
    }
  };
  const target = look.target;
  const onSearchKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape") {
      setQ("");
      search.current?.blur();
    }
    if (e.key === "Enter" && q && !edit) {
      const first = pinned.find((t) => t.url)?.url ?? groups.flatMap((g) => g.tiles).find((t) => t.url)?.url ?? groups.find((g) => g.bookmarks.length)?.bookmarks[0]?.url;
      if (first) {
        if (target === "_self") window.location.assign(first);
        else window.open(first, "_blank", "noopener,noreferrer");
        setQ("");
      }
    }
  };

  // --- drawing ---

  const tileDrag = drag?.kind === "tile" ? drag : null;
  const editingKey = drawer?.kind === "card" ? drawer.key : null;
  const tileList = (list: string, base: HomeTile[], columns = 0, stacked = false, after?: ReactNode) => {
    const ids = arrange(list, base.map((t) => t.key), tileDrag);
    return (
      <TileGrid list={list} columns={columns} stacked={stacked} equal={look.equal_heights} edit={edit}>
        {(cols) => (
          <>
            {ids.length === 0 && edit && <div className="dnd-empty muted small">{list === "__hidden" ? tr("Drop a card here to hide it") : list === "__pinned" ? tr("Drop a card here to pin it") : tr("Drop cards here")}</div>}
            {ids.map((key, i) => {
              const raw = tileMap.get(key);
              if (!raw) return null;
              const t = withPreview(raw);
              const want = resize?.key === key ? resize.span : Math.max(1, t.span ?? 0);
              return (
                <Tile key={key} t={t} look={look} addresses={addrPref} edit={edit} list={list} index={i} span={stacked ? 1 : Math.min(want, cols)}
                  placeholder={tileDrag?.id === key} editing={editingKey === key} resizing={resize?.key === key} canResize={!stacked && cols > 1}
                  start={start} onOpen={(x) => openDrawer({ kind: "card", key: x.key })} onPatch={quickPatch}
                  onKeyMove={(k, s) => keyMove("tile", k, s)} onResizeStart={startResize} />
              );
            })}
            {after}
          </>
        )}
      </TileGrid>
    );
  };

  const groupDrag = drag?.kind === "group" ? drag : null;
  const bmDrag = drag?.kind === "bookmark" ? drag : null;
  const groupSection = (g: Group, list: string, gi: number, axis: "x" | "y") => {
    const gl = looks.get(g.name) ?? blankGroup(g.name);
    const collapsed = ownFolds.get(g.name) ?? gl.collapsed;
    const folded = collapsed && !q && !edit;
    const stacked = gl.style === "column";
    const count = g.tiles.length + g.bookmarks.length;
    const showHead = edit || !gl.hide_header;
    const own = !!looks.get(g.name)?.own;
    // A section (decision 0082): the groups inside it are drawn in their own rows under its cards.
    const kids = list === "groups" && hasKids(g.name) ? kidsOf(g.name) : undefined;
    const width = groupWidth(g.name);
    // Nothing appears or goes when a drag starts (the page doesn't jump under the pointer): a group
    // without cards (or bookmarks) takes them anywhere on it, and opens a place for them once one is over it.
    const hasT = g.tiles.length > 0;
    const hasB = g.bookmarks.length > 0;
    const showTiles = hasT || (edit && ((count === 0 && !kids) || tileDrag?.over.list === `g:${g.name}`));
    const showBms = hasB || (edit && bmDrag?.over.list === `b:${g.name}`);
    const wrap = !edit ? {} : !hasT && (count > 0 || kids) ? dndList("tile", `g:${g.name}`) : !hasB ? dndList("bookmark", `b:${g.name}`) : {};
    const addTile =
      edit && by === "category" ? (
        <button type="button" className="tile tile-add" onClick={() => openDrawer({ kind: "card-new", group: g.name })} title={tr("Add a link or a card to {group}", { group: g.name })}>
          <Icon name="plus" size={18} /> <span>{tr("Add a card")}</span>
        </button>
      ) : undefined;
    return (
      <section key={g.name} className={`home-group ${folded ? "home-folded" : ""} ${stacked ? "home-group-column" : ""} ${groupDrag?.id === g.name ? "dnd-placeholder" : ""}
        ${edit ? "home-group-edit" : ""} ${gl.hide_header ? "home-group-nohead" : ""} ${kids ? "home-section" : ""} ${gResize?.name === g.name ? "is-resizing" : ""}`}
        {...(edit ? dndItem("group", list, g.name, gi, axis) : {})}>
        <div className="home-group-body" {...wrap}>
        {showHead && (
          <h2 className="home-group-head">
            {edit && (
                <button type="button" className="icon-btn ghost dnd-grip" aria-label={tr("Move the group {name} (drag, or the arrow keys)", { name: g.name })} title={tr("Drag to move the group")}
                onPointerDown={(e) => start(e, "group", g.name, true)}
                onKeyDown={(e) => {
                  const s = arrowStep(e);
                  if (s) (e.preventDefault(), keyMove("group", g.name, s));
                }}>
                <Icon name="grip" size={15} />
              </button>
            )}
            {!edit && (
              <button className="link-btn home-fold" onClick={() => (edits ? saveGroupLook(g.name, { collapsed: !collapsed }) : setOwnFolds(new Map(ownFolds).set(g.name, !collapsed)))}
                  aria-expanded={!folded} title={collapsed ? tr("Unfold") : tr("Fold")}>
                <Icon name={collapsed ? "chevronRight" : "chevronDown"} size={15} />
              </button>
            )}
            {gl.icon && (
              <span className="home-group-icon" style={{ "--icon": `url("/api/home/icons/bundled/${encodeURIComponent(gl.icon)}")` } as React.CSSProperties}
                aria-hidden="true" />
            )}
            {edit && by === "category" ? (
                <button type="button" className="home-group-name" onClick={() => setGroupOpen(groupOpen === g.name ? null : g.name)} title={tr("The group's settings")}>
                {g.name}
              </button>
            ) : (
              <span>{g.name}</span>
            )}
            <span className="count">{kids ? count + kids.reduce((n, k) => n + (byName.get(k)?.tiles.length ?? 0) + (byName.get(k)?.bookmarks.length ?? 0), 0) : count}</span>
            {edit && (
              <span className="home-group-tools">
                  {gl.hide_header && <span className="muted small">{tr("heading hidden")}</span>}
                {gl.tab && <span className="home-group-chip">{gl.tab}</span>}
                  {width > 0 && <span className="home-group-chip" title={tr("Its width in its row")}>{widthLabel(width)}</span>}
                  {stacked && <span className="home-group-chip">{tr("stacked")}</span>}
                  {!stacked && gl.columns > 0 && <span className="home-group-chip">{tn(gl.columns, "{n} column", "{n} columns")}</span>}
                <button type="button" className="icon-btn ghost" aria-expanded={groupOpen === g.name} onClick={() => setGroupOpen(groupOpen === g.name ? null : g.name)}
                    aria-label={tr("Settings of the group {name}", { name: g.name })} title={tr("Layout, columns, tab, icon")}>
                  <Icon name="settings" size={15} />
                </button>
              </span>
            )}
          </h2>
        )}
        {edit && groupOpen === g.name && (
          <GroupSettings key={g.name} name={g.name} gl={gl} tabs={tabs} canRename={by === "category"} canRemove={count === 0 && own}
            sections={topGroups.map((x) => x.name).filter((n) => n !== g.name)} hasKids={!!kids || hasKids(g.name)}
            onChange={(c) => saveGroupLook(g.name, c)} onRename={(n) => renameGroup(g.name, n)} onRemove={() => removeGroup(g.name)}
            onClose={() => setGroupOpen(null)} />
        )}
        {!folded && showTiles && tileList(`g:${g.name}`, g.tiles, gl.columns, stacked, addTile)}
        {!folded && showBms && (
          <BookmarkList group={g.name} items={g.bookmarks} all={bmMap} edit={edit} target={target} columns={stacked ? 0 : gl.columns}
            axis={stacked ? "y" : "x"} drag={bmDrag} start={start} editing={drawer?.kind === "bookmark" ? drawer.id : null}
            onEdit={(id) => openDrawer({ kind: "bookmark", id })} onKeyMove={(id, s) => keyMove("bookmark", String(id), s)}
            onAdd={edit ? () => openDrawer({ kind: "bookmark-new", group: g.name }) : undefined} />
        )}
        </div>
        {!folded && kids && (
          <div className="home-sec" {...(edit ? dndList("group", `sec:${g.name}`) : {})}>
            {flow(`sec:${g.name}`, kids)}
          </div>
        )}
        {edit && (
          <span className="home-group-resize" data-no-drag="" title={tr("Drag to make the group wider or narrower")} aria-hidden="true"
            onPointerDown={(e) => startGroupResize(e, g.name)} />
        )}
        {gResize?.name === g.name && <span className="tile-span-badge">{gResize.width === 12 ? tr("The whole row") : tr("{share} of the row", { share: widthLabel(gResize.width) })}</span>}
      </section>
    );
  };

  // Groups in rows by their widths (decision 0082): the page's, and each section's own.
  const groupWidth = (name: string) => (gResize?.name === name ? gResize.width : looks.get(name)?.width ?? 0);
  const flow = (list: string, names: string[]): ReactNode => {
    const drawn = arrange(list, names, groupDrag).map((n) => byName.get(n)).filter((g): g is Group => !!g);
    const rows = flowRows(drawn.map((g) => ({ id: g.name, width: groupWidth(g.name), stacked: looks.get(g.name)?.style === "column" })), look.max_group_columns);
    return rows.map((row) => (
      <div key={`row:${row[0]!.id}`} className="home-row" style={{ "--row": rowTemplate(row) } as React.CSSProperties}>
        {row.map((c) => {
          const g = byName.get(c.id)!;
          return groupSection(g, list, drawn.indexOf(g), c.frac > 11.99 ? "y" : "x");
        })}
      </div>
    ));
  };

  const cardVars = cardLook(look);

  const drawerTile = drawer?.kind === "card" ? tileMap.get(drawer.key) : undefined;
  const drawerInfo = drawer?.kind === "info" ? data?.info.find((i) => i.id === drawer.id) : undefined;
  const drawerBm = drawer?.kind === "bookmark" ? data?.bookmarks.find((b) => b.id === drawer.id) : undefined;
  const pageStatus = <SaveStatus state={saveState} error={saveErr} />;

  const s = data?.summary;
  const apps = shown.filter((t) => t.kind !== "card").length;
  const attention = (look.problems && data?.attention) || [];
  return (
    <AttentionContext.Provider value={data?.attention ?? []}>
    <div className="page">
      <PageBar stream={stream} current="home" />
      <main className={`page-body home ${look.full_width ? "home-full" : ""} ${look.card_blur ? `home-blur-${look.card_blur}` : ""} ${bg || wallpaperOf(look.wallpaper) ? "home-has-bg" : ""}
        home-head-${look.header_style} ${look.card_size ? `home-cards-${look.card_size}` : ""} ${cardVars.cls} ${edit ? "home-editing" : ""} ${drawer && edit ? "home-drawer-open" : ""}
        ${drag ? `dnd-dragging dnd-dragging-${drag.kind}` : ""}`} style={cardVars.style}>
        <PageHeader
            title={look.title || tr("Home")}
          sub={
            s && (
              <>
                  {tn(apps, "{n} app", "{n} apps")}
                  {s.up > 0 && <> · <span className="good">{tr("{n} up", { n: s.up })}</span></>}
                  {s.down > 0 && <> · <span className="bad">{tr("{n} down", { n: s.down })}</span></>}
                {attention.length > 0 && (
                  <>
                    {" · "}
                    <button type="button" className={`linklike ${attention.some((p) => p.level === "problem") ? "bad" : "warn-text"}`}
                      aria-expanded={attnOpen} onClick={() => setAttnOpen(!attnOpen)}>
                        {tn(attention.length, "{n} needs attention", "{n} need attention")}
                    </button>
                  </>
                )}
                {outdated > 0 && (
                  <>
                    {" · "}
                    <a className="warn-text" href={href({ page: "updates" })}>
                        {tn(outdated, "{n} thing needs updating", "{n} things need updating")}
                    </a>
                  </>
                )}
                {found && look.pages && <FoundElsewhere s={found} />}
                {dueNotes > 0 && (
                  <>
                    {" · "}
                    <a className="warn-text" href={href({ page: "notes", due: true })}>
                        {tn(dueNotes, "{n} note is due for review", "{n} notes are due for review")}
                    </a>
                  </>
                )}
              </>
            )
          }
        >
          <label className="home-search">
            <Icon name="search" size={16} />
            <input ref={search} type="search" value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={onSearchKey}
                placeholder={quick && !edit ? tr("Type to search  /") : tr("Search apps  /")} aria-label={tr("Search apps and bookmarks")} />
          </label>
          {data && <LayoutPicker layouts={data.layouts} value={data.layout} onPick={pickLayout} />}
            <span className="seg" role="group" aria-label={tr("Group by")}>
            <button aria-pressed={by === "category"} onClick={() => pickGroup("category")}>
                {tr("Kind")}
            </button>
            <button aria-pressed={by === "device"} onClick={() => pickGroup("device")}>
                {tr("Device")}
            </button>
          </span>
          <button type="button" onClick={toggleAddr}
            title={
              addrPref === null
                  ? `${addrShown ? tr("Hide the addresses under the cards in this browser.") : tr("Show the addresses under the cards in this browser.")}${edits ? ` ${tr("Page settings set it for everyone.")}` : ""}`
                  : tr("Back to the page's setting for the addresses")
            }>
              <Icon name={addrShown ? "eyeOff" : "eye"} size={15} /> {addrShown ? tr("Hide IPs") : tr("Show IPs")}
          </button>
          {edits && !edit && (
              <button onClick={() => setEdit(true)} title={tr("Arrange and change Home: drag cards, groups and bookmarks, add widgets, set the look")}>
                <Icon name="edit" size={15} /> {tr("Edit")}
            </button>
          )}
        </PageHeader>

        {edit && (
            <div className="home-editbar" role="toolbar" aria-label={tr("Edit Home")}>
            <span className="home-editbar-text">
                <b>{layoutName ? <>{tr("Editing the {name} layout", { name: layoutName })}</> : tr("Editing Home")}</b>
                <span className="muted small">{tr("Drag to arrange · click anything to change it · changes save by themselves")}</span>
            </span>
            {pageStatus}
            <span className="home-editbar-actions">
                <Menu title={tr("Add to Home")} align="right" label={<><Icon name="plus" size={15} /> {tr("Add")}</>}>
              <button type="button" role="menuitem" onClick={() => openDrawer({ kind: "link-new" })}>
                    <Icon name="external" /> {tr("A link")}
                    <small>{tr("A card for an app or website Rackward doesn't find")}</small>
              </button>
              {data?.widgets && (
                <button type="button" role="menuitem" onClick={() => openDrawer({ kind: "card-new" })}>
                      <Icon name="weather" /> {tr("A card")}
                      <small>{tr("Weather, calendar, clock, note, what needs attention…")}</small>
                </button>
              )}
              <button type="button" role="menuitem" onClick={() => openDrawer({ kind: "bookmark-new" })}>
                    <Icon name="book" /> {tr("A bookmark")}
                    <small>{tr("A small link in a bookmark group")}</small>
              </button>
              {by === "category" && (
                <button type="button" role="menuitem" onClick={() => setNewGroup("")}>
                      <Icon name="layout" /> {tr("A group")}
                      <small>{tr("An empty group to drag cards into")}</small>
                </button>
              )}
              <button type="button" role="menuitem"
                onClick={() =>
                  window.setTimeout(() => {
                    const b = document.querySelector<HTMLElement>(".info-strip .info-add");
                    b?.scrollIntoView({ block: "center", behavior: "smooth" });
                    b?.click();
                  }, 0)
                }>
                    <Icon name="info" /> {tr("To the info strip")}
                    <small>{tr("A greeting, the time, a search box or a widget")}</small>
              </button>
            </Menu>
            <button type="button" onClick={() => openDrawer({ kind: "look" })} aria-pressed={drawer?.kind === "look"}>
                  <Icon name="settings" size={15} /> {tr("Page settings")}
            </button>
                <Menu title={tr("More")} align="right" label={<>{tr("More")} <Icon name="chevronDown" size={14} /></>}>
              {suggestions.length > 0 && (
                <button type="button" role="menuitem" onClick={() => void addSuggested()}>
                      <Icon name="plus" /> {tr("Add all suggested widgets ({n})", { n: suggestions.length })}
                      <small>{tr("Cards whose app a source you set up can read")}</small>
                </button>
              )}
              {data?.identify && (
                <button type="button" role="menuitem" onClick={() => void refresh()}>
                      <Icon name="refresh" /> {tr("Read apps again")}
                      <small>{tr("Every app's page and icon")}</small>
                </button>
              )}
              <button type="button" role="menuitem" onClick={() => (setYamlOpen(true), setImportOpen(false), setDrawer(null))}>
                    <Icon name="code" /> {tr("Edit as YAML")}
                    <small>{tr("All of Home in one file, for fine control")}</small>
              </button>
              <button type="button" role="menuitem" onClick={() => openDrawer({ kind: "arrange" })}>
                    <Icon name="layout" /> {tr("Arrange Home for me")}
                    <small>{tr("A layout for what Rackward found, shown before anything changes")}</small>
              </button>
              <button type="button" role="menuitem" onClick={() => openDrawer({ kind: "layouts" })}>
                    <Icon name="layout" /> {tr("Layouts")}
                    <small>{tr("A layout for each screen: a wall tablet, a phone")}</small>
              </button>
              <button type="button" role="menuitem" onClick={() => openDrawer({ kind: "share" })}>
                    <Icon name="share" /> {tr("Share this layout")}
                    <small>{tr("A file safe to post: no addresses, names or keys")}</small>
              </button>
              <button type="button" role="menuitem" onClick={() => openDrawer({ kind: "share-import" })}>
                    <Icon name="upload" /> {tr("Import a shared layout")}
                    <small>{tr("Someone's layout, matched to your apps")}</small>
              </button>
              <button type="button" role="menuitem" onClick={() => openDrawer({ kind: "versions" })}>
                    <Icon name="backup" /> {tr("Versions")}
                    <small>{tr("Put Home back as it was before YAML, an import, a preset or Arrange Home")}</small>
              </button>
              <button type="button" role="menuitem" onClick={() => (setImportOpen(true), setYamlOpen(false))}>
                    <Icon name="upload" /> {tr("Import from Homepage")}
                    <small>{tr("Its services, bookmarks, widgets and settings files")}</small>
              </button>
              <a role="menuitem" href={api.homeExportURL()} download>
                <Icon name="download" />
                <span>
                      {tr("Export for Homepage")}
                      <small>{tr("Home as Homepage's four files, without keys")}</small>
                </span>
              </a>
            </Menu>
            <button type="button" className="primary" onClick={() => void finishEdit()}>
                  <Icon name="check" size={15} /> {tr("Done")}
            </button>
            </span>
          </div>
        )}

        {err && (
          <p className="error home-err">
            {err}{" "}
            <button type="button" className="link-btn" onClick={() => setErr("")}>
                {tr("Dismiss")}
            </button>
          </p>
        )}

        {edits && data?.arrange_offer && !edit && !offerDone && (
          <div className="callout home-offer" role="note">
            <Icon name="layout" size={18} />
            <div>
              <p>
                  <b>{tr("Rackward has found your apps.")}</b>{" "}
                  {tr("Want it to arrange Home for you? It proposes a layout and changes nothing until you apply it.")}
              </p>
              <p className="home-offer-actions">
                <button type="button" className="primary" onClick={() => answerOffer(true)}>
                    {tr("Show me a layout")}
                </button>
                <button type="button" onClick={() => answerOffer(false)}>
                    {tr("No thanks")}
                </button>
              </p>
            </div>
          </div>
        )}

        {attnOpen && attention.length > 0 && (
            <section className="card home-attention" aria-label={tr("What needs attention")}>
            <header>
                <h3>{tr("Needs attention")}</h3>
                <span className="muted small">{tr("From what your sources and media apps report, with or without alerts set up.")}</span>
                <button type="button" className="icon-btn ghost" onClick={() => setAttnOpen(false)} aria-label={tr("Close")}>
                <Icon name="close" size={15} />
              </button>
            </header>
            <AttentionList items={attention} />
            {edits && (
              <p className="muted small">
                  {rich("To get a message when something like this starts, set up {alerts}.", { alerts: <a href={href({ page: "alerts" })}>{tr("alerts")}</a> })}
              </p>
            )}
          </section>
        )}

        {data && (
          <InfoStrip items={data.info} edit={edit} drag={drag} start={start} editing={drawer?.kind === "info" ? drawer.id : null} drafts={infoDrafts}
            previews={previews} canAddWidget={!!data.widgets} onEdit={(id) => openDrawer({ kind: "info", id })} onRemove={removeInfo}
            onKeyMove={(id, st) => keyMove("info", String(id), st)} onAdd={(k) => void addInfo(k)} />
        )}

        {edit && importOpen && <HomeImport onClose={() => setImportOpen(false)} onDone={changed} />}
        {edit && yamlOpen && <HomeYAML onClose={() => setYamlOpen(false)} onDone={changed} />}
        {edit && newGroup !== null && (
          <form className="card home-newgroup" onSubmit={(e) => (e.preventDefault(), addGroup(newGroup))}
            onBlur={(e) => {
              // Clicking away keeps a typed name: the group is made (decision 0075). Cancel drops it.
              if (!e.currentTarget.contains(e.relatedTarget as Node | null) && newGroup.trim()) addGroup(newGroup);
            }}>
            <label>
                {tr("The new group's name")}
                <input value={newGroup} onChange={(e) => setNewGroup(e.target.value)} maxLength={40} placeholder={tr("Family")} autoFocus
                onKeyDown={(e) => e.key === "Escape" && setNewGroup(null)} />
            </label>
            <button type="submit" className="primary" disabled={!newGroup.trim()}>
                {tr("Make it")}
            </button>
            <button type="button" onClick={() => setNewGroup(null)}>
                {tr("Cancel")}
            </button>
          </form>
        )}
        {tabs.length > 0 && (
            <nav className="home-tabs seg" aria-label={tr("Tabs")}>
            {tabs.map((t) => (
              <button key={t} aria-pressed={!q && curTab === t} onClick={() => pickTab(t)}>
                {t}
              </button>
            ))}
          </nav>
        )}

        {data && tiles.length === 0 && allBookmarks.length === 0 && (
          <section className="card home-empty">
              <h3>{tr("No web apps found yet")}</h3>
            <p className="muted">
                {tr("Rackward finds web apps on your running VMs and containers, and adds your sources' own pages.")}{" "}
                {edits &&
                  rich("Add a source on the {sources} page, or wait for the first scan to finish. You can also add a link by hand under {edit}.", {
                    sources: <AdminLink to={{ page: "sources" }}>{tr("Sources")}</AdminLink>,
                    edit: <b>{tr("Edit")}</b>,
                  })}
            </p>
          </section>
        )}
          {data && q && shown.length === 0 && !groups.some((g) => g.bookmarks.length) && <p className="muted">{tr("Nothing matches “{q}”.", { q })}</p>}

        {(pinned.length > 0 || edit) && (
          <section className="home-group home-favorites">
            <h2 className="home-group-head">
                <Icon name="pin" size={15} /> {tr("Favorites")}
            </h2>
            {tileList("__pinned", pinned)}
          </section>
        )}
        <div className="home-flow">{flow("groups", topGroups.map((g) => g.name))}</div>
        {edit && by === "category" && newGroup === null && !drag && (
          <button type="button" className="home-addgroup" onClick={() => setNewGroup("")}>
              <Icon name="plus" size={15} /> {tr("A new group")}
          </button>
        )}

        {(hidden.length > 0 || (edit && !q)) && (
          <section className="home-group home-hidden">
            {edit ? (
              <h2 className="home-group-head">
                  <Icon name="eyeOff" size={15} /> {tr("Hidden")} <span className="count">{hidden.length}</span>
              </h2>
            ) : (
              <button className="link-btn" onClick={() => setShowHidden(!showHidden)} aria-expanded={showHidden}>
                  <Icon name={showHidden ? "chevronDown" : "chevronRight"} size={15} /> {tr("Hidden ({n})", { n: hidden.length })}
              </button>
            )}
            {(showHidden || edit) && (
              <>
                <p className="muted small">
                    {edit ? tr("Only you see these, here in edit mode. Drag a card here to hide it, or out to show it.") : tr("Metrics endpoints (like Node Exporter) start hidden.") + (edits ? ` ${tr("Use Edit to show one.")}` : "")}
                </p>
                {tileList("__hidden", hidden)}
              </>
            )}
          </section>
        )}
      </main>

      {edit && drawer?.kind === "card" && drawerTile && (
        <CardDrawer key={drawerTile.key} t={drawerTile} groups={groupNames} byDevice={by === "device"} defs={defs} configs={configs} status={pageStatus}
          layout={layoutName}
          setup={drawer.setup}
          onPatch={(p, delay) => patchTile(drawerTile.key, p, delay)} onReset={() => resetTile(drawerTile)} onRemove={() => removeTile(drawerTile)}
          onPreview={(id, v) => setPreview(`${drawerTile.key}:${id}`, v)} onChanged={changed} onClose={closeDrawer} />
      )}
      {edit && drawer?.kind === "card" && !drawerTile && (
        <aside className="home-drawer">
            <div className="home-drawer-body muted">{tr("Adding…")}</div>
        </aside>
      )}
      {edit && drawer?.kind === "link-new" && (
        <AddLinkDrawer groups={groupNames} group={drawer.group} onClose={closeDrawer} onCreated={() => reload()}
          groupOf={(key) => tileMap.get(key)?.category}
          onMove={(key, category) => {
            const t = tileMap.get(key);
            if (!t) return;
            const back = { category: t.category, hidden: t.hidden };
            openDrawer({ kind: "card", key });
            patchTile(key, { category, hidden: false });
              showToast(tr("Moved {name} to {group}", { name: t.name, group: category }), () => patchTile(key, back));
          }}
          onAdded={(key) => {
            reload();
            setDrawer({ kind: "card", key });
          }} />
      )}
      {edit && drawer?.kind === "card-new" && (
        <AddCardDrawer groups={groupNames} group={drawer.group} own={tiles.find((t) => t.kind === "card")?.category} defs={defs} onDefs={setDefs}
          onLink={(group) => setDrawer({ kind: "link-new", group })} onClose={closeDrawer}
          onMade={(key, setup) => {
            changed();
            setDrawer({ kind: "card", key, setup, made: !!setup });
            window.setTimeout(() => document.querySelector(`[data-dnd-kind="tile"][data-dnd-id="${CSS.escape(key)}"]`)?.scrollIntoView({ block: "center", behavior: "smooth" }), 700);
          }} />
      )}
      {edit && drawer?.kind === "arrange" && (
        <ArrangeDrawer suggested={defs || data?.widgets === false ? arrangeSuggestions(suggestions) : null} onClose={() => setDrawer(null)}
          onApplied={(version, done) => {
            setDrawer(null);
            reload();
            reloadWidgets();
            if (!done) return;
              showToast(tn(done, "Home is arranged: {n} change", "Home is arranged: {n} changes"), version
                ? () => void api.restoreHomeVersion(version).then(() => (reload(), reloadWidgets(), showToast(tr("Home is back as it was"))), (x) => setErr(errText(x, tr("Could not undo it."))))
              : undefined);
          }} />
      )}
      {edit && drawer?.kind === "share" && data && <ShareDrawer layout={data.layout} onClose={() => setDrawer(null)} />}
      {edit && drawer?.kind === "share-import" && (
        <ImportShareDrawer onClose={() => setDrawer(null)}
          onApplied={(version, done) => {
            setDrawer(null);
            reload();
            if (!done) return;
              showToast(tn(done, "The layout is imported: {n} change", "The layout is imported: {n} changes"), version
                ? () => void api.restoreHomeVersion(version).then(() => (reload(), showToast(tr("Home is back as it was"))), (x) => setErr(errText(x, tr("Could not undo it."))))
              : undefined);
          }} />
      )}
      {edit && drawer?.kind === "layouts" && data && (
        <LayoutsDrawer layouts={data.layouts} current={data.layout} onChanged={reload} onPick={pickLayout} onClose={() => setDrawer(null)} />
      )}
      {edit && drawer?.kind === "versions" && (
        <VersionsDrawer onClose={() => setDrawer(null)}
            onRestored={(v) => (reload(), showToast(tr("Home is back as it was {when}", { when: timeAgo(v.at) })))} />
      )}
      {edit && drawer?.kind === "look" && data && (
        <LookDrawer look={data.look} background={data.background} onPreview={setLookDraft} onBackground={setBgDraft} onChanged={reload}
          onClose={() => {
            if (lookDraft) setData((x) => x && { ...x, look: lookDraft });
            setLookDraft(null);
            setDrawer(null);
          }} />
      )}
      {edit && (drawer?.kind === "info" || drawer?.kind === "info-widget") && (drawerInfo || drawer.kind === "info-widget") && (
        <InfoDrawer key={drawer.kind === "info" ? drawer.id : "new"} item={drawerInfo} defs={defs} configs={configs}
          onDraft={(id, st) =>
            setInfoDrafts((m) => {
              const n = new Map(m);
              if (st) n.set(id, st);
              else {
                const last = m.get(id);
                if (last) setData((x) => x && { ...x, info: x.info.map((i) => (i.id === id ? { ...i, settings: last } : i)) });
                n.delete(id);
              }
              return n;
            })
          }
          onPreview={(wid, v) => setPreview(`info:${wid}`, v)} onChanged={changed} onRemove={removeInfo} onClose={closeDrawer} />
      )}
      {edit && (drawer?.kind === "bookmark" || drawer?.kind === "bookmark-new") && (drawerBm || drawer.kind === "bookmark-new") && (
        <BookmarkDrawer key={drawer.kind === "bookmark" ? drawer.id : "new"} bookmark={drawerBm} groups={bookmarkGroups}
          group={drawer.kind === "bookmark-new" ? drawer.group : undefined}
          onDraft={(id, b) =>
            setBmDrafts((m) => {
              const n = new Map(m);
              if (b) n.set(id, b);
              else {
                const last = m.get(id);
                if (last) setData((x) => x && { ...x, bookmarks: x.bookmarks.map((y) => (y.id === id ? { ...y, ...last } : y)) });
                n.delete(id);
              }
              return n;
            })
          }
          onChanged={reload} onAdded={(id) => (reload(), setDrawer({ kind: "bookmark", id }))} onRemove={removeBookmark} onClose={closeDrawer} />
      )}

      {toast && (
        <div className="toast home-toast" role="status" key={toast.id}>
          <span>{toast.msg}</span>
          {toast.undo && (
            <button type="button" className="link-btn" onClick={() => (toast.undo!(), setToast(null))}>
                {tr("Undo")}
            </button>
          )}
            <button type="button" className="icon-btn ghost" onClick={() => setToast(null)} aria-label={tr("Dismiss")}>
            <Icon name="close" size={14} />
          </button>
        </div>
      )}
    </div>
    </AttentionContext.Provider>
  );
}
