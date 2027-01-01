// Notes and runbooks (M22, decision 0037): Markdown about a device, a service
// or the whole lab, every save kept as a version, files attached (manuals,
// invoices). Searchable. The recovery plan includes them. Since M29 (decision
// 0057) notes link to each other, to devices and to services; each shows what
// links to it; and a note can ask to be read again every few months.
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  api,
  attachmentURL,
  HttpError,
  notesExportURL,
  uploadAttachment,
  type DeviceDTO,
  type LinkTargets,
  type Note,
  type NoteChanges,
  type NoteKind,
  type NoteVersion,
} from "./api";
import { Icon } from "./Icons";
import { DraftNote, SaveStatus, useAutosave, useDraft } from "./autosave";
import { Markdown } from "./markdown";
import { LinkTextarea, useLinkTargets } from "./NoteLinkPicker";
import { makeResolver } from "./noteLinks";
import { noteTemplates } from "./noteTemplates";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, href, navigate } from "./route";
import { timeAgo } from "./time";
import { revealOnPhone } from "./usePhone";
import { dateTime } from "./timeFormat";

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

const reviewLabel: Record<number, string> = { 0: "Never", 3: "Every 3 months", 6: "Every 6 months", 12: "Every 12 months" };

const day = (iso?: string) => (iso ? new Date(iso).toLocaleDateString() : "");

const categoryWord: Record<string, [string, string]> = {
  config: ["config change", "config changes"],
  version: ["update", "updates"],
  link: ["cable change", "cable changes"],
  address: ["address change", "address changes"],
  guest: ["guest added or removed", "guests added or removed"],
};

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

