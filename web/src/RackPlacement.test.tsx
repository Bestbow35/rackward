import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it } from "vitest";
import { setCatalogForTest } from "./i18n";
import type { DeviceDetail } from "./api";
import { RackPlacement, placementMessage } from "./RackPlacement";
import { Hypervisor } from "./RackInspector";

const device = { id: "ctl", bmc_of: { device_id: "host", name: "Compute" } };

describe("a rack holds hardware", () => {
  it("uses the management host, while keeping legacy placements reachable", () => {
    const link = renderToStaticMarkup(<RackPlacement device={device} where={null} edits />);
    expect(link).toContain("#/device/host");
    expect(link).not.toContain("mount=");
    const rackOnly = { ...device, bmc_of: { item_id: 7, name: "Compute" } };
    expect(renderToStaticMarkup(<RackPlacement device={rackOnly} where={null} edits />)).toContain("#/racks?item=7");
    expect(renderToStaticMarkup(<RackPlacement device={device} where="Lab · U4" edits />)).toContain("#/racks?device=ctl");
  });

  it("never offers a rack unit to a guest, even when its host is unknown", () => {
    for (const guest_kind of ["vm", "lxc", "container", "app"] as const) {
      const guest = { id: "guest", guest_kind, parent_id: "host" };
      expect(renderToStaticMarkup(<RackPlacement device={guest} where={null} edits />)).toContain("#/device/host");
      expect(renderToStaticMarkup(<RackPlacement device={{ id: "guest", guest_kind }} where={null} edits />)).not.toContain("mount=");
    }
    const server = { id: "host" };
    expect(renderToStaticMarkup(<RackPlacement device={server} where={null} edits />)).toContain("mount=host");
    expect(renderToStaticMarkup(<RackPlacement device={server} where={null} edits={false} />)).not.toContain("mount=");
  });

  it("shows a real platform, a VM and a stopped LXC without mixing in apps", () => {
    const device = {
      id: "host", kind: "server", name: "compute-01", os: "Proxmox VE",
      guests: ["vm", "lxc", "app"].map((kind) => ({
        id: kind, parent_id: "host", name: kind, guest_kind: kind, present: true, status: kind === "lxc" ? "down" : "up",
      })),
    } as DeviceDetail;
    const html = renderToStaticMarkup(<Hypervisor device={device} />);
    expect(html).toContain("Proxmox VE · compute-01");
    expect(html).toContain("#/device/vm");
    expect(html).toContain("#/device/lxc");
    expect(html).not.toContain("#/device/app");
  });
});

describe("rack placement messages", () => {
  afterEach(() => setCatalogForTest({}));

  it("translates known conflicts without hiding other errors", () => {
    const guest = "mount the host instead of its guest";
    const controller = "mount the server instead of its management controller";
    const unlink = "unlink this device from its rack item before making it a management controller";
    expect(placementMessage(guest)).toBe(guest);
    setCatalogForTest({ [guest]: "Gast", [controller]: "Controller", [unlink]: "Lösen" });
    expect([guest, controller, unlink].map(placementMessage)).toEqual(["Gast", "Controller", "Lösen"]);
    expect(placementMessage("another error")).toBe("another error");
  });
});
