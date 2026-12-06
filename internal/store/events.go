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
	MissingCards          []string        `json:"missing_cards,omitempty"`
	Judge                 *JudgeRecord    `json:"judge"`
	Facts                 []Fact          `json:"facts,omitempty"`
	UserContext           []string        `json:"user_context"`
	PermissionSuggestions json.RawMessage `json:"permission_suggestions"`
}

// Fact kinds (D-080, D-083).
const (
	// FactZone gives the zone of a path in Detail.
	FactZone = "zone"
	// FactProgram is a program given by a path; Detail is the program PATH
	// finds under the same name, or empty when it finds none.
	FactProgram = "program"
	// FactWrittenEarlier is a path an earlier unit of the call writes;
	// Detail is that unit's index.
	FactWrittenEarlier = "written_earlier"
	// FactScript is a script the unit runs; Detail is where it comes from:
	// tracked, changed, untracked, outside or unknown (D-084).
	FactScript = "script"
	// FactNewOption is an option that the key's earlier allowed units never
	// used (D-086); Value is the option word up to any =.
	FactNewOption = "new_option"
	// FactNewEnv is the name of a prefix assignment that the key's earlier
	// allowed units never used (D-086).
	FactNewEnv = "new_env"
)

// Fact is a deterministic observation about the unit at index Unit of the
// request's units. It never decides on its own.
type Fact struct {
	Unit   int    `json:"unit"`
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Detail string `json:"detail,omitempty"`
}

// JudgeRecord is what the judge answered for a request, after nod's checks.
type JudgeRecord struct {
	Model     string      `json:"model"`
	LatencyMS int64       `json:"latency_ms"`
	Allowed   bool        `json:"allowed"`
	Units     []JudgeUnit `json:"units,omitempty"`
	Error     string      `json:"error,omitempty"`
}

// JudgeUnit is the checked decision for one unit.
type JudgeUnit struct {
	Key          string `json:"key"`
	Decision     string `json:"decision"`
	MatchedAllow *int   `json:"matched_allow"`
	Reason       string `json:"reason,omitempty"`
	Problem      string `json:"problem,omitempty"`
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
	SourceTranscript  = "transcript"
	SourceReplaced    = "replaced"
	// SourceStop closes a main-conversation pending that the transcript did
	// not settle at Stop.
	SourceStop = "stop"
	// SourceExpired discards a pending older than 24 hours.
	SourceExpired = "expired"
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

// Flag is a human report that an automatic allow was wrong (spec §9.3).
type Flag struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	RequestID string `json:"request_id"`
	TS        string `json:"ts"`
	Note      string `json:"note"`
}
