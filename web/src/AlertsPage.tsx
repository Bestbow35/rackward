// Alerts page (plan §11 screen 6): open incidents, history (one row per root
// cause, with what joined it and what was sent), notification targets with a
// test button, and the rules from the config. Refetches on every live message.
import { useCallback, useEffect, useRef, useState } from "react";
import { api, HttpError, type AlertDTO, type AlertList, type AlertRuleDTO, type IncidentDTO, type NotificationDTO } from "./api";
import { KIND_TEXT, RuleForm, RulePresets, TargetPicker } from "./AlertSetup";
import { fixes, type Known } from "./fix";
import { FixSteps, ONLY_SHOWN } from "./HowToFix";
import { Icon } from "./Icons";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, href, navigate } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

function fmtDur(s: number): string {
  if (s < 60) return `${Math.round(s)} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  if (s < 86400) return `${(s / 3600).toFixed(s < 36000 ? 1 : 0)} h`;
  return `${(s / 86400).toFixed(1)} d`;
}

function between(a: string, b?: string): string {
  const end = b ? new Date(b).getTime() : Date.now();
  return fmtDur((end - new Date(a).getTime()) / 1000);
}

function when(iso: string): string {
  return new Date(iso).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

const STATE_TEXT: Record<IncidentDTO["state"], string> = {
  open: "down",
  recovering: "recovering",
  resolved: "resolved",
};

function stateDot(in_: IncidentDTO): string {
  if (in_.notice) return "gone";
  return in_.state === "open" ? "down" : in_.state === "recovering" ? "warn" : "up";
}

const ALERT_TEXT: Record<AlertDTO["state"], string> = {
  pending: "waiting for a fresh look",
  root: "root cause",
  suppressed: "suppressed (caused by the root)",
  dropped: "cleared before it was sent",
};

function sentText(in_: IncidentDTO): string {
  const sent = in_.notifications.filter((n) => n.state === "sent");
  const queued = in_.notifications.filter((n) => n.state === "queued");
  const failed = in_.notifications.filter((n) => n.state === "failed");
  const parts: string[] = [];
  if (sent.length) parts.push(`${sent.length} sent`);
  if (queued.length) parts.push(`${queued.length} queued`);
  if (failed.length) parts.push(`${failed.length} failed`);
  return parts.join(" · ") || "none";
}

export function AlertsPage({ open, onLoggedOut }: { open?: number; onLoggedOut: () => void }) {
  const [list, setList] = useState<AlertList | null>(null);
  const [err, setErr] = useState("");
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
  const live = incidents.filter((i) => i.state !== "resolved");
  const toggle = (id: number) => (open === id ? closeTo({ page: "alerts" }) : navigate({ page: "alerts", id }));

  return (
    <div className="page">
      <PageBar stream={stream} current="alerts" />
      <main className="page-body">
        <PageHeader
          title="Alerts"
          sub={
            list && (
              <>
                {list.open > 0 ? <span className="bad">{list.open} open</span> : "nothing open"}
                {" · "}one message per root cause
              </>
            )
          }
        />
        {err && <p className="error">{err}</p>}

        {list && <HowItWorks list={list} open={!configured(list)} />}
        {list && !configured(list) && <SetupCard list={list} onChanged={load} />}

        {live.length > 0 && (
          <section className="card">
            <h3>Open</h3>
            <ul className="plain al-open">
              {live.map((i) => (
                <li key={i.id}>
                  <button className="linklike" onClick={() => toggle(i.id)}>
                    <span className={`dot dot-${stateDot(i)}`} /> <strong>{i.title}</strong>
                  </button>
                  <span className="muted">
                    {" "}
                    {i.state === "recovering" ? "root cause cleared, waiting for the rest" : `for ${between(i.opened_at)}`}
                    {i.suppressed > 0 && ` · ${i.suppressed} more alerts folded into it`}
                  </span>
                  {fixable(i, known) && (
                    <button className="al-fix-btn" onClick={() => navigate({ page: "alerts", id: i.id })}>
                      How to fix
                    </button>
                  )}
                  {i.cause && <div className="small">{i.cause}</div>}
                </li>
              ))}
            </ul>
          </section>
        )}

        <section className="card">
          <h3>History</h3>
          {list && incidents.length === 0 && <p className="muted">No alerts yet.</p>}
          {incidents.length > 0 && (
            <table className="tbl">
              <thead>
                <tr>
                  <th>State</th>
                  <th>Opened</th>
                  <th>Root cause</th>
                  <th className="num">Duration</th>
                  <th className="num">Alerts</th>
                  <th>Messages</th>
                </tr>
              </thead>
              <tbody>
                {incidents.map((i) => (
                  <IncidentRow key={i.id} i={i} known={known} open={open === i.id} onToggle={() => toggle(i.id)} />
                ))}
              </tbody>
            </table>
          )}
          {open !== undefined && list && !incidents.some((i) => i.id === open) && <IncidentPanel id={open} known={known} onError={fail} />}
        </section>

        {list && configured(list) && (
          <div className="dev-cols">
            <Rules list={list} onChanged={load} />
            <Targets list={list} onSent={load} />
          </div>
        )}
      </main>
    </div>
  );
}

/** Alerts work once there's somewhere to send them and something to send. */
function configured(l: AlertList): boolean {
  return l.targets.length > 0 && l.rules.length > 0;
}

function HowItWorks({ list, open }: { list: AlertList; open: boolean }) {
  return (
    <details className="card al-how" open={open}>
      <summary>
        <strong>How alerts work</strong>
      </summary>
      <ul className="small">
        <li>
          <strong>One message per real problem.</strong> When a server goes down you get one message saying so, not one
          per VM and app on it. Rackward works out the root cause from the map: app → its VM → the host → its cable →
          the switch.
        </li>
        <li>
          <strong>No false alarms from a blip.</strong> Before sending, it takes a fresh look (a new scan and re-checks)
          and waits {fmtDur(list.group_wait_s)} so related problems join the same message. Expect a message 2–3 minutes
          after something stops. If it's back by then, nothing is sent.
        </li>
        <li>
          <strong>A message when it's fixed.</strong> Once everything it took down is back (or after{" "}
          {fmtDur(list.recovery_wait_s)}), you get a recovery message.
        </li>
        <li>
          <strong>Targets</strong> are where messages go (your phone, a chat, email). <strong>Rules</strong> say what to
          send there.
        </li>
      </ul>
    </details>
  );
}

/** First-time setup: 1. where messages go, 2. what to be told about. */
function SetupCard({ list, onChanged }: { list: AlertList; onChanged: () => void }) {
  const hasTarget = list.targets.length > 0;
  return (
    <section className="card al-setup">
      <h3>Set up alerts in two steps</h3>
      <ol className="gs-steps plain">
        <li className={`gs-step ${hasTarget ? "gs-done" : "gs-current"}`}>
          <span className="gs-num" aria-hidden="true">
            {hasTarget ? <Icon name="check" size={16} /> : 1}
          </span>
          <div className="gs-body">
            <h3>Where should alerts go?</h3>
            {hasTarget ? (
              <p className="small">
                Sending to {list.targets.map((t) => `${t.name} (${t.service})`).join(", ")}. Add more under Targets later.
              </p>
            ) : (
              <TargetPicker taken={[]} onSaved={onChanged} />
            )}
          </div>
        </li>
        <li className={`gs-step ${hasTarget ? "gs-current" : ""}`}>
          <span className="gs-num" aria-hidden="true">
            2
          </span>
          <div className="gs-body">
            <h3>What do you want to hear about?</h3>
            {hasTarget ? (
              list.rules_editable === false ? (
                <p className="muted small">Rules are set in config.yaml on this server (alerts.rules).</p>
              ) : (
                <RulePresets targets={list.targets} existing={list.rules} onSaved={onChanged} />
              )
            ) : (
              <p className="muted small">After step 1: tick what you want a message about (services down, devices offline, disk trouble…).</p>
            )}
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
  const [edit, setEdit] = useState<AlertRuleDTO | "new" | "presets" | null>(null);
  const [err, setErr] = useState("");
  const done = () => (setEdit(null), onChanged());
  const remove = async (r: AlertRuleDTO) => {
    if (!window.confirm(`Remove the rule ${r.name}? Its kind of problem is no longer sent.`)) return;
    try {
      await api.removeRule(r.name);
      onChanged();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };
  return (
    <section className="card">
      <h3>Rules · what gets sent</h3>
      {err && <p className="error">{err}</p>}
      <ul className="plain al-rules">
        {list.rules.map((r) => (
          <li key={r.name} className="al-target">
            <span>
              <strong>{r.name}</strong>
              {r.immediate && (
                <span className="badge badge-warn" title="Sent as soon as it happens: no fresh look, no group wait">
                  urgent
                </span>
              )}
              {r.from === "config" && <span className="badge">config.yaml</span>}
              <div className="small">When {ruleWhat(r)}</div>
              <div className="muted small">
                {[...(r.device ?? []).map((d) => `device ${d}`), ...(r.service ?? []).map((x) => `service ${x}`)].join(", ") ||
                  "everything"}
                {" → "}
                {r.notify.join(", ")}
                {" · cooldown "}
                {r.cooldown_s ? fmtDur(r.cooldown_s) : "none"}
              </div>
            </span>
            {r.from !== "config" && list.rules_editable && (
              <span className="ms-actions">
                <button onClick={() => setEdit(r)}>Edit</button>
                <button onClick={() => remove(r)}>Remove</button>
              </span>
            )}
          </li>
        ))}
      </ul>
      {list.rules_editable && !edit && (
        <p className="svc-actions">
          <button onClick={() => setEdit("presets")}>Choose what to hear about</button>
          <button onClick={() => setEdit("new")}>Add a custom rule</button>
        </p>
      )}
      {edit === "presets" && (
        <div className="card">
          <RulePresets targets={list.targets} existing={list.rules} onSaved={done} />
          <button className="linklike small" onClick={() => setEdit(null)}>
            cancel
          </button>
        </div>
      )}
      {edit && edit !== "presets" && (
        <RuleForm
          rule={edit === "new" ? undefined : edit}
          targets={list.targets}
          taken={list.rules.map((r) => r.name)}
          onSaved={done}
          onStored={onChanged}
          onCancel={() => setEdit(null)}
        />
      )}
      {!list.rules_editable && <p className="muted small">Rules are set in config.yaml on this server.</p>}
    </section>
  );
}

function Targets({ list, onSent }: { list: AlertList; onSent: () => void }) {
  const [busy, setBusy] = useState("");
  const [result, setResult] = useState<Record<string, string>>({});
  const [form, setForm] = useState<{ replace?: string } | null>(null);
  const remove = async (name: string) => {
    if (!window.confirm(`Remove target ${name}? Nothing is sent there any more.`)) return;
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
      setResult((m) => ({ ...m, [name]: r.ok ? "sent" : r.error ?? "failed" }));
    } catch (e) {
      setResult((m) => ({ ...m, [name]: e instanceof Error ? e.message : String(e) }));
    } finally {
      setBusy("");
      onSent();
    }
  };
  return (
    <section className="card">
      <h3>Targets · where it goes</h3>
      {list.targets.length === 0 && <p className="muted small">None yet.</p>}
      <ul className="plain">
        {list.targets.map((t) => (
          <li key={t.name} className="al-target">
            <span>
              <strong>{t.name}</strong> <span className="badge">{t.service}</span>
              {t.from === "config" && <span className="badge">config.yaml</span>}
              <div className="muted small">{t.rules.length ? `rules: ${t.rules.join(", ")}` : "no rule sends here yet"}</div>
              {result[t.name] && (
                <div className={`small ${result[t.name] === "sent" ? "ok" : "bad"}`} role="status">
                  {result[t.name] === "sent" ? "Test message sent." : result[t.name]}
                </div>
              )}
            </span>
            <span className="ms-actions">
              <button onClick={() => test(t.name)} disabled={busy !== ""}>
                {busy === t.name ? "Sending…" : "Send test"}
              </button>
              {t.from === "ui" && (
                <>
                  <button onClick={() => setForm({ replace: t.name })}>Change</button>
                  <button onClick={() => remove(t.name)}>Remove</button>
                </>
              )}
            </span>
          </li>
        ))}
      </ul>
      {!form && (
        <p>
          <button onClick={() => setForm({})}>Add a target</button>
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
          <h4>Recent tests</h4>
          <ul className="plain small">
            {list.tests.map((n) => (
              <li key={n.id}>
                {n.target}: <span className={n.state === "sent" ? "ok" : "bad"}>{n.state === "sent" ? "sent" : n.error}</span>{" "}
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
      <h4>How to fix it</h4>
      {(all ? list : list.slice(0, FIXES)).map((f) => (
        <div className="al-fix-one" key={f.key}>
          {(list.length > 1 || f.more.length > 0) && (
            <p className="small">
              {f.about}
              {f.more.length > 0 && (
                <span className="muted" title={f.more.join("\n")}>
                  {" "}
                  and {f.more.length} more like it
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
          {all ? "show fewer" : `show all ${list.length}`}
        </button>
      )}
      {steps && <p className="muted small">{ONLY_SHOWN}</p>}
    </section>
  );
}

function IncidentRow({ i, known, open, onToggle }: { i: IncidentDTO; known: Known; open: boolean; onToggle: () => void }) {
  // Opened from the list above or from a message: bring it into view.
  const row = useRef<HTMLTableRowElement>(null);
  useEffect(() => {
    const r = open ? row.current?.getBoundingClientRect() : undefined;
    if (r && (r.top < 0 || r.bottom > window.innerHeight * 0.7)) row.current?.scrollIntoView({ block: "start" });
  }, [open]);
  return (
    <>
      <tr ref={row} className={`clickable ${open ? "row-sel" : ""} ${i.state === "open" ? "row-down" : ""}`} onClick={onToggle}>
        <td>
          <span className={`dot dot-${stateDot(i)}`} /> {i.notice ? "notice" : STATE_TEXT[i.state]}
        </td>
        <td className="small">
          {when(i.opened_at)}
          <div className="muted">{timeAgo(i.opened_at)}</div>
        </td>
        <td>
          {i.title}
          {!open && fixable(i, known) && (
            // The row opens it; the button says what is in there.
            <button className="al-fix-btn">How to fix</button>
          )}
          {i.cause && <div className="muted small">{i.cause}</div>}
        </td>
        <td className="num">{i.notice ? "—" : between(i.opened_at, i.cleared_at ?? i.resolved_at)}</td>
        <td className="num">
          {i.alerts.length}
          {i.suppressed > 0 && <div className="muted small">{i.suppressed} suppressed</div>}
        </td>
        <td className="small">{sentText(i)}</td>
      </tr>
      {open && (
        <tr className="row-detail">
          <td colSpan={6}>
            <IncidentDetail i={i} known={known} />
          </td>
        </tr>
      )}
    </>
  );
}

function IncidentPanel({ id, known, onError }: { id: number; known: Known; onError: (e: unknown) => void }) {
  const [i, setI] = useState<IncidentDTO | null>(null);
  useEffect(() => {
    api.incident(id).then(setI).catch(onError);
  }, [id, onError]);
  return i ? <IncidentDetail i={i} known={known} /> : <p className="muted">Loading…</p>;
}

function subjectLink(a: AlertDTO): string | undefined {
  if (a.subject.startsWith("service:")) return href({ page: "services", id: Number(a.subject.slice(8)) });
  if (a.subject.startsWith("device:")) return href({ page: "device", id: a.subject.slice(7) });
  return undefined;
}

const SHOWN = 10;

function IncidentDetail({ i, known }: { i: IncidentDTO; known: Known }) {
  const [all, setAll] = useState(false);
  const alerts = all ? i.alerts : i.alerts.slice(0, SHOWN);
  return (
    <div className="svc-panel">
      <HowToFixAlert i={i} known={known} />
      <div className="svc-panel-cols">
        <div>
          <dl className="facts">
            <div>
              <dt>Opened</dt>
              <dd>{when(i.opened_at)}</dd>
            </div>
            {i.cleared_at && (
              <div>
                <dt>Root cause cleared</dt>
                <dd>{when(i.cleared_at)}</dd>
              </div>
            )}
            {i.resolved_at && !i.notice && (
              <div>
                <dt>Resolved</dt>
                <dd>{when(i.resolved_at)}</dd>
              </div>
            )}
            {i.device_id && (
              <div>
                <dt>Device</dt>
                <dd>
                  <a className="linklike" href={href({ page: "device", id: i.device_id })}>
                    open device page
                  </a>
                </dd>
              </div>
            )}
          </dl>
          {i.note && <p className="small">{i.note}</p>}
          <h4>Alerts ({i.alerts.length})</h4>
          <ul className="plain small">
            {alerts.map((a) => {
              const to = subjectLink(a);
              return (
                <li key={a.id}>
                  <span className={`dot dot-${a.recovered_at ? "up" : a.state === "dropped" ? "gone" : "down"}`} />{" "}
                  {to ? (
                    <a className="linklike" href={to}>
                      {a.summary}
                    </a>
                  ) : (
                    a.summary
                  )}
                  <span className="muted">
                    {" "}
                    · {a.kind} · {ALERT_TEXT[a.state]} · rule {a.rule}
                    {a.recovered_at && ` · back ${timeAgo(a.recovered_at)}`}
                  </span>
                </li>
              );
            })}
          </ul>
          {i.alerts.length > SHOWN && (
            <button className="linklike small" onClick={() => setAll(!all)}>
              {all ? "show fewer" : `show all ${i.alerts.length}`}
            </button>
          )}
        </div>
        <div>
          <h4>Messages</h4>
          {i.notifications.length === 0 && <p className="muted small">None.</p>}
          <ul className="plain small">
            {i.notifications.map((n) => (
              <Message key={n.id} n={n} />
            ))}
          </ul>
        </div>
      </div>
    </div>
  );
}

function Message({ n }: { n: NotificationDTO }) {
  const what =
    n.state === "sent"
      ? `sent ${n.sent_at ? when(n.sent_at) : ""}`
      : n.state === "queued"
        ? `queued, due ${timeAgo(n.due_at).replace(" ago", "") === "just now" ? "now" : when(n.due_at)}`
        : n.state === "failed"
          ? `failed after ${n.attempts} attempts`
          : "not sent";
  return (
    <li className="al-msg">
      <div>
        <strong>{n.kind}</strong> → {n.target} <span className={n.state === "failed" ? "bad" : "muted"}>· {what}</span>
        {n.error && <span className="muted"> ({n.error})</span>}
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
