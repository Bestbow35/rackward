// A new recovery code, shown once: copy it or save it as a file (decision 0044).
import { useRef } from "react";
import { CopyButton } from "./CopyButton";
import { Icon } from "./Icons";
import { t } from "./i18n";
import { rich } from "./rich";

function save(username: string, code: string) {
  const text = [
    t("Rackward password recovery code"),
    "",
    `${t("Server")}: ${window.location.origin}`,
    `${t("Username")}: ${username}`,
    `${t("Code")}: ${code}`,
    "",
    t('If you forget the password, open Rackward, choose "Forgot your password?" and enter this code.'),
    t("It works once: resetting the password gives you a new one."),
    "",
  ].join("\r\n");
  const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = "rackward-recovery-code.txt";
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

export function RecoveryCode({ username, code, onDone, done = t("I've saved it") }: {
  username: string;
  code: string;
  onDone: () => void;
  done?: string;
}) {
  const shown = useRef<HTMLElement>(null);
  return (
    <div className="recovery" role="status">
      <h3>{t("Save your recovery code")}</h3>
      <p className="small">
        {rich(
          "If you forget the password, this code resets it from the sign-in page. It's shown {only_now} and works once. Keep it in your password manager or on paper, not on this server.",
          { only_now: <b>{t("only now")}</b> },
        )}
      </p>
      <code className="recovery-code" ref={shown}>
        {code}
      </code>
      <div className="recovery-actions">
        <CopyButton text={code} title={t("Copy the recovery code")} source={() => shown.current} />
        <button type="button" onClick={() => save(username, code)}>
          <Icon name="download" size={15} /> {t("Save as a file")}
        </button>
        <span className="spacer" />
        <button type="button" className="primary" onClick={onDone}>
          {done}
        </button>
      </div>
    </div>
  );
}
