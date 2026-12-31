// "Choose notifications" on the Alerts page (decision 0122): everything Rackward
// can notify about, by category, each with a switch that saves at once.
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, HttpError, type AlertChoices as Choices, type AlertTopic, type TargetInfo } from "./api";
import { apply, before, often, QUICK, quickOf, quickSet, search, topicsOf, type Choice, type Quick, type Switches } from "./choices";
import { localizeChoices } from "./alertTopics";
import { tc, tn, tr } from "./i18n";
import { Icon, type IconName } from "./Icons";
import { RemindMenu } from "./Remind";

const ICONS: Record<string, IconName> = {
  services: "services",
  guests: "box",
  devices: "device",
  network: "globe",
  storage: "health",
  backups: "backup",
  power: "power",
  security: "shield",
  media: "media",
  upkeep: "update",
};

function Switch({ on, mixed, label, small, onChange }: { on: boolean; mixed?: boolean; label: string; small?: boolean; onChange: (on: boolean) => void }) {
  return (
    <button
      type="button"
      role={mixed ? "checkbox" : "switch"}
      aria-checked={mixed ? "mixed" : on}
      aria-label={label}
      className={`ac-switch${on ? " on" : ""}${mixed ? " mixed" : ""}${small ? " small" : ""}`}
      onClick={() => onChange(mixed ? true : !on)}
    >
      <span />
    </button>
  );
}

/** Where one thing (or a whole group) goes, once there are several places. */
function SendTo({ notify, mixed, quiet, targets, what, onChange }: { notify: string[]; mixed?: boolean; quiet?: boolean; targets: TargetInfo[]; what: string; onChange: (n: string[]) => void }) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);
  if (targets.length < 2) return null;
  const all = notify.length === 0;
  const toggle = (name: string, on: boolean) => {
    const now = all ? targets.map((t) => t.name) : notify;
    const next = on ? [...now, name] : now.filter((x) => x !== name);
    if (next.length === 0) return; // nowhere: that's what the switch is for
    onChange(targets.every((t) => next.includes(t.name)) ? [] : next);
  };
  return (
    <span className="ac-to" ref={box}>
      <button type="button" className={quiet ? "ac-to-quiet" : "linklike small"} aria-expanded={open} aria-label={tr("Where to send: {what}", { what })} title={tr("Where to send it")} onClick={() => setOpen(!open)}>
        {quiet ? (
          <Icon name="share" size={14} />
        ) : (
          <>
            → {mixed ? tr("different places") : all ? tr("everywhere") : notify.join(", ")} <Icon name="chevronDown" size={12} />
          </>
        )}
      </button>
      {open && (
        <span className="ac-to-menu" role="group" aria-label={tr("Send {what} to", { what })}>
          <label>
            <input type="checkbox" checked={all && !mixed} onChange={() => onChange([])} /> <span>{tr("Everywhere, also places added later")}</span>
          </label>
          {targets.map((t) => {
            const on = !mixed && (all || notify.includes(t.name));
            return (
              <label key={t.name}>
                <input type="checkbox" checked={on} disabled={on && notify.length === 1} onChange={(e) => (mixed ? onChange([t.name]) : toggle(t.name, e.target.checked))} />{" "}
                <span>
                  {t.name} <span className="muted small">{t.service}</span>
                </span>
              </label>
            );
          })}
        </span>
      )}
    </span>
  );
}

interface RowProps {
  t: AlertTopic;
  days: number;
  targets: TargetInfo[];
  point: boolean;
  set: (s: Switches) => void;
  children?: ReactNode;
}

