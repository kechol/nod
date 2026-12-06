package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/store"
)

// transcriptFile writes JSONL lines to a temporary transcript.
func transcriptFile(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func userText(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
	return string(b)
}

func toolUse(id, command string) string {
	b, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]string{"command": command}},
	}}})
	return string(b)
}

func toolResult(id, content string, isError bool) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": id, "content": content, "is_error": isError},
	}}})
	return string(b)
}

const rejected = "The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file)."

func hookEvent(t *testing.T, event, session, transcriptPath, command, agentID string) string {
	t.Helper()
	m := map[string]any{"session_id": session, "transcript_path": transcriptPath, "cwd": "/", "permission_mode": "default", "hook_event_name": event}
	if command != "" {
		m["tool_name"] = "Bash"
		m["tool_input"] = map[string]string{"command": command}
	}
	if agentID != "" {
		m["agent_id"] = agentID
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func outcomeFor(t *testing.T, dataDir, requestID string) map[string]any {
	t.Helper()
	var found map[string]any
	for _, ev := range readEvents(t, dataDir) {
		if ev["type"] == "outcome" && ev["request_id"] == requestID {
			found = ev
		}
	}
	return found
}

func requestIDFor(t *testing.T, dataDir, command string) string {
	t.Helper()
	for _, ev := range readEvents(t, dataDir) {
		if ev["type"] == "request" {
			if ti, _ := ev["tool_input"].(map[string]any); ti["command"] == command {
				return ev["id"].(string)
			}
		}
	}
	t.Fatalf("no request for %q", command)
	return ""
}

func TestStopSettlesSubagentsFromTheirTranscripts(t *testing.T) {
	dataDir := isolateHome(t)
	// The main transcript holds go vet too, but a subagent's call is looked
	// up only in that subagent's transcript.
	tr := transcriptFile(t, toolUse("m1", "go vet"), toolResult("m1", "ok", false))
	sub := filepath.Join(strings.TrimSuffix(tr, ".jsonl"), "subagents", "agent-a1.jsonl")
	if err := os.MkdirAll(filepath.Dir(sub), 0o700); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		toolUse("u1", "go test ./..."), toolResult("u1", "ok", false),
		toolUse("u2", "git push origin feat"), toolResult("u2", rejected+" To tell you how to proceed, the user said:\nNot from a subagent", true),
	}
	if err := os.WriteFile(sub, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"go test ./...", "a1"}, {"git push origin feat", "a1"}, {"go vet", "a1"}, {"go build", "a2"}, {"make lint", "../a1"}} {
		runHookOK(t, hookEvent(t, "PermissionRequest", "s1", tr, c[0], c[1]))
	}
	runHookOK(t, hookEvent(t, "Stop", "s1", tr, "", ""))

	for cmd, w := range map[string][2]string{"go test ./...": {"user_allowed", "transcript"}, "git push origin feat": {"user_denied", "transcript"}} {
		o := outcomeFor(t, dataDir, requestIDFor(t, dataDir, cmd))
		if o == nil || o["outcome"] != w[0] || o["source"] != w[1] {
			t.Errorf("%s: outcome = %#v, want %v", cmd, o, w)
		}
	}
	if o := outcomeFor(t, dataDir, requestIDFor(t, dataDir, "git push origin feat")); o["deny_reason"] != "Not from a subagent" {
		t.Errorf("deny_reason = %#v", o["deny_reason"])
	}
	// Not in a1's transcript, no transcript for a2, an agent ID that is not a
	// file name: all kept, and none is an error.
	for _, cmd := range []string{"go vet", "go build", "make lint"} {
		if o := outcomeFor(t, dataDir, requestIDFor(t, dataDir, cmd)); o != nil {
			t.Errorf("%s: settled as %#v", cmd, o)
		}
	}
	if n := len(pendingFiles(t, dataDir)); n != 3 {
		t.Fatalf("%d pending files left, want 3", n)
	}
	if lines := errorLines(t, dataDir); len(lines) != 0 {
		t.Fatalf("errors.log = %q", lines)
	}
}

