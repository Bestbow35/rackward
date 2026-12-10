// A Home card's drawer (decision 0073): its name, description, group, width,
// favourite and hidden switches, icon and widgets. Every change shows on the
// card at once and is saved a moment later; a widget's values show on the card
// as soon as a test reads them. Replaces the card's inline editor (M10, M32).
import { useRef, useState, type ReactNode } from "react";
import { api, type HomeTile, type WidgetConfig, type WidgetDefs, type WidgetValues } from "./api";
import { CardWidgets, IconPicker, WidgetEditor } from "./HomeWidgets";
import { Choice, ColorSwatches, Drawer, errText, SaveStatus, Toggle, useAutosave } from "./HomeDrawer";
import { DraftNote, useDraft } from "./autosave";
import type { TilePatch } from "./homeModel";
import { Icon } from "./Icons";

const validURL = (u: string) => /^https?:\/\/\S+$/i.test(u.trim());

function GroupPicker({ value, groups, onChange }: { value: string; groups: string[]; onChange: (g: string) => void }) {
  const all = groups.includes(value) ? groups : [...groups, value];
  const [own, setOwn] = useState(false);
  const [typed, setTyped] = useState("");
  const done = () => {
    const g = typed.trim();
    if (g) onChange(g);
    setOwn(false);
    setTyped("");
  };
  if (own) {
    return (
      <span className="hd-inline">
        <input value={typed} onChange={(e) => setTyped(e.target.value)} onBlur={done} maxLength={40} placeholder="Family" autoFocus
          onKeyDown={(e) => {
            if (e.key === "Enter") (e.preventDefault(), done());
            if (e.key === "Escape") (e.preventDefault(), e.stopPropagation(), setOwn(false));
          }} aria-label="The new group's name" />
        <span className="muted small">Enter to make it</span>
      </span>
    );
  }
  return (
    <select value={value} onChange={(e) => (e.target.value === "\u0000new" ? setOwn(true) : onChange(e.target.value))} aria-label="Group">
      {all.map((c) => (
        <option key={c}>{c}</option>
      ))}
      <option value={"\u0000new"}>A new group…</option>
    </select>
  );
}

/** What a container's homepage.* labels suggest (M36): applied only when asked. */
function LabelSuggestions({ t, defs, onPatch, onChanged }: {
  t: HomeTile;
  defs: WidgetDefs | null;
  onPatch: (p: TilePatch, delay?: number) => void;
  onChanged: () => void;
}) {
  const [widget, setWidget] = useState<number | null>(null);
  const s = t.suggest;
  if (!s) return null;
  const parts = [s.name && `the name ${s.name}`, s.group && `the group ${s.group}`, s.description && "a description", s.icon && `the icon ${s.icon}`]
    .filter(Boolean)
    .join(", ");
  const apply = () =>
    onPatch({
      ...(s.name ? { name: s.name } : {}),
      ...(s.group ? { category: s.group } : {}),
      ...(s.description ? { description: s.description } : {}),
      ...(s.icon ? { icon: s.icon } : {}),
    });
  const w = widget !== null ? s.widgets[widget] : undefined;
  return (
    <section className="hd-sec hd-suggest">
      <h3>
        <Icon name="tag" size={14} /> The container's labels suggest
      </h3>
      {parts && (
        <p className="hd-inline">
          <span className="small">{parts}</span>
          <button type="button" onClick={apply}>
            Use them
          </button>
        </p>
      )}
      {defs &&
        s.widgets.map((x, i) =>
          x.slug && !x.problem ? (
            <button key={i} type="button" onClick={() => setWidget(i)}>
              <Icon name="plus" size={14} /> The {x.name} widget{x.missing?.length ? " (type its key)" : ""}
            </button>
          ) : (
            <p key={i} className="muted small">
              {x.type}: {x.problem}
            </p>
          ),
        )}
      {w && defs && (
        <WidgetEditor t={t} defs={defs} preset={{ slug: w.slug, url: w.url, settings: w.settings, fields: w.fields }}
          onClose={() => setWidget(null)} onSaved={onChanged} />
      )}
    </section>
  );
}

