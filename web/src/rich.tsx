// A sentence with a link, a <strong> or a button in it stays one text, so a translation can put them where they belong:
// rich("Open {settings} to change it.", { settings: <a href="#/settings">{t("Settings")}</a> })
import { Fragment, type ReactNode } from "react";
import { t } from "./i18n";

export function rich(text: string, parts: Record<string, ReactNode>): ReactNode {
  return t(text)
    .split(/\{(\w+)\}/)
    .map((piece, i) => <Fragment key={i}>{i % 2 === 0 ? piece : Object.hasOwn(parts, piece) ? parts[piece] : `{${piece}}`}</Fragment>);
}