function Row({ t, days, targets, point, set, children }: RowProps) {
  const el = useRef<HTMLLIElement>(null);
  useEffect(() => {
    if (point) el.current?.scrollIntoView({ block: "center" });
  }, [point]);
  const flip = (on: boolean) => set({ [t.id]: { on, notify: t.notify, remind_s: t.remind_s } });
  const past = often(t, days);
  const early = !!t.early_of;
  return (
    <li ref={el} className={`ac-row${t.on ? " on" : ""}${early ? " early" : ""}${point ? " point" : ""}`}>
      <div className="ac-line">
        {/* The switch has the same name: a click on the text is for a mouse or a thumb. */}
        <div className="ac-text" onClick={() => flip(!t.on)}>
          <span className="ac-label">{t.label}</span>
          {t.new && <span className="badge badge-new">{tc("notification", "new")}</span>}
          {t.often && <span className="badge badge-warn">{tr("often")}</span>}
          {t.help && <span className="ac-help">{t.help}</span>}
          {past && <span className="ac-past">{past}</span>}
          {t.missing && <span className="ac-past">{tr("Can't happen yet: needs {source}", { source: t.missing })}</span>}
        </div>
        {/* Said only where it differs from "everywhere"; else a small button offers it. */}
        {t.on && t.reminds && <RemindMenu value={t.remind_s} what={t.label} onChange={(remind_s) => set({ [t.id]: { on: true, notify: t.notify, remind_s } })} />}
        {t.on && !t.own && <SendTo quiet={t.notify.length === 0} notify={t.notify} targets={targets} what={t.label} onChange={(notify) => set({ [t.id]: { on: true, notify, remind_s: t.remind_s } })} />}
        <Switch on={t.on} label={t.label} small={early} onChange={flip} />
      </div>
      {t.rules.length > 0 && (
        <div className="ac-meta">
          <span className="muted small">
            {t.on
              ? tn(t.rules.length, "Also sent by your rule {rules}", "Also sent by your rules {rules}", { rules: t.rules.join(", ") })
              : tn(t.rules.length, "Still sent by your rule {rules}", "Still sent by your rules {rules}", { rules: t.rules.join(", ") })}
          </span>
        </div>
      )}
      {children}
    </li>
  );
}

function Rows({ topics, point, ...p }: { topics: AlertTopic[]; point?: string } & Omit<RowProps, "t" | "point" | "children">) {
  const ids = new Set(topics.map((t) => t.id));
  return (
    <ul className="plain ac-rows">
      {topics
        .filter((t) => !t.early_of || !ids.has(t.early_of))
        .map((t) => {
          const early = topics.filter((e) => e.early_of === t.id);
          return (
            <Row key={t.id} t={t} point={point === t.id} {...p}>
              {early.length > 0 && (
                <ul className="plain">
                  {early.map((e) => (
                    <Row key={e.id} t={e} point={point === e.id} {...p} />
                  ))}
                </ul>
              )}
            </Row>
          );
        })}
    </ul>
  );
}

/** "a UPS source" for all of them, or what each needs. */
function needsText(ts: AlertTopic[]): string {
  const all = [...new Set(ts.map((t) => t.missing!))];
  if (all.length === 1) return all[0]!;
  if (all.length === 2) return tr("{first} or {second}", { first: all[0]!, second: all[1]! });
  return tr("other sources");
}

