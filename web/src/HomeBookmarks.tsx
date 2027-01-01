// Home's bookmarks (M36, decision 0072): groups of links, each with an
// abbreviation or a bundled icon and a description, as in Homepage. A
// bookmark group sits among the card groups and shares their layout.
// Decision 0073: in edit mode a bookmark is dragged within or between groups
// and clicked to edit it in the drawer, where changes save themselves.
import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, type HomeBookmark, type HomeTile } from "./api";
import { IconPicker } from "./HomeWidgets";
import { Drawer, SaveStatus, useAutosave } from "./HomeDrawer";
import { DraftNote, useDraft } from "./autosave";
import { arrange, arrowStep, dndItem, dndList, type DragKind, type DragState } from "./homeDrag";
import { t } from "./i18n";
import { Icon } from "./Icons";

export type BookmarkDraft = Omit<HomeBookmark, "id" | "position" | "icon_url" | "icon_dark">;

function hue(s: string): number {
  let h = 0;
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return h % 360;
}

function BookmarkIcon({ b }: { b: HomeBookmark }) {
  if (b.icon_url) {
    return (
      <span className="bm-icon tile-icon-themed"
        style={{ "--icon-light": `url("${b.icon_url}")`, "--icon-dark": `url("${b.icon_dark ?? b.icon_url}")` } as React.CSSProperties}
        aria-hidden="true" />
    );
  }
  const abbr = b.abbr || b.name.slice(0, 2);
  return (
    <span className="bm-icon bm-abbr" style={{ background: `hsl(${hue(b.name)} 45% 42%)` }} aria-hidden="true">
      {abbr}
    </span>
  );
}

const validURL = (u: string) => /^https?:\/\/\S+$/i.test(u.trim());

/** One bookmark group's links. */
export function BookmarkList({ group, items, all, edit, target, columns, axis, drag, start, editing, onEdit, onKeyMove, onAdd }: {
  group: string;
  items: HomeBookmark[];
  /** Every bookmark (one dragged in from another group is drawn here too). */
  all: Map<string, HomeBookmark>;
  edit: boolean;
  target: "_blank" | "_self";
  columns: number;
  axis: "x" | "y";
  drag: DragState | null;
  start: (e: React.PointerEvent, kind: DragKind, id: string, handle?: boolean) => void;
  editing?: number | null;
  onEdit: (id: number) => void;
  onKeyMove: (id: number, step: -1 | 1) => void;
  /** Edit mode's "Add a bookmark" at the end of the list. */
  onAdd?: () => void;
}) {
  const list = `b:${group}`;
  const d = drag?.kind === "bookmark" ? drag : null;
  const ids = arrange(list, items.map((b) => String(b.id)), d);
  const empty = ids.length === 0;
  return (
    <ul className={`bm-list ${columns ? "bm-cols" : ""} ${empty ? "bm-empty" : ""}`} style={columns ? ({ "--cols": columns } as React.CSSProperties) : undefined}
      {...(edit ? dndList("bookmark", list) : {})}>
      {empty && edit && <li className="dnd-empty muted small">{t("Drop a bookmark here")}</li>}
      {ids.map((key, i) => {
        const b = all.get(key);
        if (!b) return null;
        return (
          <li key={key} className={d?.id === key ? "dnd-placeholder" : ""} {...(edit ? dndItem("bookmark", list, key, i, axis) : {})}>
            {edit ? (
              <div className={`bm bm-edit ${editing === b.id ? "is-editing" : ""}`} role="button" tabIndex={0} title={t("Drag to move, click to edit")}
                onPointerDown={(e) => start(e, "bookmark", key)} onClick={() => onEdit(b.id)}
                onKeyDown={(e) => {
                  if (e.target !== e.currentTarget) return;
                  if (e.key === "Enter" || e.key === " ") (e.preventDefault(), onEdit(b.id));
                }}>
                <BookmarkIcon b={b} />
                <span className="bm-text">
                  <span className="bm-name">{b.name}</span>
                  {b.description && <span className="bm-desc">{b.description}</span>}
                </span>
                <button type="button" className="icon-btn ghost dnd-grip" aria-label={t("Move {name} (drag, or the arrow keys)", { name: b.name })} title={t("Drag to move")}
                  onPointerDown={(e) => start(e, "bookmark", key, true)} onClick={(e) => e.stopPropagation()}
                  onKeyDown={(e) => {
                    const s = arrowStep(e);
                    if (s) (e.preventDefault(), onKeyMove(b.id, s));
                  }}>
                  <Icon name="grip" size={14} />
                </button>
              </div>
            ) : (
              <a className="bm" href={b.url} target={target} rel="noopener noreferrer" title={b.url}>
                <BookmarkIcon b={b} />
                <span className="bm-text">
                  <span className="bm-name">{b.name}</span>
                  {b.description && <span className="bm-desc">{b.description}</span>}
                </span>
              </a>
            )}
          </li>
        );
      })}
      {onAdd && (
        <li>
          <button type="button" className="bm bm-add" onClick={onAdd}>
            <Icon name="plus" size={14} /> {t("Add a bookmark")}
          </button>
        </li>
      )}
    </ul>
  );
}

