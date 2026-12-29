// Home's page settings (M36, decision 0072): Homepage's settings.yaml set in the
// UI. Decision 0073: every choice shows on the page at once and saves itself;
// "Undo my changes" puts back the page as it was when the drawer opened.
import { useRef, useState, type DragEvent } from "react";
import { api, WALLPAPERS, type HomeLook } from "./api";
import { wallpaperOf } from "./backdrop";
import { Choice, ColorSwatches, Drawer, errText, SaveStatus, Toggle, useAutosave } from "./HomeDrawer";
import { tc, tr } from "./i18n";
import { Icon } from "./Icons";
import { takeFiles } from "./files";
import { applyPreset, PRESETS, presetOf } from "./homePresets";
import { rich } from "./rich";

const filtersDefault = { bg_blur: 0, bg_saturate: 100, bg_brightness: 100, bg_opacity: 100 };
const rangeDefault = { ...filtersDefault, side_opacity: 55, card_opacity: 100 };
type RangeKey = keyof typeof rangeDefault;

/** The file as a data: URL; "" if it can't be read. */
function dataURL(f: File): Promise<string> {
  return new Promise((done) => {
    const r = new FileReader();
    r.onload = () => done(typeof r.result === "string" ? r.result : "");
    r.onerror = () => done("");
    r.readAsDataURL(f);
  });
}