function Group({ g, whole, searching, point, set, days, targets }: {
  g: Choices["categories"][number]; // what is shown of it
  whole: Choices["categories"][number];
  searching: boolean;
  point?: string;
  set: (s: Switches) => void;
  days: number;
  targets: TargetInfo[];
}) {
  const mine = whole.topics.filter((t) => !t.own);
  const on = mine.filter((t) => t.on);
  const later = searching ? [] : g.topics.filter((t) => t.missing && t.id !== point);
  const now = g.topics.filter((t) => !later.includes(t));
  const every = (f: (t: AlertTopic) => Choice): Switches => Object.fromEntries(mine.map((t) => [t.id, f(t)]));
  const to = on[0]?.notify ?? [];
  const mixed = on.some((t) => t.notify.join() !== to.join());
  const lasting = on.filter((t) => t.reminds);
  const often = lasting.every((t) => t.remind_s === lasting[0]!.remind_s) ? lasting[0]?.remind_s : undefined;
  return (
    <section className="card ac-group" aria-labelledby={`ac-${g.id}`}>
      <header>
        <span className="ac-icon">
          <Icon name={ICONS[g.id] ?? "alerts"} size={18} />
        </span>
        <div className="ac-title">
          <h3 id={`ac-${g.id}`}>{g.label}</h3>
          <span className="muted small">
            {on.length === 0 ? tr("All off") : on.length === mine.length ? tr("All on") : tr("{n} of {total} on", { n: on.length, total: mine.length })}
          </span>
          {on.length > 1 && <SendTo notify={to} mixed={mixed} targets={targets} what={g.label} onChange={(notify) => set(Object.fromEntries(on.map((t) => [t.id, { on: true, notify, remind_s: t.remind_s }])))} />}
          {lasting.length > 1 && <RemindMenu value={often} what={g.label} onChange={(remind_s) => set(Object.fromEntries(lasting.map((t) => [t.id, { on: true, notify: t.notify, remind_s }])))} />}
        </div>
        <Switch
          on={on.length === mine.length}
          mixed={on.length > 0 && on.length < mine.length}
          label={tr("Everything under {group}", { group: g.label })}
          onChange={(v) => set(every((t) => ({ on: v, notify: t.notify, remind_s: t.remind_s })))}
        />
      </header>
      {now.length > 0 && <Rows topics={now} point={point} set={set} days={days} targets={targets} />}
      {later.length > 0 && (
        <details className="ac-later">
          <summary>
            {now.length > 0
              ? tn(later.length, "{n} more that needs {source}", "{n} more that need {source}", { source: needsText(later) })
              : tn(later.length, "{n} notification that needs {source}", "{n} notifications that need {source}", { source: needsText(later) })}
          </summary>
          <Rows topics={later} point={point} set={set} days={days} targets={targets} />
        </details>
      )}
    </section>
  );
}

/**
 * The list of switches. `first`: nothing was chosen yet, so the recommended
 * ones are ticked and one button turns them on; after that each switch saves
 * by itself.
 */
