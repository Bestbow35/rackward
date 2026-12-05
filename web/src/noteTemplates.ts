// Starting points for a new note (M29, decision 0057). They only prefill the
// title, the text and the kind; a note is still a note or a runbook.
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
      label: "Runbook",
      kind: "runbook",
      title: "",
      body: `## When to use this

## Before you start

- [ ] 

## Steps

1. 
2. 

## How to tell it worked

## If it goes wrong
`,
    },
    {
      id: "incident",
      label: "Incident",
      kind: "note",
      title: `Incident ${today}: `,
      body: `## What happened

## What it affected

## Timeline

- 

## Cause

## What fixed it

## What to change so it doesn't happen again

- [ ] 
`,
    },
    {
      id: "decision",
      label: "Decision",
      kind: "note",
      title: "Decision: ",
      body: `## Context

## Options

1. 
2. 

## Decision

## Consequences
`,
    },
    {
      id: "service",
      label: "Service",
      kind: "note",
      title: "",
      body: `## What it does

## Where it runs

## How to reach it

## What it depends on

## Backups and how to restore them

## Upgrading it
`,
    },
  ];
}
