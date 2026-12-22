import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import type { HomeProblem, WidgetAttention } from "./api";
import { AttentionContext, AttentionView } from "./HomeOwn";

const p = (key: string, category: HomeProblem["category"], text = ""): HomeProblem => ({ key, level: "warning", category, title: key, text });
const items = [p("disk", "storage", "89 % used"), p("radarr", "app_message"), ...Array.from({ length: 10 }, (_, i) => p(`film-${i}`, "stalled"))];
const card = (a: Partial<WidgetAttention>, all = items) =>
  renderToStaticMarkup(
    <AttentionContext.Provider value={all}>
      <AttentionView a={{ max: 5, stalled: true, app_messages: true, ...a }} />
    </AttentionContext.Provider>,
  );

describe("the needs attention card (decision 0114)", () => {
  it("lists everything by default", () => {
    expect(card({})).toContain("and 7 more");
  });
  it("counts only what it is set to show", () => {
    const some = card({ stalled: false });
    expect(some).toContain("radarr");
    expect(some).not.toContain("film-");
    expect(some).not.toContain("more");
    expect(card({ app_messages: false })).toContain("and 6 more");
  });
  it("says what is hidden instead of that all is well", () => {
    expect(card({ stalled: false }, items.slice(2))).toContain("10 hidden");
    expect(card({}, [])).toContain("Nothing needs looking at");
  });
  it("keeps the full text for hovering", () => {
    expect(card({})).toContain('title="disk\n89 % used"');
  });
});
