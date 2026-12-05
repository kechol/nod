package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func debugFiles(t *testing.T, dataDir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dataDir, "debug", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDebugDumpSavesInputAndSurroundings(t *testing.T) {
	dataDir := isolateHome(t)
	t.Setenv("NOD_DEBUG_DUMP", "1")
	t.Setenv("NOD_ANTHROPIC_API_KEY", "secret-value")
	t.Setenv("CLAUDECODE", "1")
	tr := transcriptFile(t, userText("push it"), toolUse("t1", "git push"), toolResult("t1", "The user doesn't want to proceed with this tool use.", true))
	in := hookEvent(t, "PermissionRequest", "s1", tr, "git push origin feat", "")
	runHookOK(t, in)

	files := debugFiles(t, dataDir)
	if len(files) != 1 || !strings.Contains(filepath.Base(files[0]), "-PermissionRequest-") {
		t.Fatalf("debug files = %v", files)
	}
	fi, err := os.Stat(files[0])
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", fi.Mode(), err)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("secret-value")) || bytes.Contains(b, []byte("push it")) {
		t.Fatalf("dump holds an environment value or transcript text:\n%s", b)
	}
	var d struct {
		Input      json.RawMessage `json:"input"`
		Transcript struct {
			Size      int64    `json:"size"`
			LastLines []string `json:"last_lines"`
		} `json:"transcript"`
		EnvSet       map[string]bool `json:"env_set"`
		ClaudeOnPath bool            `json:"claude_on_path"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	var got, want any
	_ = json.Unmarshal(d.Input, &got)
	_ = json.Unmarshal([]byte(in), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("input = %s, want %s", d.Input, in)
	}
	trInfo, _ := os.Stat(tr)
	if d.Transcript.Size != trInfo.Size() || !reflect.DeepEqual(d.Transcript.LastLines, []string{"user:string", "assistant:tool_use", "user:tool_result(error)"}) {
		t.Fatalf("transcript = %+v", d.Transcript)
	}
	if !reflect.DeepEqual(d.EnvSet, map[string]bool{"ANTHROPIC_API_KEY": false, "NOD_ANTHROPIC_API_KEY": true, "CLAUDECODE": true}) || d.ClaudeOnPath {
		t.Fatalf("env_set = %v, claude_on_path = %v", d.EnvSet, d.ClaudeOnPath)
	}
	// The hook itself still ran on the same input.
	if req := lastRequest(t, dataDir); req["reason"] == nil {
		t.Fatalf("request = %#v", req)
	}
}

func TestDebugDumpKeepsInvalidInput(t *testing.T) {
	dataDir := isolateHome(t)
	t.Setenv("NOD_DEBUG_DUMP", "1")
	if _, _, code := runCLI(t, "not json", "hook"); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	files := debugFiles(t, dataDir)
	if len(files) != 1 || !strings.Contains(filepath.Base(files[0]), "-unknown-") {
		t.Fatalf("debug files = %v", files)
	}
	if b, _ := os.ReadFile(files[0]); !bytes.Contains(b, []byte(`"input_text": "not json"`)) {
		t.Fatalf("dump = %s", b)
	}
}

func TestNoDebugDumpByDefault(t *testing.T) {
	dataDir := isolateHome(t)
	runHookOK(t, hookEvent(t, "PermissionRequest", "s1", "", "git status --short", ""))
	if files := debugFiles(t, dataDir); len(files) != 0 {
		t.Fatalf("debug files = %v", files)
	}
}
