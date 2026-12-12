package backend_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kechol/nod/internal/backend"
	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/judge"
	"github.com/kechol/nod/internal/shell"
)

// fakeClaude puts a claude script first on PATH. It writes each argument,
// its stdin, its working directory and the variables nod must remove into
// out, then prints stdout and stderr and exits with code. The script uses
// shell builtins and programs by absolute path only, so PATH may hold nothing
// else.
func fakeClaude(t *testing.T, stdout, stderr string, code int, sleep bool) (out string) {
	t.Helper()
	bin := t.TempDir()
	out = t.TempDir()
	var s strings.Builder
	fmt.Fprintf(&s, "#!/bin/sh\nd='%s'\n", out)
	s.WriteString("i=0\nfor a in \"$@\"; do printf '%s' \"$a\" > \"$d/arg$i\"; i=$((i+1)); done\n")
	s.WriteString("/bin/cat > \"$d/stdin\"\n")
	s.WriteString("pwd > \"$d/cwd\"\n")
	for _, v := range []string{"ANTHROPIC_API_KEY", "NOD_ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDECODE", "KEEP"} {
		fmt.Fprintf(&s, "printf '%s=%%s\\n' \"${%s-unset}\" >> \"$d/env\"\n", v, v)
	}
	if sleep {
		s.WriteString("/bin/sleep 5\n")
	}
	fmt.Fprintf(&s, "printf '%%s' '%s'\nprintf '%%s' '%s' >&2\nexit %d\n", stdout, stderr, code)
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(s.String()), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TMPDIR", t.TempDir())
	return out
}

func readArgs(t *testing.T, out string) []string {
	t.Helper()
	var args []string
	for i := 0; ; i++ {
		b, err := os.ReadFile(filepath.Join(out, fmt.Sprintf("arg%d", i)))
		if errors.Is(err, os.ErrNotExist) {
			return args
		}
		if err != nil {
			t.Fatal(err)
		}
		args = append(args, string(b))
	}
}

const okOutput = `{"type":"result","subtype":"success","is_error":false,"result":"","structured_output":{"units":[{"index":0,"decision":"allow","matched_allow":1,"reason":"work branch"}]}}`

var childEnviron = []string{"ANTHROPIC_API_KEY=k1", "NOD_ANTHROPIC_API_KEY=k2", "ANTHROPIC_BASE_URL=http://127.0.0.1:1", "CLAUDECODE=1", "KEEP=yes"}

