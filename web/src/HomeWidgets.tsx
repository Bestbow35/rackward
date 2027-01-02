// Home widgets (M32, decision 0065): a card's live numbers, the edit mode's
// widget editor (Use source, Test, fields and their own settings) and the
// icon picker. Values only come from /api/home and the stream; settings from
// /api/home/widgets, never with a secret's value.
import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  type Credentials,
  api,
  HttpError,
  type CustomField,
  type FieldChoice,
  type HomeTile,
  type IconHit,
  type Lendable,
  type NumRule,
  type Place,
  type WidgetBlock,
  type WidgetConfig,
  type WidgetDef,
  type WidgetDefs,
  type WidgetFormat,
  type WidgetFrame,
  type WidgetItem,
  type WidgetInput,
  type WidgetTable,
  type WidgetTest,
  type WidgetValue,
  type WidgetValues,
} from "./api";
import { dateLocale, language, tc, tn, tr } from "./i18n";
import { Icon } from "./Icons";
import { errText, SaveStatus, useAutosave } from "./HomeDrawer";
import { DraftNote, useDraft } from "./autosave";
import { AttentionView, ClockView, NoteView, WeatherView } from "./HomeOwn";
import { takeFiles } from "./files";
import { rich } from "./rich";
import { showing } from "./showing";
import { clockTime, dateTime } from "./timeFormat";

// --- values ---

const units = ["B", "KB", "MB", "GB", "TB", "PB"];

function scaled(n: number, base: number, list: string[]): string {
  let i = 0;
  let v = Math.abs(n);
  while (v >= base && i < list.length - 1) {
    v /= base;
    i++;
  }
  const s = v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1);
  return `${n < 0 ? "-" : ""}${s} ${list[i]}`;
}

