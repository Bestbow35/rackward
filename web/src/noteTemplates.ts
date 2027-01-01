// Starting points for a new note (M29, decision 0057). They only prefill the
// title, the text and the kind; a note is still a note or a runbook.
import { t } from "./i18n";
import type { NoteKind } from "./api";

export interface NoteTemplate {
  id: string;
  label: string;
  kind: NoteKind;
  title: string;
  body: string;
}

export function noteTemplates(today: string): NoteTemplate[] {
  return [
    {
      id: "runbook",
      label: t("Runbook"),
      kind: "runbook",
      title: "",
      body: `## ${t("When to use this")}

## ${t("Before you start")}

- [ ] 

## ${t("Steps")}

1. 
2. 

## ${t("How to tell it worked")}

## ${t("If it goes wrong")}
`,
    },
    {
      id: "incident",
      label: t("Incident"),
      kind: "note",
      title: t("Incident {date}: ", { date: today }),
      body: `## ${t("What happened")}

## ${t("What it affected")}

## ${t("Timeline")}

- 

## ${t("Cause")}

## ${t("What fixed it")}

## ${t("What to change so it doesn't happen again")}

- [ ] 
`,
    },
    {
      id: "decision",
      label: t("Decision"),
      kind: "note",
      title: t("Decision: "),
      body: `## ${t("Context")}

## ${t("Options")}

1. 
2. 

## ${t("Decision")}

## ${t("Consequences")}
`,
    },
    {
      id: "service",
      label: t("Service"),
      kind: "note",
      title: "",
      body: `## ${t("What it does")}

## ${t("Where it runs")}

## ${t("How to reach it")}

## ${t("What it depends on")}

## ${t("Backups and how to restore them")}

## ${t("Upgrading it")}
`,
    },
  ];
}
