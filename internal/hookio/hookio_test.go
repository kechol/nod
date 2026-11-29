package hookio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type recorder struct {
	events   []string
	pr       *PermissionRequest
	post     *PostToolUse
	stop     *Stop
	end      *SessionEnd
	decision *Decision
	err      error
	panicMsg string
}

func (r *recorder) PermissionRequest(_ context.Context, in *PermissionRequest) (*Decision, error) {
	r.events = append(r.events, in.HookEventName)
	r.pr = in
	if r.panicMsg != "" {
		panic(r.panicMsg)
	}
	return r.decision, r.err
}

func (r *recorder) PostToolUse(_ context.Context, in *PostToolUse) error {
	r.events = append(r.events, in.HookEventName)
	r.post = in
	return r.err
}

func (r *recorder) Stop(_ context.Context, in *Stop) error {
	r.events = append(r.events, in.HookEventName)
	r.stop = in
	return r.err
}

func (r *recorder) SessionEnd(_ context.Context, in *SessionEnd) error {
	r.events = append(r.events, in.HookEventName)
	r.end = in
	return r.err
}

const (
	samplePermissionRequest = `{"session_id":"s1","transcript_path":"/tmp/t.jsonl","cwd":"/work/app","permission_mode":"default","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"git push","description":"Push"},"permission_suggestions":[{"type":"addRules"}]}`
	samplePostToolUse       = `{"session_id":"s1","transcript_path":"/tmp/t.jsonl","cwd":"/work/app","permission_mode":"default","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"git push"},"tool_use_id":"toolu_1","tool_response":{"stdout":"ok"}}`
	samplePostToolUseFail   = `{"session_id":"s1","transcript_path":"/tmp/t.jsonl","cwd":"/work/app","permission_mode":"default","hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_input":{"command":"false"},"tool_use_id":"toolu_2","error":"exit 1"}`
	sampleStop              = `{"session_id":"s1","transcript_path":"/tmp/t.jsonl","cwd":"/work/app","permission_mode":"default","hook_event_name":"Stop","stop_hook_active":true}`
	sampleSessionEnd        = `{"session_id":"s1","transcript_path":"/tmp/t.jsonl","cwd":"/work/app","hook_event_name":"SessionEnd","reason":"clear"}`
)

func runHook(t *testing.T, h Handler, input string) (stdout string, errs []error) {
	t.Helper()
	var out bytes.Buffer
	code := Run(context.Background(), strings.NewReader(input), &out, h, func(err error) { errs = append(errs, err) })
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	return out.String(), errs
}

func TestDispatchFiveEvents(t *testing.T) {
	r := &recorder{}
	for _, in := range []string{samplePermissionRequest, samplePostToolUse, samplePostToolUseFail, sampleStop, sampleSessionEnd} {
		out, errs := runHook(t, r, in)
		if out != "" || len(errs) != 0 {
			t.Fatalf("input %s: stdout = %q, errors = %v", in, out, errs)
		}
	}
	want := []string{EventPermissionRequest, EventPostToolUse, EventPostToolUseFailure, EventStop, EventSessionEnd}
	if strings.Join(r.events, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", r.events, want)
	}
}

func TestDecodedFields(t *testing.T) {
	r := &recorder{}
	runHook(t, r, samplePermissionRequest)
	if r.pr.SessionID != "s1" || r.pr.Cwd != "/work/app" || r.pr.PermissionMode != "default" || r.pr.ToolName != "Bash" || r.pr.TranscriptPath != "/tmp/t.jsonl" {
		t.Fatalf("PermissionRequest decoded as %+v", r.pr)
	}
	var ti map[string]string
	if err := json.Unmarshal(r.pr.ToolInput, &ti); err != nil || ti["command"] != "git push" {
		t.Fatalf("tool_input = %s (%v)", r.pr.ToolInput, err)
	}
	if !strings.Contains(string(r.pr.PermissionSuggestions), "addRules") {
		t.Fatalf("permission_suggestions = %s", r.pr.PermissionSuggestions)
	}

	runHook(t, r, samplePostToolUse)
	if r.post.ToolUseID != "toolu_1" || r.post.Failed {
		t.Fatalf("PostToolUse decoded as %+v", r.post)
	}
	runHook(t, r, samplePostToolUseFail)
	if r.post.ToolUseID != "toolu_2" || !r.post.Failed {
		t.Fatalf("PostToolUseFailure decoded as %+v", r.post)
	}
	runHook(t, r, sampleStop)
	if !r.stop.StopHookActive {
		t.Fatalf("Stop decoded as %+v", r.stop)
	}
	runHook(t, r, sampleSessionEnd)
	if r.end.Reason != "clear" {
		t.Fatalf("SessionEnd decoded as %+v", r.end)
	}
}

