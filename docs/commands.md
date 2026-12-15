# Command reference

Every `nod` command, its arguments and what it prints. For how to use them together, see the
[user manual](manual.md); for why nod behaves as it does, see the [design spec](spec.md).

`nod help` (also `-h`, `-help`, `--help`) prints the list of commands. `nod <command> --help` (also `-h`, `-help`),
and `nod help <command>`, print what the command does, its usage line and its options, then exit 0. An option is
written `--name VALUE`, or `-n N` for a one-letter option; a single dash works for every option too.

## Exit status

| Status | Meaning |
|---|---|
| 0 | Done |
| 1 | An error, such as an unreadable data directory or a card that could not be written |
| 2 | Wrong arguments; standard error gets a `nod: ` line naming the problem when there is one, the usage line and a pointer to `--help` |

`nod hook` is the exception: it always exits 0, so that a failure in nod never changes what the agent does.

## Agent and data directory

Every command except `nod version` and the help takes `--agent AGENT`, which says whose calls it works on:
`claude` (Claude Code, the default) or `codex` (Codex CLI). Each agent has its own data directory, `~/.claude/nod/`
for Claude Code and `~/.agents/nod/` for Codex, with its own `config.yaml`, cards, events and state; nothing is
shared between them. Any other value is wrong arguments.

A command works on the data directory of its agent and creates it (permissions 0700) when it is missing. `nod explain`, `nod review`, `nod stats`, `nod gc` and `nod hook` read `config.yaml`. One that does
not load is reported on standard error and the command runs with the default settings, except `nod gc`, which
stops instead of removing anything.

`nod log` and `nod stats` warn when `config.yaml` does not exist and point to `nod init` for the agent. `nod review` and
`nod stats` also warn when a card or `config.yaml` was added, changed or removed by something other than nod
(spec §10.2).

## Commands for people

### `nod init`

```text
nod init [--agent AGENT]
```

Creates the data directory and a `config.yaml` in `record` mode, unless one already exists. An existing file is
kept as it is; run at a terminal, `nod init` also records its contents as yours, which stops the "changed outside
nod" warning about it.

It then prints the setup prompt alone on stdout, and on stderr what it did with `config.yaml` and how to use the
prompt. Give the prompt to the agent, or pipe it to your clipboard (`nod init | pbcopy` on macOS): it asks the agent to
merge the snippet into its settings file, keeping every existing setting, changing nothing else and showing you the
diff before saving. nod itself never edits that file.

- Claude Code: into `~/.claude/settings.json`, the five hook entries that run `nod hook`, and the `permissions.deny`
  entries that keep Claude Code's file tools out of `~/.claude/nod/` and `~/.agents/nod/`.
- Codex: into `~/.codex/hooks.json`, the four hook entries that run `nod hook --agent codex`. The prompt asks Codex
  to tell you to trust them in `/hooks`, since Codex runs them only after that.

### `nod log`

```text
nod log [--agent AGENT] [--key KEY] [--decision DECISION] [-n N]
```

Lists the most recent requests, oldest first, with columns `TIME`, `KEY`, `DECISION`, `REASON`, `OUTCOME` and
`COMMAND`. The outcome is `(pending)` until it is settled; a denial with a reason shows the reason after the
outcome. The command is the Bash command, the URL of a WebFetch, or the input of an MCP tool. On a terminal each
line is cut to its width; piped output is whole. With nothing to list it prints `No requests recorded.`, or
`No requests match.` when `--key` or `--decision` is given.

| Option | Default | Meaning |
|---|---|---|
| `--key KEY` | all | Only requests with a unit whose key is `KEY` |
| `--decision DECISION` | all | Only requests with decision `allow` or `fallthrough` |
| `-n N` | 20 | Show at most `N` requests (at least 1) |

### `nod stats`

```text
nod stats [--agent AGENT] [--since WINDOW]
```

Counts requests and their outcomes:

- totals of decisions (allow, fallthrough) and outcomes (user allowed, user denied, unknown, pending);
- the automation rate (automatic allows / requests);
- judge calls, latency p50 and p95, shadow allows and the shadow agreement rate (shadow allows the user then
  allowed, out of the settled ones);
- fallthroughs by reason code and requests by Claude Code permission mode;
- a table per key, the keys with the most requests first.

`--since` takes a window such as `12h`, `7d` or `2w`, or a date such as `2026-11-01`. Without it, all retained
events are counted.

### `nod explain`

