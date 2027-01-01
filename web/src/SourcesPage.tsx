// Sources page (plan §11 screen 7, decision 0015): every collector Rackward
// reads, its last run, and setup: add one (fields from its kind), test it,
// save, edit, turn off, remove. Secrets are sent once and never shown again.
// Sources from config.yaml are listed read-only.
import { sourceDiagnostic } from "./sourceDiagnostic";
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
import { sourceCategory, sourceKind } from "./sourceText";
import { CodeBlock } from "./CopyButton";
import { language, t, tn } from "./i18n";
import { Icon, type IconName } from "./Icons";
import { iconVars } from "./mediaIcons";
import { DraftNote, useDraft } from "./autosave";
import { rich } from "./rich";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, navigate } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

function errText(e: unknown): string {
  return sourceDiagnostic(e instanceof Error ? e.message : String(e));
}

/** What a source reported, by the names the server counts under. */
const COUNTED: Record<string, (n: number) => string> = {
  devices: (n) => tn(n, "{n} device", "{n} devices"),
  ports: (n) => tn(n, "{n} port", "{n} ports"),
  neighbors: (n) => tn(n, "{n} neighbor", "{n} neighbors"),
  mac_table: (n) => tn(n, "{n} mac table", "{n} mac table"),
  guests: (n) => tn(n, "{n} guest", "{n} guests"),
  addresses: (n) => tn(n, "{n} address", "{n} addresses"),
  routes: (n) => tn(n, "{n} route", "{n} routes"),
  power_readings: (n) => tn(n, "{n} power reading", "{n} power readings"),
  dns_records: (n) => tn(n, "{n} dns record", "{n} dns records"),
  dhcp_leases: (n) => tn(n, "{n} dhcp lease", "{n} dhcp leases"),
  backup_jobs: (n) => tn(n, "{n} backup job", "{n} backup jobs"),
  backup_copies: (n) => tn(n, "{n} backup copy", "{n} backup copies"),
};
const counted = (k: string, n: number) => COUNTED[k]?.(n) ?? `${n} ${k.replace("_", " ")}`;

type Tone = "up" | "down" | "off" | "wait";

