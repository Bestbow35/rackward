import { afterEach, describe, expect, it, vi } from "vitest";
import { api, type ManualDeviceInput, type WidgetDef } from "./api";
import { cardKinds, makeCard } from "./HomeAddCard";
import { addOnce } from "./ManualTools";

afterEach(() => void vi.restoreAllMocks());

describe("trying again after half of it worked", () => {
  it("adds a device once, and keeps what was changed since", async () => {
    const add = vi.spyOn(api, "addDevice").mockResolvedValue({ id: "dev_1" });
    const edit = vi.spyOn(api, "editDevice").mockResolvedValue({ id: "dev_1" });
    const d: ManualDeviceInput = { name: "desk switch", kind: "unmanaged", vendor: "", model: "", mgmt_ip: "", ports: 8 };
    const first = await addOnce(null, d); // its cable fails now
    expect((await addOnce(first, { ...d })).id).toBe("dev_1");
    expect(edit).not.toHaveBeenCalled();
    const again = await addOnce(first, { ...d, name: "den switch" });
    expect(edit).toHaveBeenCalledWith("dev_1", { ...d, name: "den switch" });
    await addOnce(again, { ...d, name: "den switch" });
    expect(edit).toHaveBeenCalledTimes(1);
    expect(add).toHaveBeenCalledTimes(1);
  });

  it("opens the card that is there when its widget couldn't be added", async () => {
    vi.spyOn(api, "addLink").mockResolvedValue({ key: "link:1" });
    const widget = vi.spyOn(api, "addWidget").mockResolvedValue({ id: 3 });
    const clock = cardKinds.find((k) => k.slug === "clock")!;
    const def = { slug: "clock", no_url: true, inputs: [], fields: [] } as unknown as WidgetDef;
    expect(await makeCard(clock, def, "At a glance", 60)).toEqual({ key: "link:1" });
    widget.mockRejectedValue(new Error("no"));
    expect(await makeCard(clock, def, "At a glance", 60)).toEqual({ key: "link:1", setup: "clock" });
    expect(await makeCard(clock, { ...def, no_url: false }, "At a glance", 60)).toEqual({ key: "link:1", setup: "clock" });
  });
});
