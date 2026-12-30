import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { AttachedLink, HealthDTO } from "./api";
import { HealthTable } from "./HealthPage";
import { Usb, usbKnown, usbPrinter } from "./Usb";

const usb: AttachedLink = { device_id: "prn", device_name: "printer-01", host_id: "pi", host_name: "pi-01", type: "usb" };
const item = (detail: Record<string, unknown>) =>
  ({ device_id: "prn", device_name: "printer-01", kind: "printer", name: "printer", status: "ok", summary: "", reasons: [], source: "cups", since: "2026-12-01T00:00:00Z", read_at: "2026-12-01T00:00:00Z", detail }) as unknown as HealthDTO;
const html = (id: string, attached: AttachedLink[] | undefined, health: HealthDTO[] = []) => renderToStaticMarkup(<Usb id={id} attached={attached} health={health} />);

describe("USB on a device's pages", () => {
  it("names the machine of a printer, with a link", () => {
    expect(html("prn", [usb])).toMatch(/USB, on <a href="[^"]*pi">pi-01<\/a>/);
  });
  it("lists a machine's USB devices", () => {
    expect(html("pi", [usb])).toMatch(/USB devices.*printer-01/);
  });
  it("says when the machine isn't known yet", () => {
    expect(html("prn", [], [item({ server: "192.0.2.10" })])).toContain("its machine isn&#x27;t known yet (192.0.2.10)");
    expect(html("prn", [], [item({ server: "" })])).toContain("its machine isn&#x27;t known yet</p>");
  });
  it("says nothing about other devices, or with an older server", () => {
    expect(html("nas", [usb])).toBe("");
    expect(html("prn", undefined)).toBe("");
    expect(usbKnown("nas", [usb], [])).toBe(false);
    expect(usbKnown("pi", [usb], [])).toBe(true);
  });
});

describe("who is offered Wi-Fi", () => {
  it("is not a USB printer, but still the machine it is plugged into", () => {
    expect(usbPrinter("prn", [usb], [])).toBe(true);
    expect(usbPrinter("prn", [], [item({})])).toBe(true); // its machine isn't known yet
    expect(usbPrinter("pi", [usb], [])).toBe(false);
    expect(usbPrinter("pi", undefined, [])).toBe(false);
  });
});

describe("a printer's health", () => {
  it("shows the queue, the supplies with a known level and where it is", () => {
    const supplies = [{ name: "Black toner", type: "toner", level: 60, low: 5 }, { name: "Drum", type: "drum", level: -1, low: 0 }];
    const out = renderToStaticMarkup(<HealthTable items={[item({ state: "stopped", supplies, location: "Study" })]} onChanged={() => {}} />);
    expect(out).toContain("stopped · Black toner 60% · Study");
    expect(out).not.toContain("Drum");
    expect(out.match(/printer/gi)).toHaveLength(1); // not "Printer printer"
    expect(() => renderToStaticMarkup(<HealthTable items={[item({ supplies: null })]} onChanged={() => {}} />)).not.toThrow();
  });
});
