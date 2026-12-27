// A device's versions and their history (M19, decision 0034): what it (and
// its containers and apps) runs, the newer version known, and every version
// change Rackward saw, so "it broke after the 9.1 → 9.2 update" is one look.
import { useEffect, useState } from "react";
import { api, type EventDTO, type UpdateItem } from "./api";
import { href } from "./route";
import { timeAgo } from "./time";

function day(iso: string): string {
  const d = new Date(iso);
  return Number.isFinite(d.getTime()) ? d.toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" }) : "";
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
      <h3>Versions</h3>
      {items.length > 0 && (
        <table className="tbl">
          <tbody>
            {items.map((x) => (
              <tr key={x.key} className={x.status === "outdated" ? "row-warn" : ""}>
                <td>{x.name}</td>
                <td className="mono">{x.kind === "container" ? x.version.replace(/^.*:/, "") : x.version}</td>
                <td>
                  {x.status === "outdated" ? (
                    <a className="warn-text" href={href({ page: "updates" })}>
                      {x.latest} available
                    </a>
                  ) : x.status === "current" ? (
                    <span className="muted" title={x.notes}>
                      {x.packages ? `${x.packages} ${x.packages === 1 ? "package" : "packages"} waiting` : "up to date"}
                    </span>
                  ) : (
                    <span className="muted">newest not known</span>
                  )}
                  {(x.cves?.length ?? 0) > 0 && <span className="bad small"> · {x.cves!.length} known CVEs</span>}
                </td>
                <td className="muted small">{x.since && `since ${timeAgo(x.since)}`}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {history.length > 0 ? (
        <>
          <h4>History</h4>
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
        <p className="muted small">No version change seen yet: each one is kept here with its date.</p>
      )}
    </section>
  );
}
