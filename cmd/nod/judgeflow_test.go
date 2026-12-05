package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// judgeServer answers the Messages API with body and counts requests. A delay
// longer than the judge timeout simulates a timeout.
func judgeServer(t *testing.T, status int, body string, delay time.Duration) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-release:
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Setenv("NOD_ANTHROPIC_API_KEY", "test-key")
	return &n
}

// judgeServerFunc answers every request with body and passes each request
// body to seen.
func judgeServerFunc(t *testing.T, seen func(string), body string) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		b, _ := io.ReadAll(r.Body)
		seen(string(b))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Setenv("NOD_ANTHROPIC_API_KEY", "test-key")
	return &n
}

func toolAnswer(units string) string {
	return `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","content":[{"type":"tool_use","id":"toolu_1","name":"report_decisions","input":{"units":` + units + `}}],"stop_reason":"tool_use","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`
}

const (
	answerAllow = `[{"index":0,"decision":"allow","matched_allow":1,"reason":"work branch"},{"index":1,"decision":"allow","matched_allow":1,"reason":"tests"}]`
	answerAsk   = `[{"index":0,"decision":"ask","matched_allow":null,"reason":"force"},{"index":1,"decision":"allow","matched_allow":1,"reason":"tests"}]`
	answerBad   = `[{"index":0,"decision":"allow","matched_allow":7,"reason":"x"},{"index":1,"decision":"allow","matched_allow":1,"reason":"tests"}]`
)

func writeCard(t *testing.T, dataDir, slug, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dataDir, "cards"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "cards", slug+".yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const (
	cardGitPush  = "key: git push\nallow:\n  - Push a work branch to origin\n"
	cardMakeTest = "key: make test\nallow:\n  - Run the tests\n"
	cardRmAsk    = "key: rm\nask:\n  - Always ask\n"
	judgedCmd    = "git push origin feat && make test"
	allowOutput  = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` + "\n"
	denyOutput   = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"humans publish"}}}` + "\n"
)

type flowCase struct {
	name    string
	command string
	server  func(t *testing.T) *atomic.Int32 // nil: no API key, no server
	// want[mode] = {stdout, decision, reason}
	want map[string][3]string
	// calls[mode] = API requests expected
	calls map[string]int32
}

func same(stdout, decision, reason string) map[string][3]string {
	return map[string][3]string{"record": {stdout, decision, reason}, "shadow": {stdout, decision, reason}, "enforce": {stdout, decision, reason}}
}

