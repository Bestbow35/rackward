# Security

Rackward holds logins for your network gear and can draw a map of your home network, so please report
security problems privately.

## Reporting a vulnerability

Use the repository's **Security** tab → **Report a vulnerability** (GitHub's private reporting). If that
button isn't there, open an issue that only asks for a private contact, with no details.

Say which version you run (`rackward version`), what happens and how to reproduce it. Never send real
passwords, keys, addresses or configuration files from your network; the demo (`rackward serve --demo`) is
enough to show most problems.

## Supported versions

Only the latest release is supported. Fixes go to `main` and into the next release.

Dependencies are scanned for known vulnerabilities on every push to `main`, on pull requests and weekly
(`make vuln`).

## Running it safely

- Keep it on your own network. If you must reach it from outside, use a VPN, or a reverse proxy with its own
  authentication and TLS.
- Create the admin account on the first visit: until then, whoever opens the page can.
- Give every source a read-only account ([setup guide](docs/setup-guide.md)). Actions are off by default and need
  separate credentials ([§14h](docs/setup-guide.md#14h-actions-optional-off-by-default)).
- Credentials typed into the app are encrypted with `secret.key`, beside the database. Anyone with both can read
  them: protect backups of the data directory accordingly.
