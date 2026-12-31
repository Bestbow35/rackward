// "How to fix this": the steps for a health item or an alert (decision 0097, first made for full disks in 0091).
import type { HealthDTO } from "./api";
import { tr } from "./i18n";
import { CodeBlock } from "./CopyButton";
import { healthFix, type FixStep } from "./fix";
import { useCanEdit, viewerMayOpen } from "./role";
import { parseRoute } from "./route";

export function FixSteps({ steps }: { steps: FixStep[] }) {
  const edits = useCanEdit();
  return (
    <ol className="fix-steps">
      {steps.map((s) => (
        <li key={s.title}>
          <strong>{s.title}</strong>
          <p>{s.text}</p>
          {s.code && <CodeBlock code={s.code} />}
          {s.warn && <p className="warn-text">{s.warn}</p>}
          {s.link && (edits || !s.link.to.startsWith("#") || viewerMayOpen(parseRoute(s.link.to).page)) && (
            <p>
              <a href={s.link.to} {...(s.link.to.startsWith("#") ? {} : { target: "_blank", rel: "noreferrer" })}>
                {s.link.label}
              </a>
            </p>
          )}
        </li>
      ))}
    </ol>
  );
}

/** Said under every list of commands. */
export const ONLY_SHOWN = tr("Rackward only shows these steps, it never runs a command itself.");

export function HowToFix({ h }: { h: HealthDTO }) {
  const steps = healthFix(h);
  if (steps.length === 0) return null;
  return (
    <details className="how-fix">
      <summary>{h.status === "unknown" ? tr("How to see it") : h.status === "ok" ? tr("How to make room") : tr("How to fix this")}</summary>
      <FixSteps steps={steps} />
      <p className="muted">{ONLY_SHOWN} {tr("A fresh reading follows within about 15 minutes.")}</p>
    </details>
  );
}
