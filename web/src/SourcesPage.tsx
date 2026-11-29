// Sources page (plan §11 screen 7, decision 0015): every collector Rackward
// reads, its last run, and setup: add one (fields from its kind), test it,
// save, edit, turn off, remove. Secrets are sent once and never shown again.
// Sources from config.yaml are listed read-only.
import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  api,
  HttpError,
  type FieldProblem,
  type SourceCategory,
  type SourceGuide,
  type SourceInfo,
  type SourceKind,
  type SourceTestResult,
} from "./api";
import { Icon } from "./Icons";
import { PageBar } from "./Shell";
import { navigate } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

function runText(s: SourceInfo): { text: string; bad: boolean } {
  const r = s.last_run;
  if (!s.enabled) return { text: "off", bad: false };
  if (!r) return { text: "not read yet", bad: false };
  if (!r.ok) return { text: r.error ?? "failed", bad: true };
  const c = r.counts ?? {};
  const n = (k: string, one: string, many: string) => (c[k] === 1 ? `1 ${one}` : `${c[k] ?? 0} ${many}`);
  const parts = [n("devices", "device", "devices")];
  if (c.guests) parts.push(n("guests", "guest", "guests"));
  if (c.neighbors) parts.push(n("neighbors", "neighbor", "neighbors"));
  return { text: `${parts.join(", ")} · ${timeAgo(r.finished)}`, bad: false };
}

interface Draft {
  editing?: string;
  name: string;
  kind: string;
  fields: Record<string, string | boolean>;
  secrets: Record<string, string>;
}

