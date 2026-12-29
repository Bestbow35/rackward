// In the container image: an update that didn't start, while the version before it runs in its place (decision 0150).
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
    <aside className={`up-banner ${how ? "open" : ""}`} aria-label="An update didn't start">
      <div className="up-line">
        <Icon name="update" />
        <p role="status">
          <strong>Rackward {versionLabel(failed.version)} didn't start,</strong> so {versionLabel(a.version)} is running again ({timeAgo(failed.at)}). Your data is as it was
          before the update.
        </p>
        <button className="primary" onClick={() => setHow((x) => !x)} aria-expanded={how}>
          What to do
        </button>
      </div>
      {how && (
        <div className="up-how small up-steps">
          <ol>
            <li>
              The container's log says why it didn't start (if yours has another name than rackward, use that):
              <Cmd text="docker logs rackward" />
            </li>
            <li>You can leave it like this: the next release is tried by itself once you get its image.</li>
            <li>
              Fixed what was wrong? Try {versionLabel(failed.version)} again:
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
