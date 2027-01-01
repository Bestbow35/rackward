// The list of every address and what someone writes down about one (decision 0199): which rows there are, what the search
// and the filters keep, what the form starts with and what it says about an address. No React here.
import type { IPAMReport, IPDeviceRef, IPRecordInput, IPRow, SubnetDTO } from "./api";

export interface AddressRow extends IPRow {
  subnet?: SubnetDTO; // none: in no network Rackward knows
}

/** Is there anything to show? An expired lease of a device nobody knows isn't. */
export const worthShowing = (r: IPRow) => r.active || r.devices.length > 0 || !!r.record;

/** Every address, one row each: subnet by subnet, then the ones in no known subnet. */
export function allRows(rep: IPAMReport): AddressRow[] {
  return [...rep.subnets.flatMap((s) => s.ips.filter(worthShowing).map((r) => ({ ...r, subnet: s }))), ...rep.outside];
}

/** Did a source report it, besides what was typed in? */
export const isFound = (r: IPRow) => r.sources.some((s) => s !== "manual");
/** Was anything about it typed in: a record, or a device added by hand? */
export const isByHand = (r: IPRow) => !!r.record || r.sources.includes("manual");
export const isPlanned = (r: IPRow) => r.record?.status === "planned";
/** Do its record and the network disagree (decision 0206)? */
export const isToCheck = (r: IPRow) => !!r.record?.check;

export type Filter = "all" | "found" | "hand" | "planned" | "unwritten" | "check";
export const keeps: Record<Filter, (r: IPRow) => boolean> = {
  all: () => true,
  found: isFound,
  hand: isByHand,
  planned: isPlanned,
  unwritten: (r) => !isByHand(r),
  check: isToCheck,
};

/** The devices on it now: not one that is off or only has a reservation. */
export const thereNow = (r: IPRow): IPDeviceRef[] =>
  r.devices.filter((d) => (d.from_lease ? !!r.lease && !r.lease.expired && !r.lease.static : d.present && d.status !== "down"));

/** What the form offers to change so that a record agrees with the network again; nothing where only the user can tell. */
export function fixFor(rep: IPAMReport, r: IPRow | undefined): { device: IPDeviceRef } | { ip: string } | undefined {
  const x = r?.record?.check;
  if (r && x?.kind === "different") {
    const [d, more] = thereNow(r);
    return d && !more ? { device: d } : undefined;
  }
  // Its new address may have a record of its own.
  return x?.kind === "moved" && x.ip && !rowAt(rep, x.ip)?.record ? { ip: x.ip } : undefined;
}

/** Everything the search looks at. */
export function hay(r: IPRow): string {
  const x = r.record;
  return [r.ip, r.lease?.hostname, r.lease?.mac, ...r.devices.flatMap((d) => [d.name, d.interface]), x?.name, x?.description, x?.contact, x?.device_name, x?.interface, x?.mac]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
}
export const wordsOf = (q: string) => q.toLowerCase().split(/\s+/).filter(Boolean);

/** The rows of one subnet ("" = all, "-" = in none) that have every word. */
export function search(rows: AddressRow[], q: string, cidr = ""): AddressRow[] {
  const words = wordsOf(q);
  return rows.filter((r) => {
    if (cidr && (r.subnet?.cidr ?? "-") !== cidr) return false;
    if (words.length === 0) return true;
    const s = r.subnet;
    const h = `${hay(r)} ${s ? `${s.cidr} ${s.name ?? ""} ${s.reported ?? ""} ${s.vlan ? `vlan ${s.vlan}` : ""}`.toLowerCase() : ""}`;
    return words.every((w) => h.includes(w));
  });
}

interface Address {
  bits: 32 | 128;
  n: bigint;
}

/** An IPv4 or IPv6 address as a number, or null when it isn't one. */
export function parseIP(s: string): Address | null {
  const four = (x: string): bigint | null => {
    const p = x.split(".");
    if (p.length !== 4 || p.some((o) => !/^(0|[1-9]\d{0,2})$/.test(o) || Number(o) > 255)) return null;
    return p.reduce((n, o) => n * 256n + BigInt(o), 0n);
  };
  const t = s.trim().toLowerCase();
  if (!t.includes(":")) {
    const n = four(t);
    return n === null ? null : { bits: 32, n };
  }
  let text = t;
  const last = t.slice(t.lastIndexOf(":") + 1);
  if (last.includes(".")) {
    const n = four(last); // ::ffff:10.0.0.1
    if (n === null) return null;
    text = `${t.slice(0, t.lastIndexOf(":") + 1)}${(n >> 16n).toString(16)}:${(n & 0xffffn).toString(16)}`;
  }
  const halves = text.split("::");
  if (halves.length > 2) return null;
  const [a = [], b = []] = halves.map((h) => (h ? h.split(":") : []));
  const gap = 8 - a.length - b.length;
  if (halves.length === 1 ? gap !== 0 : gap < 1) return null;
  const parts = [...a, ...Array<string>(gap).fill("0"), ...b];
  if (parts.some((p) => !/^[0-9a-f]{1,4}$/.test(p))) return null;
  return { bits: 128, n: parts.reduce((n, p) => n * 65536n + BigInt(`0x${p}`), 0n) };
}

