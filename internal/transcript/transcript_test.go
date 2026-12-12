package transcript

import (
	"encoding/json"
	"fmt"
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

func userLine(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
	return string(b) + "\n"
}

// Lines longer than a chunk, lines that cross chunk boundaries and a last
// line without a newline are all read whole.
func TestUserMessagesAcrossChunks(t *testing.T) {
	long := strings.Repeat("a", 3*chunkSize)
	var b strings.Builder
	b.WriteString(userLine("first"))
	b.WriteString(userLine(long))
	for range 200 {
		b.WriteString(userLine(strings.Repeat("b", 1000)))
	}
	b.WriteString(strings.TrimSuffix(userLine("last"), "\n"))
	p := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	all, err := UserMessages(p, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 4 || all[0] != "first" || all[1] != long || all[len(all)-1] != "last" {
		t.Fatalf("got %d messages, first %.10q, second %d chars, last %.10q", len(all), all[0], len(all[1]), all[len(all)-1])
	}
}

// Only the last maxRead bytes are read, and the line cut by that bound is
// dropped instead of being decoded from its middle.
func TestUserMessagesReadsOnlyTheEnd(t *testing.T) {
	var b strings.Builder
	b.WriteString(userLine("too old"))
	cut := userLine("cut " + strings.Repeat("c", 2*chunkSize))
	for b.Len()+len(cut) < maxRead+chunkSize {
		b.WriteString(userLine(strings.Repeat("d", 4000)))
	}
	b.WriteString(cut)
	b.WriteString(userLine("recent"))
	p := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	all, err := UserMessages(p, 1<<20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		if m == "too old" {
			t.Fatal("read past maxRead")
		}
	}
	if all[len(all)-1] != "recent" {
		t.Fatalf("last = %.20q", all[len(all)-1])
	}
}

// largeTranscript writes a transcript of about 12 MB: rounds of a user
// message, a Bash call and a long result, with the call to find in the
// last round.
func largeTranscript(b *testing.B) string {
	b.Helper()
	p := filepath.Join(b.TempDir(), "large.jsonl")
	f, err := os.Create(p)
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	result := strings.Repeat("y", 3000)
	size := 0
	for i := 0; size < 12<<20; i++ {
		round := userLine(fmt.Sprintf("message %d %s", i, strings.Repeat("x", 400))) +
			fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t%d","name":"Bash","input":{"command":"ls %d"}}]}}`+"\n", i, i) +
			fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t%d","content":"%s"}]}}`+"\n", i, result)
		n, err := f.WriteString(round)
		if err != nil {
			b.Fatal(err)
		}
		size += n
	}
	if _, err := f.WriteString(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"last","name":"Bash","input":{"command":"git push origin feat"}}]}}` + "\n" +
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"last","content":"done"}]}}` + "\n"); err != nil {
		b.Fatal(err)
	}
	return p
}

func BenchmarkUserMessages(b *testing.B) {
	p := largeTranscript(b)
	for b.Loop() {
		if msgs, err := UserMessages(p, 3, 500); err != nil || len(msgs) != 3 {
			b.Fatalf("%q %v", msgs, err)
		}
	}
}

func BenchmarkFind(b *testing.B) {
	p := largeTranscript(b)
	for b.Loop() {
		if a, _, err := Find(p, "Bash", []byte(`{"command":"git push origin feat"}`), canon); err != nil || a != Allowed {
			b.Fatalf("%v %v", a, err)
		}
	}
}

// A call that is not in the transcript, such as one inside a subagent, is
// looked for through the whole of the last maxRead bytes.
func BenchmarkFindMissing(b *testing.B) {
	p := largeTranscript(b)
	for b.Loop() {
		if a, _, err := Find(p, "Bash", []byte(`{"command":"git push origin other"}`), canon); err != nil || a != NotFound {
			b.Fatalf("%v %v", a, err)
		}
	}
}

