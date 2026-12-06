// Package backend reaches a Claude model for the judge and for learning:
// the user's own claude -p, or the Messages API with an API key (D-054).
package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/store"
)

// Prompt is the request sent to a model.
type Prompt struct {
	System string
	User   string
}

// Caller sends a prompt to a model and returns the input of the tool it
// was made to call. Tests swap it for a fake.
type Caller interface {
	Call(ctx context.Context, p Prompt) (json.RawMessage, error)
}

// ErrNoAPIKey means neither NOD_ANTHROPIC_API_KEY nor ANTHROPIC_API_KEY is
// set.
var ErrNoAPIKey = errors.New("no API key: set NOD_ANTHROPIC_API_KEY or ANTHROPIC_API_KEY")

// ResolveAPIKey returns NOD_ANTHROPIC_API_KEY, or ANTHROPIC_API_KEY when that
// is unset or empty.
func ResolveAPIKey(getenv func(string) string) (string, error) {
	for _, name := range []string{"NOD_ANTHROPIC_API_KEY", "ANTHROPIC_API_KEY"} {
		if v := getenv(name); v != "" {
			return v, nil
		}
	}
	return "", ErrNoAPIKey
}

// ToolSpec is the tool a caller forces the model to call.
type ToolSpec struct {
	Name        string
	Description string
	Schema      anthropic.ToolInputSchemaParam
}

// New returns the caller of the backend kind (config.BackendAPI or
// config.BackendClaude) that makes model answer through tool. ErrNoAPIKey or
// ErrNoClaude means that backend cannot run here. autoFallback is passed to
// the API caller only.
func New(kind, model string, timeout time.Duration, tool ToolSpec, autoFallback bool) (Caller, error) {
	if kind == config.BackendAPI {
		key, err := ResolveAPIKey(os.Getenv)
		if err != nil {
			return nil, err
		}
		return NewAnthropicCaller(key, model, timeout, tool, autoFallback), nil
	}
	return NewCLICaller(model, timeout, tool, os.Environ())
}

// AnthropicCaller calls the Messages API with one tool forced through
// tool_choice (D-009), and returns that tool call's input. SDK retries are off.
type AnthropicCaller struct {
	client    anthropic.Client
	model     string
	timeout   time.Duration
	maxTokens int64
	tool      ToolSpec
	// autoFallback allows one more request with tool_choice auto when the
	// model rejects forced tool use. The judge never sets it (no retries, D-046).
	autoFallback bool
}

// NewAnthropicCaller returns a caller that forces tool. extra options come
// after the defaults, so tests can point it at a local server with
// option.WithBaseURL. With autoFallback, a 400
// that rejects forced tool use or disabled thinking (as Claude Sonnet 5.5
// and Claude Opus 5.5 do) is followed by one request with tool_choice auto,
// a strict tool and an instruction to call it.
func NewAnthropicCaller(apiKey, model string, timeout time.Duration, tool ToolSpec, autoFallback bool, extra ...option.RequestOption) *AnthropicCaller {
	opts := append([]option.RequestOption{
		option.WithAPIKey(apiKey),
		option.WithMaxRetries(0),
		option.WithRequestTimeout(timeout),
	}, extra...)
	return &AnthropicCaller{client: anthropic.NewClient(opts...), model: model, timeout: timeout, maxTokens: 4096, tool: tool, autoFallback: autoFallback}
}

// Call sends p and returns the tool input.
func (c *AnthropicCaller) Call(ctx context.Context, p Prompt) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	tool := anthropic.ToolUnionParamOfTool(c.tool.Schema, c.tool.Name)
	tool.OfTool.Description = anthropic.String(c.tool.Description)
	tool.OfTool.Strict = anthropic.Bool(true)
	params := anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: c.maxTokens,
		System:    []anthropic.TextBlockParam{{Text: p.System}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(p.User))},
		Tools:     []anthropic.ToolUnionParam{tool},
		// Forced tool use cannot be combined with thinking.
		ToolChoice: anthropic.ToolChoiceParamOfTool(c.tool.Name),
		Thinking:   anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}},
	}
	resp, err := c.client.Messages.New(ctx, params)
	if err != nil && c.autoFallback && rejectsForcedTool(err) {
		params.ToolChoice = anthropic.ToolChoiceUnionParam{OfAuto: &anthropic.ToolChoiceAutoParam{}}
		params.Thinking = anthropic.ThinkingConfigParamUnion{}
		params.System = []anthropic.TextBlockParam{{Text: p.System + "\n\nCall the " + c.tool.Name + " tool exactly once; do not answer in text."}}
		resp, err = c.client.Messages.New(ctx, params)
	}
	if err != nil {
		return nil, err
	}
	if resp.StopReason == anthropic.StopReasonRefusal {
		return nil, errors.New("the model refused the request")
	}
	for _, block := range resp.Content {
		if tu, ok := block.AsAny().(anthropic.ToolUseBlock); ok && tu.Name == c.tool.Name {
			return tu.Input, nil
		}
	}
	return nil, fmt.Errorf("the model did not call %s (stop reason %s)", c.tool.Name, resp.StopReason)
}

// rejectsForcedTool reports a 400 that refuses forced tool_choice or disabled
// thinking for the model.
func rejectsForcedTool(err error) bool {
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 400 {
		return false
	}
	msg := strings.ToLower(apiErr.Error())
	return strings.Contains(msg, "tool_choice") || strings.Contains(msg, "thinking")
}

// NoKeyNoticeDue records in state.json that a backend that cannot run was
// reported today and reports whether it had not been yet, so that errors.log gets the
// notice at most once a local day.
func NoKeyNoticeDue(dir *store.Dir, now time.Time) (bool, error) {
	today := now.Local().Format("2006-01-02")
	due := false
	err := dir.UpdateState(func(s *store.State) error {
		if s.NoKeyNoticeOn != today {
			s.NoKeyNoticeOn = today
			due = true
		}
		return nil
	})
	return due, err
}