func TestCLICallerRunsClaudeP(t *testing.T) {
	out := fakeClaude(t, okOutput, "", 0, false)
	c, err := backend.NewCLICaller("claude-haiku-5-5", 5*time.Second, judge.JudgeTool(), childEnviron)
	if err != nil {
		t.Fatal(err)
	}
	p := backend.Prompt{System: judge.SystemPrompt, User: "judge.Judge every unit of this call.\n\n<data>\n{}\n</data>"}
	raw, err := c.Call(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	var got judge.Output
	if err := json.Unmarshal(raw, &got); err != nil || len(got.Units) != 1 || got.Units[0].Decision != judge.DecisionAllow {
		t.Fatalf("output = %s (%v)", raw, err)
	}

	args := readArgs(t, out)
	if len(args) != 23 || args[0] != "-p" || args[1] != "--system-prompt" {
		t.Fatalf("args = %q", args)
	}
	if stdin, err := os.ReadFile(filepath.Join(out, "stdin")); err != nil || string(stdin) != p.User {
		t.Fatalf("stdin = %q (%v)", stdin, err)
	}
	system := args[2]
	if !strings.Contains(system, "Answer only with the structured output, with exactly one entry per unit") || strings.Contains(system, "report_decisions") {
		t.Fatalf("system prompt = %q", system)
	}
	want := []string{"--model", "claude-haiku-5-5", "--output-format", "json", "--json-schema", "", "--safe-mode", "--setting-sources", "project", "--tools", "", "--strict-mcp-config", "--disallowedTools", "mcp__*", "--disable-slash-commands", "--no-session-persistence", "--permission-prompts", "none", "--settings", `{"disableAllHooks":true}`}
	for i, w := range want {
		if i == 5 {
			continue
		}
		if args[3+i] != w {
			t.Fatalf("arg %d = %q, want %q (args %q)", 3+i, args[3+i], w, args)
		}
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(args[8]), &schema); err != nil {
		t.Fatalf("schema %q: %v", args[8], err)
	}
	if schema["type"] != "object" || schema["additionalProperties"] != false {
		t.Fatalf("schema = %v", schema)
	}
	if props, _ := schema["properties"].(map[string]any); props["units"] == nil {
		t.Fatalf("schema = %v", schema)
	}

	env, err := os.ReadFile(filepath.Join(out, "env"))
	if err != nil {
		t.Fatal(err)
	}
	wantEnv := "ANTHROPIC_API_KEY=unset\nNOD_ANTHROPIC_API_KEY=unset\nANTHROPIC_BASE_URL=unset\nCLAUDECODE=unset\nKEEP=yes\n"
	if string(env) != wantEnv {
		t.Fatalf("child environment:\n%s", env)
	}

	cwd, err := os.ReadFile(filepath.Join(out, "cwd"))
	if err != nil {
		t.Fatal(err)
	}
	dir := strings.TrimSpace(string(cwd))
	if !strings.HasPrefix(filepath.Base(dir), "nod-claude-") {
		t.Fatalf("working directory = %q", dir)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("working directory %q left behind: %v", dir, err)
	}
}

func TestCLICallerFailures(t *testing.T) {
	cases := []struct {
		name, stdout, stderr string
		code                 int
		sleep                bool
		want                 string
	}{
		{"exit status with stderr", "", "boom", 1, false, "boom"},
		{"exit status with result", `{"is_error":true,"result":"Not logged in"}`, "", 1, false, "Not logged in"},
		{"is_error", `{"is_error":true,"result":"usage limit reached"}`, "", 0, false, "usage limit reached"},
		{"no structured output", `{"is_error":false,"result":"plain text"}`, "", 0, false, "no structured output"},
		{"null structured output", `{"is_error":false,"structured_output":null}`, "", 0, false, "no structured output"},
		{"not JSON", "hello", "", 0, false, "decode output"},
		{"timeout", okOutput, "", 0, true, "did not answer within"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeClaude(t, tc.stdout, tc.stderr, tc.code, tc.sleep)
			timeout := 5 * time.Second
			if tc.sleep {
				timeout = 300 * time.Millisecond
			}
			c, err := backend.NewCLICaller("m", timeout, judge.JudgeTool(), nil)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			raw, err := c.Call(context.Background(), backend.Prompt{System: judge.SystemPrompt, User: "u"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("output %s, error %v; want an error with %q", raw, err, tc.want)
			}
			if d := time.Since(start); tc.sleep && d > 3*time.Second {
				t.Fatalf("took %s", d)
			}
		})
	}
}

func TestNewCLICallerWithoutClaude(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := backend.NewCLICaller("m", time.Second, judge.JudgeTool(), nil); !errors.Is(err, backend.ErrNoClaude) {
		t.Fatalf("error = %v, want backend.ErrNoClaude", err)
	}
}

func TestJudgeThroughCLICaller(t *testing.T) {
	fakeClaude(t, okOutput, "", 0, false)
	c, err := backend.NewCLICaller("m", 5*time.Second, judge.JudgeTool(), nil)
	if err != nil {
		t.Fatal(err)
	}
	in := judge.Input{ToolName: "Bash", Command: "git push origin feat", Units: []judge.UnitInput{{Unit: shell.Unit{Key: "git push"}, Card: &card.Card{Key: "git push", Allow: []string{"Push a work branch"}}}}}
	res, err := (&judge.Judge{Caller: c}).Decide(context.Background(), in)
	if err != nil || !res.Allowed {
		t.Fatalf("result = %+v, error %v", res, err)
	}
}

func TestCLICallerTakesALargePrompt(t *testing.T) {
	out := fakeClaude(t, okOutput, "", 0, false)
	c, err := backend.NewCLICaller("claude-haiku-5-5", 5*time.Second, judge.JudgeTool(), childEnviron)
	if err != nil {
		t.Fatal(err)
	}
	user := strings.Repeat("x", 2<<20)
	if _, err := c.Call(context.Background(), backend.Prompt{System: judge.SystemPrompt, User: user}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(out, "stdin")); err != nil || fi.Size() != int64(len(user)) {
		t.Fatalf("stdin: %v %v", fi, err)
	}
}