/** How a source is doing, for its card. */
function runOf(s: SourceInfo): { tone: Tone; text: string } {
  const r = s.last_run;
  if (!s.enabled) return { tone: "off", text: t("Turned off") };
  if (!r) return { tone: "wait", text: t("Not read yet") };
  if (!r.ok) return { tone: "down", text: r.error ? sourceDiagnostic(r.error) : t("Failed") };
  const c = r.counts ?? {};
  const parts = ["devices", "guests", "neighbors"].filter((k) => c[k]).map((k) => counted(k, c[k]!));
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
      .then((r) => (setList(r.sources), setKinds(r.kinds.map(sourceKind)), setCats(r.categories.map(sourceCategory)), setErr("")))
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
    if (!window.confirm(t("Remove {name}? Devices only it reported are marked gone after two scans.", { name: s.name }))) return;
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
          title={t("Sources")}
          sub={
            shown.length > 0 ? (
              <>
                {tn(shown.length, "{n} source", "{n} sources")}
                {bad > 0 && (
                  <>
                    {" · "}
                    <b className="bad">{t("{n} not answering", { n: bad })}</b>
                  </>
                )}
                {off > 0 && ` · ${t("{n} turned off", { n: off })}`}
              </>
            ) : (
              t("Where Rackward reads your network from. Read-only access is enough.")
            )
          }
        />
        {err && <p className="error">{err}</p>}
        {demo && (
          <section className="card">
            <h3>{t("This is the demo lab")}</h3>
            <p className="muted">
              {rich("Its sources are built in, so there's nothing to set up, and nothing on your network is contacted. To add your own, run {command} without {option}.", {
                command: <code>rackward serve</code>,
                option: <code>--demo</code>,
              })}
            </p>
          </section>
        )}
        {form && <SourceForm draft={draft} kind={form} onCancel={cancel} onSaved={saved} />}
        {!demo && (
          <section className="card">
            <h3>{t("Your sources")}</h3>
            {list && list.length === 0 && (
              <p className="muted">
                {t("None yet. Pick one below: start with your network (router, switches, Wi-Fi), then your servers and NAS. Each one has a step-by-step guide, and the map fills in on the first scan after you save.")}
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
                      {s.secret_error && <p className="small bad">{sourceDiagnostic(s.secret_error)}</p>}
                      <div className="src-acts">
                        {s.from === "ui" ? (
                          <>
                            <button onClick={() => edit(s)}>{t("Edit")}</button>
                            <button onClick={() => turn(s)}>{s.enabled ? t("Turn off") : t("Turn on")}</button>
                            <button className="src-remove" onClick={() => remove(s)}>
                              {t("Remove")}
                            </button>
                          </>
                        ) : (
                          <span className="muted small">
                            {rich("Set in {file}", { file: <code>config.yaml</code> })}
                          </span>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
            )}
            <p className="muted small src-note">
              {rich("Read-only access is enough. Passwords, tokens and keys are stored encrypted (with {file} next to the database: back it up with the database) and never shown again. A change applies on the next scan, which starts right away.", {
                file: <code>secret.key</code>,
              })}
            </p>
          </section>
        )}
        {kinds.length > 0 && !form && (
          <section className="card">
            <div className="src-bar">
              <div>
                <h3>{t("Add a source")}</h3>
                <p className="muted small">
                  {t("Add them in this order. Rackward finds the rest from these: VMs and containers from your servers, web apps from those, and cables from your switches.")}
                </p>
              </div>
              <input type="search" placeholder={t("Find a source")} aria-label={t("Find a source")} value={find} onChange={(e) => setFind(e.target.value)} />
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
                          {have > 0 && <span className="badge">{have === 1 ? t("added") : t("{n} added", { n: have })}</span>}
                        </button>
                      );
                    })}
                  </div>
                </div>
              );
            })}
            {q && !kinds.some(found) && <p className="muted">{t("Nothing here is called “{text}”.", { text: find.trim() })}</p>}
            <p className="muted small src-note">
              {rich("Not listed? A switch or router that speaks SNMP works as an {kind}. A dumb switch can be added by hand on the map (Add → Device).", { kind: <em>{t("SNMP device")}</em> })}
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
  const title = editing ? t("Edit {name}", { name: d.editing! }) : t("Add {name}", { name: kind.label });

  const input = (box: Box) => {
    const secrets: Record<string, string> = {};
    for (const [k, v] of Object.entries(d.secrets)) if (v !== "") secrets[k] = v;
    const fields: Record<string, string | boolean> = {};
    for (const f of kind.fields) {
      if (f.secret) continue;
      const v = d.fields[f.name];
      if (v !== undefined && v !== "" && v !== false) fields[f.name] = v;
    }
    // The certificate check may have set the box after this draw.
    if (box.set) {
      delete fields.insecure;
      delete fields.cert_sha256;
      if (box.set.pin) fields.cert_sha256 = box.set.pin;
    }
    return { name: d.name.trim(), kind: d.kind, fields, secrets };
  };
  const problemFor = (name: string) => problems.find((p) => p.field === name)?.message;
  const runTest = async () => {
    setBusy("test");
    setErr("");
    setProblems([]);
    try {
      const box = await cert.settle(String(d.fields.url ?? ""));
      const r = await api.testSource(input(box));
      setTest(r);
      setProblems((r.problems ?? []).map((p) => ({ ...p, message: sourceDiagnostic(p.message) })));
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
      // A certificate is never remembered unseen: show it first, save on the next press.
      if (box.look) return;
      if (editing) await api.editSource(d.editing!, input(box));
      else await api.addSource(input(box));
      kept.clear();
      onSaved();
    } catch (x) {
      setErr(errText(x));
    } finally {
      setBusy("");
    }
  };

  return (
    <section className="card sp-setup" aria-label={title}>
    <form className="ms-form sp-form" onSubmit={save}>
      <h3>{title}</h3>
      {kept.restored && (
        <DraftNote onDiscard={() => (kept.clear(), setD(draft))}>
          {kind.fields.some((f) => f.secret)
            ? t("Put back what you typed last time and didn't save (passwords and keys aren't kept).")
            : t("Put back what you typed last time and didn't save.")}
        </DraftNote>
      )}
      <p className="muted small">{kind.help}</p>
      <div className="ms-grid">
        <label className="ms-wide">
          {t("Name")}
          <input value={d.name} disabled={editing} onChange={(e) => setD({ ...d, name: e.target.value })} required />
          {!editing && <span className="muted small">{t("Test fills in the device's own name when it reads just one. It can't be changed after saving.")}</span>}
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
                      const fields = { ...d.fields, [f.name]: e.target.checked };
                      if (tls) {
                        cert.chose();
                        // A remembered certificate would count instead of the box.
                        if (e.target.checked) delete fields.cert_sha256;
                      }
                      setD({ ...d, fields });
                    }}
                  />{" "}
                  {f.label}
                  {f.help && <span className="muted"> · {f.help}</span>}
                </label>
                {tls && (
                  <CertificateNote
                    cert={cert}
                    pin={String(d.fields.cert_sha256 ?? "")}
                    off={d.fields.insecure === true}
                    onRemember={(pin) => {
                      cert.took();
                      setD((cur) => ({ ...cur, fields: { ...cur.fields, insecure: false, cert_sha256: pin } }));
                    }}
                  />
                )}
              </div>
            );
          }
          const wide = f.name === "url" || f.name === "cert_sha256" || f.name === "target" || f.secret;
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
                      {o || t("(none)")}
                    </option>
                  ))}
                </select>
              ) : f.secret ? (
                <input
                  id={id}
                  type="password"
                  autoComplete="off"
                  value={d.secrets[f.name] ?? ""}
                  placeholder={editing ? t("leave empty to keep the current one") : ""}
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
                    if (f.name === "url" && cert.moved(e.target.value)) {
                      delete fields.insecure;
                      delete fields.cert_sha256;
                    }
                    if (f.name === "cert_sha256") {
                      cert.chose();
                      if (e.target.value.trim() !== "") fields.insecure = false;
                    }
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
          {t("Read it in {time} s: {counts}.", {
            time: (test.took_ms / 1000).toLocaleString(language, { minimumFractionDigits: 1, maximumFractionDigits: 1 }),
            counts:
              Object.entries(test.counts ?? {})
                .filter(([, n]) => n > 0)
                .map(([k, n]) => counted(k, n))
                .join(", ") || t("nothing reported"),
          })}
        </p>
        {test.warnings && test.warnings.length > 0 && (
          <>
            <p className="small warn-text">{t("It works, with these warnings. The guide says what to change:")}</p>
            <ul className="small sp-warnings">
              {test.warnings.map((w, i) => (
                <li key={i}>{sourceDiagnostic(w)}</li>
              ))}
            </ul>
          </>
        )}
        </div>
      )}
      {test && !test.ok && (
        <p className="bad" role="status">
          {t("Didn't work: {error}", { error: sourceDiagnostic(test.error ?? "") })}
        </p>
      )}
      {err && <p className="error">{err}</p>}
      <div className="svc-actions">
        <button type="button" onClick={runTest} disabled={busy !== ""}>
          {busy === "test" ? t("Reading…") : t("Test")}
        </button>
        <button type="submit" className="primary" disabled={busy !== ""}>
          {busy === "save" ? t("Saving…") : t("Save")}
        </button>
        <button type="button" onClick={() => (kept.clear(), onCancel())} title={t("Close and forget what was typed")}>
          {editing ? t("Discard changes") : t("Discard")}
        </button>
      </div>
      {test && !test.ok && kind.guide?.tips && kind.guide.tips.length > 0 && (
        <p className="muted small">{t("Common causes are listed under “If it doesn't work” in the guide.")}</p>
      )}
    </form>
    {kind.guide && <GuidePanel kind={kind} guide={kind.guide} />}
    </section>
  );
}

