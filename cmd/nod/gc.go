package main

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/kechol/nod/internal/config"
)

func runGC(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gc", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintln(stderr, "Usage: nod gc") }
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return 2
	}
	dir, err := openDataDir()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	// Removing data on a default the user did not choose is not undoable, so
	// a config.yaml that does not load stops gc.
	cfg, err := config.Load(dir.Path("config.yaml"))
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	if cfg.RetentionDays == 0 {
		fmt.Fprintln(stdout, "retention_days is 0: events are kept forever.")
		return 0
	}
	removed, err := dir.RemoveOldEvents(time.Now(), cfg.RetentionDays)
	for _, p := range removed {
		fmt.Fprintf(stdout, "Removed %s\n", p)
	}
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	if len(removed) == 0 {
		fmt.Fprintf(stdout, "No event file is older than retention_days (%d).\n", cfg.RetentionDays)
	}
	return 0
}