function GroupField({ value, groups, onChange }: { value: string; groups: string[]; onChange: (g: string) => void }) {
  const [own, setOwn] = useState(!!value && !groups.includes(value));
  const [typed, setTyped] = useState(own ? value : "");
  return (
    <label className="hd-field-col">
      {t("Group")}
      {own ? (
        <span className="hd-inline">
          <input value={typed} onChange={(e) => setTyped(e.target.value)} onBlur={() => typed.trim() && onChange(typed.trim())}
            onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), typed.trim() && onChange(typed.trim()))} maxLength={40}
            placeholder={t("Docs")} autoFocus />
          {groups.length > 0 && (
            <button type="button" className="link-btn" onClick={() => setOwn(false)}>
              {t("pick one")}
            </button>
          )}
        </span>
      ) : (
        <select value={value} onChange={(e) => (e.target.value === "\u0000new" ? setOwn(true) : onChange(e.target.value))}>
          {groups.map((g) => (
            <option key={g}>{g}</option>
          ))}
          <option value={"\u0000new"}>{t("A new group…")}</option>
        </select>
      )}
    </label>
  );
}

function Fields({ b, groups, onChange }: { b: BookmarkDraft; groups: string[]; onChange: (p: Partial<BookmarkDraft>, delay?: number) => void }) {
  const fakeTile = { key: "bookmark", app: b.icon } as unknown as HomeTile;
  return (
    <>
      <label className="hd-field-col">
        {t("Name")}
        <input value={b.name} onChange={(e) => onChange({ name: e.target.value }, 500)} required maxLength={80} placeholder="GitHub" />
      </label>
      <label className="hd-field-col">
        {t("Address")}
        <input value={b.url} onChange={(e) => onChange({ url: e.target.value }, 700)} required maxLength={2000} placeholder="https://" inputMode="url" />
        {b.url && !validURL(b.url) && <span className="warn-text small">{t("An address starts with http:// or https://")}</span>}
      </label>
      <label className="hd-field-col">
        {t("Description")} <span className="muted small">{t("optional, shown under the name")}</span>
        <input value={b.description} onChange={(e) => onChange({ description: e.target.value }, 500)} maxLength={200} />
      </label>
      <GroupField value={b.group} groups={groups} onChange={(group) => onChange({ group }, 0)} />
      <label className="hd-field-col">
        {t("Abbreviation")} <span className="muted small">{t("up to 3 letters, shown when there's no icon")}</span>
        <input value={b.abbr} onChange={(e) => onChange({ abbr: e.target.value }, 500)} maxLength={3} placeholder="GH" size={4} />
      </label>
      <IconPicker t={fakeTile} choice={b.icon} onChoice={(icon) => onChange({ icon }, 0)} onChanged={() => undefined} bundledOnly
        automatic={t("The abbreviation")} />
    </>
  );
}

const draftOf = (b: HomeBookmark): BookmarkDraft => ({ group: b.group, name: b.name, abbr: b.abbr, icon: b.icon, url: b.url, description: b.description });

/** The drawer for a bookmark. It saves itself; a new one is added by itself as soon as it has a name and an
 *  address (decision 0075), and until then what was typed is kept as a draft in this browser. */
