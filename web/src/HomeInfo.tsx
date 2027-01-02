// Home's info strip (M36, decision 0072): Homepage's info widgets along the top
// of the page. The greeting, clock, logo and search are drawn here; the rest
// are widgets (this host's resources, Glances, the weather, stocks, UniFi, a
// JSON API) whose values come from the server like a card's. Decision 0073:
// in edit mode an item is dragged to move it and clicked to edit it in the
// drawer, where every change shows in the strip at once and saves itself.
import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, type HomeInfo, type HomeTile, type InfoKind, type WidgetConfig, type WidgetDefs, type WidgetValues } from "./api";
import { IconPicker, WidgetEditor, WidgetList } from "./HomeWidgets";
import { Choice, Drawer, errText, SaveStatus, Toggle, useAutosave } from "./HomeDrawer";
import { arrange, arrowStep, dndItem, dndList, type DragKind, type DragState } from "./homeDrag";
import { dateLocale, t } from "./i18n";
import { Menu } from "./Menu";
import { Icon, Logo } from "./Icons";
import { dateTime, hourOptions } from "./timeFormat";

/** Web search providers: the browser opens the results; Rackward sends nothing. */
export const searchProviders: Record<string, { name: string; url: string }> = {
  google: { name: "Google", url: "https://www.google.com/search?q=" },
  duckduckgo: { name: "DuckDuckGo", url: "https://duckduckgo.com/?q=" },
  bing: { name: "Bing", url: "https://www.bing.com/search?q=" },
  baidu: { name: "Baidu", url: "https://www.baidu.com/s?wd=" },
  brave: { name: "Brave", url: "https://search.brave.com/search?q=" },
  kagi: { name: "Kagi", url: "https://kagi.com/search?q=" },
  startpage: { name: "Startpage", url: "https://www.startpage.com/do/search?q=" },
};

const sizes = ["xs", "sm", "md", "xl", "2xl", "3xl", "4xl"];

function parseFormat(s?: string): Intl.DateTimeFormatOptions {
  if (!s) return { dateStyle: "medium", timeStyle: "short" };
  try {
    const f: unknown = JSON.parse(s);
    return f && typeof f === "object" ? (f as Intl.DateTimeFormatOptions) : {};
  } catch {
    return {};
  }
}

function formatNow(now: Date, locale: string | undefined, f: Intl.DateTimeFormatOptions): string {
  try {
    // a clock with its own locale or hours keeps them
    const own = locale || f.hour12 !== undefined || f.hourCycle !== undefined;
    return new Intl.DateTimeFormat(locale || dateLocale, own ? f : { ...f, ...hourOptions() }).format(now);
  } catch {
    return dateTime(now, undefined, dateLocale); // a format the browser refuses
  }
}

function Clock({ s }: { s: Record<string, string> }) {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), 1000);
    return () => window.clearInterval(id);
  }, []);
  return <span className={`info-text info-size-${s.size || "md"}`}>{formatNow(now, s.locale, parseFormat(s.format))}</span>;
}