func TestStopSettlesFromTheTranscript(t *testing.T) {
	dataDir := isolateHome(t)
	writeCard(t, dataDir, "git-push", cardGitPush)
	tr := transcriptFile(t,
		userText("Push it so I can open a PR"),
		toolUse("t1", "git status"), toolResult("t1", "clean", false),
		toolUse("t2", "git push --force origin feat"), toolResult("t2", rejected+" To tell you how to proceed, the user said:\nNo force push; use a new branch", true),
		toolUse("t3", "rm -rf build"), toolResult("t3", rejected, true),
		toolUse("t4", "make test"), toolResult("t4", "make: *** [test] Error 1", true),
	)
	for _, cmd := range []string{"git status", "git push --force origin feat", "rm -rf build", "make test", "make lint"} {
		runHookOK(t, hookEvent(t, "PermissionRequest", "s1", tr, cmd, ""))
	}
	runHookOK(t, hookEvent(t, "PermissionRequest", "s1", tr, "go vet", "agent-1"))
	runHookOK(t, hookEvent(t, "Stop", "s1", tr, "", ""))

	want := map[string][2]string{
		"git status":                   {"user_allowed", "transcript"},
		"git push --force origin feat": {"user_denied", "transcript"},
		"rm -rf build":                 {"user_denied", "transcript"},
		"make test":                    {"user_allowed", "transcript"},
		"make lint":                    {"unknown", "stop"},
	}
	for cmd, w := range want {
		o := outcomeFor(t, dataDir, requestIDFor(t, dataDir, cmd))
		if o == nil || o["outcome"] != w[0] || o["source"] != w[1] {
			t.Errorf("%s: outcome = %#v, want %v", cmd, o, w)
		}
	}
	push := outcomeFor(t, dataDir, requestIDFor(t, dataDir, "git push --force origin feat"))
	if push["deny_reason"] != "No force push; use a new branch" {
		t.Errorf("deny_reason = %#v", push["deny_reason"])
	}
	if rm := outcomeFor(t, dataDir, requestIDFor(t, dataDir, "rm -rf build")); rm["deny_reason"] != nil {
		t.Errorf("Esc denial has a reason: %#v", rm["deny_reason"])
	}
	// The subagent's call was not in this transcript and is kept.
	if o := outcomeFor(t, dataDir, requestIDFor(t, dataDir, "go vet")); o != nil {
		t.Errorf("subagent pending closed: %#v", o)
	}
	if n := len(pendingFiles(t, dataDir)); n != 1 {
		t.Fatalf("%d pending files left, want 1 (the subagent's)", n)
	}
	// The denial with a reason became an ask example on the git push card,
	// with the user's message as context.
	c, _ := (&card.Store{Root: dataDir}).Load("git push")
	if len(c.Examples) != 1 || c.Examples[0].Reason != "No force push; use a new branch" || c.Examples[0].Context != "Push it so I can open a PR" || c.Examples[0].Decision != "ask" {
		t.Fatalf("card examples = %+v", c.Examples)
	}
}

