// Models page: how each device's model resolved to the port catalog, and
// which layout its faceplate uses. Unmatched models come first; "choose model"
// opens the device page's picker.
import { language, t, tc, tn } from "./i18n";
import { kindLabel } from "./DeviceNodeView";
import { useCallback, useEffect, useState } from "react";
import { api, HttpError, type FaceplateRow } from "./api";
import { PortMapMenu } from "./PortMapExport";
import { PageBar, PageHeader } from "./Shell";
import { href } from "./route";
import { useCanEdit } from "./role";

export const matchedBy: Record<string, string> = {
  "unifi-catalog": t("UniFi catalog"), override: t("manual choice"), alias: t("alias"), gear: t("gear"),
  part_number: t("part number"), slug: t("slug"), online: t("online lookup"), model: t("model"),
};

const layoutName: Record<string, string> = {
  override: t("your layout"),
  "local-hint": t("local hint file"),
  gear: t("exact model"),
  photo: t("layout from a product photo"),
  hint: t("hint file"),
  rule: t("vendor rule"),
  catalog: t("catalog, generic layout"),
  generic: tc("faceplate", "generic"),
};

export function ModelsPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const edits = useCanEdit();
  const [rows, setRows] = useState<FaceplateRow[] | null>(null);
  const [cat, setCat] = useState<{ commit: string; commit_date: string; types: number } | null>(null);
  const [err, setErr] = useState("");
  const load = useCallback(() => {
    api
      .faceplates()
      .then((r) => (setRows(r.devices), setCat(r.catalog), setErr("")))
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut();
        else setErr(e instanceof Error ? e.message : String(e));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);

  // A device with no ports has nothing to draw: it doesn't need a model.
  const needsModel = (r: FaceplateRow) => !r.match && r.ports > 0;
  const unmatched = rows?.filter(needsModel).length ?? 0;
  const sorted = rows ? [...rows].sort((a, b) => Number(needsModel(b)) - Number(needsModel(a)) || Number(b.ports > 0) - Number(a.ports > 0)) : null;
  return (
    <div className="page">
      <PageBar current="models" />
      <main className="page-body">
        <PageHeader
          title={t("Models and faceplates")}
          sub={rows ? t("{devices}, {missing}", {
            devices: tn(rows.length, "{n} device", "{n} devices"),
            missing: tn(unmatched, "{n} with ports and a model not in the catalog", "{n} with ports and a model not in the catalog"),
          }) : ""}
        >
          <PortMapMenu />
        </PageHeader>
        {err && <p className="error">{err}</p>}
        <section className="card">
          <p className="muted small">
            {t("Each device's reported model is matched to the built-in port catalog{library}. Common homelab gear has an exact model. For others the port catalog knows the ports, not their places.", {
              library: cat ? ` (${t("NetBox device-type library, {models}, {commit} of {date}", {
                models: tn(cat.types, "{n} model", "{n} models", { n: cat.types.toLocaleString(language) }),
                commit: cat.commit.slice(0, 7), date: cat.commit_date.slice(0, 10),
              })})` : "",
            })} {edits && t("Pick a model for anything unmatched: the choice is saved per device.")}
          </p>
          {sorted && (
            <table className="tbl">
              <thead>
                <tr>
                  <th>{t("Device")}</th>
                  <th>{t("Kind")}</th>
                  <th>{t("Reported model")}</th>
                  <th>{t("Catalog model")}</th>
                  <th>{tc("faceplate", "Layout")}</th>
                  <th>{t("Ports placed")}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {sorted.map((r) => (
                  <tr key={r.id} className={needsModel(r) ? "row-warn" : ""}>
                    <td>
                      <a className="linklike" href={href({ page: "device", id: r.id })}>{r.name}</a>
                    </td>
                    <td className="muted">{kindLabel[r.kind] ?? r.kind}</td>
                    <td className="mono">{[r.vendor, r.model, r.model_code].filter(Boolean).join(" ") || "—"}</td>
                    <td>
                      {r.match ? (
                        <>
                          {r.match.name || r.match.model || r.match.sku}
                          {r.match.part_number && <span className="muted"> {r.match.part_number}</span>}
                          <span className="muted small"> · {matchedBy[r.match.by] ?? r.match.by.replace("_", " ")}</span>
                        </>
                      ) : r.ports > 0 ? (
                        <span className="bad">{t("not in the catalog")}</span>
                      ) : (
                        <span className="muted">{t("not in the catalog (no ports reported)")}</span>
                      )}
                    </td>
                    <td>
                      {r.ports === 0 && !r.match ? (
                        <span className="muted">—</span>
                      ) : (
                        <>
                          {layoutName[r.source] ?? r.source}
                          {r.approximate && <span className="badge badge-warn">{tc("faceplate", "approximate")}</span>}
                        </>
                      )}
                    </td>
                    <td className="mono">
                      {r.placed}/{r.ports}
                      {r.extra > 0 && <span className="bad"> {tn(r.extra, "+{n} extra", "+{n} extra")}</span>}
                    </td>
                    <td>
                      {edits && needsModel(r) && (
                        <a className="button" href={href({ page: "device", id: r.id })}>
                          {t("Choose model")}
                        </a>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      </main>
    </div>
  );
}
