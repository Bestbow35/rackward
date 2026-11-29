// Account (decision 0027): the admin account made on first run. Change the
// username or password; other browsers are logged out when the password changes.
import { useState, type FormEvent } from "react";
import { api, HttpError, type Session } from "./api";
import { PageBar, PageHeader } from "./Shell";

export function AccountPage({ session, onChanged }: { session: Session; onChanged: (s: Session) => void }) {
  const [user, setUser] = useState(session.user ?? "");
  const [cur, setCur] = useState("");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setMsg(null);
    try {
      const s = await api.changeAccount({
        current: cur,
        username: user.trim() !== session.user ? user.trim() : undefined,
        password: pw || undefined,
        confirm: pw2 || undefined,
      });
      onChanged(s);
      setMsg({ ok: true, text: pw ? "Saved. Every other browser was logged out." : "Saved." });
      setCur("");
      setPw("");
      setPw2("");
    } catch (x) {
      setMsg({ ok: false, text: x instanceof HttpError ? x.message : String(x) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="page">
      <PageBar />
      <main className="page-body gs">
        <PageHeader title="Account" sub={session.user ? `Logged in as ${session.user}` : undefined} />
        {session.account === "config" ? (
          <section className="card">
            <h3>Password set in the config</h3>
            <p className="muted">
              This server's password comes from <code>server.admin_password_hash</code> (or{" "}
              <code>RACKWARD_SERVER_ADMIN_PASSWORD_HASH</code>), so it's changed there: run{" "}
              <code>rackward hash-password</code>, put the new hash in place and restart Rackward. To manage the account
              here instead, remove that setting and restart: the next visit asks you to create one.
            </p>
          </section>
        ) : (
          <form className="card ms-form" onSubmit={submit}>
            <h3>Change your login</h3>
            <div className="ms-grid">
              <label className="ms-wide">
                Username
                <input autoComplete="username" value={user} onChange={(e) => setUser(e.target.value)} required />
              </label>
              <label>
                New password
                <input type="password" autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} />
                <span className="muted small">Leave empty to keep it. At least 8 characters.</span>
              </label>
              <label>
                New password again
                <input type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} />
              </label>
              <label className="ms-wide">
                Current password *
                <input
                  type="password"
                  autoComplete="current-password"
                  value={cur}
                  onChange={(e) => setCur(e.target.value)}
                  required
                />
              </label>
            </div>
            {pw2 !== "" && pw !== pw2 && <p className="small bad">The two new passwords don't match.</p>}
            {msg && (
              <p className={msg.ok ? "ok" : "bad"} role="status">
                {msg.text}
              </p>
            )}
            <div className="svc-actions">
              <button type="submit" className="primary" disabled={busy || cur === "" || (pw !== "" && (pw.length < 8 || pw !== pw2))}>
                {busy ? "Saving…" : "Save"}
              </button>
            </div>
            <p className="muted small">
              Forgot the password? On the Rackward host run <code>rackward reset-login</code> and restart Rackward; the
              next visit asks you to create the account again. Your sources, alerts and settings are kept.
            </p>
          </form>
        )}
      </main>
    </div>
  );
}
