package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// isolateHome points HOME at a temporary directory so that no test touches the
// real ~/.claude, clears Anthropic credentials, and returns the data directory
// under it.
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	// No test may reach the real Anthropic API through the developer's own
	// credentials or endpoint.
	for _, k := range []string{"NOD_ANTHROPIC_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ANTHROPIC_PROFILE"} {
		t.Setenv(k, "")
	}
	// Nor the developer's own claude command (backend claude). Editor tests
	// still need sh from the system directories.
	t.Setenv("PATH", t.TempDir()+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	if p, err := exec.LookPath("claude"); err == nil {
		t.Fatalf("a real claude command is reachable at %s", p)
	}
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

func countType(evs []map[string]any, typ string) int {
	n := 0
	for _, ev := range evs {
		if ev["type"] == typ {
			n++
		}
	}
	return n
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
		if got := countType(readEvents(t, dataDir), "request"); got != i {
			t.Fatalf("after %d requests there are %d request events", i, got)
		}
	}

	ev := readEvents(t, dataDir)[0]
	want := map[string]any{
		"type": "request", "session_id": "s1", "cwd": sub, "repo": repo, "branch": "feat/login",
		"permission_mode": "default", "tool_name": "Bash", "decision": "fallthrough", "reason": "no_card:git push", "mode": "record",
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
	if len(units) != 1 || units[0].(map[string]any)["key"] != "git push" || units[0].(map[string]any)["eff_cwd"] != sub {
		t.Errorf("units = %#v", ev["units"])
	}
	if ti, _ := ev["tool_input"].(map[string]any); ti["command"] != "/usr/bin/git push -u origin feat/login" {
		t.Errorf("tool_input = %#v", ev["tool_input"])
	}
	if ps, _ := ev["permission_suggestions"].([]any); len(ps) != 1 {
		t.Errorf("permission_suggestions = %#v", ev["permission_suggestions"])
	}
}

func TestHookRecordsToolWithoutKey(t *testing.T) {
	dataDir := isolateHome(t)
	in := `{"session_id":"s2","cwd":"/","permission_mode":"default","hook_event_name":"PermissionRequest","agent_id":"a1","tool_name":"NotebookEdit","tool_input":{"notebook_path":"/x.ipynb"}}`
	if out, _, code := runCLI(t, in, "hook"); code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
	evs := readEvents(t, dataDir)
	if len(evs) != 1 || evs[0]["units"] != nil || evs[0]["agent_id"] != "a1" || evs[0]["repo"] != "" || evs[0]["reason"] != "no_key" {
		t.Fatalf("events = %#v", evs)
	}
}

func hookInput(event, session, toolInput string) string {
	return `{"session_id":"` + session + `","cwd":"/","permission_mode":"default","hook_event_name":"` + event + `","tool_name":"Bash","tool_input":` + toolInput + `,"tool_use_id":"toolu_1"}`
}

func runHookOK(t *testing.T, in string) {
	t.Helper()
	out, errOut, code := runCLI(t, in, "hook")
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("input %s: code = %d, stdout = %q, stderr = %q", in, code, out, errOut)
	}
}

func pendingFiles(t *testing.T, dataDir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dataDir, "pending", "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestHookSettlesUserAllowedOnPostToolUse(t *testing.T) {
	for _, event := range []string{"PostToolUse", "PostToolUseFailure"} {
		t.Run(event, func(t *testing.T) {
			dataDir := isolateHome(t)
			runHookOK(t, hookInput("PermissionRequest", "s1", `{"command":"make test","description":"Run tests","timeout":120000}`))
			if n := len(pendingFiles(t, dataDir)); n != 1 {
				t.Fatalf("%d pending files, want 1", n)
			}
			runHookOK(t, hookInput(event, "s1", `{"timeout":120000,"description":"Run tests","command":"make test"}`))

			evs := readEvents(t, dataDir)
			if len(evs) != 2 {
				t.Fatalf("events = %#v", evs)
			}
			out := evs[1]
			if out["type"] != "outcome" || out["outcome"] != "user_allowed" || out["source"] != "post_tool_use" || out["request_id"] != evs[0]["id"] || out["deny_reason"] != nil {
				t.Fatalf("outcome = %#v", out)
			}
			if id, _ := out["id"].(string); len(id) != 26 || id == evs[0]["id"] {
				t.Fatalf("outcome id = %#v", out["id"])
			}
			if n := len(pendingFiles(t, dataDir)); n != 0 {
				t.Fatalf("%d pending files left", n)
			}
		})
	}
}

