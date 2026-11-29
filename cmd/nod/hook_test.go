package main

import (
	"encoding/json"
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

// readEvents returns every event line of the data directory, decoded.
func readEvents(t *testing.T, dataDir string) []map[string]any {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dataDir, "events", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if line == "" {
				continue
			}
			var ev map[string]any
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				t.Fatalf("event line %q: %v", line, err)
			}
			events = append(events, ev)
		}
	}
	return events
}

func TestHookRecordsPermissionRequest(t *testing.T) {
	dataDir := isolateHome(t)
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/feat/login\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "pkg")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	in := `{"session_id":"s1","transcript_path":"/tmp/t.jsonl","cwd":"` + sub + `","permission_mode":"default","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"/usr/bin/git push -u origin feat/login","description":"Push"},"permission_suggestions":[{"type":"addRules"}]}`

	for i := 1; i <= 2; i++ {
		out, errOut, code := runCLI(t, in, "hook")
		if code != 0 || out != "" || errOut != "" {
			t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
		}
		if got := len(readEvents(t, dataDir)); got != i {
			t.Fatalf("after %d requests there are %d events", i, got)
		}
	}

	ev := readEvents(t, dataDir)[0]
	want := map[string]any{
		"type": "request", "session_id": "s1", "cwd": sub, "repo": repo, "branch": "feat/login",
		"permission_mode": "default", "tool_name": "Bash", "decision": "fallthrough", "reason": "record", "mode": "record",
		"agent_id": nil, "user_context": nil,
	}
	for k, v := range want {
		if ev[k] != v {
			t.Errorf("%s = %#v, want %#v", k, ev[k], v)
		}
	}
	if id, _ := ev["id"].(string); len(id) != 26 {
		t.Errorf("id = %#v", ev["id"])
	}
	if ts, _ := ev["ts"].(string); !strings.HasSuffix(ts, "Z") {
		t.Errorf("ts = %#v", ev["ts"])
	}
	units, _ := ev["units"].([]any)
	if len(units) != 1 || units[0].(map[string]any)["key"] != "git" {
		t.Errorf("units = %#v", ev["units"])
	}
	if ti, _ := ev["tool_input"].(map[string]any); ti["command"] != "/usr/bin/git push -u origin feat/login" {
		t.Errorf("tool_input = %#v", ev["tool_input"])
	}
	if ps, _ := ev["permission_suggestions"].([]any); len(ps) != 1 {
		t.Errorf("permission_suggestions = %#v", ev["permission_suggestions"])
	}
}

func TestHookRecordsNonBashWithoutUnits(t *testing.T) {
	dataDir := isolateHome(t)
	in := `{"session_id":"s2","cwd":"/","permission_mode":"default","hook_event_name":"PermissionRequest","agent_id":"a1","tool_name":"WebFetch","tool_input":{"url":"https://example.com/"}}`
	if out, _, code := runCLI(t, in, "hook"); code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
	evs := readEvents(t, dataDir)
	if len(evs) != 1 || evs[0]["units"] != nil || evs[0]["agent_id"] != "a1" || evs[0]["repo"] != "" {
		t.Fatalf("events = %#v", evs)
	}
}
