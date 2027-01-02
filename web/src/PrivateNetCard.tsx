// Private networks over the internet (decisions 0178, 0179): on the server's page every machine in it, on a machine's page what it
// is there. Draws nothing for other devices. Refetches after every cycle.
import { dateLocale, t, tc } from "./i18n";
import { Fragment, useCallback, useEffect, useState } from "react";
import { api, type NetMachine, type PrivateNetDTO } from "./api";
import { href } from "./route";
import { timeAgo } from "./time";

const day = (t: string) => new Date(t).toLocaleDateString(dateLocale, { year: "numeric", month: "short", day: "numeric" });

function State({ m }: { m: NetMachine }) {
  if (m.online)
    return (
      <>
        <span className="dot dot-up" /> {tc("private network", "connected")}
      </>
    );
  return <span className="muted">{m.last_seen ? t("last seen {when}", { when: timeAgo(m.last_seen) }) : tc("private network", "not connected")}</span>;
}

function KeyEnd({ m }: { m: NetMachine }) {
  if (m.ephemeral) return <span className="muted" title={t("Forgotten when it leaves")}>{t("while it is connected")}</span>;
  if (!m.key_expires) return <span className="muted">{t("no end")}</span>;
  const left = Date.parse(m.key_expires) - Date.now();
  if (left <= 0) return <span className={m.key_short ? "muted" : "bad"}>{t("expired {when}", { when: timeAgo(m.key_expires) })}</span>;
  return <span className={!m.key_short && left < 14 * 86_400_000 ? "warn-text" : ""}>{day(m.key_expires)}</span>;
}

const ends = (n: PrivateNetDTO) => (n.kind === "netbird" ? t("Sign-in ends") : t("Key ends"));
const internet = (yes?: boolean) => (yes ? [t("the internet")] : []);
const opened = (m: NetMachine) => [...(m.routes ?? []), ...internet(m.exit_node)];
const offered = (m: NetMachine) => [...(m.waiting ?? []), ...internet(m.exit_waiting)];

function Server({ n }: { n: PrivateNetDTO }) {
  const [all, setAll] = useState(false);
  const list = all ? n.machines : n.machines.slice(0, 20);
  return (
    <section className="card router-card">
      <h3>
        {t("Private network")}{" "}
        <span className="muted small">
          · {n.kind_label}
          {n.version ? ` ${n.version}` : ""} · {t("source {name}", { name: n.source })}
        </span>
      </h3>
      {n.machines.length === 0 ? (
        <p className="muted small">{t("No machine has signed in yet.")}</p>
      ) : (
        <table className="tbl">
          <thead>
            <tr>
              <th>{t("Machine")}</th>
              <th>{t("Address")}</th>
              <th>{t("State")}</th>
              <th>{t("Opens to the others")}</th>
              <th>{ends(n)}</th>
            </tr>
          </thead>
          <tbody>
            {list.map((m) => (
              <tr key={m.id} className={m.online ? "" : "row-off"}>
                <td>
                  {m.device_id ? <a href={href({ page: "device", id: m.device_id })}>{m.name}</a> : m.name}
                  {m.device_name && m.device_name.toLowerCase() !== m.name.toLowerCase() && <span className="muted small"> ({m.device_name})</span>}
                  {m.owner && <span className="muted small"> · {m.owner}</span>}
                </td>
                <td className="mono small" title={m.addresses.join("\n")}>
                  {m.addresses[0]}
                </td>
                <td className="small">
                  <State m={m} />
                </td>
                <td className="small">
                  {opened(m).map((r) => (
                    <div key={r} className="mono">
                      {r}
                    </div>
                  ))}
                  {offered(m).length > 0 && <div className="muted">{t("offers {routes}, not approved", { routes: offered(m).join(", ") })}</div>}
                </td>
                <td className="small">
                  <KeyEnd m={m} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {n.machines.length > 20 && (
        <button className="link-btn small" onClick={() => setAll(!all)}>
          {all ? t("Show fewer") : t("Show all {n}", { n: n.machines.length })}
        </button>
      )}
      {(n.missing ?? []).map((m) => (
        <p key={m} className="muted small">
          {t("Not read: {reason}", { reason: m })}
        </p>
      ))}
    </section>
  );
}

function Member({ n, m }: { n: PrivateNetDTO; m: NetMachine }) {
  return (
    <section className="card">
      <h3>
        {t("In your private network")}{" "}
        <span className="muted small">
          · {n.kind_label} ·{" "}
          {n.device_id ? <a href={href({ page: "device", id: n.device_id })}>{n.source}</a> : n.source}
        </span>
      </h3>
      <dl className="facts">
        <div>
          <dt>{t("State")}</dt>
          <dd>
            <State m={m} />
          </dd>
        </div>
        <div>
          <dt>{t("Name there")}</dt>
          <dd>{m.name}</dd>
        </div>
        <div>
          <dt>{t("Addresses there")}</dt>
          <dd className="mono">{m.addresses.join(", ")}</dd>
        </div>
        <div>
          <dt>{ends(n)}</dt>
          <dd>
            <KeyEnd m={m} />
          </dd>
        </div>
        {opened(m).length > 0 && (
          <div>
            <dt>{t("Opens to the others")}</dt>
            <dd>{opened(m).join(", ")}</dd>
          </div>
        )}
        {offered(m).length > 0 && (
          <div>
            <dt>{t("Not approved")}</dt>
            <dd>{offered(m).join(", ")}</dd>
          </div>
        )}
      </dl>
    </section>
  );
}

export function PrivateNetCard({ deviceId, refresh }: { deviceId: string; refresh: string }) {
  const [list, setList] = useState<PrivateNetDTO[]>([]);
  const load = useCallback(() => {
    api
      .privateNets(deviceId)
      .then(setList)
      .catch(() => setList([]));
  }, [deviceId]);
  useEffect(load, [load, refresh]);
  return (
    <>
      {list.map((n) => {
        const mine = n.machines.filter((m) => m.device_id === deviceId);
        const me = mine.find((m) => m.online) ?? mine[0]; // one that joined twice: the entry in use
        return (
          <Fragment key={n.source}>
            {me && <Member n={n} m={me} />}
            {n.device_id === deviceId && <Server n={n} />}
          </Fragment>
        );
      })}
    </>
  );
}
