// What Home draws itself for Rackward's own widgets (decision 0101): the
// clock, a note, the weather and what needs attention. No request from here.
import { healthText } from "./healthText";
import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import type { HomeProblem, WidgetAttention, WidgetClock, WidgetWeather } from "./api";
import { dateLocale, tn, tr } from "./i18n";
import { Icon } from "./Icons";
import { hourOptions } from "./timeFormat";

/** Everything that needs looking at now (GET /api/home), for the cards that list it. */
export const AttentionContext = createContext<HomeProblem[]>([]);

/** A clock: the time in one place, drawn from the browser's own clock. */
export function ClockView({ c }: { c: WidgetClock }) {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    let id = 0;
    const step = c.seconds ? 1000 : 60_000;
    const tick = () => {
      setNow(new Date());
      id = window.setTimeout(tick, step - (Date.now() % step) + 5); // on the second (or the minute)
    };
    id = window.setTimeout(tick, step - (Date.now() % step) + 5);
    return () => window.clearTimeout(id);
  }, [c.seconds]);
  const zone = c.zone ? { timeZone: c.zone } : {};
  let time = "";
  let date = "";
  try {
    time = now.toLocaleTimeString(dateLocale, {
      ...zone, hour: "2-digit", minute: "2-digit", ...(c.seconds ? { second: "2-digit" } : {}),
      ...(c.hours === "auto" ? hourOptions() : c.hours === "24" ? { hourCycle: "h23" } : { hour12: true }),
    });
    date = now.toLocaleDateString(dateLocale, { ...zone, weekday: "long", day: "numeric", month: "long" });
  } catch {
    return <p className="wg-empty warn-text small">{tr("{zone} isn't a time zone (one is written like Europe/Berlin)", { zone: c.zone })}</p>;
  }
  return (
    <div className="wg-clock">
      <time className="wg-clock-time" dateTime={now.toISOString()}>{time}</time>
      <span className="wg-clock-date muted">{date}</span>
      {c.label && <span className="wg-clock-place">{c.label}</span>}
    </div>
  );
}