// A call whose line also holds the words of a result is still a call, so an
// older identical call's answer is never taken for it.
func TestFindCallLineMentioningToolResult(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	content := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"git push"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","is_error":true,"content":"The user doesn't want to proceed with this tool use."}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"b","name":"Bash","input":{"command":"git push"}},{"type":"tool_use","id":"c","name":"Grep","input":{"pattern":"tool_result"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"b","content":"pushed"},{"type":"tool_result","tool_use_id":"c","content":""}]}}
`
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if a, _, _ := Find(p, "Bash", []byte(`{"command":"git push"}`), canon); a != Allowed {
		t.Fatalf("got %v, want the latest call's answer", a)
	}
}

func TestSubagentPath(t *testing.T) {
	cases := []struct{ parent, agent, want string }{
		{"/p/proj/s1.jsonl", "a1b2", "/p/proj/s1/subagents/agent-a1b2.jsonl"},
		{"/p/proj/s1.jsonl", "agent_x-9", "/p/proj/s1/subagents/agent-agent_x-9.jsonl"},
		{"/p/proj/s1.jsonl", "../x", ""},
		{"/p/proj/s1.jsonl", "a/b", ""},
		{"/p/proj/s1.jsonl", "", ""},
		{"/p/proj/s1.txt", "a1", ""},
		{"", "a1", ""},
	}
	for _, c := range cases {
		if got := SubagentPath(c.parent, c.agent); got != c.want {
			t.Errorf("SubagentPath(%q, %q) = %q, want %q", c.parent, c.agent, got, c.want)
		}
	}
}

// Who rejected decides the answer: only the user's rejection is a denial, a
// rejection by Claude Code's own rules or classifier is no answer at all, and
// without toolDenialKind only a result that starts with the rejection text
// is a denial.
func TestFindReadsWhoRejected(t *testing.T) {
	const rejection = "The user doesn't want to proceed with this tool use. The tool use was rejected. To tell you how to proceed, the user said:\nnot now"
	result := func(kind, content string, isError bool) string {
		m := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "a", "is_error": isError, "content": content},
		}}}
		if kind != "" {
			m["toolDenialKind"] = kind
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	cases := []struct {
		name, line string
		want       Answer
		reason     string
	}{
		{"user rejected", result("user-rejected", rejection, true), Denied, "not now"},
		{"classifier rejected", result("automode-blocked", "Permission for this action was denied by the classifier.", true), NotFound, ""},
		{"rule rejected with the rejection text", result("permission-rule", rejection, true), NotFound, ""},
		{"failed", result("", "exit 1", true), Allowed, ""},
		{"old format rejection", result("", rejection, true), Denied, "not now"},
		{"failed output quoting the rejection", result("", "FAIL: want \""+rejection+"\"", true), Allowed, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "t.jsonl")
			call := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"ls"}}]}}`
			if err := os.WriteFile(p, []byte(call+"\n"+c.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			a, reason, err := Find(p, "Bash", []byte(`{"command":"ls"}`), canon)
			if err != nil || a != c.want || reason != c.reason {
				t.Fatalf("got %v %q %v, want %v %q", a, reason, err, c.want, c.reason)
			}
		})
	}
}

func TestEachLineBackwardMatchesSplitting(t *testing.T) {
	var lines []string
	for i, n := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, 10, 3*chunkSize + 5, 2, chunkSize - 2, 0, 4} {
		lines = append(lines, fmt.Sprintf("%d:%s", i, strings.Repeat("x", n)))
	}
	content := strings.Join(lines, "\n") + "\n"
	for _, c := range []string{content, "\n" + content, strings.TrimSuffix(content, "\n")} {
		path := filepath.Join(t.TempDir(), "t.jsonl")
		if err := os.WriteFile(path, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
		var got []string
		if err := eachLineBackward(path, func(b []byte) bool { got = append(got, string(b)); return false }); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(lines) {
			t.Fatalf("%d lines, want %d", len(got), len(lines))
		}
		for i, g := range got {
			if want := lines[len(lines)-1-i]; g != want {
				t.Fatalf("line %d is %d bytes starting %q, want %d bytes starting %q", i, len(g), g[:min(len(g), 8)], len(want), want[:min(len(want), 8)])
			}
		}
	}
}

func BenchmarkEachLineBackwardLongLine(b *testing.B) {
	path := filepath.Join(b.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte("first\n"+strings.Repeat("x", 7<<20)+"\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if err := eachLineBackward(path, func([]byte) bool { return false }); err != nil {
			b.Fatal(err)
		}
	}
}
