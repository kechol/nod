package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/kechol/nod/internal/store"
)

func runLog(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	fs.SetOutput(stderr)
	key := fs.String("key", "", "show only requests with a unit of this key")
	decision := fs.String("decision", "", "show only requests with this decision (allow, fallthrough)")
	n := fs.Int("n", 20, "number of requests to show")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: nod log [--key K] [--decision D] [-n N]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *n < 1 {
		fs.Usage()
		return 2
	}
	switch *decision {
	case "", store.DecisionAllow, store.DecisionFallthrough:
	default:
		fmt.Fprintf(stderr, "nod: unknown decision %q (want allow or fallthrough)\n", *decision)
		return 2
	}
	dir, err := openDataDir()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	evs, err := dir.LoadEvents()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}

	var rows []*store.Request
	for _, r := range evs.Requests {
		if *key != "" && !slices.Contains(r.Keys(), *key) {
			continue
		}
		if *decision != "" && r.Decision != *decision {
			continue
		}
		rows = append(rows, r)
	}
	if len(rows) > *n {
		rows = rows[len(rows)-*n:]
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TIME\tID\tKEY\tDECISION\tREASON\tOUTCOME")
	for _, r := range rows {
		outcome := "(pending)"
		if o := evs.Outcomes[r.ID]; o != nil {
			outcome = o.Outcome
			if o.DenyReason != nil && *o.DenyReason != "" {
				outcome += ": " + *o.DenyReason
			}
		}
		fields := []string{displayTime(r.TS), r.ID, requestKeys(r), r.Decision, r.Reason, outcome}
		for i := range fields {
			fields[i] = printable(fields[i])
		}
		fmt.Fprintln(tw, strings.Join(fields, "\t"))
	}
	if err := tw.Flush(); err != nil {
		return 1
	}
	if evs.Skipped > 0 {
		fmt.Fprintf(stderr, "nod: skipped %d unreadable event lines\n", evs.Skipped)
	}
	return 0
}

// requestKeys names the units of r, or its tool when it has none.
func requestKeys(r *store.Request) string {
	if keys := r.Keys(); len(keys) > 0 {
		return strings.Join(keys, ", ")
	}
	return r.ToolName
}

func displayTime(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return ts
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func openDataDir() (*store.Dir, error) {
	root, err := store.DefaultRoot()
	if err != nil {
		return nil, err
	}
	return store.Open(root)
}
