// What the signed-in user may do (decision 0145): the admin changes things, a view-only user only looks. The lock is on the
// server (internal/api/viewer.go); here, what they can't use is hidden, and what hidden parts would load isn't asked for.
import { createContext, useContext, type ComponentType, type ReactNode } from "react";
import type { Session } from "./api";
import { pageInfo } from "./pages";
import { href, type Route } from "./route";

const CanEdit = createContext(true);

export function RoleProvider({ session, children }: { session: Session; children: ReactNode }) {
  return <CanEdit.Provider value={canEdit(session)}>{children}</CanEdit.Provider>;
}

export const canEdit = (s: Session) => s.role !== "viewer";

/** May this user change things? False for a view-only user. */
export const useCanEdit = () => useContext(CanEdit);

/** A link to a page that isn't part of view-only access: the words alone for a view-only user. */
export function AdminLink({ to, children }: { to: Route; children: ReactNode }) {
  return useCanEdit() ? <a href={href(to)}>{children}</a> : <>{children}</>;
}

/** A component that only changes things: for a view-only user it isn't there, and loads nothing. */
export function forAdmins<P extends object>(Part: ComponentType<P>) {
  return function ForAdmins(props: P) {
    return useCanEdit() ? <Part {...props} /> : null;
  };
}

/** May a view-only user open this page? */
export function viewerMayOpen(page: Route["page"]): boolean {
  if (page === "root" || page === "device" || page === "settings" || page === "about") return true;
  return !!pageInfo(page)?.viewer;
}
