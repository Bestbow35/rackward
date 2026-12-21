// Import from Homepage (M36, decision 0072): paste or upload services.yaml,
// bookmarks.yaml, widgets.yaml and settings.yaml; see what it would create
// (cards matched to the ones Rackward found by host and port), give the
// {{HOMEPAGE_VAR_*}} values it needs, choose which existing choices it may
// replace, then import. Keys go into the widgets, sealed, and never come back.
import { useState } from "react";
import { api, HttpError, type ImportFiles, type ImportPlan, type ImportResult, type ImportWidget } from "./api";
import { Icon } from "./Icons";
import { takeFiles } from "./files";

const errText = (x: unknown, dflt: string) => (x instanceof HttpError ? x.message : dflt);

const fileNames: { key: keyof ImportFiles; name: string; about: string }[] = [
  { key: "services", name: "services.yaml", about: "groups and cards, with their widgets" },
  { key: "bookmarks", name: "bookmarks.yaml", about: "bookmark groups" },
  { key: "widgets", name: "widgets.yaml", about: "the info strip" },
  { key: "settings", name: "settings.yaml", about: "title, layout, tabs, background" },
];

const lookNames: Record<string, string> = {
  title: "title", tabs: "tabs", target: "how cards open", status: "status style", stats: "stats",
  equal_heights: "rows as tall as the tallest card", full_width: "full width", max_group_columns: "group columns",
  bg_blur: "background blur", bg_saturate: "background saturation", bg_brightness: "background brightness",
  bg_opacity: "background opacity", card_blur: "card blur", header_style: "header style", quick_launch: "quick launch",
};

function WidgetLine({ w }: { w: ImportWidget }) {
  return (
    <li className={w.problem ? "muted" : ""}>
      <Icon name="health" size={13} /> {w.name ?? w.type}
      {w.borrow && <span className="good"> · uses {w.borrow}</span>}
      {w.keys && w.keys.length > 0 && <span className="muted"> · key from the file</span>}
      {w.missing && w.missing.length > 0 && <span className="warn-text"> · left out: add it with its {w.missing.join(", ")} afterwards</span>}
      {w.problem && <span className="warn-text"> · not added: {w.problem}</span>}
    </li>
  );
}

