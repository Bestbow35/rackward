// "Arrange Home for me" (decision 0106): the server proposes a layout from what Rackward found, the page adds the
// widgets it would suggest anyway (allSuggested: only where a source or media app lends the login). The proposal is
// shown as the list of what it changes, with why it hides and adds what it does; nothing changes until Apply. Home
// is saved as a version first (decision 0105), so the toast's Undo puts it back.
import { useEffect, useState } from "react";
import { api, HttpError, type ArrangeProposal, type ArrangeSuggestion, type WidgetConfig } from "./api";
import { Drawer, errText } from "./HomeDrawer";
import { t, tn } from "./i18n";
import { Icon } from "./Icons";

/** The page's suggested widgets as the server takes them: the ones that borrow a login, nothing typed. */
export function arrangeSuggestions(list: Partial<WidgetConfig>[]): ArrangeSuggestion[] {
  const out: ArrangeSuggestion[] = [];
  for (const w of list) {
    if (!w.tile || !w.slug || !w.borrow) continue;
    out.push({ tile: w.tile, slug: w.slug, borrow: w.borrow, settings: w.settings, insecure: w.insecure });
  }
  return out;
}

export function ArrangeDrawer({ suggested, onApplied, onClose }: {
  /** null while the widget catalog loads. */
  suggested: ArrangeSuggestion[] | null;
  onApplied: (version: number, done: number) => void;
  onClose: () => void;
}) {
  const [prop, setProp] = useState<ArrangeProposal | null>(null);
  const [note, setNote] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const key = suggested ? JSON.stringify(suggested) : "";

  const load = (s: ArrangeSuggestion[]) =>
    api
      .checkArrange(s)
      .then(setProp)
      .catch((x) => setErr(errText(x, t("Could not propose a layout."))));
  useEffect(() => {
    if (suggested) void load(suggested);
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps

  const apply = async () => {
    if (!prop || !suggested) return;
    setBusy(true);
    setErr("");
    try {
      const res = await api.applyArrange(suggested, prop.changes);
      if (res.problems.length) setErr(t("{n} of the changes failed: {why}", { n: res.problems.length, why: res.problems.map((p) => p.text).join("; ") }));
      onApplied(res.version, res.done.length);
    } catch (x) {
      if (x instanceof HttpError && x.status === 409) {
        setNote(t("Home changed while this was open. This is the proposal for Home as it is now."));
        setProp(null);
        await load(suggested);
      } else setErr(errText(x, t("Could not arrange Home.")));
    } finally {
      setBusy(false);
    }
  };

  const none = prop && prop.changes.length === 0 && prop.problems.length === 0;
  return (
    <Drawer title={t("Arrange Home")} sub={t("A layout for what Rackward found. Nothing changes until you apply it.")} onClose={onClose}
      footer={
        <>
          <button type="button" className="primary" disabled={busy || !prop || none || prop.problems.length > 0} onClick={() => void apply()}>
            {busy ? t("Arranging…") : prop && !none ? tn(prop.changes.length, "Apply {n} change", "Apply {n} changes") : t("Apply")}
          </button>
          <button type="button" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
        </>
      }>
      {note && <p className="callout small" role="status">{note}</p>}
      {err && <p className="error small">{err}</p>}
      {!prop && !err && <p className="muted small">{t("Working out a layout…")}</p>}
      {none && <p className="muted small">{t("Home is already arranged this way: there's nothing to change.")}</p>}
      {prop && prop.problems.length > 0 && (
        <>
          <p className="small">{t("The proposal can't be applied:")}</p>
          <ul className="hy-problems small">
            {prop.problems.map((p, i) => (
              <li key={i}>{p.text}</li>
            ))}
          </ul>
        </>
      )}
      {prop && !none && prop.problems.length === 0 && (
        <>
          <section className="ha-how small">
            <p>
              {t("Groups get widths that fill their rows, cards with widgets come first in their group, and a widget with four figures or more gets a card two columns wide. Names, icons, colours, descriptions, links and which group a card is in stay as they are.")}
            </p>
          </section>
          {prop.reasons.length > 0 && (
            <>
              <h3 className="ha-h">{t("Why")}</h3>
              <ul className="ha-reasons small">
                {prop.reasons.map((r, i) => (
                  <li key={i}>
                    <Icon name={r.startsWith(t("Hide")) ? "eyeOff" : "plus"} size={13} /> <span>{r}</span>
                  </li>
                ))}
              </ul>
            </>
          )}
          <h3 className="ha-h">{t("What changes")}</h3>
          <ul className="hy-changes ha-changes small">
            {prop.changes.map((c, i) => (
              <li key={i}>{c}</li>
            ))}
          </ul>
          <p className="muted small">{t("Home is saved as a version first: Undo, or Edit → More → Versions, puts it back.")}</p>
        </>
      )}
    </Drawer>
  );
}