export function BookmarkDrawer({ bookmark, groups, group, onDraft, onChanged, onAdded, onRemove, onClose }: {
  bookmark?: HomeBookmark;
  groups: string[];
  /** A new bookmark's group. */
  group?: string;
  /** The bookmark as it's edited, drawn on the page (null: done). */
  onDraft: (id: number, b: BookmarkDraft | null) => void;
  onChanged: () => void;
  /** Add the bookmark was clicked: it exists now. */
  onAdded?: (id: number) => void;
  onRemove: (b: HomeBookmark) => void;
  onClose: () => void;
}) {
  const blankDraft: BookmarkDraft = { group: group || groups[0] || t("Bookmarks"), name: "", abbr: "", icon: "", url: "", description: "" };
  const [b, setB] = useState<BookmarkDraft>(() => (bookmark ? draftOf(bookmark) : blankDraft));
  const bRef = useRef(b);
  const [err, setErr] = useState("");
  const idRef = useRef(bookmark?.id ?? 0);
  const [createdId, setCreatedId] = useState(0);
  const id = bookmark?.id ?? createdId;
  const discarded = useRef(false);
  const onChangedRef = useRef(onChanged);
  onChangedRef.current = onChanged;
  const draft = useDraft(bookmark || createdId ? null : "bookmark-new", b, (d) => {
    bRef.current = d;
    setB(d);
  });
  const draftClear = useRef(draft.clear);
  draftClear.current = draft.clear;
  const saver = useAutosave(async () => {
    const x = bRef.current;
    if (discarded.current || !validBookmark(x)) return; // not valid yet: kept until it is
    if (idRef.current) {
      await api.saveBookmark(idRef.current, x);
    } else {
      const r = await api.addBookmark(x);
      idRef.current = r.id;
      draftClear.current();
      setCreatedId(r.id);
    }
    setErr("");
    onChangedRef.current();
  }, 500);
  const onDraftRef = useRef(onDraft);
  onDraftRef.current = onDraft;
  useEffect(() => () => onDraftRef.current(id, null), [id]);

  const change = (p: Partial<BookmarkDraft>, delay?: number) => {
    const n = { ...bRef.current, ...p };
    bRef.current = n;
    setB(n);
    if (idRef.current) onDraft(idRef.current, n);
    saver.queue(delay);
  };
  const add = async (e: FormEvent) => {
    e.preventDefault();
    if (!validBookmark(bRef.current)) {
      setErr(t("A bookmark needs a name and an address that starts with http:// or https://. What you typed is kept."));
      return;
    }
    saver.queue(0);
    await saver.flush();
    if (idRef.current && !bookmark) onAdded?.(idRef.current);
  };
  const close = async () => {
    await saver.flush();
    onClose();
  };
  const discard = async () => {
    discarded.current = true;
    draft.clear();
    await saver.drop();
    // It was being added at that moment.
    if (idRef.current && !bookmark) await api.removeBookmark(idRef.current).then(() => onChangedRef.current(), () => undefined);
    onClose();
  };
  const exists = !!id;
  const invalid = !validBookmark(b);
  return (
    <Drawer title={exists ? b.name || t("Bookmark") : t("Add a bookmark")} sub={exists ? t("In {group}", { group: b.group }) : t("A link in a bookmark group, with an icon or letters.")}
      status={<SaveStatus state={saver.state} error={saver.error} />} onClose={() => void close()}
      footer={
        exists ? (
          <>
            <button type="button" className="primary" onClick={() => void close()}>
              {t("Done")}
            </button>
            {invalid && <span className="warn-text small">{t("Not saved until it has a name and an address.")}</span>}
            <span className="spacer" />
            <button type="button" className="danger" onClick={() => onRemove({ ...(bookmark ?? { position: 0 }), ...b, id } as HomeBookmark)}>
              <Icon name="trash" size={14} /> {t("Remove")}
            </button>
          </>
        ) : (
          <>
            <button type="submit" form="bm-new" className="primary" disabled={saver.state === "saving"}>
              {t("Add the bookmark")}
            </button>
            <button type="button" onClick={() => void discard()} title={t("Close without adding it, and forget what was typed")}>
              {t("Discard")}
            </button>
            <span className="muted small">{invalid ? t("Added by itself once it has a name and an address") : t("Adding…")}</span>
          </>
        )
      }>
      {draft.restored && (
        <DraftNote
          onDiscard={() => {
            draft.clear();
            bRef.current = blankDraft;
            setB(blankDraft);
          }}
        />
      )}
      <form id="bm-new" className="hd-form" onSubmit={add}>
        <Fields b={b} groups={groups} onChange={change} />
      </form>
      {err && <p className="error small">{err}</p>}
    </Drawer>
  );
}

const validBookmark = (x: BookmarkDraft) => !!x.name.trim() && validURL(x.url) && !!x.group.trim();