func TestHookDoesNotMatchAcrossSessions(t *testing.T) {
	dataDir := isolateHome(t)
	runHookOK(t, hookInput("PermissionRequest", "s1", `{"command":"make test"}`))
	runHookOK(t, hookInput("PostToolUse", "s2", `{"command":"make test"}`))
	runHookOK(t, hookInput("PostToolUse", "s1", `{"command":"make lint"}`))
	if evs := readEvents(t, dataDir); len(evs) != 1 {
		t.Fatalf("events = %#v", evs)
	}
	if n := len(pendingFiles(t, dataDir)); n != 1 {
		t.Fatalf("%d pending files, want 1", n)
	}
}

func TestHookReplacesRepeatedRequestAsUnknown(t *testing.T) {
	dataDir := isolateHome(t)
	runHookOK(t, hookInput("PermissionRequest", "s1", `{"command":"make test"}`))
	runHookOK(t, hookInput("PermissionRequest", "s1", `{"command":"make test"}`))
	evs := readEvents(t, dataDir)
	if len(evs) != 3 {
		t.Fatalf("events = %#v", evs)
	}
	closed := evs[2]
	if closed["type"] != "outcome" || closed["outcome"] != "unknown" || closed["source"] != "replaced" || closed["request_id"] != evs[0]["id"] {
		t.Fatalf("closing outcome = %#v", closed)
	}
	runHookOK(t, hookInput("PostToolUse", "s1", `{"command":"make test"}`))
	evs = readEvents(t, dataDir)
	if last := evs[len(evs)-1]; last["outcome"] != "user_allowed" || last["request_id"] != evs[1]["id"] {
		t.Fatalf("settled outcome = %#v", last)
	}
	if n := len(pendingFiles(t, dataDir)); n != 0 {
		t.Fatalf("%d pending files left", n)
	}
}

func TestHookPostToolUseWithoutPendingRecordsNothing(t *testing.T) {
	dataDir := isolateHome(t)
	runHookOK(t, hookInput("PostToolUse", "s1", `{"command":"ls"}`))
	if evs := readEvents(t, dataDir); len(evs) != 0 {
		t.Fatalf("events = %#v", evs)
	}
}

func TestHookBrokenConfigStillRecords(t *testing.T) {
	dataDir := isolateHome(t)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.yaml"), []byte("mode: [broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runCLI(t, hookInput("PermissionRequest", "s1", `{"command":"ls"}`), "hook")
	if code != 0 || out != "" || !strings.Contains(errOut, "config.yaml") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if lines := errorLines(t, dataDir); len(lines) != 1 || !strings.Contains(lines[0], "config.yaml") {
		t.Fatalf("errors.log = %q", lines)
	}
	evs := readEvents(t, dataDir)
	if len(evs) != 1 || evs[0]["mode"] != "record" {
		t.Fatalf("events = %#v", evs)
	}
}

func TestHookRecordsConfiguredMode(t *testing.T) {
	dataDir := isolateHome(t)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.yaml"), []byte("mode: shadow\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runHookOK(t, hookInput("PermissionRequest", "s1", `{"command":"ls"}`))
	if evs := readEvents(t, dataDir); len(evs) != 1 || evs[0]["mode"] != "shadow" {
		t.Fatalf("events = %#v", evs)
	}
}
