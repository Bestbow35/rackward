<!-- Thanks for contributing. See CONTRIBUTING.md for the rules every change follows. -->

## What and why

<!-- The diff shows what changed; say why. Link the issue it closes, if any (Closes #123). -->

## Checklist

- [ ] One change, with tests
- [ ] `make lint` and `make test-race` pass
- [ ] Collectors still only read: no start, stop or config writes, no store writes
- [ ] No passwords, keys, real addresses, MACs, hostnames, serials or domains (fixtures use `10.0.0.0/8`,
      `02:00:00:xx:xx:xx` and names like `sw-core-01`); `make check-fixtures` is clean if `testdata/` changed
- [ ] A new or updated dependency is in `docs/dependencies.md`, with `make notices` run
- [ ] A new kind of source has its form in `internal/sources/sources.go`, its in-app guide and a section in
      `docs/setup-guide.md`
- [ ] Anyone can set it up from inside the app, whatever they know: steps, defaults, a test, and errors that say what to do
      ([the standard](https://github.com/Bestbow35/rackward/blob/main/CONTRIBUTING.md#anyone-can-set-it-up)); or it needs no setup
- [ ] UI screenshots come from `rackward serve --demo`

## Notes

<!-- What you tested it on, and anything you weren't sure about. -->
