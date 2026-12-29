// The one copy button: says what happened, and falls back to selecting the
// text when the browser won't copy it.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { copyKeys, copyText, selectText } from "./clipboard";
import { t } from "./i18n";
import { Icon } from "./Icons";

type State = "" | "done" | "failed";

export function CopyButton({ text, label = t("Copy"), title, className = "", iconOnly = false, source }: {
  text: string;
  label?: ReactNode;
  /** What is copied, for the tooltip and screen readers. */
  title?: string;
  className?: string;
  iconOnly?: boolean;
  /** The element showing the text: selected when copying fails. */
  source?: () => Element | null;
}) {
  const [state, setState] = useState<State>("");
  const timer = useRef(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const copy = async () => {
    const ok = await copyText(text);
    const el = ok ? null : source?.();
    if (el) selectText(el);
    setState(ok ? "done" : "failed");
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setState(""), ok ? 1800 : 5000);
  };
  const said = state === "done" ? t("Copied") : state === "failed" ? t("Press {keys}", { keys: copyKeys }) : "";
  const name = title ?? t("Copy to the clipboard");
  return (
    <button
      type="button"
      className={`copy-btn ${state ? `copy-${state}` : ""} ${className}`}
      onClick={() => void copy()}
      title={state === "failed" ? t("The browser wouldn't copy it. Press {keys}, or select the text by hand.", { keys: copyKeys }) : name}
      aria-label={iconOnly ? name : undefined}
    >
      <Icon name={state === "done" ? "check" : "copy"} size={14} />
      {(!iconOnly || state === "failed") && <span>{said || label}</span>}
      <span className="sr-only" role="status">
        {said}
      </span>
    </button>
  );
}

/** A command or snippet with its copy button. */
export function CodeBlock({ code }: { code: string }) {
  const pre = useRef<HTMLPreElement>(null);
  return (
    <div className="code-block">
      <CopyButton text={code} title={t("Copy this to the clipboard")} source={() => pre.current} />
      <pre ref={pre}>{code}</pre>
    </div>
  );
}