export function AlertChoices({ first, point, version, onSaved, onError }: {
  first?: boolean;
  /** A topic to bring into view (from an alert's "change"). */
  point?: string;
  /** Changes when something else on the page did (a target, a rule): read again. */
  version?: unknown;
  onSaved: () => void;
  onError: (e: unknown) => void;
}) {
  const [choices, setChoices] = useState<Choices | null>(null);
  const c = useMemo(() => choices && localizeChoices(choices), [choices]);
  const [q, setQ] = useState("");
  const [show, setShow] = useState<"all" | "on" | "off">("all");
  const [kept, setKept] = useState<Set<string>>(new Set()); // what "on" / "off" showed when it was picked
  const [state, setState] = useState<"" | "saving" | "saved">("");
  const [err, setErr] = useState("");
  const [undo, setUndo] = useState<{ set: Switches; n: number } | null>(null);
  const now = useRef<Choices | null>(null);
  const waiting = useRef(0);
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const put = useCallback((x: Choices) => {
    now.current = x;
    setChoices(x);
  }, []);

  const load = useCallback(() => {
    api
      .alertChoices()
      .then((x) => {
        if (waiting.current > 0 || (first && now.current)) return; // a change is on its way, or being made up
        put(first && !x.chosen ? apply(x, quickSet(x, "recommended")) : x);
      })
      .catch(onError);
  }, [first, onError, put]);
  useEffect(load, [load, version]);

  const send = (set: Switches) => {
    waiting.current++;
    setState("saving");
    setErr("");
    const p = queue.current.then(() => api.chooseAlerts(set));
    queue.current = p.catch(() => undefined);
    return p
      .then((x) => {
        waiting.current--;
        if (waiting.current > 0) return;
        put(x);
        setState("saved");
        onSaved();
      })
      .catch((e: unknown) => {
        waiting.current--;
        if (e instanceof HttpError && e.status === 401) return onError(e);
        setState("");
        setErr(tr("Not saved: {error}", { error: e instanceof Error ? e.message : String(e) }));
        load();
      });
  };
  const change = (set: Switches, undoable = true) => {
    if (!now.current || Object.keys(set).length === 0) return;
    const was = before(now.current, set);
    const n = Object.keys(set).filter((id) => was[id] && (was[id]!.on !== set[id]!.on || was[id]!.notify.join() !== set[id]!.notify.join() || was[id]!.remind_s !== set[id]!.remind_s)).length;
    setUndo(undoable && n > 1 ? { set: was, n } : null);
    put(apply(now.current, set));
    if (!first) void send(set);
  };

  if (!c) return <p className="muted">{tr("Loading…")}</p>;
  const topics = topicsOf(c);
  const count = (v: boolean) => topics.filter((t) => !t.own && t.on === v).length;
  const quick = quickOf(c);
  const pick = (f: typeof show) => {
    setShow(f);
    setKept(new Set(topics.filter((t) => t.on === (f === "on")).map((t) => t.id)));
  };
  // A switch just flipped stays where it is until the filter is picked again.
  const shown = search(c, q)
    .map((g) => ({ ...g, topics: show === "all" ? g.topics : g.topics.filter((t) => kept.has(t.id)) }))
    .filter((g) => g.topics.length > 0);
  const news = topics.filter((t) => t.new);

  return (
    <div className="ac">
      <section className="card ac-top">
        <div className="ac-sum">
          <strong>
            {first
              ? tr("The useful ones are switched on for you")
              : count(true) === 0
                ? tr("Every notification is off")
                : tr("{n} of {total} notifications are on", { n: count(true), total: count(true) + count(false) })}
          </strong>
          <span className="muted small" role="status">
            {first
              ? tr("Change what you like, then press the button below. You can change it again at any time.")
              : state === "saving"
                ? tr("Saving…")
                : state === "saved"
                  ? tr("Saved. It counts from now on.")
                  : tr("Every switch saves by itself.")}
            {undo && (
              <>
                {" "}
                {tn(undo.n, "{n} changed.", "{n} changed.")}{" "}
                <button type="button" className="linklike" onClick={() => change(undo.set, false)}>
                  {tr("Undo")}
                </button>
              </>
            )}
          </span>
          {err && <p className="error">{err}</p>}
        </div>
        <div className="ac-quick" role="group" aria-label={tr("Quick choice")}>
          {QUICK.map((x) => (
            <button key={x.id} type="button" aria-pressed={quick === x.id} onClick={() => change(quickSet(c, x.id as Quick))}>
              <strong>{x.label}</strong>
              <span>{x.about}</span>
            </button>
          ))}
        </div>
        <div className="ac-find">
          <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr("Find: disk, backup, Wi-Fi, update…")} aria-label={tr("Find a notification")} />
          <div className="seg" role="group" aria-label={tr("Show")}>
            <button type="button" aria-pressed={show === "all"} onClick={() => pick("all")}>
              {tc("notifications", "All")}
            </button>
            <button type="button" aria-pressed={show === "on"} onClick={() => pick("on")}>
              {tr("On {n}", { n: count(true) })}
            </button>
            <button type="button" aria-pressed={show === "off"} onClick={() => pick("off")}>
              {tr("Off {n}", { n: count(false) })}
            </button>
          </div>
        </div>
        {news.length > 0 && (
          <p className="small ac-news">
            <span className="badge badge-new">{tc("notification", "new")}</span>{" "}
            {tn(news.length,
              "Rackward can now also tell you about one more thing. Off until you switch it on.",
              "Rackward can now also tell you about {n} more things. Off until you switch them on.",
            )}
          </p>
        )}
      </section>
      {shown.length === 0 && <p className="muted">{q ? tr("Nothing about “{query}”.", { query: q }) : tr("Nothing here.")}</p>}
      <div className="ac-groups">
        {shown.map((g) => (
          <Group
            key={g.id}
            g={g}
            whole={c.categories.find((x) => x.id === g.id)!}
            searching={q.trim() !== "" || show !== "all"}
            point={point}
            set={change}
            days={c.days}
            targets={c.targets}
          />
        ))}
      </div>
      {first && (
        <div className="ac-go">
          <button
            type="button"
            className="primary"
            disabled={state === "saving" || count(true) === 0}
            onClick={() => void send(Object.fromEntries(topics.filter((t) => !t.own || t.on).map((t) => [t.id, { on: t.on, notify: t.notify, remind_s: t.remind_s }])))}
          >
            {state === "saving" ? tr("Saving…") : tn(count(true), "Turn on this notification", "Turn on these {n} notifications")}
          </button>
        </div>
      )}
    </div>
  );
}
