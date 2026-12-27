# 0146: Sign in with another app (OpenID Connect)

**Status:** accepted, 2026-12-27 (owner)

## Context
Many homelabs already have Pocket ID, authentik or Authelia. Until now Rackward could use them only through a reverse proxy that sends a header
(0001, 0009), and 0050 left a login of its own through OIDC out for that reason. Such a proxy is more work to set up safely than a client in the app,
and since 0145 there are users an app can fill.

## Decision
- **One sign-in app, set up on Users and access,** only with `server.auth: password`. The name and password stay next to it, always: with the app down or
  set up wrongly, the admin still gets in.
- **`internal/oidc` talks to the app** with `coreos/go-oidc` and `golang.org/x/oauth2`: checking signed tokens by hand is easy to get wrong. go-oidc checks
  signature, issuer, audience and expiry. We add state, nonce and PKCE (S256, always), each new for every sign-in. It has no store.
- **Addresses come only from the app's own description** (`/.well-known/openid-configuration`), whose issuer has to match to the letter. *Check* saves it
  the way the app writes it. No redirect is followed, and an app with https can't name a plain http address.
- **HS256 is refused** (signed with the client secret). authentik does that when no signing key is chosen; Check says so.
- **UserInfo is always asked too,** because Authelia sends name and groups only there. It has to be about the same person.
- **A person is issuer + subject,** never a name or an e-mail address. The first sign-in makes a user with the name the app sends. If that name exists
  already, the app's name is put behind it; two people are never merged. The name stays, whatever the app says later.
- **New people only look** (0145), or wait for the admin's OK. The admin can make them an admin. With an admin group set, the group decides at every
  sign-in, and the choice in the list is closed.
- **Only someone who signs in with the app can be an admin besides the admin account.** Users with a password here stay view-only. Someone from the app has
  no password, no recovery code and no year-long login here: that would go around the app.
- **A session rests on issuer + client ID,** the way one through a password rests on the password. Switching the app off, removing it or changing either
  ends all of them.
- **The secret is encrypted and bound to the issuer.** A new address needs it again; a kept one is never sent there.
- **The page says one of four sentences** (refused, expired, failed, waiting). What the app answered is in the log only. No return address is taken from the
  request: the tab remembers the page.

## Different from the plan
- A fourth ending, "waiting": someone who waits for the OK should know that it isn't their password.
- A sign-in started at another address of Rackward begins again at the one the app sends people back to. Otherwise the cookie would be missing there.
- At most ten sign-ins under way per address, besides 256 in all, so one visitor can't push out the others. Sign-ins the app refuses count towards a
  limit of their own, not the one for passwords.

## Consequences
- Someone removed in the app stays signed in here until `session_ttl`. Switching them off in Rackward works at once.
- After the app is removed its people stay on the list, and tokens that belong to them keep working until they are deleted there.
- Not in this: SAML, LDAP, several apps, signing out of the app too, setup in `config.yaml`.
- Tested against a made-up app only (`internal/oidc/oidctest`). Pocket ID, authentik and Authelia are set up from their own guides and not tried yet.
