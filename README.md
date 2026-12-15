# nod

[日本語](README.ja.md)

nod answers the "may I run this command?" permission prompts of Claude Code and Codex CLI for you. It answers only when you allowed the same kind of operation before and this call stays within that range. Otherwise you see the prompt as usual.

nod runs as a hook of the agent (a command Claude Code or Codex calls at set points). It handles only the prompts that got past the agent's own rules (Claude Code's allow list `permissions.allow` and Auto Mode, Codex's sandbox and approval policy) and would reach you.

- Claude Code and Codex CLI, on macOS and Linux, as a single Go binary.
- Each agent has its own cards and records: what you allow in one does not carry over to the other.
- Not a security boundary: when nod breaks, the worst that happens is that you see a prompt.

## Why use it

- **Stop answering the same kind of prompt again and again.** If you allow every `git push` to a work branch, nod
  allows that kind of push for you.
- **You decide how far it goes.** A kind of command you never judged always prompts. The range nod allows grows only
  when you approve a proposal from nod.
- **Roll it out gradually.** At first nod only records the prompts and your answers. You check what nod would have
  answered before you let it answer.

## Quick start

1. Install nod.

   ```sh
   brew install --cask kechol/tap/nod
   # or
   go install github.com/kechol/nod/cmd/nod@latest
   ```

   You can also download an archive for your platform from the [releases](https://github.com/kechol/nod/releases) and check it against `checksums.txt`.

2. Set nod up.

   ```sh
   nod init
   ```

   This creates nod's data directory `~/.claude/nod/` and its configuration file `config.yaml`, starting in the mode
   that only records (`record`). It then prints a prompt for Claude Code that adds nod's settings to
   `~/.claude/settings.json`; only the prompt is on stdout, so `nod init | pbcopy` copies it on macOS.

3. Give the prompt to Claude Code, check the diff it shows you, and let it save the file; nod never edits your
   Claude Code settings itself. The prompt adds:
   - the `hooks` entries that call `nod hook` at five points: PermissionRequest, PostToolUse, PostToolUseFailure, Stop
     and SessionEnd;
   - the `permissions.deny` entries `Edit`, `Write` and `Read` for `~/.claude/nod/**` and for Codex's
     `~/.agents/nod/**`. **Add them.** nod's data holds the rules it decides with; without these entries, the Claude
     Code agent that nod judges could rewrite those rules itself.

4. Start a new Claude Code session. The hooks take effect in sessions started after the change. At this stage nod only records the prompts and your answers.

5. After a week or two of normal work, run `nod review`. From the answers it recorded, it proposes how far to allow
   each kind of command; approve the proposals you agree with. How to check nod's answers and then let it answer is
   in the [user manual](docs/manual.md).

nod calls an AI model (Claude) to decide whether to allow a call and to write proposals. Choose how it calls the model
with `backend` in `config.yaml`. While nod only records, you need neither.

- `backend: claude` (the default): the `claude` command on `PATH`, signed in with your own Claude plan. nod runs `claude -p` with your tools, MCP servers, settings, CLAUDE.md and hooks turned off. nod never reads or stores your plan's credentials.
- `backend: api`: an Anthropic API key in `NOD_ANTHROPIC_API_KEY` (or `ANTHROPIC_API_KEY`) in the environment the agent runs hooks in.

### With Codex CLI

1. Run `nod init --agent codex`. It creates Codex's own data directory `~/.agents/nod/` and prints a prompt for Codex
   that adds to `~/.codex/hooks.json` the `hooks` entries that call `nod hook --agent codex` at four points:
   PermissionRequest, PostToolUse, Stop and SessionEnd.
2. Give the prompt to Codex, check the diff it shows you, and let it save the file. Then trust the hooks in Codex's
   `/hooks`; Codex runs a new hook only after you do.
3. Start a new Codex session, and give `--agent codex` to every nod command for it, such as
   `nod review --agent codex`.

Codex has no counterpart of `permissions.deny` for its file tools. Keep its sandbox on, so that the agent cannot
write `~/.agents/nod/` without asking you. nod calls the same backend for Codex, so with `shadow` or `enforce` and
in `nod review`, commands and messages from Codex sessions also go to Anthropic.

## How it works

nod uses these words:

| Word | Meaning |
|---|---|
| key | The name of a kind of command, such as `git push`, `gh pr create` or `WebFetch:example.com` |
| card | One file per key that holds how far to allow it: what may be allowed (allow), what must always prompt (ask) and examples of past decisions. Only your own actions change it: approving a proposal, denying with a reason, marking an allow as wrong in a review, or editing with `nod card edit` |
| judge | A small AI model that checks a call against its card and decides whether to allow it |
| hard rule | A fixed rule built into nod. When one matches, such as `sudo`, the prompt is always shown, whatever the card or the judge says |
| review | Going through `nod review`: looking back at automatic allows and approving card proposals |

nod works in four steps:

1. **Record.** Every prompt that reaches you is recorded with how you answered it: allowed, denied, or denied with a reason.
2. **Learn.** `nod review` turns your recorded answers into proposed changes to the card of each key. Allow rules are kept to the narrowest wording that explains what you allowed.
3. **Review.** It then shows each proposal with the examples behind it. Nothing that widens an allow takes effect until you approve it.
4. **Judge.** When a prompt is about to come up for a command whose card has allow rules, the judge checks the call against the card, your recent messages and the card's examples, and either allows it or lets the prompt through.

A command with several parts (`git add . && git commit -m … && git push`) is split into its commands, and every one
must be allowed. Hard rules run before the judge. Examples are `sudo`, piping into a shell, `eval`, a recursive `rm`
outside the project, force pushes to `main` and arguments that touch `~/.ssh` or `~/.claude`.

## Safety model and limits

- **A key without a card always prompts.** The judge never allows a command on general knowledge.
- **The judge can only allow or let the prompt through.** Its worst mistake is an allow within what a card already allows. nod checks that every allow names an existing allow rule of the card.
- **Hard rules come first** and are plain Go code that cards, learning and the judge cannot change.
- **Widening needs you.** Learning only proposes; allow rules change when you approve them. Denials with a reason and allows you mark as wrong in `nod review` tighten a card at once.
- **The model sees only the command, where it runs (directory, project root and branch), what nod observed about its paths, programs, options and environment variable names, your own recent messages and the cards.** Tool output, file contents and assistant messages are never sent, which limits prompt injection through them. Instructions hidden in text you pasted yourself can still reach it.
- **Failures fall through.** Errors, timeouts, unparsable commands and a model nod cannot reach all leave the normal prompt in place.
- **Self-modification.** Commands that name `~/.claude`, `~/.codex` or nod's data of either agent prompt, as far as nod can read the path (a path built from variables or expansions can hide it), the `permissions.deny` entries from the quick start keep Claude Code's file tools out of nod's data, and `nod stats` and `nod review` warn when cards or `config.yaml` changed outside nod.

Limits:

- nod is not a sandbox. Use `permissions.deny`, sandboxes and managed settings for what must never happen.
- A card whose allow text is too broad leads to allows that are too broad. Read proposals before approving them.
- nod's shell parser (mvdan/sh) may read some commands differently from your shell. Syntax nod does not support, such as `if` and `for`, always prompts.
- Only Bash, WebFetch and MCP tools are judged. File tools such as Edit and Write, and Codex's `apply_patch`, are left to the agent's own prompts.
- Esc and a plain "No" look the same in Claude Code's transcript, so both are recorded as a denial without a reason. A command you refuse in Codex is recorded as a denial without a reason once a later turn of the session ends; a refused patch or MCP call is recorded with an unknown outcome.

## Data and privacy

Everything for Claude Code lives in `~/.claude/nod/`, and everything for Codex in `~/.agents/nod/`: `config.yaml`, `cards/`, `proposals/`, monthly event logs in `events/`, `pending/`, `state.json` and `errors.log`. Files are created with mode 0600.

Events keep full commands and short excerpts of your recent messages. They are kept for `retention_days` (180 by default; `0` keeps them forever) and removed a month at a time by `nod gc` and at the end of a session. `context.user_messages: 0` stops nod from storing and sending your messages.

With `backend: claude`, the judge and learning send the command, where it runs, the card and your recent messages to Claude through your own plan; with `backend: api`, through the Messages API with your key. For Claude Code that is no more than Claude Code itself already sends; for Codex it goes to Anthropic in addition to OpenAI.

## Documentation

- [User manual](docs/manual.md): getting started, moving from recording to letting nod answer, review, cards, how nod reads a command,
  every `config.yaml` setting and troubleshooting.
- [Command reference](docs/commands.md): the options and output of `nod init`, `nod log`, `nod stats`, `nod explain`,
  `nod review`, `nod card edit`, `nod gc` and `nod version`.
- [Design spec](docs/spec.md): what nod judges and records, and why.
- [Internal architecture](docs/architecture.md) and [CONTRIBUTING.md](CONTRIBUTING.md): for changing nod.

## License

[MIT](LICENSE)
