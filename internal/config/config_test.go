package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/shell"
)

func TestDefaults(t *testing.T) {
	c := Default()
	if c.Mode != "record" || c.Judge.Model != "claude-haiku-5-5" || c.Judge.TimeoutMS != 20000 || c.Backend != "claude" || c.Learn.Model != "claude-sonnet-5-5" ||
		c.Context.UserMessages != 3 || c.Context.MaxChars != 500 || c.ExamplesPerCard != 8 || c.PendingTTLHours != 24 || c.RetentionDays != 180 {
		t.Fatalf("defaults = %+v", c)
	}
}

func TestLoadMissingAndEmpty(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(filepath.Join(dir, "config.yaml"))
	if err != nil || c.Mode != "record" {
		t.Fatalf("missing: %+v %v", c, err)
	}
	p := filepath.Join(dir, "empty.yaml")
	os.WriteFile(p, nil, 0o600)
	if c, err := Load(p); err != nil || c.Mode != "record" {
		t.Fatalf("empty: %+v %v", c, err)
	}
}

func TestParseFullSpecExample(t *testing.T) {
	src := `
mode: shadow
judge:
  model: claude-haiku-5-5
  timeout_ms: 5000
learn:
  model: claude-sonnet-5-5
context:
  user_messages: 0
  max_chars: 200
examples_per_card: 6
pending_ttl_hours: 12
keys:
  mytool: { depth: 2, value_flags: ["--profile"] }
hard:
  ask:
    - { id: prod-kubectl, key: "kubectl *", match: "--context[= ]prod" }
  deny:
    - { id: no-npm-publish, key: "npm publish", message: "Publishing is done by a human" }
`
	c, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != "shadow" || c.Judge.TimeoutMS != 5000 || c.Context.UserMessages != 0 || c.Context.MaxChars != 200 || c.ExamplesPerCard != 6 || c.PendingTTLHours != 12 {
		t.Fatalf("parsed %+v", c)
	}
	if got := (&shell.Parser{Keys: c.KeyTable()}); got.Keys["mytool"].Depth != 2 || got.Keys["git"].Depth != 1 {
		t.Fatalf("key table %+v", got.Keys["mytool"])
	}
	units, _ := (&shell.Parser{Keys: c.KeyTable()}).Parse("mytool --profile dev deploy app", "/w")
	if units[0].Key != "mytool deploy app" {
		t.Fatalf("keys: override not applied: %q", units[0].Key)
	}
	rules := c.HardRules()
	if len(rules) != 2 || rules[0].ID != "prod-kubectl" || rules[0].Deny || !rules[1].Deny {
		t.Fatalf("rules %+v", rules)
	}
}

