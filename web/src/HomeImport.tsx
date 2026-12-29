// Import from Homepage (M36, decision 0072): paste or upload services.yaml,
// bookmarks.yaml, widgets.yaml and settings.yaml; see what it would create
// (cards matched to the ones Rackward found by host and port), give the
// {{HOMEPAGE_VAR_*}} values it needs, choose which existing choices it may
// replace, then import. Keys go into the widgets, sealed, and never come back.
import { useState } from "react";
import { api, HttpError, type ImportFiles, type ImportPlan, type ImportResult, type ImportWidget } from "./api";
import { t, tn } from "./i18n";
import { Icon } from "./Icons";
import { takeFiles } from "./files";
import { rich } from "./rich";

const errText = (x: unknown, dflt: string) => (x instanceof HttpError ? x.message : dflt);

const fileNames: { key: keyof ImportFiles; name: string; about: string }[] = [
  { key: "services", name: "services.yaml", about: t("groups and cards, with their widgets") },
  { key: "bookmarks", name: "bookmarks.yaml", about: t("bookmark groups") },
  { key: "widgets", name: "widgets.yaml", about: t("the info strip") },
  { key: "settings", name: "settings.yaml", about: t("title, layout, tabs, background") },
];

const lookNames: Record<string, string> = {
  title: t("title"), tabs: t("tabs"), target: t("how cards open"), status: t("status style"), stats: t("stats"),
  equal_heights: t("rows as tall as the tallest card"), full_width: t("full width"), max_group_columns: t("group columns"),
  bg_blur: t("background blur"), bg_saturate: t("background saturation"), bg_brightness: t("background brightness"),
  bg_opacity: t("background opacity"), card_blur: t("card blur"), header_style: t("header style"), quick_launch: t("quick launch"),
};

