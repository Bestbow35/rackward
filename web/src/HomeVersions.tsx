// Home's versions (decision 0105): Home is saved before each YAML apply, Homepage import, layout preset and
// "Arrange Home". This drawer lists them with what restoring each would change, and puts one back. Home as it is
// is saved first, so a restore can itself be undone from here.
import { useEffect, useState } from "react";
import { api, type HomeVersion } from "./api";
import { Drawer, errText } from "./HomeDrawer";
import { dateLocale, t, tn } from "./i18n";
import { Icon } from "./Icons";
import { timeAgo } from "./time";
import { dateTime } from "./timeFormat";

const causes: Record<HomeVersion["cause"], string> = {
  yaml: t("Before applying Home as YAML"),
  import: t("Before an import from Homepage"),
  preset: t("Before a layout preset"),
  arrange: t("Before Arrange Home"),
  restore: t("Before a restore"),
  layout: t("Before removing a layout"),
  share: t("Before importing a shared layout"),
};

export function VersionsDrawer({ onRestored, onClose }: { onRestored: (v: HomeVersion) => void; onClose: () => void }) {
  const [list, setList] = useState<HomeVersion[] | null>(null);
  const [open, setOpen] = useState<number | null>(null);
  const [confirm, setConfirm] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const load = () =>
    api
      .homeVersions()
      .then(setList)
      .catch((x) => setErr(errText(x, t("Could not read Home's versions."))));
  useEffect(() => {
    void load();
  }, []);

  const restore = async (v: HomeVersion) => {
    setBusy(true);
    setErr("");
    try {
      await api.restoreHomeVersion(v.id);
      setConfirm(null);
      setOpen(null);
      onRestored(v);
      await load();
    } catch (x) {
      setErr(errText(x, t("Could not restore it.")));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Drawer title={t("Versions")} sub={t("Home is saved before YAML, imports, presets, Arrange Home and removing a layout. The last 20 are kept.")} onClose={onClose}
      footer={
        <button type="button" className="primary" onClick={onClose}>
          {t("Done")}
        </button>
      }>
      {err && <p className="error small">{err}</p>}
      {list === null && !err && <p className="muted small">{t("Loading…")}</p>}
      {list?.length === 0 && (
        <p className="muted small">
          {t("No versions yet. One is saved the next time you apply YAML, import from Homepage, pick a layout preset or arrange Home.")}
        </p>
      )}
      <ul className="hv-list">
        {list?.map((v) => {
          const none = v.changes.length === 0;
          return (
            <li key={v.id} className={open === v.id ? "hv-open" : ""}>
              <button type="button" className="hv-row" aria-expanded={open === v.id} onClick={() => (setOpen(open === v.id ? null : v.id), setConfirm(null))}>
                <span className="hv-when">
                  <b title={dateTime(new Date(v.at), undefined, dateLocale)}>{timeAgo(v.at)}</b>
                  <span className="muted small">{causes[v.cause] ?? v.cause}</span>
                </span>
                <span className="muted small">{none ? t("same as now") : tn(v.changes.length, "{n} change", "{n} changes")}</span>
                <Icon name={open === v.id ? "chevronUp" : "chevronDown"} size={14} />
              </button>
              {open === v.id && (
                <div className="hv-detail">
                  {none ? (
                    <p className="muted small">{t("Home is the same as this version: restoring it changes nothing.")}</p>
                  ) : (
                    <>
                      <p className="small">{t("Restoring it would change:")}</p>
                      <ul className="hy-changes small">
                        {v.changes.map((c, i) => (
                          <li key={i} className={/removed|back to/.test(c) ? "warn-text" : ""}>
                            {c}
                          </li>
                        ))}
                      </ul>
                    </>
                  )}
                  {confirm === v.id ? (
                    <div className="tile-editor-actions hy-actions">
                      <span className="small">{t("Home as it is now is saved first, so you can come back to it.")}</span>
                      <button type="button" className="primary" disabled={busy} onClick={() => void restore(v)}>
                        {busy ? t("Restoring…") : t("Restore")}
                      </button>
                      <button type="button" onClick={() => setConfirm(null)} disabled={busy}>
                        {t("Cancel")}
                      </button>
                    </div>
                  ) : (
                    <button type="button" disabled={none} onClick={() => setConfirm(v.id)}>
                      <Icon name="refresh" size={14} /> {t("Restore this version")}
                    </button>
                  )}
                </div>
              )}
            </li>
          );
        })}
      </ul>
    </Drawer>
  );
}
