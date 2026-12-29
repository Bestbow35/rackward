import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import { AcceptedNote, canAccept } from "./AcceptHealth";
import type { HealthDTO } from "./api";
import { canBeOff } from "./FineOff";

const item = (x: Partial<HealthDTO>) => ({ device_id: "pve", kind: "storage", name: "nas", status: "degraded", reasons: [], ...x }) as HealthDTO;

it("offers it for what is in trouble, but not for backups or a UPS", () => {
  expect(canAccept(item({}))).toBe(true);
  expect(canAccept(item({ status: "ok" }))).toBe(false);
  expect(canAccept(item({ kind: "backup" }))).toBe(false);
  expect(canAccept(item({ kind: "ups" }))).toBe(false);
});

it("says whether the word still counts, with the comment", () => {
  const at = new Date().toISOString();
  const said = (x: Partial<HealthDTO>, lapsed = false) => renderToStaticMarkup(<AcceptedNote h={item({ accepted: { at, note: "on once a week", lapsed }, ...x })} />);
  expect(said({ status: "ok", was: "degraded" })).toContain("Fine as it is. “on once a week”");
  expect(said({ status: "ok" })).toContain("Well now");
  expect(said({}, true)).toContain("something else, or worse");
});

it("never lets what the network needs be off", () => {
  expect(canBeOff({ kind: "nas" })).toBe(true);
  expect(canBeOff({ kind: "switch" })).toBe(false);
  expect(canBeOff({ kind: "other", guest_kind: "vm" })).toBe(true);
});
