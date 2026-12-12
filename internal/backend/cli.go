package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ErrNoClaude means the claude backend was chosen but no claude command is on
// PATH.
var ErrNoClaude = errors.New("no claude command on PATH for backend claude")

// childEnvDrop are removed from the environment of claude -p: an API key or
// another endpoint would take precedence over the user's own Claude plan,
// and CLAUDECODE marks a process that Claude Code started.
var childEnvDrop = []string{"ANTHROPIC_API_KEY", "NOD_ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDECODE"}

// noHooks keeps the nested Claude Code from running the user's hooks, nod's
// own included.
const noHooks = `{"disableAllHooks":true}`

// CLICaller runs the user's own claude -p, signed in with the user's own
// Claude plan, and returns its structured output (D-054). nod never handles
// the plan's credentials.
type CLICaller struct {
	path    string
	model   string
	timeout time.Duration
	tool    ToolSpec
	env     []string
}

// NewCLICaller returns a caller that answers with tool's schema, or
// ErrNoClaude. environ is the environment the child starts from.
func NewCLICaller(model string, timeout time.Duration, tool ToolSpec, environ []string) (*CLICaller, error) {
	path, err := exec.LookPath("claude")
	if err != nil {
		return nil, ErrNoClaude
	}
	var env []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		drop := false
		for _, d := range childEnvDrop {
			if name == d {
				drop = true
				break
			}
		}
		if !drop {
			env = append(env, kv)
		}
	}
	return &CLICaller{path: path, model: model, timeout: timeout, tool: tool, env: env}, nil
}

// cliResult is the part of claude -p --output-format json that nod reads.
type cliResult struct {
	IsError          bool            `json:"is_error"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

// Call runs claude -p from an empty temporary directory, so that no project
// settings apply, and returns the structured output.
func (c *CLICaller) Call(ctx context.Context, p Prompt) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	schema, err := json.Marshal(c.tool.Schema)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "nod-claude-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	// The prompts tell the API backend to call the tool; claude -p answers
	// through --json-schema instead.
	system := strings.Replace(p.System, "by calling the "+c.tool.Name+" tool once", "with the structured output", 1)
	cmd := exec.CommandContext(ctx, c.path, "-p",
		"--system-prompt", system,
		"--model", c.model,
		"--output-format", "json",
		"--json-schema", string(schema),
		// The user's CLAUDE.md, output style, plugins and settings must not
		// change the decision; --safe-mode turns off the customizations but
		// keeps the plan's login, and only the empty working directory's
		// project settings are read.
		"--safe-mode",
		"--setting-sources", "project",
		"--tools", "",
		// --tools does not cover MCP tools, skills or commands; without these a
		// command under judgment could steer the model into the user's own
		// MCP servers.
		"--strict-mcp-config",
		"--disallowedTools", "mcp__*",
		"--disable-slash-commands",
		"--no-session-persistence",
		"--permission-prompts", "none",
		"--settings", noHooks,
	)
	cmd.Dir = dir
	cmd.Env = c.env
	// The prompt goes through stdin: an argument has a size limit (ARG_MAX,
	// and 128 KiB for one argument on Linux) and shows in the process list.
	cmd.Stdin = strings.NewReader(p.User)
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("claude -p did not answer within %s", c.timeout)
	}
	var res cliResult
	decErr := json.Unmarshal(stdout.Bytes(), &res)
	switch {
	case runErr != nil && decErr == nil && res.Result != "":
		return nil, fmt.Errorf("claude -p: %v: %s", runErr, excerpt(res.Result))
	case runErr != nil:
		return nil, fmt.Errorf("claude -p: %v: %s", runErr, excerpt(stderr.String()))
	case decErr != nil:
		return nil, fmt.Errorf("claude -p: decode output: %w", decErr)
	case res.IsError:
		return nil, fmt.Errorf("claude -p: %s", excerpt(res.Result))
	case len(res.StructuredOutput) == 0 || string(res.StructuredOutput) == "null":
		return nil, errors.New("claude -p returned no structured output")
	}
	return res.StructuredOutput, nil
}

// excerpt keeps error text short enough for one event field.
func excerpt(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return s
}