function duration(sec: number): string {
  const s = Math.round(sec);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m`;
  return `${s}s`;
}

type Row = Record<string, string>;

/** parseRows reads a "rows" setting; [] for unset or unreadable JSON. */
export function parseRows(v: string): Row[] {
  if (!v) return [];
  try {
    const r: unknown = JSON.parse(v);
    if (!Array.isArray(r)) return [];
    return r
      .filter((x): x is Record<string, unknown> => !!x && typeof x === "object" && !Array.isArray(x))
      .map((x) => Object.fromEntries(Object.entries(x).map(([k, val]) => [k, typeof val === "string" ? val : String(val ?? "")])));
  } catch {
    return [];
  }
}

/** rowsValue writes rows back, leaving out empty cells and empty rows; "" for none. */
export function rowsValue(rows: Row[]): string {
  const kept = rows
    .map((r) => Object.fromEntries(Object.entries(r).filter(([, v]) => v.trim() !== "")))
    .filter((r) => Object.keys(r).length > 0);
  return kept.length ? JSON.stringify(kept) : "";
}

/** RowsInput edits a "rows" input: one line per row, a cell per column. */
function RowsInput({ input, value, onChange }: { input: WidgetInput; value: string; onChange: (v: string) => void }) {
  const [rows, setRows] = useState<Row[]>(() => parseRows(value));
  const max = input.max_rows || 8;
  const cols = input.columns ?? [];
  const put = (next: Row[]) => {
    setRows(next);
    onChange(rowsValue(next));
  };
  return (
    <fieldset className="wg-rowset">
      <legend>
        {input.label}
        {input.required ? "" : ` ${tr("(optional)")}`}
      </legend>
      {input.help && <p className="muted small">{input.help}</p>}
      {rows.length === 0 && (
        <p className="muted small">{input.default ? tr("None set: the widget shows its own.") : tr("None yet.")}</p>
      )}
      {rows.map((r, n) => (
        <div key={n} className="wg-editor-row wg-row">
          {cols.map((c) => (
            <label key={c.name} className={c.options?.length ? "" : "grow"}>
              {c.label}
              {c.options?.length ? (
                <select value={r[c.name] ?? ""} onChange={(e) => put(rows.map((x, i) => (i === n ? { ...x, [c.name]: e.target.value } : x)))}>
                  <option value="">–</option>
                  {c.options.map((o) => (
                    <option key={o}>{o}</option>
                  ))}
                </select>
              ) : (
                <input value={r[c.name] ?? ""} maxLength={1000} title={c.help}
                  onChange={(e) => put(rows.map((x, i) => (i === n ? { ...x, [c.name]: e.target.value } : x)))} />
              )}
            </label>
          ))}
          <button type="button" className="icon-btn ghost" onClick={() => put(rows.filter((_, i) => i !== n))}
            aria-label={tr("Remove row {n}", { n: n + 1 })}>
            <Icon name="close" size={14} />
          </button>
        </div>
      ))}
      <button type="button" onClick={() => put([...rows, {}])} disabled={rows.length >= max}>
        <Icon name="plus" size={14} /> {tr("Add a row")}
      </button>
      {cols.some((c) => c.help) && (
        <ul className="muted small wg-row-help">
          {cols
            .filter((c) => c.help)
            .map((c) => (
              <li key={c.name}>
                <b>{c.label}</b>: {c.help}
              </li>
            ))}
        </ul>
      )}
    </fieldset>
  );
}

/** A value as a card shows it. */
export function fmtValue(v: WidgetBlock["value"], f: WidgetFormat): string {
  if (v === null || v === undefined) return "–";
  if (Array.isArray(v)) return `${v.length}`;
  if (typeof v === "object") return "src" in v ? v.src : "cols" in v ? `${v.rows.length} × ${v.cols.length}` : "temp" in v ? `${v.text}, ${v.temp} ${v.unit}` : "app_messages" in v ? tr("ready") : v.label || tr("ready"); // a page, a table, the weather, what needs attention, a clock
  if (f === "attention") return tr("ready");
  if (f === "stream") return tr("camera answers");
  if (typeof v === "boolean") return v ? tr("yes") : tr("no");
  if (typeof v === "string") {
    if (f === "date") {
      const d = new Date(v);
      return isNaN(d.getTime()) ? v : dateTime(d, undefined, dateLocale);
    }
    return v;
  }
  switch (f) {
    case "percent":
      return `${v >= 10 ? v.toFixed(0) : v.toFixed(1)} %`;
    case "bytes":
      return scaled(v, 1024, units);
    case "bitrate":
      return `${scaled(v, 1000, ["b", "kb", "Mb", "Gb", "Tb"])}/s`;
    case "byterate":
      return `${scaled(v, 1024, units)}/s`;
    case "temperature":
      return `${v.toFixed(Math.abs(v) >= 100 ? 0 : 1)} °C`;
    case "duration":
      return duration(v);
    case "date":
      return dateTime(new Date(v * 1000), undefined, dateLocale);
    default:
      return Number.isInteger(v) ? v.toLocaleString(language) : v.toLocaleString(language, { maximumFractionDigits: 2 });
  }
}

export function ago(at?: string): string {
  if (!at) return "";
  const s = Math.max(0, (Date.now() - new Date(at).getTime()) / 1000);
  return s < 90 ? tr("just now") : tr("{time} ago", { time: duration(s) });
}

/** Formats drawn as more than a value over a label. */
const big: WidgetFormat[] = ["list", "table", "month", "agenda", "frame", "stream", "clock", "note", "attention", "weather"];

/** A card's widgets: values in blocks, lists as rows, and the calendar, page or camera below. */
export function WidgetBlocks({ t }: { t: HomeTile }) {
  return <WidgetList widgets={t.widgets} />;
}

/** Widgets' values (a card's, or an info strip item's, M36). */
export function WidgetList({ widgets, className = "" }: { widgets: WidgetValues[]; className?: string }) {
  if (!widgets.length) return null;
  return (
    <div className={`wg-list ${className}`}>
      {widgets.map((w) => {
        const blocks = w.blocks.filter((b) => !big.includes(b.format));
        const title = w.stale
          ? tr("{name}: {why}. Values from {when}.", { name: w.name, why: w.error || tr("not answering"), when: ago(w.at) || tr("never") })
          : w.at ? tr("{name}, read {when}", { name: w.name, when: ago(w.at) }) : w.name;
        return (
          <div key={w.id} className={`wg ${w.stale ? "wg-stale" : ""}`} title={title}>
            {w.loading && !w.error && <span className="wg-note muted">{tr("reading…")}</span>}
            {w.stale && (
              <span className="wg-note warn-text" title={title}>
                <Icon name="alerts" size={13} /> {w.at ? tr("stale") : w.error || tr("can't read")}
              </span>
            )}
            {blocks.length > 0 && (
              <div className="wg-blocks">
                {blocks.map((b) => (
                  <span key={b.key} className={`wg-block ${b.level ? `wg-${b.level}` : ""} ${b.value_only ? "wg-vonly" : ""}`}
                    title={b.error || undefined}>
                    <span className="wg-value">{b.error ? "–" : fmtValue(b.value, b.format)}</span>
                    <span className="wg-label">{b.label}</span>
                  </span>
                ))}
              </div>
            )}
            {w.blocks
              .filter((b) => big.includes(b.format) && !b.error)
              .map((b) => {
                switch (b.format) {
                  case "month":
                    return <MonthView key={b.key} label={b.label} items={Array.isArray(b.value) ? b.value : []} />;
                  case "agenda":
                    return <Agenda key={b.key} label={b.label} items={Array.isArray(b.value) ? b.value : []} />;
                  case "frame":
                    return b.value && typeof b.value === "object" && "src" in b.value ? (
                      <PageFrame key={b.key} label={w.name} f={b.value} />
                    ) : null;
                  case "clock":
                    return b.value && typeof b.value === "object" && "zone" in b.value ? <ClockView key={b.key} c={b.value} /> : null;
                  case "weather":
                    return b.value && typeof b.value === "object" && "temp" in b.value ? <WeatherView key={b.key} w={b.value} /> : null;
                  case "note":
                    return <NoteView key={b.key} text={String(b.value ?? "")} />;
                  case "table":
                    return b.value && typeof b.value === "object" && "cols" in b.value ? <StatTable key={b.key} label={b.label} t={b.value} /> : null;
                  case "attention":
                    return b.value && typeof b.value === "object" && "app_messages" in b.value ? <AttentionView key={b.key} a={b.value} /> : null;
                  case "stream":
                    return <CameraStream key={b.key} id={w.id} label={w.name} fit={b.value === "cover" ? "cover" : "contain"} />;
                  default:
                    return <Rows key={b.key} label={b.label} items={Array.isArray(b.value) ? b.value : null} />;
                }
              })}
          </div>
        );
      })}
    </div>
  );
}

/** A day's or a moment's short form: "Tue 8 Dec", with the time unless all-day. */
function when(d: string, withDay = true): string {
  const allDay = /^\d{4}-\d{2}-\d{2}$/.test(d);
  const t = allDay ? new Date(`${d}T00:00:00`) : new Date(d);
  if (isNaN(t.getTime())) return d;
  const day = t.toLocaleDateString(dateLocale, { weekday: "short", day: "numeric", month: "short" });
  if (allDay) return withDay ? day : tr("all day");
  const time = clockTime(t, { hour: "2-digit", minute: "2-digit" }, dateLocale);
  return withDay ? `${day}, ${time}` : time;
}

/** A date's local day as YYYY-MM-DD. */
function localDay(t: Date): string {
  return `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, "0")}-${String(t.getDate()).padStart(2, "0")}`;
}

/** The local day (YYYY-MM-DD) of an item's date. */
function dayKey(d: string): string {
  if (/^\d{4}-\d{2}-\d{2}$/.test(d)) return d;
  const t = new Date(d);
  return isNaN(t.getTime()) ? "" : localDay(t);
}

function ItemTitle({ it }: { it: WidgetItem }) {
  return it.link ? (
    <a className="wg-row-title" href={it.link} target="_blank" rel="noopener noreferrer">
      {it.title}
    </a>
  ) : (
    <span className="wg-row-title">{it.title}</span>
  );
}

/** A table value: one row per title, one column per source. */
function StatTable({ label, t }: { label: string; t: WidgetTable }) {
  return (
    <div className="wg-tablewrap">
      <table className="wg-table" aria-label={label}>
        <thead>
          <tr>
            <td />
            {t.cols.map((c) => (
              <th key={c}>{c}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {t.rows.map((r) => (
            <tr key={r.title}>
              <th>{r.title}</th>
              {r.cells.map((c, i) => (
                <td key={i}>{c}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** A list: queues, now playing, a feed's items. */
function Rows({ label, items }: { label: string; items: WidgetItem[] | null }) {
  if (!items || items.length === 0)
    return (
      <p className="wg-empty muted small">
        {tr("{label}: none", { label })}
      </p>
    );
  const chips = items.some((it) => it.label);
  return (
    <ul className={chips ? "wg-rows wg-chips" : "wg-rows"} aria-label={label}>
      {items.map((it, i) => (
        <li key={i}>
          {chips && (
            <span className="wg-row-src muted" title={it.label || ""}>
              {it.label || ""}
            </span>
          )}
          <ItemTitle it={it} />
          {(it.sub || it.date) && <span className="wg-row-sub muted">{it.sub || (it.date && when(it.date))}</span>}
          {it.progress !== undefined && (
            <span className="wg-bar" aria-label={`${Math.round(it.progress)} %`}>
              <span style={{ width: `${Math.min(100, Math.max(0, it.progress))}%` }} />
            </span>
          )}
        </li>
      ))}
    </ul>
  );
}

function EventRow({ it, withDay }: { it: WidgetItem; withDay: boolean }) {
  return (
    <li className={`wg-ev wg-tone-${it.tone || "event"} ${it.done ? "wg-ev-done" : ""}`}>
      <span className="wg-ev-dot" aria-hidden="true" />
      <ItemTitle it={it} />
      {it.sub && <span className="wg-row-sub muted">{it.sub}</span>}
      {it.date && <span className="wg-ev-when muted">{when(it.date, withDay)}</span>}
    </li>
  );
}

/** A calendar's agenda: the coming events, by day. */
function Agenda({ label, items }: { label: string; items: WidgetItem[] }) {
  if (items.length === 0)
    return (
      <p className="wg-empty muted small">
        {tr("{label}: nothing coming", { label })}
      </p>
    );
  const days: [string, WidgetItem[]][] = [];
  for (const it of items) {
    const k = dayKey(it.date ?? "");
    const last = days.at(-1);
    if (last && last[0] === k) last[1].push(it);
    else days.push([k, [it]]);
  }
  return (
    <div className="wg-agenda" aria-label={label}>
      {days.map(([k, its]) => (
        <div key={k}>
          <p className="wg-ev-day small">{k ? when(k) : tr("no date")}</p>
          <ul className="wg-rows">
            {its.map((it, i) => (
              <EventRow key={i} it={it} withDay={false} />
            ))}
          </ul>
        </div>
      ))}
    </div>
  );
}

/** A calendar's month: a grid with a dot per event, and the picked day's events. */
function MonthView({ label, items }: { label: string; items: WidgetItem[] }) {
  const now = new Date();
  const today = localDay(now);
  const [offset, setOffset] = useState(0);
  const [picked, setPicked] = useState(today);
  const first = new Date(now.getFullYear(), now.getMonth() + offset, 1);
  const byDay = useMemo(() => {
    const m = new Map<string, WidgetItem[]>();
    for (const it of items) {
      const k = dayKey(it.date ?? "");
      if (!k) continue;
      m.set(k, [...(m.get(k) ?? []), it]);
    }
    return m;
  }, [items]);
  const lead = (first.getDay() + 6) % 7; // weeks start on Monday
  const days = new Date(first.getFullYear(), first.getMonth() + 1, 0).getDate();
  const cells: (string | null)[] = [...Array(lead).fill(null)];
  for (let d = 1; d <= days; d++) cells.push(localDay(new Date(first.getFullYear(), first.getMonth(), d)));
  const weekdays = [...Array(7)].map((_, i) => new Date(2024, 0, 1 + i).toLocaleDateString(dateLocale, { weekday: "narrow" }));
  const shown = byDay.get(picked) ?? [];
  return (
    <div className="wg-month" aria-label={label}>
      <div className="wg-month-head">
        <button type="button" className="icon-btn" onClick={() => setOffset(offset - 1)} disabled={offset <= -1} aria-label={tr("Previous month")}>
          ‹
        </button>
        <span>{first.toLocaleDateString(dateLocale, { month: "long", year: "numeric" })}</span>
        <button type="button" className="icon-btn" onClick={() => setOffset(offset + 1)} disabled={offset >= 1} aria-label={tr("Next month")}>
          ›
        </button>
      </div>
      <div className="wg-month-grid" role="grid">
        {weekdays.map((d, i) => (
          <span key={`h${i}`} className="wg-month-wd muted">
            {d}
          </span>
        ))}
        {cells.map((k, i) =>
          k === null ? (
            <span key={i} />
          ) : (
            <button
              type="button"
              key={k}
              className={`wg-month-day ${k === today ? "today" : ""} ${k === picked ? "picked" : ""}`}
              onClick={() => setPicked(k)}
              title={(byDay.get(k) ?? []).map((it) => it.title).join("\n") || undefined}
              aria-label={tn((byDay.get(k) ?? []).length, "{day}: {n} event", "{day}: {n} events", { day: k })}
            >
              {Number(k.slice(8))}
              <span className="wg-month-dots">
                {(byDay.get(k) ?? []).slice(0, 3).map((it, j) => (
                  <span key={j} className={`wg-ev-dot wg-tone-${it.tone || "event"}`} />
                ))}
              </span>
            </button>
          ),
        )}
      </div>
      {shown.length > 0 ? (
        <ul className="wg-rows">
          {shown.map((it, i) => (
            <EventRow key={i} it={it} withDay={false} />
          ))}
        </ul>
      ) : (
        <p className="wg-empty muted small">{tr("{day}: nothing", { day: when(picked) })}</p>
      )}
    </div>
  );
}

/** An embedded page, sandboxed; the CSP allows its origin only. */
function PageFrame({ label, f }: { label: string; f: WidgetFrame }) {
  if (showing) return <div className="wg-frame wg-unshown" style={{ height: f.height }}>{tr("An embedded page")}</div>;
  return (
    <iframe
      className="wg-frame"
      src={f.src}
      title={label}
      style={{ height: f.height }}
      scrolling={f.scroll ? "auto" : "no"}
      loading="lazy"
      referrerPolicy="no-referrer"
      sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
    />
  );
}

/** How often the page opens a camera's stream again (the server ends it after 30 minutes). */
const restream = 25 * 60 * 1000;

/** A camera, streamed through Rackward. Closed while the page is hidden. */
function CameraStream({ id, label, fit }: { id: number; label: string; fit: "contain" | "cover" }) {
  const [n, setN] = useState(0);
  const [failed, setFailed] = useState(false);
  const [visible, setVisible] = useState(!document.hidden);
  useEffect(() => {
    const t = setInterval(() => setN((x) => x + 1), restream);
    const v = () => setVisible(!document.hidden);
    document.addEventListener("visibilitychange", v);
    return () => {
      clearInterval(t);
      document.removeEventListener("visibilitychange", v);
    };
  }, []);
  useEffect(() => {
    if (!failed) return;
    const t = setTimeout(() => {
      setFailed(false);
      setN((x) => x + 1);
    }, 30_000);
    return () => clearTimeout(t);
  }, [failed]);
  if (showing) return <div className="wg-camera wg-unshown">{tr("A camera")}</div>;
  return (
    <div className="wg-camera">
      {visible && !failed ? (
        <img
          key={n}
          src={`/api/home/widgets/${id}/stream?n=${n}`}
          alt={label}
          style={{ objectFit: fit }}
          onError={() => setFailed(true)}
        />
      ) : (
        <span className="wg-camera-off muted small">{failed ? tr("the camera isn't answering; trying again…") : tr("paused")}</span>
      )}
    </div>
  );
}

// --- the editor ---

/** The widget kinds that fit a card's app, best first. */
export function suggested(defs: WidgetDef[], t: HomeTile): WidgetDef[] {
  return t.app ? defs.filter((d) => d.apps.includes(t.app!)) : [];
}

/** Whether closing the editor of a new widget keeps it though nothing was changed: its kind is the app's own and the
 * card doesn't have it yet (has: the kinds it has), or was picked before the editor opened. Any other kind is only the
 * first of the list. */
export function keptUntouched(defs: WidgetDef[], t: HomeTile, slug: string, picked: boolean, has: string[] = []): boolean {
  return picked || (!has.includes(slug) && suggested(defs, t).some((d) => d.slug === slug));
}

/** Sources and media apps a widget kind can borrow from. */
export function lendersFor(d: WidgetDef, all: Lendable[]): Lendable[] {
  return all.filter((l) => d.borrow.some((b) => b.from === l.from && b.kind === l.kind));
}


/** A new widget's settings: each input's default. */
export function blankSettings(d: WidgetDef): Record<string, string> {
  const settings: Record<string, string> = {};
  for (const i of d.inputs) if (!i.secret && i.default) settings[i.name] = i.default;
  return settings;
}

function blank(t: HomeTile, d: WidgetDef, defs: WidgetDefs): Partial<WidgetConfig> {
  const lend = lendersFor(d, defs.lendables);
  const settings = blankSettings(d);
  // A card from a source: that source, when the widget can use it.
  const own = t.kind === "source" ? lend.find((l) => `source:${l.name}` === t.key) : undefined;
  return {
    tile: t.key,
    slug: d.slug,
    url: d.no_url ? "" : t.url.replace(/\/+$/, ""),
    insecure: !!t.insecure,
    settings,
    secrets: {},
    // On a card the weather is drawn whole; the info strip has room for figures only.
    fields: t.key !== "info" && d.fields.some((f) => f.key === "forecast") ? [{ key: "forecast" }] : [],
    custom: [],
    interval: Math.max(defs.default_interval, d.min_interval ?? 0),
    list_len: 0,
    borrow: (own ?? (lend.length === 1 ? lend[0] : undefined)) ? { from: (own ?? lend[0])!.from, name: (own ?? lend[0])!.name } : null,
  };
}

/** The level rules of a field, in the editor's plain form: warn/danger above a number. */
function thresholds(h?: FieldChoice["highlight"]): { warn: string; danger: string; below: boolean } {
  const r = h?.numeric ?? [];
  const pick = (l: string) => r.find((x) => x.level === l && x.value !== undefined);
  const w = pick("warn");
  const d = pick("danger");
  return {
    warn: w?.value !== undefined ? String(w.value) : "",
    danger: d?.value !== undefined ? String(d.value) : "",
    below: (w ?? d)?.when === "lt",
  };
}

function withThresholds(c: FieldChoice, warn: string, danger: string, below: boolean): FieldChoice {
  const rules: NumRule[] = [];
  const when = below ? "lt" : "gt";
  // Danger first: the first rule that matches wins.
  if (danger.trim() !== "" && !isNaN(Number(danger))) rules.push({ level: "danger", when, value: Number(danger) });
  if (warn.trim() !== "" && !isNaN(Number(warn))) rules.push({ level: "warn", when, value: Number(warn) });
  const keepStr = c.highlight?.string?.length ? { string: c.highlight.string } : {};
  const h = rules.length || keepStr.string ? { ...keepStr, numeric: rules.length ? rules : undefined } : undefined;
  return { ...c, highlight: h };
}

/** The editor's one text rule: danger when the text includes this. */
function textRule(c: FieldChoice): string {
  return c.highlight?.string?.find((r) => r.level === "danger" && r.when === "includes")?.value ?? "";
}

function withTextRule(c: FieldChoice, v: string): FieldChoice {
  const others = (c.highlight?.string ?? []).filter((r) => !(r.level === "danger" && r.when === "includes"));
  const str = v.trim() ? [{ level: "danger" as const, when: "includes" as const, value: v }, ...others] : others;
  const h = { ...c.highlight, string: str.length ? str : undefined };
  return { ...c, highlight: h.numeric?.length || h.string?.length ? h : undefined };
}

const customFormats: WidgetFormat[] = ["number", "percent", "bytes", "bitrate", "byterate", "temperature", "duration", "date", "text", "list", "table"];

/** isZero: what "hide when zero" hides (the server's isZero). */
function isZero(v: WidgetBlock["value"]): boolean {
  if (v === null || v === undefined) return true;
  if (typeof v === "number") return v === 0;
  if (typeof v === "string") return v.trim() === "" || v.trim() === "0";
  if (typeof v === "boolean") return !v;
  if (Array.isArray(v)) return v.length === 0;
  return false;
}

/** The colour a field's rules give a value (the server's Highlight.Level), for the editor's preview. */
export function levelOf(h: FieldChoice["highlight"], v: WidgetBlock["value"]): WidgetBlock["level"] | undefined {
  if (!h) return undefined;
  let num = NaN;
  if (typeof v === "number") num = v;
  else if (typeof v === "string") {
    const s = v.trim().replace(/%$/, "").trim();
    num = s === "" ? NaN : Number(s);
  }
  if (!isNaN(num)) {
    for (const r of h.numeric ?? []) {
      let ok: boolean;
      if (r.when === "between" || r.when === "outside") {
        if (r.min === undefined && r.max === undefined) continue;
        const lo = r.min ?? -Infinity;
        const hi = r.max ?? Infinity;
        ok = r.when === "between" ? num >= lo && num <= hi : num < lo || num > hi;
      } else {
        if (r.value === undefined) continue;
        const t = r.value;
        ok = { gt: num > t, gte: num >= t, lt: num < t, lte: num <= t, eq: num === t, ne: num !== t }[r.when];
      }
      if (ok !== !!r.negate) return r.level;
    }
  }
  if (typeof v !== "string" && typeof v !== "number" && typeof v !== "boolean") return undefined;
  const s = String(v);
  for (const r of h.string ?? []) {
    const a = r.caseSensitive ? s : s.toLowerCase();
    const b = r.caseSensitive ? r.value : r.value.toLowerCase();
    let ok = false;
    switch (r.when) {
      case "equals":
        ok = a === b;
        break;
      case "includes":
        ok = a.includes(b);
        break;
      case "startsWith":
        ok = a.startsWith(b);
        break;
      case "endsWith":
        ok = a.endsWith(b);
        break;
      case "regex":
        try {
          ok = new RegExp(r.value, r.caseSensitive ? "" : "i").test(s);
        } catch {
          ok = false;
        }
    }
    if (ok !== !!r.negate) return r.level;
  }
  return undefined;
}

/** A test's values as the card will show them (decision 0073): the chosen fields, their labels, colours and hide-when-zero. */
export function previewOf(o: { id: number; tile: string; def: WidgetDef; chosen: FieldChoice[]; custom: CustomField[]; test: WidgetTest | null }): WidgetValues | null {
  const { def, test } = o;
  if (!test) return null;
  const vals = new Map((test.values ?? []).map((v) => [v.key, v]));
  const blocks: WidgetBlock[] = [];
  for (const ch of o.chosen) {
    const f = def.fields.find((x) => x.key === ch.key);
    const cf = o.custom.find((x) => x.key === ch.key);
    const v = vals.get(ch.key);
    let label = cf?.label || f?.label || v?.label || ch.key;
    let format = cf?.format ?? f?.format ?? v?.format;
    if (!format || v?.absent) continue;
    if (v?.dynamic) {
      label = v.label;
      format = v.format;
    }
    if (ch.label) label = ch.label;
    const b: WidgetBlock = { key: ch.key, label, format, value: v ? v.value : null, error: v?.error };
    if (ch.hide_zero && !b.error && isZero(b.value)) continue;
    if (ch.highlight && !b.error) {
      b.level = levelOf(ch.highlight, b.value);
      b.value_only = ch.highlight.valueOnly;
    }
    blocks.push(b);
  }
  return {
    id: o.id,
    tile: o.tile,
    slug: def.slug,
    name: def.name,
    blocks: test.ok ? blocks : [],
    stale: !test.ok,
    error: test.ok ? undefined : test.error || tr("can't read"),
    at: test.ok ? new Date().toISOString() : undefined,
  };
}

/** How a change in the editor is kept: display options save at once; an
 * address, key or setting being typed waits until the field is left (so a
 * half-typed key never reaches the app), then saves and tests again. */
type How = "display" | "typing" | "reading";

/** One widget's settings: where it reads, what it shows. A new widget is added
 * with Add; an existing one saves itself as it's changed (decision 0073). The
 * values a test reads show on the card at once. */
export function WidgetEditor({ t, defs, cfg, initialDef, preset, has, info, onClose, onSaved, onPreview, onRemove, onCreated }: {
  t: HomeTile;
  defs: WidgetDefs;
  cfg?: WidgetConfig; // editing; else a new widget
  initialDef?: WidgetDef;
  /** M36: a new widget starts with these settings (a container's labels). */
  preset?: Partial<WidgetConfig>;
  /** The kinds of widget the card already has. */
  has?: string[];
  /** M36: a widget of the info strip (only the kinds that sit there). */
  info?: boolean;
  onClose: () => void;
  onSaved: () => void;
  /** What a test read, as the card will show it; null when the editor closes. */
  onPreview?: (v: WidgetValues | null) => void;
  /** An existing widget's Remove. */
  onRemove?: () => void;
  /** A new widget was added by itself (decision 0075): the editor goes on editing it. */
  onCreated?: (id: number) => void;
}) {
  const kinds = defs.defs.filter((d) => !info || d.info);
  const sugg = suggested(kinds, t);
  const [slug, setSlug] = useState(cfg?.slug ?? preset?.slug ?? initialDef?.slug ?? sugg[0]?.slug ?? kinds[0]?.slug ?? "");
  const def = defs.defs.find((d) => d.slug === slug);
  const [w, setWState] = useState<Partial<WidgetConfig>>(() =>
    cfg
      ? { ...cfg, secrets: {} }
      : def
        ? {
            ...blank(t, def, defs),
            ...(preset ?? {}),
            settings: { ...blank(t, def, defs).settings, ...(preset?.settings ?? {}) },
            url: preset?.url || blank(t, def, defs).url,
          }
        : {},
  );
  const wRef = useRef(w);
  const [test, setTest] = useState<WidgetTest | null>(null);
  const [testing, setTesting] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [problems, setProblems] = useState<string[]>([]);
  const [guide, setGuide] = useState(false);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const testSeq = useRef(0);
  const testTimer = useRef(0);
  const typing = useRef(false);
  // A new widget is added by itself once it can be read and its kind is meant (decision 0075); from then on it is
  // edited like any other. Until then what was typed is a draft in this browser, keys left out.
  const [createdId, setCreatedId] = useState<number>();
  const idRef = useRef<number | undefined>(cfg?.id);
  const exists = !!(cfg || createdId);
  const touched = useRef(!cfg && keptUntouched(kinds, t, slug, !!(preset ?? initialDef), has));
  const discarded = useRef(false);
  const open = useRef(true);
  const creating = useRef<Promise<boolean> | null>(null);
  const onSavedRef = useRef(onSaved);
  onSavedRef.current = onSaved;
  const onCreatedRef = useRef(onCreated);
  onCreatedRef.current = onCreated;
  const { secrets: _typedKeys, ...wKept } = w;
  void _typedKeys;
  const draft = useDraft(!cfg && !createdId ? `widget-new:${info ? "info" : t.key}` : null, { slug, w: wKept }, (d) => {
    setSlug(d.slug);
    const next = { ...d.w, secrets: {} };
    wRef.current = next;
    setWState(next);
    touched.current = true;
  });
  const draftClear = useRef(draft.clear);
  draftClear.current = draft.clear;

  const chosenOf = (x: Partial<WidgetConfig>): FieldChoice[] => {
    const f = x.fields ?? [];
    if (f.length || !def) return f;
    return [...def.fields.filter((d) => d.default).map((d) => ({ key: d.key })), ...(x.custom ?? []).map((c) => ({ key: c.key }))];
  };
  const bodyOf = (x: Partial<WidgetConfig>): Partial<WidgetConfig> => {
    const b = { ...x, fields: chosenOf(x), id: idRef.current };
    if (b.borrow) b.url = "";
    return b;
  };
  /** Enough is set to try reading. */
  const ready = (x: Partial<WidgetConfig>) => {
    if (!def) return false;
    if (x.borrow) return true;
    if (!def.no_url && !x.url?.trim()) return false;
    return def.inputs.every(
      (i) => !i.required || (i.secret ? !!x.secrets?.[i.name] || !!cfg?.secrets_set?.[i.name] : !!(x.settings?.[i.name] || i.default)),
    );
  };

  const saver = useAutosave(async () => {
    const id = idRef.current;
    if (!id) return;
    setProblems([]);
    try {
      await api.saveWidget(id, bodyOf(wRef.current));
    } catch (x) {
      if (x instanceof HttpError && x.message.includes(";")) setProblems(x.message.split("; "));
      throw x;
    }
    onSaved();
  }, 600);

  const runTest = async () => {
    window.clearTimeout(testTimer.current);
    const n = ++testSeq.current;
    setTesting(true);
    try {
      const r = await api.testWidget(bodyOf(wRef.current));
      if (n === testSeq.current) setTest(r);
    } catch (x) {
      if (n === testSeq.current) setTest({ ok: false, error: errText(x, tr("Could not test.")) });
    } finally {
      if (n === testSeq.current) setTesting(false);
    }
  };
  const testSoon = (d = 300) => {
    window.clearTimeout(testTimer.current);
    testTimer.current = window.setTimeout(() => void runTest(), d);
  };

  /** Adds a new widget once it can be read; true when it exists. */
  const create = (): Promise<boolean> => {
    if (idRef.current) return Promise.resolve(true);
    if (creating.current) return creating.current;
    if (discarded.current || !ready(wRef.current)) return Promise.resolve(false);
    const p = (async () => {
      setBusy(true);
      setErr("");
      setProblems([]);
      try {
        const r = await api.addWidget(bodyOf(wRef.current));
        idRef.current = r.id;
        draftClear.current();
        setCreatedId(r.id);
        previewRef.current?.(null);
        onCreatedRef.current?.(r.id);
        onSavedRef.current();
        return true;
      } catch (x) {
        setErr(errText(x, tr("Could not add the widget.")));
        if (x instanceof HttpError && x.message.includes(";")) setProblems(x.message.split("; "));
        return false;
      } finally {
        setBusy(false);
        creating.current = null;
      }
    })();
    creating.current = p;
    return p;
  };
  const createRef = useRef(create);
  createRef.current = create; // the unmount below needs this render's kind, not the first one's
  /** Saves an existing widget, or adds a new one that can now be read. */
  const keep = (d: number) => {
    if (idRef.current) saver.queue(d);
    else void create();
  };

  const change = (p: Partial<WidgetConfig>, how: How) => {
    const next = { ...wRef.current, ...p };
    wRef.current = next;
    setWState(next);
    touched.current = true;
    if (how === "typing") {
      typing.current = true;
      return;
    }
    keep(how === "display" ? 600 : 0);
    if (how === "reading" && ready(next)) testSoon();
  };
  /** A typed address, key or setting is done: save it and read again. */
  const commitTyping = () => {
    if (!typing.current) return;
    typing.current = false;
    keep(0);
    if (ready(wRef.current)) testSoon(0);
  };

  // An existing widget (or a new one with enough set) is read at once, so the card shows what it will look like.
  useEffect(() => {
    open.current = true;
    if (ready(wRef.current)) void runTest();
    return () => {
      open.current = false;
      window.clearTimeout(testTimer.current);
      if (idRef.current) {
        if (typing.current) saver.queue(0); // closed while typing: keep it
      } else if (touched.current) {
        // Closed before Add: add it if it can be read, else the draft keeps it. Not when StrictMode only mounts it again (dev).
        queueMicrotask(() => void (open.current || createRef.current()));
      }
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const preview = useMemo(
    () => (def ? previewOf({ id: cfg?.id ?? -1, tile: t.key, def, chosen: chosenOf(w), custom: w.custom ?? [], test }) : null),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [def, w, test, cfg?.id, t.key],
  );
  const previewRef = useRef(onPreview);
  previewRef.current = onPreview;
  useEffect(() => previewRef.current?.(preview), [preview]);
  useEffect(() => () => previewRef.current?.(null), []);

  const pickDef = (s: string) => {
    touched.current = true;
    setSlug(s);
    const d = defs.defs.find((x) => x.slug === s);
    if (d) {
      const next = blank(t, d, defs);
      wRef.current = next;
      setWState(next);
    }
    setTest(null);
    window.setTimeout(() => {
      if (ready(wRef.current)) void runTest();
    }, 0);
  };
  if (!def) return <p className="muted">{tr("No widget kinds on this server.")}</p>;
  const lenders = lendersFor(def, defs.lendables);
  const borrowed = !!w.borrow;
  const borrowKind = borrowed ? defs.lendables.find((l) => l.from === w.borrow!.from && l.name === w.borrow!.name)?.kind : "";
  // Inputs a borrowed source fills are hidden; the rest stay.
  const lentInputs = new Set<string>();
  if (borrowed) {
    for (const b of def.borrow) if (b.from === w.borrow!.from && b.kind === borrowKind) b.inputs.forEach((x) => lentInputs.add(x));
  }
  const custom = w.custom ?? [];
  const chosen = chosenOf(w);
  const setFields = (f: FieldChoice[]) => change({ fields: f }, "display");
  const valueOf = (k: string): WidgetValue | undefined => test?.values?.find((v) => v.key === k);
  const labelOf = (k: string) => {
    const v = valueOf(k);
    if (v?.dynamic && v.label) return v.label; // a query row's own label
    return def.fields.find((f) => f.key === k)?.label ?? custom.find((c) => c.key === k)?.label ?? k;
  };

  const toggle = (k: string, on: boolean) => {
    if (on) setFields([...chosen, { key: k }]);
    else setFields(chosen.filter((c) => c.key !== k));
  };
  const moveField = (i: number, d: -1 | 1) => {
    const next = [...chosen];
    const j = i + d;
    if (j < 0 || j >= next.length) return;
    [next[i], next[j]] = [next[j]!, next[i]!];
    setFields(next);
  };
  const changeField = (i: number, c: FieldChoice) => setFields(chosen.map((x, n) => (n === i ? c : x)));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (idRef.current) {
      commitTyping(); // Enter in a field
      return;
    }
    typing.current = false;
    if (!ready(wRef.current)) {
      setErr(tr("Fill in what's marked as needed first; what you typed is kept."));
      return;
    }
    if (await create()) onClose();
  };
  const done = async () => {
    commitTyping();
    await saver.flush();
    onClose();
  };
  const discard = () => {
    discarded.current = true;
    touched.current = false;
    draftClear.current();
    onClose();
  };

  const addCustom = () => {
    const n = custom.length + 1;
    let key = `custom${n}`;
    while (custom.some((c) => c.key === key)) key += "x";
    const c: CustomField = { key, endpoint: def.docs[0] ?? "", path: "", label: "", format: "number" };
    change({ custom: [...custom, c], fields: [...chosen, { key }] }, "display");
  };
  const changeCustom = (i: number, c: CustomField, how: How) => change({ custom: custom.map((x, n) => (n === i ? c : x)) }, how);
  const removeCustom = (i: number) => {
    const k = custom[i]!.key;
    change({ custom: custom.filter((_, n) => n !== i), fields: chosen.filter((c) => c.key !== k) }, "display");
  };

  // Drawn by the page itself (a clock, a note): nothing is read, and there is only one way to show it.
  const drawn = def.fields.length > 0 && def.fields.every((f) => f.format === "clock" || f.format === "note" || f.format === "attention");
  const allKeys = [...def.fields.map((f) => f.key), ...custom.map((c) => c.key)];
  // Rows that aren't set (absent in the test) aren't offered.
  const unchosen = allKeys.filter((k) => !chosen.some((c) => c.key === k) && !valueOf(k)?.absent);
  const shownInputs = def.inputs.filter((i) => !lentInputs.has(i.name));
  const enter = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") commitTyping();
  };

  const startOver = () => {
    draft.clear();
    const next = blank(t, def, defs);
    wRef.current = next;
    setWState(next);
    touched.current = false;
    setTest(null);
  };

  return (
    <form className="wg-editor" onSubmit={submit} onClick={(e) => e.stopPropagation()}>
      {draft.restored && (
        <DraftNote onDiscard={startOver}>
          {def.inputs.some((i) => i.secret) ? tr("Put back what you set up last time (keys aren't kept: type them again).") : tr("Put back what you set up last time.")}
        </DraftNote>
      )}
      <div className="wg-editor-row">
        <label className="grow">
          {tr("Widget")}
          <select value={slug} onChange={(e) => pickDef(e.target.value)} disabled={exists}>
            {sugg.length > 0 && (
              <optgroup label={tr("For this app")}>
                {sugg.map((d) => (
                  <option key={d.slug} value={d.slug}>
                    {d.name}
                  </option>
                ))}
              </optgroup>
            )}
            <optgroup label={tr("All")}>
              {kinds.map((d) => (
                <option key={d.slug} value={d.slug}>
                  {d.name}
                </option>
              ))}
            </optgroup>
          </select>
        </label>
        {lenders.length > 0 && (
          <label className="grow">
            {tr("Use")}
            <select
              value={w.borrow ? `${w.borrow.from}:${w.borrow.name}` : ""}
              onChange={(e) => {
                const v = e.target.value;
                const l = lenders.find((x) => `${x.from}:${x.name}` === v);
                change({ borrow: l ? { from: l.from, name: l.name } : null }, "reading");
              }}
            >
              <option value="">{tr("its own address and key")}</option>
              {lenders.map((l) => (
                <option key={`${l.from}:${l.name}`} value={`${l.from}:${l.name}`}>
                  {l.from === "source" ? tr("source") : tr("media app")} {l.name}
                </option>
              ))}
            </select>
          </label>
        )}
        <button type="button" className="link-btn" onClick={() => setGuide(!guide)} aria-expanded={guide}>
          <Icon name="info" size={14} /> {tr("How to set it up")}
        </button>
      </div>
      {guide && (
        <div className="wg-guide">
          <p>
            <b>{tr("You need:")}</b> {def.guide.needs}
          </p>
          <ol>
            {def.guide.steps.map((s, i) => (
              <li key={i}>{s}</li>
            ))}
          </ol>
          <p>
            <b>{tr("Read-only:")}</b> {def.guide.read_only}
          </p>
          <ul className="muted small">
            {def.guide.failures.map((s, i) => (
              <li key={i}>{s}</li>
            ))}
          </ul>
        </div>
      )}
      {borrowed ? (
        <p className="muted small">
          {w.borrow!.from === "source"
            ? rich("Uses the address and credentials of source {name}: nothing is copied, and a change there applies here.", { name: <b>{w.borrow!.name}</b> })
            : rich("Uses the address and credentials of media app {name}: nothing is copied, and a change there applies here.", { name: <b>{w.borrow!.name}</b> })}
          {def.borrow.some((b) => b.from === "source") && ` ${tr("Values Rackward already holds about it are read without a call.")}`}
        </p>
      ) : (
        !def.no_url && (
          <div className="wg-editor-row">
            <label className="grow">
              {tr("Address")}
              <input value={w.url ?? ""} onChange={(e) => change({ url: e.target.value }, "typing")} onBlur={commitTyping} onKeyDown={enter}
                placeholder="http://10.0.0.5:8989" required maxLength={500} />
            </label>
            <label className="check">
              <input type="checkbox" checked={!!w.insecure} onChange={(e) => change({ insecure: e.target.checked }, "reading")} /> {tr("Don't verify its certificate")}
            </label>
          </div>
        )
      )}
      {def.url_help && !borrowed && <p className="muted small">{def.url_help}</p>}
      {def.internet && <p className="warn-text small">{tr("This widget calls an internet service.")}</p>}
      {shownInputs.some((i) => i.type === "zone") && <ZoneList />}
      {def.inputs.some((i) => i.name === "latitude") && def.inputs.some((i) => i.name === "longitude") && (
        <PlaceSearch onPick={(pl) =>
          change({ settings: { ...wRef.current.settings, latitude: String(pl.latitude), longitude: String(pl.longitude),
            ...(def.inputs.some((i) => i.name === "label") ? { label: pl.name } : {}) } }, "reading")} />
      )}
      {shownInputs.length > 0 && (
        <div className="wg-editor-row wg-inputs" onBlur={commitTyping}>
          {shownInputs.map((i) =>
            i.secret ? (
              <label key={i.name}>
                {i.label}
                {i.required ? "" : ` ${tr("(optional)")}`}
                <input type="password" autoComplete="new-password" value={w.secrets?.[i.name] ?? ""} onKeyDown={enter}
                  placeholder={cfg?.secrets_set?.[i.name] ? tr("stored: leave blank to keep") : ""}
                  onChange={(e) => change({ secrets: { ...wRef.current.secrets, [i.name]: e.target.value } }, "typing")} maxLength={500} />
                {i.help && <span className="muted small">{i.help}</span>}
              </label>
            ) : i.type === "rows" ? (
              <RowsInput key={i.name} input={i} value={w.settings?.[i.name] ?? ""}
                onChange={(v) => change({ settings: { ...wRef.current.settings, [i.name]: v } }, "typing")} />
            ) : i.type === "textarea" ? (
              <label key={i.name} className="grow">
                {i.label}
                <textarea rows={6} value={w.settings?.[i.name] ?? ""} maxLength={4000}
                  onChange={(e) => change({ settings: { ...wRef.current.settings, [i.name]: e.target.value } }, "typing")} />
                {i.help && <span className="muted small">{i.help}</span>}
              </label>
            ) : i.type === "bool" ? (
              <label key={i.name} className="check">
                <input type="checkbox" checked={(w.settings?.[i.name] ?? i.default) === "true"}
                  onChange={(e) => change({ settings: { ...wRef.current.settings, [i.name]: String(e.target.checked) } }, "reading")} /> {i.label}
              </label>
            ) : i.options?.length ? (
              <label key={i.name}>
                {i.label}
                <select value={w.settings?.[i.name] ?? i.default ?? ""}
                  onChange={(e) => change({ settings: { ...wRef.current.settings, [i.name]: e.target.value } }, "reading")}>
                  {!i.required && <option value="">–</option>}
                  {i.options.map((o) => (
                    <option key={o}>{o}</option>
                  ))}
                </select>
              </label>
            ) : (
              <label key={i.name}>
                {i.label}
                {i.required ? "" : ` ${tr("(optional)")}`}
                <input value={w.settings?.[i.name] ?? ""} placeholder={i.default ?? ""} maxLength={500} onKeyDown={enter} list={i.type === "zone" ? "time-zones" : undefined}
                  onChange={(e) => change({ settings: { ...wRef.current.settings, [i.name]: e.target.value } }, "typing")} />
                {i.help && <span className="muted small">{i.help}</span>}
              </label>
            ),
          )}
        </div>
      )}
      {cfg?.secret_error && <p className="error small">{cfg.secret_error}</p>}

      <div className="wg-editor-row">
        {!drawn && <button type="button" onClick={() => void runTest()} disabled={testing} title={tr("Read the app again with these settings")}>
          <Icon name="refresh" size={14} /> {testing ? tr("Reading…") : tr("Read again")}
        </button>}
        {!drawn && <label>
          {tr("Read every")}
          <select value={w.interval ?? defs.default_interval} onChange={(e) => change({ interval: Number(e.target.value) }, "display")}>
            {[10, 30, 60, 120, 300, 600, 900].filter((s) => s >= Math.max(defs.min_interval, def?.min_interval ?? 0)).map((s) => (
              <option key={s} value={s}>
                {s < 60 ? `${s} s` : `${s / 60} min`}
              </option>
            ))}
          </select>
        </label>}
        {(def?.custom || def?.fields.some((f) => f.format === "list" || f.format === "table" || f.format === "agenda" || f.format === "attention")) && (
          <label>
            {tr("Rows in lists")}
            <select value={w.list_len || def.list_len} onChange={(e) => change({ list_len: Number(e.target.value) }, "reading")}>
              {[...new Set([3, 5, 10, 15, 20, 30, 50, def.list_len])].sort((a, b) => a - b).map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
      <div className="wg-test-line small" aria-live="polite">
        {!drawn && testing && <span className="muted">{tr("Reading the app…")}</span>}
        {!drawn && !testing && test?.ok && <span className="good">{tn(test.values?.filter((v) => !v.error && !v.absent).length ?? 0, "Read {n} value: the card shows it now.", "Read {n} values: the card shows them now.")}</span>}
        {!testing && test && !test.ok && <span className="error">{test.error}</span>}
        {!testing && !test && !ready(w) && <span className="muted">{tr("Fill in what it needs and the card shows its values here and on the page.")}</span>}
      </div>

      {preview && preview.blocks.length > 0 && (
        <div className="wg-preview">
          <h4>{tr("On the card")}</h4>
          <WidgetList widgets={[preview]} />
        </div>
      )}

      {!drawn && <h4>{tr("Shown on the card")}</h4>}
      {!drawn && <ol className="wg-fields">
        {chosen.map((c, i) => {
          const th = thresholds(c.highlight);
          const v = valueOf(c.key);
          return (
            <li key={c.key} className="wg-field">
              <span className="wg-field-main">
                <input type="checkbox" checked onChange={() => toggle(c.key, false)} aria-label={tr("Show {name}", { name: labelOf(c.key) })} />
                <input className="wg-field-label" value={c.label ?? ""} placeholder={labelOf(c.key)} maxLength={40}
                  onChange={(e) => changeField(i, { ...c, label: e.target.value })} aria-label={tr("Label")} />
                {v && <span className={`wg-test-value ${v.error ? "error" : ""}`}>{v.error ? v.error : fmtValue(v.value, v.format)}</span>}
                <span className="spacer" />
                <button type="button" className="icon-btn ghost" onClick={() => moveField(i, -1)} disabled={i === 0} aria-label={tc("direction", "Up")}>
                  <Icon name="chevronUp" size={14} />
                </button>
                <button type="button" className="icon-btn ghost" onClick={() => moveField(i, 1)} disabled={i === chosen.length - 1}
                  aria-label={tc("direction", "Down")}>
                  <Icon name="chevronDown" size={14} />
                </button>
              </span>
              {!big.includes(def.fields.find((f) => f.key === c.key)?.format ?? "text") && (
              <span className="wg-field-opts small">
                <label className="check">
                  <input type="checkbox" checked={!!c.hide_zero} onChange={(e) => changeField(i, { ...c, hide_zero: e.target.checked })} />{" "}
                    {tr("hide when zero")}
                </label>
                <label>
                  <select value={th.below ? "below" : "above"} onChange={(e) => changeField(i, withThresholds(c, th.warn, th.danger, e.target.value === "below"))}
                      aria-label={tr("Colour when")}>
                      <option value="above">{tr("colour above")}</option>
                      <option value="below">{tr("colour below")}</option>
                  </select>
                </label>
                <label>
                    {tr("warn")}
                  <input className="num" inputMode="decimal" value={th.warn} onChange={(e) => changeField(i, withThresholds(c, e.target.value, th.danger, th.below))} />
                </label>
                <label>
                    {tr("danger")}
                  <input className="num" inputMode="decimal" value={th.danger} onChange={(e) => changeField(i, withThresholds(c, th.warn, e.target.value, th.below))} />
                </label>
                <label>
                    {tr("danger if text has")}
                  <input className="txt" value={textRule(c)} maxLength={60}
                    onChange={(e) => changeField(i, withTextRule(c, e.target.value))} />
                </label>
              </span>
              )}
            </li>
          );
        })}
      </ol>}
      {!drawn && unchosen.length > 0 && (
        <>
          <h4>{tr("Not shown")}</h4>
          <ul className="wg-fields wg-unchosen">
            {unchosen.map((k) => {
              const v = valueOf(k);
              const isDefault = test?.defaults?.includes(k);
              return (
                <li key={k}>
                  <label className="check">
                    <input type="checkbox" checked={false} onChange={() => toggle(k, true)} /> {labelOf(k)}
                    {isDefault && <span className="muted small"> {tr("(default)")}</span>}
                  </label>
                  {v && <span className={`wg-test-value ${v.error ? "error" : ""}`}>{v.error ? v.error : fmtValue(v.value, v.format)}</span>}
                </li>
              );
            })}
          </ul>
        </>
      )}

      {!drawn && def.docs.length > 0 && (
        <>
          <h4>{tr("Your own fields")}</h4>
          <p className="muted small">
            {rich("A number or short text from one of the answers, by its path (like {path} or {listPath}). Paths that name a key, password, token, secret or session are refused.", { path: <code>data.count</code>, listPath: <code>items.0.name</code> })}
          </p>
          {custom.map((c, i) => (
            <div key={c.key} className="wg-editor-row wg-custom" onBlur={commitTyping}>
              {def.docs.length > 1 && (
                <label>
                  {tr("Answer")}
                  <select value={c.endpoint} onChange={(e) => changeCustom(i, { ...c, endpoint: e.target.value }, "reading")}>
                    {def.docs.map((d) => (
                      <option key={d}>{d}</option>
                    ))}
                  </select>
                </label>
              )}
              <label className="grow">
                {tr("Path")}
                <input value={c.path} onChange={(e) => changeCustom(i, { ...c, path: e.target.value }, "typing")} onKeyDown={enter} required
                  maxLength={200} />
              </label>
              <label>
                {tr("Label")}
                <input value={c.label} onChange={(e) => changeCustom(i, { ...c, label: e.target.value }, "display")} required maxLength={40} />
              </label>
              <label>
                {tr("Format")}
                <select value={c.format} onChange={(e) => changeCustom(i, { ...c, format: e.target.value as WidgetFormat }, "display")}>
                  {customFormats.map((f) => (
                    <option key={f}>{f}</option>
                  ))}
                </select>
              </label>
              <button type="button" className="icon-btn ghost" onClick={() => removeCustom(i)} aria-label={tr("Remove this field")}>
                <Icon name="trash" size={14} />
              </button>
            </div>
          ))}
          <button type="button" className="link-btn" onClick={addCustom} disabled={custom.length >= 12}>
            <Icon name="plus" size={14} /> {tr("Add a field")}
          </button>
        </>
      )}

      {problems.length > 0 && (
        <ul className="error small">
          {problems.map((p, i) => (
            <li key={i}>{p}</li>
          ))}
        </ul>
      )}
      {err && problems.length === 0 && <p className="error small">{err}</p>}
      {exists && saver.state === "error" && problems.length === 0 && <p className="error small">{saver.error}</p>}
      <div className="tile-editor-actions">
        {exists ? (
          <>
            <button type="button" className="primary" onClick={() => void done()}>
              {tr("Done")}
            </button>
            <SaveStatus state={saver.state} error={saver.error} />
            <span className="spacer" />
            {onRemove &&
              (confirmRemove ? (
                <>
                  <span className="small">{tr("Remove this widget and its key?")}</span>
                  <button type="button" className="danger" onClick={onRemove}>
                    {tr("Remove")}
                  </button>
                  <button type="button" onClick={() => setConfirmRemove(false)}>
                    {tr("Keep")}
                  </button>
                </>
              ) : (
                <button type="button" className="danger" onClick={() => setConfirmRemove(true)}>
                  <Icon name="trash" size={14} /> {tr("Remove")}
                </button>
              ))}
          </>
        ) : (
          <>
            <button type="submit" className="primary" disabled={busy}>
              {tr("Add widget")}
            </button>
            <button type="button" onClick={discard} title={tr("Close without adding it, and forget what was typed")}>
              {tr("Discard")}
            </button>
            <span className="muted small">{tr("Added by itself once it can be read")}</span>
          </>
        )}
      </div>
    </form>
  );
}

/** The time zones a browser knows, offered while one is typed. */
function ZoneList() {
  const zones = useMemo(() => {
    try {
      return Intl.supportedValuesOf("timeZone");
    } catch {
      return [];
    }
  }, []);
  return (
    <datalist id="time-zones">
      {zones.map((z) => (
        <option key={z} value={z} />
      ))}
    </datalist>
  );
}

/** A place by its name, for its coordinates (Open-Meteo's search, decision 0101). */
function PlaceSearch({ onPick }: { onPick: (p: Place) => void }) {
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Place[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const search = async () => {
    if (q.trim().length < 2) return;
    setBusy(true);
    setErr("");
    try {
      setFound(await api.places(q.trim()));
    } catch (x) {
      setErr(errText(x, tr("Could not search.")));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="place-search">
      <label>
        {tr("Find a place")}
        <span className="hd-inline">
          <input type="search" value={q} onChange={(e) => setQ(e.target.value)} maxLength={100} placeholder={tr("A town or city")}
            onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), void search())} />
          <button type="button" onClick={() => void search()} disabled={busy || q.trim().length < 2}>
            <Icon name="search" size={14} /> {busy ? tr("Searching…") : tr("Search")}
          </button>
        </span>
      </label>
      {found && found.length === 0 && <p className="muted small">{tr("No place by that name. Type its coordinates below instead.")}</p>}
      {found && found.length > 0 && (
        <ul>
          {found.map((p) => (
            <li key={`${p.latitude},${p.longitude}`}>
              <button type="button" onClick={() => (onPick(p), setFound(null), setQ(p.name))}>
                <b>{p.name}</b> <span className="muted">{[p.region, p.country].filter(Boolean).join(", ")}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {err && <p className="error small">{err}</p>}
    </div>
  );
}

/** What a widget needs to read its app, in a sentence (decision 0078). */
export function credentialsNote(app: string, c: { credentials: Credentials; what?: string[]; needs?: string }): string {
  const what = (c.what ?? []).join(", ").replace(/, ([^,]*)$/, ` ${tr("and")} $1`).toLowerCase();
  const needs = c.needs?.replace(/\*/g, ""); // a guide's emphasis marks
  if (c.credentials === "none") return tr("Its widget needs no key or password.");
  if (c.credentials === "optional") return tr("Its widget needs {what} only if {app}'s own login is turned on.", { what: what || tr("a login"), app });
  return needs ? tr("Its widget needs credentials: {needs}", { needs }) : tr("Its widget needs {what}.", { what: what || tr("credentials") });
}

/** A card's widgets in its editor: each opens to edit; Add widget. */
export function CardWidgets({ t, defs, configs, setup, onChanged, onPreview }: {
  t: HomeTile;
  /** The widget kind to set up first, on a card just added for it (decision 0101). */
  setup?: string;
  defs: WidgetDefs;
  configs: WidgetConfig[];
  onChanged: () => void;
  /** A widget's test values while it's edited (id -1: a new one). */
  onPreview?: (id: number, v: WidgetValues | null) => void;
}) {
  const [open, setOpen] = useState<number | "new" | null>(setup ? "new" : null);
  // A new widget that added itself stays in the "new" editor until it closes (decision 0075).
  const [fresh, setFresh] = useState<number>();
  const mine = configs.filter((c) => (c.tile === t.key || (t.members ?? []).includes(c.tile)) && !(open === "new" && c.id === fresh));
  const [err, setErr] = useState("");
  const remove = async (id: number) => {
    try {
      await api.removeWidget(id);
      setOpen(null);
      onChanged();
    } catch (x) {
      setErr(errText(x, tr("Could not remove the widget.")));
    }
  };
  const name = (slug: string) => defs.defs.find((d) => d.slug === slug)?.name ?? slug;
  const first = suggested(defs.defs, t)[0];
  return (
    <div className="wg-card-edit">
      {mine.length === 0 && open !== "new" && (
        <p className="muted small">
          {first
            ? `${tr("A widget puts live numbers from {app} on the card.", { app: t.app_name || t.name })} ${credentialsNote(t.app_name || t.name, {
              credentials: first.credentials,
              what: first.credentials_what,
              needs: first.guide.needs,
            })}`
            : t.kind === "card"
              ? tr("This card shows only its widgets: add one.")
              : tr("A widget puts live numbers on the card: pick the kind of app it reads.")}
        </p>
      )}
      {mine.map((c) =>
        open === c.id ? (
          <div key={c.id} className="wg-card-open">
            <WidgetEditor t={t} defs={defs} cfg={c} onClose={() => setOpen(null)} onSaved={onChanged}
              onPreview={(v) => onPreview?.(c.id, v)} onRemove={() => void remove(c.id)} />
          </div>
        ) : (
          <button key={c.id} type="button" className="wg-card-row" onClick={() => setOpen(c.id)} title={tr("Edit this widget")}>
            <Icon name="health" size={14} />
            <span>
              {name(c.slug)}
              {c.borrow && <span className="muted small"> · {tr("uses {app}", { app: c.borrow.name })}</span>}
              {c.secret_error && <span className="error small"> · {c.secret_error}</span>}
            </span>
            <span className="spacer" />
            <Icon name="chevronRight" size={14} />
          </button>
        ),
      )}
      {open === "new" ? (
        <div className="wg-card-open">
          <WidgetEditor t={t} defs={defs} initialDef={setup && mine.length === 0 ? defs.defs.find((d) => d.slug === setup) : undefined} has={mine.map((c) => c.slug)}
            onClose={() => (setOpen(null), setFresh(undefined))} onSaved={onChanged}
            onPreview={(v) => onPreview?.(fresh ?? -1, v)} onCreated={setFresh} />
        </div>
      ) : (
        mine.length < 8 && (
          <button type="button" onClick={() => setOpen("new")}>
            <Icon name="plus" size={14} /> {tr("Add a widget")}
            {first && <span className="muted small"> ({first.name})</span>}
          </button>
        )
      )}
      {err && <p className="error small">{err}</p>}
    </div>
  );
}

/** Cards that could get a widget now without typing a key: the app is
 * recognised, it has no widget yet, and one source or media app can lend. */
export function allSuggested(tiles: HomeTile[], defs: WidgetDefs, configs: WidgetConfig[]): Partial<WidgetConfig>[] {
  const out: Partial<WidgetConfig>[] = [];
  const used = new Set<string>();
  for (const t of tiles) {
    if (configs.some((c) => c.tile === t.key || (t.members ?? []).includes(c.tile))) continue;
    for (const d of suggested(defs.defs, t)) {
      const lend = lendersFor(d, defs.lendables);
      const own = t.kind === "source" ? lend.find((l) => `source:${l.name}` === t.key) : undefined;
      const l = own ?? (lend.length === 1 ? lend[0] : undefined);
      if (!l || used.has(`${l.from}:${l.name}`)) continue;
      used.add(`${l.from}:${l.name}`);
      out.push({ ...blank(t, d, defs), borrow: { from: l.from, name: l.name }, url: "" });
      break;
    }
  }
  return out;
}

// --- icons ---

/** A card's icon: both theme variants as CSS backgrounds, so switching the
 * theme swaps them at once and the hidden one isn't downloaded. */
export function CardIcon({ t, letter }: { t: HomeTile; letter: React.ReactNode }) {
  if (!t.icon) return <>{letter}</>;
  const style = {
    "--icon-light": `url("${t.icon}")`,
    "--icon-dark": `url("${t.icon_dark || t.icon}")`,
  } as React.CSSProperties;
  return <span className="tile-icon tile-icon-themed" style={style} role="img" aria-label="" />;
}

/** Pick a bundled icon or upload your own (two for the two themes). */
export function IconPicker({ t, choice, onChoice, onChanged, bundledOnly, automatic = tr("Automatic") }: {
  t: HomeTile;
  choice: string;
  /** The picked icon ("" = automatic), with its addresses when it's a bundled one. */
  onChoice: (app: string, hit?: IconHit) => void;
  onChanged: () => void;
  /** No upload (a group's, a bookmark's or the logo's icon: M36). */
  bundledOnly?: boolean;
  automatic?: string;
}) {
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<IconHit[]>([]);
  const [err, setErr] = useState("");
  useEffect(() => {
    const id = window.setTimeout(() => {
      api
        .searchIcons(q)
        .then(setHits)
        .catch(() => setHits([]));
    }, 200);
    return () => window.clearTimeout(id);
  }, [q]);
  const upload = async (variant: "main" | "other", f?: File) => {
    if (!f) return;
    setErr("");
    try {
      await api.uploadIcon(t.key, variant, f);
      onChanged();
    } catch (x) {
      setErr(errText(x, tr("Could not upload the icon.")));
    }
  };
  const drop = async (variant: "main" | "other") => {
    try {
      await api.removeIcon(t.key, variant);
      onChanged();
    } catch (x) {
      setErr(errText(x, tr("Could not remove the icon.")));
    }
  };
  const up = new Set(t.uploaded ?? []);
  const shown = useMemo(() => hits.slice(0, 40), [hits]);
  return (
    <fieldset className="icon-picker">
      <legend>{tr("Icon")}</legend>
      <div className="wg-editor-row">
        <label className="grow">
          {tr("Search the bundled icons")}
          <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr("name or alias")} />
        </label>
        <button type="button" onClick={() => onChoice("")} aria-pressed={choice === ""}>
          {automatic}
        </button>
      </div>
      <div className="icon-grid" role="listbox" aria-label={tr("Bundled icons")}>
        {shown.map((h) => (
          <button type="button" key={h.app} role="option" aria-selected={choice === h.app} className="icon-hit" title={h.name}
            onClick={() => onChoice(h.app, h)}>
            <span className="tile-icon tile-icon-themed"
              style={{ "--icon-light": `url("${h.url}")`, "--icon-dark": `url("${h.url_dark}")` } as React.CSSProperties} />
            <span className="small">{h.app}</span>
          </button>
        ))}
      </div>
      {!bundledOnly && <div className="wg-editor-row small">
        <label>
          {up.has("main") ? tr("Upload (replace)") : tr("Upload")}
          <input type="file" accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml,.ico" onChange={(e) => upload("main", takeFiles(e.target)[0])} />
        </label>
        {up.has("main") && (
          <>
            <label>
              {tr("For dark backgrounds (optional)")}
              <input type="file" accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml,.ico"
                onChange={(e) => upload("other", takeFiles(e.target)[0])} />
            </label>
            <button type="button" className="danger" onClick={() => drop("main")}>
              {tr("Remove uploads")}
            </button>
          </>
        )}
      </div>}
      {err && <p className="error small">{err}</p>}
    </fieldset>
  );
}
