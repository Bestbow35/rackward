// The Cluster page's drawing (decisions 0139, 0143): names on the left, each beside the app it leads to, and on the right what
// the apps use. What uses one thing shares one cable: out of each app, along the thing's own lane between the columns, into its
// card. Nothing passes behind a card. Pure; ClusterGraphPage.tsx draws it with the Media diagram's cards and cables.
import { language, t, tc, tn } from "./i18n";
import type { ClusterDTO, ClusterEdge, ClusterNode } from "./api";

export const APP_H = 62;
export const NAME_H = 44;
const ROW = 14; // between two rows
const STACK = 8; // between two names of one app
const TOP = 30; // the columns' titles
const LANE = 13; // between two cables side by side, at least
const EDGE = 30; // between a card and the nearest lane, at least
const R = 10;

export interface ClusterFilter {
  /** "" = every namespace. */
  ns: string;
  q: string;
  /** Kubernetes' own parts too. */
  system: boolean;
  /** Also the ones nothing leads to and that use nothing. */
  alone: boolean;
  /** Only what is down, or not all ready. */
  only?: "down" | "warning";
}

export interface Placed {
  node: ClusterNode;
  x: number;
  y: number;
  w: number;
  h: number;
}

/** Everything that leads to one thing: its way as one line, and each user's own part of it. */
export interface Cable {
  to: ClusterNode;
  ink: string;
  /** The thing it leads to is down. */
  cut: boolean;
  d: string;
  parts: { edge: ClusterEdge; d: string; x: number; y: number }[];
}

export interface ClusterView {
  placed: Placed[];
  cables: Cable[];
  edges: ClusterEdge[];
  /** The columns there are, with where each starts. */
  cols: { title: string; x: number }[];
  /** Shown without a line, below the drawing. */
  loose: ClusterNode[];
  w: number;
  h: number;
  /** Apps left out because nothing links them. */
  alone: number;
}

const INKS: Record<string, string> = {
  domain: "grey", db: "tv", cache: "books", storage: "movies", mail: "plex", secrets: "subs", observability: "ff", app: "music", agent: "music", ci: "music", infra: "grey",
};
export const inkOf = (n: ClusterNode) => INKS[n.role] ?? "grey";

/** What the filter lets through, with the neighbours of what it finds. */
function keep(c: ClusterDTO, f: ClusterFilter) {
  const byId = new Map(c.nodes.filter((n) => f.system || !n.system).map((n) => [n.id, n]));
  const links = c.edges.filter((e) => e.from !== e.to && byId.has(e.from) && byId.has(e.to));
  const q = f.q.trim().toLowerCase();
  const near = new Map<string, Set<string>>();
  for (const e of links) for (const [a, b] of [[e.from, e.to], [e.to, e.from]] as const) near.set(a, (near.get(a) ?? new Set()).add(b));
  const hit = (n: ClusterNode) =>
    (!f.only || n.status === f.only) &&
    (!f.ns || n.namespace === f.ns) && (!q || [n.name, n.namespace ?? "", n.role, n.kind, n.image ?? ""].some((x) => x.toLowerCase().includes(q)));
  const kept = new Set<string>();
  let alone = 0;
  for (const n of byId.values()) {
    if (!hit(n)) continue;
    // Something wrong is always shown.
    if (!near.has(n.id) && !f.alone && !q && n.status !== "down" && n.status !== "warning") {
      alone++;
      continue;
    }
    kept.add(n.id);
    if (f.ns || q || f.only) near.get(n.id)?.forEach((id) => kept.add(id));
  }
  const nodes = [...kept].map((id) => byId.get(id)!);
  return { nodes, edges: links.filter((e) => kept.has(e.from) && kept.has(e.to)), alone };
}

const label = (n: ClusterNode) => `${n.namespace ?? ""}/${n.name}`;
const mean = (l: number[]) => l.reduce((a, b) => a + b, 0) / l.length;

/** A line through right angles, with round corners. */
function bend(points: [number, number][]): string {
  const p = points.filter((x, i) => i === 0 || x[0] !== points[i - 1]![0] || x[1] !== points[i - 1]![1]);
  let d = `M ${p[0]![0]} ${p[0]![1]}`;
  for (let i = 1; i < p.length; i++) {
    const [x, y] = p[i]!;
    const next = p[i + 1];
    if (!next) {
      d += ` L ${x} ${y}`;
      break;
    }
    const [px, py] = p[i - 1]!;
    const a = Math.min(R, Math.hypot(x - px, y - py) / 2);
    const b = Math.min(R, Math.hypot(next[0] - x, next[1] - y) / 2);
    const r = Math.min(a, b);
    d += ` L ${x - Math.sign(x - px) * r} ${y - Math.sign(y - py) * r} Q ${x} ${y} ${x + Math.sign(next[0] - x) * r} ${y + Math.sign(next[1] - y) * r}`;
  }
  return d;
}

