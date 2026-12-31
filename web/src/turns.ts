import { useCallback, useEffect, useRef, useState } from "react";

export type InTurn = <T>(edit: (ready: () => Promise<boolean>, before?: { done: boolean }) => Promise<T>) => Promise<T | undefined>;

/** Edits that come one after another. Each starts when the one before it is done and `ready` says that the map shows
 * what came of it, also when it was refused. `ready` answers false when that can't be told any more: then nothing is
 * done. An edit that reads something first asks `ready` again after it. It is also told what the one it had to wait for
 * came to; undefined when there was none. */
export function takeTurns(ready: () => Promise<boolean>): InTurn {
  let last: Promise<unknown> = Promise.resolve();
  let waiting = 0;
  return (edit) => {
    const waits = waiting++ > 0;
    const mine = last.then(async (was) => ((await ready()) ? edit(ready, waits ? { done: !!was } : undefined) : undefined));
    last = mine.catch(() => undefined).finally(() => waiting--);
    return mine;
  };
}

/** Undo belongs to the last edit in the queue, even if an earlier edit is still on screen.
 * A refused edit must not cause Undo to take back the change before it. `later` is when something was changed
 * after it without a turn, such as a card that was dragged: then Undo is for that, whatever came of the edit. */
export function undoInTurn(inTurn: InTurn, undo: () => Promise<boolean>, later = false) {
  return inTurn(async (_, before) => before && !before.done && !later ? false : undo());
}

/** Waits until React has drawn everything set before the call. False when the component is gone. */
export function useDrawn(): () => Promise<boolean> {
  const [asked, ask] = useState(0);
  const waiting = useRef<{ n: number; go: (drawn: boolean) => void }[]>([]);
  const count = useRef(0);
  const gone = useRef(false);
  const settle = (upTo: number, drawn: boolean) => {
    const now = waiting.current.filter((w) => w.n <= upTo);
    waiting.current = waiting.current.filter((w) => w.n > upTo);
    for (const w of now) w.go(drawn);
  };
  // React applies updates in order: a render that has this number has what was set before it too.
  useEffect(() => settle(asked, true), [asked]);
  useEffect(() => {
    gone.current = false;
    return () => {
      gone.current = true;
      settle(Infinity, false);
    };
  }, []);
  return useCallback(() => new Promise((go) => {
    if (gone.current) return go(false);
    waiting.current.push({ n: ++count.current, go });
    ask(count.current);
  }), []);
}

/** Reads something once more after a moment when that fails, unless `final` says it would again. */
export async function twice<T>(read: () => Promise<T>, final: (e: unknown) => boolean = () => false, pause = 600): Promise<T> {
  try {
    return await read();
  } catch (e) {
    if (final(e)) throw e;
    await new Promise((r) => setTimeout(r, pause));
    return read();
  }
}
