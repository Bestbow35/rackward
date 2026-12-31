import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { IPAMReport, IPDeviceRef, IPRow, Session } from "./api";
import { AddressDescription, AddressForm, AddressName, AddressUse, AllAddresses } from "./IPRecords";
import { startAt, startNew } from "./ipRows";
import { RoleProvider } from "./role";

const dev = (name: string, x: Partial<IPDeviceRef> = {}): IPDeviceRef => ({ id: `dev_${name}`, name, kind: "server", present: true, last_seen: "", ...x });
const row = (x: Partial<IPRow> = {}): IPRow => ({ ip: "10.0.0.5", use: "static", active: true, devices: [], sources: ["unifi"], ...x });
const rec = (x: Partial<NonNullable<IPRow["record"]>> = {}): IPRow["record"] => ({ id: 1, status: "in_use", ...x });
const html = (x: React.ReactElement) => renderToStaticMarkup(x);
const text = (x: React.ReactElement) => html(x).replace(/<[^>]+>/g, "|").replace(/\|+/g, "|");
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
  it("says when something is on a planned address, and offers the change only to who may make it", () => {
    const seen = row({ devices: [dev("nas-02")], record: rec({ status: "planned", seen: true }) });
    expect(text(<AddressUse r={seen} onInUse={none} />)).toBe("|static|planned|seen now · |Mark as in use|");
    expect(text(<AddressUse r={seen} />)).toBe("|static|planned|seen now|");
    // A reservation made ahead: nothing is on it yet.
    expect(text(<AddressUse r={row({ use: "reserved", record: rec({ status: "planned" }) })} onInUse={none} />)).toBe("|reserved|planned|");
    expect(text(<AddressUse r={row({ use: "planned", record: rec({ status: "planned" }) })} onInUse={none} />)).toBe("|planned|");
  });
  it("shows text as text", () => {
    expect(html(<AddressDescription r={row({ record: rec({ description: "<b>x</b>" }) })} />)).toContain("&lt;b&gt;x&lt;/b&gt;");
  });
});

const counts = { gateway: 0, reserved: 0, dynamic: 0, pool: 0, static: 1 };
const lan = { cidr: "10.0.0.0/24", name: "LAN", role: "lan", sources: [], size: 254, used: 1, counts, free: [], free_all: 253, scanned: true, next_free: "10.0.0.6" };
const rep = { subnets: [{ ...lan, ips: [row({ devices: [dev("sw-core-01")] }), row({ ip: "10.0.0.7", record: rec({ description: "Heating", contact: "Facilities" }) })] }], outside: [] } as unknown as IPAMReport;
const as = (role: Session["role"], x: React.ReactElement) => html(<RoleProvider session={{ mode: "password", authenticated: true, role } as Session}>{x}</RoleProvider>);

describe("the list", () => {
  const list = (edit: boolean) => <AllAddresses rep={rep} q="" cidr="" onSubnet={none} assets={null} devices={null} onEdit={edit ? none : undefined} onInUse={edit ? none : undefined} />;
  it("lets a view-only user read and not change", () => {
    const seen = as("viewer", list(false));
    expect(seen).toContain("Heating");
    expect(seen).toContain("Ask: Facilities");
    expect(seen).not.toContain("Add a description");
    expect(seen).not.toContain("ip-edit");
    expect(as("admin", list(true))).toContain("Add a description");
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
  it("can remove a record, not discard it", () => {
    const r = rep.subnets[0]!.ips[1]!;
    const s = form(startAt(r), r);
    expect(s).toContain("Remove");
    expect(s).not.toContain("Discard");
  });
});
