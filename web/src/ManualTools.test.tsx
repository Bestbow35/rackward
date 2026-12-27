import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { DeviceDetail } from "./api";
import { isRenamed, RenameForm } from "./ManualTools";

const device = (x: Partial<DeviceDetail>) => ({ id: "dev_1", name: "ups", source: "nut", manual_fields: [], ...x }) as unknown as DeviceDetail;
const form = (d: DeviceDetail) => renderToStaticMarkup(<RenameForm d={d} onClose={() => {}} onDone={() => {}} />);

describe("renaming a device (decision 0142)", () => {
  it("knows which names are the user's", () => {
    expect(isRenamed(device({}))).toBe(false);
    expect(isRenamed(device({ manual_fields: ["name"] }))).toBe(true);
    expect(isRenamed(device({ source: "manual", manual_fields: ["name", "kind"] }))).toBe(false); // added by hand: all of it is the user's
  });
  it("offers the source's name only when there is one to go back to", () => {
    expect(form(device({}))).not.toContain("Use the source");
    const renamed = form(device({ name: "Rack UPS", reported_name: "ups", manual_fields: ["name"] }));
    expect(renamed).toContain("Use the source");
    expect(renamed).toContain("“ups”");
    expect(form(device({ name: "Printer", manual_fields: ["name"] }))).toContain("gives it no name");
  });
});
