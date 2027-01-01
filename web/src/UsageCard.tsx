// What a machine uses now (decision 0156): on its page. The last reading only, no history.
import type { UsageDTO } from "./api";
import { timeAgo } from "./time";
import { cpuText, isOld, memText, upText } from "./usage";
import { dateTime } from "./timeFormat";

function Row({ what, text, pct, title }: { what: string; text: string; pct?: number; title?: string }) {
  if (!text) return null;
  return (
    <div title={title}>
      <dt>{what}</dt>
      <dd>
        {text}
        {pct !== undefined && (
          <span className="hbar" role="img" aria-label={`${Math.round(pct)}%`}>
            <span className={`hbar-fill ${pct >= 90 ? "hbar-warning" : ""}`} style={{ width: `${Math.min(100, Math.max(1, pct))}%` }} />
          </span>
        )}
      </dd>
    </div>
  );
}

export function UsageCard({ u, guest }: { u?: UsageDTO; guest?: string }) {
  if (!u) return null;
  const up = upText(u.started);
  return (
    <section className="card">
      <h3>In use now</h3>
      <dl className="facts usage-facts">
        <Row what="Processor" text={cpuText(u)} pct={u.cpu_pct} />
        <Row what="Memory" text={memText(u)} pct={u.mem_pct} />
        <Row what="Load" text={u.load1 !== undefined ? u.load1.toFixed(2) : ""} title="How many tasks wanted the processor at once, over the last minute. More than its cores means some had to wait." />
        <Row what="Running for" text={up} title={u.started && `Since ${dateTime(new Date(u.started))}`} />
      </dl>
      {u.outside && guest === "vm" && u.mem_used !== undefined && <p className="muted small">Memory as its host sees it: what the VM only keeps as a cache may count too.</p>}
      {isOld(u) && <p className="muted small">Read {timeAgo(u.read_at)}: its source doesn't answer.</p>}
    </section>
  );
}
