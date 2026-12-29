import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as gear from "./gear";
import { GearPicker, gearLine } from "./GearPicker";

const wide: gear.Gear = { id: "acme-sw24", brand: "Acme", model: "SW-24", category: "network", kind: "switch", u: 1, mount: "rack19", faces: {} };
const mini: gear.Gear = { ...wide, id: "acme-sw8", model: "SW-8", mount: "rack10" };

const picker = (initial: string, rack?: 10 | 19) => renderToStaticMarkup(<GearPicker initial={initial} rack={rack} onPick={() => {}} />);

beforeEach(() => {
  vi.spyOn(gear, "useGear").mockReturnValue({ lib: gear.makeLibrary([wide, mini], []), ready: true, error: "" });
});
afterEach(() => vi.restoreAllMocks());

describe("rack width in the exact model picker", () => {
  it("explains why the only match is missing and offers to show it", () => {
    const html = picker("sw24", 10);
    expect(html).toContain("10″ rack");
    expect(html).toContain("The only match is a 19″ model.");
    expect(html).toContain("Show 19″ models");
    expect(html).not.toContain("No exact model matches");
    expect(html).not.toContain("Acme SW-24");
  });

  it("counts hidden matches alongside visible ones", () => {
    const html = picker("switch", 10);
    expect(html).toContain("1 matching 19″ model hidden");
    expect(html).toContain("Acme SW-8");
    expect(html).not.toContain("Acme SW-24");
  });

  it("does not blame the rack when nothing matches the search", () => {
    const html = picker("missing", 10);
    expect(html).toContain("No exact model matches");
    expect(html).not.toContain("Show 19″ models");
  });

  it("labels a revealed 19″ mount only in a 10″ rack", () => {
    expect(gearLine(wide, 10)).toContain("19″");
    expect(gearLine(wide, 19)).not.toContain("19″");
    expect(gearLine(mini, 10)).toContain("10″");
    expect(gearLine({ ...wide, mount: "desk" }, 10)).not.toContain("19″");
  });

  it("does not mistake NetBox's default mount for a known width", () => {
    expect(gearLine({ ...wide, id: "nb/acme-sw24", netbox: "acme-sw24" }, 10)).not.toContain("19″");
    expect(gearLine({ ...wide, netbox: "acme-sw24" }, 10)).toContain("19″");
  });

  it("leaves 19″ racks and searches outside a rack unrestricted", () => {
    for (const rack of [19, undefined] as const) {
      const html = picker("sw24", rack);
      expect(html).toContain("Acme SW-24");
      expect(html).not.toContain("Show 19″ models");
    }
  });
});
