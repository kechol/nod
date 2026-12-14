package main

import (
	"fmt"
	"io"
	"time"

	"github.com/kechol/nod/internal/config"
)

func runGC(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("gc")
	agent := addAgentFlag(fs)
	if code, ok := parseArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	if code, ok := checkAgent(stderr, "gc", *agent); !ok {
		return code
	}
	if fs.NArg() != 0 {
		return usageError(stderr, "gc", "")
	}
	dir, err := openDataDir(*agent)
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
