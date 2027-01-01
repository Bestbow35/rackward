// Running containers Rackward doesn't check, and why (decision 0125). The
// reasons come from internal/api/unchecked.go; the words are here.
import type { AddedPortDTO, UncheckedDTO } from "./api";
import { tr, tn } from "./i18n";

type Reason = UncheckedDTO["reason"];

// In this order on the page: what may need a look first.
const TEXT: [Reason, string][] = [
  ["looking", tr("Rackward is looking at the port you added.")],
  ["no_answer", tr("Nothing answered where Rackward tried. It may still be starting, use another port, or be blocked by a firewall.")],
  ["host_network", tr("On the host's network, where Docker lists no ports. Rackward can't tell which one is its own.")],
  ["no_address", tr("Rackward doesn't know the address of the host it runs on.")],
  ["shares", tr("Uses another container's network. Its ports are listed at that container.")],
  ["loopback", tr("Its ports are only open on the host itself (127.0.0.1), so Rackward can't reach them.")],
  ["udp", tr("Only uses UDP, which Rackward doesn't check.")],
  ["unknown", tr("Its source doesn't say which ports it uses.")],
  ["no_ports", tr("Publishes no port. That's normal for databases and background jobs.")],
];

/** One sentence: why this container isn't checked. */
export function whyUnchecked(u: Pick<UncheckedDTO, "reason">): string {
  return TEXT.find(([r]) => r === u.reason)?.[1] ?? tr("Rackward found no service on it.");
}

/** What a port added by hand came to. */
export function addedText(p: AddedPortDTO): string {
  return p.looking
    ? tr("looking at port {port}…", { port: p.port })
    : tr("nothing answered at port {port} yet, which you added", { port: p.port });
}

/** Whether naming a port can help: not when its ports are another container's, or can't be reached or checked. */
export function canCheckPort(u: UncheckedDTO): boolean {
  return ["looking", "no_answer", "host_network", "unknown", "no_ports"].includes(u.reason);
}

/** What else is known: the ports a source names, or whose network it uses. */
export function uncheckedDetail(u: UncheckedDTO): string {
  if (u.reason === "shares") return u.with ? tr("uses {name}", { name: u.with }) : "";
  const named = (u.ports ?? []).filter((p) => !u.added?.some((a) => a.port === p));
  if (named.length) return tn(named.length, "port {ports}", "ports {ports}", { ports: named.join(", ") });
  return "";
}

/** The containers matching the filter, grouped by reason. */
export function uncheckedGroups(list: UncheckedDTO[], filter = ""): { reason: Reason; why: string; items: UncheckedDTO[] }[] {
  const q = filter.trim().toLowerCase();
  const hit = list.filter((u) => q === "" || [u.name, u.host_name, u.with].some((x) => x?.toLowerCase().includes(q)));
  const known = TEXT.map(([r]) => r);
  const reasons = [...known, ...new Set(hit.map((u) => u.reason).filter((r) => !known.includes(r)))];
  return reasons
    .map((reason) => ({ reason, why: whyUnchecked({ reason }), items: hit.filter((u) => u.reason === reason) }))
    .filter((g) => g.items.length > 0);
}
