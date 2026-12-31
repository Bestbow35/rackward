import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { IPAMReport, IPDeviceRef, IPRow, Session } from "./api";
import { AddressDescription, AddressForm, AddressName, AddressUse, AllAddresses } from "./IPRecords";
import { startAt, startNew, type Filter } from "./ipRows";
import { RoleProvider } from "./role";

const dev = (name: string, x: Partial<IPDeviceRef> = {}): IPDeviceRef => ({ id: `dev_${name}`, name, kind: "server", present: true, last_seen: "", ...x });
const row = (x: Partial<IPRow> = {}): IPRow => ({ ip: "10.0.0.5", use: "static", active: true, devices: [], sources: ["unifi"], ...x });
const rec = (x: Partial<NonNullable<IPRow["record"]>> = {}): IPRow["record"] => ({ id: 1, status: "in_use", ...x });
const html = (x: React.ReactElement) => renderToStaticMarkup(x);
const plain = (h: string) => h.replace(/<[^>]+>/g, "|").replace(/\|+/g, "|").replaceAll("&#x27;", "'");
const text = (x: React.ReactElement) => plain(html(x));
const none = () => undefined;

describe("an address in the list", () => {
  it("is called what was written down, with its device below", () => {
    expect(text(<AddressName r={row({ devices: [dev("pve-01")] })} what="Server" />)).toBe("|pve-01|Server|");
    expect(text(<AddressName r={row({ devices: [dev("pve-01")], record: rec({ name: "pve-01" }) })} what="Server" />)).toBe("|pve-01|Server|");
    expect(text(<AddressName r={row({ devices: [dev("proxy-01")], record: rec({ name: "proxy-vip" }) })} what="Server" />)).toBe("|proxy-vip|proxy-01|");
    expect(text(<AddressName r={row({ record: rec({ name: "hvac-01" }) })} />)).toBe("|hvac-01|");
  });
  it("shows both when another device is there, and links only to one that still exists", () => {
    const other = row({ devices: [dev("cam-01")], record: rec({ device_id: "dev_lock-01", device_name: "lock-01", match: "different" }) });
    expect(text(<AddressName r={other} />)).toBe("|cam-01|written down for |lock-01|");
    const mac = row({ devices: [dev("cam-01")], record: rec({ name: "lock-01", mac: "02:00:00:00:00:01", match: "different" }) });
    expect(text(<AddressName r={mac} />)).toBe("|lock-01|cam-01| · written down with MAC 02:00:00:00:00:01|");
    const gone = html(<AddressName r={row({ record: rec({ device_id: "dev_old", device_name: "old-nas", device_gone: true }) })} />);
    expect(gone).toContain("old-nas");
    expect(gone).toContain("not in the inventory any more");
    expect(gone).not.toContain("href");
  });
  it("keeps saying that it was planned", () => {
    expect(text(<AddressUse r={row({ record: rec({ status: "planned", seen: true }) })} />)).toBe("|static|planned|");
    // A reservation made ahead: nothing is on it yet.
    expect(text(<AddressUse r={row({ use: "reserved", record: rec({ status: "planned" }) })} />)).toBe("|reserved|planned|");
    expect(text(<AddressUse r={row({ use: "planned", record: rec({ status: "planned" }) })} />)).toBe("|planned|");
  });
  it("shows text as text", () => {
    expect(html(<AddressDescription r={row({ record: rec({ description: "<b>x</b>" }) })} />)).toContain("&lt;b&gt;x&lt;/b&gt;");
  });
});

// Decision 0206: one sentence, once, with the way to settle it.
describe("where a record and the network disagree", () => {
  const ago = (days: number) => new Date(Date.now() - days * 864e5).toISOString();
  const said = (r: IPRow, edit = true) => text(<AddressName r={r} what="Server" onEdit={edit ? none : undefined} onInUse={edit ? none : undefined} />);
  const lock = { device_id: "dev_lock-01", device_name: "lock-01" };
  it("names the device that is there and the one that was written down", () => {
    const other = row({ devices: [dev("cam-01")], record: rec({ ...lock, match: "different", seen: true, check: { kind: "different" } }) });
    expect(said(other)).toBe("|cam-01|Server|Written down for |lock-01|, not for this device. |Change the record|");
    expect(said({ ...other, record: { ...other.record!, name: "Front door" } }, false)).toBe("|Front door|Used by |cam-01|. It's written down for |lock-01|.|");
    const mac = row({ devices: [dev("cam-01")], record: rec({ mac: "02:00:00:00:00:01", match: "different", check: { kind: "different" } }) });
    expect(said(mac, false)).toBe("|cam-01|Server|Written down with another MAC address: 02:00:00:00:00:01.|");
  });
  it("says when a planned address is in use, and by whom", () => {
    const planned = (x: Partial<IPRow>, y: Partial<NonNullable<IPRow["record"]>> = {}) => row({ ...x, record: rec({ name: "nas-02", status: "planned", seen: true, check: { kind: "planned" }, ...y }) });
    expect(said(planned({ devices: [dev("cam-01"), dev("old", { present: false }), dev("off", { status: "down" })] }))).toBe("|nas-02|Planned, but in use by |cam-01|. |Mark as in use|");
    expect(said(planned({ devices: [dev("nas-02")] }, { match: "expected" }))).toBe("|nas-02|Server|nas-02| is here now, as planned. |Mark as in use|");
    expect(said(planned({ lease: { hostname: "phone", source: "gw" } }), false)).toBe("|nas-02|DHCP: phone|Planned, but in use by phone.|");
  });
  it("says where a device went, and asks about one that is gone", () => {
    const gone = (check: NonNullable<IPRow["record"]>["check"], x = {}) => row({ active: false, record: rec({ ...lock, check, ...x }) });
    expect(said(gone({ kind: "moved", ip: "10.0.0.45", since: ago(1) }))).toBe("|lock-01|lock-01| moved to |10.0.0.45| (24 h ago). |Change the record|");
    expect(said(gone({ kind: "deleted" }, { device_gone: true, name: "Front door" }), false)).toBe("|Front door|lock-01 isn't in the inventory any more. Is this address still in use?|");
    expect(said(gone({ kind: "unseen", since: ago(45) }), false)).toBe("|lock-01|lock-01| hasn't been seen for 45 days. Is this address still in use?|");
  });
});

