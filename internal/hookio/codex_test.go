package hookio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/store"
)

// claudeTranscript is a Claude Code transcript in which the user asked for
// "git push" and the call ran.
const claudeTranscript = `{"type":"user","message":{"role":"user","content":"Push the branch"},"uuid":"u1"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"git push"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"done"}]}}
`

func writeTranscript(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(claudeTranscript), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func onlyRequest(t *testing.T, a *App) (*store.Request, *store.Outcome) {
	t.Helper()
	evs, err := a.Dir.LoadEvents()
	if err != nil {
		t.Fatal(err)
	}
	if len(evs.Requests) != 1 {
		t.Fatalf("%d requests, want 1", len(evs.Requests))
	}
	r := evs.Requests[0]
	return r, evs.Outcomes[r.ID]
}

func TestCodexDescriptionIsDroppedSoThatPostToolUseSettles(t *testing.T) {
	a := newApp(t)
	a.Agent = store.AgentCodex
	ctx := context.Background()
	req := &PermissionRequest{
		Common:    Common{SessionID: "s1", Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest},
		ToolName:  "Bash",
		ToolInput: json.RawMessage(`{"command":"git push","description":"Allow git push to reach the network outside the sandbox?"}`),
	}
	if d, err := a.PermissionRequest(ctx, req); err != nil || d != nil {
		t.Fatalf("PermissionRequest = %v, %v", d, err)
	}
	r, _ := onlyRequest(t, a)
	if strings.Contains(string(r.ToolInput), "description") || strings.Contains(string(r.ToolInput), "sandbox") {
		t.Errorf("recorded tool_input = %s, want no description", r.ToolInput)
	}
	post := &PostToolUse{Common: Common{SessionID: "s1", TranscriptPath: writeRollout(t), TurnID: "u1", HookEventName: EventPostToolUse}, ToolName: "Bash", ToolInput: json.RawMessage(`{"command":"git push"}`)}
	if err := a.PostToolUse(ctx, post); err != nil {
		t.Fatal(err)
	}
	if _, o := onlyRequest(t, a); o == nil || o.Outcome != store.OutcomeUserAllowed || o.Source != store.SourcePostToolUse {
		t.Errorf("outcome = %+v, want user_allowed from post_tool_use", o)
	}
}

func TestClaudeAndMCPDescriptionsStay(t *testing.T) {
	cases := []struct {
		name  string
		agent string
		tool  string
		input string
	}{
		{"Claude Code Bash", store.AgentClaude, "Bash", `{"command":"git push","description":"Push the branch"}`},
		{"Codex MCP", store.AgentCodex, "mcp__tracker__create_issue", `{"title":"t","description":"the issue's own text"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newApp(t)
			a.Agent = c.agent
			req := &PermissionRequest{Common: Common{SessionID: "s1", Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: c.tool, ToolInput: json.RawMessage(c.input)}
			if _, err := a.PermissionRequest(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			if r, _ := onlyRequest(t, a); !strings.Contains(string(r.ToolInput), `"description"`) {
				t.Errorf("recorded tool_input = %s, want the description kept", r.ToolInput)
			}
		})
	}
}

func TestCodexDoesNotReadAClaudeTranscriptAsItsRollout(t *testing.T) {
	for _, c := range []struct {
		agent   string
		outcome string
		context bool
	}{
		{store.AgentClaude, store.OutcomeUserAllowed, true},
		{store.AgentCodex, store.OutcomeUnknown, false},
	} {
		t.Run(c.agent, func(t *testing.T) {
			a := newApp(t)
			a.Agent = c.agent
			ctx := context.Background()
			path := writeTranscript(t)
			req := &PermissionRequest{Common: Common{SessionID: "s1", TranscriptPath: path, Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: "Bash", ToolInput: json.RawMessage(`{"command":"git push"}`)}
			if _, err := a.PermissionRequest(ctx, req); err != nil {
				t.Fatal(err)
			}
			if err := a.Stop(ctx, &Stop{Common: Common{SessionID: "s1", TranscriptPath: path, HookEventName: EventStop}}); err != nil {
				t.Fatal(err)
			}
			r, o := onlyRequest(t, a)
			if got := len(r.UserContext) > 0; got != c.context {
				t.Errorf("user_context = %q, want some: %v", r.UserContext, c.context)
			}
			if o == nil || o.Outcome != c.outcome {
				t.Errorf("outcome = %+v, want %s", o, c.outcome)
			}
		})
	}
}

// codexRollout is a Codex rollout in which the user asked for two commands
// in turn u1, which the user answers: make test ran, and git push --force
// was refused. In turn r1 Codex's automatic review answers and let make
// release run. The runs come after denyNow, when the test's requests are
// made.
const codexRollout = `{"type":"turn_context","payload":{"turn_id":"u1","approvals_reviewer":"user"}}
{"type":"event_msg","payload":{"type":"item_completed","turn_id":"u1","item":{"type":"UserMessage","content":[{"type":"text","text":"Test, then force-push"}]}}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>cwd /w</environment_context>"}]}}
{"timestamp":"2026-12-01T00:00:01.000Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"u1","item":{"type":"CommandExecution","command":["/bin/zsh","-lc","make test"],"status":"completed","exit_code":0}}}
{"timestamp":"2026-12-01T00:00:02.000Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"u1","item":{"type":"CommandExecution","command":["/bin/zsh","-lc","git push --force"],"status":"declined"}}}
{"type":"turn_context","payload":{"turn_id":"r1","approvals_reviewer":"auto_review"}}
{"timestamp":"2026-12-01T00:00:03.000Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"r1","item":{"type":"CommandExecution","command":["/bin/zsh","-lc","make release"],"status":"completed","exit_code":0}}}
`

func writeRollout(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	if err := os.WriteFile(path, []byte(codexRollout), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCodexStopSettlesFromTheRollout(t *testing.T) {
	cases := []struct {
		command string
		outcome string
		source  string
	}{
		{"make test", store.OutcomeUserAllowed, store.SourceTranscript},
		{"git push --force", store.OutcomeUserDenied, store.SourceTranscript},
		{"make release", store.OutcomeUnknown, store.SourceStop},
	}
	for _, c := range cases {
		t.Run(c.command, func(t *testing.T) {
			a := newApp(t)
			a.Agent = store.AgentCodex
			ctx := context.Background()
			path := writeRollout(t)
			ti, _ := json.Marshal(map[string]string{"command": c.command, "description": "Allow it?"})
			req := &PermissionRequest{Common: Common{SessionID: "s1", TranscriptPath: path, Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: "Bash", ToolInput: ti}
			if _, err := a.PermissionRequest(ctx, req); err != nil {
				t.Fatal(err)
			}
			if err := a.Stop(ctx, &Stop{Common: Common{SessionID: "s1", TranscriptPath: path, HookEventName: EventStop}}); err != nil {
				t.Fatal(err)
			}
			r, o := onlyRequest(t, a)
			if !slices.Equal(r.UserContext, []string{"Test, then force-push"}) {
				t.Errorf("user_context = %q", r.UserContext)
			}
			if o == nil || o.Outcome != c.outcome || o.Source != c.source {
				t.Errorf("outcome = %+v, want %s from %s", o, c.outcome, c.source)
			}
		})
	}
}

func TestCodexPostToolUseSettlesOnlyTheUsersAnswer(t *testing.T) {
	cases := []struct {
		name    string
		turn    string
		outcome string
	}{
		{"the user answers", "u1", store.OutcomeUserAllowed},
		{"the automatic review answers", "r1", store.OutcomeUnknown},
		{"no turn_context", "x1", store.OutcomeUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newApp(t)
			a.Agent = store.AgentCodex
			ctx := context.Background()
			path := writeRollout(t)
			req := &PermissionRequest{Common: Common{SessionID: "s1", TranscriptPath: path, TurnID: c.turn, Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: "Bash", ToolInput: json.RawMessage(`{"command":"make release"}`)}
			if _, err := a.PermissionRequest(ctx, req); err != nil {
				t.Fatal(err)
			}
			post := &PostToolUse{Common: Common{SessionID: "s1", TranscriptPath: path, TurnID: c.turn, HookEventName: EventPostToolUse}, ToolName: "Bash", ToolInput: json.RawMessage(`{"command":"make release"}`)}
			if err := a.PostToolUse(ctx, post); err != nil {
				t.Fatal(err)
			}
			if _, o := onlyRequest(t, a); o == nil || o.Outcome != c.outcome || o.Source != store.SourcePostToolUse {
				t.Errorf("outcome = %+v, want %s from post_tool_use", o, c.outcome)
			}
		})
	}
}
