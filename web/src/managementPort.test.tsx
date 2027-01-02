import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { DeviceLink, Ports } from "./api";
import { FaceplateView, portState } from "./Faceplate";
import { CablePorts } from "./LinkEdgeView";
import { chassisPorts, managementPort } from "./PortPanel";

const server = { id: "host", bmc: { device_id: "ctl", name: "Controller", status: "up" as const } };
const nics = ["eno1", "eno2", "eno3", "eno4"];
function example(name: string): Ports {
  const a = { device_id: "ctl", interface: "", label: name };
  const b = { device_id: "sw", interface: "Port 3", label: "Port 3" };
  const cable: DeviceLink = { a, b, local: a, remote: b, remote_name: "Switch", id: "mgmt", source: "fdb",
    status: "up", speed_mbps: 1000, confidence: 50, first_seen: "", last_seen: "" };
  return {
    device_id: "host", name: "Compute", kind: "server", unattached: [],
    ports: nics.map(n => ({ name: n, display: n, oper_up: n === "eno1", source: "proxmox", physical: true, links: [] })),
    management_port: { name, display: name, controller_id: "ctl", source: "catalog", physical: true,
      slot: 5, oper_up: true, speed_mbps: 1000, links: [cable] },
    faceplate: { source: "catalog", approximate: true, height_u: 1, match: null, extra: [], layout: null,
      groups: [{ type: "rj45", rows: 1, cols: 5, ports: [...nics, name].map((n, i) => ({
        slot: i + 1, row: 0, col: i, number: i + 1, kind: "rj45", name: n, label: i === 4 ? "Mgmt" : String(i + 1),
        mgmt_only: i === 4, interface: i === 4 ? undefined : n,
      })) }] },
  };
}

describe("dedicated management port on a physical host", () => {
  it.each(["iLO", "iDRAC"])("adds %s only while the host and controller agree", name => {
    const data = example(name);
    const before = structuredClone(data);
    const shown = chassisPorts(data, server);
    expect(shown.ports.map(p => p.name)).toEqual([...nics, name]);
    const html = renderToStaticMarkup(<FaceplateView blocks={shown.faceplate!.groups}
      ports={new Map(shown.ports.map(p => [p.name, p]))} selected={name} onSelect={() => {}} />);
    expect(html.match(/<button /g)).toHaveLength(5);
    expect(html).toContain(name + " · ");
    expect(html).toContain("Switch Port 3");
    expect(html).toContain('aria-pressed="true"');
    const links = managementPort(data, server)!.links;
    expect(renderToStaticMarkup(<CablePorts links={links} />)).toMatch(new RegExp(name + ".*Port 3"));
    expect(links[0]!.local).toEqual({ device_id: "ctl", interface: "", label: name });
    expect(chassisPorts(data, { id: "host" })).toBe(data);
    expect(chassisPorts(data, { ...server, id: "another" })).toBe(data);
    expect(chassisPorts(data, { id: "host", bmc: { ...server.bmc, device_id: "other" } })).toBe(data);
    expect(data).toEqual(before);
  });

  it("keeps an unconnected jack neutral and lists unmatched NICs once", () => {
    const data = example("iLO");
    data.management_port!.links = [];
    data.management_port!.oper_up = false;
    data.faceplate!.extra = nics;
    for (const slot of data.faceplate!.groups[0]!.ports) delete slot.interface;
    const shown = chassisPorts(data, server);
    expect(shown.faceplate!.extra).toEqual([]);
    expect(shown.faceplate!.groups.flatMap(g => g.ports.map(s => s.interface))).toEqual([...nics, "iLO"]);
    expect(portState(shown.ports[4])).toBe("absent");
    expect(portState(shown.ports[3])).toBe("down");
  });
});
