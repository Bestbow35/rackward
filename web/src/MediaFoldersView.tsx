// "Folders it needs" (decision 0099): in an app's details on the Media page and in its setup form.
import { tr } from "./i18n";
import { useEffect, useState } from "react";
import { api, type MediaFoldersDTO } from "./api";
import { FixSteps, ONLY_SHOWN } from "./HowToFix";
import { folderPlan, guestAt, NEEDS, type FolderNeed } from "./mediaFolders";

const SAYS: Record<FolderNeed["state"], string> = { there: tr("it has it"), missing: tr("not in its container"), readonly: tr("read-only, it has to write"), elsewhere: tr("at another path"), unknown: "" };

/** at: the device the app runs on, or the address typed into the form. said: the app itself says a folder is missing. */
export function MediaFolders({ kind, device, url, said, tick }: { kind: string; device?: string; url?: string; said?: boolean; tick?: unknown }) {
  const [d, setD] = useState<MediaFoldersDTO | null>(null);
  const needed = !!NEEDS[kind];
  useEffect(() => {
    if (!needed) return;
    api
      .mediaFolders()
      .then(setD)
      .catch(() => setD(null));
  }, [needed, tick]);
  if (!d) return null;
  const guest = device ? d.guests.find((g) => g.device_id === device) : url ? guestAt(url, d) : undefined;
  const p = folderPlan(kind, guest, d, device);
  if (!p) return null;
  const missing = p.needs.filter((n) => n.state === "missing").length;
  const there = p.needs.every((n) => n.state === "there");
  const sum = there ? tr("all there") : missing > 0 ? tr("{missing} missing", { missing }) : p.trouble ? tr("needs a look") : tr("{value} not known yet", { value: p.needs.filter((n) => n.state === "unknown").map((n) => n.label).join(", ") });
  return (
    <details className="how-fix mfo" open={said || p.trouble || undefined} key={`${kind}/${guest?.device_id}/${said || p.trouble}`}>
      <summary>
        {tr("Folders it needs")}
        {sum && <span className={p.trouble ? "warn-text" : "muted"}> · {sum}</span>}
      </summary>
      <ul className="plain">
        {p.needs.map((n) => (
          <li key={n.what}>
            <b>{n.label}</b> <span className="muted">{n.write ? tr("to read and write") : tr("to read")}</span>
            {(n.at ?? n.path) && <span className="mono small"> {n.at ?? n.path}</span>}
            {SAYS[n.state] && <span className={n.state === "there" ? "ok" : "warn-text"}> · {SAYS[n.state]}</span>}
          </li>
        ))}
      </ul>
      {p.steps.length > 0 && (
        <>
          <FixSteps steps={p.steps} />
          <p className="muted small">{tr("{ONLY_SHOWN} A change shows here after the next scan.", { ONLY_SHOWN })}</p>
        </>
      )}
    </details>
  );
}
