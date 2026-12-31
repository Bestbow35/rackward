import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { Session } from "./api";
import { RoleProvider } from "./role";
import { ZoneField, type DeviceZone } from "./ZoneField";

const rack = { id: "rack", path: "Equipment room › Rack 01", color: "blue", locked: false };
const show = (role: string, over: Partial<DeviceZone> = {}) => renderToStaticMarkup(
  <RoleProvider session={{ role } as Session}>
    <ZoneField zone={rack} follows={false} auto={false} choices={[rack]} onSet={() => {}} onFollow={() => {}} onNew={() => {}} {...over} />
  </RoleProvider>,
);

it("lets an editor pick a zone and shows a viewer only its path", () => {
  expect(show("admin")).toContain("<button");
  expect(show("admin")).toContain(rack.path);
  expect(show("viewer")).toContain(rack.path);
  expect(show("viewer")).not.toContain("<button");
  expect(show("viewer", { zone: undefined })).toContain("No zone");
});

it("can't be changed in a locked zone or on Wi-Fi only, and says why", () => {
  const locked = show("admin", { zone: { ...rack, locked: true } });
  expect(locked).not.toContain("<button");
  expect(locked).toContain("This zone is locked");
  expect(show("viewer", { zone: { ...rack, locked: true } })).not.toContain("Unlock");
  const wifi = show("admin", { follows: true });
  expect(wifi).not.toContain("<button");
  expect(wifi).toContain("Follows its access point");
});

it("says that a device follows its switch, and still lets an editor choose another zone", () => {
  const auto = show("admin", { auto: true, cable: rack });
  expect(auto).toContain("Follows its switch");
  expect(auto).toContain("<button");
  expect(show("viewer", { auto: true, cable: rack })).toContain("Follows its switch");
  expect(show("admin", { cable: rack })).not.toContain("Follows its switch");
  // Its zone has no room for it: it is in none, and an editor reads what to do.
  const waits = show("admin", { auto: true, cable: rack, zone: undefined });
  expect(waits).toContain("no room for it in Equipment room › Rack 01 yet");
  expect(waits).toContain("Make the zone larger");
  expect(show("viewer", { auto: true, cable: rack, zone: undefined })).not.toContain("Make the zone larger");
});