function WidgetLine({ w }: { w: ImportWidget }) {
  return (
    <li className={w.problem ? "muted" : ""}>
      <Icon name="health" size={13} /> {w.name ?? w.type}
      {w.borrow && <span className="good"> · {t("uses {app}", { app: w.borrow })}</span>}
      {w.keys && w.keys.length > 0 && <span className="muted"> · {t("key from the file")}</span>}
      {w.missing && w.missing.length > 0 && <span className="warn-text"> · {t("left out: add it with its {keys} afterwards", { keys: w.missing.join(", ") })}</span>}
      {w.problem && <span className="warn-text"> · {t("not added: {why}", { why: w.problem })}</span>}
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
        setErr(t("{file}: name it services, bookmarks, widgets or settings (.yaml)", { file: f.name }));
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
      setErr(errText(x, t("Could not read the files.")));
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
      setErr(errText(x, t("Could not import.")));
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
        {t("Import from Homepage")}
        <span className="spacer" />
        <button type="button" className="icon-btn ghost" onClick={onClose} aria-label={t("Close")}>
          <Icon name="close" size={16} />
        </button>
      </h3>
      <p className="muted small">
        {rich("Paste or upload Homepage's files. Nothing changes until you press {import}. Cards Rackward already found are matched by host and port; the others become links. Keys are sealed into the widgets and never shown again.", { import: <b>{t("Import")}</b> })}
      </p>
      <label className="hi-upload">
        <Icon name="download" size={15} /> {t("Upload files")}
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
          <legend>{t("Values the files use")}</legend>
          {plan.vars.map((v) => (
            <label key={v.name}>
              <code>{v.name}</code>
              {v.file ? (
                <textarea rows={2} value={vars[v.name] ?? ""} onChange={(e) => setVars({ ...vars, [v.name]: e.target.value })}
                  placeholder={t("paste the file's contents")} autoComplete="off" spellCheck={false} />
              ) : (
                <input type="password" value={vars[v.name] ?? ""} onChange={(e) => setVars({ ...vars, [v.name]: e.target.value })}
                  autoComplete="off" placeholder={v.set ? t("given") : t("its value")} />
              )}
            </label>
          ))}
          <p className="muted small">{t("Leave a key empty and its widget is left out: add it with the key later. Press Preview again after filling these in.")}</p>
        </fieldset>
      )}
      <div className="tile-editor-actions">
        <button type="button" className={plan ? "" : "primary"} onClick={preview} disabled={busy || empty}>
          {t("Preview")}
        </button>
        {plan && (
          <button type="button" className="primary" onClick={apply} disabled={busy}>
            {t("Import")}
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
            {rich("{groups} groups · {matched} cards matched · {links} new links", { groups: <b>{plan.counts.groups}</b>, matched: <b>{plan.counts.matched}</b>, links: <b>{plan.counts.links}</b> })}
            {plan.counts.skipped > 0 && <> · <span className="warn-text">{t("{n} skipped", { n: plan.counts.skipped })}</span></>} ·{" "}
            {rich("{widgets} widgets · {bookmarks} bookmarks · {info} in the info strip", { widgets: <b>{plan.counts.widgets}</b>, bookmarks: <b>{plan.counts.bookmarks}</b>, info: <b>{plan.counts.info}</b> })}
          </p>
          {plan.groups.filter((g) => g.cards.length > 0).map((g) => (
            <details key={g.name} open>
              <summary>
                {g.name}
                {g.layout && (
                  <span className="muted small">
                    {" "}
                    · {g.layout.style}
                    {g.layout.columns ? `, ${tn(g.layout.columns, "{n} column", "{n} columns")}` : ""}
                    {g.layout.tab ? `, ${t("tab {name}", { name: g.layout.tab })}` : ""}
                  </span>
                )}
              </summary>
              <ul className="hi-cards">
                {g.cards.map((c) => (
                  <li key={c.name}>
                    <b>{c.name}</b>{" "}
                    {c.action === "update" && (
                      <span className="good">
                        → {c.match_name} {c.match_by === "container" ? t("(by its container)") : c.match_by === "link" ? t("(your link)") : ""}
                      </span>
                    )}
                    {c.action === "link" && <span className="muted">→ {t("a new link to {url}", { url: c.href ?? "" })}</span>}
                    {c.action === "skip" && <span className="warn-text">→ {t("skipped: {why}", { why: c.why ?? "" })}</span>}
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
              <summary>{t("Bookmarks")}</summary>
              <ul className="hi-cards">
                {plan.bookmarks.map((g) => (
                  <li key={g.name}>
                    <b>{g.name}</b>: {g.items.map((b) => b.name + (b.why ? ` (${t("skipped: {why}", { why: b.why })})` : "")).join(", ")}
                  </li>
                ))}
              </ul>
            </details>
          )}
          {plan.info.length > 0 && (
            <details>
              <summary>{t("Info strip")}</summary>
              <ul className="hi-cards">
                {plan.info.map((i, n) => (
                  <li key={n} className={i.problem ? "muted" : ""}>
                    {i.type}
                    {i.widget?.missing && i.widget.missing.length > 0 && <span className="warn-text"> · {t("left out: add it with its {keys} afterwards", { keys: i.widget.missing.join(", ") })}</span>}
                    {i.problem && <span className="warn-text"> · {t("not added: {why}", { why: i.problem })}</span>}
                  </li>
                ))}
              </ul>
            </details>
          )}
          {plan.look_changes.length > 0 && (
            <p className="small">{t("Page settings: {names}.", { names: plan.look_changes.map((k) => lookNames[k] ?? k).join(", ") })}</p>
          )}
          {plan.unknown.length > 0 && (
            <details>
              <summary>
                {tn(plan.unknown.length, "{n} setting Rackward doesn't take", "{n} settings Rackward doesn't take")}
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
              <legend>{t("Already set in Rackward: tick what the import may replace")}</legend>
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
            <input type="checkbox" checked={hideOthers} onChange={(e) => setHideOthers(e.target.checked)} /> {t("Hide the cards Rackward found that the import doesn't name")}
          </label>
        </div>
      )}

      {result && (
        <div className="hi-result">
          <p className="good">
            {t("Imported: {cards} cards, {links} links, {widgets} widgets, {bookmarks} bookmarks, {info} info strip items", {
              cards: result.cards,
              links: result.links,
              widgets: result.widgets,
              bookmarks: result.bookmarks,
              info: result.info,
            })}
            {result.look ? `, ${t("page settings")}` : ""}
            {result.hidden ? `; ${tn(result.hidden, "{n} card hidden", "{n} cards hidden")}` : ""}
            {result.kept ? `; ${tn(result.kept, "{n} existing choice kept", "{n} existing choices kept")}` : ""}.
          </p>
          {result.keys_needed.length > 0 && (
            <p className="warn-text small">{t("Left out for a key the files didn't give (add them with the key): {names}.", { names: result.keys_needed.join("; ") })}</p>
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
