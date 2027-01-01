// A button with a short list under it. Closes on a choice, Escape or a click
// anywhere else.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

export function Menu({ label, title, className = "", align = "right", children }: {
  label: ReactNode;
  title: string;
  className?: string;
  align?: "left" | "right";
  children: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);

  // Fixed to the window and drawn in <body>: a scrolling card would cut it off,
  // and a frosted toolbar would take "fixed" to mean fixed inside itself.
  useEffect(() => {
    if (!open) return setPlace(null);
    const b = button.current!.getBoundingClientRect();
    const w = list.current!.offsetWidth;
    const h = list.current!.offsetHeight;
    const left = Math.max(8, Math.min(align === "right" ? b.right - w : b.left, window.innerWidth - w - 8));
    const below = b.bottom + 6;
    setPlace({ left, top: below + h <= window.innerHeight - 8 ? below : Math.max(8, b.top - h - 6) });
  }, [open, align]);

  useEffect(() => {
    if (place) list.current?.querySelector<HTMLElement>("[role^=menuitem]:not(:disabled)")?.focus({ preventScroll: true });
  }, [place]);

  useEffect(() => {
    if (!open) return;
    const outside = (e: Event) => {
      const t = e.target as Node;
      if (!list.current?.contains(t) && !button.current?.contains(t)) setOpen(false);
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape" || (e.key === "Tab" && list.current?.contains(document.activeElement))) {
        e.preventDefault();
        setOpen(false);
        button.current?.focus();
      } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        const items = [...(list.current?.querySelectorAll<HTMLElement>("[role^=menuitem]:not(:disabled)") ?? [])];
        const at = items.indexOf(document.activeElement as HTMLElement);
        const step = e.key === "ArrowDown" ? 1 : -1;
        e.preventDefault();
        items[(at + step + items.length) % items.length]?.focus();
      }
    };
    const away = () => setOpen(false);
    window.addEventListener("pointerdown", outside, true);
    window.addEventListener("keydown", key);
    window.addEventListener("resize", away);
    window.addEventListener("scroll", outside, true);
    return () => {
      window.removeEventListener("pointerdown", outside, true);
      window.removeEventListener("keydown", key);
      window.removeEventListener("resize", away);
      window.removeEventListener("scroll", outside, true);
    };
  }, [open]);

  return (
    <div className="dropdown">
      <button
        ref={button}
        type="button"
        className={className}
        aria-expanded={open}
        aria-haspopup="menu"
        title={title}
        aria-label={title}
        onClick={(e) => (e.stopPropagation(), setOpen(!open))}
      >
        {label}
      </button>
      {open &&
        createPortal(
          <div
            ref={list}
            className="dropdown-list"
            role="menu"
            aria-label={title}
            style={place ?? { left: 0, top: 0, visibility: "hidden" }}
            onClick={(e) => (e.stopPropagation(), setOpen(false))}
          >
            {children}
          </div>,
          document.body,
        )}
    </div>
  );
}
