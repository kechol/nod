package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, dataDir, content string) {
	t.Helper()
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func permissionRequest(t *testing.T, mode, tool string, toolInput any, cwd string) string {
	t.Helper()
	ti, err := json.Marshal(toolInput)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{
		"session_id": "s1", "cwd": cwd, "permission_mode": mode, "hook_event_name": "PermissionRequest",
		"tool_name": tool, "tool_input": json.RawMessage(ti),
	})
	return string(in)
}

func lastRequest(t *testing.T, dataDir string) map[string]any {
	t.Helper()
	evs := readEvents(t, dataDir)
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i]["type"] == "request" {
			return evs[i]
		}
	}
	t.Fatal("no request event")
	return nil
}

func TestHookReasons(t *testing.T) {
	cases := []struct {
		name, tool string
		input      any
		reason     string
	}{
		{"no card", "Bash", map[string]string{"command": "git status"}, "no_card:git status"},
		{"first key without card", "Bash", map[string]string{"command": "cd sub && make test && git push"}, "no_card:make test"},
		{"privilege", "Bash", map[string]string{"command": "sudo make install"}, "hard:privilege"},
		{"write outside", "Bash", map[string]string{"command": "echo x > /etc/hosts"}, "hard:write-outside"},
		{"sensitive", "Bash", map[string]string{"command": "cat ~/.ssh/id_rsa"}, "hard:sensitive-path"},
		{"unsupported", "Bash", map[string]string{"command": "for f in *; do rm $f; done"}, "unsupported_syntax"},
		{"parse error", "Bash", map[string]string{"command": "echo 'unterminated"}, "unsupported_syntax"},
		{"trivial only", "Bash", map[string]string{"command": "cd sub && echo hi && pwd"}, "trivial"},
		{"webfetch", "WebFetch", map[string]string{"url": "https://example.com/a"}, "no_card:WebFetch:example.com"},
		{"webfetch invalid", "WebFetch", map[string]string{"url": "nope"}, "invalid_url"},
		{"mcp", "mcp__github__create_issue", map[string]string{"title": "x"}, "no_card:mcp:github/create_issue"},
		{"mcp too large", "mcp__github__create_issue", map[string]string{"body": strings.Repeat("x", 3000)}, "input_too_large"},
		{"other tool", "Edit", map[string]string{"file_path": "/x"}, "no_key"},
		{"bash without command", "Bash", map[string]string{"description": "x"}, "invalid_input"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dataDir := isolateHome(t)
			cwd := t.TempDir()
			runHookOK(t, permissionRequest(t, "default", c.tool, c.input, cwd))
			req := lastRequest(t, dataDir)
			if req["reason"] != c.reason || req["decision"] != "fallthrough" {
				t.Fatalf("reason = %v, decision = %v, want %s", req["reason"], req["decision"], c.reason)
			}
			if n := len(pendingFiles(t, dataDir)); n != 1 {
				t.Fatalf("%d pending files, want 1", n)
			}
		})
	}
}

func TestHookRecordsUnits(t *testing.T) {
	dataDir := isolateHome(t)
	cwd := t.TempDir()
	runHookOK(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "timeout 5 git -C .. push origin feat | tee log"}, cwd))
	units, _ := lastRequest(t, dataDir)["units"].([]any)
	if len(units) != 2 {
		t.Fatalf("units = %#v", units)
	}
	first := units[0].(map[string]any)
	if first["key"] != "git push" || first["via"].([]any)[0] != "timeout" || first["eff_cwd"] != cwd {
		t.Fatalf("first unit = %#v", first)
	}
	second := units[1].(map[string]any)
	if second["key"] != "tee" || second["stdin_pipe"] != true {
		t.Fatalf("second unit = %#v", second)
	}
}

func TestHookPlanModeAlwaysFallsThrough(t *testing.T) {
	dataDir := isolateHome(t)
	writeConfig(t, dataDir, "mode: enforce\nhard:\n  deny:\n    - { id: no-rm, key: \"rm\", message: \"no\" }\n")
	out, _, code := runCLI(t, permissionRequest(t, "plan", "Bash", map[string]string{"command": "rm x"}, t.TempDir()), "hook")
	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
	if req := lastRequest(t, dataDir); req["reason"] != "plan_mode" || req["units"] != nil {
		t.Fatalf("request = %#v", req)
	}
}

func TestHookConfiguredHardRules(t *testing.T) {
	cfg := `hard:
  ask:
    - { id: prod-kubectl, key: "kubectl *", match: "--context[= ]prod" }
  deny:
    - { id: no-npm-publish, key: "npm publish", message: "Publishing is done by a human" }
`
	for _, mode := range []string{"record", "shadow", "enforce"} {
		t.Run(mode, func(t *testing.T) {
			dataDir := isolateHome(t)
			writeConfig(t, dataDir, "mode: "+mode+"\n"+cfg)

			out, _, code := runCLI(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "npm publish"}, t.TempDir()), "hook")
			if code != 0 {
				t.Fatalf("code = %d", code)
			}
			req := lastRequest(t, dataDir)
			if req["reason"] != "hard:no-npm-publish" {
				t.Fatalf("reason = %v", req["reason"])
			}
			if mode == "enforce" {
				want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Publishing is done by a human"}}}` + "\n"
				if out != want || req["decision"] != "deny" {
					t.Fatalf("stdout = %q, decision = %v", out, req["decision"])
				}
				if n := len(pendingFiles(t, dataDir)); n != 0 {
					t.Fatalf("deny created %d pending files", n)
				}
			} else if out != "" || req["decision"] != "fallthrough" {
				t.Fatalf("stdout = %q, decision = %v", out, req["decision"])
			}

			runHookOK(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "kubectl --context prod delete pod x"}, t.TempDir()))
			if req := lastRequest(t, dataDir); req["reason"] != "hard:prod-kubectl" || req["decision"] != "fallthrough" {
				t.Fatalf("ask rule: %#v", req)
			}
		})
	}
}

func TestHookBuiltinRuleWinsOverConfiguredAsk(t *testing.T) {
	dataDir := isolateHome(t)
	writeConfig(t, dataDir, "hard:\n  ask:\n    - { id: any-sudo, key: \"sudo\" }\n")
	runHookOK(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "sudo ls"}, t.TempDir()))
	if req := lastRequest(t, dataDir); req["reason"] != "hard:privilege" {
		t.Fatalf("reason = %v", req["reason"])
	}
}

func TestHookPassesCDPATH(t *testing.T) {
	cwd := t.TempDir()
	for _, cdpath := range []string{"", "/elsewhere"} {
		dataDir := isolateHome(t)
		t.Setenv("CDPATH", cdpath)
		runHookOK(t, permissionRequest(t, "default", "Bash", map[string]string{"command": "cd sub && make"}, cwd))
		units, _ := lastRequest(t, dataDir)["units"].([]any)
		got, _ := units[1].(map[string]any)["eff_cwd"].(string)
		want := filepath.Join(cwd, "sub")
		if cdpath != "" {
			want = ""
		}
		if got != want {
			t.Errorf("CDPATH=%q: eff_cwd = %q, want %q", cdpath, got, want)
		}
	}
}
