import { useEffect, useRef, useState } from "react";
import type { SubnetDTO } from "./api";
import { errText } from "./autosave";
import { Icon } from "./Icons";
import { t } from "./i18n";

/** What a subnet's sources call it. */
export const reportedName = (s: SubnetDTO): string => (s.named ? s.reported : s.name) ?? "";

/**
 * A subnet's name (decision 0200), and a field to change it where `onSave` is
 * given. It sits in a row that opens on a click, so its own clicks stay here.
 */
export function SubnetName({ s, onSave }: { s: SubnetDTO; onSave?: (name: string) => Promise<void> }) {
  const [editing, setEditing] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const back = useRef(false); // left with the keyboard: the focus goes back to the button
  useEffect(() => {
    if (!editing && back.current) button.current?.focus();
    back.current = false;
  }, [editing]);
  if (!onSave) return s.name || <span className="muted">{t("no name")}</span>;
  return (
    <span className="ip-name" onClick={(e) => e.stopPropagation()}>
      {editing ? (
        <NameField
          s={s}
          onSave={onSave}
          onClose={(byKey) => {
            back.current = byKey;
            setEditing(false);
          }}
        />
      ) : s.name ? (
        <>
          {s.name}
          <button type="button" ref={button} className="ip-edit" onClick={() => setEditing(true)} title={t("Rename")} aria-label={t("Rename subnet {name}", { name: s.name })}>
            <Icon name="edit" size={14} />
          </button>
        </>
      ) : (
        <button type="button" ref={button} className="linklike small ip-add" onClick={() => setEditing(true)} aria-label={t("Add a name for {subnet}", { subnet: s.cidr })}>
          {t("Add a name")}
        </button>
      )}
    </span>
  );
}

function NameField({ s, onSave, onClose }: { s: SubnetDTO; onSave: (name: string) => Promise<void>; onClose: (byKey: boolean) => void }) {
  const [name, setName] = useState(s.name ?? "");
  const [err, setErr] = useState("");
  const busy = useRef(false); // saving, or closed: leaving the field does nothing more
  const reported = reportedName(s);
  const close = (byKey: boolean) => {
    busy.current = true;
    onClose(byKey);
  };
  const save = (byKey: boolean) => {
    if (busy.current) return;
    if (name.trim() === (s.name ?? "")) return close(byKey);
    busy.current = true;
    setErr("");
    onSave(name.trim()).then(
      () => close(byKey),
      (x: unknown) => {
        busy.current = false;
        setErr(errText(x, t("Could not save.")));
      },
    );
  };
  return (
    <span className="ip-name-field">
      <input
        value={name}
        onChange={(e) => setName(e.target.value)}
        onBlur={() => save(false)}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          if (e.key !== "Enter" && e.key !== "Escape") return;
          e.preventDefault(); // or the same Enter presses the button that gets the focus back
          if (e.key === "Enter") save(true);
          else close(true);
        }}
        maxLength={100}
        placeholder={reported || t("Name")}
        aria-label={t("Name of {subnet}", { subnet: s.cidr })}
        autoFocus
      />
      {err && <span className="error">{err}</span>}
      {!err && s.named && (
        <span className="muted small">
          {reported ? t("Its source calls it “{name}”. Leave this empty to use that.", { name: reported }) : t("Its source gives it no name. Leave this empty to have none.")}
        </span>
      )}
    </span>
  );
}
