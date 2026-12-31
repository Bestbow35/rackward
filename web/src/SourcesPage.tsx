// Sources page (plan §11 screen 7, decision 0015): every collector Rackward
// reads, its last run, and setup: add one (fields from its kind), test it,
// save, edit, turn off, remove. Secrets are sent once and never shown again.
// Sources from config.yaml are listed read-only.
import { Fragment, useCallback, useEffect, useRef, useState, type Dispatch, type FormEvent, type SetStateAction } from "react";
import {
  api,
  HttpError,
  type CertificateCheck,
  type FieldProblem,
  type SourceCategory,
  type SourceGuide,
  type SourceInfo,
  type SourceKind,
  type SourceTestResult,
} from "./api";
import { CodeBlock } from "./CopyButton";
import { Icon, type IconName } from "./Icons";
import { iconVars } from "./mediaIcons";
import { DraftNote, useDraft } from "./autosave";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, navigate } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

type Tone = "up" | "down" | "off" | "wait";

/** How a source is doing, for its card. */
function runOf(s: SourceInfo): { tone: Tone; text: string } {
  const r = s.last_run;
  if (!s.enabled) return { tone: "off", text: "Turned off" };
  if (!r) return { tone: "wait", text: "Not read yet" };
  if (!r.ok) return { tone: "down", text: r.error ?? "Failed" };
  const c = r.counts ?? {};
  const parts = (
    [
      ["devices", "device", "devices"],
      ["guests", "guest", "guests"],
      ["neighbors", "neighbor", "neighbors"],
    ] as const
  )
    .filter(([k]) => c[k])
    .map(([k, one, many]) => `${c[k]} ${c[k] === 1 ? one : many}`);
  return { tone: "up", text: [...parts, timeAgo(r.finished)].join(" · ") };
}

/** Kinds that are no single product get a drawn icon. */
const drawn: Record<string, IconName> = {
  snmp: "cable", kea: "ip", telltaledns: "ip", smartplug: "power", redfish: "rack", ilo: "rack", msa: "disks", storwize: "disks", backup_status: "backup",
};

function KindLogo({ kind }: { kind?: SourceKind }) {
  return (
    <span className={`src-logo ${kind?.icon ? "has-icon" : ""}`} aria-hidden="true">
      {kind?.icon ? (
        <span className="tile-icon tile-icon-themed" style={iconVars({ icon: kind.icon, dark: kind.icon_dark })} />
      ) : (
        <Icon name={drawn[kind?.kind ?? ""] ?? "sources"} />
      )}
    </span>
  );
}

interface Draft {
  editing?: string;
  name: string;
  kind: string;
  fields: Record<string, string | boolean>;
  secrets: Record<string, string>;
}

