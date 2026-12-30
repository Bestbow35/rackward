import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { Session } from "./api";
import { RoleProvider } from "./role";
import { ZoneField, type DeviceZone } from "./ZoneField";

const rack = { id: "rack", path: "Equipment room › Rack 01", color: "blue", locked: false };
const show = (role: string, over: Partial<DeviceZone> = {}) => renderToStaticMarkup(
  <RoleProvider session={{ role } as Session}>
    <ZoneField zone={rack} follows={false} choices={[rack]} onSet={() => {}} onNew={() => {}} {...over} />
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
