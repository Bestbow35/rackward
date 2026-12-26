# internal/forecast (decision 0133)
`Of(days) *model.Forecast`: when a pool, storage or filesystem will be full, from its fill level per day
(`model.StorageDay`, kept by the store in `storage_day`). Pure; called by `diff` for every item read this cycle.

1. The last 30 days, one level per day. In bytes when every day has them, else in percent.
2. A drop of more than 10 % of the size between two days is a clean-up: it starts again after it.
3. Fewer than 7 days: nothing. Growing by less than 0.5 % of the size in 30 days: nothing.
4. One step that is more than half of the whole growth is one big copy: the days before it are raised by it, once.
5. A least-squares line through what is left; the date is where it reaches the size. More than 2 years away: nothing.

It says "about" everywhere because it is a straight line through the past, not a promise. The words are
`health.FullIn`; the warning (`health.full_within`) is raised in `diff/fill.go`.
