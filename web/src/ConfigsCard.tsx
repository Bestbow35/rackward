// A device's configs (M20, decision 0035): each config Rackward keeps for
// it, when it last changed, and a link to the diff.
import { tr, tn } from "./i18n";
import { useEffect, useState } from "react";
import { api, configTextURL, type ConfigsReport } from "./api";
import { changeHref, when } from "./ConfigsPage";
import { href } from "./route";
import { timeAgo } from "./time";
import { forAdmins } from "./role";

export const ConfigsCard = forAdmins(Configs);
function Configs({ deviceId, refresh }: { deviceId: string; refresh?: string }) {
  const [rep, setRep] = useState<ConfigsReport | null>(null);
  useEffect(() => {
    let live = true;
    api
      .configs(deviceId)
      .then((r) => live && setRep(r))
      .catch(() => live && setRep(null));
    return () => {
      live = false;
    };
  }, [deviceId, refresh]);
  if (!rep || rep.configs.length === 0) return null;
  return (
    <section className="card dv-configs">
      <h3>{tr("Config")}</h3>
      <table className="tbl">
        <tbody>
          {rep.configs.map((c) => (
            <tr key={c.key}>
              <td>
                <a href={href({ page: "configs", key: c.key })}>{c.name}</a>
              </td>
              <td className="muted small">
                {tn(c.versions, "{n} version", "{n} versions")}
              </td>
              <td className="muted small" title={when(c.since)}>
                {c.versions > 1 ? tr("changed {timeAgo}", { timeAgo: timeAgo(c.since) }) : tr("read since {timeAgo}", { timeAgo: timeAgo(c.since) })}
              </td>
              <td className="nowrap">
                <a className="small" href={configTextURL(c.key, undefined, true)} download>
                  {tr("Download")}
                </a>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {rep.recent.length > 0 && (
        <>
          <h4>{tr("Changes")}</h4>
          <ul className="plain">
            {rep.recent.slice(0, 8).map((e) => {
              const h = changeHref(e);
              return (
                <li key={e.id}>
                  <span className="muted small nowrap" title={when(e.ts)}>
                    {timeAgo(e.ts)}
                  </span>{" "}
                  {h ? <a href={h}>{e.summary}</a> : e.summary}
                </li>
              );
            })}
          </ul>
        </>
      )}
    </section>
  );
}
