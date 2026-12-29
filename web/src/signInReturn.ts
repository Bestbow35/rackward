// Back from the sign-in app (decision 0146): the server sends the browser to "/", with ?signin=… when it didn't work. The page
// that was open before is kept in this tab, never in the address: an address could send people somewhere else.
import { t } from "./i18n";

const KEPT = "rackward-before-signin";

const problems: Record<string, string> = {
  refused: t("The sign-in app didn't let you in, or you cancelled."),
  expired: t("That sign-in took too long or was already used. Try again."),
  failed: t("Signing in with the app didn't work. The admin finds the reason in Rackward's log."),
  waiting: t("Rackward knows you now, but your access isn't switched on. Ask the admin."),
};

/** What the sign-in page says about ?signin=…; "" = nothing. */
export const problemText = (search: string): string => {
  const code = new URLSearchParams(search).get("signin") ?? "";
  return Object.hasOwn(problems, code) ? problems[code]! : "";
};

/** The page to go back to: one of Rackward's own (#/…), or none. */
export const pageBefore = (kept: string | null): string => (kept && /^#\/[^\s]*$/.test(kept) ? kept : "");

export const signInProblem = typeof window === "undefined" ? "" : comeBack();

function comeBack(): string {
  const { pathname, search, hash } = window.location;
  if (pathname !== "/") return "";
  const said = problemText(search);
  let before = "";
  try {
    before = pageBefore(sessionStorage.getItem(KEPT));
    sessionStorage.removeItem(KEPT);
  } catch {
    // no storage: it opens on the start page
  }
  if (said || (before && !hash)) window.history.replaceState(null, "", "/" + (hash || before));
  return said;
}

/** Remembers the open page while the browser is at the app. */
export function leaveForSignIn(): void {
  try {
    sessionStorage.setItem(KEPT, window.location.hash);
  } catch {
    // as above
  }
}
