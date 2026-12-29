// Exposure (M17, decision 0032): what the internet can reach — port forwards,
// UPnP mappings, tunnels' names, VPN servers and names on a proxy a forward
// reaches — each traced to the service and switch port behind it, and graded.
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type ExposureDTO, type ExposureLevel, type ExposureReport } from "./api";
import { RouteChain } from "./DomainsPage";
import { PageBar, PageHeader } from "./Shell";
import { href } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { AdminLink, useCanEdit } from "./role";

const levelText: Record<ExposureLevel, string> = { danger: "Fix", warning: "Check", ok: "OK" };
const kindText: Record<ExposureDTO["kind"], string> = {
  forward: "Port forward",
  upnp: "UPnP",
  tunnel: "Tunnel",
  domain: "Proxied name",
  vpn: "VPN",
};

function where(x: ExposureDTO): string {
  if (x.kind === "vpn") return x.router_name || x.source;
  if (x.service_name && x.device_name) return `${x.service_name} on ${x.device_name}`;
  if (x.device_name) return x.device_name;
  if (x.target_ip) return `${x.target_ip}${x.target_port ? ":" + x.target_port : ""} (no known device)`;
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
      .catch((e) => (setErr(e instanceof HttpError ? e.message : "Could not save it."), setBusy(false)));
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
          Why is it fine? <span className="muted">(optional)</span>
        </span>
        <input value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} autoFocus placeholder="The proxy has to be reachable; it asks for a login" />
      </label>
      <button className="primary" disabled={busy}>
        {accepted(x) ? "Save" : "Accept"}
      </button>
      {accepted(x) && (
        <button type="button" disabled={busy} onClick={() => save(false)}>
          Stop accepting
        </button>
      )}
      <button type="button" disabled={busy} onClick={onClose}>
        Cancel
      </button>
      <p className="muted small">It turns green and isn't counted any more. If it ever leads somewhere else or gets riskier, it comes back.</p>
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
        else setErr(x instanceof HttpError ? x.message : "Could not load the exposure audit.");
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
          title="Exposure"
          sub={
            rep && (
              <>
                {rep.items.length} thing{rep.items.length === 1 ? "" : "s"} the internet can reach
                {rep.counts.danger > 0 && (
                  <>
                    {" · "}
                    <span className="bad">{rep.counts.danger} to fix</span>
                  </>
                )}
                {rep.counts.warning > 0 && (
                  <>
                    {" · "}
                    <span className="warn-text">{rep.counts.warning} to check</span>
                  </>
                )}
                {rep.counts.accepted > 0 && <> · {rep.counts.accepted} accepted</>}
              </>
            )
          }
        >
          <span className="seg" role="group" aria-label="Show">
            <button aria-pressed={show === "all"} onClick={() => setShow("all")}>
              All
            </button>
            <button aria-pressed={show === "problems"} onClick={() => setShow("problems")}>
              Needs a look
            </button>
          </span>
        </PageHeader>
        {err && <p className="error">{err}</p>}

        {none && (
          <section className="card">
            <h3>Rackward doesn't read your router yet</h3>
            <p className="muted">
              Port forwards, UPnP and VPN servers come from your router (UniFi, OpenWrt, OPNsense, pfSense); tunnel names from
              Cloudflare Tunnel or Pangolin; proxied names from your reverse proxy. Add them on the <AdminLink to={{ page: "sources" }}>Sources</AdminLink> page.
            </p>
          </section>
        )}

        {rep?.upnp.map((u) => (
          <section className={`card ex-upnp ${u.enabled ? "ex-upnp-on" : ""}`} key={u.source}>
            <strong>UPnP on {u.router_name || u.source}:</strong>{" "}
            {u.enabled ? (
              <>
                <span className="warn-text">on</span> — any device on your network can open ports to the internet by itself.
                {u.mappings_unknown ? " This router doesn't list what it opened." : ` ${u.mappings} open now (listed below).`} Turn it
                off unless a game console or app needs it.
              </>
            ) : (
              <span className="ok">off</span>
            )}
          </section>
        ))}

        {rep && rep.items.length === 0 && !none && (
          <section className="card">
            <p className="muted">Nothing is reachable from the internet that Rackward can see: no forwards, tunnels or VPN servers.</p>
          </section>
        )}

        {items.length > 0 && (
          <section className="card ip-card">
            <table className="tbl ex-tbl">
              <thead>
                <tr>
                  <th></th>
                  <th>Reachable as</th>
                  <th>Goes to</th>
                  <th>Why</th>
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
                        <span className={`ex-level ex-${accepted(x) ? "ok" : x.level}`}>{accepted(x) ? "Accepted" : levelText[x.level]}</span>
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
                          {x.since && <> · since {timeAgo(x.since)}</>}
                        </div>
                      </td>
                      <td>
                        {x.device_id ? <a href={href({ page: "device", id: x.device_id })} onClick={(e) => e.stopPropagation()}>{where(x)}</a> : where(x)}
                      </td>
                      <td className="small">
                        {x.accepted && (
                          <p className={`ex-note ${x.accepted.lapsed ? "warn-text" : ""}`}>
                            {x.accepted.lapsed && "You accepted this before, but it leads somewhere else now or got riskier. "}
                            {x.accepted.note && <>“{x.accepted.note}” </>}
                            <span className="muted">
                              accepted {timeAgo(x.accepted.at)}
                              {x.accepted.by && ` by ${x.accepted.by}`}
                            </span>
                          </p>
                        )}
                        <ul className={`ex-why ${accepted(x) ? "muted" : ""}`}>
                          {x.reasons.map((r) => (
                            <li key={r}>{r}</li>
                          ))}
                        </ul>
                      </td>
                      <td className="up-ignore" onClick={(e) => e.stopPropagation()}>
                        {edits && x.level !== "ok" && accepting !== x.key && (
                          <button
                            className="linklike"
                            aria-label={`${accepted(x) ? "Change what you accepted" : "Accept"}: ${x.label}`}
                            title={accepted(x) ? undefined : "You know about it and it is meant to be there"}
                            onClick={() => setAccepting(x.key)}
                          >
                            {accepted(x) ? "Change" : "Accept…"}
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
        {rep && rep.private.length > 0 && (
          <section className="card">
            <h3>Open to your private network</h3>
            <p className="muted small">Not to the internet: only machines that signed in to it can use these.</p>
            <ul className="plain">
              {rep.private.map((x) => (
                <li key={x.key}>
                  <span className="mono">{x.label}</span>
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
            <h3>Configured but turned off</h3>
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
            Names on a reverse proxy count when a forward on 80 / 443 reaches the proxy. Whether a service is outdated comes with
            update tracking.
          </p>
        )}
      </main>
    </div>
  );
}