const same = (a: Address, b: Address | null) => !!b && a.bits === b.bits && a.n === b.n;

/** The smallest known subnet an address is in. */
export function subnetAt(rep: IPAMReport, ip: string): SubnetDTO | undefined {
  const a = parseIP(ip);
  if (!a) return undefined;
  let best: SubnetDTO | undefined;
  let len = -1;
  for (const s of rep.subnets) {
    const [net = "", l = ""] = s.cidr.split("/");
    const n = parseIP(net);
    const bits = Number(l);
    if (!n || n.bits !== a.bits || bits <= len) continue;
    const drop = BigInt(a.bits - bits);
    if (a.n >> drop === n.n >> drop) [best, len] = [s, bits];
  }
  return best;
}

/** The row of an address, however it is written. */
export function rowAt(rep: IPAMReport, ip: string): IPRow | undefined {
  const a = parseIP(ip);
  if (!a) return undefined;
  return (subnetAt(rep, ip)?.ips ?? rep.outside).find((r) => same(a, parseIP(r.ip)));
}

export const emptyRecord: IPRecordInput = { ip: "", name: "", description: "", contact: "", status: "in_use", device_id: "", interface: "", mac: "", virtual: false };

/** What the form opens with. */
export interface FormStart {
  id?: number; // the record; none = a new one
  input: IPRecordInput;
  cidr: string; // the subnet it starts in; "" = none
  found?: boolean; // about an address a source reported: the address itself stays as it is
}

/** A new address: the next free one of a subnet, else of the first subnet that has one. */
export function startNew(rep: IPAMReport, cidr?: string): FormStart {
  const s = rep.subnets.find((x) => x.cidr === cidr) ?? rep.subnets.find((x) => x.role !== "wan" && x.next_free) ?? rep.subnets.find((x) => x.role !== "wan");
  return { input: { ...emptyRecord, ip: s?.next_free ?? "" }, cidr: s?.cidr ?? "" };
}

/** Does the DHCP server hand it out? Then the device on it can change. */
export const handedOut = (r: IPRow) => r.use === "dynamic" || r.use === "pool";

/** What is written down about an address, or a new record about it. A device is only filled in where the address stays with it. */
export function startAt(r: AddressRow): FormStart {
  const cidr = r.subnet?.cidr ?? "";
  const x = r.record;
  if (x) {
    const input = { ip: r.ip, name: x.name ?? "", description: x.description ?? "", contact: x.contact ?? "", status: x.status, device_id: x.device_id ?? "" };
    return { id: x.id, input: { ...input, interface: x.interface ?? "", mac: x.mac ?? "", virtual: !!x.virtual }, cidr };
  }
  const [d, more] = r.devices;
  const its = d && !more && !d.from_lease && !handedOut(r) ? { device_id: d.id, interface: d.interface ?? "" } : {};
  return { input: { ...emptyRecord, ip: r.ip, ...its }, cidr, found: true };
}

export type AddressNote =
  | { kind: "none" | "empty" | "invalid" | "next" | "unknown" }
  | { kind: "recorded"; row: IPRow } // another record has it
  | { kind: "handed-out" | "used"; row: IPRow }
  | { kind: "pool"; start: string; end: string };

/** What to say about the address in the form. `self` is the record being edited, `device` the one chosen for it. */
export function noteOn(rep: IPAMReport, ip: string, self = 0, device = ""): AddressNote {
  const about = (row: IPRow) => !!self && row.record?.id === self && !device; // written about whoever is there
  if (!ip.trim()) return { kind: "empty" };
  const a = parseIP(ip);
  if (!a) return { kind: "invalid" };
  const row = rowAt(rep, ip);
  if (row?.record && row.record.id !== self) return { kind: "recorded", row };
  if (row && isFound(row) && worthShowing(row)) {
    if (handedOut(row)) return { kind: "handed-out", row };
    if (row.devices.length > 0 && !about(row) && !row.devices.some((d) => d.id === device)) return { kind: "used", row };
    return { kind: "none" };
  }
  const s = subnetAt(rep, ip);
  if (!s) return { kind: "unknown" };
  if (s.next_free && same(a, parseIP(s.next_free))) return { kind: "next" };
  const pool = (s.pools ?? []).find((p) => {
    const [from, to] = [parseIP(p.start), parseIP(p.end)];
    return from && to && from.bits === a.bits && from.n <= a.n && a.n <= to.n;
  });
  return pool ? { kind: "pool", start: pool.start, end: pool.end } : { kind: "none" };
}

/** 02:00:00:00:00:01, with dashes, dots or nothing between; or left empty. The server has the last word. */
export const macOK = (s: string) => /^$|^([0-9a-f]{1,2}[:-]){5}[0-9a-f]{1,2}$|^[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}$|^[0-9a-f]{12}$/i.test(s.trim());

/** What a record still lacks; "" = it can be saved. */
export function missing(f: IPRecordInput): "" | "address" | "name" | "mac" {
  if (!parseIP(f.ip)) return "address";
  if (!f.name.trim() && !f.description.trim() && !f.device_id && !f.virtual) return "name";
  return macOK(f.mac) ? "" : "mac";
}