interface Trunk {
  to: string;
  /** Where cards meet it from the left, and from the right. */
  left: number[];
  right: number[];
}

/** The lanes in the order that crosses the fewest cables. */
export function laneOrder(list: Trunk[]): string[] {
  const span = (t: Trunk) => [Math.min(...t.left, ...t.right), Math.max(...t.left, ...t.right)] as const;
  const inside = (ys: number[], [a, b]: readonly [number, number]) => ys.filter((y) => y > a && y < b).length;
  const cost = (a: Trunk, b: Trunk) => inside(b.left, span(a)) + inside(a.right, span(b)); // a left of b
  const out = [...list].sort((a, b) => mean([...a.right, ...a.left]) - mean([...b.right, ...b.left]));
  for (let pass = 0, moved = true; moved && pass < out.length; pass++) {
    moved = false;
    for (let i = 1; i < out.length; i++) {
      const [a, b] = [out[i - 1]!, out[i]!];
      if (cost(b, a) < cost(a, b)) {
        [out[i - 1], out[i]] = [b, a];
        moved = true;
      }
    }
  }
  return out.map((t) => t.to);
}

/** The drawing in a canvas this wide, or as narrow as it gets when that is less. */
export function clusterView(c: ClusterDTO, f: ClusterFilter, width = 0): ClusterView {
  const { nodes, edges, alone } = keep(c, f);
  const linked = new Set(edges.flatMap((e) => [e.from, e.to]));
  const byLabel = (a: ClusterNode, b: ClusterNode) => label(a).localeCompare(label(b));
  const loose = nodes.filter((n) => !linked.has(n.id)).sort(byLabel);
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const named = new Set(edges.filter((e) => byId.get(e.from)!.kind === "domain").map((e) => e.to));
  const uses = new Set(edges.filter((e) => byId.get(e.from)!.kind !== "domain").map((e) => e.from));
  const used = new Set(edges.filter((e) => byId.get(e.from)!.kind !== "domain").map((e) => e.to));
  // On the right: what others use, when it is made for that or does nothing else. A dashboard nobody uses is an app like any other.
  const behind = (n: ClusterNode) => used.has(n.id) && (n.layer === 2 || (!uses.has(n.id) && !named.has(n.id)));
  const drawn = nodes.filter((n) => linked.has(n.id));
  const domains = drawn.filter((n) => n.kind === "domain").sort(byLabel);
  const apps = drawn.filter((n) => n.kind !== "domain" && !behind(n)).sort((a, b) => (a.namespace ?? "").localeCompare(b.namespace ?? "") || Number(named.has(b.id)) - Number(named.has(a.id)) || byLabel(a, b));
  const services = drawn.filter((n) => n.kind !== "domain" && behind(n));
  const appIds = new Set(apps.map((n) => n.id));

  // Rows: an app with its names. A name that leads past the apps has a row of its own, so its cable passes no card.
  const rowOf = new Map<string, ClusterNode[]>();
  const past: ClusterNode[] = [];
  for (const d of domains) {
    const to = apps.find((a) => edges.some((e) => e.from === d.id && e.to === a.id));
    if (to) rowOf.set(to.id, [...(rowOf.get(to.id) ?? []), d]);
    else past.push(d);
  }
  const rows: { app?: ClusterNode; names: ClusterNode[] }[] = [...apps.map((app) => ({ app, names: rowOf.get(app.id) ?? [] })), ...past.map((d) => ({ names: [d] }))];

  // Widths: the cards a little wider when there is room, the rest goes to the space between them.
  const cables = [...new Set(edges.filter((e) => !(byId.get(e.from)!.kind === "domain" && appIds.has(e.to))).map((e) => e.to))];
  const isRight = new Set(services.map((n) => n.id));
  const within = (id: string) => isRight.has(id) && edges.some((e) => e.to === id && isRight.has(e.from));
  const across = cables.filter((id) => !isRight.has(id) || edges.some((e) => e.to === id && !isRight.has(e.from)));
  const beside = cables.filter(within);
  const wrong = edges.some((e) => e.errors && isRight.has(e.from)); // room for "12 failed"
  const margin = beside.length ? (wrong ? 74 : 22) + beside.length * LANE : 0;
  const gapMin = across.length ? 2 * EDGE + (across.length - 1) * LANE : 0;
  const n = Number(domains.length > 0) + Number(rows.length > 0) + Number(services.length > 0);
  const nameGap = domains.length ? 44 : 0;
  // The names as wide as the longest needs, within reason.
  const extra = domains.length ? Math.min(90, Math.max(0, Math.max(...domains.map((d) => d.name.length)) * 7.7 + 74 - 212)) : 0;
  const least = n * 212 + extra + nameGap + gapMin + margin;
  const w = Math.max(least, width);
  const spare = w - least;
  const card = 212 + Math.min(88, (spare * 0.45) / Math.max(1, n));
  const rest = w - least - (card - 212) * n;
  const first = nameGap + (domains.length ? rest * (services.length ? 0.3 : 1) : 0);
  const nameW = Math.max(card, 212 + extra);
  const appX = domains.length ? card + extra + first : 0;
  const rightX = services.length ? w - margin - card : w;

  const placed: Placed[] = [];
  const at = new Map<string, Placed>();
  const put = (node: ClusterNode, x: number, y: number, h: number) => {
    const p = { node, x, y, w: node.kind === "domain" ? nameW : card, h };
    placed.push(p);
    at.set(node.id, p);
  };
  let y = TOP;
  for (const r of rows) {
    const stack = r.names.length * NAME_H + Math.max(0, r.names.length - 1) * STACK;
    const h = Math.max(r.app ? APP_H : 0, stack);
    r.names.forEach((d, i) => put(d, 0, y + (h - stack) / 2 + i * (NAME_H + STACK), NAME_H));
    if (r.app) put(r.app, appX, y + (h - APP_H) / 2, APP_H);
    y += h + ROW;
  }
  const left = y - ROW;
  const mid = (id: string) => at.get(id)!.y + at.get(id)!.h / 2;

  // The right column: each as near the middle of what uses it as the others allow.
  const want = new Map(services.map((s) => [s.id, edges.filter((e) => e.to === s.id && at.has(e.from)).map((e) => mid(e.from))]));
  const goal = (s: ClusterNode) => {
    const own = want.get(s.id)!;
    if (own.length) return mean(own);
    const near = edges.filter((e) => e.to === s.id).flatMap((e) => want.get(e.from) ?? []); // used only by its neighbours
    return near.length ? mean(near) + 1 : left;
  };
  const right = services.map((s) => ({ s, y: goal(s) - APP_H / 2 })).sort((a, b) => a.y - b.y || byLabel(a.s, b.s));
  const step = APP_H + ROW + 8;
  const need = right.length * step - 22;
  const h = Math.max(left, TOP + need);
  right.forEach((r, i) => (r.y = Math.max(TOP, r.y, i ? right[i - 1]!.y + step : TOP)));
  for (let i = right.length - 1, floor = h - APP_H; i >= 0; i--, floor = right[i + 1]!.y - step) right[i]!.y = Math.min(right[i]!.y, floor);
  for (const r of right) put(r.s, rightX, r.y, APP_H);

  // Where each cable meets a card: spread over its side, in the order of where they go, so they don't cross right there.
  const ports = new Map<string, number>();
  const side = (id: string, items: { key: string; y: number }[]) => {
    items.sort((a, b) => a.y - b.y);
    const gap = Math.min(LANE, (APP_H - 18) / Math.max(1, items.length - 1));
    items.forEach((x, i) => ports.set(x.key, mid(id) + (i - (items.length - 1) / 2) * gap));
  };
  const rest2 = edges.filter((e) => cables.includes(e.to) && !(byId.get(e.from)!.kind === "domain" && appIds.has(e.to)));
  for (const p of placed) {
    const id = p.node.id;
    if (p.node.kind === "domain") {
      ports.set(id, mid(id));
      continue;
    }
    // An app's right side: what it uses, and its own cable when other apps use it. The same on the outer side of the last column.
    const items = rest2.filter((e) => e.from === id).map((e) => ({ key: `${id}|${e.to}`, y: mid(e.to) }));
    const users = rest2.filter((e) => e.to === id && (isRight.has(id) ? isRight.has(e.from) : true));
    if (users.length) items.push({ key: `in|${id}`, y: mean(users.map((e) => mid(e.from))) });
    side(id, items);
  }
  const from = (e: ClusterEdge) => ports.get(byId.get(e.from)!.kind === "domain" ? e.from : `${e.from}|${e.to}`)!;

  // The lanes between the columns, and those right of the last one.
  const laneX = new Map<string, number>();
  const trunk = (to: string, inner: boolean): Trunk => {
    const l = rest2.filter((e) => e.to === to && isRight.has(e.from) === inner).map(from);
    return isRight.has(to) && !inner ? { to, left: l, right: [mid(to)] } : { to, left: [...l, ports.get(`in|${to}`)!], right: [] };
  };
  const g0 = appX + (rows.length ? card : 0);
  const room = rightX - g0;
  const pitch = Math.min(34, (room - 2 * EDGE) / Math.max(1, across.length - 1));
  laneOrder(across.map((id) => trunk(id, false))).forEach((id, i) => laneX.set(`a|${id}`, g0 + room / 2 + (i - (across.length - 1) / 2) * pitch));
  laneOrder(beside.map((id) => trunk(id, true))).forEach((id, i) => laneX.set(`b|${id}`, rightX + card + (wrong ? 72 : 20) + i * LANE));
  // Into the last column at the middle of the card, or a little beside it where another cable runs at that height.
  const entry = new Map<string, number>();
  for (const id of across.filter((x) => isRight.has(x))) {
    const lane = laneX.get(`a|${id}`)!;
    const others = rest2.filter((e) => e.to !== id && !isRight.has(e.from) && laneX.get(`a|${e.to}`)! > lane).map(from);
    const clash = (y: number) => others.filter((o) => Math.abs(o - y) < 9).length;
    const own = rest2.filter((e) => e.to === id && !isRight.has(e.from)).map(from);
    const tries = [...(own.length === 1 && Math.abs(own[0]! - mid(id)) <= 20 ? own : []), ...[0, 10, -10, 20, -20].map((d) => mid(id) + d)]; // straight across when it can be
    entry.set(id, tries.reduce((best, y) => (clash(y) < clash(best) ? y : best)));
  }

  const out: Cable[] = [];
  const parts = new Map<string, Cable["parts"]>();
  for (const e of edges) {
    const s = at.get(e.from)!;
    const t = at.get(e.to)!;
    const x0 = s.x + s.w;
    let d: string;
    let y0 = mid(e.from);
    if (s.node.kind === "domain" && appIds.has(e.to)) {
      const m = (x0 + t.x) / 2;
      const y1 = Math.min(t.y + t.h - 12, Math.max(t.y + 12, y0));
      d = y0 === y1 ? `M ${x0} ${y0} L ${t.x} ${y1}` : `M ${x0} ${y0} C ${m} ${y0}, ${m} ${y1}, ${t.x} ${y1}`;
    } else {
      y0 = from(e);
      const inner = isRight.has(e.from);
      const lane = laneX.get(`${inner ? "b" : "a"}|${e.to}`)!;
      const across1 = isRight.has(e.to) && !inner;
      const y1 = across1 ? entry.get(e.to)! : ports.get(`in|${e.to}`)!;
      d = bend([[x0, y0], [lane, y0], [lane, y1], [across1 ? t.x : t.x + t.w, y1]]);
    }
    parts.set(e.to, [...(parts.get(e.to) ?? []), { edge: e, d, x: x0, y: y0 }]);
  }
  for (const [to, list] of parts) {
    // Names and users of one app are two cables: they come from different sides.
    for (const group of [list.filter((p) => byId.get(p.edge.from)!.kind === "domain"), list.filter((p) => byId.get(p.edge.from)!.kind !== "domain")]) {
      if (!group.length) continue;
      const node = byId.get(to)!;
      const ink = byId.get(group[0]!.edge.from)!.kind === "domain" ? "grey" : inkOf(node);
      out.push({ to: node, ink, cut: node.status === "down", d: group.map((p) => p.d).join(" "), parts: group });
    }
  }
  const cols = [
    ...(domains.length ? [{ title: tc("cluster", "Names"), x: 0 }] : []),
    ...(apps.length ? [{ title: t("Apps"), x: appX }] : []),
    ...(services.length ? [{ title: t("What they use"), x: rightX }] : []),
  ];
  return { placed, cables: out, edges, cols, loose, alone, w, h: placed.length ? h + 6 : 0 };
}

/** How a use is known, in words. */
export function edgeText(e: ClusterEdge): string {
  if (e.via === "traffic") {
    const n = e.requests ?? 0;
    const requests = tn(n, "{n} request in the last hour", "{n} requests in the last hour", { n: n.toLocaleString(language) });
    return e.errors ? t("{requests}, {failed}", {
      requests, failed: tn(e.errors, "{n} failed", "{n} failed", { n: e.errors.toLocaleString(language) }),
    }) : requests;
  }
  if (e.via === "ingress") return e.protocol.toUpperCase();
  return e.env ? t("set in {name}", { name: e.env }) : e.protocol;
}