export function HomeImport({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const [files, setFiles] = useState<ImportFiles>({ services: "", bookmarks: "", widgets: "", settings: "" });
  const [vars, setVars] = useState<Record<string, string>>({});
  const [plan, setPlan] = useState<ImportPlan | null>(null);
  const [over, setOver] = useState<Set<string>>(new Set());
  const [hideOthers, setHideOthers] = useState(false);
  const [result, setResult] = useState<ImportResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const load = async (list: File[]) => {
    if (list.length === 0) return;
    const next = { ...files };
    for (const f of list) {
      const k = fileNames.find((n) => f.name.toLowerCase().startsWith(n.key))?.key;
      if (!k) {
        setErr(`${f.name}: name it services, bookmarks, widgets or settings (.yaml)`);
        continue;
      }
      next[k] = await f.text();
    }
    setFiles(next);
    setPlan(null);
  };
  const preview = async () => {
    setBusy(true);
    setErr("");
    setResult(null);
    try {
      const p = await api.previewImport(files, vars);
      setPlan(p);
    } catch (x) {
      setErr(errText(x, "Could not read the files."));
    } finally {
      setBusy(false);
    }
  };
  const apply = async () => {
    setBusy(true);
    setErr("");
    try {
      const r = await api.applyImport(files, vars, [...over], hideOthers);
      setResult(r);
      setPlan(null);
      onDone();
    } catch (x) {
      setErr(errText(x, "Could not import."));
    } finally {
      setBusy(false);
    }
  };
  const toggleOver = (id: string, on: boolean) =>
    setOver((s) => {
      const n = new Set(s);
      if (on) n.add(id);
      else n.delete(id);
      return n;
    });
  const empty = !Object.values(files).some((v) => v.trim());

  return (
    <section className="card home-import" aria-labelledby="hi-title">
      <h3 id="hi-title">
        Import from Homepage
        <span className="spacer" />
        <button type="button" className="icon-btn ghost" onClick={onClose} aria-label="Close">
          <Icon name="close" size={16} />
        </button>
      </h3>
      <p className="muted small">
        Paste or upload Homepage's files. Nothing changes until you press <b>Import</b>. Cards Rackward already found are
        matched by host and port; the others become links. Keys are sealed into the widgets and never shown again.
      </p>
      <label className="hi-upload">
        <Icon name="download" size={15} /> Upload files
        <input type="file" multiple accept=".yaml,.yml,text/yaml" onChange={(e) => void load(takeFiles(e.target))} />
      </label>
      <div className="hi-files">
        {fileNames.map((f) => (
          <label key={f.key}>
            <span>
              <code>{f.name}</code> <span className="muted small">{f.about}</span>
            </span>
            <textarea value={files[f.key]} onChange={(e) => (setFiles({ ...files, [f.key]: e.target.value }), setPlan(null))}
              rows={5} spellCheck={false} placeholder={f.key === "services" ? "- Media:\n    - Sonarr:\n        href: http://10.0.0.20:8989" : ""} />
          </label>
        ))}
      </div>
      {plan && plan.vars.length > 0 && (
        <fieldset className="hi-vars">
          <legend>Values the files use</legend>
          {plan.vars.map((v) => (
            <label key={v.name}>
              <code>{v.name}</code>
              {v.file ? (
                <textarea rows={2} value={vars[v.name] ?? ""} onChange={(e) => setVars({ ...vars, [v.name]: e.target.value })}
                  placeholder="paste the file's contents" autoComplete="off" spellCheck={false} />
              ) : (
                <input type="password" value={vars[v.name] ?? ""} onChange={(e) => setVars({ ...vars, [v.name]: e.target.value })}
                  autoComplete="off" placeholder={v.set ? "given" : "its value"} />
              )}
            </label>
          ))}
          <p className="muted small">Leave a key empty and its widget is left out: add it with the key later. Press Preview again after filling these in.</p>
        </fieldset>
      )}
      <div className="tile-editor-actions">
        <button type="button" className={plan ? "" : "primary"} onClick={preview} disabled={busy || empty}>
          Preview
        </button>
        {plan && (
          <button type="button" className="primary" onClick={apply} disabled={busy}>
            Import
          </button>
        )}
      </div>
      {err && <p className="error">{err}</p>}

      {plan && (
        <div className="hi-plan">
          {plan.problems.length > 0 && (
            <ul className="error small">
              {plan.problems.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
          )}
          <p>
            <b>{plan.counts.groups}</b> groups · <b>{plan.counts.matched}</b> cards matched · <b>{plan.counts.links}</b> new links
            {plan.counts.skipped > 0 && <> · <span className="warn-text">{plan.counts.skipped} skipped</span></>} ·{" "}
            <b>{plan.counts.widgets}</b> widgets · <b>{plan.counts.bookmarks}</b> bookmarks · <b>{plan.counts.info}</b> in the info
            strip
          </p>
          {plan.groups.filter((g) => g.cards.length > 0).map((g) => (
            <details key={g.name} open>
              <summary>
                {g.name}
                {g.layout && (
                  <span className="muted small">
                    {" "}
                    · {g.layout.style}
                    {g.layout.columns ? `, ${g.layout.columns} columns` : ""}
                    {g.layout.tab ? `, tab ${g.layout.tab}` : ""}
                  </span>
                )}
              </summary>
              <ul className="hi-cards">
                {g.cards.map((c) => (
                  <li key={c.name}>
                    <b>{c.name}</b>{" "}
                    {c.action === "update" && (
                      <span className="good">
                        → {c.match_name} {c.match_by === "container" ? "(by its container)" : c.match_by === "link" ? "(your link)" : ""}
                      </span>
                    )}
                    {c.action === "link" && <span className="muted">→ a new link to {c.href}</span>}
                    {c.action === "skip" && <span className="warn-text">→ skipped: {c.why}</span>}
                    {c.widgets.length > 0 && (
                      <ul>
                        {c.widgets.map((w, i) => (
                          <WidgetLine key={i} w={w} />
                        ))}
                      </ul>
                    )}
                  </li>
                ))}
              </ul>
            </details>
          ))}
          {plan.bookmarks.length > 0 && (
            <details>
              <summary>Bookmarks</summary>
              <ul className="hi-cards">
                {plan.bookmarks.map((g) => (
                  <li key={g.name}>
                    <b>{g.name}</b>: {g.items.map((b) => b.name + (b.why ? ` (skipped: ${b.why})` : "")).join(", ")}
                  </li>
                ))}
              </ul>
            </details>
          )}
          {plan.info.length > 0 && (
            <details>
              <summary>Info strip</summary>
              <ul className="hi-cards">
                {plan.info.map((i, n) => (
                  <li key={n} className={i.problem ? "muted" : ""}>
                    {i.type}
                    {i.widget?.missing && i.widget.missing.length > 0 && <span className="warn-text"> · left out: add it with its {i.widget.missing.join(", ")} afterwards</span>}
                    {i.problem && <span className="warn-text"> · not added: {i.problem}</span>}
                  </li>
                ))}
              </ul>
            </details>
          )}
          {plan.look_changes.length > 0 && (
            <p className="small">Page settings: {plan.look_changes.map((k) => lookNames[k] ?? k).join(", ")}.</p>
          )}
          {plan.unknown.length > 0 && (
            <details>
              <summary>
                {plan.unknown.length} {plan.unknown.length === 1 ? "setting" : "settings"} Rackward doesn't take
              </summary>
              <ul className="muted small">
                {plan.unknown.map((u, i) => (
                  <li key={i}>{u}</li>
                ))}
              </ul>
            </details>
          )}
          {plan.conflicts.length > 0 && (
            <fieldset className="hi-conflicts">
              <legend>Already set in Rackward: tick what the import may replace</legend>
              {plan.conflicts.map((c) => (
                <label key={c.id} className="check">
                  <input type="checkbox" checked={over.has(c.id)} onChange={(e) => toggleOver(c.id, e.target.checked)} />
                  <span>
                    {c.what}: <span className="muted">{c.current}</span> → {c.new}
                  </span>
                </label>
              ))}
            </fieldset>
          )}
          <label className="check">
            <input type="checkbox" checked={hideOthers} onChange={(e) => setHideOthers(e.target.checked)} /> Hide the cards Rackward found
            that the import doesn't name
          </label>
        </div>
      )}

      {result && (
        <div className="hi-result">
          <p className="good">
            Imported: {result.cards} cards, {result.links} links, {result.widgets} widgets, {result.bookmarks} bookmarks,{" "}
            {result.info} info strip items{result.look ? ", page settings" : ""}
            {result.hidden ? `; ${result.hidden} cards hidden` : ""}
            {result.kept ? `; ${result.kept} existing choices kept` : ""}.
          </p>
          {result.keys_needed.length > 0 && (
            <p className="warn-text small">Left out for a key the files didn't give (add them with the key): {result.keys_needed.join("; ")}.</p>
          )}
          {result.problems.length > 0 && (
            <ul className="error small">
              {result.problems.map((p, i) => (
                <li key={i}>{p}</li>
              ))}
            </ul>
          )}
        </div>
      )}
    </section>
  );
}
