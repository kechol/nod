package transcript

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"
)

// Codex's rollout is JSONL whose lines carry "type" and an object "payload".
// nod reads only the item_completed events: a UserMessage item is a message
// the user sent, and a CommandExecution item is a command that ran or was
// refused (spec §12.2 C3, C4). Codex documents the rollout as no stable
// interface, so a line in any other shape is skipped.

const (
	rolloutEvent    = "event_msg"
	itemCompleted   = "item_completed"
	itemUserMessage = "UserMessage"
	itemCommand     = "CommandExecution"
	// A command that ran has status completed, or failed when it exited
	// non-zero; either way it was allowed when Codex asked (spec §12.2 C3).
	statusCompleted = "completed"
	statusFailed    = "failed"
	// A command the user refused has status declined. Codex's own rules
	// write no CommandExecution, and its automatic review answers only
	// turns another reviewer answers (spec §12.2 C3, C7).
	statusDeclined = "declined"
	// A turn_context line opens each turn and names who answers its
	// prompts: the user, or Codex's automatic review (spec §12.2 C7).
	rolloutTurnContext = "turn_context"
	reviewerUser       = "user"
)

type rolloutLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type              string `json:"type"`
		TurnID            string `json:"turn_id"`
		ApprovalsReviewer string `json:"approvals_reviewer"`
		Item              struct {
			Type    string          `json:"type"`
			Command json.RawMessage `json:"command"`
			Status  string          `json:"status"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"item"`
	} `json:"payload"`
}

// rolloutItem decodes raw as an item_completed event with an item of kind,
// or reports false. The byte check only skips lines that cannot be one.
func rolloutItem(raw []byte, kind string) (rolloutLine, bool) {
	var l rolloutLine
	if !bytes.Contains(raw, []byte(`"`+kind+`"`)) || json.Unmarshal(raw, &l) != nil {
		return l, false
	}
	return l, l.Type == rolloutEvent && l.Payload.Type == itemCompleted && l.Payload.Item.Type == kind
}

// CodexUserMessages returns the last n messages the user sent in a Codex
// session, oldest first, each cut to maxChars characters. The message items
// with the user role also hold text Codex writes itself, so only UserMessage
// items are read (spec §6.2). A missing rollout gives no messages.
func CodexUserMessages(path string, n, maxChars int) ([]string, error) {
	if n <= 0 || path == "" {
		return nil, nil
	}
	var msgs []string
	err := eachLineBackward(path, func(raw []byte) bool {
		l, ok := rolloutItem(raw, itemUserMessage)
		if !ok {
			return false
		}
		var parts []string
		for _, c := range l.Payload.Item.Content {
			if c.Type == "text" {
				parts = append(parts, c.Text)
			}
		}
		msg := strings.TrimSpace(strings.Join(parts, "\n"))
		if msg == "" {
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

// CodexFind reads how the run of command, a Bash call's
// tool_input.command, that Codex asked about at asked ended in the rollout.
// That run is the first CommandExecution of command written at or after
// asked: a run before it was another call, and a later one may be the model
// running the command again inside the sandbox after the user refused. When
// the user answers its turn's prompts (CodexUserAnswers), its status
// completed or failed is Allowed and declined is Denied. Anything else is
// NotFound: a run without a readable timestamp, no run, and a run in a turn
// Codex's automatic review answers (spec §7.2; P7).
func CodexFind(path, command string, asked time.Time) (Answer, error) {
	if path == "" || command == "" {
		return NotFound, nil
	}
	answer, turn := NotFound, ""
	err := eachLineBackward(path, func(raw []byte) bool {
		l, ok := rolloutItem(raw, itemCommand)
		if !ok {
			return false
		}
		ts, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil {
			return false
		}
		if ts.Before(asked) {
			return true
		}
		// The command is the shell, its options and the command the model
		// gave, such as ["/bin/zsh", "-lc", "git push"].
		var argv []string
		if json.Unmarshal(l.Payload.Item.Command, &argv) != nil || len(argv) == 0 || argv[len(argv)-1] != command {
			return false
		}
		// Reading backwards, the run met last is the first after asked.
		answer, turn = NotFound, l.Payload.TurnID
		switch l.Payload.Item.Status {
		case statusCompleted, statusFailed:
			answer = Allowed
		case statusDeclined:
			answer = Denied
		}
		return false
	})
	if errors.Is(err, os.ErrNotExist) {
		return NotFound, nil
	}
	if err != nil || answer == NotFound {
		return NotFound, err
	}
	user, err := CodexUserAnswers(path, turn)
	if err != nil || !user {
		return NotFound, err
	}
	return answer, nil
}

// CodexUserAnswers reports whether the rollout shows that the user answers
// the prompts of the turn turnID: its turn_context names the user as
// approvals_reviewer. With --approve-for-me Codex's automatic review answers
// instead, and neither hook input tells the two apart, so a turn whose
// turn_context is missing or names anyone else gives false (spec §12.2 C7;
// P7).
func CodexUserAnswers(path, turnID string) (bool, error) {
	if path == "" || turnID == "" {
		return false, nil
	}
	user := false
	err := eachLineBackward(path, func(raw []byte) bool {
		var l rolloutLine
		if !bytes.Contains(raw, []byte(`"`+rolloutTurnContext+`"`)) || json.Unmarshal(raw, &l) != nil {
			return false
		}
		if l.Type != rolloutTurnContext || l.Payload.TurnID != turnID {
			return false
		}
		user = l.Payload.ApprovalsReviewer == reviewerUser
		return true
	})
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return user, err
}