const counts = { gateway: 0, reserved: 0, dynamic: 0, pool: 0, static: 1 };
const lan = { cidr: "10.0.0.0/24", name: "LAN", role: "lan", sources: [], size: 254, used: 1, counts, free: [], free_all: 253, scanned: true, next_free: "10.0.0.6" };
const rep = { subnets: [{ ...lan, ips: [row({ devices: [dev("sw-core-01")] }), row({ ip: "10.0.0.7", record: rec({ description: "Heating", contact: "Facilities" }) })] }], outside: [] } as unknown as IPAMReport;
const as = (role: Session["role"], x: React.ReactElement) => html(<RoleProvider session={{ mode: "password", authenticated: true, role } as Session}>{x}</RoleProvider>);

describe("the list", () => {
  const list = (edit: boolean, r = rep, filter: Filter = "all") => <AllAddresses rep={r} q="" filter={filter} onFilter={none} cidr="" onSubnet={none} assets={null} devices={null} onEdit={edit ? none : undefined} onInUse={edit ? none : undefined} />;
  it("lets a view-only user read and not change", () => {
    const seen = as("viewer", list(false));
    expect(seen).toContain("Heating");
    expect(seen).toContain("Ask: Facilities");
    expect(seen).not.toContain("Add a description");
    expect(seen).not.toContain("ip-edit");
    expect(as("admin", list(true))).toContain("Add a description");
  });
  it("has a filter for what to check only when there is something", () => {
    expect(as("admin", list(true))).not.toContain("To check");
    const other = { ...rep, outside: [row({ ip: "192.0.2.5", devices: [dev("cam-01")], record: rec({ device_id: "dev_x", device_name: "x", match: "different", check: { kind: "different" } }) })] };
    expect(as("admin", list(true, other))).toContain("To check");
    const only = as("admin", list(true, other, "check"));
    expect(only).toContain("192.0.2.5");
    expect(only).not.toContain("sw-core-01");
    // The last one was settled while it was open: the filter stays until another is chosen.
    expect(as("admin", list(true, rep, "check"))).toContain("Nothing to check");
  });
  it("says with what to check what becomes of a device that is switched off", () => {
    const why = "A device that is switched off shows up here after 30 days, unless it's marked |Fine when it's off| on its page.";
    expect(plain(as("viewer", list(true, rep, "check")))).toContain(why);
    expect(plain(as("admin", list(true)))).not.toContain("switched off");
  });
  it("lists what nobody wrote anything about", () => {
    const open = as("admin", list(true, rep, "unwritten"));
    expect(open).toContain("sw-core-01");
    expect(open).not.toContain("Heating");
  });
  it("has no asset column until the assets are read", () => {
    expect(as("admin", list(true))).not.toContain("Asset record");
  });
});

describe("the form", () => {
  const form = (start: Parameters<typeof AddressForm>[0]["start"], r?: IPRow) => html(<AddressForm rep={rep} start={start} row={r} devices={[]} onOpen={none} onDone={none} />);
  it("offers the next free address", () => {
    const s = form(startNew(rep));
    expect(s).toContain('value="10.0.0.6"');
    expect(s).toContain("The next free one outside the DHCP pool");
    expect(s).toContain("add a reservation there too");
    expect(s).toContain("Discard");
  });
  it("leaves a discovered address as it is", () => {
    const r = rep.subnets[0]!.ips[0]!;
    const s = form(startAt(r), r);
    expect(s).toContain("Describe 10.0.0.5");
    expect(s).not.toContain("Planned");
    expect(s).not.toContain("10.0.0.20"); // no address field
  });
  it("offers what it takes to agree again, and does nothing by itself", () => {
    const other = row({ ip: "10.0.0.8", devices: [dev("cam-01")], record: rec({ device_id: "dev_lock-01", device_name: "lock-01", match: "different", check: { kind: "different" } }) });
    expect(form(startAt(other), other)).toContain("Write down cam-01 instead");
    expect(form(startAt(other), other).match(/Used by/g)).toHaveLength(1);
    const moved = (ip: string) => row({ ip: "10.0.0.8", record: rec({ device_id: "dev_lock-01", device_name: "lock-01", check: { kind: "moved", ip } }) });
    const s = form(startAt(moved("10.0.0.45")), moved("10.0.0.45"));
    expect(s).toContain("Change the address to that");
    expect(s).toContain('value="10.0.0.8"');
    expect(form(startAt(moved("10.0.0.7")), moved("10.0.0.7"))).not.toContain("Change the address to that"); // it has a record of its own
    const plain = rep.subnets[0]!.ips[1]!;
    expect(form(startAt(plain), plain)).not.toContain("ip-fix");
  });
  it("can remove a record, not discard it", () => {
    const r = rep.subnets[0]!.ips[1]!;
    const s = form(startAt(r), r);
    expect(s).toContain("Remove");
    expect(s).not.toContain("Discard");
  });
});
