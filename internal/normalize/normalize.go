// Package normalize turns one tool call into units and keys: Bash through
// internal/shell, WebFetch by host name and MCP tools by server and tool
// (spec §5).
package normalize

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// Reasons for falling through before hard rules run.
const (
	ReasonUnsupportedSyntax = "unsupported_syntax"
	ReasonInvalidURL        = "invalid_url"
	ReasonInputTooLarge     = "input_too_large"
	ReasonNoKey             = "no_key"
	ReasonInvalidInput      = "invalid_input"
)

// MaxMCPInput is the largest canonical MCP tool_input given to the judge.
const MaxMCPInput = 2048

// Fallthrough means the call cannot be normalized; Reason is recorded on the
// request.
type Fallthrough struct {
	Reason string
	Err    error
}

func (f *Fallthrough) Error() string {
	if f.Err == nil {
		return f.Reason
	}
	return f.Reason + ": " + f.Err.Error()
}

func (f *Fallthrough) Unwrap() error { return f.Err }

// Call is a normalized tool call.
type Call struct {
	Units []shell.Unit
	// Command is the Bash command, the WebFetch URL or the canonical MCP
	// input: what a human would read as "the command".
	Command string
}

// Normalize returns the units of a tool call, or a *Fallthrough. p parses
// Bash commands; nil means the default parser.
func Normalize(toolName string, toolInput json.RawMessage, cwd string, p *shell.Parser) (*Call, error) {
	switch {
	case toolName == "Bash":
		if p == nil {
			p = &shell.Parser{}
		}
		return bash(toolInput, cwd, p)
	case toolName == "WebFetch":
		return webFetch(toolInput)
	case strings.HasPrefix(toolName, "mcp__"):
		return mcp(toolName, toolInput)
	default:
		return nil, &Fallthrough{Reason: ReasonNoKey}
	}
}

func bash(toolInput json.RawMessage, cwd string, p *shell.Parser) (*Call, error) {
	var in struct {
		Command *string `json:"command"`
	}
	if err := json.Unmarshal(toolInput, &in); err != nil || in.Command == nil {
		return nil, &Fallthrough{Reason: ReasonInvalidInput, Err: errors.New("bash tool_input has no command")}
	}
	units, err := p.Parse(*in.Command, cwd)
	if err != nil {
		var ue *shell.UnsupportedError
		if errors.As(err, &ue) {
			return nil, &Fallthrough{Reason: ReasonUnsupportedSyntax, Err: err}
		}
		return nil, err
	}
	return &Call{Units: units, Command: *in.Command}, nil
}

func webFetch(toolInput json.RawMessage) (*Call, error) {
	var in struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(toolInput, &in); err != nil {
		return nil, &Fallthrough{Reason: ReasonInvalidURL, Err: err}
	}
	u, err := url.Parse(in.URL)
	if err != nil {
		return nil, &Fallthrough{Reason: ReasonInvalidURL, Err: err}
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if u.Scheme != "http" && u.Scheme != "https" || host == "" || u.Opaque != "" || strings.ContainsAny(host, " /\\@") {
		return nil, &Fallthrough{Reason: ReasonInvalidURL, Err: fmt.Errorf("unusable URL %q", in.URL)}
	}
	return &Call{
		Units:   []shell.Unit{{Key: "WebFetch:" + host, Argv: []string{in.URL}}},
		Command: in.URL,
	}, nil
}

func mcp(toolName string, toolInput json.RawMessage) (*Call, error) {
	server, tool, ok := strings.Cut(strings.TrimPrefix(toolName, "mcp__"), "__")
	if !ok || server == "" || tool == "" {
		return nil, &Fallthrough{Reason: ReasonNoKey, Err: fmt.Errorf("unrecognized MCP tool name %q", toolName)}
	}
	if len(toolInput) == 0 {
		toolInput = json.RawMessage("{}")
	}
	canon, err := store.CanonicalJSON(toolInput)
	if err != nil {
		return nil, &Fallthrough{Reason: ReasonInvalidInput, Err: err}
	}
	if len(canon) > MaxMCPInput {
		return nil, &Fallthrough{Reason: ReasonInputTooLarge, Err: fmt.Errorf("MCP tool_input is %d bytes", len(canon))}
	}
	return &Call{
		Units:   []shell.Unit{{Key: "mcp:" + server + "/" + tool, Argv: []string{string(canon)}}},
		Command: string(canon),
	}, nil
}
