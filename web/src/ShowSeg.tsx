// What a list shows, on Updates and Backups: what needs a look, everything, or
// what the user ignores (decision 0135). Ignored is offered once there is some.
import { tr } from "./i18n";

export type Shown = "problems" | "all" | "ignored";

export function ShowSeg({ show, setShow, ignored }: { show: Shown; setShow: (s: Shown) => void; ignored: number }) {
  return (
    <span className="seg" role="group" aria-label={tr("Show")}>
      <button aria-pressed={show === "problems"} onClick={() => setShow("problems")}>
        {tr("Needs a look")}
      </button>
      <button aria-pressed={show === "all"} onClick={() => setShow("all")}>
        {tr("All")}
      </button>
      {(ignored > 0 || show === "ignored") && (
        <button aria-pressed={show === "ignored"} onClick={() => setShow("ignored")}>
          {tr("Ignored ({ignored})", { ignored })}
        </button>
      )}
    </span>
  );
}