export function SourcesPage({ add, url, demo, onLoggedOut }: {
  add?: string;
  /** The address to fill in add's form: a Home card's (decision 0079). */
  url?: string;
  demo: boolean;
  onLoggedOut: () => void;
}) {
  const [list, setList] = useState<SourceInfo[] | null>(null);
  const [kinds, setKinds] = useState<SourceKind[]>([]);
  const [cats, setCats] = useState<SourceCategory[]>([]);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [err, setErr] = useState("");
  const [find, setFind] = useState("");
  const load = useCallback(() => {
    if (demo) return;
    api
      .sources()
      .then((r) => (setList(r.sources), setKinds(r.kinds), setCats(r.categories), setErr("")))
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(errText(e));
      });
  }, [onLoggedOut, demo]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: () => undefined, onCycle: load, onError: () => undefined });

  const kindOf = (k: string) => kinds.find((x) => x.kind === k);
  const blank = (k: SourceKind, taken: string[], at?: string): Draft => {
    const fields: Record<string, string | boolean> = {};
    for (const f of k.fields) if (!f.secret && f.default !== undefined) fields[f.name] = f.default;
    if (at && k.fields.some((f) => f.name === "url")) fields.url = at;
    let name = k.kind;
    for (let n = 2; taken.includes(name.toLowerCase()); n++) name = `${k.kind}-${n}`;
    return { name, kind: k.kind, fields, secrets: {} };
  };
  const names = (list ?? []).map((s) => s.name.toLowerCase());
  const saved = () => (setDraft(null), load(), closeTo({ page: "sources" }));
  const cancel = () => (setDraft(null), closeTo({ page: "sources" }));
  // #/sources/<kind> opens that kind's form; #/sources/<category> shows that group first.
  const addKind = add ? kinds.find((k) => k.kind === add) : undefined;
  const addCat = add && !addKind ? add : undefined;
  useEffect(() => {
    if (addKind && list && (!draft || draft.kind !== addKind.kind) && draft?.editing === undefined)
      setDraft(blank(addKind, names, url));
    else if (!addKind) setDraft((d) => (d && d.editing === undefined ? null : d)); // back to the list
  }, [addKind?.kind, list === null]);
  useEffect(() => {
    if (addCat) document.getElementById(`cat-${addCat}`)?.scrollIntoView({ block: "start", behavior: "smooth" });
  }, [addCat, cats.length]);
  const pick = (k: SourceKind) => navigate({ page: "sources", add: k.kind });

  const edit = (s: SourceInfo) =>
    setDraft({
      editing: s.name,
      name: s.name,
      kind: s.kind,
      fields: Object.fromEntries(Object.entries(s.fields).map(([k, v]) => [k, typeof v === "number" ? String(v) : v])),
      secrets: {},
    });
  const failed = (e: unknown) => setErr(errText(e));
  const turn = (s: SourceInfo) => void api.editSource(s.name, { enabled: !s.enabled }).then(load).catch(failed);
  const remove = (s: SourceInfo) => {
    if (!window.confirm(`Remove ${s.name}? Devices only it reported are marked gone after two scans.`)) return;
    void api.removeSource(s.name).then(load).catch(failed);
  };

  // What needs a look first, then in the order they are set up, the ones turned off last.
  const place = (s: SourceInfo) => {
    const tone = runOf(s).tone;
    const at = cats.findIndex((c) => c.id === kindOf(s.kind)?.category);
    return (tone === "down" || s.secret_error ? 0 : tone === "off" ? 200 : 100) + (at < 0 ? 99 : at);
  };
  const shown = [...(list ?? [])].sort((a, b) => place(a) - place(b));
  const bad = shown.filter((s) => runOf(s).tone === "down").length;
  const off = shown.filter((s) => !s.enabled).length;
  const q = find.trim().toLowerCase();
  const found = (k: SourceKind) => !q || `${k.label} ${k.kind} ${k.short} ${k.adds}`.toLowerCase().includes(q);
  const form = draft && kindOf(draft.kind);

  return (
    <div className="page">
      <PageBar stream={stream} current="sources" />
      <main className="page-body">
        <PageHeader
          title="Sources"
          sub={
            shown.length > 0 ? (
              <>
                {shown.length} {shown.length === 1 ? "source" : "sources"}
                {bad > 0 && (
                  <>
                    {" · "}
                    <b className="bad">{bad} not answering</b>
                  </>
                )}
                {off > 0 && ` · ${off} turned off`}
              </>
            ) : (
              "Where Rackward reads your network from. Read-only access is enough."
            )
          }
        />
        {err && <p className="error">{err}</p>}
        {demo && (
          <section className="card">
            <h3>This is the demo lab</h3>
            <p className="muted">
              Its sources are built in, so there's nothing to set up, and nothing on your network is contacted. To add your own,
              run <code>rackward serve</code> without <code>--demo</code>.
            </p>
          </section>
        )}
        {form && <SourceForm draft={draft} kind={form} onCancel={cancel} onSaved={saved} />}
        {!demo && (
          <section className="card">
            <h3>Your sources</h3>
            {list && list.length === 0 && (
              <p className="muted">
                None yet. Pick one below: start with your network (router, switches, Wi-Fi), then your servers and NAS. Each
                one has a step-by-step guide, and the map fills in on the first scan after you save.
              </p>
            )}
            {shown.length > 0 && (
              <ul className="src-list">
                {shown.map((s) => {
                  const kind = kindOf(s.kind);
                  const r = runOf(s);
                  return (
                    <li key={s.name} className={`src-card ${r.tone}`}>
                      <div className="src-head">
                        <KindLogo kind={kind} />
                        <span className="src-name">
                          <strong>{s.name}</strong>
                          <span className="muted small">{kind?.label ?? s.kind}</span>
                        </span>
                        <span className={`src-dot ${r.tone}`} aria-hidden="true" />
                      </div>
                      <p className="src-at mono">{String(s.fields.url ?? s.fields.target ?? "")}</p>
                      <p className={`src-run small ${r.tone === "down" ? "bad" : "muted"}`} title={r.tone === "down" ? r.text : undefined}>
                        {r.text}
                      </p>
                      {s.secret_error && <p className="small bad">{s.secret_error}</p>}
                      <div className="src-acts">
                        {s.from === "ui" ? (
                          <>
                            <button onClick={() => edit(s)}>Edit</button>
                            <button onClick={() => turn(s)}>{s.enabled ? "Turn off" : "Turn on"}</button>
                            <button className="src-remove" onClick={() => remove(s)}>
                              Remove
                            </button>
                          </>
                        ) : (
                          <span className="muted small">
                            Set in <code>config.yaml</code>
                          </span>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
            )}
            <p className="muted small src-note">
              Read-only access is enough. Passwords, tokens and keys are stored encrypted (with <code>secret.key</code> next to the
              database: back it up with the database) and never shown again. A change applies on the next scan, which starts right away.
            </p>
          </section>
        )}
        {kinds.length > 0 && !form && (
          <section className="card">
            <div className="src-bar">
              <div>
                <h3>Add a source</h3>
                <p className="muted small">
                  Add them in this order. Rackward finds the rest from these: VMs and containers from your servers, web apps from
                  those, and cables from your switches.
                </p>
              </div>
              <input type="search" placeholder="Find a source" aria-label="Find a source" value={find} onChange={(e) => setFind(e.target.value)} />
            </div>
            {(cats.length ? cats : [{ id: "", label: "", help: "" }]).map((c, i) => {
              const ks = kinds.filter((k) => (!c.id || k.category === c.id) && found(k));
              if (ks.length === 0) return null;
              return (
                <div key={c.id} id={`cat-${c.id}`} className={`sp-cat ${addCat === c.id ? "sp-cat-hl" : ""}`}>
                  {c.label && (
                    <h4>
                      <span className="sp-step">{i + 1}</span> {c.label}
                    </h4>
                  )}
                  {c.help && <p className="muted small">{c.help}</p>}
                  <div className="src-kinds">
                    {ks.map((k) => {
                      const have = shown.filter((s) => s.kind === k.kind).length;
                      return (
                        <button key={k.kind} className="src-kind" onClick={() => pick(k)} title={k.adds}>
                          <KindLogo kind={k} />
                          <span className="src-name">
                            <strong>{k.label}</strong>
                            <span className="muted small">{k.short}</span>
                          </span>
                          {have > 0 && <span className="badge">{have === 1 ? "added" : `${have} added`}</span>}
                        </button>
                      );
                    })}
                  </div>
                </div>
              );
            })}
            {q && !kinds.some(found) && <p className="muted">Nothing here is called “{find.trim()}”.</p>}
            <p className="muted small src-note">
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
  // A source holds credentials, so it's saved with Save (after Test); what was typed apart from passwords and keys is
  // kept as a draft in this browser until then (decision 0075).
  const kept = useDraft(`source:${draft.editing ?? `new:${draft.kind}`}`, { name: d.name, fields: d.fields }, (x) =>
    setD((cur) => ({ ...cur, name: x.name, fields: { ...cur.fields, ...x.fields } })),
  );
  const cert = useCertificate(draft, kind, setD);
  // The name nobody typed: the kind's, or the device's after a test.
  const autoName = useRef(draft.name);
  useEffect(() => void (autoName.current = draft.name), [draft]);
  useEffect(() => {
    document.querySelector(".sp-setup")?.scrollIntoView({ block: "start", behavior: "smooth" });
  }, [draft]);
  const editing = d.editing !== undefined;

  const input = (insecure?: boolean) => {
    const secrets: Record<string, string> = {};
    for (const [k, v] of Object.entries(d.secrets)) if (v !== "") secrets[k] = v;
    const fields: Record<string, string | boolean> = {};
    for (const f of kind.fields) {
      if (f.secret) continue;
      const v = d.fields[f.name];
      if (v !== undefined && v !== "" && v !== false) fields[f.name] = v;
    }
    // The certificate check may have set the box after this draw.
    if (insecure === true) fields.insecure = true;
    else if (insecure === false) delete fields.insecure;
    return { name: d.name.trim(), kind: d.kind, fields, secrets };
  };
  const problemFor = (name: string) => problems.find((p) => p.field === name)?.message;
  const runTest = async () => {
    setBusy("test");
    setErr("");
    setProblems([]);
    try {
      const box = await cert.settle(String(d.fields.url ?? ""));
      const r = await api.testSource(input(box.insecure));
      setTest(r);
      setProblems(r.problems ?? []);
      const name = r.name;
      if (name && !editing) {
        const auto = autoName.current;
        setD((cur) => (cur.name === auto ? { ...cur, name } : cur));
        autoName.current = name;
      }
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
      const box = await cert.settle(String(d.fields.url ?? ""));
      // Verification is never turned off unseen: show why first, save on the next press.
      if (box.turnedOff) return;
      if (editing) await api.editSource(d.editing!, input(box.insecure));
      else await api.addSource(input(box.insecure));
      kept.clear();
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
      {kept.restored && (
        <DraftNote onDiscard={() => (kept.clear(), setD(draft))}>
          Put back what you typed last time and didn't save{kind.fields.some((f) => f.secret) ? " (passwords and keys aren't kept)" : ""}.
        </DraftNote>
      )}
      <p className="muted small">{kind.help}</p>
      <div className="ms-grid">
        <label className="ms-wide">
          Name
          <input value={d.name} disabled={editing} onChange={(e) => setD({ ...d, name: e.target.value })} required />
          {!editing && <span className="muted small">Test fills in the device's own name when it reads just one. It can't be changed after saving.</span>}
          {problemFor("name") && <span className="small bad">{problemFor("name")}</span>}
        </label>
        {kind.fields.map((f) => {
          const id = `f-${f.name}`;
          if (f.type === "bool") {
            const tls = f.name === "insecure";
            return (
              <div key={f.name} className="ms-wide">
                <label className="small" htmlFor={id}>
                  <input
                    id={id}
                    type="checkbox"
                    checked={d.fields[f.name] === true}
                    onChange={(e) => {
                      if (tls) cert.chose();
                      setD({ ...d, fields: { ...d.fields, [f.name]: e.target.checked } });
                    }}
                  />{" "}
                  {f.label}
                  {f.help && <span className="muted"> · {f.help}</span>}
                </label>
                {tls && (
                  <p className={`small sp-cert ${cert.tone}`} role="status">
                    {cert.checking ? "Checking the certificate…" : cert.message}
                  </p>
                )}
              </div>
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
                  onChange={(e) => {
                    const fields = { ...d.fields, [f.name]: e.target.value };
                    if (f.name === "url" && cert.moved(e.target.value)) delete fields.insecure;
                    setD({ ...d, fields });
                  }}
                  onBlur={f.name === "url" ? (e) => void cert.settle(e.target.value) : undefined}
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
        <div role="status">
        <p className="ok">
          Read it in {(test.took_ms / 1000).toFixed(1)} s:{" "}
          {Object.entries(test.counts ?? {})
            .filter(([, n]) => n > 0)
            .map(([k, n]) => `${n} ${k.replace("_", " ")}`)
            .join(", ") || "nothing reported"}
          .
        </p>
        {test.warnings && test.warnings.length > 0 && (
          <>
            <p className="small warn-text">It works, with these warnings. The guide says what to change:</p>
            <ul className="small sp-warnings">
              {test.warnings.map((w, i) => (
                <li key={i}>{w}</li>
              ))}
            </ul>
          </>
        )}
        </div>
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
        <button type="button" onClick={() => (kept.clear(), onCancel())} title="Close and forget what was typed">
          {editing ? "Discard changes" : "Discard"}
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

interface Box {
  /** What the checkbox is now to be; undefined = as it is drawn. */
  insecure?: boolean;
  /** This call's wait ended with verification being turned off. */
  turnedOff: boolean;
}

/** Sets "Don't verify the TLS certificate" from what the address presents
 *  (decision 0049): when the address is typed or changed, never over a tick
 *  made by hand, and not for a saved source until its address changes. */
function useCertificate(draft: Draft, kind: SourceKind, setD: Dispatch<SetStateAction<Draft>>) {
  const applies = kind.fields.some((f) => f.name === "insecure") && kind.fields.some((f) => f.name === "url");
  const [result, setResult] = useState<CertificateCheck | null>(null);
  const [checking, setChecking] = useState(false);
  const state = useRef({ url: "", byHand: false, auto: false, pending: null as Promise<Box> | null });
  useEffect(() => {
    // A saved source's address counts as already checked.
    const url = draft.editing === undefined ? "" : String(draft.fields.url ?? "").trim();
    state.current = { url, byHand: false, auto: false, pending: null };
    setResult(null);
    setChecking(false);
  }, [draft]);

  const settle = (address: string): Promise<Box> => {
    const url = address.trim();
    const s = state.current;
    if (!applies || url === "") return Promise.resolve({ turnedOff: false });
    if (url === s.url) return s.pending ?? Promise.resolve({ turnedOff: false });
    s.url = url;
    setChecking(true);
    const current = () => state.current === s && s.url === url; // not overtaken by another address
    const pending = api.checkCertificate(url).then(
      (r): Box => {
        if (!current()) return { turnedOff: false };
        s.pending = null;
        setResult(r);
        setChecking(false);
        if (r.insecure === null || s.byHand) return { turnedOff: false };
        const on = r.insecure;
        s.auto = on;
        setD((prev) => ({ ...prev, fields: { ...prev.fields, insecure: on } }));
        return { insecure: on, turnedOff: on };
      },
      // The check is a help: when it fails, the box is left to the person.
      (): Box => {
        if (current()) {
          s.pending = null;
          s.url = "";
          setChecking(false);
        }
        return { turnedOff: false };
      },
    );
    s.pending = pending;
    return pending;
  };

  return {
    settle,
    checking,
    message: result?.message ?? (applies && draft.editing === undefined ? "Set for you once you've typed the address." : ""),
    tone: checking || !result ? "muted" : result.state === "trusted" ? "ok" : result.state === "none" ? "muted" : "warn-text",
    /** The box was clicked: it's theirs from now on. */
    chose: () => {
      state.current.byHand = true;
    },
    /** The address is being changed. True = the box was set for the old one: clear it. */
    moved: (address: string) => {
      const s = state.current;
      if (address.trim() === s.url) return false;
      setResult(null);
      setChecking(false);
      const clear = s.auto && !s.byHand;
      s.url = "";
      s.pending = null;
      s.auto = false;
      return clear;
    },
  };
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
            {st.code && <CodeBlock code={st.code} />}
          </li>
        ))}
      </ol>
      {guide.more?.map((m) => (
        <Fragment key={m.title}>
          <h5>{m.title}</h5>
          {m.intro && <p className="small">{m.intro}</p>}
          <ol className="sp-steps small">
            {m.steps.map((st, i) => (
              <li key={i}>
                {st.text}
                {st.code && <CodeBlock code={st.code} />}
              </li>
            ))}
          </ol>
        </Fragment>
      ))}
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
