package learn

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/normalize"
	"github.com/kechol/nod/internal/shell"
)

// HardChecker reports the hard rule an example's command matches, if any.
type HardChecker func(e Example) (rule string, matched bool)

// NewHardChecker runs the built-in hard rules (for Bash) and the configured
// ones on an example, in the directory the request ran in. A command that
// can no longer be normalized counts as matched.
func NewHardChecker(env hard.Env, keys shell.KeyTable, rules []hard.ConfigRule) HardChecker {
	return func(e Example) (string, bool) {
		tool := e.Tool
		if tool == "" {
			tool = "Bash"
		}
		var input []byte
		if tool == "Bash" {
			input, _ = json.Marshal(map[string]string{"command": e.Cmd})
		} else if tool == "WebFetch" {
			input, _ = json.Marshal(map[string]string{"url": e.Cmd})
		} else {
			input = []byte(e.Cmd)
		}
		call, err := normalize.Normalize(tool, input, e.Cwd, &shell.Parser{Keys: keys})
		if err != nil {
			return "cannot be normalized", true
		}
		if tool == "Bash" {
			ev := env
			ev.ProjectRoot = e.ProjectRoot
			if ms := append(hard.Check(call.Units, ev), hard.CheckCommand(call.Command, ev)...); len(ms) > 0 {
				return ms[0].Rule, true
			}
		}
		if ms := hard.CheckConfig(call.Units, call.Command, rules); len(ms) > 0 {
			return ms[0].Rule, true
		}
		return "", false
	}
}

// PostCheck keeps the allow rules that rest on at least one allow example
// whose command matches no hard rule (spec §9.1: never put operations that
// hard rules stop into allow). A rule already on the current card was approved
// by a human before and is kept as it is. Every other rule is dropped, with
// the reason.
func PostCheck(rules []ProposedRule, current *card.Card, evidence []Example, check HardChecker) (keep []string, dropped []DroppedRule) {
	existing := map[string]bool{}
	if current != nil {
		for _, r := range current.Allow {
			existing[strings.TrimSpace(r)] = true
		}
	}
	for _, pr := range rules {
		rule := strings.TrimSpace(pr.Rule)
		if rule == "" {
			continue
		}
		if existing[rule] {
			keep = append(keep, rule)
			continue
		}
		var support []Example
		for _, n := range pr.BasedOn {
			if n >= 1 && n <= len(evidence) && evidence[n-1].Decision == card.DecisionAllow {
				support = append(support, evidence[n-1])
			}
		}
		if len(support) == 0 {
			dropped = append(dropped, DroppedRule{Rule: rule, Why: "no allow example supports it"})
			continue
		}
		var matched []string
		clean := false
		for _, e := range support {
			if r, ok := check(e); ok {
				matched = append(matched, r)
			} else {
				clean = true
			}
		}
		if !clean {
			dropped = append(dropped, DroppedRule{Rule: rule, Why: fmt.Sprintf("every example it is based on matches a hard rule (%s)", strings.Join(distinct(matched), ", "))})
			continue
		}
		keep = append(keep, rule)
	}
	return keep, dropped
}

func distinct(keys []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range keys {
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}
