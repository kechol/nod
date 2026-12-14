package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func runCLI(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, strings.NewReader(stdin), &out, &errOut)
	return out.String(), errOut.String(), code
}

func TestVersion(t *testing.T) {
	out, _, code := runCLI(t, "", "version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.HasPrefix(out, "nod ") || strings.TrimSpace(out) == "nod" {
		t.Fatalf("stdout = %q, want \"nod <version>\"", out)
	}
}

func TestVersionRejectsArguments(t *testing.T) {
	_, _, code := runCLI(t, "", "version", "extra")
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
}

func TestUnknownCommand(t *testing.T) {
	out, errOut, code := runCLI(t, "", "no-such-command")
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty", out)
	}
	if !strings.Contains(errOut, "Usage: nod") {
		t.Fatalf("stderr = %q, want usage", errOut)
	}
}

func TestNoArguments(t *testing.T) {
	_, errOut, code := runCLI(t, "")
	if code == 0 || !strings.Contains(errOut, "Usage: nod") {
		t.Fatalf("code = %d, stderr = %q; want non-zero and usage", code, errOut)
	}
}

func TestHelp(t *testing.T) {
	out, _, code := runCLI(t, "", "help")
	if code != 0 || !strings.Contains(out, "version") {
		t.Fatalf("code = %d, stdout = %q; want 0 and the command list", code, out)
	}
}

func TestEveryCommandAnswersHelpOnStdout(t *testing.T) {
	isolateHome(t)
	for _, c := range commands() {
		if c.name == "hook" {
			continue
		}
		for _, flag := range []string{"-h", "--help"} {
			out, errOut, code := runCLI(t, "", c.name, flag)
			if code != 0 || errOut != "" || !strings.HasPrefix(out, c.summary+"\n") || !strings.Contains(out, "Usage: nod "+c.name) {
				t.Errorf("nod %s %s: code = %d, stderr = %q, stdout = %q", c.name, flag, code, errOut, out)
			}
		}
	}
	if out, _, code := runCLI(t, "", "card", "edit", "--help"); code != 0 || !strings.Contains(out, "Usage: nod card edit") {
		t.Errorf("nod card edit --help: code = %d, stdout = %q", code, out)
	}
}

func TestHelpListsOptionsWithTheirValues(t *testing.T) {
	isolateHome(t)
	out, _, code := runCLI(t, "", "log", "--help")
	for _, want := range []string{"Usage: nod log [--agent AGENT] [--key KEY] [--decision DECISION] [-n N]", "\n  --agent AGENT  ", "claude or codex (default claude)", "\n  --decision DECISION  ", "\n  --key KEY  ", "\n  -n N  ", "(default 20)"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("code = %d, stdout lacks %q:\n%s", code, want, out)
		}
	}
}

func TestHelpCommandAnswersForACommand(t *testing.T) {
	dataDir := isolateHome(t)
	viaHelp, _, code := runCLI(t, "", "help", "log")
	viaFlag, _, _ := runCLI(t, "", "log", "--help")
	if code != 0 || viaHelp != viaFlag {
		t.Errorf("nod help log: code = %d, stdout = %q, want %q", code, viaHelp, viaFlag)
	}
	out, _, code := runCLI(t, `{"hook_event_name":"Stop"}`, "help", "hook")
	if code != 0 || !strings.Contains(out, "Usage: nod hook [--agent AGENT]") || !strings.Contains(out, "\n  --agent AGENT  ") {
		t.Errorf("nod help hook: code = %d, stdout = %q", code, out)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Errorf("nod help hook ran the hook: stat data directory: %v", err)
	}
	if _, errOut, code := runCLI(t, "", "help", "nope"); code != 2 || !strings.Contains(errOut, `unknown command "nope"`) {
		t.Errorf("nod help nope: code = %d, stderr = %q", code, errOut)
	}
}

func TestVersionFlagsPrintTheVersion(t *testing.T) {
	want, _, _ := runCLI(t, "", "version")
	for _, flag := range []string{"--version", "-v"} {
		if out, _, code := runCLI(t, "", flag); code != 0 || out != want {
			t.Errorf("nod %s: code = %d, stdout = %q, want %q", flag, code, out, want)
		}
	}
}

func TestWrongArgumentsNameTheProblem(t *testing.T) {
	isolateHome(t)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"log", "-n", "abc"}, `nod: invalid value "abc" for flag -n`},
		{[]string{"log", "-n", "0"}, "nod: -n must be at least 1"},
		{[]string{"stats", "--since", "3x"}, "(want a window such as 12h, 7d or 2w, or a date such as 2026-11-01)"},
		{[]string{"explain", "a", "b"}, "nod: give the command as one argument, in quotes"},
		{[]string{"gc", "--bogus"}, "nod: flag provided but not defined: -bogus"},
		{[]string{"log", "--agent", "gemini"}, `nod: unknown agent "gemini" (want claude or codex)`},
		{[]string{"card", "edit", "--agent", "gemini", "git push"}, `nod: unknown agent "gemini" (want claude or codex)`},
		{[]string{"init", "--agent", "Codex"}, `nod: unknown agent "Codex" (want claude or codex)`},
	}
	for _, c := range cases {
		out, errOut, code := runCLI(t, "", c.args...)
		usage := "Usage: nod " + c.args[0]
		hint := `Run "nod ` + c.args[0] + ` --help" for more.`
		if code != 2 || out != "" || !strings.HasPrefix(errOut, "nod: ") || !strings.Contains(errOut, c.want) || !strings.Contains(errOut, usage) || !strings.Contains(errOut, hint) {
			t.Errorf("nod %v: code = %d, stdout = %q, stderr = %q", c.args, code, out, errOut)
		}
	}
}
