// Exposure (M17, decision 0032): what the internet can reach — port forwards,
// UPnP mappings, tunnels' names, VPN servers and names on a proxy a forward
// reaches — each traced to the service and switch port behind it, and graded.
import { t, tc, tn } from "./i18n";
import { rich } from "./rich";
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type ExposureDTO, type ExposureLevel, type ExposureReport } from "./api";
import { BlockedCards, OwnBlocked } from "./BlockedCard";
import { RouteChain } from "./DomainsPage";
import { PageBar, PageHeader } from "./Shell";
import { href } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { AdminLink, useCanEdit } from "./role";

const levelText: Record<ExposureLevel, string> = { danger: tc("exposure", "Fix"), warning: tc("exposure", "Check"), ok: t("OK") };
const kindText: Record<ExposureDTO["kind"], string> = {
  forward: t("Port forward"),
  upnp: "UPnP",
  tunnel: t("Tunnel"),
  domain: t("Proxied name"),
  vpn: "VPN",
};

// Only the wording in internal/exposure/grade.go. A new reason stays in the server's own words.
const reasons = new Map([
  ["a VPN: a client needs its key to get in", t("a VPN: a client needs its key to get in")],
  ["opened by a device on its own (UPnP), not by you", t("opened by a device on its own (UPnP), not by you")],
  ["encrypted (HTTPS)", t("encrypted (HTTPS)")],
  ["plain HTTP: logins cross the internet unencrypted", t("plain HTTP: logins cross the internet unencrypted")],
  ["nothing in front asks for a login, and Rackward can't tell whether the app does", t("nothing in front asks for a login, and Rackward can't tell whether the app does")],
  ["Rackward can't tell whether it asks for a login", t("Rackward can't tell whether it asks for a login")],
  ["no service Rackward knows answers there", t("no service Rackward knows answers there")],
  ["not a web page: check what listens on it", t("not a web page: check what listens on it")],
  ["goes to an address no known device has", t("goes to an address no known device has")],
]);
const portServices = new Map([
  ["FTP (passwords in the clear)", t("FTP (passwords in the clear)")],
  ["Telnet (passwords in the clear)", t("Telnet (passwords in the clear)")],
  ["DNS (an open resolver gets abused)", t("DNS (an open resolver gets abused)")],
  ["the Docker API without TLS (full control of the host)", t("the Docker API without TLS (full control of the host)")],
  ["the Docker API", t("the Docker API")],
  ["Remote Desktop", t("Remote Desktop")],
  ["the Proxmox VE web UI", t("the Proxmox VE web UI")],
]);

export function exposureReason(reason: string): string {
  const fixed = reasons.get(reason);
  if (fixed) return fixed;
  const port = /^port (\d+): (.+) should be reached through a VPN, not opened to the internet$/.exec(reason);
  if (port) return t("port {port}: {service} should be reached through a VPN, not opened to the internet", {
    port: port[1]!, service: portServices.get(port[2]!) ?? port[2]!,
  });
  const peer = /^a site-to-site tunnel: accepts only (.+)$/.exec(reason);
  if (peer) return t("a site-to-site tunnel: accepts only {peer}", { peer: peer[1]! });
  const login = /^asks for a login first: (.+)$/.exec(reason);
  if (login) return t("asks for a login first: {login}", { login: login[1]! });
  const status = /^asks for a login \(HTTP (401|403)\)$/.exec(reason);
  if (status) return t("asks for a login (HTTP {status})", { status: status[1]! });
  const app = /^(.+) (manages your lab: a VPN keeps it off the internet altogether|manages your lab: keep it behind a VPN|has no login by default: anyone can use it|has its own login)$/.exec(reason);
  if (!app) return reason;
  const name = app[1]!;
  switch (app[2]) {
    case "manages your lab: a VPN keeps it off the internet altogether": return t("{name} manages your lab: a VPN keeps it off the internet altogether", { name });
    case "manages your lab: keep it behind a VPN": return t("{name} manages your lab: keep it behind a VPN", { name });
    case "has no login by default: anyone can use it": return t("{name} has no login by default: anyone can use it", { name });
    case "has its own login": return t("{name} has its own login", { name });
    default: return reason;
  }
}

// Labels produced by internal/exposure/private.go. A machine name can itself contain “through”.
function privateLabel(label: string): string {
  const match = /^(the internet|[\da-fA-F:.]+\/\d+) through (.+)$/.exec(label);
  if (!match) return label;
  return match[1] === "the internet"
    ? t("the internet through {name}", { name: match[2]! })
    : t("{route} through {name}", { route: match[1]!, name: match[2]! });
}

function where(x: ExposureDTO): string {
  if (x.kind === "vpn") return x.router_name || x.source;
  if (x.service_name && x.device_name) return t("{service} on {device}", { service: x.service_name, device: x.device_name });
  if (x.device_name) return x.device_name;
  if (x.target_ip) return t("{target} (no known device)", { target: `${x.target_ip}${x.target_port ? ":" + x.target_port : ""}` });
  return x.backend ?? "";
}

