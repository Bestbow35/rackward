// Shareable layouts (decision 0110). Share: the layout being viewed as a file that is safe to post (built on the
// server from an allow-list: page settings but the title, groups, and where each recognised app goes); the exact
// text is shown, and the download is that text. Import: someone's file is read strictly on the server, then this shows
// what matched, what is missing, what stays put and every change; nothing changes until it is applied, and Home is
// saved as a version first.
import { useEffect, useRef, useState } from "react";
import { api, HttpError, type LayoutShare } from "./api";
import { CopyButton } from "./CopyButton";
import { Drawer, errText } from "./HomeDrawer";
import { Icon } from "./Icons";

/** The file's name: rackward-layout[-<layout>].yaml. */
export function shareFileName(layout: string): string {
  const slug = layout && layout !== "main" ? `-${layout.replace(/[^a-z0-9-]/g, "")}` : "";
  return `rackward-layout${slug}.yaml`;
}

export function ShareDrawer({ layout, onClose }: { layout: string; onClose: () => void }) {
  const [text, setText] = useState<string | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    api
      .shareLayout()
      .then(setText)
      .catch((x) => setErr(errText(x, "Could not write the layout.")));
  }, []);
  const download = () => {
    if (text === null) return;
    const url = URL.createObjectURL(new Blob([text], { type: "application/yaml" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = shareFileName(layout);
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  return (
    <Drawer title="Share this layout" wide
      sub="The file below is all that is shared: page settings, groups and where each app goes. No addresses, names, keys, links, bookmarks, widgets or notes."
      onClose={onClose}
      footer={
        <>
          <button type="button" className="primary" disabled={text === null} onClick={download}>
            <Icon name="download" size={14} /> Download this file
          </button>
          {text !== null && <CopyButton text={text} label="Copy" title="the shared layout" />}
          <button type="button" onClick={onClose}>
            Close
          </button>
        </>
      }>
      {err && <p className="error small">{err}</p>}
      {text === null && !err && <p className="muted small">Writing the layout…</p>}
      {text !== null && (
        <>
          <p className="muted small">Group and tab names are yours: read them before you post the file.</p>
          <pre className="hs-file" tabIndex={0} aria-label="The shared layout, exactly as it is downloaded">
            {text}
          </pre>
        </>
      )}
    </Drawer>
  );
}

export function ImportShareDrawer({ onApplied, onClose }: { onApplied: (version: number, done: number) => void; onClose: () => void }) {
  const [text, setText] = useState("");
  const [plan, setPlan] = useState<LayoutShare | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [note, setNote] = useState("");
  const file = useRef<HTMLInputElement>(null);

  const check = async (t: string) => {
    setBusy(true);
    setErr("");
    setPlan(null);
    try {
      setPlan(await api.checkSharedLayout(t));
    } catch (x) {
      setErr(errText(x, "Could not read the layout."));
    } finally {
      setBusy(false);
    }
  };
  const pick = async (f: File | undefined) => {
    if (!f) return;
    if (f.size > 1 << 20) return setErr("The file is larger than 1 MiB: not a shared layout.");
    const t = await f.text();
    setText(t);
    await check(t);
  };
  const apply = async () => {
    if (!plan) return;
    setBusy(true);
    setErr("");
    try {
      const res = await api.importSharedLayout(text, plan.changes);
      if (res.problems.length) setErr(`${res.problems.length} of the changes failed: ${res.problems.map((p) => p.text).join("; ")}`);
      onApplied(res.version, res.done.length);
    } catch (x) {
      if (x instanceof HttpError && x.status === 409) {
        setNote("Home changed while this was open. This is what the layout changes now.");
        await check(text);
      } else setErr(errText(x, "Could not import the layout."));
    } finally {
      setBusy(false);
    }
  };

  const ready = plan && plan.problems.length === 0;
  const none = ready && plan.changes.length === 0;
  return (
    <Drawer title="Import a shared layout" sub="Someone's layout, laid over your Home. Nothing changes until you apply it." onClose={onClose}
      footer={
        <>
          <button type="button" className="primary" disabled={busy || !ready || !!none} onClick={() => void apply()}>
            {busy ? "Working…" : ready && !none ? `Apply ${plan.changes.length} ${plan.changes.length === 1 ? "change" : "changes"}` : "Apply"}
          </button>
          <button type="button" onClick={onClose} disabled={busy}>
            Cancel
          </button>
        </>
      }>
      <div className="hs-pick">
        <button type="button" onClick={() => file.current?.click()} disabled={busy}>
          <Icon name="upload" size={14} /> Choose a file
        </button>
        <span className="muted small">or paste it below</span>
        <input ref={file} type="file" accept=".yaml,.yml,text/yaml,application/yaml" hidden
          onChange={(e) => void pick(e.target.files?.[0])} />
      </div>
      <textarea className="hs-paste" value={text} rows={6} spellCheck={false} placeholder="rackward: layout/1"
        aria-label="The shared layout" onChange={(e) => (setText(e.target.value), setPlan(null))} />
      <button type="button" disabled={busy || !text.trim()} onClick={() => void check(text)}>
        Look at what it changes
      </button>
      {note && <p className="callout small" role="status">{note}</p>}
      {err && <p className="error small">{err}</p>}
      {plan && plan.problems.length > 0 && (
        <>
          <p className="small">It can't be imported:</p>
          <ul className="hy-problems small">
            {plan.problems.map((p, i) => (
              <li key={i}>{p.text}</li>
            ))}
          </ul>
        </>
      )}
      {ready && (
        <>
          <h3 className="ha-h">Matched ({plan.matched.length})</h3>
          {plan.matched.length ? (
            <ul className="hs-list small">
              {plan.matched.map((m, i) => (
                <li key={i}>{m}</li>
              ))}
            </ul>
          ) : (
            <p className="muted small">None of its apps are on your Home.</p>
          )}
          {plan.missing.length > 0 && (
            <>
              <h3 className="ha-h">Not on your Home ({plan.missing.length})</h3>
              <p className="muted small">{plan.missing.join(", ")}: left out.</p>
            </>
          )}
          {plan.staying.length > 0 && (
            <>
              <h3 className="ha-h">Stay where they are ({plan.staying.length})</h3>
              <p className="muted small">{plan.staying.join(", ")}</p>
            </>
          )}
          {none ? (
            <p className="muted small">Your Home is already laid out this way: there's nothing to change.</p>
          ) : (
            <>
              <h3 className="ha-h">What changes</h3>
              <ul className="hy-changes ha-changes small">
                {plan.changes.map((c, i) => (
                  <li key={i}>{c}</li>
                ))}
              </ul>
              <p className="muted small">
                Names, icons, widgets, keys, links and bookmarks stay as they are. Home is saved as a version first: Undo, or Edit → More →
                Versions, puts it back.
              </p>
            </>
          )}
        </>
      )}
    </Drawer>
  );
}
