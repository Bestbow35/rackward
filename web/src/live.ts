// Keeps the live connection (/api/stream) going. EventSource comes back by
// itself after a break in the network, but gives up for good on any answer
// that isn't a stream: a proxy's 502 while Rackward restarts, or a 401 once
// signed out. Then it is opened anew here (decision 0131).

export interface Live {
  readyState: number; // 2 = given up
  onerror: ((e: Event) => void) | null;
  close(): void;
}

const GIVEN_UP = 2;
const LONGEST = 30_000;

/** How long to wait before try n (from 0): 2 s, 4 s, 8 s … 30 s. */
export const pause = (n: number) => Math.min(2000 * 2 ** n, LONGEST);

export interface Keeper {
  /** The server said hello. True: the connection was down, so messages may be missing. */
  hello(): boolean;
  stop(): void;
}

/** Opens the connection and opens it again whenever it gives up, until stop(). */
export function keepLive(o: {
  open: () => Live;
  /** Is this browser still signed in? Rejects when the server can't be asked. */
  signedIn: () => Promise<boolean>;
  onDown: () => void;
  onSignedOut: () => void;
}): Keeper {
  let live: Live;
  let stopped = false;
  let down = false;
  let tries = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const start = () => {
    live = o.open();
    live.onerror = () => {
      if (stopped) return;
      down = true;
      o.onDown();
      if (live.readyState !== GIVEN_UP) return; // it comes back by itself
      live.close();
      clearTimeout(timer);
      timer = setTimeout(again, pause(tries++));
    };
  };
  const again = () => {
    o.signedIn().then(
      (yes) => {
        if (stopped) return;
        if (yes) start();
        else o.onSignedOut();
      },
      () => {
        if (!stopped) timer = setTimeout(again, pause(tries++));
      },
    );
  };
  start();
  return {
    hello() {
      const was = down;
      down = false;
      tries = 0;
      return was;
    },
    stop() {
      stopped = true;
      clearTimeout(timer);
      live.close();
    },
  };
}

// Signed out while a page is open: the app shows the sign-in (App.tsx).
const listeners = new Set<() => void>();
export const signedOut = () => listeners.forEach((f) => f());
export const onSignedOut = (f: () => void) => {
  listeners.add(f);
  return () => void listeners.delete(f);
};
