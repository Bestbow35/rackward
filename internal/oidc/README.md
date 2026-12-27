# oidc

Signs people in with another app over OpenID Connect (decision 0146). No store, no session: `internal/api/oidc.go` does that.

- `Check(ctx, address, ca)`: is there a sign-in app, and how does it write its own address (the issuer)? Errors are a `Problem` with a sentence for the admin.
- `Start(ctx, app)`: where to send the browser, and the `Flow` (state, nonce, PKCE key) to keep until it comes back.
- `Finish(ctx, app, flow, answer)`: who came back. The caller has matched the state. `ErrRefused`: the app said no.

go-oidc checks signature, issuer, audience and expiry; nonce, `azp`, `at_hash`, the answer's `iss` and that UserInfo is about the same person are checked here.
Every step has 10 seconds, answers are cut at 1 MB, no redirect is followed. What an app says about itself is kept for ten minutes, a failure for five seconds.

`oidctest` is a made-up app for tests that can be told to answer wrongly.