interface Box {
  /** What the check just made of the certificate settings; undefined = as drawn. */
  set?: { pin: string };
  /** The check ended during this call with a certificate to remember: show it before saving. */
  look: boolean;
}

/** Reads the certificate an address presents (decisions 0049, 0204): when the
 *  address is typed or changed, one this host can't trust is remembered. Never
 *  over a choice made by hand, and not for a saved source until its address
 *  changes or its certificate is asked for. */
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

  const read = (url: string, apply: boolean): Promise<Box> => {
    const s = state.current;
    s.url = url;
    setChecking(true);
    const current = () => state.current === s && s.url === url; // not overtaken by another address
    const pending = api.checkCertificate(kind.kind, url).then(
      (r): Box => {
        if (!current()) return { look: false };
        s.pending = null;
        setResult(r);
        setChecking(false);
        if (!apply || r.insecure === null || s.byHand) return { look: false };
        const pin = r.remember ? (r.sha256 ?? "") : "";
        s.auto = pin !== "";
        setD((prev) => ({ ...prev, fields: { ...prev.fields, insecure: false, cert_sha256: pin } }));
        return { set: { pin }, look: pin !== "" };
      },
      // The check is a help: when it fails, the settings are left to the person.
      (): Box => {
        if (current()) {
          s.pending = null;
          if (apply) s.url = "";
          setChecking(false);
        }
        return { look: false };
      },
    );
    s.pending = pending;
    return pending;
  };
  const settle = (address: string): Promise<Box> => {
    const url = address.trim();
    const s = state.current;
    if (!applies || url === "") return Promise.resolve({ look: false });
    if (url === s.url) return s.pending ?? Promise.resolve({ look: false });
    return read(url, true);
  };

  return {
    settle,
    /** Read the certificate again, only to show it. */
    look: () => void read(state.current.url, false),
    /** There's an https address to read it from. */
    canLook: applies && !checking && /^https:/i.test(state.current.url),
    result,
    checking,
    message: result?.message ? sourceDiagnostic(result.message) : (applies && draft.editing === undefined ? t("Set for you once you've typed the address.") : ""),
    tone: checking || !result ? "muted" : result.state === "trusted" ? "ok" : result.state === "none" ? "muted" : "warn-text",
    /** The settings were changed by hand: they're theirs from now on. */
    chose: () => {
      state.current.byHand = true;
    },
    /** The certificate shown was taken: it belongs to this address, like one the check remembered. */
    took: () => {
      state.current.byHand = false;
      state.current.auto = true;
    },
    /** The address is being changed. True = the settings were made for the old one: clear them. */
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

/** What is known about the address's certificate, with what can be done about it. */
export function CertificateNote({ cert, pin, off, onRemember }: {
  cert: { checking: boolean; canLook: boolean; message: string; tone: string; result: CertificateCheck | null; look: () => void };
  pin: string;
  /** "Don't verify" is ticked. */
  off: boolean;
  onRemember: (pin: string) => void;
}) {
  const seen = cert.result?.sha256 ?? "";
  const same = seen !== "" && plainHex(seen) === plainHex(pin);
  // Remembered before, and the server now shows another one: say so before anything else.
  const changed = pin !== "" && seen !== "" && !same;
  const trusted = cert.result?.state === "trusted";
  const offer = !cert.checking && !trusted && seen !== "" && !same;
  return (
    <div className="sp-cert small">
      <p className={changed && !trusted ? "bad" : off && seen !== "" ? "warn-text" : cert.tone} role="status">
        {cert.checking
          ? t("Checking the certificate…")
          : changed && trusted
            ? t("The server now has a certificate this host trusts, so the remembered one isn't needed any more.")
            : changed
              ? t("The server presents another certificate than the remembered one. Remember the new one only if you know why it changed: it was renewed, or the device was reset or replaced.")
              : same && cert.result?.state !== "untrusted"
                ? t("The server presents the remembered certificate.")
                : off && seen !== ""
                  ? t("Any certificate is accepted now, so Rackward can't tell this server from an impostor. Remembering the certificate is safer.")
                  : cert.message}
      </p>
      {!cert.checking && !trusted && seen !== "" && (
        <p>
          {rich("It presents {fingerprint}", { fingerprint: <code className="sp-fingerprint">{seen}</code> })}
        </p>
      )}
      {offer && (
        <button type="button" onClick={() => onRemember(seen)}>
          {t("Remember this certificate")}
        </button>
      )}
      {changed && trusted && !cert.checking && (
        <button type="button" onClick={() => onRemember("")}>
          {t("Verify it as usual")}
        </button>
      )}
      {!cert.result && cert.canLook && (
        <button type="button" onClick={cert.look}>
          {t("Check the certificate")}
        </button>
      )}
    </div>
  );
}

const plainHex = (s: string) => s.replace(/[^0-9a-f]/gi, "").toLowerCase();

/** The step-by-step guide beside the form (decision 0027). */
function GuidePanel({ kind, guide }: { kind: SourceKind; guide: SourceGuide }) {
  return (
    <aside className="sp-guide" aria-label={t("How to set up {name}", { name: kind.label })}>
      <h4>
        <Icon name="book" size={16} /> {t("How to set up {name}", { name: kind.label })}
      </h4>
      {kind.adds && <p className="small">{kind.adds}</p>}
      <h5>{t("You need")}</h5>
      <ul className="small">
        {guide.needs.map((n) => (
          <li key={n}>{n}</li>
        ))}
      </ul>
      <h5>{t("Steps")}</h5>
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
          <h5>{t("Read-only?")}</h5>
          <p className="small">{guide.check}</p>
        </>
      )}
      {guide.tips && guide.tips.length > 0 && (
        <>
          <h5>{t("If it doesn't work")}</h5>
          <ul className="small">
            {guide.tips.map((tip) => (
              <li key={tip}>{tip}</li>
            ))}
          </ul>
        </>
      )}
      <p className="muted small">
        {rich("Full version, with commands to check the access: {file} {section}.", { file: <code>docs/setup-guide.md</code>, section: guide.doc })}
      </p>
    </aside>
  );
}
