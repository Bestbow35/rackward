// Cluster (decision 0139): the apps of a Kubernetes cluster and what uses what, as the last scan read them. Names on the left,
// apps in the middle, databases and other services on the right. Point at a card, or open it, to see its lines alone.
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type ClusterDTO, type ClusterNode } from "./api";
import { CARD, clusterView, COLUMNS, edgePath, edgeText } from "./clusterGraph";
import { Icon } from "./Icons";
import { href, useViewState } from "./route";
import { PageBar, PageHeader } from "./Shell";
import { timeAgo } from "./time";
import { useStream } from "./useStream";

const ROLES: Record<string, string> = {
  domain: "name", app: "app", agent: "agent", db: "database", cache: "cache", storage: "storage", mail: "mail", secrets: "secrets", observability: "monitoring", ci: "CI", infra: "system",
};
const dot = (n: ClusterNode) => (n.status === "down" ? "down" : n.status === "warning" ? "warn" : n.status === "off" ? "gone" : "up");
const count = (n: ClusterNode) => (n.status === "off" ? "scaled to 0" : n.want > 0 ? `${n.ready} of ${n.want} ready` : n.ready > 0 ? `${n.ready} running` : "asleep until asked");

export function ClusterGraphPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [list, setList] = useState<ClusterDTO[] | null>(null);
  const [err, setErr] = useState("");
  const [source, setSource] = useViewState("cluster", "");
  const [picked, pick, unpick] = useViewState("app", "");
  const [ns, setNs] = useState("");
  const [q, setQ] = useState("");
  const [system, setSystem] = useState(false);
  const [alone, setAlone] = useState(false);
  const [over, setOver] = useState("");
  const load = useCallback(() => {
    api
      .clusterGraph()
      .then((r) => (setList(r.clusters), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : "Could not load the cluster.");
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const stream = useStream({ onEvents: () => undefined, onCycle: load, onError: () => undefined });

  const c = list?.find((x) => x.source === source) ?? list?.[0];
  const view = useMemo(() => (c ? clusterView(c, { ns: c.namespaces.includes(ns) ? ns : "", q, system, alone }) : null), [c, ns, q, system, alone]);
  const at = useMemo(() => new Map((view?.placed ?? []).map((p) => [p.node.id, p])), [view]);
  const node = c?.nodes.find((n) => n.id === picked);
  const lit = at.has(over) ? over : at.has(picked) ? picked : "";
  const near = new Set([lit, ...(view?.edges ?? []).filter((e) => e.from === lit || e.to === lit).flatMap((e) => [e.from, e.to])]);
  const down = c?.nodes.filter((n) => n.status === "down").length ?? 0;
  const apps = c?.nodes.filter((n) => n.kind !== "domain" && !n.system).length ?? 0;

  return (
    <div className="page">
      <PageBar stream={stream} current="cluster" />
      <main className="page-body">
        <PageHeader
          title="Cluster"
          sub={
            c && (
              <>
                {apps} app{apps === 1 ? "" : "s"} in {c.source}
                {down > 0 && (
                  <>
                    {" · "}
                    <span className="bad">{down} down</span>
                  </>
                )}
                {" · read "}
                {timeAgo(c.read_at)}
              </>
            )
          }
        >
          {list && list.length > 1 && (
            <span className="seg" role="group" aria-label="Cluster">
              {list.map((x) => (
                <button key={x.source} aria-pressed={x === c} onClick={() => (setSource(x.source), setNs(""))}>
                  {x.source}
                </button>
              ))}
            </span>
          )}
        </PageHeader>
        {err && <p className="error">{err}</p>}
        {!list && !err && <p className="muted">Loading…</p>}
        {list && !c && (
          <section className="card empty">
            <Icon name="services" size={36} className="icon" />
            <h3>No Kubernetes cluster yet</h3>
            <p>Add your Kubernetes or K3s cluster as a source, and this page shows its apps and what each of them uses.</p>
            <a className="button primary" href={href({ page: "sources" })}>
              Open Sources
            </a>
          </section>
        )}
        {c && view && (
          <div className={node ? "dev-cols" : ""}>
            <section className="card kc">
              <div className="kc-tools">
                <input type="search" aria-label="Find an app" placeholder="Find an app" value={q} onChange={(e) => setQ(e.target.value)} />
                <select aria-label="Namespace" value={c.namespaces.includes(ns) ? ns : ""} onChange={(e) => setNs(e.target.value)}>
                  <option value="">All namespaces</option>
                  {c.namespaces.map((x) => (
                    <option key={x}>{x}</option>
                  ))}
                </select>
                <label className="small">
                  <input type="checkbox" checked={system} onChange={(e) => setSystem(e.target.checked)} /> Kubernetes' own parts
                </label>
                {(view.alone > 0 || alone) && (
                  <label className="small">
                    <input type="checkbox" checked={alone} onChange={(e) => setAlone(e.target.checked)} /> Apps with no known link{view.alone > 0 ? ` (${view.alone})` : ""}
                  </label>
                )}
              </div>
              {view.placed.length === 0 ? (
                <p className="muted">{q || ns ? "Nothing matches." : "No links between the apps are known yet."}</p>
              ) : (
                <div className="kc-scroll">
                  <div className="kc-canvas" style={{ width: view.w, height: view.h }} onMouseLeave={() => setOver("")}>
                    {COLUMNS.map((t, i) => (
                      <span key={t} className="kc-col" style={{ left: i * (view.w - 48 - CARD.w) / 2 }}>
                        {t}
                      </span>
                    ))}
                    <svg width={view.w} height={view.h} aria-hidden="true">
                      {view.edges.map((e) => (
                        <path key={`${e.from}|${e.to}`} d={edgePath(at.get(e.from)!, at.get(e.to)!)}
                          className={`kc-edge kc-${e.via} ${e.errors ? "bad" : ""} ${!lit ? "" : e.from === lit || e.to === lit ? "on" : "off"}`} />
                      ))}
                    </svg>
                    {view.placed.map(({ node: n, x, y }) => (
                      <button key={n.id} type="button" className={`kc-node ${lit && !near.has(n.id) ? "off" : ""}`} style={{ left: x, top: y, width: CARD.w, height: CARD.h }}
                        aria-pressed={picked === n.id} onMouseEnter={() => setOver(n.id)} onClick={() => (picked === n.id ? unpick() : pick(n.id))} title={n.name}>
                        <span className="kc-name">
                          {n.status && <span className={`dot dot-${dot(n)}`} />}
                          <b>{n.name}</b>
                          <small>{ROLES[n.role] ?? n.role}</small>
                        </span>
                        <span className="kc-sub">{n.namespace ? `${n.namespace} · ${count(n)}` : "leads to an app"}</span>
                      </button>
                    ))}
                  </div>
                </div>
              )}
              <p className="muted small kc-note">
                A line comes from an Ingress, from an address like <code>db.apps.svc</code> in an app's settings, or from Istio's count of requests. An app that names
                another one in a different way has no line.
              </p>
            </section>
            {node && <Details c={c} n={node} onPick={pick} onClose={unpick} />}
          </div>
        )}
      </main>
    </div>
  );
}

function Details({ c, n, onPick, onClose }: { c: ClusterDTO; n: ClusterNode; onPick: (id: string) => void; onClose: () => void }) {
  const lists = [
    { title: "Uses", list: c.edges.filter((e) => e.from === n.id).map((e) => ({ id: e.to, e })) },
    { title: "Used by", list: c.edges.filter((e) => e.to === n.id).map((e) => ({ id: e.from, e })) },
  ];
  const name = (id: string) => c.nodes.find((x) => x.id === id)?.name ?? id;
  return (
    <aside className="card kc-details" aria-label={n.name}>
      <header>
        <h3>{n.name}</h3>
        <button type="button" className="icon-btn ghost" onClick={onClose} aria-label="Close the details">
          <Icon name="close" size={16} />
        </button>
      </header>
      {n.kind !== "domain" && (
        <p className="small">
          <span className={`dot dot-${dot(n)}`} /> {n.kind} in {n.namespace}, {count(n)}
        </p>
      )}
      {n.reasons.length > 0 && <p className={n.status === "down" ? "bad small" : "warn-text small"}>{n.reasons.join(" · ")}</p>}
      {n.image && <p className="mono small kc-image">{n.image}</p>}
      {n.hosts.length > 0 && (
        <p className="small">
          Runs on{" "}
          {n.hosts.map((h, i) => (
            <span key={h.name}>
              {i > 0 && ", "}
              {h.device_id ? <a href={href({ page: "device", id: h.device_id })}>{h.name}</a> : h.name}
            </span>
          ))}
        </p>
      )}
      {lists.map(
        (x) =>
          x.list.length > 0 && (
            <div key={x.title}>
              <h4>{x.title}</h4>
              <ul className="kc-list">
                {x.list.map(({ id, e }) => (
                  <li key={id}>
                    <button type="button" className="linklike" onClick={() => onPick(id)}>
                      {name(id)}
                    </button>{" "}
                    <span className={`small ${e.errors ? "bad" : "muted"}`}>{edgeText(e)}</span>
                  </li>
                ))}
              </ul>
            </div>
          ),
      )}
      {n.device_id && (
        <p className="small">
          <a href={href({ page: "device", id: n.device_id })}>Its page: changes, updates and alerts</a>
        </p>
      )}
    </aside>
  );
}
