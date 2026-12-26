# internal/safe — a panic stays where it happens (decision 0131)
No dependencies. Use it for every goroutine and loop:
- `Do(log, what, f)`: one item's work (a widget, a check, a message). A panic is logged with its stack and returned
  as an error, so that item shows an error and the others carry on.
- `Group`: instead of `sync.WaitGroup` for parallel parts of one piece of work. `Wait` hands a panic to the
  goroutine that waits, where the guard above it (`collector.RunAll`, `Do`, `Loop`) sees it.
- `Loop(ctx, log, name, run)`: one of `main.go`'s loops, started again after a panic (5 s, growing to 5 min).
