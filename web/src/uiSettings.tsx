// The start page, the pages pinned to the sidebar and their order (decision
// 0044). Saved on the server, so every browser and phone gets the same.
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, HttpError, type InternetService, type UISettings } from "./api";
import { t } from "./i18n";
import { defaultNav, pageInfo, type NavPage } from "./pages";
import { useCanEdit, viewerMayOpen } from "./role";
import type { SkippableStep } from "./setup";
import { insertTab, knownTabs, placeTab, usualOrder } from "./sidebar";

export interface UI {
  /** The page Rackward opens on. */
  startPage: NavPage;
  /** The pages pinned to the sidebar, in the sidebar's order. */
  pinned: NavPage[];
  /** Someone chose the pinned pages or their order (else they are the default ones). */
  customNav: boolean;
  /** The last save that failed, in words; "" = none. */
  error: string;
  setStartPage: (p: NavPage) => void;
  setPinned: (p: NavPage, on: boolean) => void;
  /** Put a pinned tab before or after another one. */
  moveTab: (p: NavPage, target: NavPage, after: boolean) => void;
  /** Back to the usual order, keeping the same tabs. */
  sortTabs: () => void;
  resetPinned: () => void;
  /** Steps of Get started someone skipped. */
  skipped: string[];
  skipStep: (step: SkippableStep, on: boolean) => void;
  /** Home cards show the app's own icon before the bundled one (M32). */
  ownIconFirst: boolean;
  setOwnIconFirst: (on: boolean) => void;
  /** Home widgets that call internet services are allowed (M34). */
  internetWidgets: boolean;
  internetServices: InternetService[];
  setInternetWidgets: (on: boolean) => void;
}

const Context = createContext<UI | null>(null);

export function useUI(): UI {
  const ui = useContext(Context);
  if (!ui) throw new Error("useUI outside UIProvider");
  return ui;
}

const startPageOf = (s: UISettings): NavPage => (pageInfo(s.default_page)?.start ? (s.default_page as NavPage) : "map");

export function UIProvider({ initial, onLoggedOut, children }: {
  initial: UISettings;
  onLoggedOut: () => void;
  children: ReactNode;
}) {
  const [settings, setSettings] = useState(initial);
  const edits = useCanEdit();
  const [error, setError] = useState("");
  const latest = useRef(settings);
  // One save at a time, so two quick ticks can't arrive out of order.
  const queue = useRef(Promise.resolve());

  const change = useCallback(
    (patch: Partial<UISettings>) => {
      const before = latest.current;
      latest.current = { ...before, ...patch };
      setSettings(latest.current);
      setError("");
      queue.current = queue.current.then(() =>
        api.saveSettings(patch).catch((x: unknown) => {
          if (x instanceof HttpError && x.status === 401) return onLoggedOut();
          setError(x instanceof HttpError ? x.message : t("Could not save: the server didn't answer."));
          // Show what the server really has.
          return api.settings().then(
            (s) => ((latest.current = s), setSettings(s)),
            () => ((latest.current = before), setSettings(before)),
          );
        }),
      );
    },
    [onLoggedOut],
  );

  // Back on this tab: pick up what another browser changed, so a tick here
  // doesn't undo it.
  useEffect(() => {
    const again = () => {
      queue.current = queue.current.then(() =>
        api.settings().then(
          (s) => ((latest.current = s), setSettings(s)),
          () => undefined,
        ),
      );
    };
    window.addEventListener("focus", again);
    return () => window.removeEventListener("focus", again);
  }, []);

  const ui = useMemo<UI>(() => {
    // The newest list, also when two changes come before the next draw.
    const now = () => knownTabs(latest.current.nav ?? defaultNav);
    return {
      startPage: edits || viewerMayOpen(startPageOf(settings)) ? startPageOf(settings) : "home",
      pinned: knownTabs(settings.nav ?? defaultNav).filter((p) => edits || viewerMayOpen(p)),
      customNav: settings.nav !== null,
      error,
      setStartPage: (p) => change({ default_page: p }),
      setPinned: (p, on) => change({ nav: on ? insertTab(now(), p) : now().filter((x) => x !== p) }),
      moveTab: (p, target, after) => {
        const list = now();
        const next = placeTab(list, p, target, after);
        if (next.join() !== list.join()) change({ nav: next });
      },
      sortTabs: () => change({ nav: usualOrder(now()) }),
      resetPinned: () => change({ nav: null }),
      skipped: settings.setup_skipped ?? [],
      skipStep: (step, on) => {
        const rest = (latest.current.setup_skipped ?? []).filter((x) => x !== step);
        change({ setup_skipped: on ? [...rest, step] : rest });
      },
      ownIconFirst: !!settings.own_icon_first,
      setOwnIconFirst: (on) => change({ own_icon_first: on }),
      internetWidgets: !!settings.internet_widgets,
      internetServices: settings.internet_services ?? [],
      setInternetWidgets: (on) => change({ internet_widgets: on }),
    };
  }, [settings, error, change, edits]);
  return <Context.Provider value={ui}>{children}</Context.Provider>;
}
