package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/normalize"
	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/stats"
	"github.com/kechol/nod/internal/store"
)

// statsNow is replaced in tests.
var statsNow = time.Now

func runStats(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("stats")
	since := fs.String("since", "", "count only requests in this `WINDOW`, such as 12h, 7d or 2w, or since a date such as 2026-11-01")
	agent := addAgentFlag(fs)
	if code, ok := parseArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	if code, ok := checkAgent(stderr, "stats", *agent); !ok {
		return code
	}
	if fs.NArg() != 0 {
		return usageError(stderr, "stats", "")
	}
	start, ok := stats.ParseSince(*since, statsNow())
	if !ok {
		return usageError(stderr, "stats", fmt.Sprintf("cannot read --since %q (want a window such as 12h, 7d or 2w, or a date such as 2026-11-01)", *since))
	}
	dir, err := openDataDir(*agent)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	warnNotSetUp(dir, *agent, stderr)
	warnChanges(dir, *agent, stderr)
	cfg, err := config.Load(dir.Path("config.yaml"))
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
	}
	evs, err := dir.LoadEvents()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	parser := &shell.Parser{Keys: cfg.KeyTable(), CDPATHSet: os.Getenv("CDPATH") != ""}
	rep := stats.Compute(evs, start, func(r *store.Request) []shell.Unit {
		call, err := normalize.Normalize(r.ToolName, r.ToolInput, r.Cwd, parser)
		if err != nil {
			return nil
		}
		return call.Units
	})
	printReport(stdout, rep)
	if evs.Skipped > 0 {
		fmt.Fprintf(stderr, "nod: skipped %d unreadable event lines\n", evs.Skipped)
	}
	return 0
}

func printReport(w io.Writer, rep *stats.Report) {
	p := func(format string, a ...any) { fmt.Fprintln(w, printable(fmt.Sprintf(format, a...))) }
	window := "all time"
	if !rep.Since.IsZero() {
		window = "since " + rep.Since.Local().Format("2006-01-02 15:04")
	}
	t := rep.Total
	p("Requests: %d (%s)", t.Requests, window)
	p("Decisions: allow %d, fallthrough %d", t.Allow, t.Fallthrough)
	p("Outcomes: user allowed %d, user denied %d, unknown %d, pending %d", t.UserAllowed, t.UserDenied, t.Unknown, t.Pending)
	p("Automation rate: %s (automatic allows / requests)", rate(rep.AutomationRate()))

	j := rep.Judge
	p("")
	p("Judge:")
	p("  calls: %d", j.Calls)
	p("  latency p50: %s, p95: %s", latency(j.Percentile(0.50)), latency(j.Percentile(0.95)))
	p("  shadow allows: %d (%s of requests)", j.ShadowAllows, rate(rep.ShadowAllowRate()))
	agree, ok := j.AgreementRate()
	p("  shadow agreement: %s (user allowed %d, user denied %d of the settled shadow allows)", rate(agree, ok), j.AgreedAllows, j.DisagreedAllows)

	p("")
	p("Fallthrough by reason:")
	printCounts(w, rep.Reasons)
	p("")
	p("By permission mode:")
	printCounts(w, rep.ByPermissionMode)
	p("")
	p("By key:")
	if len(rep.Keys) == 0 {
		fmt.Fprintln(w, "  (none)")
		return
	}
	rows := [][]string{{"KEY", "REQUESTS", "ALLOW", "FALLTHROUGH", "USER ALLOWED", "USER DENIED", "UNKNOWN", "PENDING"}}
	for _, k := range rep.Keys {
		rows = append(rows, []string{printable(k.Key), strconv.Itoa(k.Requests), strconv.Itoa(k.Allow), strconv.Itoa(k.Fallthrough), strconv.Itoa(k.UserAllowed), strconv.Itoa(k.UserDenied), strconv.Itoa(k.Unknown), strconv.Itoa(k.Pending)})
	}
	printTable(w, rows)
}

// printTable prints rows indented by two spaces with two spaces between
// columns: the first column, a name, left-aligned and the others, counts,
// right-aligned.
func printTable(w io.Writer, rows [][]string) {
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, cell := range r {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	for _, r := range rows {
		var b strings.Builder
		b.WriteString("  ")
		for i, cell := range r {
			pad := strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell))
			if i == 0 {
				b.WriteString(cell + pad)
			} else {
				b.WriteString("  " + pad + cell)
			}
		}
		fmt.Fprintln(w, b.String())
	}
}

func rate(r float64, ok bool) string {
	if !ok {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", r*100)
}

func latency(ms int64, ok bool) string {
	if !ok {
		return "-"
	}
	return fmt.Sprintf("%d ms", ms)
}

// printCounts prints name/count pairs, largest first.
func printCounts(w io.Writer, m map[string]int) {
	if len(m) == 0 {
		fmt.Fprintln(w, "  (none)")
		return
	}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if m[names[i]] != m[names[j]] {
			return m[names[i]] > m[names[j]]
		}
		return names[i] < names[j]
	})
	rows := make([][]string, 0, len(names))
	for _, n := range names {
		rows = append(rows, []string{printable(n), strconv.Itoa(m[n])})
	}
	printTable(w, rows)
}
