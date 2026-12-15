package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/kechol/nod/internal/store"
)

// configTemplate is written by `nod init` when config.yaml does not exist
// (spec §14).
const configTemplate = `mode: record                 # record | shadow | enforce
backend: claude              # claude (your own claude -p) | api (API key)
judge:
  model: claude-haiku-5-5
  timeout_ms: 20000
learn:
  model: claude-sonnet-5-5
context:
  user_messages: 3           # 0 disables
retention_days: 180          # days events are kept; 0 keeps them forever
keys: {}                     # add to or override the subcommand table, e.g. mytool: { depth: 2, value_flags: ["--profile"] }
hard:
  ask: []
`

// settingsSnippet is the settings.json fragment of spec §4.1 with the
// permissions.deny entries of spec §10.2, which the setup prompt carries.
const settingsSnippet = `{
  "hooks": {
    "PermissionRequest":  [{ "matcher": "Bash|WebFetch|mcp__.*", "hooks": [{ "type": "command", "command": "nod hook", "timeout": 30 }] }],
    "PostToolUse":        [{ "matcher": "Bash|WebFetch|mcp__.*", "hooks": [{ "type": "command", "command": "nod hook", "timeout": 5 }] }],
    "PostToolUseFailure": [{ "matcher": "Bash|WebFetch|mcp__.*", "hooks": [{ "type": "command", "command": "nod hook", "timeout": 5 }] }],
    "Stop":               [{ "hooks": [{ "type": "command", "command": "nod hook", "timeout": 10 }] }],
    "SessionEnd":         [{ "hooks": [{ "type": "command", "command": "nod hook", "timeout": 5 }] }]
  },
  "permissions": {
    "deny": [
      "Edit(~/.claude/nod/**)", "Write(~/.claude/nod/**)", "Read(~/.claude/nod/**)",
      "Edit(~/.agents/nod/**)", "Write(~/.agents/nod/**)", "Read(~/.agents/nod/**)"
    ]
  }
}`

// codexHooksSnippet is the hooks.json fragment of spec §4.1 for Codex. Codex
// has no rule that keeps its file tools out of a directory, so there is no
// counterpart to permissions.deny (spec §10.2).
const codexHooksSnippet = `{
  "hooks": {
    "PermissionRequest": [{ "matcher": "Bash|apply_patch|mcp__.*", "hooks": [{ "type": "command", "command": "nod hook --agent codex", "timeout": 30 }] }],
    "PostToolUse":       [{ "matcher": "Bash|apply_patch|mcp__.*", "hooks": [{ "type": "command", "command": "nod hook --agent codex", "timeout": 5 }] }],
    "Stop":              [{ "hooks": [{ "type": "command", "command": "nod hook --agent codex", "timeout": 10 }] }],
    "SessionEnd":        [{ "hooks": [{ "type": "command", "command": "nod hook --agent codex", "timeout": 3 }] }]
  }
}`

// setupPrompt returns the setup prompt for agent: the text nod init prints
// on stdout for the user to give the agent, which merges the snippet into its
// settings file. nod itself never writes that file (D-013, D-100).
func setupPrompt(agent string) string {
	if agent == store.AgentCodex {
		return `Set up nod, a PermissionRequest hook, in my Codex hooks file,
~/.codex/hooks.json. nod never edits this file itself.

1. Read ~/.codex/hooks.json; if it does not exist, start from {}.
2. Merge in the JSON below, keeping every existing hook: under "hooks",
   append each event's entry to that event's array, unless an entry running
   "nod hook --agent codex" is already there.
3. Change nothing else, keep the file valid JSON, and show me the diff
   before saving.

` + codexHooksSnippet + `

When you are done, tell me to trust the new hooks in /hooks, since Codex
runs a new or changed hook only after that, and that they take effect in
Codex sessions started afterwards.`
	}
	return `Set up nod, a PermissionRequest hook, in my Claude Code user settings,
~/.claude/settings.json. nod never edits this file itself.

1. Read ~/.claude/settings.json; if it does not exist, start from {}.
2. Merge in the JSON below, keeping every existing setting:
   - under "hooks", append each event's entry to that event's array, unless
     an entry running "nod hook" is already there;
   - under "permissions.deny", add each entry that is not already present.
     They keep Claude Code's file tools out of nod's data directories, so
     the agent nod judges cannot rewrite nod's rules.
3. Change nothing else, keep the file valid JSON, and show me the diff
   before saving.

` + settingsSnippet + `

When you are done, tell me that the hooks take effect in Claude Code
sessions started afterwards.`
}

func runInit(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("init")
	agent := addAgentFlag(fs)
	if code, ok := parseArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	if fs.NArg() != 0 {
		return usageError(stderr, "init", "")
	}
	if code, ok := checkAgent(stderr, "init", *agent); !ok {
		return code
	}
	root, err := store.DefaultRoot(*agent)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	dir, err := store.Open(root)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	cfgPath := dir.Path("config.yaml")
	created, err := createExclusive(cfgPath, []byte(configTemplate))
	if err != nil {
		fmt.Fprintf(stderr, "nod: write config.yaml: %s\n", printableLines(err.Error()))
		return 1
	}
	if created {
		if err := dir.RecordHash("config.yaml", []byte(configTemplate)); err != nil {
			fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
			return 1
		}
		fmt.Fprintf(stderr, "Created %s (mode: record).\n", cfgPath)
	} else if isTerminal(stdin) {
		// Running init at a terminal on an existing config.yaml is how the
		// user says its contents are theirs, which stops the "changed outside
		// nod" warning. An agent's Bash tool has no terminal, so it cannot
		// silence the warning this way.
		b, err := os.ReadFile(cfgPath)
		if err == nil {
			err = dir.RecordHash("config.yaml", b)
		}
		if err != nil {
			fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
			return 1
		}
		fmt.Fprintf(stderr, "Kept the existing %s and recorded its contents as yours.\n", cfgPath)
	} else {
		fmt.Fprintf(stderr, "Kept the existing %s.\n", cfgPath)
	}
	// Only the prompt goes to stdout, so that piping nod init copies it whole.
	if *agent == store.AgentCodex {
		fmt.Fprintln(stderr, "Give the prompt below to Codex: it adds nod's hooks to ~/.codex/hooks.json.")
		fmt.Fprintln(stderr, "Only the prompt is on stdout, so `nod init --agent codex | pbcopy` copies it on macOS.")
	} else {
		fmt.Fprintln(stderr, "Give the prompt below to Claude Code: it adds nod's hooks and permissions.deny")
		fmt.Fprintln(stderr, "entries to ~/.claude/settings.json. Only the prompt is on stdout, so")
		fmt.Fprintln(stderr, "`nod init | pbcopy` copies it on macOS.")
	}
	fmt.Fprintln(stderr)
	fmt.Fprintln(stdout, setupPrompt(*agent))
	return 0
}

// createExclusive writes data to path with 0600 unless path already exists.
func createExclusive(path string, data []byte) (bool, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return false, err
	}
	return true, f.Close()
}
