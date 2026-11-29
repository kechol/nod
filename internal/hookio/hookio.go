// Package hookio decodes Claude Code hook input, dispatches it by
// hook_event_name and writes the PermissionRequest output. Whatever fails, the
// hook exits 0 and writes nothing, so Claude Code shows its normal ask.
package hookio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Hook event names nod handles.
const (
	EventPermissionRequest  = "PermissionRequest"
	EventPostToolUse        = "PostToolUse"
	EventPostToolUseFailure = "PostToolUseFailure"
	EventStop               = "Stop"
	EventSessionEnd         = "SessionEnd"
)

// maxInput bounds how much of stdin is read.
const maxInput = 16 << 20

// Common holds the fields every hook event carries.
type Common struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	PermissionMode string `json:"permission_mode"`
	HookEventName  string `json:"hook_event_name"`
	AgentID        string `json:"agent_id,omitempty"`
}

// PermissionRequest is the input of the PermissionRequest event. It carries no
// tool_use_id.
type PermissionRequest struct {
	Common
	ToolName              string          `json:"tool_name"`
	ToolInput             json.RawMessage `json:"tool_input"`
	PermissionSuggestions json.RawMessage `json:"permission_suggestions,omitempty"`
}

// PostToolUse is the input of PostToolUse and PostToolUseFailure. Failed is set
// for PostToolUseFailure.
type PostToolUse struct {
	Common
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
	ToolUseID string          `json:"tool_use_id"`
	Failed    bool            `json:"-"`
}

// Stop is the input of the Stop event.
type Stop struct {
	Common
	StopHookActive bool `json:"stop_hook_active"`
}

// SessionEnd is the input of the SessionEnd event.
type SessionEnd struct {
	Common
	Reason string `json:"reason"`
}

// Behaviors a PermissionRequest decision can carry.
const (
	BehaviorAllow = "allow"
	BehaviorDeny  = "deny"
)

// Decision is what nod returns for a PermissionRequest. A nil *Decision is a
// fallthrough.
type Decision struct {
	Behavior string
	Message  string
}

// Handler receives decoded events. Errors are logged and never change the
// exit code.
type Handler interface {
	PermissionRequest(ctx context.Context, in *PermissionRequest) (*Decision, error)
	PostToolUse(ctx context.Context, in *PostToolUse) error
	Stop(ctx context.Context, in *Stop) error
	SessionEnd(ctx context.Context, in *SessionEnd) error
}

// Run reads one event from stdin, dispatches it to h and writes the decision,
// if any, to stdout. It returns the exit code, which is always 0; errors and
// panics go to logErr.
func Run(ctx context.Context, stdin io.Reader, stdout io.Writer, h Handler, logErr func(error)) (code int) {
	defer func() {
		if r := recover(); r != nil {
			logErr(fmt.Errorf("hook panic: %v", r))
			code = 0
		}
	}()
	out, err := dispatch(ctx, stdin, h)
	if err != nil {
		logErr(err)
		return 0
	}
	if len(out) > 0 {
		if _, err := stdout.Write(out); err != nil {
			logErr(fmt.Errorf("write hook output: %w", err))
		}
	}
	return 0
}

func dispatch(ctx context.Context, stdin io.Reader, h Handler) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxInput+1))
	if err != nil {
		return nil, fmt.Errorf("read hook input: %w", err)
	}
	if len(raw) > maxInput {
		return nil, errors.New("hook input exceeds 16 MiB")
	}
	var common Common
	if err := json.Unmarshal(raw, &common); err != nil {
		return nil, fmt.Errorf("decode hook input: %w", err)
	}
	switch common.HookEventName {
	case EventPermissionRequest:
		var in PermissionRequest
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, fmt.Errorf("decode %s: %w", common.HookEventName, err)
		}
		d, err := h.PermissionRequest(ctx, &in)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", common.HookEventName, err)
		}
		return EncodeDecision(d)
	case EventPostToolUse, EventPostToolUseFailure:
		var in PostToolUse
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, fmt.Errorf("decode %s: %w", common.HookEventName, err)
		}
		in.Failed = common.HookEventName == EventPostToolUseFailure
		return nil, wrap(common.HookEventName, h.PostToolUse(ctx, &in))
	case EventStop:
		var in Stop
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, fmt.Errorf("decode %s: %w", common.HookEventName, err)
		}
		return nil, wrap(common.HookEventName, h.Stop(ctx, &in))
	case EventSessionEnd:
		var in SessionEnd
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, fmt.Errorf("decode %s: %w", common.HookEventName, err)
		}
		return nil, wrap(common.HookEventName, h.SessionEnd(ctx, &in))
	case "":
		return nil, errors.New("hook input has no hook_event_name")
	default:
		return nil, fmt.Errorf("unknown hook_event_name %q", common.HookEventName)
	}
}

func wrap(event string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", event, err)
}

type outputDecision struct {
	Behavior string `json:"behavior"`
	Message  string `json:"message,omitempty"`
}

type output struct {
	HookSpecificOutput struct {
		HookEventName string         `json:"hookEventName"`
		Decision      outputDecision `json:"decision"`
	} `json:"hookSpecificOutput"`
}

// EncodeDecision returns the PermissionRequest output for d, or nothing for a
// fallthrough (nil).
func EncodeDecision(d *Decision) ([]byte, error) {
	if d == nil {
		return nil, nil
	}
	var o output
	o.HookSpecificOutput.HookEventName = EventPermissionRequest
	switch d.Behavior {
	case BehaviorAllow:
		if d.Message != "" {
			return nil, errors.New("an allow decision carries no message")
		}
	case BehaviorDeny:
		if d.Message == "" {
			return nil, errors.New("a deny decision needs a message")
		}
	default:
		return nil, fmt.Errorf("unknown decision behavior %q", d.Behavior)
	}
	o.HookSpecificOutput.Decision = outputDecision{Behavior: d.Behavior, Message: d.Message}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(o); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
