// A NAS's shared folders or datasets, grouped by the volume they are on, with how full that is (decision 0194).
import type { FolderDTO, HealthDTO } from "./api";
import { bytes, UsedBar } from "./HealthPage";
import { t } from "./i18n";

const size = (n?: number) => (n === undefined ? "—" : n === 0 ? "0 B" : bytes(n));

/** The folders of each source and volume, in the order given. */
export function byVolume(shares: FolderDTO[]) {
  const groups = new Map<string, { key: string; name: string; source: string; folders: FolderDTO[] }>();
  for (const s of shares) {
    const key = `${s.source}|${s.in ?? ""}`;
    const g = groups.get(key) ?? { key, name: s.in ?? "", source: s.source, folders: [] };
    g.folders.push(s);
    groups.set(key, g);
  }
  return [...groups.values()];
}

export function SharesCard({ shares, volumes, health }: { shares?: FolderDTO[]; volumes?: FolderDTO[]; health: HealthDTO[] }) {
  if (!shares?.length) return null;
  return (
    <section className="card">
      <h3>{t("Shared folders")}</h3>
      {byVolume(shares).map((g) => {
        const v = volumes?.find((x) => x.source === g.source && x.name === g.name);
        const total = (v?.used ?? 0) + (v?.free ?? 0);
        const pct = v && total > 0 ? ((v.used ?? 0) / total) * 100 : undefined;
        const h = health.find((x) => (x.kind === "storage" || x.kind === "pool") && x.name === g.name);
        return (
          <div key={g.key}>
            {g.name && (
              <>
                <h4>
                  <span className="mono">{g.name}</span>
                </h4>
                {pct !== undefined && (
                  <p className="small">
                    <UsedBar pct={pct} status={h?.status ?? "ok"} reasons={h?.reasons ?? []} /> {pct.toFixed(1)}%
                    <span className="muted">
                      {" · "}
                      {t("{used} of {total} used", { used: size(v?.used), total: size(total) })}
                      {" · "}
                      {t("{free} free", { free: size(v?.free) })}
                    </span>
                  </p>
                )}
              </>
            )}
            <table className="tbl no-stack">
              <thead>
                <tr>
                  <th>{t("Name")}</th>
                  <th className="num">{t("Used")}</th>
                  {pct === undefined && <th className="num">{t("Free")}</th>}
                </tr>
              </thead>
              <tbody>
                {g.folders.map((s) => (
                  <tr key={s.name}>
                    <td className="mono">{s.name}</td>
                    <td className="num nowrap">{size(s.used)}</td>
                    {pct === undefined && <td className="num nowrap">{size(s.free)}</td>}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );
      })}
    </section>
  );
}
