package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/kechol/nod/internal/store"
)

// printable escapes control characters (including tab and newline) and
// format characters so that text recorded from agent commands cannot move the
// cursor, recolor the terminal, forge extra rows, or reorder or hide what is
// shown with bidirectional and zero-width characters.
func printable(s string) string {
	if !strings.ContainsFunc(s, unprintable) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if unprintable(r) {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// printableLines is printable for an error message: it keeps line breaks,
// which errors such as YAML's use to list problems, and indents each line after
// the first so that none can pass for a line nod wrote.
func printableLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = printable(l)
	}
	return strings.Join(lines, "\n  ")
}

func unprintable(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
}

// initCommand is how the user runs nod init for agent.
func initCommand(agent string) string {
	if agent == store.AgentClaude {
		return "nod init"
	}
	return "nod init --agent " + agent
}

// warnNotSetUp points to nod init when config.yaml does not exist, which
// usually means nod init never ran for agent.
func warnNotSetUp(dir *store.Dir, agent string, stderr io.Writer) {
	path := dir.Path("config.yaml")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(stderr, "nod: %s does not exist; run %s to set up nod\n", printable(path), initCommand(agent))
	}
}

// warnChanges reports cards and config.yaml that nod did not write as they
// are now (spec §10.2, layer 3).
func warnChanges(dir *store.Dir, agent string, stderr io.Writer) {
	changes, err := dir.Changes()
	if err != nil {
		fmt.Fprintf(stderr, "nod: cannot check for changes made outside nod: %s\n", printableLines(err.Error()))
		return
	}
	var removed []string
	for _, c := range changes {
		var what string
		switch c.Kind {
		case "added":
			what = "was not written by nod"
		case "removed":
			what = "was removed outside nod"
			removed = append(removed, c.Path)
		default:
			what = "was changed outside nod"
		}
		next := ""
		if c.Path == "config.yaml" {
			next = ", then run " + initCommand(agent) + " in a terminal to record it"
		}
		fmt.Fprintf(stderr, "nod: warning: %s %s; check that the change is yours%s\n", printable(c.Path), what, next)
	}
	// A removed file is reported once to a person at a terminal; output an
	// agent reads does not use the warning up.
	if isTerminal(stderr) {
		if err := dir.ForgetRemoved(removed); err != nil {
			fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		}
	}
}
