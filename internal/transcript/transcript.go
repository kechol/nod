// Package transcript reads the Claude Code session transcript: the text the
// human typed, and how a tool call was answered (spec §6.2, §7.2).
//
// The transcript format is not documented. The reader expects JSONL whose
// lines carry "type" ("user" or "assistant") and "message" with "role" and
// "content" (a string or a list of blocks); anything else is skipped, and a
// tool call it cannot find is reported as not found, never as a denial (P7).
package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
)

// maxRead bounds how much of a transcript is read, from its end.
const maxRead = 8 << 20

type line struct {
	Type        string `json:"type"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	RowSource   string `json:"rowSource"`
	Message     struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// readLines decodes the last maxRead bytes of path. A partial first line is
// dropped, and lines that do not decode are skipped.
func readLines(path string) ([]line, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	partial := false
	if fi.Size() > maxRead {
		if _, err := f.Seek(fi.Size()-maxRead, io.SeekStart); err != nil {
			return nil, err
		}
		partial = true
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), maxRead)
	var out []line
	for sc.Scan() {
		if partial {
			partial = false
			continue
		}
		b := bytes.TrimSpace(sc.Bytes())
		if len(b) == 0 {
			continue
		}
		var l line
		if json.Unmarshal(b, &l) != nil {
			continue
		}
		out = append(out, l)
	}
	return out, sc.Err()
}

func blocks(raw json.RawMessage) ([]block, string) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return nil, s
	}
	var bs []block
	if json.Unmarshal(raw, &bs) == nil {
		return bs, ""
	}
	return nil, ""
}

// UserMessages returns the last n messages the human typed in the main
// conversation, oldest first, each cut to maxChars characters. Entries that
// carry a tool_result, meta entries (such as command output), entries with a
// rowSource (lines Claude Code writes itself, such as an interruption notice,
// a task notification or local command output) and subagent lines are not
// the human's words and are left out. A missing transcript gives no messages.
func UserMessages(path string, n, maxChars int) ([]string, error) {
	if n <= 0 || path == "" {
		return nil, nil
	}
	lines, err := readLines(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var msgs []string
	for _, l := range lines {
		if l.Type != "user" || l.Message.Role != "user" || l.IsMeta || l.IsSidechain || l.RowSource != "" {
			continue
		}
		bs, text := blocks(l.Message.Content)
		hasResult := false
		var parts []string
		if text != "" {
			parts = append(parts, text)
		}
		for _, b := range bs {
			switch b.Type {
			case "tool_result":
				hasResult = true
			case "text":
				parts = append(parts, b.Text)
			}
		}
		if hasResult {
			continue
		}
		msg := strings.TrimSpace(strings.Join(parts, "\n"))
		if msg == "" || strings.HasPrefix(msg, "<") && isCommandTag(msg) {
			continue
		}
		if r := []rune(msg); maxChars > 0 && len(r) > maxChars {
			msg = string(r[:maxChars]) + "…"
		}
		msgs = append(msgs, msg)
	}
	if len(msgs) > n {
		msgs = msgs[len(msgs)-n:]
	}
	return msgs, nil
}

// isCommandTag reports text that Claude Code writes on the user's behalf
// for slash commands and local command output.
func isCommandTag(s string) bool {
	for _, p := range []string{"<command-name>", "<command-message>", "<local-command-stdout>", "<local-command-stderr>", "<local-command-caveat>"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// Answer is how a tool call was settled in the transcript.
type Answer int

// Answers.
const (
	NotFound Answer = iota
	Allowed
	Denied
)

// denialMarkers are phrases of the tool_result Claude Code writes when the
// user rejects a permission prompt.
var denialMarkers = []string{
	"doesn't want to proceed with this tool use",
	"tool use was rejected",
}

// reasonMarkers introduce the reason text the user typed with a denial.
var reasonMarkers = []string{"the user said:\n", "the user said:"}

// reasonEnd starts the note Claude Code appends after the user's reason.
const reasonEnd = "\n\nNote: "

// Find looks for the latest tool_use with toolName and an input equal to
// toolInput (as canonical JSON) and reads its tool_result: a normal result is
// Allowed, a rejection is Denied with the user's reason text when present,
// and anything else — no such call, no result yet, a format nod does not
// know — is NotFound.
func Find(path, toolName string, toolInput []byte, canonical func([]byte) ([]byte, error)) (Answer, string, error) {
	lines, err := readLines(path)
	if errors.Is(err, os.ErrNotExist) {
		return NotFound, "", nil
	}
	if err != nil {
		return NotFound, "", err
	}
	want, err := canonical(toolInput)
	if err != nil {
		return NotFound, "", err
	}
	id := ""
	for _, l := range lines {
		if l.Type != "assistant" {
			continue
		}
		bs, _ := blocks(l.Message.Content)
		for _, b := range bs {
			if b.Type != "tool_use" || b.Name != toolName || b.ID == "" {
				continue
			}
			got, err := canonical(b.Input)
			if err == nil && bytes.Equal(got, want) {
				id = b.ID
			}
		}
	}
	if id == "" {
		return NotFound, "", nil
	}
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if l.Type != "user" {
			continue
		}
		bs, _ := blocks(l.Message.Content)
		for _, b := range bs {
			if b.Type != "tool_result" || b.ToolUseID != id {
				continue
			}
			text := resultText(b.Content)
			if b.IsError && isDenial(text) {
				return Denied, denialReason(text), nil
			}
			return Allowed, "", nil
		}
	}
	return NotFound, "", nil
}

func resultText(raw json.RawMessage) string {
	bs, s := blocks(raw)
	if s != "" {
		return s
	}
	var parts []string
	for _, b := range bs {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func isDenial(text string) bool {
	lower := strings.ToLower(text)
	for _, m := range denialMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func denialReason(text string) string {
	lower := strings.ToLower(text)
	for _, m := range reasonMarkers {
		if i := strings.LastIndex(lower, m); i >= 0 {
			reason := text[i+len(m):]
			if j := strings.LastIndex(reason, reasonEnd); j >= 0 {
				reason = reason[:j]
			}
			return strings.TrimSpace(reason)
		}
	}
	return ""
}