function Search({ s, edit }: { s: Record<string, string>; edit: boolean }) {
  const list = (s.provider || "duckduckgo").split(",").filter((p) => p === "custom" || searchProviders[p]);
  const [prov, setProv] = useState(list[0] ?? "duckduckgo");
  const [q, setQ] = useState("");
  const cur = list.includes(prov) ? prov : list[0] ?? "duckduckgo";
  const base = cur === "custom" ? s.url ?? "" : searchProviders[cur]?.url ?? "";
  const go = (e: FormEvent) => {
    e.preventDefault();
    if (!q.trim() || !/^https?:\/\//i.test(base)) return;
    window.open(base + encodeURIComponent(q.trim()), s.target === "_self" ? "_self" : "_blank", "noopener,noreferrer");
    setQ("");
  };
  return (
    <form className="info-search" onSubmit={go} role="search">
      <Icon name="search" size={15} />
      <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={cur === "custom" ? t("Search the web") : t("Search {name}", { name: searchProviders[cur]?.name ?? "" })}
        aria-label={t("Search the web")} autoFocus={s.focus === "true" && !edit} data-no-quick-launch="" tabIndex={edit ? -1 : undefined} />
      {list.length > 1 && (
        <select value={cur} onChange={(e) => setProv(e.target.value)} aria-label={t("Search with")} tabIndex={edit ? -1 : undefined}>
          {list.map((p) => (
            <option key={p} value={p}>
              {p === "custom" ? t("Custom") : searchProviders[p]?.name}
            </option>
          ))}
        </select>
      )}
    </form>
  );
}

function InfoView({ it, edit }: { it: HomeInfo; edit: boolean }) {
  const s = it.settings ?? {};
  switch (it.kind) {
    case "greeting":
      return <span className={`info-text info-greeting info-size-${s.size || "xl"}`}>{s.text || t("Hello")}</span>;
    case "datetime":
      return <Clock s={s} />;
    case "logo":
      return s.icon ? (
        <span className="info-logo" style={{ "--icon": `url("/api/home/icons/bundled/${encodeURIComponent(s.icon)}")` } as React.CSSProperties} aria-hidden="true" />
      ) : (
        <span className="info-logo info-logo-own" aria-hidden="true">
          <Logo size={34} />
        </span>
      );
    case "search":
      return <Search s={s} edit={edit} />;
    case "widget":
      return it.widget ? (
        <span className="info-widget">
          {s.label && <span className="info-label">{s.label}</span>}
          <WidgetList widgets={[it.widget]} className="info-wg" />
        </span>
      ) : null;
  }
}

export const kindName: Record<InfoKind, string> = {
  greeting: t("Greeting"),
  datetime: t("Date and time"),
  logo: t("Logo"),
  search: t("Web search"),
  widget: t("Widget"),
};

/** What a new item starts with (it's added at once and opened to edit). */
export const infoDefaults: Record<Exclude<InfoKind, "widget">, Record<string, string>> = {
  greeting: { text: t("Hello") },
  datetime: {},
  logo: {},
  search: { provider: "duckduckgo" },
};

export function InfoStrip({ items, edit, drag, start, editing, drafts, previews, canAddWidget, onEdit, onRemove, onKeyMove, onAdd }: {
  items: HomeInfo[];
  edit: boolean;
  drag: DragState | null;
  start: (e: React.PointerEvent, kind: DragKind, id: string, handle?: boolean) => void;
  /** The item open in the drawer. */
  editing?: number | null;
  /** Settings being edited, drawn instead of the stored ones. */
  drafts: Map<number, Record<string, string>>;
  /** Widget values a test read while its widget is edited. */
  previews: Map<string, WidgetValues>;
  canAddWidget: boolean;
  onEdit: (id: number) => void;
  onRemove: (it: HomeInfo) => void;
  onKeyMove: (id: number, step: -1 | 1) => void;
  onAdd: (kind: InfoKind) => void;
}) {
  if (!items.length && !edit) return null;
  const d = drag?.kind === "info" ? drag : null;
  const byId = new Map(items.map((i) => [String(i.id), i]));
  const ids = arrange("info", items.map((i) => String(i.id)), d);
  return (
    <section className={`info-strip ${edit ? "info-strip-edit" : ""}`} aria-label={t("Info strip")} {...(edit ? dndList("info", "info") : {})}>
      {ids.map((key, i) => {
        const base = byId.get(key)!;
        const draft = drafts.get(base.id);
        const pw = base.widget ? previews.get(`info:${base.widget.id}`) : undefined;
        const it: HomeInfo = { ...base, settings: draft ?? base.settings, widget: pw ? { ...pw, tile: base.widget!.tile } : base.widget };
        return (
          <div key={key} className={`info-item info-k-${it.kind} ${edit ? "info-item-edit" : ""} ${d?.id === key ? "dnd-placeholder" : ""}
            ${editing === it.id ? "is-editing" : ""}`}
            {...(edit ? dndItem("info", "info", key, i, "x") : {})}
            onPointerDown={edit ? (e) => start(e, "info", key) : undefined}
            onClick={edit ? () => onEdit(it.id) : undefined}
            title={edit ? t("{kind}: drag to move, click to edit", { kind: kindName[it.kind] }) : undefined}>
            <InfoView it={it} edit={edit} />
            {edit && (
              <span className="info-tools">
                <button type="button" className="icon-btn ghost dnd-grip" aria-label={t("Move {name} (drag, or the arrow keys)", { name: kindName[it.kind] })}
                  title={t("Drag to move")} onPointerDown={(e) => start(e, "info", key, true)} onClick={(e) => e.stopPropagation()}
                  onKeyDown={(e) => {
                    const s = arrowStep(e);
                    if (s) (e.preventDefault(), onKeyMove(it.id, s));
                  }}>
                  <Icon name="grip" size={14} />
                </button>
                {it.kind !== "widget" && (
                  <button type="button" className="icon-btn ghost" aria-label={t("Remove {name}", { name: kindName[it.kind] })} title={t("Remove")}
                    onClick={(e) => (e.stopPropagation(), onRemove(it))}>
                    <Icon name="trash" size={13} />
                  </button>
                )}
              </span>
            )}
          </div>
        );
      })}
      {edit && items.length < 16 && (
        <Menu className="info-add" title={t("Add to the info strip")} align="left"
          label={
            <>
              <Icon name="plus" size={14} /> {items.length ? t("Add") : t("Add a greeting, clock, search or widget to the top of the page")}
            </>
          }>
          {(["greeting", "datetime", "logo", "search"] as const).map((k) => (
            <button key={k} type="button" role="menuitem" onClick={() => onAdd(k)}>
              {kindName[k]}
            </button>
          ))}
          {canAddWidget && (
            <button type="button" role="menuitem" onClick={() => onAdd("widget")}>
              {t("A widget")}
              <small>{t("This host's resources, Glances, the weather, stocks…")}</small>
            </button>
          )}
        </Menu>
      )}
    </section>
  );
}

/** The settings of a greeting, clock, logo or search; every change goes to onChange. */
function InfoFields({ kind, s, onChange }: {
  kind: Exclude<InfoKind, "widget">;
  s: Record<string, string>;
  onChange: (s: Record<string, string>, delay?: number) => void;
}) {
  const set = (k: string, v: string, delay?: number) => {
    const n = { ...s, [k]: v };
    if (!v) delete n[k];
    onChange(n, delay);
  };
  const size = (dflt: string) => (
    <label className="hd-field">
      <span className="hd-label">{t("Size")}</span>
      <select value={s.size ?? ""} onChange={(e) => set("size", e.target.value)}>
        <option value="">{t("usual ({size})", { size: dflt })}</option>
        {sizes.map((z) => (
          <option key={z}>{z}</option>
        ))}
      </select>
    </label>
  );
  const fmt = parseFormat(s.format);
  const setFmt = (k: keyof Intl.DateTimeFormatOptions, v: string) => {
    const n: Record<string, unknown> = { ...fmt };
    if (v === "") delete n[k];
    else n[k] = v === "true" ? true : v === "false" ? false : v;
    set("format", JSON.stringify(n));
  };
  const providers = (s.provider ?? "duckduckgo").split(",").filter(Boolean);
  const toggleProv = (p: string, on: boolean) => {
    const next = on ? [...providers, p] : providers.filter((x) => x !== p);
    if (next.length) set("provider", next.join(","));
  };
  const fakeTile = { key: "info", app: s.icon } as unknown as HomeTile;
  switch (kind) {
    case "greeting":
      return (
        <>
          <label className="hd-field-col">
            {t("Text")}
            <input value={s.text ?? ""} onChange={(e) => set("text", e.target.value, 500)} maxLength={120} placeholder={t("Hello")} />
          </label>
          {size("xl")}
        </>
      );
    case "datetime":
      return (
        <>
          <label className="hd-field">
            <span className="hd-label">{t("Date")}</span>
            <select value={(fmt.dateStyle as string) ?? ""} onChange={(e) => setFmt("dateStyle", e.target.value)}>
              <option value="">{t("none")}</option>
              <option value="short">{t("short")}</option>
              <option value="medium">{t("medium")}</option>
              <option value="long">{t("long")}</option>
              <option value="full">{t("full")}</option>
            </select>
          </label>
          <label className="hd-field">
            <span className="hd-label">{t("Time")}</span>
            <select value={(fmt.timeStyle as string) ?? ""} onChange={(e) => setFmt("timeStyle", e.target.value)}>
              <option value="">{t("none")}</option>
              <option value="short">{t("hours and minutes")}</option>
              <option value="medium">{t("with seconds")}</option>
              <option value="long">{t("with the time zone")}</option>
            </select>
          </label>
          <div className="hd-field">
            <span className="hd-label">{t("Clock")}</span>
            <Choice label={t("Clock")} value={fmt.hour12 === undefined ? "" : String(fmt.hour12)} onChange={(v) => setFmt("hour12", v)}
              options={[{ value: "", label: t("Locale's") }, { value: "false", label: t("24-hour") }, { value: "true", label: t("12-hour") }]} />
          </div>
          <label className="hd-field">
            <span className="hd-label">{t("Locale")}</span>
            <input value={s.locale ?? ""} onChange={(e) => set("locale", e.target.value, 600)} placeholder={t("the browser's")} maxLength={20} />
          </label>
          {size("md")}
        </>
      );
    case "logo":
      return (
        <IconPicker t={fakeTile} choice={s.icon ?? ""} onChoice={(v) => set("icon", v)} onChanged={() => undefined} bundledOnly
          automatic={t("Rackward's logo")} />
      );
    case "search":
      return (
        <>
          <div className="hd-field-col">
            {t("Search with")}
            <span className="hd-checks">
              {Object.entries(searchProviders).map(([k, p]) => (
                <label key={k} className="check">
                  <input type="checkbox" checked={providers.includes(k)} onChange={(e) => toggleProv(k, e.target.checked)} /> {p.name}
                </label>
              ))}
              <label className="check">
                <input type="checkbox" checked={providers.includes("custom")} onChange={(e) => toggleProv("custom", e.target.checked)} /> {t("Custom")}
              </label>
            </span>
            <span className="muted small">{t("More than one shows a picker next to the box.")}</span>
          </div>
          {providers.includes("custom") && (
            <label className="hd-field-col">
              {t("Custom search address (the words are added at the end)")}
              <input value={s.url ?? ""} onChange={(e) => set("url", e.target.value, 800)} placeholder="https://search.example/?q=" maxLength={500} />
            </label>
          )}
          <div className="hd-field">
            <span className="hd-label">{t("Results open in")}</span>
            <Choice label={t("Results open in")} value={s.target === "_self" ? "_self" : "_blank"} onChange={(v) => set("target", v === "_blank" ? "" : v)}
              options={[{ value: "_blank", label: t("A new tab") }, { value: "_self", label: t("This tab") }]} />
          </div>
          <Toggle checked={s.focus === "true"} onChange={(v) => set("focus", v ? "true" : "")}>
            {t("Put the cursor in it when Home opens")}
          </Toggle>
          <p className="muted small">{t("Your browser opens the results page. Rackward sends nothing you type anywhere.")}</p>
        </>
      );
  }
}

const infoTile = { key: "info", kind: "link", name: t("Info strip"), category: "", url: "", status: "", uptime_24h: null,
  latency_ms: null, hidden: false, pinned: false, position: 0, widgets: [] } as HomeTile;

/** The drawer for one info item, or for a new info widget (item undefined). */
export function InfoDrawer({ item, defs, configs, onDraft, onPreview, onChanged, onRemove, onClose }: {
  item?: HomeInfo;
  defs: WidgetDefs | null;
  configs: WidgetConfig[];
  /** Settings as they're edited (null: done). */
  onDraft: (id: number, s: Record<string, string> | null) => void;
  /** An info widget's test values (null: done). */
  onPreview: (widgetId: number, v: WidgetValues | null) => void;
  onChanged: () => void;
  onRemove: (it: HomeInfo) => void;
  onClose: () => void;
}) {
  const [s, setS] = useState<Record<string, string>>(item?.settings ?? {});
  const sRef = useRef(s);
  const id = item?.id ?? 0;
  const saver = useAutosave(async () => {
    await api.saveInfo(id, sRef.current);
    onChanged();
  }, 500);
  const onDraftRef = useRef(onDraft);
  onDraftRef.current = onDraft;
  useEffect(() => () => onDraftRef.current(id, null), [id]);
  const change = (n: Record<string, string>, delay?: number) => {
    sRef.current = n;
    setS(n);
    onDraft(id, n);
    saver.queue(delay);
  };
  const close = async () => {
    await saver.flush();
    onClose();
  };
  const cfg = item?.widget ? configs.find((c) => c.id === item.widget!.id) : undefined;

  if (!item) {
    return (
      <Drawer title={t("Add a widget to the info strip")} sub={t("Pick what it reads; its values show here as soon as it can read them.")} onClose={onClose}>
        {defs ? (
          <WidgetEditor t={infoTile} defs={defs} info onClose={onClose} onSaved={onChanged} />
        ) : (
          <p className="muted">{t("Loading the widget kinds…")}</p>
        )}
      </Drawer>
    );
  }
  if (item.kind === "widget") {
    return (
      <Drawer title={item.widget?.name ?? t("Widget")} sub={t("In the info strip")} status={<SaveStatus state={saver.state} error={saver.error} />}
        onClose={() => void close()}>
        <label className="hd-field-col">
          {t("Label")} <span className="muted small">{t("shown above its values")}</span>
          <input value={s.label ?? ""} onChange={(e) => change(e.target.value ? { label: e.target.value } : {}, 600)} maxLength={60} placeholder={t("none")} />
        </label>
        {defs && cfg ? (
          <WidgetEditor t={infoTile} defs={defs} cfg={cfg} info onClose={() => void close()} onSaved={onChanged}
            onPreview={(v) => onPreview(cfg.id, v)} onRemove={() => onRemove(item)} />
        ) : (
          <p className="muted">{t("Loading the widget…")}</p>
        )}
      </Drawer>
    );
  }
  return (
    <Drawer title={kindName[item.kind]} sub={t("In the info strip: changes show as you make them.")} status={<SaveStatus state={saver.state} error={saver.error} />}
      onClose={() => void close()}
      footer={
        <>
          <button type="button" className="primary" onClick={() => void close()}>
            {t("Done")}
          </button>
          <span className="spacer" />
          <button type="button" className="danger" onClick={() => onRemove(item)}>
            <Icon name="trash" size={14} /> {t("Remove")}
          </button>
        </>
      }>
      <InfoFields kind={item.kind} s={s} onChange={change} />
      {saver.state === "error" && <p className="error small">{saver.error || errText(null, t("Could not save."))}</p>}
    </Drawer>
  );
}
