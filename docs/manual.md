# User manual

[日本語](manual.ja.md)

How to go from installing nod to letting it answer prompts, how to grow the range it allows and how to keep an eye
on it. The
overview and installation are in the [README](../README.md); every command and option is in the
[command reference](commands.md).

## Contents

1. [Overview](#overview)
2. [Get started](#get-started)
3. [Hand prompts over step by step](#hand-prompts-over-step-by-step)
4. [Reviewing](#reviewing)
5. [Cards](#cards)
6. [How nod reads a command](#how-nod-reads-a-command)
7. [Configuration](#configuration)
8. [Troubleshooting](#troubleshooting)

## Overview

nod is called each time the agent, Claude Code or Codex CLI, is about to show a "may I run this command?" permission prompt, and checks
whether it may allow the call for you. It allows the call only when it can say for sure that it may, and otherwise
shows the prompt as usual. It records how you answered each prompt, and later grows the range it may allow from
those records.

This manual uses these words:

| Word | Meaning |
|---|---|
| unit | The smallest part nod judges. `git add . && git commit -m x` has two: `git add` and `git commit` |
| key | The name of a kind of unit, such as `git push`, `gh pr create` or `WebFetch:example.com` |
| card | One file per key that holds how far to allow it: what may be allowed (allow), what must always prompt (ask) and examples of past decisions |
| judge | A small AI model that checks a call against its card and decides whether to allow it |
| hard rule | A fixed rule built into nod. When one matches, the prompt is always shown, whatever the card or the judge says |
| mode | How much nod may do: `record` only records, `shadow` also records what the judge would answer, `enforce` actually allows |
| review | Going through `nod review`: looking back at automatic allows and approving card proposals |
| flag | The mark "this was wrong" that you put on an automatic allow in a review |

When a prompt is about to come up, nod checks the call in this order:

1. It splits the call into units and gives each unit its key.
2. If a hard rule matches any unit, the prompt is shown.
3. If any key has no card, the prompt is shown.
4. The judge allows the call only when it answers that every unit clearly matches an allow rule of its card.
   Otherwise the prompt is shown.

nod actually allows a call only when the mode is `enforce`. In `record` and `shadow`, every prompt is shown as usual.

## Get started

Installation is in the [quick start of the README](../README.md#quick-start).

1. Run `nod init`. It creates `~/.claude/nod/` with a `config.yaml` in `record` mode and prints a setup prompt for
   Claude Code. Only the prompt is on stdout, so `nod init | pbcopy` copies it on macOS.
2. Give the prompt to Claude Code, check the diff it shows you, and let it save `~/.claude/settings.json`; nod itself
   never edits that file. The prompt adds:
   - the `hooks` entries for PermissionRequest, PostToolUse, PostToolUseFailure, Stop and SessionEnd, all running
     `nod hook`;
   - the `permissions.deny` entries `Edit`, `Write` and `Read` for `~/.claude/nod/**` and for Codex's
     `~/.agents/nod/**`. Add them: without them, the agent nod judges could rewrite the cards that judge it.
3. Start a new Claude Code session. Hooks take effect only in sessions started after the change.

Every prompt then adds a line to `nod log`. To see how nod would handle a command, run `nod explain 'the command'`.

`shadow` and `enforce` use the judge and `nod review` uses the learning model, so pick a backend in `config.yaml`:

- `backend: claude` (the default) runs your own `claude -p`, signed in with your plan, with your tools, MCP
  servers, settings, CLAUDE.md and hooks turned off.
- `backend: api` uses an Anthropic API key from `NOD_ANTHROPIC_API_KEY`, or `ANTHROPIC_API_KEY` when that is unset,
  in the environment the agent runs hooks in.

`record` mode calls no model and needs neither.

### With Codex CLI

Codex has its own data directory, `~/.agents/nod/`, with its own cards and records; nothing carries over between the
agents. Every path in this manual is the one for Claude Code: for Codex, read `~/.agents/nod/` for `~/.claude/nod/`,
and give `--agent codex` to every command, such as `nod review --agent codex`.

1. Run `nod init --agent codex`. It creates `~/.agents/nod/` with a `config.yaml` in `record` mode and prints a setup
   prompt for Codex.
2. Give the prompt to Codex, check the diff it shows you, and let it save `~/.codex/hooks.json`: the prompt adds the
   `hooks` entries for PermissionRequest, PostToolUse, Stop and SessionEnd, all running `nod hook --agent codex`.
   Then trust them in Codex's `/hooks`; Codex runs a new or changed hook only after you do.
3. Start a new Codex session.

Codex has no `permissions.deny` for its file tools, so keep its sandbox on: without an approval from you, the agent
can then write only inside the workspace and temporary directories, not `~/.agents/nod/`. Commands that name
`~/.codex` or either agent's data prompt, as far as nod can read the path: a path built from variables or expansions
can hide it.

nod settles a Codex call you allowed from Codex's PostToolUse, or at the end of the turn from Codex's session log
(the rollout), where it also reads your recent messages for the judge. A call that Codex's automatic review answered
(`--approve-for-me`) is recorded with an unknown outcome, since you did not answer it. A command you refuse is
recorded as a denial without a reason at the end of a later turn in the same session, since Codex runs nothing at the
end of the turn you refused in; a refused patch or MCP call is recorded with an unknown outcome. With `shadow`, `enforce` and `nod review`, commands
and messages from Codex sessions go to Anthropic through the backend, in addition to OpenAI.

## Hand prompts over step by step

Set `mode` in `~/.claude/nod/config.yaml`. It applies to the next hook run; no restart is needed.

| mode | What nod does |
|---|---|
| `record` (default) | Records prompts and your answers. Never answers a prompt and calls no model |
| `shadow` | Also asks the judge and records what it would have done, but still lets every prompt through |
| `enforce` | Allows the calls the judge allows; everything else prompts as usual |

A suggested path:

1. **record, one or two weeks.** Work as usual. `nod stats` and `nod log` show which keys prompt most.
2. **Build cards.** Run `nod review` to turn your answers into card proposals and approve the ones you agree with,
   or write a card yourself with `nod card edit '<key>'`.
3. **shadow.** `nod stats` shows the shadow agreement rate: how often you allowed what the judge would have
   allowed. A judge allow that you then denied means a card is too broad; tighten it before going on.
4. **enforce.** Run `nod review` now and then. It starts by listing the automatic allows since the last review;
   name the wrong ones and their cards get an ask example at once.

When the agent's permission mode is `plan`, nod always lets the prompt through, whatever the mode.

## Reviewing

`nod review` is the one command for looking back and learning. Run it every few days.

1. **Wrong allows.** It lists the automatic allows since the last review, numbered. Type the numbers of the ones
   that should not have been allowed (`2 5`), or press Enter for none. For each, give a short reason; it becomes an
   ask example on the card. Press Ctrl-D to stop and see the same list next time.
2. **Learning.** It turns new answers and flags into card proposals with an AI model for learning. Allow rules are kept
   to the narrowest wording that explains what you allowed. Add `--no-learn` to skip this step.
3. **Proposals.** For each proposal it shows the examples behind it, then the changes to the card. Repeated
   examples share a line with their count, and only the first five lines are shown, denials and flags first; the
   card's examples are counted rather than listed, except those the card would lose.
   Answer `a` to approve, `e` to edit it first, `s` to keep it for later or `r` to reject it, or `v` to see every
   example with your message before it. A rejected proposal is
   never made again from the same examples.

Nothing that widens an allow takes effect until you approve it.

## Cards

A card is `~/.claude/nod/cards/<slug>.yaml` for one key:

```yaml
key: git push
allow:
  - Push a work branch other than main/master to origin
ask:
  - Anything with --force / --force-with-lease
  - Pushing to a remote other than origin
notes: Release branches are pushed by humans
examples:
  - cmd: git push -u origin feat/login
    context: "Push it so I can open a PR"
    decision: allow
    by: user
    at: 2026-11-20
  - cmd: git push origin feat/login --force
    decision: ask
    reason: "No force push; use a new branch instead"
    by: user
    at: 2026-11-22
updated_at: 2026-11-22
```

| Field | Meaning |
|---|---|
| `allow` | What may be allowed automatically. The judge allows a unit only when it names one of these rules |
| `ask` | What must always prompt. It wins over `allow` |
| `notes` | Anything else the judge should know |
| `examples` | Past decisions: `decision` is `allow` or `ask`, `by` is `user` or `flag` (from `nod review`) |

- A key without a card always prompts, and so does a card with an empty `allow`: write one to say "always ask".
- A card keeps at most 8 examples. The oldest `allow` examples go first; `ask` examples are kept longest.
- Write allow rules narrowly, in terms of what you can see in the command: the branch, the remote, the options, the
  path. A broad rule leads to broad allows.
- Edit cards with `nod card edit '<key>'`, which checks the file before saving it. Editing the files directly also
  works, but `nod review` and `nod stats` then warn that a card changed outside nod.
- A denial you give with a reason ("No, because …") is added to the card as an ask example right away.

Keeping `~/.claude/nod/cards/` in git is a good way to see how cards change; nod does not run git.

## How nod reads a command

This helps when you want to know why a call prompted, or when you write the rules of a card.

### Keys and units

- A Bash command is parsed, and every simple command in it is a unit: `git add . && git commit -m x` has the units
  `git add` and `git commit`. Every unit must be allowed for the call to be allowed.
- The key is the command name, plus subcommand words for the CLIs in the built-in table (`git push`,
  `gh pr create`, `docker compose up`); options are skipped. Wrappers such as `env`, `timeout` and `nohup`, which run
  another command, are stripped, and the key comes from the command inside.
- `cd`, `echo`, `printf`, `pwd`, `test`, `[`, `true`, `false`, `export` and `:` need no card. A call made only of them
  falls through.
- WebFetch is keyed by host (`WebFetch:example.com`), and MCP tools by server and tool
  (`mcp:github/create_issue`). Other tools are recorded only.
- `if`, `for`, `while`, `case`, function definitions and extended glob patterns such as `!(x)` or `*(...)` (a zsh glob
  qualifier can run a command) are not supported: such a call always prompts.

To see the units and keys of a command, run `nod explain 'the command'`. To change how a CLI is keyed, see `keys`
under [Configuration](#configuration).

### Hard rules

Hard rules run before cards and the judge, always prompt, and cannot be overridden by a card. The built-in ones
catch:

| Rule | What it catches |
|---|---|
| `privilege` | `sudo`, `doas`, `su` |
| `pipe-to-shell` | Piping into `sh`, `bash`, `zsh`, `fish`, `dash`, `ksh` or an interpreter without a script |
| `dynamic-exec` | `eval`, `source`, `.`; a shell (`sh`, `bash`, `zsh`, `fish`, `dash`, `ksh`) given a `-c` script nod cannot read (such as a non-literal one, or one for a shell other than `bash` and `sh`), a non-literal script file, `--rcfile` or `--init-file`, a here-document or here-string, or zsh's `print -P` given `$`, a backquote or a dynamic argument such as a glob |
| `sensitive-path` | Arguments or redirections touching `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.config/gcloud`, `~/.netrc`, `~/.claude`, `~/.codex`, `.env*` or nod's data directory of either agent |
| `write-outside` | A write redirection that, after following symbolic links, lands outside the project (the git root, or the directory; none when that is `/`, your home directory or above it) and outside `/tmp` and `$TMPDIR`, other than `/dev/null` |
| `rm-outside` | A recursive `rm` that, after following symbolic links, lands outside the project, of `/` or `~`, or of a dynamic path |
| `force-protected` | A force push to `main`, `master` or `release/*`, or one that names no branch |
| `risky-env` | Setting `LD_PRELOAD`, `DYLD_*`, `PATH`, `GIT_SSH_COMMAND`, `NODE_OPTIONS` and the like |
| `system` | `dd`, `mkfs*`, `shutdown`, `reboot`, `launchctl`, `systemctl`, `crontab` |

Add your own under `hard.ask` in `config.yaml`. `key` is a glob over a unit's key (`*` matches anything), and
`match` is a regular expression over that unit's words joined by spaces. A rule needs at least one of the two; a
rule with only `match` is also tried on the whole command. `id` is lowercase letters, digits and hyphens, and may
not reuse a built-in rule name.

```yaml
hard:
  ask:
    - { id: prod-kubectl, key: "kubectl *", match: "--context[= ]prod" }
    - { id: no-npm-publish, key: "npm publish" }
```

A hard rule only sends the call to the normal prompt. To refuse an operation outright, put it in Claude Code's
`permissions.deny`.

### What the judge receives

The judge receives only:

- the full command and the units nod split it into (key, arguments, redirections, the names of prefix environment
  variables and so on);
- the card of each unit (`allow`, `ask`, `notes`, `examples`);
- the working directory, the project root and the current branch;
- your recent messages (3 by default, up to 500 characters each);
- the facts nod observed about each Bash unit.

The facts are:

- where each path in the arguments points: scratch (temporary directories), the project, home, a sensitive location
  (the `sensitive-path` locations, `.git`, shell startup files and the like), the system, or unknown;
- a program given by a path that is not the one `PATH` finds;
- where a script the unit runs comes from: unchanged since the last commit, changed, not tracked by git, outside the
  project, or unknown;
- a path that an earlier unit of the same command writes;
- options and environment variable names that neither the card's allow examples nor the requests you allowed before
  for that key used.

A fact never makes a call prompt on its own. The judge does not count a unit as clearly matching an allow rule when
its facts reach beyond what that rule and the allow examples cover.

Tool output, file contents and assistant messages are never given to the judge.

## Configuration

`~/.claude/nod/config.yaml` with every setting at its default:

```yaml
mode: record                 # record | shadow | enforce
backend: claude              # claude (your own claude -p) | api (API key)
judge:
  model: claude-haiku-5-5
  timeout_ms: 20000
learn:
  model: claude-sonnet-5-5
context:
  user_messages: 3           # 0 disables
retention_days: 180          # days events are kept; 0 keeps them forever
keys: {}                     # add to or override the subcommand table
hard:
  ask: []
```

| Key | Default | Allowed values |
|---|---|---|
| `mode` | `record` | `record`, `shadow`, `enforce` |
| `backend` | `claude` | `claude`, `api` |
| `judge.model` | `claude-haiku-5-5` | Any model name the backend accepts |
| `judge.timeout_ms` | 20000 | 100 to 120000. A slower answer falls through |
| `learn.model` | `claude-sonnet-5-5` | Any model name the backend accepts |
| `context.user_messages` | 3 | 0 to 20 of your latest messages, stored with each request and given to the judge. 0 stores and sends none |
| `retention_days` | 180 | 0 to 3650. Event files are removed a month at a time once older; 0 keeps them |
| `keys` | none | Per CLI: `depth` (0 to 5 subcommand words), `value_flags` (options whose value is the next word), `bool_flags` |
| `hard.ask` | none | Your own hard rules (see [Hard rules](#hard-rules)) |

Unknown keys are errors, so a misspelled setting is not silently ignored. When `config.yaml` does not load, nod
logs the error and runs with the defaults, which means `record` mode and the built-in hard rules only. Example of
`keys`:

```yaml
keys:
  mytool: { depth: 2, value_flags: ["--profile"] }
```

## Troubleshooting

### Why did a call prompt?

`nod log` shows the reason of every request, and `nod explain 'the command'` shows how a command would be handled
now. The reason codes:

| Reason | Meaning |
|---|---|
| `judge_allow` | Allowed by the judge (enforce mode) |
| `shadow_allow` | The judge would have allowed it (shadow mode) |
| `judge_ask` | The judge did not allow every unit |
| `judge_error` | The judge failed or timed out |
| `record` | `record` mode, or a backend that cannot run |
| `no_card:<key>` | No card for this key |
| `card_ask:<key>` | The card has no allow rule |
| `hard:<rule>` | A hard rule matched |
| `trivial` | Only commands that need no card |
| `plan_mode` | The agent's permission mode was `plan` |
| `unsupported_syntax` | Shell syntax nod does not handle, such as `if` or `for` |
| `invalid_url` | A WebFetch URL that could not be read |
| `input_too_large` | An MCP input over 2 KB |
| `no_key` | A tool nod does not judge |
| `invalid_input` | Tool input nod could not read |

### nod seems to do nothing

- Check `~/.claude/nod/errors.log`. Hook errors go there; the call always falls through.
- A `config.yaml` that does not load leaves nod in `record` mode. Any command that reads it, such as `nod stats`,
  prints the error.
- With `shadow` or `enforce` and no usable backend (no API key, no `claude` on `PATH`), nod behaves like `record`
  and logs it once a day. `nod explain --judge '<command>'` shows the error at once.
- Hooks registered in `settings.json` or `hooks.json` apply only to sessions started afterwards, and Codex runs them
  only after you trust them in `/hooks`.
- For Codex, every command needs `--agent codex`; without it, a command shows Claude Code's data.

### "changed outside nod" warnings

`nod review` and `nod stats` warn when a card or `config.yaml` no longer matches what nod last wrote, and when one
was removed; a removal is reported once when you run them in a terminal. If you edited `config.yaml` yourself, for
example to change the mode, run `nod init` in a terminal: it keeps the file and records its contents as yours, and
the warning stops. If you edited a card yourself, the warning stops after
nod next writes that card. If you did not make the change, check what changed: it may have been the agent.

### Checking what the agent sends

With `NOD_DEBUG_DUMP=1` in the environment the agent runs hooks in, `nod hook` writes what it received to `debug/` in
the agent's data directory, such as `~/.claude/nod/debug/`. It records whether the API key variables are set, never their values. Turn it off when you
are done: the dumps hold full commands.
