// "Make this my start page": on every page worth opening Rackward on.
import { Icon } from "./Icons";
import { t } from "./i18n";
import { pageInfo, type NavPage } from "./pages";
import { useCanEdit } from "./role";
import { useUI } from "./uiSettings";

export function StartPageButton({ page, className = "" }: { page: NavPage; className?: string }) {
  const ui = useUI();
  const edits = useCanEdit();
  if (!edits || !pageInfo(page)?.start) return null;
  const on = ui.startPage === page;
  // The map is where Rackward opens when nothing else is chosen, so it can't be unchosen.
  const fixed = on && page === "map";
  return (
    <>
      <button
        type="button"
        className={`start-btn ${on ? "on" : ""} ${className}`}
        aria-pressed={on}
        onClick={() => !fixed && ui.setStartPage(on ? "map" : page)}
        title={
          fixed
            ? t("Rackward opens on this page")
            : on
              ? t("Rackward opens on this page. Click to open on the map instead.")
              : t("Open Rackward on this page from now on, in every browser")
        }
      >
        <Icon name={on ? "check" : "flag"} size={15} />
        <span>{on ? t("Start page") : t("Make this my start page")}</span>
      </button>
      {ui.error && (
        <span className="small bad" role="alert">
          {ui.error}
        </span>
      )}
    </>
  );
}