```text
nod explain [--agent AGENT] [--cwd DIR] [--judge] '<command>'
```

Shows how nod would handle a Bash command, without recording anything: its units with their keys, argv, flags,
redirections and directory; whether each key has a card; the hard rules that match; and, on the `Result` line, the
decision and reason the hook would return in the configured mode. A problem met while evaluating, such as an
unreadable card or a backend that cannot run, is shown as an `Error:` line before `Result`, where the hook would log
it, and does not change the exit status.

| Option | Meaning |
|---|---|
| `--cwd DIR` | The directory the command would run in (default: the current directory). It decides the project root and relative paths |
| `--judge` | Also ask the judge once, in any mode (`record` included) and without your recent messages, and show its answer per unit. This is one model call. A backend that cannot run is shown as an error |

### `nod review`

```text
nod review [--agent AGENT] [--no-learn]
```

Runs three steps in order:

1. Lists the automatic allows recorded since the last review that are not flagged yet (the newest 50, numbered)
   and asks once for the numbers of the wrong ones, such as `2 5`; Enter means none. For each number it asks why,
   records a flag, and adds an ask example to the card of every key the allow was attributed to. Any answer moves
   the review position past the listed allows; end of input (Ctrl-D) keeps them for next time.
2. Learns: turns new outcomes and flags into card proposals with the learning model, one model call per key (up to
   two minutes each). It first prints how many keys and examples it learns from, then a line per key: the key and
   its example count before the call, then `proposed`, `failed` or `nothing to propose` with the time taken. The
   errors of failed keys follow on stderr. `--no-learn` skips this step.
   When the backend cannot run, learning is skipped with a message and review goes on.
3. Shows each proposal: its summary, then the examples behind it, then last the changes to the card, next to the
   question. The examples with the same command, decision, reason and flag share a line with their count (`×3`);
   at most five such lines are shown, asks and flags first and then the most frequent, and on a terminal each is
   cut to its width. The changes to the card are a line diff of `key`, `allow`, `ask` and `notes`, and a line that
   counts the examples kept, added and removed; every example the card would lose is listed. It then asks for one
   of: `a` approve, `e` edit in `$VISUAL`, `$EDITOR` or `vi` (as `nod card edit`) and then apply, `s` keep for
   later, `r` reject (never proposed again from the same examples), `v` show every example with the message you
   sent before it, then ask again. End of input keeps the remaining proposals.
   On a terminal the proposals and the question are colored, unless `NO_COLOR` is set to a non-empty value or `TERM` is `dumb`.

It ends with the counts of approved, edited, kept and rejected proposals.

### `nod card edit`

```text
nod card edit [--agent AGENT] '<key>'
```

Opens the card of `key` in `$VISUAL`, `$EDITOR` or `vi`. A key without a card starts from a commented template.
An edit that does not parse, or that changes `key`, can be edited again; answering `n`, or end of input, saves nothing and exits with status 1. The card is saved only when it is valid,
and only if it did not change on disk while you were editing it. Saving without changes writes nothing.

### `nod gc`

```text
nod gc [--agent AGENT]
```

Removes the monthly event files whose month ended more than `retention_days` ago and prints each one removed.
With `retention_days: 0` it removes nothing. A `config.yaml` that does not load stops it, since a removal cannot be
undone.

### `nod version`

```text
nod version
```

Prints the version of the binary. `nod --version` and `nod -v` do the same.

## Command for the agents

### `nod hook`

```text
nod hook [--agent AGENT]
```

Reads one hook event of the agent as JSON on standard input. The agent runs it for the events registered by
`nod init`, Codex with `--agent codex`:

| Event | What nod does |
|---|---|
| `PermissionRequest` | Judges the call; prints an allow decision, or nothing to let the prompt through; records the request and, on fallthrough, a pending |
| `PostToolUse`, `PostToolUseFailure` (Claude Code only) | Settles the matching pending as allowed by the user |
| `Stop` | Settles the session's remaining pending from the transcript (Codex's rollout for Codex) |
| `SessionEnd` | Discards old pending and, at most once a day, event files older than `retention_days` |

It takes no arguments but `--agent` and always exits 0; errors go to standard error and to `errors.log` in the data
directory. Wrong arguments go to standard error only, since the data directory depends on them.
With `NOD_DEBUG_DUMP=1` in its environment it also writes what it received to `debug/` in the data directory, for
checking the agent's behavior (spec §12).
