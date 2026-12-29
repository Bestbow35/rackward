// Account (decisions 0027, 0044): change the username or password, keep a
// recovery code, and reset a forgotten password with it. A view-only user changes their password here (0145); who signs in
// with another app has none here (0146).
import { useState, type FormEvent } from "react";
import { api, HttpError, type AccountResult, type Session } from "./api";
import { RecoveryCode } from "./RecoveryCode";
import { NoRecoveryCode, ResetPassword } from "./ResetPassword";
import { PageBar, PageHeader } from "./Shell";
import { useCanEdit } from "./role";
import { rich } from "./rich";

const errText = (x: unknown) => (x instanceof HttpError ? x.message : "Could not reach the server.");

export function AccountPage({ session, onChanged }: { session: Session; onChanged: (s: Session) => void }) {
  // The code just made; it's gone once dismissed.
  const [made, setMade] = useState<AccountResult | null>(null);
  const [forgot, setForgot] = useState(false);
  const edits = useCanEdit();
  const take = (r: AccountResult) => {
    const { recovery_code, ...s } = r;
    onChanged(s);
    setMade(recovery_code ? r : null);
    setForgot(false);
  };

  return (
    <div className="page">
      <PageBar />
      <main className="page-body gs">
        <PageHeader
          title="Account"
          sub={session.mode === "password" ? `Logged in as ${session.user}` : "How this server is protected"}
        />
        {session.mode !== "password" ? (
          <section className="card">
            <h3>{session.mode === "proxy" ? "Your reverse proxy handles the login" : "This server has no login"}</h3>
            <p className="muted">
              {session.mode === "proxy" ? (
                <>
                  Rackward trusts the user name your proxy sends (<code>server.auth: proxy</code>), so the password is changed in
                  the proxy.
                </>
              ) : (
                <>
                  <code>server.auth</code> is <code>none</code>, so there is no username or password here. To protect this server,
                  set <code>server.auth: password</code> in <code>config.yaml</code> and restart: the next visit asks you to create
                  the account.
                </>
              )}
            </p>
          </section>
        ) : session.via ? (
          <section className="card">
            <h3>You sign in with {session.via}</h3>
            <p className="muted">
              Your password and how you prove it&apos;s you are changed there, not here.{" "}
              {edits ? "You are an admin of this server." : "You have view-only access: you look, only an admin changes things."}
            </p>
          </section>
        ) : !edits ? (
          <>
            <ChangeLogin session={session} onChanged={onChanged} />
            <p className="muted small">You have view-only access: you look, only the admin changes things. If you forget your password, the admin gives you a new one.</p>
          </>
        ) : (
          <>
            {made?.recovery_code && (
              <section className="card">
                <RecoveryCode username={made.user ?? ""} code={made.recovery_code} onDone={() => setMade(null)} />
              </section>
            )}
            <ChangeLogin session={session} onChanged={onChanged} />
            <MakeCode session={session} onMade={take} />
            <section className="card ms-form">
              <h3>Forgot your current password?</h3>
              {session.recovery ? (
                forgot ? (
                  <>
                    <p className="muted small">Enter your recovery code and choose a new password. Every other browser is logged out.</p>
                    <ResetPassword username={session.user} onReset={take}>
                      <button type="button" onClick={() => setForgot(false)}>
                        Cancel
                      </button>
                    </ResetPassword>
                  </>
                ) : (
                  <>
                    <p className="muted small">Reset it here with your recovery code. The sign-in page offers the same.</p>
                    <div>
                      <button onClick={() => setForgot(true)}>Reset with the recovery code</button>
                    </div>
                  </>
                )
              ) : (
                <>
                  <p className="muted small">
                    There's no recovery code yet. Make one above while you know your password, and a forgotten password can be reset
                    right here. If it's already forgotten:
                  </p>
                  <NoRecoveryCode config={session.account === "config"} />
                </>
              )}
            </section>
          </>
        )}
      </main>
    </div>
  );
}

function ChangeLogin({ session, onChanged }: { session: Session; onChanged: (s: Session) => void }) {
  const [user, setUser] = useState(session.user ?? "");
  const [cur, setCur] = useState("");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const edits = useCanEdit(); // a view-only user keeps their name
  const renamed = edits && user.trim() !== session.user;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setMsg(null);
    try {
      const s = await api.changeAccount({
        current: cur,
        username: renamed ? user.trim() : undefined,
        password: pw || undefined,
        confirm: pw2 || undefined,
      });
      onChanged(s);
      setMsg({ ok: true, text: pw ? "Saved. Every other browser was logged out." : "Saved." });
      setCur("");
      setPw("");
      setPw2("");
    } catch (x) {
      setMsg({ ok: false, text: errText(x) });
    } finally {
      setBusy(false);
    }
  };

  const ready = cur !== "" && (renamed || pw !== "") && (pw === "" || (pw.length >= 8 && pw === pw2)) && user.trim() !== "";
  return (
    <form className="card ms-form" onSubmit={submit}>
      <h3>{edits ? "Change your username or password" : "Change your password"}</h3>
      {session.account === "config" && (
        <p className="muted small">
          {rich("Your password comes from {setting}. Changing that hash overrides any password you set here. Your username stays the same. Running {reset} restores the name admin.", {
            setting: <code>server.admin_password_hash</code>,
            reset: <code>rackward reset-login</code>,
          })}
        </p>
      )}
      <div className="ms-grid">
        <label className="ms-wide">
          Username
          <input autoComplete="username" value={user} readOnly={!edits} onChange={(e) => setUser(e.target.value)} required />
        </label>
        <label className="ms-wide">
          Current password
          <input type="password" autoComplete="current-password" value={cur} onChange={(e) => setCur(e.target.value)} required />
        </label>
        <label>
          New password
          <input type="password" autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} />
          <span className={`small ${pw !== "" && pw.length < 8 ? "bad" : "muted"}`}>{edits && "Leave empty to keep it. "}At least 8 characters.</span>
        </label>
        <label>
          New password again
          <input type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} />
          {pw2 !== "" && pw !== pw2 && <span className="small bad">The two new passwords don't match.</span>}
        </label>
      </div>
      {msg && (
        <p className={msg.ok ? "ok" : "error"} role="status">
          {msg.text}
        </p>
      )}
      <div className="svc-actions">
        <button type="submit" className="primary" disabled={busy || !ready}>
          {busy ? "Saving…" : "Save"}
        </button>
      </div>
    </form>
  );
}

function MakeCode({ session, onMade }: { session: Session; onMade: (r: AccountResult) => void }) {
  const [cur, setCur] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      onMade(await api.newRecoveryCode(cur));
      setCur("");
    } catch (x) {
      setErr(errText(x));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="card ms-form" onSubmit={submit}>
      <h3>
        Recovery code{" "}
        <span className={`badge ${session.recovery ? "badge-ok" : "badge-warn"}`}>{session.recovery ? "set" : "none"}</span>
      </h3>
      <p className="muted small">
        A one-time code that resets a forgotten password without access to the server.
        {session.recovery ? " Making a new one retires the old one." : ""}
      </p>
      <div className="ms-grid">
        <label className="ms-wide">
          Current password
          <input type="password" autoComplete="current-password" value={cur} onChange={(e) => setCur(e.target.value)} required />
        </label>
      </div>
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
      <div className="svc-actions">
        <button type="submit" disabled={busy || cur === ""}>
          {busy ? "Making…" : session.recovery ? "Make a new code" : "Make a recovery code"}
        </button>
      </div>
    </form>
  );
}
