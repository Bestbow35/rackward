package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Bestbow35/rackward/internal/drdoc"
	"github.com/Bestbow35/rackward/internal/store"
)

// dr writes the disaster-recovery document (M22, decision 0037) from the
// database, without the server: it's needed when the lab (and Rackward with
// it) is down.
func dr(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dr", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	asPDF := fs.Bool("pdf", false, "write a PDF instead of Markdown")
	out := fs.String("o", "", "write to this file (default: standard output)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, log, ok := loadConfig(*configPath, stderr)
	if !ok {
		return 1
	}
	st, err := store.Open(ctx, cfg.Storage.Path, log)
	if err != nil {
		fmt.Fprintf(stderr, "rackward dr: %v\n", err)
		return 1
	}
	defer func() { _ = st.Close() }()
	in, err := drdoc.Load(ctx, st, drdoc.Options{Now: time.Now(), Version: version, BackupMaxAge: cfg.Health.BackupMaxAge})
	if err != nil {
		fmt.Fprintf(stderr, "rackward dr: %v\n", err)
		return 1
	}
	doc := drdoc.Build(in)
	data := []byte(doc.Markdown)
	if *asPDF {
		if data, err = drdoc.PDF(doc.Markdown, doc.Title, doc.GeneratedAt); err != nil {
			fmt.Fprintf(stderr, "rackward dr: %v\n", err)
			return 1
		}
	}
	if *out == "" {
		if _, err := stdout.Write(data); err != nil {
			return 1
		}
		return 0
	}
	if err := os.WriteFile(*out, data, 0o600); err != nil {
		fmt.Fprintf(stderr, "rackward dr: %v\n", err)
		return 1
	}
	fmt.Fprintf(stderr, "wrote %s (%d bytes, %d gaps listed under What's missing)\n", *out, len(data), len(doc.Gaps))
	return 0
}
