package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/store"
)

// snippetJSON extracts the JSON block that starts at a line "{" and ends at the
// next line "}".
func snippetJSON(t *testing.T, out string) string {
	t.Helper()
	lines := strings.Split(out, "\n")
	start, end := -1, -1
	for i, l := range lines {
		if l == "{" && start < 0 {
			start = i
		}
		if l == "}" && start >= 0 {
			end = i
			break
		}
	}
	if start < 0 || end < 0 {
		t.Fatalf("no JSON block in output:\n%s", out)
	}
	return strings.Join(lines[start:end+1], "\n")
}

func TestInitPrintsParsableSnippet(t *testing.T) {
	isolateHome(t)
	out, errOut, code := runCLI(t, "", "init")
	if code != 0 || !strings.Contains(errOut, "Created") || !strings.Contains(errOut, "Give the prompt below to Claude Code") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	// stdout is the setup prompt alone, so that piping it copies it whole.
	if out != setupPrompt(store.AgentClaude)+"\n" {
		t.Fatalf("stdout is not the setup prompt alone:\n%s", out)
	}
	for _, want := range []string{"~/.claude/settings.json", "keeping every existing setting", "show me the diff"} {
		if !strings.Contains(out, want) {
			t.Errorf("setup prompt lacks %q", want)
		}
	}
	var snippet struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(snippetJSON(t, out)), &snippet); err != nil {
		t.Fatalf("snippet is not JSON: %v", err)
	}
	wantTimeout := map[string]int{"PermissionRequest": 30, "PostToolUse": 5, "PostToolUseFailure": 5, "Stop": 10, "SessionEnd": 5}
	if len(snippet.Hooks) != len(wantTimeout) {
		t.Fatalf("hooks = %v", snippet.Hooks)
	}
	for event, timeout := range wantTimeout {
		entries := snippet.Hooks[event]
		if len(entries) != 1 || len(entries[0].Hooks) != 1 {
			t.Fatalf("%s: %+v", event, entries)
		}
		h := entries[0].Hooks[0]
		if h.Type != "command" || h.Command != "nod hook" || h.Timeout != timeout {
			t.Errorf("%s hook = %+v", event, h)
		}
		toolEvent := event == "PermissionRequest" || event == "PostToolUse" || event == "PostToolUseFailure"
		if toolEvent && entries[0].Matcher != "Bash|WebFetch|mcp__.*" {
			t.Errorf("%s matcher = %q", event, entries[0].Matcher)
		}
	}
	want := []string{
		"Edit(~/.claude/nod/**)", "Write(~/.claude/nod/**)", "Read(~/.claude/nod/**)",
		"Edit(~/.agents/nod/**)", "Write(~/.agents/nod/**)", "Read(~/.agents/nod/**)",
	}
	if strings.Join(snippet.Permissions.Deny, ",") != strings.Join(want, ",") {
		t.Fatalf("deny = %v", snippet.Permissions.Deny)
	}
}

func TestInitCreatesConfigOnlyInsideDataDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dataDir := filepath.Join(home, ".claude", "nod")
	if _, _, code := runCLI(t, "", "init"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	cfg := filepath.Join(dataDir, "config.yaml")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != configTemplate {
		t.Fatalf("config.yaml = %q", b)
	}
	for p, mode := range map[string]os.FileMode{dataDir: 0o700, cfg: 0o600} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != mode {
			t.Fatalf("%s: %v %v", p, fi, err)
		}
	}
	err = filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == home || p == filepath.Join(home, ".claude") || p == dataDir || strings.HasPrefix(p, dataDir+string(filepath.Separator)) {
			return nil
		}
		t.Errorf("init wrote %s outside the data directory", p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("init created settings.json")
	}
}

func TestInitKeepsExistingConfig(t *testing.T) {
	dataDir := isolateHome(t)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dataDir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("mode: shadow\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := runCLI(t, "", "init")
	if code != 0 || !strings.Contains(errOut, "Kept the existing") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if b, _ := os.ReadFile(cfg); string(b) != "mode: shadow\n" {
		t.Fatalf("config.yaml overwritten: %q", b)
	}
}

func TestInitRejectsArguments(t *testing.T) {
	isolateHome(t)
	if _, _, code := runCLI(t, "", "init", "--force"); code == 0 {
		t.Fatal("exit code = 0")
	}
}

func TestInitTemplateIsValidConfig(t *testing.T) {
	c, err := config.Parse([]byte(configTemplate))
	if err != nil {
		t.Fatal(err)
	}
	d := config.Default()
	if c.Mode != d.Mode || c.Judge != d.Judge || c.Learn != d.Learn || c.Context != d.Context ||
		c.RetentionDays != d.RetentionDays || len(c.Keys) != 0 || len(c.HardRules()) != 0 {
		t.Fatalf("template differs from defaults: %+v", c)
	}
}
