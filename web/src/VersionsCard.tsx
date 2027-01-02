// A device's versions and their history (M19, decision 0034): what it (and
// its containers and apps) runs, the newer version known, and every version
// change Rackward saw, so "it broke after the 9.1 → 9.2 update" is one look.
import { dateLocale, t, tc, tn } from "./i18n";
import { useEffect, useState } from "react";
import { api, type EventDTO, type UpdateItem } from "./api";
import { href } from "./route";
import { timeAgo } from "./time";

function day(iso: string): string {
  const d = new Date(iso);
  return Number.isFinite(d.getTime()) ? d.toLocaleDateString(dateLocale, { year: "numeric", month: "short", day: "numeric" }) : "";
}

export function VersionsCard({ deviceId, refresh }: { deviceId: string; refresh?: string }) {
  const [items, setItems] = useState<UpdateItem[]>([]);
  const [history, setHistory] = useState<EventDTO[]>([]);
  useEffect(() => {
    let live = true;
    api
      .deviceVersions(deviceId)
      .then((r) => {
        if (!live) return;
        setItems(r.items ?? []);
        setHistory(r.history ?? []);
      })
      .catch(() => live && (setItems([]), setHistory([])));
    return () => {
      live = false;
    };
  }, [deviceId, refresh]);
  if (items.length === 0 && history.length === 0) return null;
  return (
    <section className="card dv-versions">
      <h3>{t("Versions")}</h3>
      {items.length > 0 && (
        <table className="tbl">
          <tbody>
            {items.map((x) => (
              <tr key={x.key} className={x.status === "outdated" ? "row-warn" : ""}>
                <td>{x.name}</td>
                {x.version ? <td className="mono">{x.kind === "container" ? x.version.replace(/^.*:/, "") : x.version}</td> : <td className="muted">{t("not said")}</td>}
                <td>
                  {x.status === "outdated" ? (
                    <a className="warn-text" href={href({ page: "updates" })}>
                      {t("{version} available", { version: x.latest ?? "" })}
                    </a>
                  ) : x.status === "current" ? (
                    <span className="muted" title={x.notes}>
                      {x.packages ? tn(x.packages, "{n} package waiting", "{n} packages waiting") : t("up to date")}
                    </span>
                  ) : (
                    <span className="muted">{t("newest not known")}</span>
                  )}
                  {!!x.cves?.length && <span className="bad small"> · {tn(x.cves.length, "{n} known CVE", "{n} known CVEs")}</span>}
                </td>
                <td className="muted small">{x.since && tc("software version", "since {when}", { when: timeAgo(x.since) })}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {history.length > 0 ? (
        <>
          <h4>{t("History")}</h4>
          <ul className="plain">
            {history.map((e) => (
              <li key={e.id}>
                <span className="muted small nowrap" title={e.ts}>
                  {day(e.ts)}
                </span>{" "}
                {e.summary}
              </li>
            ))}
          </ul>
        </>
      ) : (
        <p className="muted small">{t("No version change seen yet: each one is kept here with its date.")}</p>
      )}
    </section>
  );
}