func TestAgentID(t *testing.T) {
	r := &recorder{}
	runHook(t, r, `{"session_id":"s1","hook_event_name":"PermissionRequest","agent_id":"agent-7","tool_name":"Bash","tool_input":{}}`)
	if r.pr.AgentID != "agent-7" {
		t.Fatalf("agent_id = %q", r.pr.AgentID)
	}
}

func TestFailuresAreSilent(t *testing.T) {
	cases := map[string]string{
		"broken JSON":     `{"hook_event_name":`,
		"not an object":   `[1,2]`,
		"empty input":     ``,
		"unknown event":   `{"hook_event_name":"Notification"}`,
		"no event name":   `{"session_id":"s1"}`,
		"bad tool_name":   `{"hook_event_name":"PermissionRequest","tool_name":5}`,
		"bad tool_use_id": `{"hook_event_name":"PostToolUse","tool_use_id":{}}`,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			r := &recorder{decision: &Decision{Behavior: BehaviorAllow}}
			out, errs := runHook(t, r, in)
			if out != "" {
				t.Fatalf("stdout = %q, want empty", out)
			}
			if len(errs) != 1 {
				t.Fatalf("errors = %v, want exactly one", errs)
			}
			if len(r.events) != 0 {
				t.Fatalf("handler received %v", r.events)
			}
		})
	}
}

func TestHandlerErrorIsSilent(t *testing.T) {
	for _, in := range []string{samplePermissionRequest, samplePostToolUse, sampleStop, sampleSessionEnd} {
		r := &recorder{decision: &Decision{Behavior: BehaviorAllow}, err: errors.New("disk full")}
		out, errs := runHook(t, r, in)
		if out != "" || len(errs) != 1 || !strings.Contains(errs[0].Error(), "disk full") {
			t.Fatalf("stdout = %q, errors = %v", out, errs)
		}
	}
}

func TestHandlerPanicIsSilent(t *testing.T) {
	r := &recorder{panicMsg: "nil map"}
	out, errs := runHook(t, r, samplePermissionRequest)
	if out != "" || len(errs) != 1 || !strings.Contains(errs[0].Error(), "nil map") {
		t.Fatalf("stdout = %q, errors = %v", out, errs)
	}
}

func TestAllowOutput(t *testing.T) {
	r := &recorder{decision: &Decision{Behavior: BehaviorAllow}}
	out, errs := runHook(t, r, samplePermissionRequest)
	want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` + "\n"
	if out != want || len(errs) != 0 {
		t.Fatalf("stdout = %q, errors = %v", out, errs)
	}
}

func TestDenyOutput(t *testing.T) {
	r := &recorder{decision: &Decision{Behavior: BehaviorDeny, Message: "Publishing is done by a human <ops>"}}
	out, errs := runHook(t, r, samplePermissionRequest)
	want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Publishing is done by a human <ops>"}}}` + "\n"
	if out != want || len(errs) != 0 {
		t.Fatalf("stdout = %q, errors = %v", out, errs)
	}
}

func TestInvalidDecisionFallsThrough(t *testing.T) {
	for _, d := range []*Decision{{Behavior: "ask"}, {Behavior: BehaviorDeny}, {Behavior: BehaviorAllow, Message: "x"}} {
		r := &recorder{decision: d}
		out, errs := runHook(t, r, samplePermissionRequest)
		if out != "" || len(errs) != 1 {
			t.Fatalf("decision %+v: stdout = %q, errors = %v", d, out, errs)
		}
	}
}

func TestOtherEventsNeverWriteOutput(t *testing.T) {
	r := &recorder{decision: &Decision{Behavior: BehaviorAllow}}
	for _, in := range []string{samplePostToolUse, samplePostToolUseFail, sampleStop, sampleSessionEnd} {
		if out, _ := runHook(t, r, in); out != "" {
			t.Fatalf("stdout = %q for %s", out, in)
		}
	}
}

func TestOversizedInput(t *testing.T) {
	r := &recorder{}
	big := `{"hook_event_name":"PermissionRequest","tool_input":{"command":"` + strings.Repeat("a", maxInput) + `"}}`
	out, errs := runHook(t, r, big)
	if out != "" || len(errs) != 1 || len(r.events) != 0 {
		t.Fatalf("stdout = %q, errors = %v, events = %v", out, errs, r.events)
	}
}
