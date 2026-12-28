# 0155: Widgets for apps Homepage has none for

**Status:** accepted, 2026-12-27 (owner)

## Context
Home's widgets were ported from Homepage (0065), so an app Homepage doesn't know had none. The research in the expansion plan listed 23 such apps that many homelabs run and that
can be read.

## Decision
- **23 widgets of Rackward's own,** on the same engine and under the same rules as the ported ones: Ollama, Open WebUI, n8n, Wazuh, Crafty Controller, NetBox, LibreNMS, Pocket ID, Node-RED,
  Alertmanager, Keycloak, BookStack, Grocy, Semaphore, InfluxDB 2, Pelican, Coolify, Dokploy, Linkding, VictoriaMetrics, LLDAP, OpenCloud, Dawarich.
- **Paths come from the app's source or its API description,** not from memory, and from public instances where one answers without a login (Grocy, Alertmanager, VictoriaMetrics).
- **The least access the app offers.** Each guide leads to a read-only key, role or user where there is one, and says so where there isn't (Grocy, Linkding, Dawarich, OpenCloud).
- **Only reads.** Four logins with POST (Wazuh, Node-RED with the scope `read`, LLDAP, Keycloak) and one GraphQL query (LLDAP) are on the allow-lists. Everything else is a GET.
- **A wrong answer is an error, not a zero.** An app that sends an empty list as `null` counts as 0; another shape doesn't.
- **What would mislead is left out of a count:** an alert with severity `none` (the one that always fires to prove that alerting works), devices LibreNMS doesn't watch, archived n8n workflows,
  InfluxDB's own buckets, OpenCloud spaces shared by others.
- **Old and new versions:** Pocket ID's lists moved under `/api/admin`, and Dokploy has totals of its own only since December 2026. The older way is tried when the new one answers 404.
- Seven of these apps are recognised on Home now, by their page's title (Coolify, Dokploy, Linkding, LLDAP, VictoriaMetrics, OpenCloud, Dawarich).
- An export to Homepage's files keeps these widgets, with a comment that Homepage has none of the type. Importing the file into Rackward brings them back.

## Consequences
- No migration and no new dependency.
- Tried on the real apps on 2026-12-28, each with the limited account its guide describes, except Coolify and Dokploy; Pocket ID only without users. Keycloak 26.8 also wants the client scope
  `kc-admin-api`, which the guide and the error say now.
- Keycloak under `/auth` (before version 17) can't sign in, because allow-lists match whole paths.
- Crafty takes one request per server (at most 30), Semaphore one per project (at most 15).
