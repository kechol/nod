package judge

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/kechol/nod/internal/backend"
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

// JudgeTool is the judge's report_decisions tool.
func JudgeTool() backend.ToolSpec {
	return backend.ToolSpec{Name: ToolName, Description: "Report the decision for every unit of the call.", Schema: toolSchema()}
}

// Judge builds the prompt, calls the model once and decodes the answer.
type Judge struct {
	Caller backend.Caller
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
