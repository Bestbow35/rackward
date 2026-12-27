# 0145: View-only users, and tokens that belong to them

**Status:** accepted, 2026-12-27 (owner)

## Context
There was one account, and it could change everything. Someone else at home, a tablet on the wall or a dashboard got either that password or
nothing. API tokens (0055) could only read, but belonged to nobody: finding out which ones to stop meant going through the list.

## Decision
- **Two roles: the admin, and view-only users** (`user_account`, migration 00075). The admin account stays where it was (config or settings, 0009);
  `reset-login` is still about it alone. No finer rights: a third role needs a new decision.
- **The lock is on the server, and closed by default.** A view-only user may use the routes an API token can read, plus the lists in
  `internal/api/viewer.go`. A route on no list answers 403, so a new one stays closed until someone decides. Only two writes are open: their own
  password, and "Home is open".
- **Closed to them, like to tokens:** notes, logs, config backups, the recovery plan, sources, media app setup, alert targets and rules, tokens, users, labels,
  the showcase and the port map export. People write things there, and configs hold secrets. The live stream sends them no log lines.
- **The pages hide what they can't use** (`web/src/role.tsx`): no edit buttons, no dragging, and what a hidden part would load isn't asked for.
  Folding a card or a group works until the page is left. That is comfort, not the lock.
- **Every token has an owner.** Old tokens are the admin's and keep working. A user who is switched off or deleted takes their logins and tokens along at
  once. A view-only user's token can't open `/mcp`: assistants read notes and the recovery plan.
- **Signing in says the same whatever is wrong** (no such name, no password set, switched off, wrong password), after the same work. The log names an
  account that exists and says "unknown" otherwise, never what was typed.
- **"Stay signed in for a year"** per user, for a wall tablet. At most 256 logins per account; the oldest go first.
- **Behind a proxy** the groups header decides: `server.proxy_groups_header` with `server.proxy_admin_groups`. Neither set: everyone is an admin, as
  before. One without the other is a config error. The header counts only from a trusted proxy.
- **Page "Users and access"**: connect a program (token and finished configuration in one go, for a user `monitoring`), users, tokens. The tokens moved
  here from Settings.
- `rackward serve -demo -login` shows it: a login and a user `viewer`, both passwords in the log.

## Consequences
- **A new route** is closed to view-only users. Open it in `viewerPageReads` only if a page they can open needs it and it holds nothing people wrote.
- **A new page** says in `web/src/pages.ts` whether it is theirs. **A new button that changes something** asks `useCanEdit()`, or its component is wrapped in
  `forAdmins`.
- Without a login (`auth: none`) there are no users and no tokens.
- Signing in through OIDC isn't part of this. It adds users to the same table since decision 0146.
