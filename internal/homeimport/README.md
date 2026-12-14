# internal/homeimport — M36 Homepage import and export (decision 0072)
Reads a Homepage config (`services.yaml`, `bookmarks.yaml`, `widgets.yaml`, `settings.yaml`) into a plan against what
Home holds now, carries the plan out, and writes Home back in Homepage's format. It suggests a card's settings from a
container's `homepage.*` labels too. **No store access of its own:** the API passes what Home holds now (`Existing`)
and the place to write it (`Target`: the store's Home tables and the widget manager, which checks and seals each widget).

- `Make(Files, vars, Existing) *Plan` (pure):
  - Each file is at most 1 MiB, parsed with `go.yaml.in/yaml/v3`, with aliases resolved.
  - `{{HOMEPAGE_VAR_*}}` and `{{HOMEPAGE_FILE_*}}` are replaced inside values after parsing, never in the text. The
    names are listed in `Plan.Vars` with whether a value was given.
  - Groups follow the layout's order. A nested group comes after its parent and sits inside it (`Group.Parent`,
    decision 0082; one level, so a group nested deeper goes inside the top group). Apply sets it, and never takes a
    group out of the section it's in. The layout keys
    (`style`, `columns`, `icon`, `tab`, `initiallyCollapsed`, `header`) are read, and Homepage's default style
    `column` is kept as `column`.
  - A card matches a discovered card by host:port (its URL, domain, address and other addresses), then a link the user
    made, then the container's name. Otherwise it becomes a link. One with no http(s) address is skipped, with the reason.
  - Widgets: Homepage's option names are mapped to Rackward's (`aliases`). A missing key is borrowed from a source or
    media app of the same kind when one can lend it; otherwise it's listed in `Missing`. Kinds Rackward doesn't port,
    and internet widgets while the switch is off, carry a `Problem`.
  - The info strip: the greeting, date and time, logo and search become page items. The rest become widgets.
  - Bookmarks: http(s) only.
  - `settings.yaml` becomes a `home.Look`. `Changes` lists only what differs from Home's look now.
  - Everything not taken goes in `Unknown`, with its file.
  - `Conflicts`: every change that would replace a user's choice, with an ID (`group:<name>`, `tile:<key>:<field>`,
    `widget:<key>:<slug>`, `info`, `look`).
- `Apply(ctx, Plan, Existing, Options, Target) Result`:
  - Makes a conflict's change only when its ID is in `Options.Overwrite`.
  - A widget missing a key is left out and listed in `KeysNeeded`.
  - `HideOthers` hides the discovered cards the import doesn't name.
  - One failure doesn't stop the rest. It is listed in `Problems`.
- `Export(ExportInput) (map[string][]byte, error)`: writes the four files. Groups inside a section are written nested
  in it, in `services.yaml` and in `settings.yaml`'s layout (decision 0082). Each secret becomes its own
  `{{HOMEPAGE_VAR_…}}`, a borrowed key a comment, and no secret value is written.
- `Suggest(labels, Existing) *Suggestion`:
  - Reads `homepage.*` labels with Homepage's dotted paths (`widgets[0].type`).
  - Leaves out `homepage.instance.<name>.…` labels.
  - Returns nil when the labels say nothing.
  - Never applies anything.

Tests: `import_test.go`, with the synthetic config in `testdata/homeimport/` (invented names, `10.0.0.0/8`,
`.invalid` domains). It covers the plan, the internet switch, bad YAML, apply with a fake target that refuses a widget
without its key as the manager does, overwrite, label suggestions, and an export that reads back into the same Home
with no secret.
