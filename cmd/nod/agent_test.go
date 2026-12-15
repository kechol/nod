package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/store"
)

// codexDataDir is where Codex's data directory is under the test's HOME.
func codexDataDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(os.Getenv("HOME"), ".agents", "nod")
}

func TestInitForCodexSetsUpItsOwnDataDirectory(t *testing.T) {
	claudeDir := isolateHome(t)
	out, errOut, code := runCLI(t, "", "init", "--agent", "codex")
	if code != 0 || !strings.Contains(errOut, "Give the prompt below to Codex") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if out != setupPrompt(store.AgentCodex)+"\n" {
		t.Fatalf("stdout is not the setup prompt alone:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(codexDataDir(t), "config.yaml")); err != nil {
		t.Fatalf("config.yaml for Codex: %v", err)
	}
	if _, err := os.Stat(claudeDir); !os.IsNotExist(err) {
		t.Fatalf("nod init --agent codex touched Claude Code's data directory: %v", err)
	}
	for _, want := range []string{"~/.codex/hooks.json", `"command": "nod hook --agent codex"`, `"PermissionRequest"`, `"matcher": "Bash|apply_patch|mcp__.*"`, "trust the new hooks in /hooks"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"settings.json", "permissions", "PostToolUseFailure"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("stdout has %q:\n%s", unwanted, out)
		}
	}
}

func TestEveryCommandWorksOnTheDataDirectoryOfItsAgent(t *testing.T) {
	claudeDir := isolateHome(t)
	if _, errOut, code := runCLI(t, "", "init", "--agent", "codex"); code != 0 {
		t.Fatalf("nod init --agent codex: code = %d, stderr = %q", code, errOut)
	}
	in := `{"session_id":"s1","cwd":"/w","permission_mode":"default","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"git push"}}`
	if out, errOut, code := runCLI(t, in, "hook", "--agent", "codex"); code != 0 || out != "" || errOut != "" {
		t.Fatalf("nod hook --agent codex: code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if out, errOut, code := runCLI(t, "", "log", "--agent", "codex"); code != 0 || errOut != "" || !strings.Contains(out, "git push") {
		t.Errorf("nod log --agent codex: code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if out, errOut, code := runCLI(t, "", "stats", "--agent", "codex"); code != 0 || errOut != "" || !strings.Contains(out, "git push") {
		t.Errorf("nod stats --agent codex: code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if _, errOut, code := runCLI(t, "", "gc", "--agent", "codex"); code != 0 || errOut != "" {
		t.Errorf("nod gc --agent codex: code = %d, stderr = %q", code, errOut)
	}
	if out, errOut, code := runCLI(t, "", "review", "--agent", "codex", "--no-learn"); code != 0 || errOut != "" {
		t.Errorf("nod review --agent codex: code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if out, _, code := runCLI(t, "", "explain", "--agent", "codex", "--cwd", "/w", "git push"); code != 0 || !strings.Contains(out, "no card") {
		t.Errorf("nod explain --agent codex: code = %d, stdout = %q", code, out)
	}
	fakeEditor(t, validGitPush)
	if _, errOut, code := runCLI(t, "", "card", "edit", "--agent", "codex", "git push"); code != 0 {
		t.Fatalf("nod card edit --agent codex: code = %d, stderr = %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(codexDataDir(t), "cards", "git-push.yaml")); err != nil {
		t.Errorf("card for Codex: %v", err)
	}
	if _, err := os.Stat(claudeDir); !os.IsNotExist(err) {
		t.Errorf("a command for Codex touched Claude Code's data directory: %v", err)
	}
	// Claude Code, the default, sees none of it.
	if out, errOut, code := runCLI(t, "", "log"); code != 0 || !strings.Contains(out, "No requests recorded.") || !strings.Contains(errOut, "run nod init to set up nod") {
		t.Errorf("nod log: code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
}

func TestCodexWarningsPointToInitForCodex(t *testing.T) {
	isolateHome(t)
	_, errOut, code := runCLI(t, "", "log", "--agent", "codex")
	if want := filepath.Join(codexDataDir(t), "config.yaml") + " does not exist; run nod init --agent codex to set up nod"; code != 0 || !strings.Contains(errOut, want) {
		t.Errorf("code = %d, stderr = %q, want %q", code, errOut, want)
	}
}

func TestHookWithWrongArgumentsExitsZeroWithoutADataDirectory(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"unknown agent", []string{"hook", "--agent", "gemini"}, `nod: unknown agent "gemini" (want claude or codex)`},
		{"extra argument", []string{"hook", "x"}, `nod: nod hook takes no arguments but --agent, got ["x"]`},
		{"unknown flag", []string{"hook", "--bogus"}, "nod: flag provided but not defined: -bogus"},
		{"help", []string{"hook", "--help"}, "nod: flag: help requested"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			claudeDir := isolateHome(t)
			out, errOut, code := runCLI(t, `{"hook_event_name":"Stop","session_id":"s1"}`, c.args...)
			if code != 0 || out != "" || !strings.Contains(errOut, c.want) {
				t.Errorf("code = %d, stdout = %q, stderr = %q, want %q", code, out, errOut, c.want)
			}
			for _, d := range []string{claudeDir, codexDataDir(t)} {
				if _, err := os.Stat(d); !os.IsNotExist(err) {
					t.Errorf("%s exists: %v", d, err)
				}
			}
		})
	}
}
