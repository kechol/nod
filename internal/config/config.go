// Package config reads and validates ~/.claude/nod/config.yaml (spec §14).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/shell"
)

// Backends (spec §6.2, D-054).
const (
	BackendClaude = "claude"
	BackendAPI    = "api"
)

// Modes (spec §4.4).
const (
	ModeRecord  = "record"
	ModeShadow  = "shadow"
	ModeEnforce = "enforce"
)

// Config is the content of config.yaml.
type Config struct {
	Mode    string `yaml:"mode"`
	Backend string `yaml:"backend"`
	Judge   struct {
		Model     string `yaml:"model"`
		TimeoutMS int    `yaml:"timeout_ms"`
	} `yaml:"judge"`
	Learn struct {
		Model string `yaml:"model"`
	} `yaml:"learn"`
	Context struct {
		UserMessages int `yaml:"user_messages"`
		MaxChars     int `yaml:"max_chars"`
	} `yaml:"context"`
	ExamplesPerCard int                      `yaml:"examples_per_card"`
	PendingTTLHours int                      `yaml:"pending_ttl_hours"`
	RetentionDays   int                      `yaml:"retention_days"`
	Keys            map[string]shell.KeySpec `yaml:"keys"`
	Hard            struct {
		Ask  []RuleSpec `yaml:"ask"`
		Deny []RuleSpec `yaml:"deny"`
	} `yaml:"hard"`

	rules []hard.ConfigRule
}

// RuleSpec is one entry of hard.ask or hard.deny.
type RuleSpec struct {
	ID      string `yaml:"id"`
	Key     string `yaml:"key"`
	Match   string `yaml:"match"`
	Message string `yaml:"message"`
}

// Default returns the configuration used when config.yaml is absent or
// invalid.
func Default() *Config {
	c := &Config{Mode: ModeRecord, Backend: BackendClaude, ExamplesPerCard: 8, PendingTTLHours: 24, RetentionDays: 180}
	c.Judge.Model = "claude-haiku-5-5"
	c.Judge.TimeoutMS = 20000
	c.Learn.Model = "claude-sonnet-5-5"
	c.Context.UserMessages = 3
	c.Context.MaxChars = 500
	return c
}

// Load reads path. A missing or empty file gives Default with no error. An
// unreadable or invalid file gives Default and the error, so that the caller
// can log it and keep running with the built-in rules only.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), fmt.Errorf("read config.yaml: %w", err)
	}
	c, err := Parse(b)
	if err != nil {
		return Default(), fmt.Errorf("config.yaml: %w; using defaults and built-in hard rules only", err)
	}
	return c, nil
}

// Parse decodes and validates config.yaml content. Unknown fields are errors,
// so that a misspelled setting is not silently ignored.
func Parse(b []byte) (*Config, error) {
	c := Default()
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(c); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Config) validate() error {
	switch c.Mode {
	case ModeRecord, ModeShadow, ModeEnforce:
	default:
		return fmt.Errorf("mode %q is not record, shadow or enforce", c.Mode)
	}
	if c.Backend != BackendClaude && c.Backend != BackendAPI {
		return fmt.Errorf("backend %q is not claude or api", c.Backend)
	}
	checks := []struct {
		name     string
		v, lo, h int
	}{
		{"judge.timeout_ms", c.Judge.TimeoutMS, 100, 120000},
		{"context.user_messages", c.Context.UserMessages, 0, 20},
		{"context.max_chars", c.Context.MaxChars, 1, 10000},
		{"examples_per_card", c.ExamplesPerCard, 1, 50},
		{"pending_ttl_hours", c.PendingTTLHours, 1, 24 * 30},
		{"retention_days", c.RetentionDays, 0, 3650},
	}
	for _, ch := range checks {
		if ch.v < ch.lo || ch.v > ch.h {
			return fmt.Errorf("%s is %d, want %d to %d", ch.name, ch.v, ch.lo, ch.h)
		}
	}
	if c.Judge.Model == "" || c.Learn.Model == "" {
		return errors.New("judge.model and learn.model must not be empty")
	}
	for name, spec := range c.Keys {
		if name == "" || spec.Depth < 0 || spec.Depth > 5 {
			return fmt.Errorf("keys.%s: depth must be 0 to 5", name)
		}
	}
	seen := map[string]bool{}
	c.rules = nil
	for _, group := range []struct {
		specs []RuleSpec
		deny  bool
	}{{c.Hard.Ask, false}, {c.Hard.Deny, true}} {
		for _, s := range group.specs {
			r := hard.ConfigRule{ID: s.ID, Key: s.Key, Match: s.Match, Message: s.Message, Deny: group.deny}
			if err := r.Compile(); err != nil {
				return err
			}
			if seen[r.ID] {
				return fmt.Errorf("hard rule id %q is used twice", r.ID)
			}
			seen[r.ID] = true
			c.rules = append(c.rules, r)
		}
	}
	return nil
}

// HardRules returns the compiled hard.ask and hard.deny rules.
func (c *Config) HardRules() []hard.ConfigRule { return c.rules }

// KeyTable returns the built-in subcommand table with keys: applied.
func (c *Config) KeyTable() shell.KeyTable {
	return shell.BuiltinKeys().With(c.Keys)
}