export function CardDrawer({ t, groups, byDevice, defs, configs, status, onPatch, onReset, onPreview, onChanged, onClose }: {
  t: HomeTile;
  /** Every group a card can go in (by kind). */
  groups: string[];
  byDevice: boolean;
  defs: WidgetDefs | null;
  configs: WidgetConfig[];
  status: ReactNode;
  onPatch: (p: TilePatch, delay?: number) => void;
  /** Forget every change (a discovered card) or remove it (a link). */
  onReset: () => Promise<void>;
  onPreview: (id: number, v: WidgetValues | null) => void;
  onChanged: () => void;
  onClose: () => void;
}) {
  const link = t.kind === "link";
  const [name, setName] = useState(t.renamed || link ? t.name : "");
  const [desc, setDesc] = useState(t.description ?? "");
  const [url, setUrl] = useState(t.url);
  const [confirm, setConfirm] = useState(false);
  const [err, setErr] = useState("");
  const sub = [t.app_name && t.app_name !== t.name ? t.app_name : "", t.device_name, t.address].filter((x, i, a) => x && a.indexOf(x) === i).join(" · ");
  const reset = async () => {
    try {
      await onReset();
    } catch (x) {
      setErr(errText(x, link ? "Could not remove the link." : "Could not reset the card."));
    }
  };
  return (
    <Drawer title={t.name} sub={sub || (link ? "A link you added" : undefined)} status={status} onClose={onClose}
      footer={
        <>
          <button type="button" className="primary" onClick={onClose}>
            Done
          </button>
          <span className="spacer" />
          {confirm ? (
            <>
              <span className="small">{link ? "Remove this link?" : "Forget every change to this card?"}</span>
              <button type="button" className="danger" onClick={() => void reset()}>
                {link ? "Remove" : "Reset"}
              </button>
              <button type="button" onClick={() => setConfirm(false)}>
                Keep
              </button>
            </>
          ) : (
            <button type="button" className={link ? "danger" : ""} onClick={() => setConfirm(true)}
              title={link ? "Remove this link" : "Its name, group, description, icon, width, favourite and hidden switches back to what Rackward found"}>
              {link ? (
                <>
                  <Icon name="trash" size={14} /> Remove link
                </>
              ) : (
                "Reset card"
              )}
            </button>
          )}
        </>
      }>
      <section className="hd-sec">
        <label className="hd-field-col">
          Name
          <input value={name} onChange={(e) => (setName(e.target.value), onPatch({ name: e.target.value }, 500))} maxLength={80}
            placeholder={t.app_name || t.name} required={link} />
          {!link && !name && <span className="muted small">Empty: the name Rackward found.</span>}
        </label>
        <label className="hd-field-col">
          Description <span className="muted small">shown under the name; the address stays below it</span>
          <input value={desc} onChange={(e) => (setDesc(e.target.value), onPatch({ description: e.target.value }, 500))} maxLength={200}
            placeholder={t.device_name || "optional"} />
        </label>
        {link && (
          <label className="hd-field-col">
            Address
            <input value={url} inputMode="url" maxLength={2000} placeholder="https://"
              onChange={(e) => {
                setUrl(e.target.value);
                if (validURL(e.target.value)) onPatch({ url: e.target.value.trim() }, 700);
              }} />
            {url && !validURL(url) && <span className="warn-text small">Not saved until it starts with http:// or https://</span>}
          </label>
        )}
        <div className="hd-field-col">
          Group{byDevice && <span className="muted small"> when Home is grouped by kind</span>}
          <GroupPicker value={t.category} groups={groups} onChange={(category) => onPatch({ category })} />
        </div>
      </section>

      <section className="hd-sec">
        <h3>On the page</h3>
        <div className="hd-field">
          <span className="hd-label">Width</span>
          <Choice label="Width" value={Math.max(1, t.span ?? 0)} onChange={(v) => onPatch({ span: v > 1 ? v : 0 })}
            options={[1, 2, 3, 4].map((n) => ({ value: n, label: n === 1 ? "Normal" : `${n}×`, title: `${n} column${n > 1 ? "s" : ""}` }))} />
        </div>
        <div className="hd-field-col">
          Colour
          <ColorSwatches label="The card's colour" noneLabel="The page's card colour" value={t.color ?? ""}
            onChange={(v) => onPatch({ color: v, color_style: v ? t.color_style || "" : "" }, 250)} />
        </div>
        {t.color && (
          <div className="hd-field">
            <span className="hd-label">Style</span>
            <Choice label="How the colour is laid on" value={t.color_style || ""} onChange={(v) => onPatch({ color_style: v })}
              options={[
                { value: "", label: "Tint", title: "A touch of the colour over the card" },
                { value: "gradient", label: "Gradient", title: "Fades from the colour into the card" },
                { value: "solid", label: "Solid", title: "The colour itself; the text turns black or white to stay readable" },
              ]} />
          </div>
        )}
        <p className="muted small hd-tip">Tip: drag a card's bottom-right corner to make it wider, or drag the card itself to move it.</p>
        <Toggle checked={t.pinned} onChange={(v) => onPatch({ pinned: v })}>
          <Icon name="pin" size={14} /> In Favorites, at the top
        </Toggle>
        <Toggle checked={t.hidden} onChange={(v) => onPatch({ hidden: v })} title={t.auto_hidden ? "Hidden at first: Rackward thinks it's a metrics endpoint" : undefined}>
          <Icon name="eyeOff" size={14} /> Hidden
        </Toggle>
      </section>

      <section className="hd-sec">
        <IconPicker t={t} choice={t.icon_choice ?? ""} onChanged={onChanged}
          onChoice={(icon, hit) => onPatch({ icon, iconURL: hit?.url, iconDark: hit?.url_dark })} />
      </section>

      {!link && (
        <section className="hd-sec">
          <h3>Widgets</h3>
          {defs ? (
            <CardWidgets t={t} defs={defs} configs={configs} onChanged={onChanged} onPreview={onPreview} />
          ) : (
            <p className="muted small">Loading the widget kinds…</p>
          )}
        </section>
      )}
      <LabelSuggestions t={t} defs={defs} onPatch={onPatch} onChanged={onChanged} />
      {err && <p className="error small">{err}</p>}
    </Drawer>
  );
}

/** "Add a link": a card of your own, in a group. Opens its card once added. */
export function AddLinkDrawer({ groups, group, onAdded, onCreated, onClose }: {
  groups: string[];
  group?: string;
  /** Add the link was clicked: open the link's own editor. */
  onAdded: (key: string) => void;
  /** The link was added by itself (decision 0075): show it on the page. */
  onCreated: (key: string) => void;
  onClose: () => void;
}) {
  const blankLink = { name: "", url: "", cat: group || groups[0] || "Other", pinned: false };
  const [v, setV] = useState(blankLink);
  const vRef = useRef(v);
  const [err, setErr] = useState("");
  const keyRef = useRef("");
  const [created, setCreated] = useState("");
  const discarded = useRef(false);
  const cb = useRef({ onCreated });
  cb.current = { onCreated };
  const draft = useDraft(created ? null : "link-new", v, (d) => {
    vRef.current = d;
    setV(d);
  });
  const draftClear = useRef(draft.clear);
  draftClear.current = draft.clear;
  const valid = (x: typeof v) => !!x.name.trim() && validURL(x.url);
  // A link is added once it has a name and an address, then saves itself like any card.
  const saver = useAutosave(async () => {
    const x = vRef.current;
    if (discarded.current || !valid(x)) return;
    const body = { name: x.name.trim(), url: x.url.trim(), category: x.cat, pinned: x.pinned };
    if (keyRef.current) {
      await api.saveTile(keyRef.current, { ...body, hidden: null });
    } else {
      const r = await api.addLink(body);
      keyRef.current = r.key;
      draftClear.current();
      setCreated(r.key);
    }
    setErr("");
    cb.current.onCreated(keyRef.current);
  }, 600);
  const set = (p: Partial<typeof v>, delay?: number) => {
    const n = { ...vRef.current, ...p };
    vRef.current = n;
    setV(n);
    saver.queue(delay);
  };
  const add = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!valid(vRef.current)) {
      setErr("A link needs a name and an address that starts with http:// or https://. What you typed is kept.");
      return;
    }
    saver.queue(0);
    await saver.flush();
    if (keyRef.current) onAdded(keyRef.current);
  };
  const close = async () => {
    await saver.flush();
    onClose();
  };
  const discard = () => {
    discarded.current = true;
    draft.clear();
    onClose();
  };
  return (
    <Drawer title={created ? v.name || "Link" : "Add a link"} sub="A card of your own, for anything Rackward doesn't find."
      status={<SaveStatus state={saver.state} error={saver.error} />} onClose={() => void close()}
      footer={
        created ? (
          <>
            <button type="button" className="primary" onClick={() => void close()}>
              Done
            </button>
            <span className="spacer" />
            <button type="button" onClick={() => onAdded(created)} title="Its icon, description, width and colour">
              More settings
            </button>
          </>
        ) : (
          <>
            <button type="submit" form="link-new" className="primary" disabled={saver.state === "saving"}>
              Add the link
            </button>
            <button type="button" onClick={discard} title="Close without adding it, and forget what was typed">
              Discard
            </button>
            <span className="muted small">{valid(v) ? "Adding…" : "Added by itself once it has a name and an address"}</span>
          </>
        )
      }>
      {draft.restored && (
        <DraftNote
          onDiscard={() => {
            draft.clear();
            vRef.current = blankLink;
            setV(blankLink);
          }}
        />
      )}
      <form id="link-new" className="hd-form" onSubmit={add}>
        <label className="hd-field-col">
          Name
          <input value={v.name} onChange={(e) => set({ name: e.target.value }, 700)} required maxLength={80} placeholder="Router admin" />
        </label>
        <label className="hd-field-col">
          Address
          <input value={v.url} onChange={(e) => set({ url: e.target.value }, 900)} required maxLength={2000} placeholder="https://10.0.0.1" inputMode="url" />
          {v.url && !validURL(v.url) && <span className="warn-text small">An address starts with http:// or https://</span>}
        </label>
        <div className="hd-field-col">
          Group
          <GroupPicker value={v.cat} groups={groups} onChange={(cat) => set({ cat }, 0)} />
        </div>
        <Toggle checked={v.pinned} onChange={(pinned) => set({ pinned }, 0)}>
          <Icon name="pin" size={14} /> In Favorites, at the top
        </Toggle>
        <p className="muted small">Once it's added you can give it an icon, a description, a width and a colour.</p>
      </form>
      {err && <p className="error small">{err}</p>}
    </Drawer>
  );
}
