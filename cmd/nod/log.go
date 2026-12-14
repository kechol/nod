package main

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/kechol/nod/internal/learn"
	"github.com/kechol/nod/internal/review"
	"github.com/kechol/nod/internal/store"
)

func runLog(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("log")
	key := fs.String("key", "", "show only requests with a unit whose key is `KEY`")
	decision := fs.String("decision", "", "show only requests with this `DECISION`: allow or fallthrough")
	n := fs.Int("n", 20, "show at most `N` requests")
	agent := addAgentFlag(fs)
	if code, ok := parseArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	if code, ok := checkAgent(stderr, "log", *agent); !ok {
		return code
	}
	if fs.NArg() != 0 {
		return usageError(stderr, "log", "")
	}
	if *n < 1 {
		return usageError(stderr, "log", "-n must be at least 1")
	}
	switch *decision {
	case "", store.DecisionAllow, store.DecisionFallthrough:
	default:
		return usageError(stderr, "log", fmt.Sprintf("unknown decision %q (want allow or fallthrough)", *decision))
	}
	dir, err := openDataDir(*agent)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	warnNotSetUp(dir, *agent, stderr)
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

	switch {
	case len(rows) > 0:
		printLog(stdout, rows, evs.Outcomes)
	case *key != "" || *decision != "":
		fmt.Fprintln(stdout, "No requests match.")
	default:
		fmt.Fprintln(stdout, "No requests recorded.")
	}
	if evs.Skipped > 0 {
		fmt.Fprintf(stderr, "nod: skipped %d unreadable event lines\n", evs.Skipped)
	}
	return 0
}

// printLog prints a row per request. On a terminal each line is cut to its
// width, since COMMAND, the last column, is often long; piped output is whole.
func printLog(stdout io.Writer, rows []*store.Request, outcomes map[string]*store.Outcome) {
	var buf bytes.Buffer
	tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TIME\tKEY\tDECISION\tREASON\tOUTCOME\tCOMMAND")
	for _, r := range rows {
		outcome := "(pending)"
		if o := outcomes[r.ID]; o != nil {
			outcome = o.Outcome
			if o.DenyReason != nil && *o.DenyReason != "" {
				outcome += ": " + *o.DenyReason
			}
		}
		fields := []string{displayTime(r.TS), requestKeys(r), r.Decision, r.Reason, outcome, learn.CommandText(r)}
		for i := range fields {
			fields[i] = printable(fields[i])
		}
		fmt.Fprintln(tw, strings.Join(fields, "\t"))
	}
	tw.Flush()
	width := terminalWidth(stdout)
	for line := range strings.Lines(buf.String()) {
		fmt.Fprintln(stdout, review.Cut(strings.TrimRight(line, " \n"), width))
	}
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

func openDataDir(agent string) (*store.Dir, error) {
	root, err := store.DefaultRoot(agent)
	if err != nil {
		return nil, err
	}
	return store.Open(root)
}
