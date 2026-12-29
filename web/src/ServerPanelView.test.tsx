import { ReactFlow } from "@xyflow/react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { DeviceDTO, ServiceDTO, TopoLink, TopoNode, Topology } from "./api";
import { DeviceNodeView, type DeviceNode } from "./DeviceNodeView";
import { CardLists } from "./CardLists";
import { cardDetails, detailsHeight } from "./cardDetails";
import { ControllerRow, ServerPorts } from "./ServerPanelView";
import { type ServerPanel, serverCards, serverPlug } from "./serverCards";

it("keeps services in the native list but leaves no second section or gap under the hypervisor", () => {
  const host = { id: "host", kind: "server" } as TopoNode;
  const guest = { id: "vm", name: "guest-01", parent_id: host.id, guest_kind: "vm", present: true, status: "up" } as DeviceDTO;
  const nested: DeviceDTO = { ...guest, id: "child", name: "container-01", parent_id: "vm", guest_kind: "container" };
  const service = { id: 1, device_id: host.id, name: "service-01", check: { status: "up" } } as ServiceDTO;
  const lists = (grouped: boolean) => cardDetails([host], [guest, nested], [service], [], grouped).get(host.id)!;
  const grouped = lists(true);
  const html = renderToStaticMarkup(<CardLists id={host.id} details={grouped} />);
  expect(html).toContain('href="#/device/vm"');
  expect(html).not.toMatch(/nd-services|container-01|service-01/);
  expect(detailsHeight(grouped)).toBe(36 + 25);
  expect(detailsHeight(grouped, { look: ["no-running"] })).toBe(36);
  const native = renderToStaticMarkup(<CardLists id={host.id} details={lists(false)} />);
  expect(native).toContain("nd-services");
  expect(native).toContain("service-01");
  expect(native).toContain("container-01");
});

it.each([["HPE", "iLO"], ["Dell", "iDRAC"], ["Lenovo", "XClarity"], ["", "BMC"]])(
  "uses the management badge for %s with addresses and models hidden",
  (vendor, label) => {
    const controller = { id: "ctl", name: "Controller", present: true, status: "down", bmc_of: { device_id: "host", vendor, name: "Host" } } as TopoNode;
    const panel: ServerPanel = { controller, jacks: [{ id: "m", label, management: true, color: "var(--down)", title: "Management" }] };
    const html = renderToStaticMarkup(<><ServerPorts panel={panel} /><ControllerRow panel={panel} /></>);
    expect(html).toContain('stroke="#7c5cd6"');
    expect(html).toContain(`class="bmc-tag">${label}<`);
    expect(html).toContain('href="#/device/ctl"');
    expect(html).toContain('aria-label="down"');
    expect(html).not.toContain("undefined");
    const hidden = { ...panel, jacks: [] };
    expect(renderToStaticMarkup(<ServerPorts panel={hidden} />)).toBe("");
    expect(renderToStaticMarkup(<ControllerRow panel={hidden} />)).not.toContain("bmc-tag");
    expect(renderToStaticMarkup(<ControllerRow panel={hidden} />)).toContain('href="#/device/ctl"');
    expect(serverPlug(hidden, [{ id: "m" }], 230, 250)).toBeUndefined();
  },
);

it.each([true, false])("keeps the controller and saved card width when lists are hidden (real fronts %s)", (fronts) => {
  const host = { id: "host", name: "host", kind: "server", present: true, status: "up", bmc: { device_id: "ctl" } } as TopoNode;
  const ctl = { id: "ctl", name: "ctl", present: true, status: "up", bmc_of: { device_id: "host", vendor: "HPE" } } as TopoNode;
  const vm = { id: "vm", name: "guest-01", parent_id: host.id, guest_kind: "vm", present: true, status: "up" } as DeviceDTO;
  const link = { id: "cable", a: { device_id: ctl.id, interface: "eth0" }, b: { device_id: "sw", interface: "1" } } as TopoLink;
  const topo: Topology = { nodes: [host, ctl], links: [link], wireless: [], wifi_groups: [], wifi_more: 0, last_cycle: null };
  const ordinary = cardDetails(topo.nodes, [vm], [], []);
  expect(serverCards(topo, ordinary, fronts).owner.has(ctl.id)).toBe(false);
  const details = cardDetails(topo.nodes, [vm], [], [], true);
  const { panels, owner } = serverCards(topo, details, fronts);
  const server = panels.get(host.id)!;
  const card = { w: 360, h: 280 };
  const render = (lists: boolean) => {
    const node: DeviceNode = {
      id: host.id, type: "device", position: { x: 0, y: 0 }, width: 360, height: 280,
      data: { device: host, flash: false, card, server, details: lists ? details.get(host.id) : undefined },
    };
    return renderToStaticMarkup(<ReactFlow nodes={[node]} nodeTypes={{ device: DeviceNodeView }} width={800} height={600} />);
  };
  expect(owner.get(ctl.id)).toBe(host.id);
  const full = render(true);
  const compact = render(false);
  for (const html of [full, compact]) {
    expect(html).toMatch(/class="node node-server server-card[^"]*" style="width:360px/);
    expect(html).toContain('href="#/device/ctl"');
    expect(html.includes('class="server-ports"')).toBe(fronts);
  }
  expect(full).toContain("guest-01");
  expect(compact).not.toMatch(/guest-01|server-guests|nd-grip/);
  expect(!!serverPlug(server, [link], card.w, 172)).toBe(fronts);
  expect(link.a.device_id).toBe(ctl.id);
});
