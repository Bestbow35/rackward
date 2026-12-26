import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { keepLive, type Live, pause } from "./live";

class Fake implements Live {
  static made: Fake[] = [];
  readyState = 1;
  onerror: ((e: Event) => void) | null = null;
  closed = false;
  constructor() {
    Fake.made.push(this);
  }
  close() {
    this.closed = true;
    this.readyState = 2;
  }
  fail(state: number) {
    this.readyState = state;
    this.onerror?.({} as Event);
  }
}

describe("keepLive", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    Fake.made = [];
  });
  afterEach(() => void vi.useRealTimers());
  const setup = (signedIn: () => Promise<boolean>) => {
    const out = vi.fn();
    const down = vi.fn();
    const k = keepLive({ open: () => new Fake(), signedIn, onDown: down, onSignedOut: out });
    return { k, out, down };
  };

  it("leaves a break to the browser and says what may be missing", () => {
    const { k, down } = setup(() => Promise.resolve(true));
    expect(k.hello()).toBe(false);
    Fake.made[0]!.fail(0);
    expect(down).toHaveBeenCalledOnce();
    vi.advanceTimersByTime(60_000);
    expect(Fake.made.length).toBe(1);
    expect(k.hello()).toBe(true);
    expect(k.hello()).toBe(false);
  });

  it("opens again once the browser has given up, also when the server can't be asked at first", async () => {
    const answers = [Promise.reject(new Error("502")), Promise.resolve(true)];
    answers[0]!.catch(() => undefined);
    const { k, out } = setup(() => answers.shift()!);
    Fake.made[0]!.fail(2);
    await vi.advanceTimersByTimeAsync(pause(0));
    expect(Fake.made.length).toBe(1);
    await vi.advanceTimersByTimeAsync(pause(1));
    expect(Fake.made.length).toBe(2);
    expect(k.hello()).toBe(true);
    expect(out).not.toHaveBeenCalled();
  });

  it("leads to the sign-in when signed out, and stops", async () => {
    const { out } = setup(() => Promise.resolve(false));
    Fake.made[0]!.fail(2);
    await vi.advanceTimersByTimeAsync(120_000);
    expect(out).toHaveBeenCalledOnce();
    expect(Fake.made.length).toBe(1);
  });

  it("does nothing after the page is left", async () => {
    const { k } = setup(() => Promise.resolve(true));
    Fake.made[0]!.fail(2);
    k.stop();
    await vi.advanceTimersByTimeAsync(120_000);
    expect(Fake.made.length).toBe(1);
    expect(Fake.made[0]!.closed).toBe(true);
  });

  it("waits longer each time, up to half a minute", () => {
    expect([0, 1, 2, 3, 4, 40].map(pause)).toEqual([2000, 4000, 8000, 16000, 30000, 30000]);
  });
});