/** The user's word that it is meant to be there holds (decision 0141). */
const accepted = (x: ExposureDTO) => !!x.accepted && !x.accepted.lapsed;

/** Accepts an exposure with a comment, or changes the comment, or takes it back. */
function AcceptForm({ x, onDone, onClose }: { x: ExposureDTO; onDone: () => void; onClose: () => void }) {
  const [note, setNote] = useState(x.accepted?.note ?? "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const save = (on: boolean) => {
    setBusy(true);
    api
      .acceptExposure(x.key, on, on ? note.trim() : "")
      .then(onDone)
      .catch((e) => (setErr(e instanceof HttpError ? e.message : t("Could not save it.")), setBusy(false)));
  };
  return (
    <form
      className="ex-accept"
      onSubmit={(e) => {
        e.preventDefault();
        save(true);
      }}
    >
      <label className="grow">
        <span>
          {t("Why is it fine?")} <span className="muted">{t("(optional)")}</span>
        </span>
        <input value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} autoFocus placeholder={t("The proxy has to be reachable; it asks for a login")} />
      </label>
      <button className="primary" disabled={busy}>
        {accepted(x) ? t("Save") : tc("exposure", "Accept")}
      </button>
      {accepted(x) && (
        <button type="button" disabled={busy} onClick={() => save(false)}>
          {t("Stop accepting")}
        </button>
      )}
      <button type="button" disabled={busy} onClick={onClose}>
        {t("Cancel")}
      </button>
      <p className="muted small">{t("It turns green and isn't counted any more. If it ever leads somewhere else or gets riskier, it comes back.")}</p>
      {err && <p className="error small">{err}</p>}
    </form>
  );
}

