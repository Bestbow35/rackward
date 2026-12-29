// A forgotten password, reset with the recovery code (decision 0044). On the
// sign-in page and on the Account page.
import { useState, type FormEvent, type ReactNode } from "react";
import { api, HttpError, type AccountResult } from "./api";
import { CodeBlock } from "./CopyButton";
import { t } from "./i18n";

export function ResetPassword({ username = "", onReset, children }: {
  username?: string;
  onReset: (r: AccountResult) => void;
  /** More buttons beside "Set the new password". */
  children?: ReactNode;
}) {
  const [user, setUser] = useState(username);
  const [code, setCode] = useState("");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const short = pw !== "" && pw.length < 8;
  const differ = pw2 !== "" && pw !== pw2;
  const ready = user.trim() !== "" && code.trim() !== "" && pw.length >= 8 && pw === pw2;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      onReset(await api.resetPassword({ username: user.trim(), code, password: pw, confirm: pw2 }));
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : t("Could not reach the server."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className="reset-form" onSubmit={submit}>
      <label>
        {t("Username")}
        <input autoComplete="username" value={user} onChange={(e) => setUser(e.target.value)} />
      </label>
      <label>
        {t("Recovery code")}
        <input
          className="mono"
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          placeholder="XXXXX-XXXXX-XXXXX-XXXXX"
          value={code}
          onChange={(e) => setCode(e.target.value)}
        />
      </label>
      <label>
        {t("New password")}
        <input type="password" autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} />
        <span className={`small ${short ? "bad" : "muted"}`}>{t("At least 8 characters.")}</span>
      </label>
      <label>
        {t("New password again")}
        <input type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} />
        {differ && <span className="small bad">{t("The two passwords don't match.")}</span>}
      </label>
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
      <div className="reset-actions">
        <button type="submit" className="primary" disabled={busy || !ready}>
          {busy ? t("Saving…") : t("Set the new password")}
        </button>
        {children}
      </div>
    </form>
  );
}

/** Without a recovery code only the host can let you back in. */
export function NoRecoveryCode({ config }: { config?: boolean }) {
  return (
    <div className="small">
      <p>
        {config
          ? t("On the Rackward host, reset the account and restart Rackward. Sign in as admin with the password from the config.")
          : t("On the Rackward host, reset the account and restart Rackward. If you set a password in the config, sign in as admin with that password. Otherwise, create a new account. Sources, alerts and settings are kept.")}
      </p>
      <CodeBlock code={"rackward reset-login\nsystemctl restart rackward"} />
      <p>{t("With Docker:")}</p>
      <CodeBlock code={"docker exec rackward rackward reset-login\ndocker restart rackward"} />
    </div>
  );
}
