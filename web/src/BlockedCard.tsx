// What CrowdSec keeps out, on Exposure (decision 0211): first what is the user's own, then the strangers.
import { useState } from "react";
import type { Blocked, Blocker } from "./api";
import { allow, left, listName, unblock, what, why } from "./blocked";
import { FixSteps } from "./HowToFix";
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
        {x.more ? ` and ${x.more} more` : ""}
      </>
    );
  return x.wan ? "your own internet address" : "an address in your network";
}

/** The user's own addresses that are locked out. Nothing when there are none. */
export function OwnBlocked({ blockers }: { blockers: Blocker[] }) {
  return blockers.flatMap((b) =>
    b.blocked
      .filter((x) => x.own)
      .map((x) => (
        <section className="card ex-upnp ex-upnp-on" key={`${b.source}/${x.id}`}>
          <strong className="warn-text">CrowdSec blocks something of yours:</strong> {whose(x)} (<span className="mono">{x.value}</span>), for another {left(x.until)}.{" "}
          <span className="muted">{x.by_hand ? "Blocked by hand." : `Why: ${why(x.scenario ?? "")}.`}</span>
          <details className="blk-own">
            <summary>Let it in again</summary>
            <FixSteps
              steps={[
                { title: "Find out why", text: "A wrong password saved in an app is the usual reason. If you can't explain it, look at the device first: it may be doing this by itself." },
                { title: "Take the block away", text: `On the machine CrowdSec runs on${b.device_name ? ` (${b.device_name})` : ""}. In Docker, put docker exec crowdsec in front.`, code: unblock(x) },
                { title: "Keep it from happening again", text: "An allowlist is never blocked. If the list exists already, only the second command is needed. Needs CrowdSec 1.6.8 or newer.", code: allow(x) },
              ]}
            />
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
      <h3>Blocked by CrowdSec</h3>
      <p className="muted small">
        {b.total === 0 ? "No address at the moment" : `${b.total} ${b.total === 1 ? "address" : "addresses"} by its own decision or yours`}
        {b.lists && b.lists.total > 0 && ` · ${b.lists.total.toLocaleString("en-US")} more from blocklists`} · {b.source}
        {b.device_id && (
          <>
            {" on "}
            <a href={href({ page: "device", id: b.device_id })}>{b.device_name}</a>
          </>
        )}
        {" · read "}
        {timeAgo(b.read_at)}
      </p>
      {shown.length > 0 && (
        <table className="tbl blk-tbl">
          <thead>
            <tr>
              <th>Who</th>
              <th>Why</th>
              <th>For another</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((x) => (
              <tr key={x.id}>
                <td className="mono">{what(x)}</td>
                <td title={x.scenario}>
                  {x.by_hand ? "Blocked by hand" : why(x.scenario ?? "")}
                  {x.type === "captcha" ? <span className="muted small"> · has to solve a captcha</span> : x.type !== "ban" && <span className="muted small"> · {x.type}</span>}
                </td>
                <td>{left(x.until)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {rows.length > FEW && (
        <button type="button" className="linklike small" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? "Show fewer" : `Show all ${rows.length}`}
        </button>
      )}
      {b.total > b.blocked.length && <p className="muted small">The newest {b.blocked.length} of {b.total} are kept here.</p>}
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
          Blocklists: {b.lists.lists.map((x) => `${listName(x)} (${x.count.toLocaleString("en-US")})`).join(", ")}
        </p>
      )}
      <p className="muted small">CrowdSec decides, a bouncer in your firewall or proxy does the blocking. Rackward can't see whether you have one: cscli bouncers list shows it.</p>
    </section>
  );
}

export function BlockedCards({ blockers }: { blockers: Blocker[] }) {
  return blockers.map((b) => <BlockedCard key={b.source} b={b} />);
}
