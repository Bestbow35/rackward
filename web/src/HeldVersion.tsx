// In the container image: an update that didn't start, while the version before it runs in its place (decision 0150).
import { t } from "./i18n";
import { rich } from "./rich";
import { useState } from "react";
import { versionLabel } from "./AboutPage";
import { useAbout } from "./aboutData";
import { CopyButton } from "./CopyButton";
import { Icon } from "./Icons";
import { timeAgo } from "./time";

export function HeldBanner() {
  const a = useAbout();
  const [how, setHow] = useState(false);
  const failed = a?.container?.failed;
  if (!a || !failed) return null;
  return (
    <aside className={`up-banner ${how ? "open" : ""}`} aria-label={t("An update didn't start")}>
      <div className="up-line">
        <Icon name="update" />
        <p role="status">
          {rich("{failed} so {version} is running again ({when}). Your data is as it was before the update.", {
            failed: <strong>{t("Rackward {version} didn't start,", { version: versionLabel(failed.version) })}</strong>,
            version: versionLabel(a.version), when: timeAgo(failed.at),
          })}
        </p>
        <button className="primary" onClick={() => setHow((x) => !x)} aria-expanded={how}>
          {t("What to do")}
        </button>
      </div>
      {how && (
        <div className="up-how small up-steps">
          <ol>
            <li>
              {t("The container's log says why it didn't start (if yours has another name than rackward, use that):")}
              <Cmd text="docker logs rackward" />
            </li>
            <li>{t("You can leave it like this: the next release is tried by itself once you get its image.")}</li>
            <li>
              {t("Fixed what was wrong? Try {version} again:", { version: versionLabel(failed.version) })}
              <Cmd text="docker exec rackward rackward container retry && docker restart rackward" />
            </li>
          </ol>
        </div>
      )}
    </aside>
  );
}

function Cmd({ text }: { text: string }) {
  return (
    <div className="up-cmd">
      <code>{text}</code>
      <CopyButton text={text} />
    </div>
  );
}
