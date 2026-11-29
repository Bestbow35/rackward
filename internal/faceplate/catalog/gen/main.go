// Command gen regenerates the embedded port catalog (decision 0003):
//
//	go run ./internal/faceplate/catalog/gen -ref <commit SHA>
//
// It makes a shallow, sparse clone of the NetBox devicetype-library at that
// commit (device-types/ only, no images), keeps the fields Rackward uses, and
// derives the UniFi model-code table from Ubiquiti's public catalog. Output:
// internal/faceplate/catalog/{devicetypes.json.gz, unifi-models.json, SOURCE}.
// Run it through `make catalog`, which pins the commit.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
)

func main() {
	ref := flag.String("ref", "", "devicetype-library commit SHA (required; pin it in the Makefile)")
	out := flag.String("out", "internal/faceplate/catalog", "output directory")
	flag.Parse()
	if *ref == "" {
		fmt.Fprintln(os.Stderr, "gen: -ref is required")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	work, err := os.MkdirTemp("", "rackward-catalog-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	defer func() { _ = os.RemoveAll(work) }()

	src, err := catalog.Generate(ctx, *ref, *out, work, "make catalog")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Printf("catalog: %d device types at %s (%s), UniFi catalog %s → %s\n",
		src.Types, src.Commit, src.CommitDate, src.UniFiHash, *out)
}
