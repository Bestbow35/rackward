import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { IPAMReport, SubnetDTO } from "./api";
import { allRows, search } from "./ipRows";
import { reportedName, SubnetName } from "./SubnetName";

const subnet = (x: Partial<SubnetDTO>) => ({ cidr: "10.0.20.0/24", role: "", sources: [], ips: [{ ip: "10.0.20.5", use: "static", active: true, devices: [], sources: [] }], ...x }) as unknown as SubnetDTO;
const save = () => Promise.resolve();
const html = (x: Partial<SubnetDTO>, edit = true) => renderToStaticMarkup(<SubnetName s={subnet(x)} onSave={edit ? save : undefined} />);

describe("a subnet's name", () => {
  it("can be changed, and added where there is none", () => {
    expect(html({ name: "Clients" })).toContain('aria-label="Rename subnet Clients"');
    expect(html({})).toContain("Add a name");
    expect(html({ name: "<b>x</b>" })).toContain("&lt;b&gt;x&lt;/b&gt;");
  });
  it("is only read by a view-only user", () => {
    expect(html({ name: "Clients" }, false)).toBe("Clients");
    expect(html({}, false)).toBe('<span class="muted">no name</span>');
  });
  it("knows what its sources call it", () => {
    expect(reportedName(subnet({ name: "dhcp" }))).toBe("dhcp");
    expect(reportedName(subnet({ name: "Clients", named: true, reported: "dhcp" }))).toBe("dhcp");
    expect(reportedName(subnet({ name: "Clients", named: true }))).toBe("");
  });
  it("is found by either name", () => {
    const rows = allRows({ subnets: [subnet({ name: "Clients", named: true, reported: "dhcp" })], outside: [] } as unknown as IPAMReport);
    for (const q of ["clients", "dhcp"]) expect(search(rows, q)).toHaveLength(1);
    expect(search(rows, "servers")).toHaveLength(0);
  });
});