/** A note's text as typed, its web addresses as links. */
export function NoteView({ text }: { text: string }) {
  const parts: ReactNode[] = [];
  let at = 0;
  for (const m of text.matchAll(/https?:\/\/[^\s<>"']+[^\s<>"'.,;:!?)\]]/g)) {
    parts.push(text.slice(at, m.index));
    parts.push(
      <a key={m.index} href={m[0]} target="_blank" rel="noopener noreferrer">
        {m[0].replace(/^https?:\/\//, "")}
      </a>,
    );
    at = m.index + m[0].length;
  }
  parts.push(text.slice(at));
  return <p className="wg-note-text">{parts}</p>;
}

/** The sky as a small drawing. */
export function WeatherIcon({ kind, night, size = 24 }: { kind: string; night?: boolean; size?: number }) {
  const cloud = <path className="wx-cloud" d="M7 18.5a3.8 3.8 0 0 1-.4-7.6 5.3 5.3 0 0 1 10.2-1 4.3 4.3 0 0 1 .2 8.6z" />;
  const high = <path className="wx-cloud" d="M7.5 14.5a3.4 3.4 0 0 1-.4-6.8 4.8 4.8 0 0 1 9.2-.9 3.9 3.9 0 0 1 .2 7.7z" />;
  const sun = (cx: number, cy: number, r: number) =>
    night ? (
      <path className="wx-moon" d={`M${cx + r * 0.9} ${cy + r * 0.45}A${r} ${r} 0 1 1 ${cx - r * 0.2} ${cy - r}a${r * 0.8} ${r * 0.8} 0 0 0 ${r * 1.1} ${r * 1.45}z`} />
    ) : (
      <>
        <circle className="wx-sun" cx={cx} cy={cy} r={r} />
        {[0, 45, 90, 135, 180, 225, 270, 315].map((a) => (
          <line key={a} className="wx-ray" x1={cx} y1={cy - r - 1.6} x2={cx} y2={cy - r - 3.4} transform={`rotate(${a} ${cx} ${cy})`} />
        ))}
      </>
    );
  const lines = (xs: number[], cls: string) => xs.map((x) => <line key={x} className={cls} x1={x} y1={17} x2={x - 1.4} y2={20.5} />);
  let d: ReactNode;
  switch (kind) {
    case "clear":
      d = sun(12, 12, 4.8);
      break;
    case "partly":
      d = (<>{sun(8.6, 8.6, 3.3)}{cloud}</>);
      break;
    case "fog":
      d = (<>{high}<path className="wx-fog" d="M5 18h14M7 21h10" /></>);
      break;
    case "rain":
      d = (<>{high}{lines([9, 12.7, 16.4], "wx-drop")}</>);
      break;
    case "snow":
      d = (<>{high}{[8, 12, 16].map((x, i) => <circle key={x} className="wx-flake" cx={x} cy={i === 1 ? 20.6 : 18.4} r={1.1} />)}</>);
      break;
    case "storm":
      d = (<>{high}<path className="wx-bolt" d="M12.8 14.6l-3 4h2.6l-1 3.4 3.8-4.6h-2.6l1.4-2.8z" /></>);
      break;
    default:
      d = cloud;
  }
  return (
    <svg className="wx" width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
      {d}
    </svg>
  );
}

/** The weather now and the days ahead. */
export function WeatherView({ w }: { w: WidgetWeather }) {
  const deg = (v: number) => `${Math.round(v)}°`;
  const now = new Date();
  const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
  const t = w.days[0];
  return (
    <div className="wg-weather">
      <div className="wg-weather-now">
        <WeatherIcon kind={w.kind} night={w.night} size={46} />
        <span className="wg-weather-temp" title={`${w.temp} ${w.unit}`}>{deg(w.temp)}<small>{w.unit.slice(1)}</small></span>
        <span className="wg-weather-text">
          <b>{w.text}</b>
          <span className="muted">
            {[w.place, t && `${deg(t.high)} / ${deg(t.low)}`, w.wind && tr("wind {speed}", { speed: w.wind })].filter(Boolean).join(" · ")}
          </span>
        </span>
      </div>
      {w.days.length > 1 && (
        <ol className="wg-weather-days">
          {w.days.map((d) => (
            <li key={d.date} title={`${d.text}${d.rain !== undefined ? `, ${tr("{n} % chance of rain", { n: Math.round(d.rain) })}` : ""}`}>
              <span className="muted">{d.date === today ? tr("Today") : new Date(`${d.date}T00:00:00`).toLocaleDateString(dateLocale, { weekday: "short" })}</span>
              <WeatherIcon kind={d.kind} size={24} />
              <span><b>{deg(d.high)}</b> <span className="muted">{deg(d.low)}</span></span>
              <span className="wg-weather-rain">{d.rain ? `${Math.round(d.rain)} %` : ""}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}

/** The problems a card is set to list; the server sorted them (decision 0114). */
export const attentionFor = (items: HomeProblem[], a: WidgetAttention) =>
  items.filter((p) => (a.stalled || p.category !== "stalled") && (a.app_messages || p.category !== "app_message"));

const problemText = (p: HomeProblem) => p.text && p.href === "#/health" ? healthText(p.text) : p.text;

/** A problem in full, for hovering over its shortened line. */
const fullText = (p: HomeProblem) => (p.text ? `${p.title}\n${problemText(p)}` : p.title);

/** What needs looking at: each line opens the Rackward page that says more. */
export function AttentionList({ items, max = 0 }: { items: HomeProblem[]; max?: number }) {
  const shown = max > 0 ? items.slice(0, max) : items;
  return (
    <ul className="attn-list">
      {shown.map((p) => (
        <li key={p.key} className={`attn attn-${p.level}`}>
          <a href={p.href || "#/health"} title={fullText(p)}>
            <Icon name="alerts" size={14} />
            <span>
              <b>{p.title}</b>
              {p.where && !p.title.toLowerCase().includes(p.where.toLowerCase()) && <span className="muted"> {tr("on {device}", { device: p.where })}</span>}
              {p.text && <span className="attn-text">{problemText(p)}</span>}
            </span>
          </a>
        </li>
      ))}
      {shown.length < items.length && <li className="muted small">{tr("and {n} more", { n: items.length - shown.length })}</li>}
    </ul>
  );
}

/** The "Needs attention" card. */
export function AttentionView({ a }: { a: WidgetAttention }) {
  const all = useContext(AttentionContext);
  const items = attentionFor(all, a);
  const hidden = all.length - items.length;
  if (!items.length)
    return (
      <p className="wg-allgood small">
        <Icon name="check" size={15} /> {hidden > 0 ? tn(hidden, "Nothing else needs looking at ({n} hidden by this card's settings)", "Nothing else needs looking at ({n} hidden by this card's settings)") : tr("Nothing needs looking at")}
      </p>
    );
  return <AttentionList items={items} max={a.max} />;
}
