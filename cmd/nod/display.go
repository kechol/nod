package main

import (
	"fmt"
	"io"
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

func unprintable(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
}

// warnChanges reports cards and config.yaml that nod did not write as they
// are now (spec §10.2, layer 3).
func warnChanges(dir *store.Dir, stderr io.Writer) {
	changes, err := dir.Changes()
	if err != nil {
		fmt.Fprintf(stderr, "nod: cannot check for changes made outside nod: %v\n", err)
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
			next = ", then run nod init in a terminal to record it"
		}
		fmt.Fprintf(stderr, "nod: warning: %s %s; check that the change is yours%s\n", printable(c.Path), what, next)
	}
	// A removed file is reported once to a person at a terminal; output an
	// agent reads does not use the warning up.
	if isTerminal(stderr) {
		if err := dir.ForgetRemoved(removed); err != nil {
			fmt.Fprintf(stderr, "nod: %v\n", err)
		}
	}
}

// isTerminal reports whether f is a terminal, where a person reads or
// answers; /dev/null, which is also a character device, is not. A variable,
// so that tests can stand in for a person.
var isTerminal = func(f any) bool {
	file, ok := f.(*os.File)
	if !ok {
		return false
	}
	fi, err := file.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(fi, null)
}
