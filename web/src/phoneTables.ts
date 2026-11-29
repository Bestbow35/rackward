// On phones a wide table becomes one block per row, each value under its
// column's name, instead of a sideways scroll. This labels the cells from the
// table's own header row and marks the table "stack"; styles.css does the rest.
// It only adds attributes and classes React doesn't set on these elements.
// A table opts out with the class "no-stack": a matrix needs its columns, and
// some tables have their own phone layout (they hide columns instead).
import { matches, PHONE } from "./usePhone";

const MIN_COLUMNS = 4; // narrower tables fit a phone as they are, unless they overflow

function label(table: HTMLTableElement) {
  const head = table.tHead?.rows[table.tHead.rows.length - 1];
  if (!head) return;
  const names: string[] = [];
  for (const th of head.cells) for (let i = 0; i < th.colSpan; i++) names.push(th.textContent?.trim() ?? "");
  if (!table.classList.contains("stack")) {
    const room = table.parentElement?.clientWidth ?? 0;
    if (names.length < MIN_COLUMNS && table.scrollWidth <= room + 1) return;
    table.classList.add("stack");
  }
  for (const body of table.tBodies) {
    for (const row of body.rows) {
      let col = 0;
      for (const cell of row.cells) {
        const name = cell.colSpan > 1 ? "" : (names[col] ?? "");
        if ((cell.dataset.th ?? "") !== name) cell.dataset.th = name;
        const empty = cell.childElementCount === 0 && ["", "—", "–"].includes(cell.textContent?.trim() ?? "");
        cell.classList.toggle("cell-empty", empty);
        col += cell.colSpan;
      }
    }
  }
}

/** Watch the page and keep its tables labelled. Call once, at startup. */
export function stackTablesOnPhones() {
  let frame = 0;
  const run = () => {
    frame = 0;
    if (!matches(PHONE)) return;
    document.querySelectorAll<HTMLTableElement>("table.tbl:not(.no-stack)").forEach(label);
  };
  const queue = () => {
    if (!frame) frame = window.requestAnimationFrame(run);
  };
  new MutationObserver(queue).observe(document.body, { childList: true, subtree: true, characterData: true });
  window.matchMedia(PHONE).addEventListener("change", queue);
  queue();
}
