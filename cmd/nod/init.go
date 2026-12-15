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
// permissions.deny entries of spec §10.2.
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
		fmt.Fprintf(stdout, "Created %s (mode: record).\n", cfgPath)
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
		fmt.Fprintf(stdout, "Kept the existing %s and recorded its contents as yours.\n", cfgPath)
	} else {
		fmt.Fprintf(stdout, "Kept the existing %s.\n", cfgPath)
	}
	fmt.Fprintln(stdout)
	if *agent == store.AgentCodex {
		fmt.Fprintln(stdout, "Merge this into ~/.codex/hooks.json yourself; nod never edits that file:")
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, codexHooksSnippet)
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, "Codex runs the hooks only after you trust them in /hooks.")
		return 0
	}
	fmt.Fprintln(stdout, "Merge this into ~/.claude/settings.json yourself; nod never edits that file:")
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, settingsSnippet)
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, "The permissions.deny entries stop the agent from editing nod's cards and")
	fmt.Fprintln(stdout, "configuration through file tools. Adding them is strongly recommended.")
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
