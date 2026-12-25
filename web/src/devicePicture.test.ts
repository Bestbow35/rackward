import { describe, expect, it } from "vitest";

import { pictureOf, type Pictured } from "./devicePicture";

const of = (x: Partial<Pictured>) => pictureOf({ kind: "client", ...x });

describe("pictureOf", () => {
  it("knows cameras by their model, whatever they are called", () => {
    const cam = (model: string, name = "Front") => of({ kind: "other", vendor: "Ubiquiti", model, name });
    expect(cam("G4 Pro")).toBe("bullet");
    expect(cam("G5 Bullet", "Garage")).toBe("bullet");
    expect(cam("AI Pro")).toBe("bullet");
    expect(cam("G4 Instant", "Living room TV")).toBe("mini");
    expect(cam("G5 Turret Ultra")).toBe("dome");
    expect(cam("G4 Dome")).toBe("dome");
    expect(cam("G6 Pro Entry")).toBe("doorbell");
    expect(cam("G4 Doorbell Pro")).toBe("doorbell");
    expect(cam("Chime PoE", "Doorbell chime")).toBe("chime");
    expect(cam("UA Hub Door Mini", "Doorbell")).toBe("hub");
    expect(of({ vendor: "Reolink", model: "RLC-810A" })).toBe("bullet");
  });

  it("knows the rest by name or maker", () => {
    const names: [string, string][] = [
      ["cam-garden-01", "bullet"], ["cam2", "bullet"], ["dome cam", "dome"], ["door-hub-01", "hub"], ["Office printer", "printer"],
      ["Anns-iPhone", "phone"], ["S24-Ultra-of-Ann", "phone"], ["Galaxy-Tab-A9", "tablet"], ["speaker-living", "speaker"], ["htpc-01", "tv"],
      ["Bedroom TV", "tv"], ["desktop-01", "laptop"], ["ws-01", "laptop"], ["KS220", "dimmer"], ["plug-desk", "plug"], ["Nest-Thermostat-1", "thermostat"],
    ];
    for (const [name, want] of names) expect([name, of({ name })]).toEqual([name, want]);
    expect(of({ vendor: "Bose Corporation", name: "10.0.0.9" })).toBe("speaker");
    expect(of({ vendor: "American Power Conversion Corp", name: "10.0.0.60" })).toBe("ups");
    expect(of({ kind: "other", vendor: "American Power Conversion", model: "Smart-UPS 1500", name: "rack" })).toBe("ups");
    expect(of({ kind: "other", vendor: "APC", model: "AP8853", name: "pdu-01" })).toBeUndefined();
    expect(of({ vendor: "Tesla,Inc.", name: "Tesla" })).toBe("car");
    expect(of({ vendor: "Tesla,Inc.", name: "TeslaWallConnector_1" })).toBeUndefined();
  });

  it("doesn't guess", () => {
    for (const name of ["10.0.0.7", "espressif", "Camden", "Hallway", "vulcan", "groups-01", "Garage door", "pcie-box", "scamp"]) expect([name, of({ name })]).toEqual([name, undefined]);
    expect(of({ vendor: "Samsung Electronics Co.,Ltd", name: "Dishwasher" })).toBeUndefined();
  });

  it("leaves network gear and servers their own icon, and gives every access point the same", () => {
    expect(of({ kind: "ap", name: "Hall" })).toBe("ap");
    for (const kind of ["router", "switch", "server", "nas", "unmanaged"] as const) expect(of({ kind, name: "cam-switch" })).toBeUndefined();
  });
});
