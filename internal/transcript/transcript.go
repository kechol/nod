// Package transcript reads the session transcript of the agent: the text the
// human typed, and how a tool call was answered (spec §6.2, §7.2). This file
// reads Claude Code's transcript, and codex.go Codex's rollout.
//
// The transcript format is not documented. The reader expects JSONL whose
// lines carry "type" ("user" or "assistant") and "message" with "role" and
// "content" (a string or a list of blocks); anything else is skipped, and a
// tool call it cannot find is reported as not found, never as a denial (P7).
package transcript

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

// maxRead bounds how much of a transcript is read, from its end.
const maxRead = 8 << 20

type line struct {
	Type        string `json:"type"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	RowSource   string `json:"rowSource"`
	// ToolDenialKind says who rejected the tool call whose result the line
	// carries: "user-rejected" for the user, other values for Claude Code's
	// own rules and classifier (V3 in spec §12).
	ToolDenialKind string `json:"toolDenialKind"`
	Message        struct {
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

// chunkSize is how much of the transcript is read at a time, from its end.
const chunkSize = 64 << 10

// eachLineBackward calls fn on the lines in the last maxRead bytes of path,
// the last line first, until fn returns true. A partial first line is
// dropped. Reading stops with fn, so a hook that needs only the latest lines
// does not read the whole transcript. The bytes given to fn are never reused,
// so fn may keep them.
func eachLineBackward(path string, fn func(b []byte) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	limit := max(fi.Size()-maxRead, 0)
	pos := fi.Size()
	// tail holds, last piece first, the data after pos that is not yet a whole
	// line because its start lies before pos. The pieces are joined once, when
	// the line's start is found, so a line longer than a chunk is not copied
	// and searched again for every chunk.
	var tail [][]byte
	line := func(head []byte) []byte {
		if len(tail) == 0 {
			return head
		}
		n := len(head)
		for _, p := range tail {
			n += len(p)
		}
		b := make([]byte, 0, n)
		b = append(b, head...)
		for i := len(tail) - 1; i >= 0; i-- {
			b = append(b, tail[i]...)
		}
		tail = tail[:0]
		return b
	}
	emit := func(b []byte) bool {
		b = bytes.TrimSpace(b)
		return len(b) > 0 && fn(b)
	}
	for pos > limit {
		n := min(int64(chunkSize), pos-limit)
		pos -= n
		buf := make([]byte, n)
		if _, err := f.ReadAt(buf, pos); err != nil && err != io.EOF {
			return err
		}
		end := len(buf)
		for i := end - 1; i >= 0; i-- {
			if buf[i] != '\n' {
				continue
			}
			b := buf[i+1 : end]
			if end == len(buf) {
				b = line(b)
			}
			if emit(b) {
				return nil
			}
			end = i
		}
		if end == len(buf) {
			tail = append(tail, buf)
		} else if end > 0 {
			tail = append(tail[:0], buf[:end])
		}
	}
	// What is left starts the file, or is cut by maxRead and dropped.
	if limit == 0 {
		emit(line(nil))
	}
	return nil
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
	var msgs []string
	err := eachLineBackward(path, func(raw []byte) bool {
		var l line
		if json.Unmarshal(raw, &l) != nil || l.Type != "user" || l.Message.Role != "user" || l.IsMeta || l.IsSidechain || l.RowSource != "" {
			return false
		}
		bs, text := blocks(l.Message.Content)
		var parts []string
		if text != "" {
			parts = append(parts, text)
		}
		for _, b := range bs {
			switch b.Type {
			case "tool_result":
				return false
			case "text":
				parts = append(parts, b.Text)
			}
		}
		msg := strings.TrimSpace(strings.Join(parts, "\n"))
		if msg == "" || strings.HasPrefix(msg, "<") && isCommandTag(msg) {
			return false
		}
		msgs = append(msgs, cut(msg, maxChars))
		return len(msgs) == n
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slices.Reverse(msgs)
	return msgs, nil
}

// cut shortens msg to maxChars characters, marking the cut with "…".
func cut(msg string, maxChars int) string {
	if r := []rune(msg); maxChars > 0 && len(r) > maxChars {
		return string(r[:maxChars]) + "…"
	}
	return msg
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

// denialPrefix starts the tool_result Claude Code writes when the user
// rejects a permission prompt.
const denialPrefix = "the user doesn't want to proceed with this tool use"

// reasonMarkers introduce the reason text the user typed with a denial.
var reasonMarkers = []string{"the user said:\n", "the user said:"}

// reasonEnd starts the note Claude Code appends after the user's reason.
const reasonEnd = "\n\nNote: "

// Find looks for the latest tool_use with toolName and an input equal to
// toolInput (as canonical JSON) and reads its tool_result: a normal result is
// Allowed, a rejection by the user is Denied with the user's reason text when
// present, and anything else — no such call, no result yet, a rejection by
// Claude Code's own rules or classifier, a format nod does not know — is
// NotFound. The line's toolDenialKind says who rejected; without it, only an
// error result that starts with Claude Code's rejection text is Denied.
func Find(path, toolName string, toolInput []byte, canonical func([]byte) ([]byte, error)) (Answer, string, error) {
	want, err := canonical(toolInput)
	if err != nil {
		return NotFound, "", err
	}
	// Results come after their call, so reading backwards meets them first;
	// they are kept undecoded until the call is found. Lines are decoded only
	// when they hold the words a call or a result needs, so that a call that
	// is not in the transcript costs little to look for.
	var results [][]byte
	quotedName := []byte(strconv.Quote(toolName))
	answer, reason := NotFound, ""
	err = eachLineBackward(path, func(raw []byte) bool {
		// The byte checks only skip lines that cannot matter; what a line is
		// is decided on its decoded value, since a call's input may hold the
		// words of a result.
		if bytes.Contains(raw, []byte(`"tool_result"`)) {
			results = append(results, raw)
		}
		if !bytes.Contains(raw, []byte(`"tool_use"`)) || !bytes.Contains(raw, quotedName) {
			return false
		}
		var l line
		if json.Unmarshal(raw, &l) != nil || l.Type != "assistant" {
			return false
		}
		bs, _ := blocks(l.Message.Content)
		for i := len(bs) - 1; i >= 0; i-- {
			b := bs[i]
			if b.Type != "tool_use" || b.Name != toolName || b.ID == "" {
				continue
			}
			got, err := canonical(b.Input)
			if err != nil || !bytes.Equal(got, want) {
				continue
			}
			if r, kind, ok := findResult(results, b.ID); ok {
				text := resultText(r.Content)
				switch {
				case kind == "user-rejected":
					answer, reason = Denied, denialReason(text)
				case kind != "":
					// Rejected by Claude Code, not answered by the user.
				case r.IsError && isDenial(text):
					answer, reason = Denied, denialReason(text)
				default:
					answer = Allowed
				}
			}
			return true
		}
		return false
	})
	if errors.Is(err, os.ErrNotExist) {
		return NotFound, "", nil
	}
	if err != nil {
		return NotFound, "", err
	}
	return answer, reason, nil
}

// findResult returns the tool_result for id from user lines, latest first,
// with the toolDenialKind of its line.
func findResult(lines [][]byte, id string) (block, string, bool) {
	quotedID := []byte(strconv.Quote(id))
	for _, raw := range lines {
		if !bytes.Contains(raw, quotedID) {
			continue
		}
		var l line
		if json.Unmarshal(raw, &l) != nil || l.Type != "user" {
			continue
		}
		bs, _ := blocks(l.Message.Content)
		for i := len(bs) - 1; i >= 0; i-- {
			if bs[i].Type == "tool_result" && bs[i].ToolUseID == id {
				return bs[i], l.ToolDenialKind, true
			}
		}
	}
	return block{}, "", false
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
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(text)), denialPrefix)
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

// SubagentPath returns the transcript of the subagent agentID in the session
// whose transcript is parent: subagents/agent-<agentID>.jsonl in the
// directory named after the session file (V4 in spec §12). It returns "" when
// parent is not a .jsonl file or agentID could step out of that directory.
func SubagentPath(parent, agentID string) string {
	dir, ok := strings.CutSuffix(parent, ".jsonl")
	if !ok || dir == "" || agentID == "" {
		return ""
	}
	for _, r := range agentID {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return ""
		}
	}
	return dir + "/subagents/agent-" + agentID + ".jsonl"
}
