// Notes and runbooks (M22, decision 0037): Markdown about a device, a service
// or the whole lab, every save kept as a version, files attached (manuals,
// invoices). Searchable. The recovery plan includes them. Since M29 (decision
// 0057) notes link to each other, to devices and to services; each shows what
// links to it; and a note can ask to be read again every few months.
import { dateLocale, tc, tn, tr } from "./i18n";
import { rich } from "./rich";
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

export const kindLabel: Record<NoteKind, string> = { note: tr("Note"), runbook: tr("Runbook") };

export function fileSize(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1 << 20) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`;
  const mb = n / (1 << 20);
  return `${Number.isInteger(mb) ? mb : mb.toFixed(1)} MB`;
}

function errText(x: unknown, fallback: string): string {
  return x instanceof HttpError ? x.message : fallback;
}

const reviewLabel: Record<number, string> = { 0: tr("Never"), 3: tr("Every 3 months"), 6: tr("Every 6 months"), 12: tr("Every 12 months") };

const day = (iso?: string) => (iso ? new Date(iso).toLocaleDateString(dateLocale) : "");

const categoryWord: Record<string, (n: number) => string> = {
  config: (n) => tn(n, "{n} config change", "{n} config changes"),
  version: (n) => tn(n, "{n} update", "{n} updates"),
  link: (n) => tn(n, "{n} cable change", "{n} cable changes"),
  address: (n) => tn(n, "{n} address change", "{n} address changes"),
  guest: (n) => tn(n, "{n} guest added or removed", "{n} guests added or removed"),
};

/** What a note is about, as a link. */
function About({ n, lower }: { n: Note; lower?: boolean }) {
  if (!n.subject) return <span className="muted">{lower ? tr("the whole lab") : tr("Whole lab")}</span>;
  if (n.device_id && !n.subject_gone)
    return (
      <a href={href({ page: "device", id: n.device_id })} onClick={(e) => e.stopPropagation()}>
        {n.subject_name}
      </a>
    );
  return (
    <span className="muted" title={tr("Not in the inventory now")}>
      {n.subject_name} {tr("(gone)")}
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
        else setErr(errText(x, tr("Could not load the notes.")));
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
          title={tr("Notes and runbooks")}
          sub={
            <>
              {rich("Markdown about a device, a service or the whole lab. Every save is kept; the {plan} includes them all.", {
                plan: <a href={href({ page: "recovery" })}>{tr("recovery plan")}</a>,
              })}
            </>
          }
        >
          <a className="button" href={notesExportURL} download title={tr("Every note as Markdown files in a zip, with their attachments: readable without Rackward")}>
            <Icon name="download" size={16} /> {tr("Export")}
          </a>
          <button className="primary" onClick={() => navigate({ page: "notes", subject: "" })}>
            {tr("New note")}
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
                  placeholder={tr("Search notes, runbooks and file names")}
                  aria-label={tr("Search notes")}
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </label>
              <span className="seg" role="group" aria-label={tr("Show")}>
                <button aria-pressed={filter === "all"} onClick={() => setFilter("all")}>
                  {tc("notes", "All")}
                </button>
                <button aria-pressed={filter === "runbook"} onClick={() => setFilter("runbook")}>
                  {tr("Runbooks")}
                </button>
                <button aria-pressed={filter === "lab"} onClick={() => setFilter("lab")}>
                  {tr("Whole lab")}
                </button>
                <button aria-pressed={filter === "due"} onClick={() => setFilter("due")} title={tr("Notes due for review: their review date has passed")}>
                  {tr("Due")}{dueCount > 0 && filter !== "due" ? ` (${dueCount})` : ""}
                </button>
              </span>
            </div>
            {notes === null && <p className="muted">{tr("Loading…")}</p>}
            {notes?.length === 0 && (
              <p className="muted">
                {query ? tr("Nothing matches.") : filter === "due" ? tr("Nothing is due for review.") : tr("No notes yet. Write one here, or from a device's page: how to rebuild it, where its manual is, what to do when it fails.")}
              </p>
            )}
            <ul className="plain note-items">
              {notes?.map((n) => (
                <li key={n.id}>
                  <a className={`note-item ${n.id === id ? "selected" : ""}`} href={href({ page: "notes", id: n.id, q: query || undefined })}>
                    <span className="note-item-head">
                      <span className={`badge ${n.kind === "runbook" ? "badge-runbook" : ""}`}>{kindLabel[n.kind]}</span>
                      <strong>{n.title}</strong>
                      {n.due && <span className="badge badge-due">{tr("Due for review")}</span>}
                    </span>
                    <span className="small muted">
                      <About n={n} /> · {timeAgo(n.updated_at)}
                      {n.attachments.length > 0 && " · " + tn(n.attachments.length, "{n} file", "{n} files")}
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
      [tr("Infrastructure"), infra],
      [tr("Guests and containers"), guests],
      [tr("Clients"), clients],
    ] as const;
  }, [devs]);
  const known = value === "" || value.startsWith("service:") || devs.some((d) => `device:${d.id}` === value);
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} aria-label={tr("About")}>
      <option value="">{tr("The whole lab")}</option>
      {!known && <option value={value}>{value}</option>}
      {value.startsWith("service:") && <option value={value}>{tr("This service")}</option>}
      {groups.map(
        ([label, list]) =>
          list.length > 0 && (
            <optgroup key={label} label={label}>
              {list.map((d) => (
                <option key={d.id} value={`device:${d.id}`}>
                  {d.name}
                  {d.present ? "" : " " + tr("(gone)")}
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
    if (!untouched && !window.confirm(tr("Replace what you've written with this template?"))) return;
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
      setErr(tr("A note needs a title. What you wrote is kept."));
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
    if (changed && !window.confirm(note ? tr("Forget the changes you made?") : tr("Forget this note?"))) return;
    discarded.current = true;
    draft.clear();
    onCancel();
  };

  return (
    <form ref={revealOnPhone} className="card note-editor" onSubmit={submit}>
      <h3>{note ? tr("Edit") : tr("New note")}</h3>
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
          {tr("Put back what you wrote last time and didn't save.")}
        </DraftNote>
      )}
      <div className="note-meta-row">
        <label>
          {tr("About")}
          <SubjectPicker value={subj} onChange={setSubj} />
        </label>
        <span className="seg" role="group" aria-label={tr("Kind")}>
          <button type="button" aria-pressed={kind === "note"} onClick={() => setKind("note")}>
            {tr("Note")}
          </button>
          <button type="button" aria-pressed={kind === "runbook"} onClick={() => setKind("runbook")}>
            {tr("Runbook")}
          </button>
        </span>
      </div>
      {!note && (
        <label>
          {tr("Start from")}
          <select value={tpl} onChange={(e) => applyTemplate(e.target.value)} aria-label={tr("Start from a template")}>
            <option value="">{tr("A blank note")}</option>
            {noteTemplates("").map((t) => (
              <option key={t.id} value={t.id}>
                {t.label}
              </option>
            ))}
          </select>
        </label>
      )}
      <label>
        {tr("Title")}
        <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} required placeholder={kind === "runbook" ? tr("Replace a failed disk") : tr("Where the manual is")} />
      </label>
      <div className="seg note-tabs" role="tablist" aria-label={tr("Editor")}>
        <button type="button" role="tab" aria-selected={tab === "write"} aria-pressed={tab === "write"} onClick={() => setTab("write")}>
          {tr("Write")}
        </button>
        <button type="button" role="tab" aria-selected={tab === "preview"} aria-pressed={tab === "preview"} onClick={() => setTab("preview")}>
          {tr("Preview")}
        </button>
      </div>
      {tab === "write" ? (
        <LinkTextarea
          value={body}
          onChange={setBody}
          targets={targets}
          label={tr("Text (Markdown)")}
          placeholder={tr("Markdown: # headings, **bold**, - lists, 1. steps, - [ ] checklists, `code`, ```blocks```, | tables |, [[links]]")}
        />
      ) : (
        <div className="note-preview">{body.trim() ? <Markdown text={body} links={links} /> : <p className="muted">{tr("Nothing to preview.")}</p>}</div>
      )}
      <label className="note-review-pick">
        {tr("Read it again")}
        <select value={review} onChange={(e) => setReview(Number(e.target.value))} aria-label={tr("How often to review this note")}>
          {[0, 3, 6, 12].map((m) => (
            <option key={m} value={m}>
              {reviewLabel[m]}
            </option>
          ))}
        </select>
        <span className="small muted">{review ? tr("It's flagged when that long has passed since it was last changed or reviewed.") : tr("No reminder.")}</span>
      </label>
      <p className="small muted">
        <Icon name="lock" size={14} /> {tr("Never write passwords or keys here: write where they're kept (a password manager entry).")}
      </p>
      {err && <p className="error">{err}</p>}
      <div className="row-actions">
        <button className="primary" type="submit" disabled={saver.state === "saving"}>
          {tr("Done")}
        </button>
        <button type="button" onClick={discard} title={note ? tr("Close without saving the changes") : tr("Close without keeping this note")}>
          {note ? tr("Discard changes") : tr("Discard")}
        </button>
        <SaveStatus state={saver.state} error={saver.error} />
        <span className="muted small">{title.trim() ? tr("Saved when you leave it, as a new version") : tr("Kept here until it has a title")}</span>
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
        else setErr(errText(x, tr("Could not load the note.")));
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
  if (!n) return <section className="card muted">{tr("Loading…")}</section>;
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
      .catch((x: unknown) => setErr(errText(x, tr("Could not load the versions."))));
  };
  const openVersion = (v: number) => {
    if (v === n.version) return setOld(null);
    api
      .noteVersion(id, v)
      .then(setOld)
      .catch((x: unknown) => setErr(errText(x, tr("Could not load that version."))));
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
      setErr(errText(e, tr("Could not restore it.")));
    }
  };
  const markReviewed = async () => {
    try {
      setN(await api.noteReviewed(id));
      onChanged();
    } catch (e) {
      setErr(errText(e, tr("Could not mark it reviewed.")));
    }
  };
  const remove = async () => {
    if (!window.confirm(tn(n.version, "Delete “{title}”, its {n} version and its files? This can't be undone.", "Delete “{title}”, its {n} versions and its files? This can't be undone.", { title: n.title }))) return;
    try {
      await api.removeNote(id);
      onChanged();
      closeTo({ page: "notes" });
    } catch (e) {
      setErr(errText(e, tr("Could not delete it.")));
    }
  };
  const onFile = async (f: File | undefined) => {
    if (!f) return;
    if (f.size > maxFile) return setUpload(tr("{name} is {size}: files can be up to {max}.", { name: f.name, size: fileSize(f.size), max: fileSize(maxFile) }));
    setUpload(tr("Uploading {name}…", { name: f.name }));
    try {
      await uploadAttachment(id, f);
      setUpload("");
      load();
      onChanged();
    } catch (e) {
      setUpload(errText(e, tr("Could not upload it.")));
    } finally {
      if (fileRef.current) fileRef.current.value = "";
    }
  };
  const removeFile = async (aid: number, name: string) => {
    if (!window.confirm(tr("Remove {name} from this note?", { name }))) return;
    try {
      await api.removeAttachment(aid);
      load();
    } catch (e) {
      setErr(errText(e, tr("Could not remove it.")));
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
            {rich("About {subject} · version {version}, {when}", {
              subject: <About n={n} lower />,
              version: old ? tr("{version} of {total}", { version: old.version, total: n.version }) : n.version,
              when: timeAgo(old?.at ?? n.updated_at),
            })}
            {(old?.author ?? n.updated_by) ? " " + tr("by {author}", { author: old?.author ?? n.updated_by ?? "" }) : ""}
          </p>
        </div>
        <div className="row-actions">
          {!old && (
            <button onClick={() => setEditing(true)}>
              <Icon name="edit" size={16} /> {tr("Edit")}
            </button>
          )}
          <button onClick={showVersions} aria-pressed={!!versions}>
            {tr("History")}
          </button>
          {!old && (
            <button className="danger" onClick={() => void remove()} title={tr("Delete this note")}>
              <Icon name="trash" size={16} />
            </button>
          )}
        </div>
      </div>
      {!old && n.review_every > 0 && (
        <p className={`small note-review ${n.due ? "due" : "muted"}`}>
          {n.due && <span className="badge badge-due">{tr("Due for review")}</span>} {tr("Read again {interval}: last changed or reviewed {when}, {due}.", {
            interval: reviewLabel[n.review_every]?.toLowerCase() ?? "", when: timeAgo(n.reviewed_at),
            due: n.due ? tr("was due {date}", { date: day(n.due_at) }) : tr("due {date}", { date: day(n.due_at) }),
          })}{" "}
          <button className={n.due ? "primary" : ""} onClick={() => void markReviewed()} title={tr("You read it again and it's still right")}>
            {tr("Mark reviewed")}
          </button>
        </p>
      )}
      {!old && changes && <ChangesSince c={changes} />}
      {n.secret_warning && !old && (
        <p className="callout callout-warn small">
          {tr("This note looks like it holds a password or key. Rackward keeps every version, so remove it, save, and write where the secret is kept instead.")}
        </p>
      )}
      {old && (
        <p className="callout small">
          {rich("You're looking at version {version}. {restore} (saved as version {next}) or {back}.", {
            version: old.version, next: n.version + 1,
            restore: <button className="linklike" onClick={() => void restore()}>{tr("Restore it")}</button>,
            back: <button className="linklike" onClick={() => setOld(null)}>{tr("back to the latest")}</button>,
          })}
        </p>
      )}
      {versions && (
        <ol className="plain note-versions small">
          {versions.map((v) => (
            <li key={v.version}>
              <button className="linklike" aria-current={(old ? old.version : n.version) === v.version} onClick={() => openVersion(v.version)}>
                {tr("Version {version}", { version: v.version })}
              </button>{" "}
              <span className="muted">
                {dateTime(new Date(v.at), undefined, dateLocale)}
                {v.author ? ` · ${v.author}` : ""} · {fileSize(v.size)}
                {v.title !== n.title ? ` · “${v.title}”` : ""}
              </span>
            </li>
          ))}
        </ol>
      )}
      {shown.body?.trim() ? <Markdown text={shown.body} links={links} /> : <p className="muted">{tr("No text.")}</p>}

      {!old && (
        <section className="note-linked">
          <h4>{tr("Linked from")}</h4>
          {!n.linked_from?.length ? (
            <p className="small muted">{tr("No other note links here. Link to it from another with [[ in the editor.")}</p>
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
          <h4>{tr("Files")}</h4>
          {n.attachments.length === 0 && <p className="small muted">{tr("Manuals, invoices, photos of the label: anything you'd want next to this note.")}</p>}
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
                    {tr("Open")}
                  </a>
                )}
                <button className="linklike small" onClick={() => void removeFile(a.id, a.name)}>
                  {tr("Remove")}
                </button>
              </li>
            ))}
          </ul>
          <label className="button file-pick">
            {tr("Attach a file…")}
            <input ref={fileRef} type="file" onChange={(e) => void onFile(e.target.files?.[0])} />
          </label>
          <span className="small muted"> {tr("up to {size}", { size: fileSize(maxFile) })}</span>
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
        {tr("Nothing has changed on {device} since this note was last edited or reviewed ({since}).", { device: c.device_name, since })}
      </p>
    );
  const parts = Object.entries(c.counts)
    .filter(([, n]) => (n ?? 0) > 0)
    .map(([k, n]) => categoryWord[k]?.(n ?? 0) ?? `${n} ${k}`);
  const to = new Date(Date.now() + 864e5).toISOString();
  return (
    <div className="callout callout-warn small note-changes">
      <p>
        {rich("{changes} on {device} since this note was last edited or reviewed ({since}): {parts}. Is it still right?", {
          changes: <strong>{tn(c.total, "{n} change", "{n} changes")}</strong>,
          device: c.device_name, since, parts: parts.join(", "),
        })}
      </p>
      <ul className="plain">
        {c.items.map((e, i) => (
          <li key={i}>
            <span className="muted">{timeAgo(e.ts)}</span> {e.summary}
            {e.device_id !== c.device_id && <span className="muted"> ({e.device_name})</span>}
          </li>
        ))}
      </ul>
      {c.total > c.items.length && <p className="muted">{tn(c.total - c.items.length, "…and {n} more.", "…and {n} more.")}</p>}
      <a href={href({ page: "logs", q: new URLSearchParams({ device: c.device_id, from: c.since, to }).toString() })}>{tr("All changes to {device}", { device: c.device_name })}</a>
    </div>
  );
}
