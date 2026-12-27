// Users and access (decision 0145): connect a program, the users, signing in with another app (0146), and the API tokens.
// For admins only.
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, HttpError, type SignInApp, type TokenList, type User, type UserEdit, type UserList } from "./api";
import { ApiTokens } from "./ApiTokens";
import { ConnectProgram } from "./ConnectProgram";
import { Toggle } from "./HomeDrawer";
import { Icon } from "./Icons";
import { PageBar, PageHeader } from "./Shell";
import { SignInAppCard } from "./SignInApp";
import { timeAgo } from "./time";

export function UsersPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [users, setUsers] = useState<UserList | null>(null);
  const [tokens, setTokens] = useState<TokenList | null>(null);
  const [app, setApp] = useState<SignInApp | null>(null);
  const [err, setErr] = useState("");
  const load = useCallback(() => {
    Promise.all([api.users(), api.tokens(), api.signInApp()])
      .then(([u, t, a]) => (setUsers(u), setTokens(t), setApp(a), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : "Could not load the users.");
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);

  return (
    <div className="page">
      <PageBar />
      <main className="page-body st">
        <PageHeader title="Users and access" sub="Who can look at Rackward, and which programs read it." />
        {err && (
          <p className="error" role="alert">
            {err}
          </p>
        )}
        {users && !users.enabled && (
          <p className="callout">
            <Icon name="info" size={16} />
            <span>
              This server has no login (<code>server.auth</code> is <code>none</code>), so it has no users: everyone who can reach it can
              change everything. Set <code>server.auth: password</code> in <code>config.yaml</code> and restart Rackward to add view-only users.
            </span>
          </p>
        )}
        {users && tokens && (
          <>
            <ConnectProgram users={users} tokens={tokens} onMade={load} />
            {users.enabled && <Users list={users} reload={load} />}
            {app?.available && <SignInAppCard app={app} reload={load} />}
            <ApiTokens list={tokens} users={users.users} admin={users.admin || "admin"} reload={load} />
          </>
        )}
      </main>
    </div>
  );
}

function Users({ list, reload }: { list: UserList; reload: () => void }) {
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState(0);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const password = list.mode === "password"; // else the reverse proxy signs people in

  const run = async (what: () => Promise<unknown>): Promise<boolean> => {
    setBusy(true);
    setErr("");
    try {
      await what();
      return true;
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not reach the server.");
      return false;
    } finally {
      setBusy(false);
      reload();
    }
  };
  const remove = (u: User) => {
    const also = u.tokens > 0 ? ` ${u.tokens === 1 ? "Its token stops" : `Its ${u.tokens} tokens stop`} working at once.` : "";
    if (window.confirm(`Delete "${u.name}"?${also} To stop it for a while, switch it off instead.`)) void run(() => api.removeUser(u.id));
  };

  return (
    <section className="card tok" aria-labelledby="uac-users">
      <div className="st-head">
        <h3 id="uac-users">Users</h3>
        <button className="primary" onClick={() => (setAdding(!adding), setEditing(0))} aria-expanded={adding} disabled={list.users.length >= list.max}>
          <Icon name="plus" size={15} /> Add a view-only user
        </button>
      </div>
      <p className="muted small tok-intro">
        A view-only user opens every page about the lab and changes nothing. Notes, logs, config backups, the recovery plan, sources and this
        page stay closed. A camera on Home is visible to them.
        {!password &&
          " Your reverse proxy signs people in, so the users here only hold tokens. To let some people only look, set server.proxy_groups_header and server.proxy_admin_groups in config.yaml."}
      </p>
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
      {adding && (
        <UserForm password={password} busy={busy} onCancel={() => setAdding(false)}
          onSave={async (e) => (await run(() => api.addUser(e))) && setAdding(false)} />
      )}
      <table className="tbl tok-list">
        <thead>
          <tr>
            <th>Name</th>
            <th>Role</th>
            <th>Last sign-in</th>
            <th>Tokens</th>
            <th>On</th>
            <th aria-label="Actions" />
          </tr>
        </thead>
        <tbody>
          {list.admin && (
            <tr>
              <td>
                <strong>{list.admin}</strong>
              </td>
              <td data-label="Role">admin</td>
              <td data-label="Last sign-in" className="muted">
                in the Logs
              </td>
              <td data-label="Tokens" />
              <td data-label="On">always</td>
              <td />
            </tr>
          )}
          {list.users.map((u) =>
            editing === u.id ? (
              <tr key={u.id}>
                <td colSpan={6}>
                  <UserForm user={u} password={password} group={list.admin_group} busy={busy} onCancel={() => setEditing(0)}
                    onSave={async (e) => (await run(() => api.saveUser(u.id, e))) && setEditing(0)} />
                </td>
              </tr>
            ) : (
              <tr key={u.id} className={u.enabled ? undefined : "muted"}>
                <td>
                  <strong>{u.name}</strong>
                  {u.via && <span className="muted small"> · via {u.via}</span>}
                  {u.comment && <span className="muted small"> · {u.comment}</span>}
                </td>
                <td data-label="Role">
                  {u.role === "admin" ? "admin" : "view-only"}
                  {u.stay && password && <span className="muted small"> · stays signed in</span>}
                </td>
                <td data-label="Last sign-in">
                  {u.waiting ? (
                    <span className="warn-text">waits for your OK</span>
                  ) : u.last_login_at ? (
                    timeAgo(u.last_login_at)
                  ) : (
                    <span className="muted">{u.password || u.via || !password ? "never" : "no password"}</span>
                  )}
                </td>
                <td data-label="Tokens">{u.tokens || "none"}</td>
                <td data-label="On">
                  <Toggle checked={u.enabled} onChange={(on) => void run(() => api.saveUser(u.id, { enabled: on }))}
                    title={u.enabled ? "Switch off: signed out, and the tokens stop working" : u.waiting ? "Switch on: they can sign in" : "Switch on: the tokens work again"}>
                    <span className="sr-only">{u.name} is on</span>
                  </Toggle>
                </td>
                <td className="tok-act">
                  <button className="linklike" onClick={() => (setEditing(u.id), setAdding(false))} disabled={busy}>
                    Edit
                  </button>{" "}
                  <button className="linklike danger" onClick={() => remove(u)} disabled={busy}>
                    Delete
                  </button>
                </td>
              </tr>
            ),
          )}
        </tbody>
      </table>
      {list.users.length === 0 && <p className="muted small">No other users yet.</p>}
    </section>
  );
}

/** Adding a user, or changing one: then only what changed is sent. */
function UserForm({ user, password, group, busy, onSave, onCancel }: {
  user?: User;
  /** The sign-in app's group that decides who is an admin. */
  group?: string;
  /** People sign in with a password here (not through a reverse proxy). */
  password: boolean;
  busy: boolean;
  onSave: (e: UserEdit) => void;
  onCancel: () => void;
}) {
  const [name, setName] = useState(user?.name ?? "");
  const [pw, setPw] = useState("");
  const [none, setNone] = useState(false);
  const [stay, setStay] = useState(!!user?.stay);
  const [comment, setComment] = useState(user?.comment ?? "");
  const [role, setRole] = useState<User["role"]>(user?.role ?? "viewer");
  const here = password && !user?.via; // the password is kept in Rackward
  const short = pw !== "" && pw.length < 8;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const out: UserEdit = {};
    if (name.trim() !== user?.name) out.name = name.trim();
    if (none) out.password = "";
    else if (pw) out.password = pw;
    if (user && role !== user.role) out.role = role;
    if (stay !== !!user?.stay) out.stay = stay;
    if (comment.trim() !== (user?.comment ?? "")) out.comment = comment.trim();
    onSave(out);
  };
  return (
    <form className="uac-form" onSubmit={submit}>
      <label>
        Name
        <input autoFocus autoComplete="off" maxLength={32} value={name} onChange={(e) => setName(e.target.value)} required />
      </label>
      {user?.via && (
        <label>
          Role
          <select value={role} disabled={!!group} onChange={(e) => setRole(e.target.value as User["role"])}>
            <option value="viewer">view-only</option>
            <option value="admin">admin</option>
          </select>
          <span className="muted small">
            {group ? `From the group ${group} in ${user.via}, at every sign-in.` : "An admin changes everything you can, this page too."}
          </span>
        </label>
      )}
      {here && (
        <label>
          {user?.password ? "New password" : "Password"}
          <input type="password" autoComplete="new-password" value={pw} disabled={none} onChange={(e) => setPw(e.target.value)} />
          <span className={`small ${short ? "bad" : "muted"}`}>
            At least 8 characters. {user?.password ? "Empty: it stays as it is." : "Empty: can't sign in, only holds tokens."}
          </span>
        </label>
      )}
      <label>
        Comment
        <input value={comment} maxLength={200} placeholder="Optional" onChange={(e) => setComment(e.target.value)} />
      </label>
      {here && (
        <div className="uac-wide uac-checks">
          <Toggle checked={stay} onChange={setStay}>
            Stay signed in for a year <span className="muted small">for a wall tablet</span>
          </Toggle>
          {user?.password && (
            <Toggle checked={none} onChange={setNone}>
              Remove the password <span className="muted small">only its tokens still work</span>
            </Toggle>
          )}
          {user && (pw || none) && <p className="muted small">Browsers signed in as {user.name} are signed out.</p>}
        </div>
      )}
      <div className="uac-wide form-actions">
        <button className="primary" type="submit" disabled={busy || short || name.trim() === ""}>
          {busy ? "Saving…" : user ? "Save" : "Add"}
        </button>
        <button type="button" onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}
