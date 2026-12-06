package hard

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/kechol/nod/internal/shell"
)

// ConfigRule is a hard rule added in config.yaml under hard.ask.
type ConfigRule struct {
	ID    string
	Key   string // glob over the unit key; * matches any run of characters
	Match string // regular expression over the unit's arguments

	key   *regexp.Regexp
	match *regexp.Regexp
}

var ruleID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Compile validates the rule and prepares its patterns.
func (r *ConfigRule) Compile() error {
	if !ruleID.MatchString(r.ID) {
		return fmt.Errorf("hard rule id %q must be lowercase letters, digits and hyphens", r.ID)
	}
	for _, b := range builtins {
		if b.id == r.ID {
			return fmt.Errorf("hard rule id %q is a built-in rule", r.ID)
		}
	}
	if r.Key == "" && r.Match == "" {
		return fmt.Errorf("hard rule %s needs key or match", r.ID)
	}
	if r.Key != "" {
		r.key = globRegexp(r.Key)
	}
	if r.Match != "" {
		re, err := regexp.Compile(r.Match)
		if err != nil {
			return fmt.Errorf("hard rule %s: invalid match: %w", r.ID, err)
		}
		r.match = re
	}
	return nil
}

func globRegexp(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for _, c := range glob {
		switch c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// applies reports whether the rule matches unit u. text is what match is run
// against.
func (r *ConfigRule) applies(key, text string) bool {
	if r.key != nil && !r.key.MatchString(key) {
		return false
	}
	return r.match == nil || r.match.MatchString(text)
}

// CheckConfig runs the configured rules on every unit. A rule without a key
// also runs its match over the whole command, so that it sees across units.
func CheckConfig(units []shell.Unit, command string, rules []ConfigRule) []Match {
	var matches []Match
	add := func(r *ConfigRule, unit int, detail string) {
		matches = append(matches, Match{Rule: r.ID, Unit: unit, Detail: detail})
	}
	for i := range rules {
		r := &rules[i]
		if r.key == nil && r.match == nil {
			continue
		}
		matched := false
		for ui, u := range units {
			if r.applies(u.Key, strings.Join(u.Argv, " ")) {
				add(r, ui, u.Key)
				matched = true
				break
			}
		}
		if !matched && r.key == nil && r.match.MatchString(command) {
			add(r, -1, "whole command")
		}
	}
	return matches
}
