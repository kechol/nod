package judge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/kechol/nod/internal/store"
)

// ToolName is the tool the judge must call.
const ToolName = "report_decisions"

// Unit decisions.
const (
	DecisionAllow = "allow"
	DecisionAsk   = "ask"
)

// UnitDecision is the judge's answer for one unit.
type UnitDecision struct {
	Index        *int   `json:"index"`
	Decision     string `json:"decision"`
	MatchedAllow *int   `json:"matched_allow"`
	Reason       string `json:"reason"`
}

// Output is the judge's answer for one call.
type Output struct {
	Units []UnitDecision `json:"units"`
}

// Caller sends a prompt to a model and returns the input of its
// report_decisions call. Tests swap it for a fake.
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

// toolSchema is the input schema of report_decisions.
func toolSchema() anthropic.ToolInputSchemaParam {
	return anthropic.ToolInputSchemaParam{
		Properties: map[string]any{
			"units": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"index":         map[string]any{"type": "integer"},
						"decision":      map[string]any{"type": "string", "enum": []string{DecisionAllow, DecisionAsk}},
						"matched_allow": map[string]any{"type": []string{"integer", "null"}},
						"reason":        map[string]any{"type": "string"},
					},
					"required":             []string{"index", "decision", "matched_allow", "reason"},
					"additionalProperties": false,
				},
			},
		},
		Required:    []string{"units"},
		ExtraFields: map[string]any{"additionalProperties": false},
	}
}

// AnthropicCaller calls the Messages API with the report_decisions tool
// forced (D-009). It never retries: a failure falls through.
type AnthropicCaller struct {
	client    anthropic.Client
	model     string
	timeout   time.Duration
	maxTokens int64
}

// NewAnthropicCaller returns a caller for model. extra options come after the
// defaults, so tests can point it at a local server with option.WithBaseURL.
func NewAnthropicCaller(apiKey, model string, timeout time.Duration, extra ...option.RequestOption) *AnthropicCaller {
	opts := append([]option.RequestOption{
		option.WithAPIKey(apiKey),
		option.WithMaxRetries(0),
		option.WithRequestTimeout(timeout),
	}, extra...)
	return &AnthropicCaller{client: anthropic.NewClient(opts...), model: model, timeout: timeout, maxTokens: 2048}
}

// Call sends p and returns the tool input.
func (c *AnthropicCaller) Call(ctx context.Context, p Prompt) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	tool := anthropic.ToolUnionParamOfTool(toolSchema(), ToolName)
	tool.OfTool.Description = anthropic.String("Report the decision for every unit of the call.")
	tool.OfTool.Strict = anthropic.Bool(true)
	resp, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: c.maxTokens,
		System:    []anthropic.TextBlockParam{{Text: p.System}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(p.User))},
		Tools:     []anthropic.ToolUnionParam{tool},
		// Forced tool use cannot be combined with thinking.
		ToolChoice: anthropic.ToolChoiceParamOfTool(ToolName),
		Thinking:   anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}},
	})
	if err != nil {
		return nil, err
	}
	if resp.StopReason == anthropic.StopReasonRefusal {
		return nil, errors.New("the model refused to judge")
	}
	for _, block := range resp.Content {
		if tu, ok := block.AsAny().(anthropic.ToolUseBlock); ok && tu.Name == ToolName {
			return tu.Input, nil
		}
	}
	return nil, fmt.Errorf("the model did not call %s (stop reason %s)", ToolName, resp.StopReason)
}

// Judge builds the prompt, calls the model once and decodes the answer.
type Judge struct {
	Caller Caller
	Limits Limits
}

// Decide asks the judge about in and checks the answer. An error (the call
// failed or the answer is not valid JSON) means the call falls through; an
// answer that fails the checks comes back as ask.
func (j *Judge) Decide(ctx context.Context, in Input) (Result, error) {
	p, err := BuildPrompt(in, j.Limits)
	if err != nil {
		return Result{}, err
	}
	raw, err := j.Caller.Call(ctx, p)
	if err != nil {
		return Result{}, err
	}
	var out Output
	if err := json.Unmarshal(raw, &out); err != nil {
		return Result{}, fmt.Errorf("decode judge output: %w", err)
	}
	return Check(&out, in), nil
}

// NoKeyNoticeDue records in state.json that the missing API key was reported
// today and reports whether it had not been yet, so that errors.log gets the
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