export function SourcesPage({ add, onLoggedOut }: { add?: string; onLoggedOut: () => void }) {
  const [list, setList] = useState<SourceInfo[] | null>(null);
  const [kinds, setKinds] = useState<SourceKind[]>([]);
  const [cats, setCats] = useState<SourceCategory[]>([]);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [err, setErr] = useState("");
  const load = useCallback(() => {
    api
      .sources()
      .then((r) => (setList(r.sources), setKinds(r.kinds), setCats(r.categories), setErr("")))
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(errText(e));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: () => undefined, onCycle: load, onError: () => undefined });

  const kindOf = (k: string) => kinds.find((x) => x.kind === k);
  const blank = (k: SourceKind, taken: string[]): Draft => {
    const fields: Record<string, string | boolean> = {};
    for (const f of k.fields) if (!f.secret && f.default !== undefined) fields[f.name] = f.default;
    let name = k.kind;
    for (let n = 2; taken.includes(name.toLowerCase()); n++) name = `${k.kind}-${n}`;
    return { name, kind: k.kind, fields, secrets: {} };
  };
  const names = (list ?? []).map((s) => s.name.toLowerCase());
  const saved = () => (setDraft(null), load(), navigate({ page: "sources" }, true));
  const cancel = () => (setDraft(null), navigate({ page: "sources" }, true));
  // #/sources/<kind> opens that kind's form; #/sources/<category> shows that group first.
  const addKind = add ? kinds.find((k) => k.kind === add) : undefined;
  const addCat = add && !addKind ? add : undefined;
  useEffect(() => {
    if (addKind && list && (!draft || draft.kind !== addKind.kind) && draft?.editing === undefined)
      setDraft(blank(addKind, names));
  }, [addKind?.kind, list === null]);
  useEffect(() => {
    if (addCat) document.getElementById(`cat-${addCat}`)?.scrollIntoView({ block: "start", behavior: "smooth" });
  }, [addCat, cats.length]);
  const pick = (k: SourceKind) => navigate({ page: "sources", add: k.kind });

  return (
    <div className="page">
      <PageBar stream={stream} current="sources" />
      <main className="page-body">
        <header className="dev-head">
          <h1>Sources</h1>
          <span className="muted">where Rackward reads your network from · read-only access is enough</span>
        </header>
        {err && <p className="error">{err}</p>}
        {draft && kindOf(draft.kind) && (
          <SourceForm draft={draft} kind={kindOf(draft.kind)!} onCancel={cancel} onSaved={saved} />
        )}
        <section className="card">
          <h3>Your sources</h3>
          {list && list.length === 0 && (
            <p className="muted">
              None yet. Pick one below: start with your network (router, switches, Wi-Fi), then your servers and NAS. Each
              one has a step-by-step guide, and the map fills in on the first scan after you save.
            </p>
          )}
          {list && list.length > 0 && (
            <table className="tbl">
              <thead>
                <tr>
                  <th>Source</th>
                  <th>Address</th>
                  <th>Last read</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {list.map((s) => {
                  const r = runText(s);
                  return (
                    <tr key={s.name}>
                      <td>
                        <strong>{s.name}</strong> <span className="badge">{kindOf(s.kind)?.label ?? s.kind}</span>
                        {s.from === "config" && <span className="badge">config.yaml</span>}
                        {!s.enabled && <span className="badge badge-warn">off</span>}
                        {s.secret_error && <div className="small bad">{s.secret_error}</div>}
                      </td>
                      <td className="mono small">{String(s.fields.url ?? s.fields.target ?? "")}</td>
                      <td className={`small ${r.bad ? "bad" : ""}`}>{r.text}</td>
                      <td className="ms-actions">
                        {s.from === "ui" && (
                          <>
                            <button
                              onClick={() =>
                                setDraft({
                                  editing: s.name,
                                  name: s.name,
                                  kind: s.kind,
                                  fields: Object.fromEntries(Object.entries(s.fields).map(([k, v]) => [k, typeof v === "number" ? String(v) : v])),
                                  secrets: {},
                                })
                              }
                            >
                              Edit
                            </button>
                            <button
                              onClick={() =>
                                api
                                  .editSource(s.name, { enabled: !s.enabled })
                                  .then(load)
                                  .catch((e) => setErr(errText(e)))
                              }
                            >
                              {s.enabled ? "Turn off" : "Turn on"}
                            </button>
                            <button
                              onClick={() => {
                                if (!window.confirm(`Remove ${s.name}? Devices only it reported are marked gone after two scans.`)) return;
                                api
                                  .removeSource(s.name)
                                  .then(load)
                                  .catch((e) => setErr(errText(e)));
                              }}
                            >
                              Remove
                            </button>
                          </>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
          <p className="muted small">
            Passwords, tokens and keys are stored encrypted (with <code>secret.key</code> next to the database: back it up with
            the database) and never shown again. A change applies on the next scan, which starts right away.
          </p>
        </section>
        {kinds.length > 0 && (
          <section className="card">
            <h3>Add a source</h3>
            <p className="muted small">
              Rackward discovers everything else from these: VMs and containers from your servers, web apps (Services, Home,
              Media) from those, and cables from your switches. Add them in this order.
            </p>
            {(cats.length ? cats : [{ id: "", label: "", help: "" }]).map((c, i) => {
              const ks = kinds.filter((k) => !c.id || k.category === c.id);
              if (ks.length === 0) return null;
              const have = (list ?? []).filter((s) => kindOf(s.kind)?.category === c.id).length;
              return (
                <div key={c.id} id={`cat-${c.id}`} className={`sp-cat ${addCat === c.id ? "sp-cat-hl" : ""}`}>
                  {c.label && (
                    <h4>
                      <span className="sp-step">{i + 1}</span> {c.label}
                      {have > 0 && <span className="badge">{have} added</span>}
                    </h4>
                  )}
                  {c.help && <p className="muted small">{c.help}</p>}
                  <div className="sp-kinds">
                    {ks.map((k) => (
                      <button key={k.kind} className="sp-kind" onClick={() => pick(k)} aria-pressed={draft?.kind === k.kind && !draft.editing}>
                        <strong>{k.label}</strong>
                        <span className="muted small">{k.adds}</span>
                      </button>
                    ))}
                  </div>
                </div>
              );
            })}
            <p className="muted small">
              Not listed? A switch or router that speaks SNMP works as an <em>SNMP device</em>. A dumb switch can be added
              by hand on the map (Add → Device).
            </p>
          </section>
        )}
      </main>
    </div>
  );
}

function SourceForm({ draft, kind, onCancel, onSaved }: { draft: Draft; kind: SourceKind; onCancel: () => void; onSaved: () => void }) {
  const [d, setD] = useState(draft);
  const [test, setTest] = useState<SourceTestResult | null>(null);
  const [problems, setProblems] = useState<FieldProblem[]>([]);
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  useEffect(() => (setD(draft), setTest(null), setProblems([]), setErr("")), [draft]);
  useEffect(() => {
    document.querySelector(".sp-setup")?.scrollIntoView({ block: "start", behavior: "smooth" });
  }, [draft]);
  const editing = d.editing !== undefined;

  const input = () => {
    const secrets: Record<string, string> = {};
    for (const [k, v] of Object.entries(d.secrets)) if (v !== "") secrets[k] = v;
    const fields: Record<string, string | boolean> = {};
    for (const f of kind.fields) {
      if (f.secret) continue;
      const v = d.fields[f.name];
      if (v !== undefined && v !== "" && v !== false) fields[f.name] = v;
    }
    return { name: d.name.trim(), kind: d.kind, fields, secrets };
  };
  const problemFor = (name: string) => problems.find((p) => p.field === name)?.message;
  const runTest = async () => {
    setBusy("test");
    setErr("");
    setProblems([]);
    try {
      const r = await api.testSource(input());
      setTest(r);
      setProblems(r.problems ?? []);
    } catch (e) {
      setErr(errText(e));
    } finally {
      setBusy("");
    }
  };
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy("save");
    setErr("");
    setProblems([]);
    try {
      if (editing) await api.editSource(d.editing!, input());
      else await api.addSource(input());
      onSaved();
    } catch (x) {
      setErr(errText(x));
    } finally {
      setBusy("");
    }
  };

  return (
    <section className="card sp-setup" aria-label={editing ? `Edit ${d.editing}` : `Add ${kind.label}`}>
    <form className="ms-form sp-form" onSubmit={save}>
      <h3>{editing ? `Edit ${d.editing}` : `Add ${kind.label}`}</h3>
      <p className="muted small">{kind.help}</p>
      <div className="ms-grid">
        <label className="ms-wide">
          Name
          <input value={d.name} disabled={editing} onChange={(e) => setD({ ...d, name: e.target.value })} required />
          {problemFor("name") && <span className="small bad">{problemFor("name")}</span>}
        </label>
        {kind.fields.map((f) => {
          const id = `f-${f.name}`;
          if (f.type === "bool") {
            return (
              <label key={f.name} className="small ms-wide" htmlFor={id}>
                <input
                  id={id}
                  type="checkbox"
                  checked={d.fields[f.name] === true}
                  onChange={(e) => setD({ ...d, fields: { ...d.fields, [f.name]: e.target.checked } })}
                />{" "}
                {f.label}
                {f.help && <span className="muted"> · {f.help}</span>}
              </label>
            );
          }
          const wide = f.name === "url" || f.name === "target" || f.secret;
          return (
            <label key={f.name} className={wide ? "ms-wide" : ""} htmlFor={id}>
              {f.label}
              {f.required && (!f.secret || !editing) ? " *" : ""}
              {f.type === "select" ? (
                <select
                  id={id}
                  value={String(d.fields[f.name] ?? f.default ?? "")}
                  onChange={(e) => setD({ ...d, fields: { ...d.fields, [f.name]: e.target.value } })}
                >
                  {f.options?.map((o) => (
                    <option key={o} value={o}>
                      {o || "(none)"}
                    </option>
                  ))}
                </select>
              ) : f.secret ? (
                <input
                  id={id}
                  type="password"
                  autoComplete="off"
                  value={d.secrets[f.name] ?? ""}
                  placeholder={editing ? "leave empty to keep the current one" : ""}
                  onChange={(e) => setD({ ...d, secrets: { ...d.secrets, [f.name]: e.target.value } })}
                />
              ) : (
                <input
                  id={id}
                  inputMode={f.type === "number" ? "numeric" : undefined}
                  value={String(d.fields[f.name] ?? "")}
                  placeholder={f.placeholder ?? (f.type === "number" && f.default !== undefined ? String(f.default) : undefined)}
                  onChange={(e) => setD({ ...d, fields: { ...d.fields, [f.name]: e.target.value } })}
                />
              )}
              {f.help && <span className="muted small">{f.help}</span>}
              {problemFor(f.name) && <span className="small bad">{problemFor(f.name)}</span>}
            </label>
          );
        })}
      </div>
      {problems.some((p) => p.field === "") && (
        <p className="bad small">{problems.filter((p) => p.field === "").map((p) => p.message).join("; ")}</p>
      )}
      {test && test.ok && (
        <p className="ok" role="status">
          Read it in {(test.took_ms / 1000).toFixed(1)} s:{" "}
          {Object.entries(test.counts ?? {})
            .filter(([, n]) => n > 0)
            .map(([k, n]) => `${n} ${k.replace("_", " ")}`)
            .join(", ") || "nothing reported"}
          .
          {test.warnings && test.warnings.length > 0 && <span className="muted"> {test.warnings.length} warnings.</span>}
        </p>
      )}
      {test && !test.ok && (
        <p className="bad" role="status">
          Didn't work: {test.error}
        </p>
      )}
      {err && <p className="error">{err}</p>}
      <div className="svc-actions">
        <button type="button" onClick={runTest} disabled={busy !== ""}>
          {busy === "test" ? "Reading…" : "Test"}
        </button>
        <button type="submit" className="primary" disabled={busy !== ""}>
          {busy === "save" ? "Saving…" : "Save"}
        </button>
        <button type="button" onClick={onCancel}>
          Cancel
        </button>
      </div>
      {test && !test.ok && kind.guide?.tips && kind.guide.tips.length > 0 && (
        <p className="muted small">Common causes are listed under “If it doesn't work” in the guide.</p>
      )}
    </form>
    {kind.guide && <GuidePanel kind={kind} guide={kind.guide} />}
    </section>
  );
}

function Copy({ text }: { text: string }) {
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      className="ghost sp-copy"
      onClick={() =>
        navigator.clipboard
          ?.writeText(text)
          .then(() => (setDone(true), window.setTimeout(() => setDone(false), 1500)))
          .catch(() => undefined)
      }
      title="Copy"
      aria-label="Copy to the clipboard"
    >
      <Icon name={done ? "check" : "copy"} size={14} />
    </button>
  );
}

/** The step-by-step guide beside the form (decision 0027). */
function GuidePanel({ kind, guide }: { kind: SourceKind; guide: SourceGuide }) {
  return (
    <aside className="sp-guide" aria-label={`How to set up ${kind.label}`}>
      <h4>
        <Icon name="book" size={16} /> How to set up {kind.label}
      </h4>
      {kind.adds && <p className="small">{kind.adds}</p>}
      <h5>You need</h5>
      <ul className="small">
        {guide.needs.map((n) => (
          <li key={n}>{n}</li>
        ))}
      </ul>
      <h5>Steps</h5>
      <ol className="sp-steps small">
        {guide.steps.map((st, i) => (
          <li key={i}>
            {st.text}
            {st.code && (
              <div className="sp-code">
                <pre>{st.code}</pre>
                <Copy text={st.code} />
              </div>
            )}
          </li>
        ))}
      </ol>
      {guide.check && (
        <>
          <h5>Read-only?</h5>
          <p className="small">{guide.check}</p>
        </>
      )}
      {guide.tips && guide.tips.length > 0 && (
        <>
          <h5>If it doesn't work</h5>
          <ul className="small">
            {guide.tips.map((t) => (
              <li key={t}>{t}</li>
            ))}
          </ul>
        </>
      )}
      <p className="muted small">
        Full version, with commands to check the access: <code>docs/setup-guide.md</code> {guide.doc}.
      </p>
    </aside>
  );
}
