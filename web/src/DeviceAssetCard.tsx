// A device's purchase, warranty and end of life (M24, decision 0039), on its
// page, with a link to print its label. Edited on the Assets page.
import { t } from "./i18n";
import { useEffect, useState } from "react";
import { api, money, type Asset } from "./api";
import { ageText, statusText, WarrantyPill } from "./AssetsPage";
import { EolNote, EolPill } from "./EndOfLife";
import { Icon } from "./Icons";
import { href } from "./route";
import { useCanEdit } from "./role";

export function DeviceAssetCard({ deviceId }: { deviceId: string }) {
  const [asset, setAsset] = useState<Asset | null | undefined>(undefined);
  const [cur, setCur] = useState("");
  const edits = useCanEdit();
  useEffect(() => {
    api
      .assets()
      .then((r) => {
        setAsset(r.items.find((a) => a.device_id === deviceId) ?? null);
        setCur(r.currency);
      })
      .catch(() => setAsset(null));
  }, [deviceId]);
  if (asset === undefined) return null;
  return (
    <section className="card dev-asset">
      <h3>
        <a href={href({ page: "assets" })}>{t("Asset")}</a>
      </h3>
      {asset ? (
        <dl className="facts">
          <div>
            <dt>{t("Status")}</dt>
            <dd>{statusText[asset.status]}</dd>
          </div>
          <div>
            <dt>{t("Purchased")}</dt>
            <dd>
              {asset.purchased || <span className="muted">—</span>}
              {asset.age_months !== undefined && <span className="muted small"> · {ageText(asset.age_months)}</span>}
              {asset.seller && <span className="muted small"> · {asset.seller}</span>}
            </dd>
          </div>
          <div>
            <dt>{t("Price")}</dt>
            <dd>{money(asset.total_cents, cur)}</dd>
          </div>
          <div>
            <dt>{t("Warranty")}</dt>
            <dd>
              <WarrantyPill state={asset.warranty} days={asset.warranty_days} date={asset.warranty_until} />
            </dd>
          </div>
          {asset.eol && (
            <div>
              <dt>{t("End of life")}</dt>
              <dd>
                <EolPill a={asset} />
                {asset.eol_state !== "ok" && <EolNote a={asset} />}
              </dd>
            </div>
          )}
          {(asset.location || asset.bin) && (
            <div>
              <dt>{t("Where")}</dt>
              <dd>{[asset.location, asset.bin && t("bin {bin}", { bin: asset.bin })].filter(Boolean).join(" · ")}</dd>
            </div>
          )}
          {asset.serial && (
            <div>
              <dt>{t("Serial")}</dt>
              <dd className="mono">{asset.serial}</dd>
            </div>
          )}
        </dl>
      ) : (
        <p className="small muted">{t("No purchase or warranty recorded.")}</p>
      )}
      {edits && <div className="row-actions">
        <a className="button" href={href(asset ? { page: "assets", id: asset.id } : { page: "assets", device: deviceId })}>
          <Icon name={asset ? "edit" : "plus"} size={15} /> {asset ? t("Edit") : t("Add purchase & warranty")}
        </a>
        <a className="button" href={href({ page: "labels", device: deviceId })}>
          <Icon name="tag" size={15} /> {t("Label")}
        </a>
        <a className="button" href={href({ page: "labels", device: deviceId, kind: "ports" })}>
          {t("Port labels")}
        </a>
      </div>}
    </section>
  );
}
