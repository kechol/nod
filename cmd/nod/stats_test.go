package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

func bashRequest(id, ts, command, reason string, keys ...string) *store.Request {
	ti, _ := json.Marshal(map[string]string{"command": command})
	r := &store.Request{Type: "request", ID: id, TS: ts, SessionID: "s", PermissionMode: "default", ToolName: "Bash", ToolInput: ti, Cwd: "/w", Decision: "fallthrough", Reason: reason, Mode: "record"}
	for _, k := range keys {
		r.Units = append(r.Units, shell.Unit{Key: k})
	}
	return r
}

func TestStatsOutput(t *testing.T) {
	useUTC(t)
	dataDir := isolateHome(t)
	initNod(t)
	appendEvents(t, dataDir,
		bashRequest("R1", "2026-11-20T10:00:00.000Z", "git push origin feat", "record", "git"),
		bashRequest("R2", "2026-11-29T10:00:00.000Z", "git push origin x", "no_card:git push", "git push"),
		bashRequest("R3", "2026-11-29T11:00:00.000Z", "sudo ls", "hard:privilege", "sudo"),
		testOutcome("O1", "R1", "user_allowed", nil),
		testOutcome("O2", "R3", "user_denied", nil),
	)
	old := statsNow
	statsNow = func() time.Time { return time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { statsNow = old })

	out, errOut, code := runCLI(t, "", "stats")
	if code != 0 || errOut != "" {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	for _, want := range []string{
		"Requests: 3 (all time)",
		"Decisions: allow 0, fallthrough 3",
		"Outcomes: user allowed 1, user denied 1, unknown 0, pending 1",
		"  hard:privilege  1",
		"  default  3",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	row := func(out, key string) []string {
		for _, line := range strings.Split(out, "\n") {
			f := strings.Fields(line)
			if len(f) > 0 && strings.HasPrefix(strings.TrimSpace(line), key+" ") && len(f) >= 8 {
				return f[len(f)-7:]
			}
		}
		return nil
	}
	if got := strings.Join(row(out, "git push"), " "); got != "2 0 2 1 0 0 1" {
		t.Errorf("git push row = %q\n%s", got, out)
	}
	var header, gitPush string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "  KEY "):
			header = line
		case strings.HasPrefix(line, "  git push "):
			gitPush = line
		}
	}
	for _, label := range []string{"REQUESTS", "ALLOW", "FALLTHROUGH", "USER ALLOWED", "USER DENIED", "UNKNOWN", "PENDING"} {
		end := strings.Index(header, label) + len(label)
		if end > len(gitPush) || gitPush[end-1] < '0' || gitPush[end-1] > '9' || end < len(gitPush) && gitPush[end] != ' ' {
			t.Errorf("the count under %s is not right-aligned:\n%s\n%s", label, header, gitPush)
		}
	}

	out, _, code = runCLI(t, "", "stats", "--since", "7d")
	if code != 0 || !strings.Contains(out, "Requests: 2 (since 2026-11-23 00:00)") {
		t.Fatalf("--since 7d:\n%s", out)
	}
	if got := strings.Join(row(out, "git push"), " "); got != "1 0 1 0 0 0 1" {
		t.Errorf("git push row since 7d = %q", got)
	}
}

func TestStatsBadArguments(t *testing.T) {
	isolateHome(t)
	for _, args := range [][]string{{"stats", "--since", "soon"}, {"stats", "x"}} {
		if _, _, code := runCLI(t, "", args...); code == 0 {
			t.Errorf("%v exited 0", args)
		}
	}
}

func TestStatsEmpty(t *testing.T) {
	isolateHome(t)
	out, _, code := runCLI(t, "", "stats")
	if code != 0 || !strings.Contains(out, "Requests: 0") || !strings.HasSuffix(out, "By key:\n  (none)\n") {
		t.Fatalf("code = %d\n%s", code, out)
	}
}

func TestStatsJudgeLines(t *testing.T) {
	dataDir := isolateHome(t)
	r1 := bashRequest("R1", "2026-11-29T10:00:00.000Z", "git push", "shadow_allow", "git push")
	r1.Judge = &store.JudgeRecord{Model: "m", LatencyMS: 120}
	r2 := bashRequest("R2", "2026-11-29T10:01:00.000Z", "git push", "judge_allow", "git push")
	r2.Decision = "allow"
	r2.Judge = &store.JudgeRecord{Model: "m", LatencyMS: 80}
	r3 := bashRequest("R3", "2026-11-29T10:02:00.000Z", "git push", "shadow_allow", "git push")
	r3.Judge = &store.JudgeRecord{Model: "m", LatencyMS: 300}
	r4 := bashRequest("R4", "2026-11-29T10:03:00.000Z", "make", "no_card:make", "make")
	appendEvents(t, dataDir, r1, r2, r3, r4,
		testOutcome("O1", "R1", "user_allowed", nil), testOutcome("O3", "R3", "user_denied", nil))
	out, _, code := runCLI(t, "", "stats")
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	for _, want := range []string{
		"Automation rate: 25.0% (automatic allows / requests)",
		"  calls: 3",
		"  latency p50: 120 ms, p95: 300 ms",
		"  shadow allows: 2 (50.0% of requests)",
		"  shadow agreement: 50.0% (user allowed 1, user denied 1 of the settled shadow allows)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestStatsEscapesConfigErrors(t *testing.T) {
	dataDir := isolateHome(t)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.yaml"), []byte("\u202emode: record\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := runCLI(t, "", "stats")
	if code != 0 || strings.Contains(errOut, "\u202e") || !strings.Contains(errOut, `\u202emode`) {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
}

func TestStatsPrintsAMultiLineConfigErrorOnIndentedLines(t *testing.T) {
	dataDir := isolateHome(t)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.yaml"), []byte("mode: {a: 1}\njudge: [1]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := runCLI(t, "", "stats")
	if code != 0 || !strings.Contains(errOut, "unmarshal errors:\n    line 1: ") || !strings.Contains(errOut, "\n    line 2: ") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
}