export function ExposurePage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const edits = useCanEdit();
  const [rep, setRep] = useState<ExposureReport | null>(null);
  const [err, setErr] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const [accepting, setAccepting] = useState<string | null>(null);
  const [show, setShow] = useState<"all" | "problems">("all");
  const load = useCallback(() => {
    api
      .exposure()
      .then((r) => (setRep(r), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : t("Could not load the exposure audit."));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: load, onCycle: load, onError: () => undefined });
  const items = useMemo(() => (rep?.items ?? []).filter((x) => show === "all" || (x.level !== "ok" && !accepted(x))), [rep, show]);
  const none = rep && rep.have.routers === 0 && rep.have.tunnels === 0;

  return (
    <div className="page">
      <PageBar stream={stream} current="exposure" />
      <main className="page-body">
        <PageHeader
          title={t("Exposure")}
          sub={
            rep && (
              <>
                {tn(rep.items.length, "{n} thing the internet can reach", "{n} things the internet can reach")}
                {rep.counts.danger > 0 && (
                  <>
                    {" · "}
                    <span className="bad">{tn(rep.counts.danger, "{n} to fix", "{n} to fix")}</span>
                  </>
                )}
                {rep.counts.warning > 0 && (
                  <>
                    {" · "}
                    <span className="warn-text">{t("{n} to check", { n: rep.counts.warning })}</span>
                  </>
                )}
                {rep.counts.accepted > 0 && <> · {tn(rep.counts.accepted, "{n} accepted", "{n} accepted")}</>}
              </>
            )
          }
        >
          <span className="seg" role="group" aria-label={t("Show")}>
            <button aria-pressed={show === "all"} onClick={() => setShow("all")}>
              {t("All")}
            </button>
            <button aria-pressed={show === "problems"} onClick={() => setShow("problems")}>
              {t("Needs a look")}
            </button>
          </span>
        </PageHeader>
        {err && <p className="error">{err}</p>}

        {rep && <OwnBlocked blockers={rep.blockers} />}

        {none && (
          <section className="card">
            <h3>{t("Rackward doesn't read your router yet")}</h3>
            <p className="muted">
              {rich("Port forwards, UPnP and VPN servers come from your router (UniFi, OpenWrt, OPNsense, pfSense); tunnel names from Cloudflare Tunnel or Pangolin; proxied names from your reverse proxy. Add them on the {sources} page.", {
                sources: <AdminLink to={{ page: "sources" }}>{t("Sources")}</AdminLink>,
              })}
            </p>
          </section>
        )}

        {rep?.upnp.map((u) => (
          <section className={`card ex-upnp ${u.enabled ? "ex-upnp-on" : ""}`} key={u.source}>
            <strong>{t("UPnP on {router}:", { router: u.router_name || u.source })}</strong>{" "}
            {u.enabled ? (
              <>
                {rich("{on} — any device on your network can open ports to the internet by itself.", { on: <span className="warn-text">{tc("UPnP", "on")}</span> })}{" "}
                {u.mappings_unknown ? t("This router doesn't list what it opened.") : tn(u.mappings, "{n} open now (listed below).", "{n} open now (listed below).")}{" "}
                {t("Turn it off unless a game console or app needs it.")}
              </>
            ) : (
              <span className="ok">{tc("UPnP", "off")}</span>
            )}
          </section>
        ))}

        {rep && rep.items.length === 0 && !none && (
          <section className="card">
            <p className="muted">{t("Nothing is reachable from the internet that Rackward can see: no forwards, tunnels or VPN servers.")}</p>
          </section>
        )}

        {items.length > 0 && (
          <section className="card ip-card">
            <table className="tbl ex-tbl">
              <thead>
                <tr>
                  <th></th>
                  <th>{t("Reachable as")}</th>
                  <th>{t("Goes to")}</th>
                  <th>{tc("exposure", "Why")}</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {items.map((x) => (
                  <Fragment key={x.key}>
                    <tr
                      className={`clickable ${open === x.key ? "row-sel" : ""} ${accepted(x) ? "" : x.level === "danger" ? "row-down" : x.level === "warning" ? "row-warn" : ""}`}
                      onClick={() => setOpen(open === x.key ? null : x.key)}
                      aria-expanded={open === x.key}
                    >
                      <td>
                        <span className={`ex-level ex-${accepted(x) ? "ok" : x.level}`}>{accepted(x) ? tc("exposure", "Accepted") : levelText[x.level]}</span>
                      </td>
                      <td>
                        {x.host ? (
                          <a href={`${x.tls ? "https" : "http"}://${x.host.replace(/^\*\./, "")}${x.path ?? ""}`} target="_blank" rel="noopener noreferrer" onClick={(e) => e.stopPropagation()}>
                            {x.label}
                          </a>
                        ) : (
                          <span className="mono">{x.label}</span>
                        )}
                        <div className="muted small">
                          {kindText[x.kind]} · {x.kind === "domain" ? x.via : x.kind === "tunnel" ? x.via : x.router_name || x.source}
                          {x.since && <> · {tc("exposure", "since {when}", { when: timeAgo(x.since) })}</>}
                        </div>
                      </td>
                      <td>
                        {x.device_id ? <a href={href({ page: "device", id: x.device_id })} onClick={(e) => e.stopPropagation()}>{where(x)}</a> : where(x)}
                      </td>
                      <td className="small">
                        {x.accepted && (
                          <p className={`ex-note ${x.accepted.lapsed ? "warn-text" : ""}`}>
                            {x.accepted.lapsed && <>{t("You accepted this before, but it leads somewhere else now or got riskier.")} </>}
                            {x.accepted.note && <>“{x.accepted.note}” </>}
                            <span className="muted">
                              {x.accepted.by
                                ? t("accepted {when} by {user}", { when: timeAgo(x.accepted.at), user: x.accepted.by })
                                : t("accepted {when}", { when: timeAgo(x.accepted.at) })}
                            </span>
                          </p>
                        )}
                        <ul className={`ex-why ${accepted(x) ? "muted" : ""}`}>
                          {x.reasons.map((r) => (
                            <li key={r}>{exposureReason(r)}</li>
                          ))}
                        </ul>
                      </td>
                      <td className="up-ignore" onClick={(e) => e.stopPropagation()}>
                        {edits && x.level !== "ok" && accepting !== x.key && (
                          <button
                            className="linklike"
                            aria-label={`${accepted(x) ? t("Change what you accepted") : tc("exposure", "Accept")}: ${x.label}`}
                            title={accepted(x) ? undefined : t("You know about it and it is meant to be there")}
                            onClick={() => setAccepting(x.key)}
                          >
                            {accepted(x) ? t("Change") : t("Accept…")}
                          </button>
                        )}
                      </td>
                    </tr>
                    {accepting === x.key && (
                      <tr className="row-detail">
                        <td colSpan={5}>
                          <AcceptForm x={x} onDone={() => (setAccepting(null), load())} onClose={() => setAccepting(null)} />
                        </td>
                      </tr>
                    )}
                    {open === x.key && (
                      <tr className="row-detail">
                        <td colSpan={5}>
                          <RouteChain chain={x.chain} />
                        </td>
                      </tr>
                    )}
                  </Fragment>
                ))}
              </tbody>
            </table>
          </section>
        )}
        {rep && <BlockedCards blockers={rep.blockers} />}
        {rep && rep.private.length > 0 && (
          <section className="card">
            <h3>{t("Open to your private network")}</h3>
            <p className="muted small">{t("Not to the internet: only machines that signed in to it can use these.")}</p>
            <ul className="plain">
              {rep.private.map((x) => (
                <li key={x.key}>
                  <span className="mono">{privateLabel(x.label)}</span>
                  <span className="muted small">
                    {" · "}
                    {x.source}
                    {x.device_id && (
                      <>
                        {" · "}
                        <a href={href({ page: "device", id: x.device_id })}>{x.device_name}</a>
                      </>
                    )}
                  </span>
                </li>
              ))}
            </ul>
          </section>
        )}
        {rep && rep.off.length > 0 && (
          <section className="card">
            <h3>{t("Configured but turned off")}</h3>
            <ul className="muted small">
              {rep.off.map((o) => (
                <li key={o} className="mono">
                  {o}
                </li>
              ))}
            </ul>
          </section>
        )}
        {rep && rep.items.length > 0 && (
          <p className="muted small">
            {t("Names on a reverse proxy count when a forward on 80 / 443 reaches the proxy. Whether a service is outdated comes with update tracking.")}
          </p>
        )}
      </main>
    </div>
  );
}