export function NotesPage({
  id,
  subject,
  q,
  title,
  due,
  onLoggedOut,
}: {
  id?: number;
  subject?: string;
  q?: string;
  title?: string;
  due?: boolean;
  onLoggedOut: () => void;
}) {
  const [notes, setNotes] = useState<Note[] | null>(null);
  const [err, setErr] = useState("");
  const [query, setQuery] = useState(q ?? "");
  const [filter, setFilter] = useState<"all" | "runbook" | "lab" | "due">(due ? "due" : "all");
  const [maxFile, setMaxFile] = useState(25e6);
  const [dueCount, setDueCount] = useState(0);
  const [targets, reloadTargets] = useLinkTargets();
  useEffect(() => setFilter(due ? "due" : "all"), [due]);

  const load = useCallback(() => {
    api
      .notes({ q: query.trim() || undefined, kind: filter === "runbook" ? "runbook" : undefined, lab: filter === "lab", due: filter === "due" })
      .then((r) => (setNotes(r.notes ?? []), setMaxFile(r.max_attachment), setDueCount(r.due_count), setErr("")))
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
        <PageHeader
          title="Notes and runbooks"
          sub={
            <>
              Markdown about a device, a service or the whole lab. Every save is kept; the{" "}
              <a href={href({ page: "recovery" })}>recovery plan</a> includes them all.
            </>
          }
        >
          <a className="button" href={notesExportURL} download title="Every note as Markdown files in a zip, with their attachments: readable without Rackward">
            <Icon name="download" size={16} /> Export
          </a>
          <button className="primary" onClick={() => navigate({ page: "notes", subject: "" })}>
            New note
          </button>
        </PageHeader>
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
                <button aria-pressed={filter === "due"} onClick={() => setFilter("due")} title="Notes due for review: their review date has passed">
                  Due{dueCount > 0 && filter !== "due" ? ` (${dueCount})` : ""}
                </button>
              </span>
            </div>
            {notes === null && <p className="muted">Loading…</p>}
            {notes?.length === 0 && (
              <p className="muted">
                {query ? "Nothing matches." : filter === "due" ? "Nothing is due for review." : "No notes yet. Write one here, or from a device's page: how to rebuild it, where its manual is, what to do when it fails."}
              </p>
            )}
            <ul className="plain note-items">
              {notes?.map((n) => (
                <li key={n.id}>
                  <a className={`note-item ${n.id === id ? "selected" : ""}`} href={href({ page: "notes", id: n.id, q: query || undefined })}>
                    <span className="note-item-head">
                      <span className={`badge ${n.kind === "runbook" ? "badge-runbook" : ""}`}>{kindLabel[n.kind]}</span>
                      <strong>{n.title}</strong>
                      {n.due && <span className="badge badge-due">Due for review</span>}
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
          {creating && (
            <NoteEditor
              key={`${subject}|${title ?? ""}`}
              subject={subject}
              title={title}
              targets={targets}
              onSaved={(n) => (load(), reloadTargets(), navigate({ page: "notes", id: n.id }, true))}
              onStored={() => (load(), reloadTargets())}
              onCancel={() => history.back()}
            />
          )}
          {open && !creating && (
            <NoteView
              key={id}
              id={id}
              maxFile={maxFile}
              targets={targets}
              onChanged={() => (load(), reloadTargets())}
              onLoggedOut={onLoggedOut}
            />
          )}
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

/** Writes a new note, or edits one (note set). Every save is a version, so it saves when it's left (Done, another
 *  page, the tab hidden or closed), not after each pause; meanwhile what's written is a draft in this browser
 *  (decision 0075). */
function NoteEditor({
  subject,
  note,
  title: firstTitle,
  targets,
  onSaved,
  onStored,
  onCancel,
}: {
  subject?: string;
  note?: Note;
  title?: string;
  targets: LinkTargets | null;
  /** Done: saved, close the editor. */
  onSaved: (n: Note) => void;
  /** Saved without Done (the editor was left): the list is out of date. */
  onStored: (n: Note) => void;
  onCancel: () => void;
}) {
  const [subj, setSubj] = useState(note?.subject ?? subject ?? "");
  const [kind, setKind] = useState<NoteKind>(note?.kind ?? "note");
  const [title, setTitle] = useState(note?.title ?? firstTitle ?? "");
  const [body, setBody] = useState(note?.body ?? "");
  const [review, setReview] = useState(note?.review_every ?? 0);
  const [tpl, setTpl] = useState("");
  const [tab, setTab] = useState<"write" | "preview">("write");
  const [err, setErr] = useState("");
  const links = useMemo(() => makeResolver(targets), [targets]);
  const value = { subject: subj, kind, title, body, review_every: review };
  const valueRef = useRef(value);
  valueRef.current = value;
  const idRef = useRef(note?.id ?? 0);
  const verRef = useRef(note?.version);
  const discarded = useRef(false);
  const lastSaved = useRef<Note | undefined>(note);
  const storedRef = useRef(onStored);
  storedRef.current = onStored;
  const draft = useDraft(note ? `note:${note.id}` : `note-new:${subject ?? ""}`, value, (d) => {
    setSubj(d.subject);
    setKind(d.kind);
    setTitle(d.title);
    setBody(d.body);
    setReview(d.review_every);
  });
  const draftClear = useRef(draft.clear);
  draftClear.current = draft.clear;
  const saver = useAutosave(async () => {
    const v = valueRef.current;
    if (discarded.current || !v.title.trim()) return; // no title yet: the draft keeps it
    const n = idRef.current ? await api.saveNote(idRef.current, { ...v, version: verRef.current }) : await api.addNote(v);
    idRef.current = n.id;
    verRef.current = n.version;
    lastSaved.current = n;
    draftClear.current();
    storedRef.current(n);
  });
  const first = useRef(JSON.stringify(value));
  const json = JSON.stringify(value);
  const queue = saver.queue;
  useEffect(() => {
    if (json !== first.current) queue(-1); // saved when the editor is left
  }, [json, queue]);

  // A template only fills in a start: the title if it's still empty (or the
  // last template's), the text, the kind. Written text isn't replaced unasked.
  const applyTemplate = (tid: string) => {
    const all = noteTemplates(new Date().toISOString().slice(0, 10));
    const t = all.find((x) => x.id === tid);
    const prev = all.find((x) => x.id === tpl);
    const untouched = body.trim() === "" || (prev !== undefined && body === prev.body);
    if (!untouched && !window.confirm("Replace what you've written with this template?")) return;
    setTpl(tid);
    if (!t) {
      setBody("");
      if (prev && title === prev.title) setTitle("");
      return;
    }
    setKind(t.kind);
    setBody(t.body);
    if (!title.trim() || (prev && title === prev.title)) setTitle(t.title);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!title.trim()) {
      setErr("A note needs a title. What you wrote is kept.");
      return;
    }
    setErr("");
    await saver.flush();
    if (saver.dirty()) return;
    if (lastSaved.current) onSaved(lastSaved.current);
    else onCancel();
  };
  const discard = () => {
    const changed = json !== first.current;
    if (changed && !window.confirm(note ? "Forget the changes you made?" : "Forget this note?")) return;
    discarded.current = true;
    draft.clear();
    onCancel();
  };

  return (
    <form ref={revealOnPhone} className="card note-editor" onSubmit={submit}>
      <h3>{note ? "Edit" : "New note"}</h3>
      {draft.restored && (
        <DraftNote
          onDiscard={() => {
            draft.clear();
            setSubj(note?.subject ?? subject ?? "");
            setKind(note?.kind ?? "note");
            setTitle(note?.title ?? firstTitle ?? "");
            setBody(note?.body ?? "");
            setReview(note?.review_every ?? 0);
          }}>
          Put back what you wrote last time and didn't save.
        </DraftNote>
      )}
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
      {!note && (
        <label>
          Start from
          <select value={tpl} onChange={(e) => applyTemplate(e.target.value)} aria-label="Start from a template">
            <option value="">A blank note</option>
            {noteTemplates("").map((t) => (
              <option key={t.id} value={t.id}>
                {t.label}
              </option>
            ))}
          </select>
        </label>
      )}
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
        <LinkTextarea
          value={body}
          onChange={setBody}
          targets={targets}
          label="Text (Markdown)"
          placeholder={"Markdown: # headings, **bold**, - lists, 1. steps, - [ ] checklists, `code`, ```blocks```, | tables |, [[links]]"}
        />
      ) : (
        <div className="note-preview">{body.trim() ? <Markdown text={body} links={links} /> : <p className="muted">Nothing to preview.</p>}</div>
      )}
      <label className="note-review-pick">
        Read it again
        <select value={review} onChange={(e) => setReview(Number(e.target.value))} aria-label="How often to review this note">
          {[0, 3, 6, 12].map((m) => (
            <option key={m} value={m}>
              {reviewLabel[m]}
            </option>
          ))}
        </select>
        <span className="small muted">{review ? "It's flagged when that long has passed since it was last changed or reviewed." : "No reminder."}</span>
      </label>
      <p className="small muted">
        <Icon name="lock" size={14} /> Never write passwords or keys here: write where they're kept (a password manager entry).
      </p>
      {err && <p className="error">{err}</p>}
      <div className="row-actions">
        <button className="primary" type="submit" disabled={saver.state === "saving"}>
          Done
        </button>
        <button type="button" onClick={discard} title={note ? "Close without saving the changes" : "Close without keeping this note"}>
          {note ? "Discard changes" : "Discard"}
        </button>
        <SaveStatus state={saver.state} error={saver.error} />
        <span className="muted small">{title.trim() ? "Saved when you leave it, as a new version" : "Kept here until it has a title"}</span>
      </div>
    </form>
  );
}

/** One note: read, edit, versions, files. */
function NoteView({
  id,
  maxFile,
  targets,
  onChanged,
  onLoggedOut,
}: {
  id: number;
  maxFile: number;
  targets: LinkTargets | null;
  onChanged: () => void;
  onLoggedOut: () => void;
}) {
  const [n, setN] = useState<Note | null>(null);
  const [changes, setChanges] = useState<NoteChanges | null>(null);
  const links = useMemo(() => makeResolver(targets), [targets]);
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

  // What changed on the device since the note was written (M29).
  const changeKey = n ? `${n.id}/${n.version}/${n.reviewed_at}/${n.device_id ?? ""}/${n.subject_gone ? 1 : 0}` : "";
  useEffect(() => {
    setChanges(null);
    if (!n?.device_id || n.subject_gone) return;
    let live = true;
    api
      .noteChanges(n.id)
      .then((c) => live && setChanges(c))
      .catch(() => undefined); // the note reads fine without it
    return () => {
      live = false;
    };
  }, [changeKey]);

  if (err) return <section className="card">{<p className="error">{err}</p>}</section>;
  if (!n) return <section className="card muted">Loading…</section>;
  if (editing)
    return (
      <NoteEditor
        note={n}
        targets={targets}
        onSaved={(x) => (setN(x), setEditing(false), setVersions(null), onChanged())}
        onStored={(x) => (x.id === id && setN(x), setVersions(null), onChanged())}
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
  const markReviewed = async () => {
    try {
      setN(await api.noteReviewed(id));
      onChanged();
    } catch (e) {
      setErr(errText(e, "Could not mark it reviewed."));
    }
  };
  const remove = async () => {
    if (!window.confirm(`Delete “${n.title}”, its ${n.version} version${n.version === 1 ? "" : "s"} and its files? This can't be undone.`)) return;
    try {
      await api.removeNote(id);
      onChanged();
      closeTo({ page: "notes" });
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
      {!old && n.review_every > 0 && (
        <p className={`small note-review ${n.due ? "due" : "muted"}`}>
          {n.due && <span className="badge badge-due">Due for review</span>} Read again {reviewLabel[n.review_every]?.toLowerCase()}: last changed or reviewed{" "}
          {timeAgo(n.reviewed_at)}, {n.due ? "was due" : "due"} {day(n.due_at)}.{" "}
          <button className={n.due ? "primary" : ""} onClick={() => void markReviewed()} title="You read it again and it's still right">
            Mark reviewed
          </button>
        </p>
      )}
      {!old && changes && <ChangesSince c={changes} />}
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
                {dateTime(new Date(v.at))}
                {v.author ? ` · ${v.author}` : ""} · {fileSize(v.size)}
                {v.title !== n.title ? ` · “${v.title}”` : ""}
              </span>
            </li>
          ))}
        </ol>
      )}
      {shown.body?.trim() ? <Markdown text={shown.body} links={links} /> : <p className="muted">No text.</p>}

      {!old && (
        <section className="note-linked">
          <h4>Linked from</h4>
          {!n.linked_from?.length ? (
            <p className="small muted">No other note links here. Link to it from another with [[ in the editor.</p>
          ) : (
            <ul className="plain">
              {n.linked_from.map((f) => (
                <li key={f.id}>
                  <span className={`badge ${f.kind === "runbook" ? "badge-runbook" : ""}`}>{kindLabel[f.kind]}</span>{" "}
                  <a href={href({ page: "notes", id: f.id })}>{f.title}</a>
                  <span className="small muted">
                    {" "}
                    · <About n={f} lower />
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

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

/** What changed on a note's device since the note was last edited or reviewed. */
export function ChangesSince({ c }: { c: NoteChanges }) {
  const since = timeAgo(c.since);
  if (c.total === 0)
    return (
      <p className="small muted note-changes">
        Nothing has changed on {c.device_name} since this note was last edited or reviewed ({since}).
      </p>
    );
  const parts = Object.entries(c.counts)
    .filter(([, n]) => (n ?? 0) > 0)
    .map(([k, n]) => `${n} ${categoryWord[k]?.[n === 1 ? 0 : 1] ?? k}`);
  const to = new Date(Date.now() + 864e5).toISOString();
  return (
    <div className="callout callout-warn small note-changes">
      <p>
        <strong>
          {c.total} {c.total === 1 ? "change" : "changes"}
        </strong>{" "}
        on {c.device_name} since this note was last edited or reviewed ({since}): {parts.join(", ")}. Is it still right?
      </p>
      <ul className="plain">
        {c.items.map((e, i) => (
          <li key={i}>
            <span className="muted">{timeAgo(e.ts)}</span> {e.summary}
            {e.device_id !== c.device_id && <span className="muted"> ({e.device_name})</span>}
          </li>
        ))}
      </ul>
      {c.total > c.items.length && <p className="muted">…and {c.total - c.items.length} more.</p>}
      <a href={href({ page: "logs", q: new URLSearchParams({ device: c.device_id, from: c.since, to }).toString() })}>All changes to {c.device_name}</a>
    </div>
  );
}
