// Home as YAML (decision 0082): the whole page in one document — page
// settings, groups with their sections, widths, cards, widgets and bookmarks,
// and the info strip — for anyone who'd rather type than drag. It is checked
// a moment after each change (problems by line, and what Apply would do);
// nothing changes until Apply. Keys never appear: a widget keeps its keys
// unless the document gives new ones.
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { api, HttpError, type YAMLPlan, type YAMLProblem, type YAMLResult } from "./api";
import { tn, tr } from "./i18n";
import { Icon } from "./Icons";
import { takeFiles } from "./files";
import { rich } from "./rich";

const errText = (x: unknown, dflt: string) => (x instanceof HttpError ? x.message : dflt);

// LineList is problems or warnings, each with a link to its line.
function LineList({ items, goTo }: { items: YAMLProblem[]; goTo: (line: number) => void }) {
  return (
    <ul className="hy-problems">
      {items.map((p, i) => (
        <li key={i}>
          {p.line > 0 ? (
            <button type="button" className="link-btn" onClick={() => goTo(p.line)}>
              {tr("line {n}", { n: p.line })}
            </button>
          ) : (
            <span className="muted">{tr("the document")}</span>
          )}{" "}
          {p.text}
        </li>
      ))}
    </ul>
  );
}

export function HomeYAML({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const [text, setText] = useState("");
  const [loaded, setLoaded] = useState<string | null>(null);
  const [plan, setPlan] = useState<YAMLPlan | null>(null);
  const [checking, setChecking] = useState(false);
  const [result, setResult] = useState<YAMLResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const area = useRef<HTMLTextAreaElement>(null);
  const gutter = useRef<HTMLPreElement>(null);
  const seq = useRef(0);

  const load = async () => {
    setErr("");
    try {
      const d = await api.homeYAML();
      setText(d.yaml);
      setLoaded(d.yaml);
      setPlan({ changes: [], problems: [], warnings: [] });
    } catch (x) {
      setErr(errText(x, tr("Could not read Home.")));
    }
  };
  useEffect(() => {
    void load();
  }, []);

  // A moment after each change: what it would do, or what's wrong with it.
  useEffect(() => {
    if (loaded === null || text === loaded) return;
    const n = ++seq.current;
    setChecking(true);
    const t = window.setTimeout(() => {
      api
        .checkHomeYAML(text)
        .then((p) => n === seq.current && setPlan(p))
        .catch((x) => n === seq.current && setErr(errText(x, tr("Could not check it."))))
        .finally(() => n === seq.current && setChecking(false));
    }, 600);
    return () => window.clearTimeout(t);
  }, [text, loaded]);

  const edit = (v: string) => {
    setText(v);
    setResult(null);
    setErr("");
  };

  const apply = async () => {
    setBusy(true);
    setErr("");
    try {
      const r = await api.applyHomeYAML(text);
      setResult(r);
      onDone();
      await load();
    } catch (x) {
      setErr(errText(x, tr("Could not apply it.")));
    } finally {
      setBusy(false);
    }
  };

  const goTo = (line: number) => {
    const el = area.current;
    if (!el || line < 1) return;
    const lines = text.split("\n");
    const start = lines.slice(0, line - 1).reduce((s, l) => s + l.length + 1, 0);
    el.focus();
    el.setSelectionRange(start, start + (lines[line - 1]?.length ?? 0));
    const lh = parseFloat(getComputedStyle(el).lineHeight) || 18;
    el.scrollTop = Math.max(0, (line - 4) * lh);
  };

  // Tab indents by two spaces, as YAML wants; Shift+Tab takes two away.
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key !== "Tab") return;
    e.preventDefault();
    const el = e.currentTarget;
    const { selectionStart: a, selectionEnd: b, value } = el;
    const from = value.lastIndexOf("\n", a - 1) + 1;
    if (e.shiftKey) {
      if (value.startsWith("  ", from)) {
        edit(value.slice(0, from) + value.slice(from + 2));
        requestAnimationFrame(() => el.setSelectionRange(Math.max(from, a - 2), Math.max(from, b - 2)));
      }
      return;
    }
    edit(value.slice(0, a) + "  " + value.slice(b));
    requestAnimationFrame(() => el.setSelectionRange(a + 2, a + 2));
  };

  const upload = async (list: File[]) => {
    const f = list[0];
    if (f) edit(await f.text());
  };
  const download = () => {
    const url = URL.createObjectURL(new Blob([text], { type: "text/yaml" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "home.yaml";
    a.click();
    URL.revokeObjectURL(url);
  };

  const lineCount = text.split("\n").length;
  const dirty = loaded !== null && text !== loaded;
  const problems = plan?.problems ?? [];
  const warnings = dirty ? plan?.warnings ?? [] : [];
  const changes = dirty ? plan?.changes ?? [] : [];
  const removing = changes.filter((c) => c.includes("removed") || c.includes("back to the usual look"));
  const canApply = dirty && !checking && !busy && problems.length === 0 && changes.length > 0;

  return (
    <section className="card home-import home-yaml" aria-labelledby="hy-title">
      <h3 id="hy-title">
        {tr("Home as YAML")}
        <span className="spacer" />
        <button type="button" className="icon-btn ghost" onClick={onClose} aria-label={tr("Close")}>
          <Icon name="close" size={16} />
        </button>
      </h3>
      <p className="muted small">
        {rich("All of Home in one file: page settings, groups and the sections they sit in, widths, cards, widgets, bookmarks and the info strip. It's checked as you type, and nothing changes until you press {apply}. Keys and passwords never appear here.", { apply: <b>{tr("Apply")}</b> })}
      </p>
      <div className="hy-editor">
        <pre ref={gutter} className="hy-gutter" aria-hidden="true">
          {Array.from({ length: lineCount }, (_, i) => i + 1).join("\n")}
        </pre>
        <textarea ref={area} value={text} onChange={(e) => edit(e.target.value)} onKeyDown={onKey} spellCheck={false} wrap="off"
          aria-label={tr("Home as YAML")} onScroll={(e) => gutter.current && (gutter.current.scrollTop = e.currentTarget.scrollTop)} />
      </div>
      <div className="tile-editor-actions hy-actions">
        <button type="button" className="primary" onClick={() => void apply()} disabled={!canApply}>
          {busy ? tr("Applying…") : changes.length > 0 ? tn(changes.length, "Apply {n} change", "Apply {n} changes") : tr("Apply")}
        </button>
        <button type="button" onClick={() => void load()} disabled={!dirty || busy} title={tr("Back to Home as it is now")}>
          <Icon name="refresh" size={14} /> {tr("Undo my edits")}
        </button>
        <span className="spacer" />
        <label className="hi-upload button-like">
          <Icon name="upload" size={14} /> {tr("Open a file")}
          <input type="file" accept=".yaml,.yml,text/yaml" onChange={(e) => void upload(takeFiles(e.target))} />
        </label>
        <button type="button" onClick={download}>
          <Icon name="download" size={14} /> {tr("Download")}
        </button>
      </div>
      {err && <p className="error">{err}</p>}
      <div className="hi-plan" aria-live="polite">
        {checking && <p className="muted small">{tr("Checking…")}</p>}
        {!checking && problems.length > 0 && (
          <>
            <p className="error small">
              {tn(problems.length, "One thing to fix before it can be applied:", "{n} things to fix before it can be applied:")}
            </p>
            <LineList items={problems} goTo={goTo} />
          </>
        )}
        {!checking && warnings.length > 0 && (
          <>
            <p className="warn-text small">
              {tn(warnings.length, "One card is skipped; the rest can still be applied:", "{n} cards are skipped; the rest can still be applied:")}
            </p>
            <LineList items={warnings} goTo={goTo} />
          </>
        )}
        {!checking && problems.length === 0 && dirty && changes.length === 0 && <p className="muted small">{tr("This changes nothing.")}</p>}
        {!checking && changes.length > 0 && (
          <>
            <p className="small">
              {tn(changes.length, "Applying it makes this change", "Applying it makes these {n} changes")}
              {removing.length > 0 && <span className="warn-text"> {tn(removing.length, "({n} of them takes something away)", "({n} of them take something away)")}</span>}:
            </p>
            <ul className="hy-changes small">
              {changes.map((c, i) => (
                <li key={i} className={removing.includes(c) ? "warn-text" : ""}>
                  {c}
                </li>
              ))}
            </ul>
          </>
        )}
        {result && (
          <p className={result.problems.length || result.warnings.length ? "warn-text small" : "good small"}>
            {tn(result.done.length, "Applied {n} change.", "Applied {n} changes.")}
            {result.problems.length > 0 && <> {tr("These didn't go through: {why}", { why: result.problems.map((p) => p.text).join("; ") })}</>}
            {result.warnings.length > 0 && <> {tr("Skipped: {why}", { why: result.warnings.map((p) => p.text).join("; ") })}</>}
          </p>
        )}
      </div>
    </section>
  );
}
