import type { KeyboardEvent } from "react";

// The rack itself handles keyboard navigation. A standalone live socket is a button.
export function detailButton(label: string, selected: boolean) {
  return {
    role: "button", tabIndex: 0, "aria-label": label, "aria-pressed": selected,
    onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        e.currentTarget.click();
      }
    },
  };
}
