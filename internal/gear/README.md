# internal/gear

The shared gear library (decisions 0117–0119): exact models with every socket in its place, add-on parts, the user's own devices.

- `Load(fs)` reads the embedded `gear/` files and refuses a wrong one: a bad file is a build error, not a runtime surprise
  (`TestGearMatchesSpec` loads them all).
- `Place(g, parts)` is the only code that decides where a socket sits and what its key is. The web gets the result; it has no copy.
- `ByID` and `Find` answer the faceplate resolver (`faceplate.GearSource`). `Find` returns nothing when two models fit: it never guesses.
- `SetOwn`, `ParseOwn`: the user's own gear, given by `internal/api` from the store. `FromCatalog`: a NetBox type as gear, unchecked.
- Pure: no store, network or clock. Imports `faceplate`, `faceplate/catalog`, `model`.
- **Keys are saved with cables.** Changing the order of groups, `key` or a slot's id in a released file changes keys: don't.

How to add a model: `gear/README.md`.
