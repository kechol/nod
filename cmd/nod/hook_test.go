package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolateHome points HOME at a temporary directory so that no test touches the
// real ~/.claude, and returns the data directory under it.
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return filepath.Join(home, ".claude", "nod")
}

func errorLines(t *testing.T, dataDir string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dataDir, "errors.log"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func TestHookEventsExitZeroSilently(t *testing.T) {
	inputs := []string{
		`{"session_id":"s1","cwd":"/work","permission_mode":"default","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"ls"}}`,
		`{"session_id":"s1","cwd":"/work","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"t1"}`,
		`{"session_id":"s1","cwd":"/work","hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"t1"}`,
		`{"session_id":"s1","cwd":"/work","hook_event_name":"Stop"}`,
		`{"session_id":"s1","cwd":"/work","hook_event_name":"SessionEnd","reason":"exit"}`,
	}
	for _, in := range inputs {
		dataDir := isolateHome(t)
		out, errOut, code := runCLI(t, in, "hook")
		if code != 0 || out != "" || errOut != "" {
			t.Fatalf("input %s: code = %d, stdout = %q, stderr = %q", in, code, out, errOut)
		}
		if lines := errorLines(t, dataDir); len(lines) != 0 {
			t.Fatalf("errors.log = %q", lines)
		}
	}
}

func TestHookBadInputLogsOneLine(t *testing.T) {
	for name, in := range map[string]string{
		"broken JSON":   `{"hook_event_name": "PermissionRequest"`,
		"unknown event": `{"hook_event_name":"UserPromptSubmit","session_id":"s1"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dataDir := isolateHome(t)
			out, errOut, code := runCLI(t, in, "hook")
			if code != 0 || out != "" {
				t.Fatalf("code = %d, stdout = %q", code, out)
			}
			if !strings.HasPrefix(errOut, "nod: ") {
				t.Fatalf("stderr = %q", errOut)
			}
			if lines := errorLines(t, dataDir); len(lines) != 1 {
				t.Fatalf("errors.log has %d lines: %q", len(lines), lines)
			}
		})
	}
}

func TestHookUnwritableDataDirStillExitsZero(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".claude"), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runCLI(t, `{"hook_event_name":"Stop"}`, "hook")
	if code != 0 || out != "" || errOut == "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
}
