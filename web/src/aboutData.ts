// What the server says about Rackward itself: the version that runs and the newest release. One answer shared by the
// sidebar, the banner, What's new and the About page, read again whenever something may have changed (decision 0177).
import { useEffect, useState } from "react";
import { api, type AboutReport } from "./api";
import { noticeBuild } from "./build";

let cached: Promise<AboutReport> | null = null;
let ran = ""; // the version that ran at the last answer
const listeners = new Set<(a: AboutReport) => void>();

export function refreshAbout(): Promise<AboutReport> {
  const asked = api.about();
  cached = asked;
  asked.then(
    (a) => {
      if (cached !== asked) return; // a later question answers better
      listeners.forEach((f) => f(a));
      // Another Rackward runs now: a page without the live stream loads its build here (build.ts).
      if (ran && ran !== a.version) {
        api
          .session()
          .then((s) => noticeBuild(s.ui, s.authenticated))
          .catch(() => undefined);
      }
      ran = a.version;
    },
    () => {
      if (cached === asked) cached = null;
    },
  );
  return asked;
}

export function useAbout(): AboutReport | null {
  const [a, setA] = useState<AboutReport | null>(null);
  useEffect(() => {
    listeners.add(setA);
    (cached ?? refreshAbout()).then(setA).catch(() => undefined);
    return () => {
      listeners.delete(setA);
    };
  }, []);
  return a;
}
