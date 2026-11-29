// Notes and runbooks (M22, decision 0037): Markdown about a device, a service
// or the whole lab, every save kept as a version, files attached (manuals,
// invoices). Searchable. The recovery plan includes them.
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  api,
  attachmentURL,
  HttpError,
  uploadAttachment,
  type DeviceDTO,
  type Note,
  type NoteKind,
  type NoteVersion,
} from "./api";
import { Icon } from "./Icons";
import { Markdown } from "./markdown";
import { PageBar } from "./Shell";
import { href, navigate } from "./route";
import { timeAgo } from "./time";
import { revealOnPhone } from "./usePhone";

export const kindLabel: Record<NoteKind, string> = { note: "Note", runbook: "Runbook" };

export function fileSize(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1 << 20) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`;
  const mb = n / (1 << 20);
  return `${Number.isInteger(mb) ? mb : mb.toFixed(1)} MB`;
}

function errText(x: unknown, fallback: string): string {
  return x instanceof HttpError ? x.message : fallback;
}

/** What a note is about, as a link. */
function About({ n, lower }: { n: Note; lower?: boolean }) {
  if (!n.subject) return <span className="muted">{lower ? "the whole lab" : "Whole lab"}</span>;
  if (n.device_id && !n.subject_gone)
    return (
      <a href={href({ page: "device", id: n.device_id })} onClick={(e) => e.stopPropagation()}>
        {n.subject_name}
      </a>
    );
  return (
    <span className="muted" title="Not in the inventory now">
      {n.subject_name} (gone)
    </span>
  );
}

export function NotesPage({ id, subject, q, onLoggedOut }: { id?: number; subject?: string; q?: string; onLoggedOut: () => void }) {
  const [notes, setNotes] = useState<Note[] | null>(null);
  const [err, setErr] = useState("");
  const [query, setQuery] = useState(q ?? "");
  const [filter, setFilter] = useState<"all" | "runbook" | "lab">("all");
  const [maxFile, setMaxFile] = useState(25e6);

  const load = useCallback(() => {
    api
      .notes({ q: query.trim() || undefined, kind: filter === "runbook" ? "runbook" : undefined, lab: filter === "lab" })
      .then((r) => (setNotes(r.notes ?? []), setMaxFile(r.max_attachment), setErr("")))
      .catch((x: unknown) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(errText(x, "Could not load the notes."));
      });
  }, [query, filter, onLoggedOut]);
  useEffect(() => {
    const t = window.setTimeout(load, 200);
    return () => window.clearTimeout(t);
  }, [load]);

  const creating = subject !== undefined;
  const open = id !== undefined;
  return (
    <div className="page">
      <PageBar current="notes" />
      <main className="page-body">
        <header className="dev-head">
          <div className="dev-head-text">
            <h1>Notes and runbooks</h1>
            <div className="muted dev-head-sub">
              Markdown about a device, a service or the whole lab. Every save is kept; the{" "}
              <a href={href({ page: "recovery" })}>recovery plan</a> includes them all.
            </div>
          </div>
          <div className="dev-head-actions">
            <button className="primary" onClick={() => navigate({ page: "notes", subject: "" })}>
              New note
            </button>
          </div>
        </header>
        {err && <p className="error">{err}</p>}
        <div className={`notes-layout ${creating || open ? "with-detail" : ""}`}>
          <section className="card notes-list">
            <div className="notes-tools">
              <label className="search-box">
                <Icon name="search" size={16} />
                <input
                  type="search"
                  placeholder="Search notes, runbooks and file names"
                  aria-label="Search notes"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </label>
              <span className="seg" role="group" aria-label="Show">
                <button aria-pressed={filter === "all"} onClick={() => setFilter("all")}>
                  All
                </button>
                <button aria-pressed={filter === "runbook"} onClick={() => setFilter("runbook")}>
                  Runbooks
                </button>
                <button aria-pressed={filter === "lab"} onClick={() => setFilter("lab")}>
                  Whole lab
                </button>
              </span>
            </div>
            {notes === null && <p className="muted">Loading…</p>}
            {notes?.length === 0 && (
              <p className="muted">
                {query ? "Nothing matches." : "No notes yet. Write one here, or from a device's page: how to rebuild it, where its manual is, what to do when it fails."}
              </p>
            )}
            <ul className="plain note-items">
              {notes?.map((n) => (
                <li key={n.id}>
                  <a className={`note-item ${n.id === id ? "selected" : ""}`} href={href({ page: "notes", id: n.id, q: query || undefined })}>
                    <span className="note-item-head">
                      <span className={`badge ${n.kind === "runbook" ? "badge-runbook" : ""}`}>{kindLabel[n.kind]}</span>
                      <strong>{n.title}</strong>
                    </span>
                    <span className="small muted">
                      <About n={n} /> · {timeAgo(n.updated_at)}
                      {n.attachments.length > 0 && ` · ${n.attachments.length} file${n.attachments.length === 1 ? "" : "s"}`}
                    </span>
                    {n.snippet && <span className="small note-snippet">{n.snippet}</span>}
                  </a>
                </li>
              ))}
            </ul>
          </section>
          {creating && <NoteEditor subject={subject} onSaved={(n) => (load(), navigate({ page: "notes", id: n.id }, true))} onCancel={() => history.back()} />}
          {open && !creating && <NoteView key={id} id={id} maxFile={maxFile} onChanged={load} onLoggedOut={onLoggedOut} />}
        </div>
      </main>
    </div>
  );
}

/** Picks what a note is about: the lab, or a device. */
function SubjectPicker({ value, onChange }: { value: string; onChange: (s: string) => void }) {
  const [devs, setDevs] = useState<DeviceDTO[]>([]);
  useEffect(() => {
    api
      .deviceList()
      .then(setDevs)
      .catch(() => setDevs([]));
  }, []);
  const groups = useMemo(() => {
    const infra = devs.filter((d) => !d.guest_kind && d.kind !== "client");
    const guests = devs.filter((d) => d.guest_kind);
    const clients = devs.filter((d) => !d.guest_kind && d.kind === "client");
    return [
      ["Infrastructure", infra],
      ["Guests and containers", guests],
      ["Clients", clients],
    ] as const;
  }, [devs]);
  const known = value === "" || value.startsWith("service:") || devs.some((d) => `device:${d.id}` === value);
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} aria-label="About">
      <option value="">The whole lab</option>
      {!known && <option value={value}>{value}</option>}
      {value.startsWith("service:") && <option value={value}>This service</option>}
      {groups.map(
        ([label, list]) =>
          list.length > 0 && (
            <optgroup key={label} label={label}>
              {list.map((d) => (
                <option key={d.id} value={`device:${d.id}`}>
                  {d.name}
                  {d.present ? "" : " (gone)"}
                </option>
              ))}
            </optgroup>
          ),
      )}
    </select>
  );
}

/** Writes a new note, or edits one (note set). */
function NoteEditor({ subject, note, onSaved, onCancel }: { subject?: string; note?: Note; onSaved: (n: Note) => void; onCancel: () => void }) {
  const [subj, setSubj] = useState(note?.subject ?? subject ?? "");
  const [kind, setKind] = useState<NoteKind>(note?.kind ?? "note");
  const [title, setTitle] = useState(note?.title ?? "");
  const [body, setBody] = useState(note?.body ?? "");
  const [tab, setTab] = useState<"write" | "preview">("write");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const dirty = !note || subj !== note.subject || kind !== note.kind || title !== note.title || body !== note.body;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      const input = { subject: subj, kind, title, body, version: note?.version };
      onSaved(note ? await api.saveNote(note.id, input) : await api.addNote(input));
    } catch (x) {
      setErr(errText(x, "Could not save the note."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form ref={revealOnPhone} className="card note-editor" onSubmit={submit}>
      <h3>{note ? "Edit" : "New note"}</h3>
      <div className="note-meta-row">
        <label>
          About
          <SubjectPicker value={subj} onChange={setSubj} />
        </label>
        <span className="seg" role="group" aria-label="Kind">
          <button type="button" aria-pressed={kind === "note"} onClick={() => setKind("note")}>
            Note
          </button>
          <button type="button" aria-pressed={kind === "runbook"} onClick={() => setKind("runbook")}>
            Runbook
          </button>
        </span>
      </div>
      <label>
        Title
        <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} required placeholder={kind === "runbook" ? "Replace a failed disk" : "Where the manual is"} />
      </label>
      <div className="seg note-tabs" role="tablist" aria-label="Editor">
        <button type="button" role="tab" aria-selected={tab === "write"} aria-pressed={tab === "write"} onClick={() => setTab("write")}>
          Write
        </button>
        <button type="button" role="tab" aria-selected={tab === "preview"} aria-pressed={tab === "preview"} onClick={() => setTab("preview")}>
          Preview
        </button>
      </div>
      {tab === "write" ? (
        <textarea
          className="note-body-input mono"
          value={body}
          onChange={(e) => setBody(e.target.value)}
          rows={16}
          aria-label="Text (Markdown)"
          placeholder={"Markdown: # headings, **bold**, - lists, 1. steps, - [ ] checklists, `code`, ```blocks```, | tables |"}
        />
      ) : (
        <div className="note-preview">{body.trim() ? <Markdown text={body} /> : <p className="muted">Nothing to preview.</p>}</div>
      )}
      <p className="small muted">
        <Icon name="lock" size={14} /> Never write passwords or keys here: write where they're kept (a password manager entry).
      </p>
      {err && <p className="error">{err}</p>}
      <div className="row-actions">
        <button className="primary" type="submit" disabled={busy || !title.trim() || !dirty}>
          {busy ? "Saving…" : "Save"}
        </button>
        <button type="button" onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}

/** One note: read, edit, versions, files. */
function NoteView({ id, maxFile, onChanged, onLoggedOut }: { id: number; maxFile: number; onChanged: () => void; onLoggedOut: () => void }) {
  const [n, setN] = useState<Note | null>(null);
  const [err, setErr] = useState("");
  const [editing, setEditing] = useState(false);
  const [versions, setVersions] = useState<NoteVersion[] | null>(null);
  const [old, setOld] = useState<NoteVersion | null>(null);
  const [upload, setUpload] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);

  const load = useCallback(() => {
    api
      .note(id)
      .then((x) => (setN(x), setErr("")))
      .catch((x: unknown) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(errText(x, "Could not load the note."));
      });
  }, [id, onLoggedOut]);
  useEffect(() => {
    setN(null);
    setEditing(false);
    setVersions(null);
    setOld(null);
    load();
  }, [load]);

  if (err) return <section className="card">{<p className="error">{err}</p>}</section>;
  if (!n) return <section className="card muted">Loading…</section>;
  if (editing)
    return (
      <NoteEditor
        note={n}
        onSaved={(x) => (setN(x), setEditing(false), setVersions(null), onChanged())}
        onCancel={() => setEditing(false)}
      />
    );

  const showVersions = () => {
    if (versions) return setVersions(null);
    api
      .noteVersions(id)
      .then(setVersions)
      .catch((x: unknown) => setErr(errText(x, "Could not load the versions.")));
  };
  const openVersion = (v: number) => {
    if (v === n.version) return setOld(null);
    api
      .noteVersion(id, v)
      .then(setOld)
      .catch((x: unknown) => setErr(errText(x, "Could not load that version.")));
  };
  const restore = async () => {
    if (!old) return;
    try {
      const x = await api.saveNote(id, { subject: n.subject, kind: old.kind, title: old.title, body: old.body ?? "", version: n.version });
      setN(x);
      setOld(null);
      setVersions(null);
      onChanged();
    } catch (e) {
      setErr(errText(e, "Could not restore it."));
    }
  };
  const remove = async () => {
    if (!window.confirm(`Delete “${n.title}”, its ${n.version} version${n.version === 1 ? "" : "s"} and its files? This can't be undone.`)) return;
    try {
      await api.removeNote(id);
      onChanged();
      navigate({ page: "notes" }, true);
    } catch (e) {
      setErr(errText(e, "Could not delete it."));
    }
  };
  const onFile = async (f: File | undefined) => {
    if (!f) return;
    if (f.size > maxFile) return setUpload(`${f.name} is ${fileSize(f.size)}: files can be up to ${fileSize(maxFile)}.`);
    setUpload(`Uploading ${f.name}…`);
    try {
      await uploadAttachment(id, f);
      setUpload("");
      load();
      onChanged();
    } catch (e) {
      setUpload(errText(e, "Could not upload it."));
    } finally {
      if (fileRef.current) fileRef.current.value = "";
    }
  };
  const removeFile = async (aid: number, name: string) => {
    if (!window.confirm(`Remove ${name} from this note?`)) return;
    try {
      await api.removeAttachment(aid);
      load();
    } catch (e) {
      setErr(errText(e, "Could not remove it."));
    }
  };

  const shown = old ?? { title: n.title, body: n.body, kind: n.kind };
  return (
    <article ref={revealOnPhone} className="card note-view">
      <div className="note-view-head">
        <div>
          <span className={`badge ${shown.kind === "runbook" ? "badge-runbook" : ""}`}>{kindLabel[shown.kind]}</span>
          <h2>{shown.title}</h2>
          <p className="small muted">
            About <About n={n} lower /> · version {old ? `${old.version} of ${n.version}` : n.version}, {timeAgo(old?.at ?? n.updated_at)}
            {(old?.author ?? n.updated_by) ? ` by ${old?.author ?? n.updated_by}` : ""}
          </p>
        </div>
        <div className="row-actions">
          {!old && (
            <button onClick={() => setEditing(true)}>
              <Icon name="edit" size={16} /> Edit
            </button>
          )}
          <button onClick={showVersions} aria-pressed={!!versions}>
            History
          </button>
          {!old && (
            <button className="danger" onClick={() => void remove()} title="Delete this note">
              <Icon name="trash" size={16} />
            </button>
          )}
        </div>
      </div>
      {n.secret_warning && !old && (
        <p className="callout callout-warn small">
          This note looks like it holds a password or key. Rackward keeps every version, so remove it, save, and write where the secret is kept instead.
        </p>
      )}
      {old && (
        <p className="callout small">
          You're looking at version {old.version}.{" "}
          <button className="linklike" onClick={() => void restore()}>
            Restore it
          </button>{" "}
          (saved as version {n.version + 1}) or{" "}
          <button className="linklike" onClick={() => setOld(null)}>
            back to the latest
          </button>
          .
        </p>
      )}
      {versions && (
        <ol className="plain note-versions small">
          {versions.map((v) => (
            <li key={v.version}>
              <button className="linklike" aria-current={(old ? old.version : n.version) === v.version} onClick={() => openVersion(v.version)}>
                Version {v.version}
              </button>{" "}
              <span className="muted">
                {new Date(v.at).toLocaleString()}
                {v.author ? ` · ${v.author}` : ""} · {fileSize(v.size)}
                {v.title !== n.title ? ` · “${v.title}”` : ""}
              </span>
            </li>
          ))}
        </ol>
      )}
      {shown.body?.trim() ? <Markdown text={shown.body} /> : <p className="muted">No text.</p>}

      {!old && (
        <section className="note-files">
          <h4>Files</h4>
          {n.attachments.length === 0 && <p className="small muted">Manuals, invoices, photos of the label: anything you'd want next to this note.</p>}
          <ul className="plain">
            {n.attachments.map((a) => (
              <li key={a.id} className="note-file">
                <a href={attachmentURL(a.id)} download={a.name}>
                  <Icon name="download" size={15} /> {a.name}
                </a>
                <span className="small muted">
                  {fileSize(a.size)} · {timeAgo(a.created_at)}
                </span>
                {/^(application\/pdf|image\/(png|jpeg|gif|webp))$/.test(a.type) && (
                  <a className="small" href={attachmentURL(a.id, true)} target="_blank" rel="noopener noreferrer">
                    Open
                  </a>
                )}
                <button className="linklike small" onClick={() => void removeFile(a.id, a.name)}>
                  Remove
                </button>
              </li>
            ))}
          </ul>
          <label className="button file-pick">
            Attach a file…
            <input ref={fileRef} type="file" onChange={(e) => void onFile(e.target.files?.[0])} />
          </label>
          <span className="small muted"> up to {fileSize(maxFile)}</span>
          {upload && <p className="small">{upload}</p>}
        </section>
      )}
    </article>
  );
}
