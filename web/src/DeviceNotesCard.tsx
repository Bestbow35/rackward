// A device's notes and runbooks and where its credentials are kept (M22,
// decision 0037), on its page. Writing a note opens the Notes page.
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, type CredentialRef, type Note } from "./api";
import { Icon } from "./Icons";
import { SaveStatus, useSavedValue } from "./autosave";
import { kindLabel } from "./NotesPage";
import { href } from "./route";
import { timeAgo } from "./time";
import { forAdmins } from "./role";

// Places offered before any has been used; "Somewhere else…" takes any other.
const places = ["Password manager", "Encrypted file", "Printed sheet in a safe"];
const other = "\u0000other"; // not a location anyone can type

export const DeviceNotesCard = forAdmins(NotesCard);
function NotesCard({ deviceId }: { deviceId: string }) {
  const [notes, setNotes] = useState<Note[] | null>(null);
  const [mentioned, setMentioned] = useState<Note[]>([]); // notes about something else that link here (M29)
  const [cred, setCred] = useState<CredentialRef | null>(null);
  const [editing, setEditing] = useState(false);
  const [used, setUsed] = useState<string[]>([]); // locations recorded anywhere in the lab
  const [choice, setChoice] = useState("");
  const [text, setText] = useState("");
  const [err, setErr] = useState("");
  const subject = `device:${deviceId}`;

  const load = useCallback(() => {
    api
      .notes({ device: deviceId })
      .then((r) => {
        setNotes(r.notes ?? []);
        setMentioned(r.mentioned ?? []);
        setCred((r.credentials ?? []).find((c) => c.subject === subject) ?? null);
      })
      .catch(() => setNotes([]));
  }, [deviceId, subject]);
  useEffect(load, [load]);

  const edit = () => {
    saver.reset(cred?.location ?? ""); // what's stored now counts as saved
    setChoice(cred?.location ?? "");
    setText("");
    setEditing(true);
    api
      .notes({ lab: true })
      .then((r) => setUsed([...new Set((r.credentials ?? []).map((c) => c.location))].sort((a, b) => a.localeCompare(b))))
      .catch(() => setUsed([]));
  };
  // The current location is listed even before the others have loaded.
  const mine = cred && !used.includes(cred.location) ? [cred.location, ...used] : used;
  const common = places.filter((p) => !mine.includes(p));

  // Saves by itself: a pick at once, typed text a moment after typing stops (decision 0075).
  const where = choice === other ? text.trim() : choice;
  const saver = useSavedValue(
    where,
    async (w) => {
      await api.setCredentials(subject, w);
      setErr("");
      load();
    },
    { delay: choice === other ? 900 : 0, enabled: editing, valid: (w) => choice !== other || w !== "" },
  );
  const save = async (e: FormEvent) => {
    e.preventDefault();
    await saver.flush();
    if (saver.state !== "error") setEditing(false);
  };

  if (!notes) return null;
  return (
    <section className="card dev-notes">
      <h3>
        <a href={href({ page: "notes" })}>Notes &amp; runbooks</a>
      </h3>
      <div className="dev-cred">
        <span className="small muted">
          <Icon name="lock" size={14} /> Credentials kept in
        </span>
        {editing ? (
          <form onSubmit={save} className="dev-cred-form">
            <select
              value={choice}
              onChange={(e) => setChoice(e.target.value)}
              aria-label="Where the credentials are kept"
              autoFocus
            >
              <option value="">Not recorded</option>
              {mine.length > 0 && (
                <optgroup label="Already used">
                  {mine.map((l) => (
                    <option key={l} value={l}>
                      {l}
                    </option>
                  ))}
                </optgroup>
              )}
              {common.length > 0 && (
                <optgroup label="Common places">
                  {common.map((l) => (
                    <option key={l} value={l}>
                      {l}
                    </option>
                  ))}
                </optgroup>
              )}
              <option value={other}>Somewhere else…</option>
            </select>
            {choice === other && (
              <input
                value={text}
                onChange={(e) => setText(e.target.value)}
                placeholder="Password manager › Lab › this device"
                aria-label="Describe where the credentials are kept"
                maxLength={500}
                required
                autoFocus
              />
            )}
            <button className="primary" type="submit">
              Done
            </button>
            <SaveStatus state={saver.state} error={saver.error} />
            <span className="small muted">Where they're kept, never the password itself.</span>
            {err && <span className="small bad">{err}</span>}
          </form>
        ) : (
          <span>
            {cred ? <strong>{cred.location}</strong> : <span className="muted">not recorded</span>}{" "}
            <button className="linklike small" onClick={edit}>
              {cred ? "Change" : "Add"}
            </button>
          </span>
        )}
      </div>
      {notes.length > 0 && (
        <ul className="plain dev-note-list">
          {notes.map((n) => (
            <li key={n.id}>
              <span className={`badge ${n.kind === "runbook" ? "badge-runbook" : ""}`}>{kindLabel[n.kind]}</span>{" "}
              <a href={href({ page: "notes", id: n.id })}>{n.title}</a>
              {n.due && (
                <>
                  {" "}
                  <span className="badge badge-due">Due for review</span>
                </>
              )}
              <span className="small muted">
                {n.subject.startsWith("service:") ? ` · ${n.subject_name}` : ""} · {timeAgo(n.updated_at)}
                {n.attachments.length > 0 ? ` · ${n.attachments.length} file${n.attachments.length === 1 ? "" : "s"}` : ""}
              </span>
            </li>
          ))}
        </ul>
      )}
      {mentioned.length > 0 && (
        <div className="dev-mentions">
          <span className="small muted">Mentioned in</span>
          <ul className="plain dev-note-list">
            {mentioned.map((n) => (
              <li key={n.id}>
                <span className={`badge ${n.kind === "runbook" ? "badge-runbook" : ""}`}>{kindLabel[n.kind]}</span>{" "}
                <a href={href({ page: "notes", id: n.id })}>{n.title}</a>
                <span className="small muted">
                  {n.subject_name ? ` · about ${n.subject_name}` : " · whole lab"} · {timeAgo(n.updated_at)}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
      <p className="small">
        <a href={href({ page: "notes", subject })}>Write a note or runbook</a>
        {notes.length === 0 && <span className="muted"> — how to rebuild it, where its manual is, what to do when it fails.</span>}
      </p>
    </section>
  );
}
