package main

import (
	"strings"
	"testing"
	"time"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

func useUTC(t *testing.T) {
	t.Helper()
	old := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = old })
}

func appendEvents(t *testing.T, dataDir string, evs ...any) {
	t.Helper()
	d, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if err := d.AppendEvent(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), ev); err != nil {
			t.Fatal(err)
		}
	}
}

func testRequest(id, ts, decision, reason string, keys ...string) *store.Request {
	r := &store.Request{Type: store.TypeRequest, ID: id, TS: ts, SessionID: "s1", ToolName: "Bash", Decision: decision, Reason: reason, Mode: "record"}
	for _, k := range keys {
		r.Units = append(r.Units, shell.Unit{Key: k})
	}
	return r
}

func testOutcome(id, requestID, outcome string, reason *string) *store.Outcome {
	return &store.Outcome{Type: store.TypeOutcome, ID: id, RequestID: requestID, TS: "2026-11-30T10:00:00.000Z", Outcome: outcome, Source: "post_tool_use", DenyReason: reason}
}

func logFixture(t *testing.T) {
	t.Helper()
	dataDir := isolateHome(t)
	denyReason := "use a new branch"
	appendEvents(t, dataDir,
		testRequest("R1", "2026-11-30T09:00:00.000Z", "fallthrough", "no_card:git push", "git push"),
		testRequest("R2", "2026-11-30T09:01:00.000Z", "fallthrough", "record", "make"),
		testOutcome("O1", "R1", "user_allowed", nil),
		testRequest("R3", "2026-11-30T09:02:00.000Z", "allow", "judge_allow", "git push", "make"),
		testRequest("R4", "2026-11-30T09:03:00.000Z", "fallthrough", "hard:no-npm-publish", "npm"),
		&store.Request{Type: store.TypeRequest, ID: "R5", TS: "2026-11-30T09:04:00.000Z", ToolName: "WebFetch", Decision: "fallthrough", Reason: "record"},
		testOutcome("O2", "R4", "user_denied", &denyReason),
	)
}

