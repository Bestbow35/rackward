# 0183 — How to update, on the Updates page

Status: accepted
Date: 2026-12-29
Amends: 0034 (Updates), 0097 (How to fix)

## Context
Updates said that something is out of date, and nothing about what to do or where (owner, 2026-12-29).

## Decision
- **Steps per row**, in the form of "How to fix this": release notes, a way back, the update itself, what is offline meanwhile. `web/src/updateFix.ts`, pure.
- **By what a source knows**: the product, and how it is installed (`host_os`, `guest_kind`, `guest_id`, `image` in the row). A Proxmox container gets commands with its number, a TrueNAS app its menu.
- **How it was put there is read, not asked** (`model.Install`): Docker's compose and swarm labels (folder, files, project, service), the marks Helm, Argo CD, Flux and k3s leave on a workload, and the tag
  `community-script` on a Proxmox container. So the command names the very folder and service, workload or release. Only those labels, annotations and tags are kept: annotations can hold whole manifests.
- **k3s's own parts say to update k3s.** It puts back any other version of them.
- **What can't be known is a choice.** For a Proxmox container without that tag, helper script, the app's own updater, Docker or packages are listed, each with how to tell.
- **Nothing is run.** Updating from Rackward would need write access; that stays with `internal/actions` (0023).

## Consequences
- Migration 00090 (`device.install`).
- Komodo's list has no labels: its containers get the general steps.
- A Helm chart's repository isn't in the cluster: REPO/CHART stays for the user to fill in.
- Menus change with new versions of these systems; corrections come in as issues.
