// What CrowdSec keeps out, on Exposure (decision 0211): first what is the user's own, then the strangers.
import { useState } from "react";
import type { Blocked, Blocker } from "./api";
import { count, left, listName, ownSteps, what, why } from "./blocked";
import { FixSteps } from "./HowToFix";
import { t, tc, tn } from "./i18n";
import { rich } from "./rich";
import { href } from "./route";
import { timeAgo } from "./time";

const FEW = 8;

function whose(x: Blocked) {
  if (x.devices?.length)
    return (
      <>
        {x.devices.map((d, i) => (
          <span key={d.device_id}>
            {i > 0 && ", "}
            <a href={href({ page: "device", id: d.device_id })}>{d.device_name}</a>
          </span>
        ))}
        {x.more ? " " + tn(x.more, "and {n} more", "and {n} more") : ""}
      </>
    );
  return x.wan ? t("your own internet address") : t("an address in your network");
}

/** The user's own addresses that are locked out. Nothing when there are none. */
export function OwnBlocked({ blockers }: { blockers: Blocker[] }) {
  return blockers.flatMap((b) =>
    b.blocked
      .filter((x) => x.own)
      .map((x) => (
        <section className="card ex-upnp ex-upnp-on" key={`${b.source}/${x.id}`}>
          <strong className="warn-text">{t("CrowdSec blocks something of yours:")}</strong>{" "}
          {rich("{who} ({address}), for another {time}.", { who: whose(x), address: <span className="mono">{x.value}</span>, time: left(x.until) })}{" "}
          <span className="muted">{x.by_hand ? t("Blocked by hand.") : t("Why: {reason}.", { reason: why(x.scenario ?? "") })}</span>
          <details className="blk-own">
            <summary>{t("Let it in again")}</summary>
            <FixSteps steps={ownSteps(x, b.device_name)} />
          </details>
        </section>
      )),
  );
}

function BlockedCard({ b }: { b: Blocker }) {
  const [all, setAll] = useState(false);
  const rows = b.blocked.filter((x) => !x.own);
  const shown = all ? rows : rows.slice(0, FEW);
  return (
    <section className="card">
      <h3>{t("Blocked by CrowdSec")}</h3>
      <p className="muted small">
        {b.total === 0 ? t("No address at the moment") : tn(b.total, "{n} address by its own decision or yours", "{n} addresses by its own decision or yours")}
        {b.lists && b.lists.total > 0 && <> · {t("{n} more from blocklists", { n: count(b.lists.total) })}</>} ·{" "}
        {b.device_id ? rich("{source} on {device}", { source: b.source, device: <a href={href({ page: "device", id: b.device_id })}>{b.device_name}</a> }) : b.source} ·{" "}
        {t("read {when}", { when: timeAgo(b.read_at) })}
      </p>
      {shown.length > 0 && (
        <table className="tbl blk-tbl">
          <thead>
            <tr>
              <th>{tc("blocked address", "Who")}</th>
              <th>{tc("blocked address", "Why")}</th>
              <th>{t("For another")}</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((x) => (
              <tr key={x.id}>
                <td className="mono">{what(x)}</td>
                <td title={x.scenario}>
                  {x.by_hand ? t("Blocked by hand") : why(x.scenario ?? "")}
                  {x.type === "captcha" ? <span className="muted small"> · {t("has to solve a captcha")}</span> : x.type !== "ban" && <span className="muted small"> · {x.type}</span>}
                </td>
                <td>{left(x.until)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {rows.length > FEW && (
        <button type="button" className="linklike small" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? t("Show fewer") : t("Show all {n}", { n: rows.length })}
        </button>
      )}
      {b.total > b.blocked.length && <p className="muted small">{t("The newest {n} of {total} are kept here.", { n: b.blocked.length, total: b.total })}</p>}
      {b.causes.length > 1 && b.total > FEW && (
        <p className="small blk-causes">
          {b.causes.slice(0, 6).map((c) => (
            <span key={c.scenario} title={c.scenario}>
              {why(c.scenario)} <strong>{c.count}</strong>
            </span>
          ))}
        </p>
      )}
      {b.lists && b.lists.total > 0 && (
        <p className="muted small">
          {t("Blocklists: {lists}", { lists: b.lists.lists.map((x) => `${listName(x)} (${count(x.count)})`).join(", ") })}
        </p>
      )}
      <p className="muted small">{t("CrowdSec decides, a bouncer in your firewall or proxy does the blocking. Rackward can't see whether you have one: cscli bouncers list shows it.")}</p>
    </section>
  );
}

export function BlockedCards({ blockers }: { blockers: Blocker[] }) {
  return blockers.map((b) => <BlockedCard key={b.source} b={b} />);
}