func TestFlowModesAndResults(t *testing.T) {
	okServer := func(units string) func(t *testing.T) *atomic.Int32 {
		return func(t *testing.T) *atomic.Int32 { return judgeServer(t, 200, toolAnswer(units), 0) }
	}
	noCalls := map[string]int32{"record": 0, "shadow": 0, "enforce": 0}
	oneCall := map[string]int32{"record": 0, "shadow": 1, "enforce": 1}
	cases := []flowCase{
		{"hard rule ask", "sudo git push", okServer(answerAllow), same("", "fallthrough", "hard:privilege"), noCalls},
		{"hard rule deny", "npm publish", okServer(answerAllow),
			map[string][3]string{"record": {"", "fallthrough", "hard:no-npm-publish"}, "shadow": {"", "fallthrough", "hard:no-npm-publish"}, "enforce": {denyOutput, "deny", "hard:no-npm-publish"}}, noCalls},
		{"no card", "git push origin feat && make lint", okServer(answerAllow), same("", "fallthrough", "no_card:make lint"), noCalls},
		{"card asks", "git push origin feat && rm x", okServer(answerAllow), same("", "fallthrough", "card_ask:rm"), noCalls},
		{"judge allows", judgedCmd, okServer(answerAllow),
			map[string][3]string{"record": {"", "fallthrough", "record"}, "shadow": {"", "fallthrough", "shadow_allow"}, "enforce": {allowOutput, "allow", "judge_allow"}}, oneCall},
		{"judge asks", judgedCmd, okServer(answerAsk),
			map[string][3]string{"record": {"", "fallthrough", "record"}, "shadow": {"", "fallthrough", "judge_ask"}, "enforce": {"", "fallthrough", "judge_ask"}}, oneCall},
		{"judge answer fails checks", judgedCmd, okServer(answerBad),
			map[string][3]string{"record": {"", "fallthrough", "record"}, "shadow": {"", "fallthrough", "judge_ask"}, "enforce": {"", "fallthrough", "judge_ask"}}, oneCall},
		{"judge API error", judgedCmd, func(t *testing.T) *atomic.Int32 {
			return judgeServer(t, 500, `{"type":"error","error":{"type":"api_error","message":"down"}}`, 0)
		}, map[string][3]string{"record": {"", "fallthrough", "record"}, "shadow": {"", "fallthrough", "judge_error"}, "enforce": {"", "fallthrough", "judge_error"}}, oneCall},
		{"judge timeout", judgedCmd, func(t *testing.T) *atomic.Int32 {
			return judgeServer(t, 200, toolAnswer(answerAllow), 5*time.Second)
		}, map[string][3]string{"record": {"", "fallthrough", "record"}, "shadow": {"", "fallthrough", "judge_error"}, "enforce": {"", "fallthrough", "judge_error"}}, oneCall},
		{"no API key", judgedCmd, nil, same("", "fallthrough", "record"), noCalls},
	}
	for _, c := range cases {
		for _, mode := range []string{"record", "shadow", "enforce"} {
			t.Run(c.name+"/"+mode, func(t *testing.T) {
				dataDir := isolateHome(t)
				writeConfig(t, dataDir, "mode: "+mode+"\nbackend: api\njudge:\n  timeout_ms: 300\nhard:\n  deny:\n    - { id: no-npm-publish, key: \"npm publish\", message: \"humans publish\" }\n")
				writeCard(t, dataDir, "git-push", cardGitPush)
				writeCard(t, dataDir, "make-test", cardMakeTest)
				writeCard(t, dataDir, "rm", cardRmAsk)
				var calls *atomic.Int32
				if c.server != nil {
					calls = c.server(t)
				}
				out, _, code := runCLI(t, permissionRequest(t, "default", "Bash", map[string]string{"command": c.command}, t.TempDir()), "hook")
				if code != 0 {
					t.Fatalf("exit code %d", code)
				}
				want := c.want[mode]
				req := lastRequest(t, dataDir)
				if out != want[0] || req["decision"] != want[1] || req["reason"] != want[2] {
					t.Fatalf("stdout = %q, decision = %v, reason = %v; want %q, %s, %s", out, req["decision"], req["reason"], want[0], want[1], want[2])
				}
				if req["mode"] != mode {
					t.Fatalf("mode = %v", req["mode"])
				}
				if calls != nil && calls.Load() != c.calls[mode] {
					t.Fatalf("%d API requests, want %d", calls.Load(), c.calls[mode])
				}
				pending := len(pendingFiles(t, dataDir))
				if want[1] == "fallthrough" && pending != 1 || want[1] != "fallthrough" && pending != 0 {
					t.Fatalf("%d pending files for decision %s", pending, want[1])
				}
				judged := c.calls[mode] == 1
				if j, _ := req["judge"].(map[string]any); judged != (j != nil) {
					t.Fatalf("judge record = %#v", req["judge"])
				} else if judged {
					if j["model"] != "claude-haiku-5-5" {
						t.Fatalf("judge record = %#v", j)
					}
					if _, ok := j["latency_ms"].(float64); !ok {
						t.Fatalf("no latency: %#v", j)
					}
					if want[2] == "judge_error" && j["error"] == nil || want[2] != "judge_error" && j["units"] == nil {
						t.Fatalf("judge record = %#v", j)
					}
				}
			})
		}
	}
}

func TestFlowRecordsMissingCards(t *testing.T) {
	dataDir := isolateHome(t)
	writeCard(t, dataDir, "git-push", cardGitPush)
	runHookOK(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "make lint && git push && go vet && make lint"}, t.TempDir()))
	req := lastRequest(t, dataDir)
	missing, _ := req["missing_cards"].([]any)
	if len(missing) != 2 || missing[0] != "make lint" || missing[1] != "go vet" || req["reason"] != "no_card:make lint" {
		t.Fatalf("request = %#v", req)
	}
}

