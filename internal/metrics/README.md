# internal/metrics — M28 (decision 0056)
The Prometheus text exposition format (0.0.4), written by hand on the stdlib. A `Set` holds gauge families and writes them
in name order; it knows nothing about Rackward (the series themselves are built in `internal/api/metrics.go`).

- Every family: `# HELP` and `# TYPE` first, samples together after. Names and label names are checked when the family is
  made (a bad one panics, so a test finds it, never a scrape). A family with no samples is left out.
- Label values are escaped (`\\`, `\"`, `\n`), help text too; invalid UTF-8 is replaced.
- A series (name + labels) is written once: a second one is dropped and counted (`Duplicates`).
- No histograms, counters or summaries: Rackward exposes what it knows now (principle 6); history is Prometheus's job.
