import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import type { Session } from "./api";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

it.each([
  ["en", "Language", "English"],
  ["fr", "Langue", "Français"],
  ["de", "Sprache", "Deutsch"],
])("shows the saved language in Settings for admins and viewers (%s)", async (code, label, name) => {
  // Load page names and the selector from the real catalog, as on a reload.
  vi.stubGlobal("localStorage", { getItem: (key: string) => key === "rackward.language" ? code : null });
  vi.stubGlobal("document", { documentElement: { dataset: {} } });
  await Promise.all([import("./i18n"), import("./theme")]);
  vi.unstubAllGlobals();
  const { SettingsPage } = await import("./SettingsPage");
  const { RoleProvider } = await import("./role");
  const { UIProvider } = await import("./uiSettings");
  for (const role of ["admin", "viewer"] as const) {
    const session: Session = { mode: "password", authenticated: true, role };
    const html = renderToStaticMarkup(
      <RoleProvider session={session}>
        <UIProvider initial={{ default_page: "home", nav: null }} onLoggedOut={() => {}}>
          <SettingsPage session={session} onLoggedOut={() => {}} />
        </UIProvider>
      </RoleProvider>,
    );
    expect(html).toContain(`>${label}</span><select`);
    expect(html).toContain(`value="${code}" lang="${code}" selected="">${name}</option>`);
  }
});