func TestStopWithoutTranscriptClosesMainPending(t *testing.T) {
	dataDir := isolateHome(t)
	runHookOK(t, hookEvent(t, "PermissionRequest", "s1", "", "make test", ""))
	runHookOK(t, hookEvent(t, "Stop", "s1", filepath.Join(t.TempDir(), "missing.jsonl"), "", ""))
	if o := outcomeFor(t, dataDir, requestIDFor(t, dataDir, "make test")); o == nil || o["outcome"] != "unknown" || o["source"] != "stop" {
		t.Fatalf("outcome = %#v", o)
	}
	// A pending settled by PostToolUse before Stop is not settled twice.
	runHookOK(t, hookEvent(t, "PermissionRequest", "s2", "", "make lint", ""))
	runHookOK(t, hookEvent(t, "PostToolUse", "s2", "", "make lint", ""))
	runHookOK(t, hookEvent(t, "Stop", "s2", "", "", ""))
	n := 0
	id := requestIDFor(t, dataDir, "make lint")
	for _, ev := range readEvents(t, dataDir) {
		if ev["type"] == "outcome" && ev["request_id"] == id {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d outcomes for one request", n)
	}
}

func TestOldPendingExpires(t *testing.T) {
	dataDir := isolateHome(t)
	d, _ := store.Open(dataDir)
	old := time.Now().Add(-25 * time.Hour)
	fresh := time.Now().Add(-time.Hour)
	for i, ts := range []time.Time{old, fresh} {
		ti, _ := json.Marshal(map[string]string{"command": "cmd" + string(rune('a'+i))})
		hash, _ := store.InputHash("Bash", ti)
		if _, err := d.PutPending("s"+string(rune('a'+i)), hash, &store.Pending{RequestID: "R" + string(rune('a'+i)), TS: store.FormatTime(ts), ToolName: "Bash", ToolInput: ti}); err != nil {
			t.Fatal(err)
		}
	}
	runHookOK(t, `{"session_id":"other","hook_event_name":"SessionEnd","reason":"exit"}`)
	if o := outcomeFor(t, dataDir, "Ra"); o == nil || o["outcome"] != "unknown" || o["source"] != "expired" {
		t.Fatalf("old pending: %#v", o)
	}
	if o := outcomeFor(t, dataDir, "Rb"); o != nil {
		t.Fatalf("fresh pending expired: %#v", o)
	}
	// A later hook run of any kind also expires.
	ti, _ := json.Marshal(map[string]string{"command": "cmdc"})
	hash, _ := store.InputHash("Bash", ti)
	if _, err := d.PutPending("sc", hash, &store.Pending{RequestID: "Rc", TS: store.FormatTime(old), ToolName: "Bash", ToolInput: ti}); err != nil {
		t.Fatal(err)
	}
	runHookOK(t, hookEvent(t, "PostToolUse", "zzz", "", "unrelated", ""))
	if o := outcomeFor(t, dataDir, "Rc"); o == nil || o["source"] != "expired" {
		t.Fatalf("old pending kept by a later hook run: %#v", o)
	}
	if o := outcomeFor(t, dataDir, "Rb"); o != nil {
		t.Fatalf("fresh pending expired: %#v", o)
	}
	if n := len(pendingFiles(t, dataDir)); n != 1 {
		t.Fatalf("%d pending files left, want the fresh one", n)
	}
}

func TestUnreadablePending(t *testing.T) {
	dataDir := isolateHome(t)
	// A request leaves a pending; breaking its file must not stop the next
	// request with the same input from leaving a new one.
	runHookOK(t, hookEvent(t, "PermissionRequest", "s1", "", "git push origin feat", ""))
	files := pendingFiles(t, dataDir)
	if len(files) != 1 {
		t.Fatalf("pending files = %v", files)
	}
	if err := os.WriteFile(files[0], []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	runHookOK(t, hookEvent(t, "Stop", "s1", "", "", ""))
	if got := pendingFiles(t, dataDir); len(got) != 1 {
		t.Fatalf("Stop changed an unreadable pending: %v", got)
	}
	if out, errOut, code := runCLI(t, hookEvent(t, "PermissionRequest", "s1", "", "git push origin feat", ""), "hook"); code != 0 || out != "" || !strings.Contains(errOut, "unreadable pending") {
		t.Fatalf("second request: code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	d, _ := store.Open(dataDir)
	entries, err := d.ListPending("s1")
	if err != nil || len(entries) != 1 || entries[0].Pending == nil || entries[0].Pending.RequestID != lastRequest(t, dataDir)["id"] {
		t.Fatalf("pending after the second request = %+v, %v", entries, err)
	}
	if lines := errorLines(t, dataDir); len(lines) != 1 || !strings.Contains(lines[0], "unreadable pending") {
		t.Fatalf("errors.log = %q", lines)
	}

	// An unreadable file expires by its modification time.
	oldFile := filepath.Join(dataDir, "pending", "s2", strings.Repeat("a", 64)+".json")
	freshFile := filepath.Join(dataDir, "pending", "s2", strings.Repeat("b", 64)+".json")
	if err := os.MkdirAll(filepath.Dir(oldFile), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{oldFile, freshFile} {
		if err := os.WriteFile(f, []byte("{broken"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(oldFile, old, old); err != nil {
		t.Fatal(err)
	}
	if _, _, code := runCLI(t, `{"session_id":"other","hook_event_name":"SessionEnd","reason":"exit"}`, "hook"); code != 0 {
		t.Fatalf("SessionEnd exit %d", code)
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("old unreadable pending kept: %v", err)
	}
	if _, err := os.Stat(freshFile); err != nil {
		t.Fatalf("fresh unreadable pending removed: %v", err)
	}
	if lines := errorLines(t, dataDir); len(lines) != 2 || !strings.Contains(lines[1], "unreadable pending s2/"+strings.Repeat("a", 64)) {
		t.Fatalf("errors.log = %q", lines)
	}
}

func TestUserContextIsStoredAndSentToTheJudge(t *testing.T) {
	dataDir := isolateHome(t)
	writeConfig(t, dataDir, "mode: shadow\nbackend: api\ncontext:\n  user_messages: 2\n")
	writeCard(t, dataDir, "git-push", cardGitPush)
	long := "Please push the feature branch now " + strings.Repeat("x", 500)
	tr := transcriptFile(t, userText("first message"), toolResult("x", "tool output text", false), userText("second message"), userText(long))
	var got string
	calls := judgeServerFunc(t, func(body string) { got = body }, toolAnswer(`[{"index":0,"decision":"allow","matched_allow":1,"reason":"ok"}]`))
	runHookOK(t, hookEvent(t, "PermissionRequest", "s1", tr, "git push origin feat", ""))
	req := lastRequest(t, dataDir)
	uc, _ := req["user_context"].([]any)
	if len(uc) != 2 || uc[0] != "second message" || uc[1] != long[:500]+"…" {
		t.Fatalf("user_context = %#v", req["user_context"])
	}
	if calls.Load() != 1 || !strings.Contains(got, "second message") || strings.Contains(got, "tool output text") || strings.Contains(got, "first message") {
		t.Fatalf("judge request: %s", got)
	}
	// Disabled: nothing stored.
	writeConfig(t, dataDir, "mode: shadow\nbackend: api\ncontext:\n  user_messages: 0\n")
	runHookOK(t, hookEvent(t, "PermissionRequest", "s1", tr, "git push origin other", ""))
	if req := lastRequest(t, dataDir); req["user_context"] != nil {
		t.Fatalf("user_context stored while disabled: %#v", req["user_context"])
	}
}
