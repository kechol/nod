package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	"github.com/kechol/nod/internal/store"
)

// debugDumpEnv turns on the field-verification dump of spec §12 (D-057).
const debugDumpEnv = "NOD_DEBUG_DUMP"

// debugTail is how much of the transcript's end is read to describe its last
// lines.
const debugTail = 256 << 10

// debugLines is how many of the transcript's last lines are described.
const debugLines = 8

// dumpEnvNames are reported as set or unset, never with their values (V6).
var dumpEnvNames = []string{"ANTHROPIC_API_KEY", "NOD_ANTHROPIC_API_KEY", "CLAUDECODE"}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]`)

type debugDump struct {
	TS           string          `json:"ts"`
	Input        json.RawMessage `json:"input,omitempty"`
	InputText    string          `json:"input_text,omitempty"`
	Transcript   *transcriptTail `json:"transcript,omitempty"`
	EnvSet       map[string]bool `json:"env_set"`
	ClaudeOnPath bool            `json:"claude_on_path"`
}

// transcriptTail describes the transcript when the hook ran (V5): its size
// and the kinds of its last lines, such as "user:tool_result" or
// "assistant:tool_use".
type transcriptTail struct {
	Size      int64    `json:"size"`
	LastLines []string `json:"last_lines"`
	Error     string   `json:"error,omitempty"`
}

// dumpHookInput saves raw, the hook's input exactly as received, with what
// the hook could see of its environment to debug/ in the data directory.
func dumpHookInput(dir *store.Dir, now time.Time, raw []byte) error {
	var head struct {
		Event          string `json:"hook_event_name"`
		TranscriptPath string `json:"transcript_path"`
	}
	d := debugDump{TS: now.UTC().Format(time.RFC3339Nano), EnvSet: map[string]bool{}}
	if json.Valid(raw) {
		d.Input = raw
		_ = json.Unmarshal(raw, &head)
	} else {
		d.InputText = string(raw)
	}
	if head.TranscriptPath != "" {
		d.Transcript = describeTranscript(head.TranscriptPath)
	}
	for _, name := range dumpEnvNames {
		d.EnvSet[name] = os.Getenv(name) != ""
	}
	_, err := exec.LookPath("claude")
	d.ClaudeOnPath = err == nil
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	sub, err := dir.EnsureDir("debug")
	if err != nil {
		return err
	}
	event := unsafeName.ReplaceAllString(head.Event, "")
	if event == "" {
		event = "unknown"
	}
	name := fmt.Sprintf("%s-%s-%s.json", now.UTC().Format("20060102T150405Z"), event, store.NewID(now))
	return store.WriteFileAtomic(filepath.Join(sub, name), append(b, '\n'))
}

func describeTranscript(path string) *transcriptTail {
	t := &transcriptTail{LastLines: []string{}}
	f, err := os.Open(path)
	if err != nil {
		t.Error = err.Error()
		return t
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		t.Error = err.Error()
		return t
	}
	t.Size = fi.Size()
	off := t.Size - debugTail
	if off < 0 {
		off = 0
	}
	buf := make([]byte, t.Size-off)
	if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
		t.Error = err.Error()
		return t
	}
	lines := bytes.Split(bytes.TrimRight(buf, "\n"), []byte("\n"))
	if off > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	if len(lines) > debugLines {
		lines = lines[len(lines)-debugLines:]
	}
	for _, l := range lines {
		t.LastLines = append(t.LastLines, lineKind(l))
	}
	return t
}

// lineKind names a transcript line by its type and the kinds of its content
// blocks, without any of its text.
func lineKind(l []byte) string {
	var v struct {
		Type    string `json:"type"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(l, &v) != nil {
		return "unparsable"
	}
	kind := v.Type
	var blocks []struct {
		Type    string `json:"type"`
		IsError bool   `json:"is_error"`
	}
	var s string
	switch {
	case json.Unmarshal(v.Message.Content, &s) == nil:
		kind += ":string"
	case json.Unmarshal(v.Message.Content, &blocks) == nil:
		for _, b := range blocks {
			kind += ":" + b.Type
			if b.IsError {
				kind += "(error)"
			}
		}
	}
	return kind
}