func TestFlowNoKeyLogsOncePerDay(t *testing.T) {
	dataDir := isolateHome(t)
	writeConfig(t, dataDir, "mode: shadow\nbackend: api\n")
	writeCard(t, dataDir, "git-push", cardGitPush)
	for i := 0; i < 3; i++ {
		out, _, code := runCLI(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "git push origin feat"}, t.TempDir()), "hook")
		if code != 0 || out != "" {
			t.Fatalf("code = %d, stdout = %q", code, out)
		}
	}
	lines := errorLines(t, dataDir)
	if len(lines) != 1 || !strings.Contains(lines[0], "no API key") {
		t.Fatalf("errors.log = %q", lines)
	}
}

func TestFlowBrokenCardFallsThrough(t *testing.T) {
	dataDir := isolateHome(t)
	writeConfig(t, dataDir, "mode: enforce\n")
	writeCard(t, dataDir, "git-push", "key: git push\nallow: [\n")
	judgeServer(t, 200, toolAnswer(`[{"index":0,"decision":"allow","matched_allow":1,"reason":"x"}]`), 0)
	out, _, code := runCLI(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "git push origin feat"}, t.TempDir()), "hook")
	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
	if req := lastRequest(t, dataDir); req["reason"] != "no_card:git push" {
		t.Fatalf("reason = %v", req["reason"])
	}
	if lines := errorLines(t, dataDir); len(lines) != 1 || !strings.Contains(lines[0], "git-push.yaml") {
		t.Fatalf("errors.log = %q", lines)
	}
}

// fakeClaudeCommand puts a claude script that prints stdout first on PATH,
// standing in for the user's own claude -p (backend claude). It records its
// arguments in the returned file, one per line.
func fakeClaudeCommand(t *testing.T, stdout string) string {
	t.Helper()
	bin := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + argsFile + "'; done\nprintf '%s' '" + stdout + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return argsFile
}

func TestFlowClaudeBackend(t *testing.T) {
	cases := []struct {
		name, stdout, out, decision, reason string
	}{
		{"allows", `{"is_error":false,"structured_output":{"units":` + answerAllow + `}}`, allowOutput, "allow", "judge_allow"},
		{"asks", `{"is_error":false,"structured_output":{"units":` + answerAsk + `}}`, "", "fallthrough", "judge_ask"},
		{"fails", `{"is_error":true,"result":"Not logged in"}`, "", "fallthrough", "judge_error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dataDir := isolateHome(t)
			writeConfig(t, dataDir, "mode: enforce\n")
			writeCard(t, dataDir, "git-push", cardGitPush)
			writeCard(t, dataDir, "make-test", cardMakeTest)
			// A key in the hook's environment must not switch the backend.
			t.Setenv("NOD_ANTHROPIC_API_KEY", "test-key")
			argsFile := fakeClaudeCommand(t, c.stdout)
			out, _, code := runCLI(t, permissionRequest(t, "default", "Bash", map[string]string{"command": judgedCmd}, t.TempDir()), "hook")
			if code != 0 || out != c.out {
				t.Fatalf("code = %d, stdout = %q, want %q", code, out, c.out)
			}
			req := lastRequest(t, dataDir)
			if req["decision"] != c.decision || req["reason"] != c.reason {
				t.Fatalf("decision = %v, reason = %v", req["decision"], req["reason"])
			}
			if j, _ := req["judge"].(map[string]any); j == nil || j["model"] != "claude-haiku-5-5" {
				t.Fatalf("judge record = %#v", req["judge"])
			}
			args, err := os.ReadFile(argsFile)
			if err != nil || !strings.Contains(string(args), "--json-schema\n") || !strings.Contains(string(args), "Judge every unit of this call.") {
				t.Fatalf("claude was not called as the judge: %q, %v", args, err)
			}
		})
	}
}

func TestFlowNoClaudeLogsOncePerDay(t *testing.T) {
	dataDir := isolateHome(t)
	writeConfig(t, dataDir, "mode: enforce\n")
	writeCard(t, dataDir, "git-push", cardGitPush)
	for i := 0; i < 3; i++ {
		out, _, code := runCLI(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "git push origin feat"}, t.TempDir()), "hook")
		if code != 0 || out != "" {
			t.Fatalf("code = %d, stdout = %q", code, out)
		}
		if req := lastRequest(t, dataDir); req["reason"] != "record" {
			t.Fatalf("reason = %v", req["reason"])
		}
	}
	lines := errorLines(t, dataDir)
	if len(lines) != 1 || !strings.Contains(lines[0], "no claude command") {
		t.Fatalf("errors.log = %q", lines)
	}
}
