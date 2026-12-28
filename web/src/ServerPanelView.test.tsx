import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { TopoNode } from "./api";
import { ControllerRow, ServerPorts } from "./ServerPanelView";
import { type ServerPanel, serverPlug } from "./serverCards";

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
