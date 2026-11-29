package main

import (
	"strconv"
	"strings"
	"unicode"
)

// printable escapes control characters (including tab and newline) so that
// text recorded from agent commands cannot move the cursor, recolor the
// terminal or forge extra rows.
func printable(s string) string {
	if !strings.ContainsFunc(s, unicode.IsControl) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
