# nod

[日本語](README.ja.md)

nod is a [Claude Code](https://claude.com/claude-code) PermissionRequest hook that answers the permission prompts you would have allowed anyway, **only within the range you have already judged**.

It handles only the prompts that got past `permissions.allow` and Auto Mode. For each command it keeps a card of rules grown from your own past decisions, and an LLM judge allows a call only when it clearly matches a card. Anything else, and any error, falls through to the normal prompt.

- Claude Code only, on macOS and Linux, as a single Go binary.
- Not a security boundary: when nod breaks, the worst that happens is that you see a prompt.

## How it works

1. **Record.** Every prompt that reaches you is recorded with how you answered it: allowed, denied, or denied with a reason.
2. **Learn.** `nod learn` turns your answers into proposed changes to the card of each command key (`git push`, `gh pr create`, `WebFetch:example.com`, and so on). Allow rules are kept to the narrowest wording that explains what you allowed.
3. **Review.** `nod review` shows each proposal with the examples behind it. Nothing that widens an allow takes effect until you approve it.
4. **Judge.** When a prompt comes up for a command whose card has allow rules, a small model checks the call against the card, your recent messages and the card's examples, and either allows it or lets the prompt through.

A command with several parts (`git add . && git commit -m … && git push`) is split into units, and every unit must be allowed. Deterministic hard rules (`sudo`, piping into a shell, `eval`, a recursive `rm` outside the project, force pushes to `main`, arguments that touch `~/.ssh` or `~/.claude`, and others) run first and always prompt; cards and the judge cannot override them.

## Requirements

- Claude Code.
- For the judge and learning, one of:
  - `backend: claude` (the default): the `claude` command on `PATH`, signed in with your own Claude plan. nod runs `claude -p` with your tools, MCP servers, settings, CLAUDE.md and hooks turned off. nod never reads or stores your plan's credentials.
  - `backend: api`: an Anthropic API key in `NOD_ANTHROPIC_API_KEY` (or `ANTHROPIC_API_KEY`) in the environment Claude Code runs hooks in.

`record` mode calls no model and needs neither.

## Install

With Homebrew:

```sh
brew install --cask kechol/tap/nod
```

With Go:

```sh
go install github.com/kechol/nod/cmd/nod@latest
```

Or download an archive for your platform from the [releases](https://github.com/kechol/nod/releases) and check it against `checksums.txt`.

## Set up

```sh
nod init
```

This creates `~/.claude/nod/` with a `config.yaml` in `record` mode and prints a snippet for `~/.claude/settings.json`. Add it yourself; nod never edits your Claude Code settings:

- the `hooks` entries for PermissionRequest, PostToolUse, PostToolUseFailure, Stop and SessionEnd, all running `nod hook`;
- the `permissions.deny` entries `Edit(~/.claude/nod/**)`, `Write(~/.claude/nod/**)` and `Read(~/.claude/nod/**)`. **Add them.** Without them, the agent nod judges could rewrite its own cards.

The hooks take effect in Claude Code sessions started after the change.

## Roll out in three modes

Set `mode` in `~/.claude/nod/config.yaml`:

| mode | What nod does |
|---|---|
| `record` (default) | Records prompts and your answers. Never answers a prompt and calls no model |
| `shadow` | Also asks the judge, records what it would have done, and still lets every prompt through |
| `enforce` | Allows the calls the judge allows; everything else prompts as usual |

A suggested path:

1. Run `record` for a week or two. `nod log` and `nod stats` show which keys prompt most.
2. Run `nod review` to build cards from your answers, or write one with `nod card edit '<key>'`.
3. Switch to `shadow`. `nod stats` shows how often the judge agreed with you. A judge allow that you then denied is a sign that a card is too broad.
4. Switch to `enforce`. When nod allows something it should not have, run `nod flag <request_id>` (the ID is in `nod log`); the card gets an ask example right away.

In plan mode nod always lets the prompt through.

## Commands

| Command | What it does |
|---|---|
| `nod init` | Create the data directory and `config.yaml`, and print the settings snippet |
| `nod log [--key K] [--decision D] [-n N]` | List recent requests with their outcomes |
| `nod stats [--since 7d]` | Count requests by key and reason; automation rate and shadow agreement |
| `nod explain '<command>'` | Show how a command splits into units and keys, and which hard rules and cards apply (no model call) |
| `nod learn` | Turn new outcomes and flags into card proposals |
| `nod review [--no-learn]` | Approve, edit, keep or reject proposals |
| `nod card edit <key>` | Open a card in `$EDITOR` |
| `nod flag [-m note] <request_id>` | Report that an automatic allow was wrong |
| `nod gc` | Remove event files older than `retention_days` |
| `nod version` | Print the version |

## Safety model and limits

- **A key without a card always prompts.** The judge never allows a command on general knowledge.
- **The judge can only allow or let the prompt through.** Its worst mistake is an allow within what a card already allows. nod checks that every allow names an existing allow rule of the card.
- **Hard rules come first** and are plain Go code that cards, learning and the judge cannot change.
- **Widening needs you.** Learning only proposes; allow rules change when you approve them. Denials with a reason and `nod flag` tighten a card at once.
- **The model sees only the command, your own recent messages and the cards.** Tool output, file contents and assistant messages are never sent, which limits prompt injection through them. Instructions hidden in text you pasted yourself can still reach it.
- **Failures fall through.** Errors, timeouts, unparsable commands and an unreachable backend all leave the normal prompt in place.
- **Self-modification.** Commands that touch `~/.claude` always prompt, the `permissions.deny` entries above keep file tools out of nod's data, and `nod stats` and `nod review` warn when cards or `config.yaml` changed outside nod.

Limits:

- nod is not a sandbox. Use `permissions.deny`, sandboxes and managed settings for what must never happen.
- A card whose allow text is too broad leads to allows that are too broad. Read proposals before approving them.
- nod's shell parser (mvdan/sh) may read some commands differently from your shell. Syntax nod does not support, such as `if` and `for`, always prompts.
- Only Bash, WebFetch and MCP tools are judged. File tools such as Edit and Write are left to Claude Code's own prompts.
- Esc and a plain "No" look the same in the transcript, so both are recorded as a denial without a reason.

## Data and privacy

Everything lives in `~/.claude/nod/`: `config.yaml`, `cards/`, `proposals/`, monthly event logs in `events/`, `pending/`, `state.json` and `errors.log`. Files are created with mode 0600.

Events keep full commands and short excerpts of your recent messages. They are kept for `retention_days` (180 by default; `0` keeps them forever) and removed a month at a time by `nod gc` and at the end of a session. `context.user_messages: 0` stops nod from storing and sending your messages.

With `backend: claude`, the judge and learning send the command, the card and your recent messages to Claude through your own plan; with `backend: api`, through the Messages API with your key. That is no more than Claude Code itself already sends.

## Configuration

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
  max_chars: 500
examples_per_card: 8
pending_ttl_hours: 24
retention_days: 180          # 0 keeps events forever
keys: {}                     # add to or override the subcommand table
hard:
  ask: []
  deny: []
```

The design is described in [docs/spec.md](docs/spec.md).

## License

[MIT](LICENSE)
