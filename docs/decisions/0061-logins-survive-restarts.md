# 0061 — Logins survive a restart; an open page loads a new version by itself
Status: accepted
Date: 2026-12-06
Amends: 0009 (login sessions kept in memory)

## Context
0009 kept login sessions in memory: "a restart logs everyone out", accepted for one admin. Since in-app updates
(0047), every update is a restart, so every update signs the owner out. Worse, a tab left open kept the old version's
page: signing in again on its login form carried on with the old code until the page was reloaded by hand.

## Decision
**Sessions are kept in the database** (`login_session`, migration `00043`) as well as in memory, in `password` mode.
- Only the **SHA-256 of the cookie's token** is stored, like API tokens (0055), so a copy of the database or a backup
  can't be used to sign in. The cookie, its flags and the 256-bit token are unchanged.
- Written on login, logout, a password change and when an expired or evicted session is dropped; never per request.
  A failed write is logged and only means that change doesn't outlive a restart.
- Read back at startup. Each session ends by its own expiry or `server.session_ttl` from the restart, whichever is
  sooner, so shortening the TTL takes effect.
- Each session records the **credential it was opened with** (SHA-256 of the account's password hash). A session
  only counts while the account has that password, so a new hash in the config, `rackward reset-login` followed by a
  new account, or a password reset ends it, as the restart that brought those in used to. A session no longer stands
  in for "admin" when there's no account at all.
- Logging out and "a new password ends every other browser" (0044) delete the stored rows too: they're for good.
- `proxy` and `none` modes have no sessions; nothing changes there.

**The page knows its build.** The server stamps `index.html` with `<meta name="rackward-ui">`: a hash of the built
`index.html`, which names the bundle's hashed files, so it changes whenever the UI does. The same ID is sent in every
session answer (`ui`) and in the live stream's `hello`. When the page sees another ID (after an update the stream
reconnects to the new server; a session answer after signing in), it **reloads**, at most once per build so a proxy
that serves a stale page can't make it loop. If something typed into a form, a text area or editable text hasn't been
sent, it doesn't reload: a bar says Rackward was updated and offers *Reload*. Filter boxes outside a form don't count.

## Consequences
- An update no longer signs anyone out, and an open tab moves to the new version without a manual refresh.
- A restart is no longer a way to sign everyone out. Changing the password still is (it ends every other session).
  A stolen cookie keeps working across restarts until it expires or the password changes.
- Restoring a database backup brings back the sessions saved in it, still bound by their expiry and password.
- A page that doesn't hold the live stream (no `useStream`) notices the new build at the next page that does.
- A tab already open on a version from before this change can't reload itself: it needs one manual refresh.
