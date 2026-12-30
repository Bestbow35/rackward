import { ReactFlowProvider } from "@xyflow/react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import type { Switch } from "./MapTools";
import type { Topology as Topo } from "./api";
import { changedNodes, Topology } from "./Topology";

let items: Switch[];
vi.mock("./MapTools", () => ({
  ViewMenu: ({ switches }: { switches: Switch[] }) => {
    items = switches;
    return null;
  },
}));
vi.mock("./usePhone", async (load) => ({ ...await load<typeof import("./usePhone")>(), useMedia: () => false }));

afterEach(() => { vi.unstubAllGlobals(); });

it("remembers bundling separately from square cables", () => {
  const values = new Map<string, string>();
  vi.stubGlobal("window", { history: { state: null }, matchMedia: () => ({ matches: false }) });
  vi.stubGlobal("localStorage", { getItem: (k: string) => values.get(k), setItem: (k: string, v: string) => values.set(k, v) });
  const read = () => {
    renderToStaticMarkup(<ReactFlowProvider><Topology onLoggedOut={() => {}} /></ReactFlowProvider>);
    return items.find((s) => s.label === "Bundle cables");
  };
  const initial = read();
  expect(initial?.on).toBe(true);
  initial!.toggle();
  expect(read()?.on).toBe(false);
  expect([...values]).toEqual([["rackward.bundles", "off"]]);
  values.set("rackward.cables", "straight");
  expect(read()).toBeUndefined();
  values.set("rackward.cables", "square");
  expect(read()?.on).toBe(false);
  items.find((s) => s.label === "Bundle cables")!.toggle();
  expect(read()?.on).toBe(true);
  expect(values.get("rackward.cables")).toBe("square");
});

it("flashes a device that was plugged in over USB", () => {
  const before = { nodes: [{ id: "pi" }, { id: "prn" }], links: [], wireless: [] } as unknown as Topo;
  const usb = { device_id: "prn", device_name: "printer-01", host_id: "pi", host_name: "pi-01", type: "usb" as const };
  expect(changedNodes(before, { ...before, attached: [usb] })).toEqual(["prn"]);
});
