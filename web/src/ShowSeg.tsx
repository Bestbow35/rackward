// What a list shows, on Updates and Backups: what needs a look, everything, or
// what the user ignores (decision 0135). Ignored is offered once there is some.
export type Shown = "problems" | "all" | "ignored";

export function ShowSeg({ show, setShow, ignored }: { show: Shown; setShow: (s: Shown) => void; ignored: number }) {
  return (
    <span className="seg" role="group" aria-label="Show">
      <button aria-pressed={show === "problems"} onClick={() => setShow("problems")}>
        Needs a look
      </button>
      <button aria-pressed={show === "all"} onClick={() => setShow("all")}>
        All
      </button>
      {(ignored > 0 || show === "ignored") && (
        <button aria-pressed={show === "ignored"} onClick={() => setShow("ignored")}>
          Ignored ({ignored})
        </button>
      )}
    </span>
  );
}
