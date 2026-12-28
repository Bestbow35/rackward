import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { DeviceDTO, ServiceDTO, TopoNode } from "./api";
import { CardLists } from "./CardLists";
import { cardDetails, detailsHeight } from "./cardDetails";
import { ControllerRow, ServerPorts } from "./ServerPanelView";
import { type ServerPanel, serverPlug } from "./serverCards";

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
