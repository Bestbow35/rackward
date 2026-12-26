import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type ClusterEdge, type ClusterGraphDTO, type ClusterNode } from "./api";

const PROTO_COLORS: Record<string, string> = {
  https: "#10b981",
  http: "#22c55e",
  postgres: "#3b82f6",
  redis: "#f97316",
  s3: "#eab308",
  smtp: "#06b6d4",
  secrets: "#818cf8",
  ai: "#a855f7",
  metrics: "#64748b",
  git: "#ec4899",
};

const KIND_BADGE: Record<string, string> = {
  domain: "DOMAIN",
  app: "APP",
  agent: "AGENT",
  db: "DB",
  cache: "CACHE",
  storage: "S3",
  ai: "AI LLM",
  mail: "SMTP",
  secrets: "SECRETS",
  observability: "OBS",
  ci: "CI/REG",
  infra: "SYS",
};

const COL_TITLES = ["Domains & Entry", "Apps & AI Agents", "Data, AI & Core"];
const COL_X = [24, 340, 680];
const NODE_W = 248;
const NODE_H = 68;
const ROW_GAP = 14;
const TOP_PAD = 46;

export function ClusterGraphPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [data, setData] = useState<ClusterGraphDTO | null>(null);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState("");
  const [nsFilter, setNsFilter] = useState<string>("all");
  const [search, setSearch] = useState("");
  const [showSystem, setShowSystem] = useState(false);
  const [selected, setSelected] = useState<string | null>(null);

  const load = useCallback(
    async (refresh = false) => {
      setLoading(true);
      setErr("");
      try {
        const res = await api.clusterGraph(refresh);
        setData(res);
      } catch (e) {
        if ((e as { status?: number })?.status === 401) {
          onLoggedOut();
          return;
        }
        setErr((e as Error).message);
      } finally {
        setLoading(false);
      }
    },
    [onLoggedOut],
  );

  useEffect(() => {
    void load(false);
  }, [load]);

  const { visibleNodes, visibleEdges, positions, svgHeight } = useMemo(() => {
    if (!data) return { visibleNodes: [] as ClusterNode[], visibleEdges: [] as ClusterEdge[], positions: {} as Record<string, { x: number; y: number }>, svgHeight: 420 };

    const allNodes = data.nodes.filter((n) => showSystem || !n.system);
    const byId = new Map(allNodes.map((n) => [n.id, n]));
    const q = search.trim().toLowerCase();

    let keptIds = new Set<string>();
    for (const n of allNodes) {
      const matchNs = nsFilter === "all" || n.namespace === nsFilter;
      const matchQ = !q || n.name.toLowerCase().includes(q) || n.namespace.toLowerCase().includes(q) || n.kind.toLowerCase().includes(q);
      if (matchNs && matchQ) keptIds.add(n.id);
    }

    // When filtering to a specific namespace, also pull in directly connected neighbors so dependencies remain visible!
    if (nsFilter !== "all" || q) {
      const extra = new Set<string>();
      for (const e of data.edges) {
        if (keptIds.has(e.from) && byId.has(e.to)) extra.add(e.to);
        if (keptIds.has(e.to) && byId.has(e.from)) extra.add(e.from);
      }
      extra.forEach((id) => keptIds.add(id));
    }

    const vNodes = allNodes.filter((n) => keptIds.has(n.id));
    const vEdges = data.edges.filter((e) => keptIds.has(e.from) && keptIds.has(e.to));

    // Group into 3 columns by layer (0, 1, 2)
    const cols: ClusterNode[][] = [[], [], []];
    for (const n of vNodes) {
      const l = n.layer >= 0 && n.layer <= 2 ? n.layer : 1;
      cols[l]?.push(n);
    }
    const pos: Record<string, { x: number; y: number }> = {};
    let maxH = 380;
    cols.forEach((col, ci) => {
      col.forEach((n, ri) => {
        const y = TOP_PAD + ri * (NODE_H + ROW_GAP);
        pos[n.id] = { x: COL_X[ci] ?? 24, y };
        maxH = Math.max(maxH, y + NODE_H + 36);
      });
    });

    return { visibleNodes: vNodes, visibleEdges: vEdges, positions: pos, svgHeight: maxH };
  }, [data, nsFilter, search, showSystem]);

  const highlighted = useMemo(() => {
    if (!selected) return null;
    const nodes = new Set<string>([selected]);
    const edges = new Set<string>();
    for (const e of visibleEdges) {
      if (e.from === selected || e.to === selected) {
        edges.add(e.id);
        nodes.add(e.from);
        nodes.add(e.to);
      }
    }
    return { nodes, edges };
  }, [selected, visibleEdges]);

  const selectedNode = useMemo(() => visibleNodes.find((n) => n.id === selected) ?? null, [visibleNodes, selected]);
  const incoming = useMemo(() => (selected ? visibleEdges.filter((e) => e.to === selected) : []), [visibleEdges, selected]);
  const outgoing = useMemo(() => (selected ? visibleEdges.filter((e) => e.from === selected) : []), [visibleEdges, selected]);

  return (
    <div style={{ padding: "16px 20px", maxWidth: 1400, margin: "0 auto" }}>
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", flexWrap: "wrap", gap: 12, marginBottom: 14 }}>
        <div>
          <h1 style={{ margin: 0, fontSize: 22 }}>Cluster Service Graph</h1>
          <p className="muted small" style={{ margin: "4px 0 0" }}>
            Logical Kubernetes &amp; Knative service dependencies (domains → apps/agents → databases, storage &amp; AI). Click any node to trace its connections.
          </p>
        </div>
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          <input
            type="search"
            placeholder="Filter services…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            style={{ padding: "6px 10px", borderRadius: 6, minWidth: 180 }}
          />
          <label className="small" style={{ display: "flex", alignItems: "center", gap: 6, cursor: "pointer" }}>
            <input type="checkbox" checked={showSystem} onChange={(e) => setShowSystem(e.target.checked)} />
            System namespaces
          </label>
          <button type="button" className="button small" onClick={() => void load(true)} disabled={loading}>
            {loading ? "Refreshing…" : "Refresh"}
          </button>
        </div>
      </div>

      {/* Namespace pills */}
      <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 14 }}>
        {["all", ...(data?.namespaces ?? [])].map((ns) => (
          <button
            key={ns}
            type="button"
            onClick={() => {
              setNsFilter(ns);
              setSelected(null);
            }}
            style={{
              padding: "4px 11px",
              borderRadius: 999,
              fontSize: 12,
              fontWeight: 600,
              cursor: "pointer",
              border: "1px solid var(--border, #334155)",
              background: nsFilter === ns ? "#3b82f6" : "transparent",
              color: nsFilter === ns ? "#fff" : "inherit",
            }}
          >
            {ns === "all" ? `All (${data?.nodes.filter((n) => showSystem || !n.system).length ?? 0})` : ns}
          </button>
        ))}
      </div>

      {err && <p className="error">{err}</p>}
      {data?.error && <p className="error">{data.error}</p>}

      <div style={{ display: "grid", gridTemplateColumns: selectedNode ? "1fr 300px" : "1fr", gap: 16, alignItems: "start" }}>
        <div
          style={{
            overflowX: "auto",
            borderRadius: 12,
            border: "1px solid var(--border, #334155)",
            background: "var(--surface, rgba(15,23,42,0.5))",
            padding: 8,
          }}
        >
          <svg
            width={960}
            height={svgHeight}
            viewBox={`0 0 960 ${svgHeight}`}
            style={{ display: "block", width: "100%", minWidth: 880, height: "auto" }}
            onClick={() => setSelected(null)}
          >
            <defs>
              {Object.entries(PROTO_COLORS).map(([k, col]) => (
                <marker key={k} id={`arrow-${k}`} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
                  <path d="M 0 1 L 10 5 L 0 9 z" fill={col} />
                </marker>
              ))}
              <marker id="arrow-err" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
                <path d="M 0 1 L 10 5 L 0 9 z" fill="#ef4444" />
              </marker>
            </defs>

            {/* Column Headers */}
            {COL_TITLES.map((title, idx) => (
              <text key={title} x={(COL_X[idx] ?? 24) + 4} y={24} fill="#94a3b8" fontSize={12} fontWeight={700} style={{ textTransform: "uppercase", letterSpacing: "0.06em" }}>
                {title}
              </text>
            ))}

            {/* Edges */}
            {visibleEdges.map((e) => {
              const p1 = positions[e.from];
              const p2 = positions[e.to];
              if (!p1 || !p2) return null;
              const sameCol = p1.x === p2.x;
              const x1 = sameCol ? p1.x + NODE_W : p1.x + NODE_W;
              const y1 = p1.y + NODE_H / 2;
              const x2 = sameCol ? p2.x + NODE_W : p2.x;
              const y2 = p2.y + NODE_H / 2;
              const d = sameCol
                ? `M ${x1} ${y1} C ${x1 + 56} ${y1}, ${x2 + 56} ${y2}, ${x2} ${y2}`
                : `M ${x1} ${y1} C ${(x1 + x2) / 2} ${y1}, ${(x1 + x2) / 2} ${y2}, ${x2} ${y2}`;
              const isErr = (e.err_1h ?? 0) > 0;
              const col = isErr ? "#ef4444" : PROTO_COLORS[e.protocol] ?? "#64748b";
              const dim = highlighted && !highlighted.edges.has(e.id);
              return (
                <g key={e.id} opacity={dim ? 0.12 : 0.85}>
                  <path
                    d={d}
                    fill="none"
                    stroke={col}
                    strokeWidth={highlighted?.edges.has(e.id) ? 2.5 : 1.6}
                    strokeDasharray={e.source === "inferred" ? "5 4" : undefined}
                    markerEnd={`url(#arrow-${isErr ? "err" : PROTO_COLORS[e.protocol] ? e.protocol : "http"})`}
                  />
                  {highlighted?.edges.has(e.id) && e.label && (
                    <text
                      x={sameCol ? x1 + 42 : (x1 + x2) / 2}
                      y={(y1 + y2) / 2 - 5}
                      textAnchor="middle"
                      fontSize={10}
                      fontWeight={600}
                      fill={col}
                    >
                      {e.label}
                    </text>
                  )}
                </g>
              );
            })}

            {/* Nodes */}
            {visibleNodes.map((n) => {
              const pos = positions[n.id];
              if (!pos) return null;
              const isSel = selected === n.id;
              const dim = highlighted && !highlighted.nodes.has(n.id);
              const statusCol = n.status === "down" ? "#ef4444" : n.status === "warn" ? "#f59e0b" : "#22c55e";
              const badge = KIND_BADGE[n.kind] ?? n.kind.toUpperCase();
              return (
                <g
                  key={n.id}
                  transform={`translate(${pos.x}, ${pos.y})`}
                  opacity={dim ? 0.25 : 1}
                  style={{ cursor: "pointer" }}
                  onClick={(ev) => {
                    ev.stopPropagation();
                    setSelected(isSel ? null : n.id);
                  }}
                >
                  <rect
                    width={NODE_W}
                    height={NODE_H}
                    rx={10}
                    fill={isSel ? "#1e3a5f" : "#1e293b"}
                    stroke={isSel ? "#60a5fa" : "#334155"}
                    strokeWidth={isSel ? 2 : 1}
                  />
                  <circle cx={14} cy={22} r={4.5} fill={statusCol} />
                  <text x={25} y={26} fill="#f8fafc" fontSize={13} fontWeight={600}>
                    {n.name.length > 22 ? n.name.slice(0, 21) + "…" : n.name}
                  </text>
                  <rect x={NODE_W - 60} y={11} width={50} height={18} rx={4} fill="#0f172a" />
                  <text x={NODE_W - 35} y={23} textAnchor="middle" fill="#94a3b8" fontSize={9} fontWeight={700}>
                    {badge}
                  </text>
                  <text x={14} y={48} fill="#94a3b8" fontSize={11}>
                    {n.namespace}
                    {n.replicas ? ` · ${n.replicas}` : ""}
                  </text>
                  {n.hosts && n.hosts.length > 0 && (
                    <text x={NODE_W - 10} y={48} textAnchor="end" fill="#64748b" fontSize={10}>
                      {(n.hosts[0] ?? "").replace("thinkstation-", "")}
                    </text>
                  )}
                </g>
              );
            })}
          </svg>
        </div>

        {selectedNode && (
          <div
            style={{
              borderRadius: 12,
              border: "1px solid var(--border, #334155)",
              background: "var(--surface, #1e293b)",
              padding: 16,
            }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "start" }}>
              <div>
                <h3 style={{ margin: 0, fontSize: 16 }}>{selectedNode.name}</h3>
                <p className="muted small" style={{ margin: "2px 0 0" }}>
                  {selectedNode.namespace} · {selectedNode.kind} {selectedNode.replicas ? `· ${selectedNode.replicas}` : ""}
                </p>
              </div>
              <button type="button" className="button small" onClick={() => setSelected(null)}>
                ✕
              </button>
            </div>
            {selectedNode.subtitle && <p className="small" style={{ marginTop: 8 }}>{selectedNode.subtitle}</p>}
            {selectedNode.hosts && selectedNode.hosts.length > 0 && (
              <div style={{ marginTop: 12 }}>
                <div className="muted small" style={{ fontWeight: 700, marginBottom: 4 }}>Physical host(s)</div>
                <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                  {selectedNode.hosts.map((h) => (
                    <span key={h} style={{ fontSize: 11, padding: "2px 8px", borderRadius: 6, background: "#0f172a", border: "1px solid #334155" }}>
                      {h}
                    </span>
                  ))}
                </div>
              </div>
            )}
            <div style={{ marginTop: 14 }}>
              <div className="muted small" style={{ fontWeight: 700, marginBottom: 4 }}>Connects to ({outgoing.length})</div>
              {outgoing.length === 0 ? (
                <p className="muted small">None</p>
              ) : (
                <ul style={{ margin: 0, paddingLeft: 16, fontSize: 12 }}>
                  {outgoing.map((e) => (
                    <li key={e.id} style={{ marginBottom: 4 }}>
                      <strong>{e.to.split("/")[1] || e.to}</strong> <span className="muted">({e.label || e.protocol})</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
            <div style={{ marginTop: 14 }}>
              <div className="muted small" style={{ fontWeight: 700, marginBottom: 4 }}>Used by ({incoming.length})</div>
              {incoming.length === 0 ? (
                <p className="muted small">None</p>
              ) : (
                <ul style={{ margin: 0, paddingLeft: 16, fontSize: 12 }}>
                  {incoming.map((e) => (
                    <li key={e.id} style={{ marginBottom: 4 }}>
                      <strong>{e.from.split("/")[1] || e.from}</strong> <span className="muted">({e.label || e.protocol})</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </div>
        )}
      </div>

      {/* Legend */}
      <div style={{ display: "flex", gap: 14, flexWrap: "wrap", marginTop: 12, fontSize: 11, color: "#94a3b8" }}>
        {Object.entries(PROTO_COLORS).map(([k, col]) => (
          <span key={k} style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
            <span style={{ width: 10, height: 3, background: col, display: "inline-block", borderRadius: 2 }} />
            {k}
          </span>
        ))}
        <span style={{ marginLeft: "auto" }}>Solid = live Istio / Knative / env • Dashed = inferred from cluster config</span>
      </div>
    </div>
  );
}
