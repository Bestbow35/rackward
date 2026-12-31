import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { Ports } from "./api";
import { gearPreset, makeLibrary, type Gear, type GearSide } from "./gear";
import { RackFace, ShelfThing, type FaceProps } from "./RackFace";

function face(...keys: string[]): GearSide {
  return { checked: true, lines: [[{ rows: 1, cols: keys.length,
    ports: keys.map((key, col) => ({ key, label: key, type: key[0] === "u" ? "usb-a" : key[0] === "s" ? "sfp+" : "rj45", row: 0, col })),
  }]] };
}

function fixture(edit: Partial<Gear> = {}): FaceProps {
  const gear: Gear = {
    id: "acme-nas", brand: "Acme", model: "NAS", kind: "storage", category: "storage", mount: "rack19", u: 2,
    bays: [{ id: "std", name: "Six", sets: [{ side: "front", size: "3.5", count: 6, rows: 3 }] }],
    faces: { front: face("p1", "s1", "u1"), rear: face("p2") },
    ...edit,
  };
  return {
    item: { id: 8, kind: gear.kind, rack_id: 1, position: 1, height: 2, gear: gear.id },
    preset: gearPreset(gear, undefined, makeLibrary([gear], [])),
    widthPx: 486, heightPx: 88, narrow: false,
  };
}

const live: Ports = {
  device_id: "storage", name: "Storage", kind: "nas",
  ports: ["eth0", "eth1"].map((name) => ({ name, display: name, source: "", physical: true, oper_up: true, links: [] })),
  faceplate: {
    source: "gear", approximate: false, match: null, height_u: 2, extra: [], layout: null,
    groups: [{ type: "rj45", rows: 1, cols: 2, ports: ["eth0", "eth1"].map((name, col) => ({
      slot: col + 1, number: col + 1, row: 0, col, kind: "rj45", label: name, interface: name, socket: "p" + (col + 1),
    })) }],
  },
  unattached: [],
};

const anchors = (html: string) => [...html.matchAll(/data-pk="8:([^"]+)"/g)].map((m) => m[1]).sort();

describe("storage sockets and shelf faces", () => {
  it("keeps the drive layout and all front sockets", () => {
    const html = renderToStaticMarkup(<RackFace {...fixture()} />);
    expect(html.match(/class="bay"/g)).toHaveLength(6);
    expect(html).toContain("grid-template-rows:repeat(3, 1fr)");
    expect(anchors(html)).toEqual(["p1", "s1", "u1"]);
  });

  it("gives a live port and each cable alias a single anchor, keeping the other NIC on the plate", () => {
    const plugs = new Map([["p1", "green"], ["nic", "blue"]]);
    const html = renderToStaticMarkup(<RackFace {...fixture()} live={live} plugs={plugs} mgmt={{ kind: "BMC", name: "Management", on: true }} />);
    expect(anchors(html)).toEqual(["bmc", "eth0", "eth1", "nic", "p1", "s1", "u1"]);
    expect(html).toContain("--cc:green");
  });

  it("shows a shelf item's own front and rear and keeps connected ports from the other side reachable", () => {
    const props = fixture();
    const item = { ...props.item, shelf_id: 7 };
    const plugs = new Map([["eth1", "blue"]]);
    const front = renderToStaticMarkup(<ShelfThing {...props} item={item} live={live} plugs={plugs} />);
    const rear = renderToStaticMarkup(<ShelfThing {...props} item={item} live={live} plugs={plugs} rear />);
    expect(anchors(front)).toEqual(["eth0", "eth1", "s1", "u1"]);
    expect(anchors(rear)).toEqual(["eth0", "eth1"]);
    expect(front).toContain("hw-bays");
    expect(rear).not.toContain("hw-bays");
    expect(front).toContain("--cc:blue");
    expect(rear).toContain("--cc:blue");
  });

  it("keeps the old shelf row when a cable key does not identify a socket", () => {
    const props = fixture({ category: "network", kind: "switch", faces: { front: face("s1", "s2") } });
    const html = renderToStaticMarkup(<ShelfThing {...props} item={{ ...props.item, shelf_id: 7 }} plugs={new Map([["p2", "red"]])} />);
    expect(anchors(html)).toEqual(["p1", "p2"]);
    expect(html).toContain("--cc:red");
  });

  it("keeps a small shelf usable when there is no room for sockets plus the extra live port", () => {
    const props = fixture();
    const html = renderToStaticMarkup(<ShelfThing {...props} item={{ ...props.item, shelf_id: 7 }} live={live} heightPx={23} />);
    expect(anchors(html)).toEqual(["eth0", "eth1"]);
    expect(html).not.toContain("hw-bays");
  });
});
