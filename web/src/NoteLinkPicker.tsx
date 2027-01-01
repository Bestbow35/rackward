// The note editor's text box with a link picker (M29, decision 0057): typing
// [[ lists notes, devices and services to link; the choice is written in its
// ID form, so a link survives a rename.
import { t } from "./i18n";
import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { api, type LinkTargets } from "./api";
import { openLink, pickItems, type PickItem } from "./noteLinks";

/** Loads what a link can point at once, and again on request (after a note is saved). */
export function useLinkTargets(): [LinkTargets | null, () => void] {
  const [t, setT] = useState<LinkTargets | null>(null);
  const load = useCallback(() => {
    api
      .noteTargets()
      .then(setT)
      .catch(() => undefined); // links then show without their state
  }, []);
  useEffect(load, [load]);
  return [t, load];
}

export function LinkTextarea({
  value,
  onChange,
  targets,
  rows = 16,
  placeholder,
  label,
}: {
  value: string;
  onChange: (v: string) => void;
  targets: LinkTargets | null;
  rows?: number;
  placeholder?: string;
  label: string;
}) {
  const ref = useRef<HTMLTextAreaElement>(null);
  const id = useId();
  const [open, setOpen] = useState<{ start: number; query: string } | null>(null);
  const [sel, setSel] = useState(0);
  const caret = useRef<number | null>(null); // where to put the caret after the next render
  const dismissed = useRef<number | null>(null); // the [[ the user closed the picker on (Escape) until they type again

  const options: PickItem[] = useMemo(() => {
    if (!open) return [];
    const items = pickItems(targets, open.query);
    const typed = open.query.trim();
    // A note that doesn't exist yet can still be linked by its title.
    return typed ? [...items, { key: "title", group: "Notes", label: `“${typed}”`, detail: t("a note not written yet"), link: typed }] : items;
  }, [open, targets]);

  useLayoutEffect(() => {
    if (caret.current !== null && ref.current) {
      ref.current.setSelectionRange(caret.current, caret.current);
      ref.current.focus();
      caret.current = null;
    }
  });

  const sync = (el: HTMLTextAreaElement) => {
    let next = el.selectionStart === el.selectionEnd ? openLink(el.value, el.selectionStart) : null;
    if (next && next.start === dismissed.current) next = null;
    setOpen((cur) => {
      if (next?.start === cur?.start && next?.query === cur?.query) return cur;
      setSel(0);
      return next;
    });
  };

  const pick = (o: PickItem) => {
    if (!open || !ref.current) return;
    const at = ref.current.selectionStart;
    const rest = value.slice(at).startsWith("]]") ? value.slice(at + 2) : value.slice(at);
    const insert = `[[${o.link}]]`;
    onChange(value.slice(0, open.start) + insert + rest);
    caret.current = open.start + insert.length;
    setOpen(null);
  };

  const startLink = () => {
    const el = ref.current;
    if (!el) return;
    const at = el.selectionStart;
    onChange(value.slice(0, at) + "[[" + value.slice(el.selectionEnd));
    caret.current = at + 2;
    setOpen({ start: at, query: "" });
    setSel(0);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (!open || options.length === 0) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      setSel((s) => (s + (e.key === "ArrowDown" ? 1 : options.length - 1)) % options.length);
    } else if (e.key === "Enter" || e.key === "Tab") {
      e.preventDefault();
      pick(options[Math.min(sel, options.length - 1)]!);
    } else if (e.key === "Escape") {
      e.preventDefault();
      dismissed.current = open.start;
      setOpen(null);
    }
  };

  const listing = open && options.length > 0;
  return (
    <div className="link-text">
      <div className="link-text-bar small muted">
        <button type="button" className="linklike" onClick={startLink}>
          {t("Link a note, device or service…")}
        </button>
        <span> {t("or type [[")}</span>
      </div>
      <div className="link-picker-wrap">
        <textarea
          ref={ref}
          className="note-body-input mono"
          value={value}
          rows={rows}
          aria-label={label}
          placeholder={placeholder}
          role="combobox"
          aria-expanded={!!listing}
          aria-controls={`${id}-list`}
          aria-activedescendant={listing ? `${id}-${sel}` : undefined}
          aria-autocomplete="list"
          onChange={(e) => {
            dismissed.current = null;
            onChange(e.target.value);
            sync(e.target);
          }}
          onSelect={(e) => sync(e.currentTarget)}
          onKeyDown={onKeyDown}
          onBlur={() => setOpen(null)}
        />
        {listing && (
          <ul className="link-picker" role="listbox" id={`${id}-list`} aria-label={t("Link to")}>
            {options.map((o, i) => (
              <li
                key={o.key}
                id={`${id}-${i}`}
                role="option"
                aria-selected={i === sel}
                className={i === sel ? "selected" : undefined}
                onMouseDown={(e) => {
                  e.preventDefault(); // keep the caret in the text box
                  pick(o);
                }}
                onMouseEnter={() => setSel(i)}
              >
                <span className="link-picker-label">{o.label}</span>
                <span className="small muted">{o.group === "Notes" ? o.detail : o.group === "Devices" ? t("device · {detail}", { detail: o.detail }) : t("service")}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
