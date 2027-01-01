import { afterEach, expect, it } from "vitest";
import { ageText } from "./BackupsPage";
import { setCatalogForTest } from "./i18n";

afterEach(() => setCatalogForTest({}));

it("says the server's age in the chosen language", () => {
  expect(ageText("8 days")).toBe("8 days");
  setCatalogForTest({ "{n} days": { one: "{n} Tag", other: "{n} Tage" } });
  expect(ageText("8 days")).toBe("8 Tage");
  expect(ageText("36 h")).toBe("36 h");
});