export function LookDrawer({ look, background, onPreview, onBackground, onChanged, onClose }: {
  look: HomeLook;
  background?: string;
  /** The look as it's being set: the page draws it at once. */
  onPreview: (l: HomeLook) => void;
  /** A picked image, shown at once while it uploads (null: removed; undefined: the server's). */
  onBackground: (url: string | null | undefined) => void;
  onChanged: () => void;
  onClose: () => void;
}) {
  const [l, setL] = useState<HomeLook>(look);
  const lRef = useRef(look);
  const first = useRef(look);
  const [newTab, setNewTab] = useState("");
  const [err, setErr] = useState("");
  const [uploading, setUploading] = useState(false);
  const [over, setOver] = useState(false);
  const [confirmDrop, setConfirmDrop] = useState(false);
  const [shownBg, setShownBg] = useState(background);
  const saver = useAutosave(async () => {
    await api.saveLook(lRef.current);
    onChanged();
  }, 350);

  const put = (n: HomeLook, delay?: number) => {
    lRef.current = n;
    setL(n);
    onPreview(n);
    saver.queue(delay);
  };
  const set = <K extends keyof HomeLook>(k: K, v: HomeLook[K], delay?: number) => put({ ...lRef.current, [k]: v }, delay);
  const changed = JSON.stringify(l) !== JSON.stringify(first.current);
  const preset = presetOf(l); // decision 0104
  // Before the first preset while the drawer is open, Home is saved as a version (decision 0105).
  const versioned = useRef<Promise<void> | null>(null);
  const pickPreset = async (name: (typeof PRESETS)[number]["name"]) => {
    versioned.current ??= saver
      .flush()
      .then(() => api.saveHomeVersion("preset"))
      .then(
        () => undefined,
        () => setErr(tr("Could not save a version of Home first. The preset is still applied, and Undo my changes puts it back.")),
      );
    await versioned.current; // a second click waits for the same save, so presets apply in the order picked
    put(applyPreset(lRef.current, name), 0);
  };

  const upload = async (f?: File) => {
    if (!f) return;
    if (!/^image\/(png|jpeg|webp|gif)$/.test(f.type)) {
      setErr(tr("A background is a PNG, JPEG, WebP or GIF image."));
      return;
    }
    setErr("");
    setUploading(true);
    // Shown at once, before the upload ends: a data: URL, which the page's content policy allows (blob: it doesn't).
    void dataURL(f).then((url) => {
      if (!url) return;
      setShownBg(url);
      onBackground(url);
    });
    try {
      await api.uploadBackground(f);
      onChanged();
    } catch (x) {
      setErr(errText(x, tr("Could not upload the image.")));
      setShownBg(background);
      onBackground(undefined);
    } finally {
      setUploading(false);
    }
  };
  const dropBg = async () => {
    setConfirmDrop(false);
    setShownBg(undefined);
    onBackground(null);
    try {
      await api.removeBackground();
      onChanged();
    } catch (x) {
      setErr(errText(x, tr("Could not remove the image.")));
      onBackground(undefined);
    }
  };
  const onDrop = (e: DragEvent) => {
    e.preventDefault();
    setOver(false);
    void upload(e.dataTransfer.files?.[0]);
  };
  const addTab = () => {
    const t = newTab.trim();
    if (!t || l.tabs.includes(t)) return setNewTab("");
    set("tabs", [...l.tabs, t], 0);
    setNewTab("");
  };
  const moveTab = (i: number, d: -1 | 1) => {
    const tabs = [...l.tabs];
    const j = i + d;
    if (j < 0 || j >= tabs.length) return;
    [tabs[i], tabs[j]] = [tabs[j]!, tabs[i]!];
    set("tabs", tabs, 0);
  };
  const range = (k: RangeKey, label: string, maxV: number, unit: string, minV = 0, hint?: string) => (
    <label className="hd-range">
      <span className="hd-range-head">
        {label} <span className="muted small">{l[k]} {unit}</span>
      </span>
      <input type="range" min={minV} max={maxV} value={l[k]} onChange={(e) => set(k, Number(e.target.value), 400)}
        onDoubleClick={() => set(k, rangeDefault[k], 0)} title={tr("Double-click to reset")} />
      {hint && <span className="muted small">{hint}</span>}
    </label>
  );
  const close = async () => {
    if (newTab.trim()) addTab(); // a typed tab is kept
    await saver.flush();
    onClose();
  };

  return (
    <Drawer title={tr("Page settings")} sub={tr("Changes show on the page as you make them.")} status={<SaveStatus state={saver.state} error={saver.error} />}
      onClose={() => void close()}
      footer={
        <>
          <button type="button" className="primary" onClick={() => void close()}>
            {tr("Done")}
          </button>
          <span className="spacer" />
          <button type="button" disabled={!changed} onClick={() => put(first.current, 0)} title={tr("Put back the settings as they were when you opened this")}>
            <Icon name="refresh" size={14} /> {tr("Undo my changes")}
          </button>
        </>
      }>
      <section className="hd-sec">
        <h3>{tr("Layout")}</h3>
        <Choice<string> label={tr("Layout preset")} value={preset ?? ""}
          onChange={(v) => void pickPreset(v as (typeof PRESETS)[number]["name"])}
          options={PRESETS.map((p) => ({ value: p.name, label: p.label, title: p.about }))} />
        <span className="muted small">
          {preset ? `${PRESETS.find((p) => p.name === preset)!.about}.` : tr("Your own mix of the settings below.")}{" "}
          {rich("A preset sets the card size, the lines and the figures below, and moves no card. {undo} puts the look back.", { undo: <b>{tr("Undo my changes")}</b> })}
        </span>
      </section>

      <section className="hd-sec">
        <h3>{tr("Cards")}</h3>
        <div className="hd-field">
          <span className="hd-label">{tr("Size")}</span>
          <Choice label={tr("Card size")} value={l.card_size ?? ""} onChange={(v) => set("card_size", v, 0)}
            options={[{ value: "sm", label: tr("Small") }, { value: "", label: tr("Normal") }, { value: "lg", label: tr("Large") }]} />
        </div>
        <div className="hd-field">
          <span className="hd-label">{tr("Status")}</span>
          <Choice label={tr("Status")} value={l.status} onChange={(v) => set("status", v, 0)}
            options={[{ value: "dot", label: tr("A dot") }, { value: "text", label: tr("Text") }, { value: "off", label: tr("Off") }]} />
        </div>
        <div className="hd-field">
          <span className="hd-label">{tr("Open in")}</span>
          <Choice label={tr("Cards open in")} value={l.target} onChange={(v) => set("target", v, 0)}
            options={[{ value: "_blank", label: tr("A new tab") }, { value: "_self", label: tr("This tab") }]} />
        </div>
        <Toggle checked={l.stats} onChange={(v) => set("stats", v, 0)}>{tr("Show latency and uptime")}</Toggle>
        <Toggle checked={l.problems} onChange={(v) => set("problems", v, 0)} title={tr("Full disks, failing apps, stuck requests: with or without alerts set up")}>
          {tr("Show what needs attention")}
        </Toggle>
        <Toggle checked={l.pages} onChange={(v) => set("pages", v, 0)} title={tr("In the line under the title, only when there is something: each one opens its page")}>
          {tr("Count exposures to check, certificates running out and end of life at the top")}
        </Toggle>
        <Toggle checked={l.live} onChange={(v) => set("live", v, 0)} title={tr("Queues, disk space, the last backup, updates, guests, Wi-Fi clients: what your sources already report")}>
          {tr("Show live figures Rackward already has")}
        </Toggle>
        <div className="hd-field-col">
          {tr("Lines under a card's name")}
          <span className="muted small">{tr("A card can choose its own: click it.")}</span>
        </div>
        <Toggle checked={l.show_description} onChange={(v) => set("show_description", v, 0)}>{tr("Its description")}</Toggle>
        <Toggle checked={l.show_device} onChange={(v) => set("show_device", v, 0)} title={tr("Under the name when the card has no description shown")}>
          {tr("The device it runs on")}
        </Toggle>
        <Toggle checked={l.show_address} onChange={(v) => set("show_address", v, 0)}
          title={tr("For every browser. Hide IPs on Home changes it for one browser only, until it's clicked again")}>
          {tr("Its address")}
        </Toggle>
        <Toggle checked={l.show_guest} onChange={(v) => set("show_guest", v, 0)}>{tr("A guest's line, like \"LXC running on pve-01\"")}</Toggle>
        {/* Cards in one row already line up; this makes every row of a group as tall as its tallest card (decision 0103). */}
        <Toggle checked={l.equal_heights} onChange={(v) => set("equal_heights", v, 0)}>{tr("All rows in a group match its tallest card")}</Toggle>
        <span className="muted small hd-toggle-help">
          {tr("Cards in one row already line up. This makes every row in a group as tall as its tallest card, which can leave empty space in shorter cards.")}
        </span>
        <div className="hd-field-col">
          {tr("Colour")}
          <ColorSwatches label={tr("The cards' colour")} noneLabel={tr("The theme's colour")} value={l.card_color} onChange={(v) => set("card_color", v, 150)} />
          <span className="muted small">{tr("Every card, bookmark and info item. A card can have its own colour too: click it.")}</span>
        </div>
        {range("card_opacity", tr("Opacity"), 100, "%", 10, tr("Lower it to let the background show through the cards."))}
      </section>

      <section className="hd-sec">
        <h3>{tr("Page")}</h3>
        <label className="hd-field-col">
          {tr("Title")}
          <input value={l.title} onChange={(e) => set("title", e.target.value, 600)} placeholder={tr("Home")} maxLength={80} />
        </label>
        <div className="hd-field">
          <span className="hd-label">{tr("Group headings")}</span>
          <Choice label={tr("Group headings")} value={l.header_style} onChange={(v) => set("header_style", v, 0)}
            options={[{ value: "underlined", label: tr("Underlined") }, { value: "boxed", label: tr("Boxed") }, { value: "clean", label: tr("Clean") }]} />
        </div>
        <label className="hd-field">
          <span className="hd-label">{tr("Stacked groups side by side, at most")}</span>
          <select value={l.max_group_columns} onChange={(e) => set("max_group_columns", Number(e.target.value), 0)}>
            {[1, 2, 3, 4, 5, 6, 7, 8].map((n) => (
              <option key={n}>{n}</option>
            ))}
          </select>
        </label>
        <Toggle checked={l.full_width} onChange={(v) => set("full_width", v, 0)}>{tr("Use the whole width of the window")}</Toggle>
        <Toggle checked={l.quick_launch} onChange={(v) => set("quick_launch", v, 0)}>
          {tr("Quick launch: typing anywhere searches, Enter opens the first match")}
        </Toggle>
        <div className="hd-field-col">
          {tr("Tabs")}
          <span className="muted small">{tr("Each group can go on a tab (in its settings); a group without one shows on every tab.")}</span>
          {l.tabs.length > 0 && (
            <ul className="hd-chips">
              {l.tabs.map((t, i) => (
                <li key={t} className="hd-chip">
                  <button type="button" className="icon-btn ghost" onClick={() => moveTab(i, -1)} disabled={i === 0} aria-label={tr("Move {name} left", { name: t })}>
                    <Icon name="arrowLeft" size={12} />
                  </button>
                  <span>{t}</span>
                  <button type="button" className="icon-btn ghost" onClick={() => moveTab(i, 1)} disabled={i === l.tabs.length - 1}
                    aria-label={tr("Move {name} right", { name: t })}>
                    <Icon name="arrowRight" size={12} />
                  </button>
                  <button type="button" className="icon-btn ghost" onClick={() => set("tabs", l.tabs.filter((x) => x !== t), 0)} aria-label={tr("Remove the tab {name}", { name: t })}>
                    <Icon name="close" size={12} />
                  </button>
                </li>
              ))}
            </ul>
          )}
          <span className="hd-inline">
            <input value={newTab} onChange={(e) => setNewTab(e.target.value)} placeholder={tr("A new tab, like Media")} maxLength={40}
              onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), addTab())} disabled={l.tabs.length >= 12}
              onBlur={() => newTab.trim() && addTab()} />
            <button type="button" onClick={addTab} disabled={!newTab.trim()}>
              <Icon name="plus" size={14} /> {tr("Add")}
            </button>
          </span>
        </div>
      </section>

      <section className="hd-sec">
        <h3>{tr("Background")}</h3>
        <div className="hd-wps" role="radiogroup" aria-label={tr("Wallpaper")}>
          {(["", ...WALLPAPERS] as string[]).map((w) => (
            <button key={w || "none"} type="button" role="radio" aria-checked={(l.wallpaper ?? "") === w} className="hd-wp"
              onClick={() => set("wallpaper", w, 0)}>
              <span className="hd-wp-swatch" style={w ? { backgroundImage: wallpaperOf(w) } : shownBg ? { backgroundImage: `url("${shownBg}")` } : undefined}>
                {!w && !shownBg && <Icon name="close" size={14} />}
              </span>
              {w ? w[0]!.toUpperCase() + w.slice(1) : shownBg ? tr("Your image") : tr("None")}
            </button>
          ))}
        </div>
        {l.wallpaper && shownBg && (
          <p className="muted small">{tr("The wallpaper shows instead of your image, which stays: pick “Your image” to show it again.")}</p>
        )}
        <div className={`hd-drop ${over ? "hd-drop-over" : ""}`} onDragOver={(e) => (e.preventDefault(), setOver(true))} onDragLeave={() => setOver(false)}
          onDrop={onDrop}>
          {shownBg ? (
            <span className="hd-bg-thumb" style={{ backgroundImage: `url("${shownBg}")` }} aria-hidden="true" />
          ) : (
            <Icon name="upload" size={22} />
          )}
          <span className="hd-drop-text">
            {uploading ? tr("Uploading…") : shownBg ? tr("Drop an image here to replace it, or") : tr("Drop an image here, or")}{" "}
            <label className="link-btn hd-file">
              {tr("choose a file")}
              <input type="file" accept="image/png,image/jpeg,image/webp,image/gif" onChange={(e) => void upload(takeFiles(e.target)[0])} />
            </label>
            <span className="muted small"> {tr("PNG, JPEG, WebP or GIF, up to 10 MB.")}</span>
          </span>
        </div>
        {(shownBg || l.wallpaper) && (
          <>
            {range("bg_opacity", tr("Opacity"), 100, "%")}
            {range("bg_blur", tr("Blur"), 20, "px")}
            {range("bg_brightness", tr("Brightness"), 200, "%")}
            {range("bg_saturate", tr("Saturation"), 200, "%")}
            <div className="hd-field">
              <span className="hd-label">{tr("Shows on")}</span>
              <Choice label={tr("The background shows on")} value={l.bg_scope ?? ""} onChange={(v) => set("bg_scope", v, 0)}
                options={[{ value: "", label: tr("Every page") }, { value: "home", label: tr("Home only") }]} />
            </div>
            {range("side_opacity", tr("Sidebar"), 100, "%", 0, tr("How much of the sidebar's own colour covers the image: lower lets more of it through."))}
            <span className="hd-inline">
              <button type="button" className="link-btn" onClick={() => put({ ...lRef.current, ...filtersDefault }, 0)}>
                {tr("Reset the filters")}
              </button>
              <span className="spacer" />
              {!shownBg ? null : confirmDrop ? (
                <>
                  <span className="small">{tr("Remove the image?")}</span>
                  <button type="button" className="danger" onClick={() => void dropBg()}>
                    {tr("Remove")}
                  </button>
                  <button type="button" onClick={() => setConfirmDrop(false)}>
                    {tr("Keep")}
                  </button>
                </>
              ) : (
                <button type="button" className="danger" onClick={() => setConfirmDrop(true)}>
                  <Icon name="trash" size={14} /> {tr("Remove the image")}
                </button>
              )}
            </span>
          </>
        )}
        <div className="hd-field">
          <span className="hd-label">{tr("Frosted cards")}</span>
          <Choice label={tr("Card blur")} value={l.card_blur} onChange={(v) => set("card_blur", v, 0)}
            options={[
              { value: "", label: tr("Off") },
              { value: "sm", label: tc("blur", "Light") },
              { value: "md", label: tr("Medium") },
              { value: "lg", label: tr("Strong") },
              { value: "xl", label: tr("Max") },
            ]} />
        </div>
        <p className="muted small">{tr("The theme (light, dark or the system's) is Rackward's own, set in the sidebar.")}</p>
      </section>
      {err && <p className="error small">{err}</p>}
    </Drawer>
  );
}
