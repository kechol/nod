package judge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/kechol/nod/internal/store"
)

// fakeAPI serves POST /v1/messages with handler and counts the requests.
func fakeAPI(t *testing.T, handler func(w http.ResponseWriter, body map[string]any)) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.URL.Path != "/v1/messages" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Api-Key") != "test-key" && r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("API key not sent: %v", r.Header)
		}
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(b, &body); err != nil {
			t.Errorf("request body: %v", err)
		}
		handler(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func toolUseResponse(w http.ResponseWriter, input string) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
"content":[{"type":"tool_use","id":"toolu_1","name":"report_decisions","input":`+input+`}],
"stop_reason":"tool_use","stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":5}}`)
}

func caller(srv *httptest.Server, timeout time.Duration) *AnthropicCaller {
	return NewAnthropicCaller("test-key", "claude-haiku-5-5", timeout, option.WithBaseURL(srv.URL))
}

var testPrompt = Prompt{System: "sys", User: "user"}

func TestCallForcesTheTool(t *testing.T) {
	var got map[string]any
	srv, n := fakeAPI(t, func(w http.ResponseWriter, body map[string]any) {
		got = body
		toolUseResponse(w, `{"units":[{"index":0,"decision":"allow","matched_allow":1,"reason":"ok"}]}`)
	})
	raw, err := caller(srv, 5*time.Second).Call(context.Background(), testPrompt)
	if err != nil {
		t.Fatal(err)
	}
	var out Output
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Units) != 1 || *out.Units[0].MatchedAllow != 1 {
		t.Fatalf("output %s: %v", raw, err)
	}
	if n.Load() != 1 {
		t.Fatalf("%d requests", n.Load())
	}
	if got["model"] != "claude-haiku-5-5" {
		t.Errorf("model = %v", got["model"])
	}
	choice, _ := got["tool_choice"].(map[string]any)
	if choice["type"] != "tool" || choice["name"] != ToolName {
		t.Errorf("tool_choice = %v", got["tool_choice"])
	}
	if th, _ := got["thinking"].(map[string]any); th["type"] != "disabled" {
		t.Errorf("thinking = %v", got["thinking"])
	}
	tools, _ := got["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != ToolName || tools[0].(map[string]any)["strict"] != true {
		t.Errorf("tools = %v", got["tools"])
	}
	sys, _ := got["system"].([]any)
	if len(sys) != 1 || sys[0].(map[string]any)["text"] != "sys" {
		t.Errorf("system = %v", got["system"])
	}
}

func TestCallErrorsDoNotRetry(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusBadRequest} {
		srv, n := fakeAPI(t, func(w http.ResponseWriter, _ map[string]any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":"boom"}}`)
		})
		if _, err := caller(srv, 5*time.Second).Call(context.Background(), testPrompt); err == nil {
			t.Fatalf("status %d: no error", status)
		}
		if n.Load() != 1 {
			t.Fatalf("status %d: %d requests, want 1 (no retries)", status, n.Load())
		}
	}
}

func TestCallTimeout(t *testing.T) {
	release := make(chan struct{})
	srv, _ := fakeAPI(t, func(w http.ResponseWriter, _ map[string]any) {
		<-release
		toolUseResponse(w, `{"units":[]}`)
	})
	defer close(release)
	start := time.Now()
	_, err := caller(srv, 200*time.Millisecond).Call(context.Background(), testPrompt)
	if err == nil {
		t.Fatal("no timeout error")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("timeout took %v", d)
	}
}

