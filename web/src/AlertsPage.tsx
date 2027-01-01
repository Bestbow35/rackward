// Alerts page (plan §11 screen 6): open incidents and history (one row per root
// cause, with what joined it and what was sent); on its second tab what to be
// told about (decision 0122), where it goes, and rules for special cases.
// Refetches on every live message.
import { useCallback, useEffect, useRef, useState } from "react";
import { api, HttpError, type AlertDTO, type AlertList, type AlertRuleDTO, type IncidentDTO, type NotificationDTO } from "./api";
import { incidentTitle, incidentCause, noticeText } from "./incidentText";
import { topicLabel } from "./alertTopics";
import { AlertChoices } from "./AlertChoices";
import { KIND_TEXT, RuleForm, TargetPicker } from "./AlertSetup";
import { fixes, type Known } from "./fix";
import { AcceptHealthAlert } from "./AcceptHealth";
import { FineOffButton } from "./FineOff";
import { GoneButton } from "./Gone";
import { FixSteps, ONLY_SHOWN } from "./HowToFix";
import { language, tc, tn, tr } from "./i18n";
import { rich } from "./rich";
import { Icon } from "./Icons";
import { every } from "./howOften";
import { AckButton, ackText } from "./Remind";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, href, navigate } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { useCanEdit } from "./role";
import { dateTime } from "./timeFormat";

function fmtDur(s: number): string {
  if (s < 60) return tr("{n} s", { n: Math.round(s) });
  if (s < 3600) return tr("{n} min", { n: Math.round(s / 60) });
  const digits = s < 36000 || s >= 86400 ? 1 : 0;
  const n = (s / (s < 86400 ? 3600 : 86400)).toLocaleString(language, { minimumFractionDigits: digits, maximumFractionDigits: digits });
  return s < 86400 ? tr("{n} h", { n }) : tr("{n} d", { n });
}

function between(a: string, b?: string): string {
  const end = b ? new Date(b).getTime() : Date.now();
  return fmtDur((end - new Date(a).getTime()) / 1000);
}

