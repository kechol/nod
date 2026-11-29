package store

import (
	"encoding/json"
	"time"

	"github.com/kechol/nod/internal/shell"
)

// Event types (spec §8.3).
const (
	TypeRequest = "request"
	TypeOutcome = "outcome"
	TypeFlag    = "flag"
)

// Request decisions.
const (
	DecisionAllow       = "allow"
	DecisionDeny        = "deny"
	DecisionFallthrough = "fallthrough"
)

// TimeFormat is the timestamp format of every event: RFC 3339 in UTC with
// milliseconds.
const TimeFormat = "2006-01-02T15:04:05.000Z07:00"

// FormatTime formats t for an event.
func FormatTime(t time.Time) string { return t.UTC().Format(TimeFormat) }

// Request is recorded once per PermissionRequest.
type Request struct {
	Type                  string          `json:"type"`
	ID                    string          `json:"id"`
	TS                    string          `json:"ts"`
	SessionID             string          `json:"session_id"`
	AgentID               *string         `json:"agent_id"`
	Cwd                   string          `json:"cwd"`
	Repo                  string          `json:"repo"`
	Branch                string          `json:"branch"`
	PermissionMode        string          `json:"permission_mode"`
	ToolName              string          `json:"tool_name"`
	ToolInput             json.RawMessage `json:"tool_input"`
	Units                 []shell.Unit    `json:"units"`
	Decision              string          `json:"decision"`
	Reason                string          `json:"reason"`
	Mode                  string          `json:"mode"`
	UserContext           []string        `json:"user_context"`
	PermissionSuggestions json.RawMessage `json:"permission_suggestions"`
}

// Outcomes of a request (spec §7.2).
const (
	OutcomeUserAllowed = "user_allowed"
	OutcomeUserDenied  = "user_denied"
	OutcomeUnknown     = "unknown"
)

// Outcome sources.
const (
	SourcePostToolUse = "post_tool_use"
	SourceReplaced    = "replaced"
)

// Outcome is recorded once the user's answer to a request is settled.
type Outcome struct {
	Type       string  `json:"type"`
	ID         string  `json:"id"`
	RequestID  string  `json:"request_id"`
	TS         string  `json:"ts"`
	Outcome    string  `json:"outcome"`
	Source     string  `json:"source"`
	DenyReason *string `json:"deny_reason"`
}