func TestCallWithoutToolUse(t *testing.T) {
	cases := map[string]string{
		"text only":  `{"id":"m","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"allow"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`,
		"refusal":    `{"id":"m","type":"message","role":"assistant","model":"m","content":[],"stop_reason":"refusal","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`,
		"other tool": `{"id":"m","type":"message","role":"assistant","model":"m","content":[{"type":"tool_use","id":"t","name":"other","input":{}}],"stop_reason":"tool_use","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`,
	}
	for name, body := range cases {
		srv, _ := fakeAPI(t, func(w http.ResponseWriter, _ map[string]any) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, body)
		})
		if _, err := caller(srv, time.Second).Call(context.Background(), testPrompt); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestJudgeDecideEndToEnd(t *testing.T) {
	var userText string
	srv, _ := fakeAPI(t, func(w http.ResponseWriter, body map[string]any) {
		msgs := body["messages"].([]any)
		content := msgs[0].(map[string]any)["content"].([]any)
		userText = content[0].(map[string]any)["text"].(string)
		toolUseResponse(w, `{"units":[{"index":0,"decision":"ask","matched_allow":null,"reason":"force push"}]}`)
	})
	j := &Judge{Caller: caller(srv, time.Second), Limits: Limits{Messages: 3, MaxChars: 500}}
	in := bashInput(t, `{"command":"git push --force"}`, nil, nil)
	res, err := j.Decide(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Units) != 1 || res.Units[0].Decision != "ask" || res.Units[0].MatchedAllow != nil || res.Units[0].Reason != "force push" || res.Allowed {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(userText, `"command": "git push --force"`) {
		t.Fatalf("prompt not sent: %s", userText)
	}
}

func TestResolveAPIKey(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if k, err := ResolveAPIKey(env(map[string]string{"NOD_ANTHROPIC_API_KEY": "a", "ANTHROPIC_API_KEY": "b"})); k != "a" || err != nil {
		t.Fatalf("%q %v", k, err)
	}
	if k, err := ResolveAPIKey(env(map[string]string{"NOD_ANTHROPIC_API_KEY": "", "ANTHROPIC_API_KEY": "b"})); k != "b" || err != nil {
		t.Fatalf("%q %v", k, err)
	}
	if _, err := ResolveAPIKey(env(nil)); err != ErrNoAPIKey {
		t.Fatalf("%v", err)
	}
}

func TestNoKeyNoticeOncePerDay(t *testing.T) {
	d, err := store.Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	day1 := time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)
	for i, want := range []bool{true, false, false} {
		due, err := NoKeyNoticeDue(d, day1.Add(time.Duration(i)*time.Hour))
		if err != nil || due != want {
			t.Fatalf("call %d: due = %v, %v", i, due, err)
		}
	}
	if due, _ := NoKeyNoticeDue(d, day1.Add(24*time.Hour)); !due {
		t.Fatal("next day not due")
	}
}

const forcedRejected = `{"type":"error","error":{"type":"invalid_request_error","message":"tool_choice: type \"tool\" and \"any\" are not supported for this model."}}`

func TestToolCallerFallsBackToAuto(t *testing.T) {
	var bodies []map[string]any
	srv, n := fakeAPI(t, func(w http.ResponseWriter, body map[string]any) {
		bodies = append(bodies, body)
		if len(bodies) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, forcedRejected)
			return
		}
		toolUseResponse(w, `{"units":[]}`)
	})
	c := NewToolCaller("test-key", "claude-sonnet-5-5", 5*time.Second, JudgeTool(), true, option.WithBaseURL(srv.URL))
	if _, err := c.Call(context.Background(), testPrompt); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 2 {
		t.Fatalf("%d requests, want 2", n.Load())
	}
	if choice := bodies[1]["tool_choice"].(map[string]any); choice["type"] != "auto" {
		t.Fatalf("fallback tool_choice = %v", choice)
	}
	if _, ok := bodies[1]["thinking"]; ok {
		t.Fatalf("fallback still sends thinking: %v", bodies[1]["thinking"])
	}
	sys := bodies[1]["system"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(sys, "Call the report_decisions tool exactly once") {
		t.Fatalf("fallback system = %q", sys)
	}
}

func TestJudgeCallerNeverFallsBack(t *testing.T) {
	srv, n := fakeAPI(t, func(w http.ResponseWriter, _ map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, forcedRejected)
	})
	if _, err := caller(srv, time.Second).Call(context.Background(), testPrompt); err == nil {
		t.Fatal("no error")
	}
	if n.Load() != 1 {
		t.Fatalf("%d requests, want 1", n.Load())
	}
}

func TestToolCallerOtherErrorsDoNotFallBack(t *testing.T) {
	srv, n := fakeAPI(t, func(w http.ResponseWriter, _ map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens is too large"}}`)
	})
	c := NewToolCaller("test-key", "m", time.Second, JudgeTool(), true, option.WithBaseURL(srv.URL))
	if _, err := c.Call(context.Background(), testPrompt); err == nil || n.Load() != 1 {
		t.Fatalf("err = %v, %d requests", err, n.Load())
	}
}
