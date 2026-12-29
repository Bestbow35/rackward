// What Rackward already holds about a card (decision 0101): its problems, so
// they are seen without any alert set up, and its live figures.
import type { HomeFact, HomeProblem, HomeTile } from "./api";
import { ago, fmtValue } from "./HomeWidgets";
import { tr } from "./i18n";
import { Icon } from "./Icons";

const factText = (f: HomeFact) => (f.format === "ago" ? ago(String(f.value)) : fmtValue(f.value, f.format));

/** A problem in one line; a media app's own words need no title on its own card. */
const line = (p: HomeProblem) => (p.title.endsWith(" reports") && p.text ? p.text : p.text ? `${p.title}: ${p.text}` : p.title);

export function TileProblems({ t }: { t: HomeTile }) {
  const ps = t.problems ?? [];
  if (!ps.length) return null;
  const rest = ps.slice(2);
  return (
    <ul className="tile-problems" aria-label={tr("What needs looking at: {name}", { name: t.name })}>
      {ps.slice(0, 2).map((p) => (
        <li key={p.key} className={`attn-${p.level}`}>
          <a href={p.href || "#/health"} title={`${line(p)}\n${tr("Open it in Rackward")}`}>
            <Icon name="alerts" size={13} />
            <span>{line(p)}</span>
          </a>
        </li>
      ))}
      {rest.length > 0 && (
        <li className={`attn-${rest[0]!.level} tile-problems-more`}>
          <a href={rest[0]!.href || "#/health"} title={rest.map(line).join("\n")}>
            {tr("and {n} more", { n: rest.length })}
          </a>
        </li>
      )}
    </ul>
  );
}

/** Figures of the app or system as blocks, the rest (disk, backup, version) on one line. */
export function TileFacts({ t }: { t: HomeTile }) {
  const fs = t.facts ?? [];
  if (!fs.length) return null;
  const main = fs.filter((f) => f.main).slice(0, 4);
  // What is worse comes first; three fit.
  const rank = (f: HomeFact) => (f.level === "danger" ? 0 : f.level === "warn" ? 1 : 2);
  const rest = fs
    .filter((f) => !f.main)
    .map((f, i) => ({ f, i }))
    .sort((a, b) => rank(a.f) - rank(b.f) || a.i - b.i)
    .slice(0, 3);
  return (
    <>
      {main.length > 0 && (
        <div className="wg-blocks tile-live">
          {main.map((f) => (
            <span key={f.key} className={`wg-block ${f.level ? `wg-${f.level}` : ""}`}>
              <span className="wg-value">{factText(f)}</span>
              <span className="wg-label">{f.label}</span>
            </span>
          ))}
        </div>
      )}
      {rest.length > 0 && (
        <p className="tile-facts">
          {rest.map(({ f }) => (
            <span key={f.key} className={`tile-fact ${f.level ? `tile-fact-${f.level}` : ""}`}>
              {f.label} <b>{factText(f)}</b>
            </span>
          ))}
        </p>
      )}
    </>
  );
}
