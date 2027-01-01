import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useAutosave } from "./autosave";

/** The saver of a form, as its buttons use it. */
function saver(save: () => Promise<void>) {
  let out!: ReturnType<typeof useAutosave>;
  const Form = () => ((out = useAutosave(save, 20)), null);
  renderToStaticMarkup(<Form />);
  return out;
}
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

describe("discarding a form that saves by itself", () => {
  beforeEach(() => void vi.stubGlobal("window", globalThis));
  afterEach(() => void vi.unstubAllGlobals());

  it("forgets a change that wasn't saved yet", async () => {
    const save = vi.fn(async () => undefined);
    const s = saver(save);
    s.queue();
    await s.drop();
    expect(s.dirty()).toBe(false); // closing the form saves what is dirty
    await wait(40);
    await s.flush();
    expect(save).not.toHaveBeenCalled();
  });
  it("waits for a save under way, so what it made can be removed", async () => {
    let made = 0;
    const s = saver(() => wait(30).then(() => void (made = 7)));
    s.queue(0);
    await wait(10);
    await s.drop();
    expect(made).toBe(7);
  });
  it("still saves what is changed after that, when the form stays open", async () => {
    const save = vi.fn(async () => undefined);
    const s = saver(save);
    s.queue();
    await s.drop();
    s.queue();
    await wait(40);
    expect(save).toHaveBeenCalledTimes(1);
  });
});