function when(iso: string): string {
  return dateTime(new Date(iso), { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" }, language === "en" ? undefined : language);
}

const STATE_TEXT: Record<IncidentDTO["state"], string> = {
  open: tc("status", "down"),
  recovering: tr("recovering"),
  resolved: tr("resolved"),
};

function stateDot(in_: IncidentDTO): string {
  if (in_.notice) return "gone";
  if (in_.warning) return in_.state === "resolved" ? "up" : "warn";
  return in_.state === "open" ? "down" : in_.state === "recovering" ? "warn" : "up";
}

/** A warning isn't down: it needs a look until that is over. */
const stateText = (i: IncidentDTO) => (i.notice ? tr("notice") : i.warning && i.state !== "resolved" ? tr("needs a look") : i.warning ? tr("fine again") : STATE_TEXT[i.state]);

const ALERT_TEXT: Record<AlertDTO["state"], string> = {
  pending: tr("waiting for a fresh look"),
  root: tr("root cause"),
  suppressed: tr("suppressed (caused by the root)"),
  dropped: tr("cleared before it was sent"),
};

const dueSoon = (at: string) => (timeAgo(at) === tr("just now") ? tr("now") : when(at));

function sentText(in_: IncidentDTO): string {
  const sent = in_.notifications.filter((n) => n.state === "sent");
  const queued = in_.notifications.filter((n) => n.state === "queued" && !n.attempts);
  const trying = in_.notifications.filter((n) => n.state === "queued" && n.attempts);
  const failed = in_.notifications.filter((n) => n.state === "failed");
  const parts: string[] = [];
  if (sent.length) parts.push(tn(sent.length, "{n} sent", "{n} sent"));
  if (queued.length) parts.push(tn(queued.length, "{n} queued", "{n} queued"));
  if (trying.length) parts.push(tn(trying.length, "{n} not delivered yet", "{n} not delivered yet"));
  if (failed.length) parts.push(tn(failed.length, "{n} failed", "{n} failed"));
  return parts.join(" · ") || tc("messages", "none");
}

export function AlertsPage({ open, tab, topic, onLoggedOut }: { open?: number; tab?: "choose"; topic?: string; onLoggedOut: () => void }) {
  const [list, setList] = useState<AlertList | null>(null);
  const [err, setErr] = useState("");
  const edits = useCanEdit();
  const fail = useCallback(
    (e: unknown) => {
      if (e instanceof HttpError && e.status === 401) onLoggedOut();
      else setErr(e instanceof Error ? e.message : String(e));
    },
    [onLoggedOut],
  );
  const load = useCallback(() => {
    api
      .alerts(100)
      .then((l) => (setList(l), setErr("")))
      .catch(fail);
  }, [fail]);
  useEffect(load, [load]);
  // Durations ("down for 3 min") move on without a server message.
  useEffect(() => {
    const t = window.setInterval(load, 30000);
    return () => window.clearInterval(t);
  }, [load]);
  const stream = useStream({ onEvents: load, onCycle: () => undefined, onAlerts: load, onError: () => undefined });

  const incidents = list?.incidents ?? [];
  const known = useKnown(incidents, open);
  const choose = edits && tab === "choose";
  const live = incidents.filter((i) => i.state !== "resolved");
  const toggle = (id: number) => (open === id ? closeTo({ page: "alerts" }) : navigate({ page: "alerts", id }));

  return (
    <div className="page">
      <PageBar stream={stream} current="alerts" />
      <main className="page-body">
        <PageHeader
          title={tr("Alerts")}
          sub={
            list && (
              <>
                {list.open > 0 ? <span className="bad">{tn(list.open, "{n} open", "{n} open")}</span> : list.warnings ? tr("nothing down") : tr("nothing open")}
                {!!list.warnings && <> · {tn(list.warnings, "{n} needs a look", "{n} need a look")}</>}
                {edits && <> · {sending(list)}</>}
              </>
            )
          }
        >
          {edits && <span className="seg" role="group" aria-label={tr("Show")}>
            <button aria-pressed={!choose} onClick={() => navigate({ page: "alerts" })}>
              {tr("What happened")}
            </button>
            <button aria-pressed={choose} onClick={() => navigate({ page: "alerts", tab: "choose" })}>
              {tr("Choose notifications")}
            </button>
          </span>}
        </PageHeader>
        {err && <p className="error">{err}</p>}

        {choose && list && <Choose list={list} topic={topic} onChanged={load} onError={fail} />}
        {edits && !choose && list && !configured(list) && <HowItWorks list={list} open />}
        {edits && !choose && list && !configured(list) && <SetupCard list={list} onChanged={load} />}
        {!choose && happened()}
      </main>
    </div>
  );

  function openList(title: string, list: IncidentDTO[]) {
    if (list.length === 0) return null;
    return (
      <section className="card">
        <h3>{title}</h3>
        <ul className="plain al-open">
          {list.map((i) => (
            <li key={i.id}>
              <button className="linklike" onClick={() => toggle(i.id)}>
                <span className={`dot dot-${stateDot(i)}`} /> <strong>{incidentTitle(i)}</strong>
              </button>
              <span className="muted">
                {" "}
                {i.state === "recovering" ? (i.warning ? tr("fine now, watching it for a while") : tr("root cause cleared, waiting for the rest")) : tr("for {duration}", { duration: between(i.opened_at) })}
                {i.suppressed > 0 && <> · {tn(i.suppressed, "{n} more alert folded into it", "{n} more alerts folded into it")}</>}
              </span>
              {fixable(i, known) && (
                <button className="al-fix-btn" onClick={() => navigate({ page: "alerts", id: i.id })}>
                  {tr("How to fix")}
                </button>
              )}
              <AckButton i={i} onChanged={load} />
              {i.acked_at && <span className="muted small"> {ackText(i)}</span>}
              {i.cause && <div className="small">{incidentCause(i)}</div>}
            </li>
          ))}
        </ul>
      </section>
    );
  }

  function happened() {
    return (
      <>
        {openList(tc("alerts", "Open"), live.filter((i) => !i.warning))}
        {openList(tr("Needs a look"), live.filter((i) => i.warning))}

        <section className="card">
          <h3>{tr("History")}</h3>
          {list && incidents.length === 0 && <p className="muted">{tr("No alerts yet.")}</p>}
          {incidents.length > 0 && (
            <table className="tbl">
              <thead>
                <tr>
                  <th>{tr("State")}</th>
                  <th>{tr("Opened")}</th>
                  <th>{tr("Root cause")}</th>
                  <th className="num">{tr("Duration")}</th>
                  <th className="num">{tr("Alerts")}</th>
                  <th>{tr("Messages")}</th>
                </tr>
              </thead>
              <tbody>
                {incidents.map((i) => (
                  <IncidentRow key={i.id} i={i} known={known} open={open === i.id} onToggle={() => toggle(i.id)} onChanged={load} />
                ))}
              </tbody>
            </table>
          )}
          {open !== undefined && list && !incidents.some((i) => i.id === open) && <IncidentPanel id={open} known={known} onError={fail} />}
        </section>

      </>
    );
  }
}

/** Alerts work once there's somewhere to send them and something to send. Everything switched off is a choice too. */
function configured(l: AlertList): boolean {
  return l.targets.length > 0 && (l.rules.length > 0 || !!l.chosen);
}

/** One line on what is sent now, leading to where it is changed. */
function sending(l: AlertList) {
  const n = l.choices_on ?? 0;
  const choices = n > 0 ? tn(n, "{n} notification on", "{n} notifications on") : "";
  const rules = l.rules.length ? tn(l.rules.length, "{n} own rule", "{n} own rules") : "";
  const what = choices && rules ? tr("{choices} and {rules}", { choices, rules }) : choices || rules;
  return (
    <a className="linklike" href={href({ page: "alerts", tab: "choose" })}>
      {!l.chosen && l.rules.length === 0
        ? tr("notifications not set up yet")
        : what === ""
          ? tr("every notification is off")
          : l.targets.length === 0
            ? tr("{what}, but no place to send them yet", { what })
            : tr("{what}, sent to {targets}", { what, targets: l.targets.map((t) => t.name).join(", ") })}
    </a>
  );
}

/** The second tab: the switches, where messages go, and rules for special cases. */
function Choose({ list, topic, onChanged, onError }: { list: AlertList; topic?: string; onChanged: () => void; onError: (e: unknown) => void }) {
  const version = JSON.stringify([list.targets, list.rules]);
  const where = list.targets.length > 0;
  const [adding, setAdding] = useState(false);
  return (
    <>
      {!where && (
        <section className="card ac-nowhere">
          <div>
            <h3>{adding ? tr("Where should messages go?") : tr("Rackward has no place to send messages yet")}</h3>
            {!adding && <p className="muted small">{tr("Your phone, a chat, email… You can already choose below what it will tell you.")}</p>}
          </div>
          {adding ? (
            <TargetPicker taken={[]} onSaved={() => (setAdding(false), onChanged())} onCancel={() => setAdding(false)} />
          ) : (
            <button type="button" className="primary" onClick={() => setAdding(true)}>
              {tr("Add a place")}
            </button>
          )}
        </section>
      )}
      {!list.chosen && list.rules.length > 0 && (
        <p className="card small">
          {tn(list.rules.length,
            "Your own rule sends messages now ({rules}). What you turn on here is sent too, never twice.",
            "Your own rules send messages now ({rules}). What you turn on here is sent too, never twice.",
            { rules: list.rules.map((r) => r.name).join(", ") },
          )}
        </p>
      )}
      <AlertChoices key={list.chosen ? "on" : "first"} first={!list.chosen} point={topic} version={version} onSaved={onChanged} onError={onError} />
      <div className="ac-foot">
        {where && <Targets list={list} onSent={onChanged} />}
        {(where || list.rules.length > 0) && <Rules list={list} onChanged={onChanged} />}
      </div>
      <HowItWorks list={list} open={false} />
    </>
  );
}

function HowItWorks({ list, open }: { list: AlertList; open: boolean }) {
  return (
    <details className="card al-how" open={open}>
      <summary>
        <strong>{tr("How alerts work")}</strong>
      </summary>
      <ul className="small">
        <li>
          <strong>{tr("One message per real problem.")}</strong>{" "}
          {tr("When a server goes down you get one message saying so, not one per VM and app on it. Rackward works out the root cause from the map: app → its VM → the host → its cable → the switch.")}
        </li>
        <li>
          <strong>{tr("No false alarms from a blip.")}</strong>{" "}
          {tr("Before sending, it takes a fresh look (a new scan and re-checks) and waits {wait} so related problems join the same message. Expect a message 2–3 minutes after something stops. If it's back by then, nothing is sent.", { wait: fmtDur(list.group_wait_s) })}
        </li>
        <li>
          <strong>{tr("A message when it's fixed.")}</strong>{" "}
          {tr("Once everything it took down is back (or after {wait}), you get a recovery message.", { wait: fmtDur(list.recovery_wait_s) })}
        </li>
        <li>
          <strong>{tr("No repeats, unless you ask.")}</strong>{" "}
          {rich("You hear again when a problem gets worse. The clock beside a switch turns on reminders for as long as it lasts. {acknowledge} on an alert stops them for that one: it stays on this page and is still watched.", {
            acknowledge: <em>{tr("Acknowledge")}</em>,
          })}
        </li>
        <li>
          {rich("{warnings} are listed apart, under Needs a look: it still works. You hear when it has been fine again for {wait} and at two readings in a row.", {
            warnings: <strong>{tr("Early warnings")}</strong>, wait: fmtDur(list.recovery_wait_s),
          })}
        </li>
        <li>
          <strong>{tr("You choose.")}</strong>{" "}
          {tr("Choose notifications has a switch for everything Rackward can notice. Change it whenever you like.")}
        </li>
      </ul>
    </details>
  );
}

/** First-time setup: 1. where messages go, 2. what to be told about. */
function SetupCard({ list, onChanged }: { list: AlertList; onChanged: () => void }) {
  const hasTarget = list.targets.length > 0;
  const chosen = !!list.chosen || list.rules.length > 0;
  return (
    <section className="card al-setup">
      <h3>{tr("Set up alerts in two steps")}</h3>
      <ol className="gs-steps plain">
        <li className={`gs-step ${hasTarget ? "gs-done" : "gs-current"}`}>
          <span className="gs-num" aria-hidden="true">
            {hasTarget ? <Icon name="check" size={16} /> : 1}
          </span>
          <div className="gs-body">
            <h3>{tr("Where should alerts go?")}</h3>
            {hasTarget ? (
              <p className="small">
                {tr("Sending to {targets}. You can add more places later.", { targets: list.targets.map((t) => `${t.name} (${t.service})`).join(", ") })}
              </p>
            ) : (
              <TargetPicker taken={[]} onSaved={onChanged} />
            )}
          </div>
        </li>
        <li className={`gs-step ${chosen ? "gs-done" : hasTarget ? "gs-current" : ""}`}>
          <span className="gs-num" aria-hidden="true">
            {chosen ? <Icon name="check" size={16} /> : 2}
          </span>
          <div className="gs-body">
            <h3>{tr("What do you want to hear about?")}</h3>
            <p className="small">
              {chosen
                ? tn(list.choices_on ?? 0, "{n} notification is on. Change it whenever you like.", "{n} notifications are on. Change them whenever you like.")
                : tr("Pick from everything Rackward can notice, by category. The useful ones are already ticked.")}
            </p>
            <p>
              <a className={`button${hasTarget && !chosen ? " primary" : ""}`} href={href({ page: "alerts", tab: "choose" })}>
                {tr("Choose notifications")}
              </a>
            </p>
          </div>
        </li>
      </ol>
    </section>
  );
}

function ruleWhat(r: AlertRuleDTO): string {
  return r.kinds.map((k) => KIND_TEXT[k] ?? k).join("; ");
}

function Rules({ list, onChanged }: { list: AlertList; onChanged: () => void }) {
  const [edit, setEdit] = useState<AlertRuleDTO | "new" | null>(null);
  const [err, setErr] = useState("");
  const done = () => (setEdit(null), onChanged());
  const remove = async (r: AlertRuleDTO) => {
    if (!window.confirm(tr("Remove the rule {name}? Its kind of problem is no longer sent.", { name: r.name }))) return;
    try {
      await api.removeRule(r.name);
      onChanged();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };
  return (
    <section className="card">
      <h3>{tr("Rules for special cases")}</h3>
      <p className="muted small">{tr("Only for some devices or services, or without the short wait. They add to the switches above.")}</p>
      {err && <p className="error">{err}</p>}
      <ul className="plain al-rules">
        {list.rules.map((r) => (
          <li key={r.name} className="al-target">
            <span>
              <strong>{r.name}</strong>
              {r.immediate && (
                <span className="badge badge-warn" title={tr("Sent as soon as it happens: no fresh look, no group wait")}>
                  {tr("urgent")}
                </span>
              )}
              {r.from === "config" && <span className="badge">config.yaml</span>}
              <div className="small">{tr("When {what}", { what: ruleWhat(r) })}</div>
              <div className="muted small">
                {[...(r.device ?? []).map((d) => tr("device {name}", { name: d })), ...(r.service ?? []).map((x) => tr("service {name}", { name: x }))].join(", ") ||
                  tr("everything")}
                {" → "}
                {r.notify.join(", ")}
                {" · "}
                {r.cooldown_s ? tr("cooldown {duration}", { duration: fmtDur(r.cooldown_s) }) : tr("cooldown none")}
                {!!r.remind_s && <> · {tr("reminds {frequency}", { frequency: every(r.remind_s) })}</>}
              </div>
            </span>
            {r.from !== "config" && list.rules_editable && (
              <span className="ms-actions">
                <button onClick={() => setEdit(r)}>{tr("Edit")}</button>
                <button onClick={() => remove(r)}>{tr("Remove")}</button>
              </span>
            )}
          </li>
        ))}
      </ul>
      {list.rules_editable && !edit && (
        <p className="svc-actions">
          <button onClick={() => setEdit("new")}>{tr("Add a rule")}</button>
        </p>
      )}
      {edit && (
        <RuleForm
          rule={edit === "new" ? undefined : edit}
          targets={list.targets}
          taken={list.rules.map((r) => r.name)}
          onSaved={done}
          onStored={onChanged}
          onCancel={() => setEdit(null)}
        />
      )}
      {!list.rules_editable && <p className="muted small">{tr("Rules are set in config.yaml on this server.")}</p>}
    </section>
  );
}

function Targets({ list, onSent }: { list: AlertList; onSent: () => void }) {
  const [busy, setBusy] = useState("");
  const [result, setResult] = useState<Record<string, string>>({});
  const [form, setForm] = useState<{ replace?: string } | null>(null);
  const remove = async (name: string) => {
    if (!window.confirm(tr("Remove {name}? Nothing is sent there any more.", { name }))) return;
    try {
      await api.removeTarget(name);
      onSent();
    } catch (e) {
      setResult((m) => ({ ...m, [name]: e instanceof Error ? e.message : String(e) }));
    }
  };
  const test = async (name: string) => {
    setBusy(name);
    try {
      const r = await api.testTarget(name);
      setResult((m) => ({ ...m, [name]: r.ok ? "sent" : r.error ?? tr("failed") }));
    } catch (e) {
      setResult((m) => ({ ...m, [name]: e instanceof Error ? e.message : String(e) }));
    } finally {
      setBusy("");
      onSent();
    }
  };
  return (
    <section className="card">
      <h3>{tr("Where messages go")}</h3>
      {list.targets.length === 0 && <p className="muted small">{tc("notification targets", "None yet.")}</p>}
      <ul className="plain">
        {list.targets.map((t) => (
          <li key={t.name} className="al-target">
            <span>
              <strong>{t.name}</strong> <span className="badge">{t.service}</span>
              {t.from === "config" && <span className="badge">config.yaml</span>}
              <div className="muted small">
                {[
                  t.choices ? tn(t.choices, "{n} notification", "{n} notifications") : "",
                  t.rules.length ? tn(t.rules.length, "rule: {rules}", "rules: {rules}", { rules: t.rules.join(", ") }) : "",
                ].filter(Boolean).join(" · ") || tr("nothing is sent here yet")}
              </div>
              {result[t.name] && (
                <div className={`small ${result[t.name] === "sent" ? "ok" : "bad"}`} role="status">
                  {result[t.name] === "sent" ? tr("Test message sent.") : result[t.name]}
                </div>
              )}
            </span>
            <span className="ms-actions">
              <button onClick={() => test(t.name)} disabled={busy !== ""}>
                {busy === t.name ? tr("Sending…") : tr("Send test")}
              </button>
              {t.from === "ui" && (
                <>
                  <button onClick={() => setForm({ replace: t.name })}>{tr("Change")}</button>
                  <button onClick={() => remove(t.name)}>{tr("Remove")}</button>
                </>
              )}
            </span>
          </li>
        ))}
      </ul>
      {!form && (
        <p>
          <button onClick={() => setForm({})}>{tr("Add a place")}</button>
        </p>
      )}
      {form && (
        <TargetPicker
          taken={list.targets.map((t) => t.name)}
          replace={form.replace}
          onSaved={() => (setForm(null), onSent())}
          onCancel={() => setForm(null)}
        />
      )}
      {list.tests.length > 0 && (
        <>
          <h4>{tr("Recent tests")}</h4>
          <ul className="plain small">
            {list.tests.map((n) => (
              <li key={n.id}>
                {rich("{target}: {result}", {
                  target: n.target,
                  result: <span className={n.state === "sent" ? "ok" : "bad"}>{n.state === "sent" ? tr("sent") : n.error}</span>,
                })}{" "}
                <span className="muted">{timeAgo(n.sent_at ?? n.due_at)}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

/** What the steps are worked out from. Each part is optional: one that can't be read only makes them less exact. */
function useKnown(incidents: IncidentDTO[], open?: number): Known {
  const [known, setKnown] = useState<Known>({});
  const any = incidents.length > 0 || open !== undefined;
  const media = open !== undefined || incidents.some((i) => i.alerts.some((a) => /^(app|request):/.test(a.subject)));
  const newest = incidents[0]?.id;
  useEffect(() => {
    if (!any) return;
    let on = true;
    const put = (k: Known) => on && setKnown((was) => ({ ...was, ...k }));
    const skip = () => undefined;
    api.health().then((r) => put({ health: r.items })).catch(skip);
    api.deviceList().then((devices) => put({ devices })).catch(skip);
    api.services("24h").then((r) => put({ services: r.services })).catch(skip);
    if (media) api.media().then((m) => put({ media: m })).catch(skip);
    return () => {
      on = false;
    };
  }, [any, media, newest, open]);
  return known;
}

const WEEK = 7 * 86400000;

/** Whether a row offers "How to fix": something is still to be done. News older than a week isn't news. */
function fixable(i: IncidentDTO, known: Known): boolean {
  if (i.state === "resolved" && !i.notice) return false;
  if (i.notice && !i.key.startsWith("health:") && Date.now() - new Date(i.opened_at).getTime() > WEEK) return false;
  return fixes(i.alerts, known, i.device_id).some((f) => f.steps.length > 0);
}

const FIXES = 5;

function HowToFixAlert({ i, known }: { i: IncidentDTO; known: Known }) {
  const [all, setAll] = useState(false);
  if (i.state === "resolved" && !i.notice) return null;
  const list = fixes(i.alerts, known, i.device_id);
  if (list.length === 0) return null;
  const steps = list.some((f) => f.steps.length > 0);
  return (
    <section className="al-fix">
      <h4>{tr("How to fix it")}</h4>
      {(all ? list : list.slice(0, FIXES)).map((f) => (
        <div className="al-fix-one" key={f.key}>
          {(list.length > 1 || f.more.length > 0) && (
            <p className="small">
              {f.about}
              {f.more.length > 0 && (
                <span className="muted" title={f.more.join("\n")}>
                  {" "}
                  {tn(f.more.length, "and {n} more like it", "and {n} more like it")}
                </span>
              )}
            </p>
          )}
          {f.fine && (
            <p className="small">
              <span className="dot dot-up" /> {f.fine}
            </p>
          )}
          {f.steps.length > 0 && <FixSteps steps={f.steps} />}
        </div>
      ))}
      {list.length > FIXES && (
        <button className="linklike small" onClick={() => setAll(!all)}>
          {all ? tr("show fewer") : tr("show all {n}", { n: list.length })}
        </button>
      )}
      {steps && <p className="muted small">{ONLY_SHOWN}</p>}
    </section>
  );
}

function IncidentRow({ i, known, open, onToggle, onChanged }: { i: IncidentDTO; known: Known; open: boolean; onToggle: () => void; onChanged: () => void }) {
  // Opened from the list above or from a message: bring it into view.
  const row = useRef<HTMLTableRowElement>(null);
  useEffect(() => {
    const r = open ? row.current?.getBoundingClientRect() : undefined;
    if (r && (r.top < 0 || r.bottom > window.innerHeight * 0.7)) row.current?.scrollIntoView({ block: "start" });
  }, [open]);
  return (
    <>
      <tr ref={row} className={`clickable ${open ? "row-sel" : ""} ${i.state === "open" && !i.warning ? "row-down" : ""}`} onClick={onToggle}>
        <td>
          <span className={`dot dot-${stateDot(i)}`} /> {stateText(i)}
          {i.acked_at && i.state !== "resolved" && <div className="muted small">{tr("acknowledged")}</div>}
        </td>
        <td className="small">
          {when(i.opened_at)}
          <div className="muted">{timeAgo(i.opened_at)}</div>
        </td>
        <td>
          {incidentTitle(i)}
          {!open && fixable(i, known) && (
            // The row opens it; the button says what is in there.
            <button className="al-fix-btn">{tr("How to fix")}</button>
          )}
          {i.cause && <div className="muted small">{incidentCause(i)}</div>}
        </td>
        <td className="num">{i.notice ? "—" : between(i.opened_at, i.cleared_at ?? i.resolved_at)}</td>
        <td className="num">
          {i.alerts.length}
          {i.suppressed > 0 && <div className="muted small">{tn(i.suppressed, "{n} suppressed", "{n} suppressed")}</div>}
        </td>
        <td className="small">{sentText(i)}</td>
      </tr>
      {open && (
        <tr className="row-detail">
          <td colSpan={6}>
            <IncidentDetail i={i} known={known} onChanged={onChanged} />
          </td>
        </tr>
      )}
    </>
  );
}

function IncidentPanel({ id, known, onError }: { id: number; known: Known; onError: (e: unknown) => void }) {
  const [i, setI] = useState<IncidentDTO | null>(null);
  const load = useCallback(() => void api.incident(id).then(setI).catch(onError), [id, onError]);
  useEffect(load, [load]);
  return i ? <IncidentDetail i={i} known={known} onChanged={load} /> : <p className="muted">{tr("Loading…")}</p>;
}

function subjectLink(a: AlertDTO): string | undefined {
  if (a.subject.startsWith("service:")) return href({ page: "services", id: Number(a.subject.slice(8)) });
  if (a.subject.startsWith("device:")) return href({ page: "device", id: a.subject.slice(7) });
  return undefined;
}

const SHOWN = 10;

function IncidentDetail({ i, known, onChanged }: { i: IncidentDTO; known: Known; onChanged: () => void }) {
  const edits = useCanEdit();
  const [all, setAll] = useState(false);
  const alerts = all ? i.alerts : i.alerts.slice(0, SHOWN);
  // Why it was sent is said once per kind of news.
  const toldFor = new Set(alerts.filter((a, n) => alerts.findIndex((x) => x.topic === a.topic) < n).map((a) => a.id));
  const [allSent, setAllSent] = useState(false);
  // With reminders there can be hundreds: the first message, and the last ones.
  const sent = allSent || i.notifications.length <= SHOWN ? i.notifications : [i.notifications[0]!, ...i.notifications.slice(1 - SHOWN)];
  return (
    <div className="svc-panel">
      <AckButton i={i} onChanged={onChanged} explain />
      {i.state !== "resolved" && !i.notice && <FineOffButton alerts={i.alerts} about={known.devices?.find((d) => i.key === `device:${d.id}`)} />}
      {i.state !== "resolved" && <AcceptHealthAlert keys={[i.key, ...i.alerts.map((a) => a.subject)]} health={known.health} onChanged={onChanged} />}
      {i.state !== "resolved" && !i.notice && <GoneButton alerts={i.alerts} devices={known.devices} />}
      <HowToFixAlert i={i} known={known} />
      <div className="svc-panel-cols">
        <div>
          <dl className="facts">
            <div>
              <dt>{tr("Opened")}</dt>
              <dd>{when(i.opened_at)}</dd>
            </div>
            {i.cleared_at && (
              <div>
                <dt>{tr("Root cause cleared")}</dt>
                <dd>{when(i.cleared_at)}</dd>
              </div>
            )}
            {i.resolved_at && !i.notice && (
              <div>
                <dt>{tr("Resolved")}</dt>
                <dd>{when(i.resolved_at)}</dd>
              </div>
            )}
            {i.acked_at && (
              <div>
                <dt>{tr("Acknowledged")}</dt>
                <dd>
                  {i.acked_by ? tr("{when} by {name}", { when: when(i.acked_at), name: i.acked_by }) : when(i.acked_at)}
                </dd>
              </div>
            )}
            {i.device_id && (
              <div>
                <dt>{tr("Device")}</dt>
                <dd>
                  <a className="linklike" href={href({ page: "device", id: i.device_id })}>
                    {tr("open device page")}
                  </a>
                </dd>
              </div>
            )}
          </dl>
          {i.note && <p className="small">{i.note}</p>}
          <h4>{tr("Alerts ({n})", { n: i.alerts.length })}</h4>
          <ul className="plain small">
            {alerts.map((a) => {
              const to = subjectLink(a);
              const summary = noticeText(a.subject, a.summary);
              return (
                <li key={a.id}>
                  <span className={`dot dot-${a.recovered_at ? "up" : a.state === "dropped" ? "gone" : i.warning ? "warn" : "down"}`} />{" "}
                  {to ? (
                    <a className="linklike" href={to}>
                      {summary}
                    </a>
                  ) : (
                    summary
                  )}
                  <span className="muted">
                    {" "}
                    {!(i.warning && a.state === "root") && `· ${ALERT_TEXT[a.state]}`}
                    {!a.topic && <> · {tr("rule {name}", { name: a.rule })}</>}
                    {a.recovered_at && <> · {tr("back {when}", { when: timeAgo(a.recovered_at) })}</>}
                  </span>
                  {a.topic && !toldFor.has(a.id) && (
                    <span className="muted">
                      {" "}
                      · {tr("sent because “{topic}” is on", { topic: a.topic_label ? topicLabel(a.topic_label) : a.topic })}
                      {edits && (
                        <>
                          {" · "}
                          <a className="linklike" href={href({ page: "alerts", tab: "choose", topic: a.topic })}>
                            {tr("change")}
                          </a>
                        </>
                      )}
                    </span>
                  )}
                </li>
              );
            })}
          </ul>
          {i.alerts.length > SHOWN && (
            <button className="linklike small" onClick={() => setAll(!all)}>
              {all ? tr("show fewer") : tr("show all {n}", { n: i.alerts.length })}
            </button>
          )}
        </div>
        <div>
          <h4>{tr("Messages")}</h4>
          {i.notifications.length === 0 && <p className="muted small">{tr("None.")}</p>}
          <ul className="plain small">
            {sent.map((n) => (
              <Message key={n.id} n={n} />
            ))}
          </ul>
          {i.notifications.length > SHOWN && (
            <button className="linklike small" onClick={() => setAllSent(!allSent)}>
              {allSent ? tr("show fewer") : tr("show all {n}", { n: i.notifications.length })}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

const MESSAGE_KIND: Record<NotificationDTO["kind"] | NonNullable<NotificationDTO["again"]>, string> = {
  problem: tr("problem"),
  recovery: tr("recovery"),
  test: tr("test"),
  reminder: tr("reminder"),
  worse: tr("got worse"),
};

function cancellationReason(reason: string): string {
  switch (reason) {
    case "cooldown": return tr("cooldown");
    case "no longer needed": return tr("no longer needed");
    case "cleared before it was sent": return tr("cleared before it was sent");
    default: return reason;
  }
}

function Message({ n }: { n: NotificationDTO }) {
  const what =
    n.state === "sent"
      ? n.sent_at ? tr("sent {when}", { when: when(n.sent_at) }) : tr("sent")
      : n.state === "queued" && n.attempts
        ? tn(n.attempts,
            "not delivered yet after {n} try, next try {when}",
            "not delivered yet after {n} tries, next try {when}",
            { when: dueSoon(n.due_at) },
          )
        : n.state === "queued"
          ? tr("queued, due {when}", { when: dueSoon(n.due_at) })
          : n.state === "failed"
            ? tn(n.attempts, "failed after {n} attempt", "failed after {n} attempts")
            : tr("not sent");
  return (
    <li className="al-msg">
      <div>
        <strong>{MESSAGE_KIND[n.again ?? n.kind] ?? n.again ?? n.kind}</strong> → {n.target} <span className={n.state === "failed" || (n.state === "queued" && n.attempts) ? "bad" : "muted"}>· {what}</span>
        {n.error && <span className="muted"> ({n.state === "cancelled" ? cancellationReason(n.error) : n.error})</span>}
      </div>
      {n.title && (
        <pre className="al-body">
          {n.title}
          {n.body ? "\n" + n.body : ""}
        </pre>
      )}
    </li>
  );
}