func logRows(t *testing.T, args ...string) []string {
	t.Helper()
	out, errOut, code := runCLI(t, "", append([]string{"log"}, args...)...)
	if code != 0 || errOut != "" {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if !strings.HasPrefix(lines[0], "TIME") {
		t.Fatalf("no header: %q", out)
	}
	return lines[1:]
}

func TestLogListsRequestsWithOutcomes(t *testing.T) {
	useUTC(t)
	logFixture(t)
	rows := logRows(t)
	if len(rows) != 5 {
		t.Fatalf("rows = %q", rows)
	}
	want := [][]string{
		{"2026-11-30 09:00:00", "R1", "git push", "fallthrough", "no_card:git push", "user_allowed"},
		{"2026-11-30 09:01:00", "R2", "make", "fallthrough", "record", "(pending)"},
		{"2026-11-30 09:02:00", "R3", "git push, make", "allow", "judge_allow", "(pending)"},
		{"2026-11-30 09:03:00", "R4", "npm", "fallthrough", "hard:no-npm-publish", "user_denied: use a new branch"},
		{"2026-11-30 09:04:00", "R5", "WebFetch", "fallthrough", "record", "(pending)"},
	}
	for i, cols := range want {
		for _, c := range cols {
			if !strings.Contains(rows[i], c) {
				t.Errorf("row %d = %q, missing %q", i, rows[i], c)
			}
		}
	}
}

func TestLogLimitKeepsNewest(t *testing.T) {
	useUTC(t)
	logFixture(t)
	rows := logRows(t, "-n", "2")
	if len(rows) != 2 || !strings.Contains(rows[0], "R4") || !strings.Contains(rows[1], "R5") {
		t.Fatalf("rows = %q", rows)
	}
}

func TestLogFilters(t *testing.T) {
	useUTC(t)
	logFixture(t)
	ids := func(rows []string) string {
		var got []string
		for _, r := range rows {
			got = append(got, strings.Fields(r)[2])
		}
		return strings.Join(got, ",")
	}
	if got := ids(logRows(t, "--key", "git push")); got != "R1,R3" {
		t.Errorf("--key git push: %s", got)
	}
	if got := ids(logRows(t, "--decision", "fallthrough")); got != "R1,R2,R4,R5" {
		t.Errorf("--decision fallthrough: %s", got)
	}
	if got := ids(logRows(t, "--key", "make", "--decision", "allow")); got != "R3" {
		t.Errorf("--key make --decision allow: %s", got)
	}
	if rows := logRows(t, "--key", "kubectl"); len(rows) != 0 {
		t.Errorf("--key kubectl: %q", rows)
	}
}

func TestLogBadArguments(t *testing.T) {
	isolateHome(t)
	for _, args := range [][]string{{"-n", "0"}, {"--decision", "maybe"}, {"extra"}, {"--nope"}} {
		if _, _, code := runCLI(t, "", append([]string{"log"}, args...)...); code == 0 {
			t.Errorf("nod log %v exited 0", args)
		}
	}
}

func TestLogSkipsBrokenLines(t *testing.T) {
	useUTC(t)
	dataDir := isolateHome(t)
	appendEvents(t, dataDir, testRequest("R1", "2026-11-30T09:00:00.000Z", "fallthrough", "record", "ls"), map[string]string{"type": "mystery"})
	out, errOut, code := runCLI(t, "", "log")
	if code != 0 || !strings.Contains(out, "R1") || !strings.Contains(errOut, "skipped 1") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
}

func TestLogEmpty(t *testing.T) {
	isolateHome(t)
	if rows := logRows(t); len(rows) != 0 {
		t.Fatalf("rows = %q", rows)
	}
}

func TestLogEscapesControlCharacters(t *testing.T) {
	useUTC(t)
	dataDir := isolateHome(t)
	reason := "no\x1b[2J\nR9 forged\trow"
	appendEvents(t, dataDir,
		testRequest("R1", "2026-11-30T09:00:00.000Z", "fallthrough", "record", "evil\x1b]0;title\x07"),
		testOutcome("O1", "R1", "user_denied", &reason),
	)
	rows := logRows(t)
	if len(rows) != 1 {
		t.Fatalf("rows = %q", rows)
	}
	if strings.ContainsFunc(rows[0], func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		t.Fatalf("row contains control characters: %q", rows[0])
	}
	for _, want := range []string{`evil\x1b]0;title\a`, `no\x1b[2J\nR9 forged\trow`} {
		if !strings.Contains(rows[0], want) {
			t.Errorf("row %q lacks %q", rows[0], want)
		}
	}
}

func TestPrintable(t *testing.T) {
	cases := map[string]string{"git push": "git push", "a\tb": `a\tb`, "\u0085x": `\u0085x`, "日本語": "日本語",
		"echo a\u202eb": `echo a\u202eb`, "rm\u200b -rf": `rm\u200b -rf`, "a\u2066b\u2069": `a\u2066b\u2069`}
	for in, want := range cases {
		if got := printable(in); got != want {
			t.Errorf("printable(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrintableLinesIndentsLaterLines(t *testing.T) {
	cases := map[string]string{"one line": "one line", "errors:\n  line 1: bad": "errors:\n    line 1: bad",
		"x\nnod: forged": "x\n  nod: forged", "a\tb\x1b[2J\r\nc\u202e": "a\\tb\\x1b[2J\\r\n  c\\u202e"}
	for in, want := range cases {
		if got := printableLines(in); got != want {
			t.Errorf("printableLines(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogRejectsDenyDecision(t *testing.T) {
	isolateHome(t)
	_, errOut, code := runCLI(t, "", "log", "--decision", "deny")
	if code != 2 || !strings.Contains(errOut, `unknown decision "deny"`) {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
}
