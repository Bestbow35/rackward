// "How to fix this" under a guest's disk that is filling up, or that Rackward can't see into (decision 0091).
import type { HealthDTO } from "./api";
import { CodeBlock } from "./CopyButton";
import { diskFix } from "./diskFix";

export function DiskFix({ h }: { h: HealthDTO }) {
  const steps = diskFix(h);
  if (steps.length === 0) return null;
  return (
    <details className="disk-fix">
      <summary>{h.status === "unknown" ? "How to see it" : "How to fix this"}</summary>
      <ol>
        {steps.map((s) => (
          <li key={s.title}>
            <strong>{s.title}</strong>
            <p>{s.text}</p>
            {s.code && <CodeBlock code={s.code} />}
            {s.warn && <p className="warn-text">{s.warn}</p>}
          </li>
        ))}
      </ol>
      <p className="muted">Rackward only shows these commands, it never runs them. A fresh reading follows within about 15 minutes.</p>
    </details>
  );
}
