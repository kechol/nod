package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/store"
)

const fixture = "testdata/session.jsonl"

func canon(b []byte) ([]byte, error) { return store.CanonicalJSON(json.RawMessage(b)) }

func TestUserMessages(t *testing.T) {
	got, err := UserMessages(fixture, 3, 500)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Fix the login bug", "Looks good. Push it so I can open a PR", "Thanks, now run the linter"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q, want %q", got, want)
	}
	// Fewer messages and a character limit.
	got, _ = UserMessages(fixture, 1, 6)
	if len(got) != 1 || got[0] != "Thanks…" {
		t.Fatalf("limited: %q", got)
	}
	if got, _ := UserMessages(fixture, 0, 500); got != nil {
		t.Fatalf("disabled: %q", got)
	}
	// Tool results, meta lines, command tags, lines Claude Code writes itself
	// and subagent lines never appear.
	all, _ := UserMessages(fixture, 100, 500)
	for _, m := range all {
		for _, bad := range []string{"On branch", "Caveat", "/clear", "Subagent", "doesn't want", "Error 1", "interrupted", "task-notification", "Set model"} {
			if strings.Contains(m, bad) {
				t.Errorf("message %q contains %q", m, bad)
			}
		}
	}
	if got, err := UserMessages(filepath.Join(t.TempDir(), "missing.jsonl"), 3, 500); err != nil || got != nil {
		t.Fatalf("missing transcript: %q %v", got, err)
	}
}

func find(t *testing.T, tool, input string) (Answer, string) {
	t.Helper()
	a, reason, err := Find(fixture, tool, []byte(input), canon)
	if err != nil {
		t.Fatal(err)
	}
	return a, reason
}

func TestFind(t *testing.T) {
	cases := []struct {
		name, tool, input string
		answer            Answer
		reason            string
	}{
		{"allowed", "Bash", `{"command":"git status","description":"Show status"}`, Allowed, ""},
		{"key order does not matter", "Bash", `{"description":"Show status","command":"git status"}`, Allowed, ""},
		{"denied with reason", "Bash", `{"command":"git push --force origin feat/login","description":"Push"}`, Denied, "No force push; use a new branch instead"},
		{"denied without reason", "Bash", `{"command":"rm -rf build"}`, Denied, ""},
		{"failed run is still allowed", "Bash", `{"command":"make test"}`, Allowed, ""},
		{"no result yet", "WebFetch", `{"url":"https://example.com/","prompt":"summarize"}`, NotFound, ""},
		{"different input", "Bash", `{"command":"git status"}`, NotFound, ""},
		{"different tool", "WebFetch", `{"command":"git status","description":"Show status"}`, NotFound, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, reason := find(t, c.tool, c.input)
			if a != c.answer || reason != c.reason {
				t.Fatalf("got %v %q, want %v %q", a, reason, c.answer, c.reason)
			}
		})
	}
}

func TestFindUnknownFormatsAreNotFound(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"empty":            "",
		"not JSON":         "garbage\nmore garbage\n",
		"other schema":     `{"event":"tool","name":"Bash","args":{"command":"ls"}}` + "\n",
		"result only":      `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","is_error":true,"content":"The user doesn't want to proceed with this tool use."}]}}` + "\n",
		"content not list": `{"type":"assistant","message":{"role":"assistant","content":{"type":"tool_use"}}}` + "\n",
	}
	for name, content := range cases {
		p := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".jsonl")
		os.WriteFile(p, []byte(content), 0o600)
		a, _, err := Find(p, "Bash", []byte(`{"command":"ls"}`), canon)
		if err != nil || a != NotFound {
			t.Errorf("%s: %v %v", name, a, err)
		}
	}
	if a, _, err := Find(filepath.Join(dir, "missing.jsonl"), "Bash", []byte(`{}`), canon); err != nil || a != NotFound {
		t.Errorf("missing: %v %v", a, err)
	}
}

func TestFindUsesTheLatestCall(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	content := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"ls"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","is_error":true,"content":"The user doesn't want to proceed with this tool use."}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"b","name":"Bash","input":{"command":"ls"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"b","content":"file"}]}}
`
	os.WriteFile(p, []byte(content), 0o600)
	if a, _, _ := Find(p, "Bash", []byte(`{"command":"ls"}`), canon); a != Allowed {
		t.Fatalf("got %v, want the latest call's answer", a)
	}
}