func TestPartialConfigKeepsDefaults(t *testing.T) {
	c, err := Parse([]byte("mode: enforce\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != "enforce" || c.Judge.Model != "claude-haiku-5-5" || c.Context.UserMessages != 3 {
		t.Fatalf("%+v", c)
	}
	if c, err := Parse([]byte("backend: api\n")); err != nil || c.Backend != "api" || c.Judge.TimeoutMS != 20000 {
		t.Fatalf("backend api: %+v, %v", c, err)
	}
}

func TestInvalidConfigs(t *testing.T) {
	cases := map[string]string{
		"bad yaml":           "mode: [",
		"unknown mode":       "mode: auto",
		"unknown backend":    "backend: auto",
		"unknown field":      "mdoe: record",
		"unknown nested":     "judge:\n  modle: x",
		"timeout too small":  "judge:\n  timeout_ms: 1",
		"negative messages":  "context:\n  user_messages: -1",
		"examples zero":      "examples_per_card: 0",
		"ttl too big":        "pending_ttl_hours: 100000",
		"negative retention": "retention_days: -1",
		"empty model":        "judge:\n  model: \"\"",
		"key depth":          "keys:\n  x: { depth: 9 }",
		"rule without id":    "hard:\n  ask:\n    - { key: \"x\" }",
		"rule bad id":        "hard:\n  ask:\n    - { id: \"Bad ID\", key: x }",
		"rule builtin id":    "hard:\n  ask:\n    - { id: privilege, key: x }",
		"rule duplicate id":  "hard:\n  ask:\n    - { id: a, key: x }\n  deny:\n    - { id: a, key: y, message: m }",
		"rule no key match":  "hard:\n  ask:\n    - { id: a }",
		"rule bad regexp":    "hard:\n  ask:\n    - { id: a, match: \"(\" }",
		"deny without msg":   "hard:\n  deny:\n    - { id: a, key: x }",
		"rule unknown field": "hard:\n  ask:\n    - { id: a, key: x, regex: y }",
		"keys unknown field": "keys:\n  x: { depth: 1, sub_depth: 2 }",
		"mode wrong type":    "mode: 3\njudge: 1",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if c, err := Parse([]byte(src)); err == nil {
				t.Fatalf("accepted: %+v", c)
			}
			p := filepath.Join(t.TempDir(), "config.yaml")
			os.WriteFile(p, []byte(src), 0o600)
			c, err := Load(p)
			if err == nil || !strings.Contains(err.Error(), "config.yaml") {
				t.Fatalf("Load error = %v", err)
			}
			if c.Mode != "record" || len(c.HardRules()) != 0 {
				t.Fatalf("Load fallback = %+v", c)
			}
		})
	}
}

func check(t *testing.T, c *Config, cmd string) []hard.ConfigMatch {
	t.Helper()
	units, err := (&shell.Parser{Keys: c.KeyTable()}).Parse(cmd, "/w")
	if err != nil {
		t.Fatal(err)
	}
	return hard.CheckConfig(units, cmd, c.HardRules())
}

func TestConfiguredRulesApply(t *testing.T) {
	c, err := Parse([]byte(`
hard:
  ask:
    - { id: prod-kubectl, key: "kubectl *", match: "--context[= ]prod" }
    - { id: any-terraform, key: "terraform *" }
    - { id: no-curl-post, match: "curl .*-X ?POST" }
    - { id: mcp-github, key: "mcp:github/*" }
  deny:
    - { id: no-npm-publish, key: "npm publish", message: "Publishing is done by a human" }
`))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		cmd  string
		want string // first matching rule, "" for none
		deny bool
	}{
		{"kubectl --context prod delete pod x", "prod-kubectl", false},
		{"kubectl --context=prod get pods", "prod-kubectl", false},
		{"kubectl --context dev get pods", "", false},
		{"kubectl get pods", "", false},
		{"terraform apply", "any-terraform", false},
		{"terraform", "", false},
		{"npm publish --access public", "no-npm-publish", true},
		{"npm install", "", false},
		{"make && npm publish", "no-npm-publish", true},
		{"curl -s -X POST https://example.com", "no-curl-post", false},
		{"curl https://example.com", "", false},
		{"terraform plan && npm publish", "no-npm-publish", true},
	}
	for _, tc := range cases {
		ms := check(t, c, tc.cmd)
		got := ""
		if len(ms) > 0 {
			got = ms[0].Rule
		}
		if got != tc.want {
			t.Errorf("%q: first match %q, want %q (%+v)", tc.cmd, got, tc.want, ms)
			continue
		}
		if got != "" && (ms[0].Deny != tc.deny || tc.deny && ms[0].Message != "Publishing is done by a human") {
			t.Errorf("%q: %+v", tc.cmd, ms[0])
		}
	}
	units := []shell.Unit{{Key: "mcp:github/create_issue", Argv: []string{`{"title":"x"}`}}}
	if ms := hard.CheckConfig(units, `{"title":"x"}`, c.HardRules()); len(ms) != 1 || ms[0].Rule != "mcp-github" {
		t.Errorf("MCP rule: %+v", ms)
	}
}
