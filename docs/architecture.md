# Internal architecture

How the code is organized and how a hook event moves through it. The behavior itself (what is judged, which
rules apply, what is stored) is specified in [spec.md](spec.md); this document maps it onto packages. Terms follow
[glossary.md](glossary.md).

## Packages

```text
cmd/nod/                 # subcommand dispatch (standard flag package) and terminal output
internal/hookio/         # hook input and output JSON, per-event dispatch, judging flow and settling
internal/normalize/      # tool call → units and keys for Bash, WebFetch and MCP (spec §5)
internal/shell/          # Bash AST → Unit, key table, wrapper handling
internal/hard/           # built-in and configured hard rules (spec §6.1) and facts for the judge (spec §6.2)
internal/config/         # config.yaml reading and validation
internal/card/           # card reading and writing, example limit, locking
internal/judge/          # judge prompt building and answer checks (spec §6.2)
internal/backend/        # model calls through claude -p or the Messages API, for the judge and learning
internal/store/          # each agent's data directory, events, pending, state, reason codes, attribution (spec §7.3), the cards lock
internal/transcript/     # user message extraction, matching a call to its result, denial detection
internal/learn/          # proposal generation (spec §9.1)
internal/review/         # interactive review: flagging allows and applying proposals (spec §9.2, §9.3)
internal/stats/          # counts for nod stats
```

External dependencies: `mvdan.cc/sh/v3` (shell parser), `gopkg.in/yaml.v3` and
`github.com/anthropics/anthropic-sdk-go/v2`. Everything else is the standard library.

## Dependency direction

Imports point one way, from the commands down to `store` and `shell`; there are no cycles. The main edges:

```text
cmd/nod ─▶ hookio ─▶ judge ─▶ backend ─▶ config ─▶ hard ─▶ store, shell
   │         │         └──▶ card, store;  card ─▶ store ─▶ shell
   │         ├──▶ normalize ─▶ shell, store
   │         └──▶ transcript            (imports nothing from nod)
   ├─▶ review ─▶ learn ─▶ backend, card, hard, normalize, shell, store
   └─▶ stats ─▶ store, shell
```

- `store` defines what nod writes and reads back: event types, reason codes, attribution of an outcome to keys,
  and the path of the cards lock. Other packages use these instead of spelling them (D-067).
- `backend` is the only package that talks to a model. `judge` and `learn` give it a prompt and the tool the model
  must call, and get back that tool's input as JSON (D-068).
- `transcript` reads Claude Code's undocumented transcript format and Codex's rollout, which Codex calls no stable
  interface, and is kept apart from everything else, so a format change touches one package.

## One `nod hook` run

`cmd/nod/hook.go` opens the data directory of the agent that `--agent` names (`store.DefaultRoot`), loads
`config.yaml` (falling back to the defaults on an error) and builds a `hookio.App`. `hookio.Run` decodes the event
and calls the method for it. Whatever happens, the process exits 0, and an error leaves the agent's own prompt in
place (spec P6).

```text
stdin JSON ─▶ hookio.Run ─▶ App.PermissionRequest ─▶ hookVerdict ─▶ decide ─▶ normalize.Normalize
                         │                                     │            ├▶ hard.Check, hard.CheckConfig
                         │                                     │            └▶ card.Store.Load per unit
                         │                                     ├▶ callJudge ─▶ judge.Judge.Decide ─▶ backend.Caller
                         │                                     └▶ settleJudge (mode → decision and reason)
                         │                    ─▶ store: append request event, create pending on fallthrough
                         │                    ─▶ stdout: allow decision, or nothing
                         ├─▶ App.PostToolUse ─▶ take the pending with the same hash ─▶ outcome user_allowed
                         ├─▶ App.Stop ─▶ transcript.Find per pending ─▶ outcome allowed / denied / unknown
                         └─▶ App.SessionEnd ─▶ expire old pending, remove old event files once a day
```

### Judging a PermissionRequest

`hookio/flow.go` splits the flow of spec §6 in three:

1. `decide` runs steps 1 to 3 without side effects: the `plan` permission mode, normalization into units, hard rules, and a card
   lookup for every non-trivial unit. It ends with a reason code, or with `judge` and the units to judge.
2. `addFacts` computes the facts of a Bash call with `hard.Facts`, adds `hard.Unfamiliar` for each judged unit
   against the units of its key in the card's allow examples and in recent user-allowed requests
   (`store.Dir.RecentEvents`), and gives each judged unit its own; the request event records them. `callJudge` then makes the one model call for all units and keeps the answer, or its error, as
   a `JudgeRecord`.
3. `settleJudge` turns the mode and the answer into a decision and reason: only `enforce` turns a judge allow into
   an allow.

The hook (`hookVerdict`) skips the judge in `record` mode and logs an unavailable backend at most once a day.
`nod explain --judge` calls the same three functions in every mode and records nothing (`Evaluate`); without
`--judge` it stops after `decide`, so it neither computes facts nor runs git.

### Settling outcomes

A fallthrough leaves a pending file, `pending/<session_id>/<hash>.json`, keyed by a hash of the tool name and
canonical input (spec §7.1). It is settled by the first of:

- PostToolUse or PostToolUseFailure with the same hash: the tool ran, so the user allowed it.
- Stop: `transcript.Find` looks for the call in the transcript, or in the subagent's own transcript for a pending
  with `agent_id`. The line's `toolDenialKind` tells a user's rejection from one by Claude Code itself (D-074). For
  Codex, `transcript.CodexFind` reads the rollout's `CommandExecution` items, where a command that ran is allowed and
  a `declined` one is refused, and `transcript.CodexUserAnswers` reads the turn's `turn_context`: a call in a turn the
  user does not answer is `unknown`, at Stop and at PostToolUse alike (D-099).
- Being discarded as `unknown` after 24 hours, by any later hook run.

A settled pending becomes an outcome event; a denial with a reason also becomes an ask example on the card of
every attributed key (spec §7.2, §7.3).

## Learning and review

`cmd/nod/review.go` runs the three steps of `nod review` (spec §9.2):

1. `review.Session.ReviewAllows` lists automatic allows after `review_position` in `state.json` and records flags.
2. `learn.Learner.Run` reads outcome and flag events after `learn_position`, groups them by key, asks the
   learning model for a card change per key through `backend`, checks the answer and writes
   `proposals/<slug>.yaml`. The check (`postcheck.go`) drops every new allow rule that does not rest on at least
   one allow example whose command matches no hard rule; rules already on the card are kept.
3. `review.Session.Run` shows each proposal and applies the user's choice to the card.

## Files and concurrency

Hooks run as separate processes, several at once. The data layout is in spec §8.1. Each agent has its own data
directory, and every command works on one of them only; the hard rules alone know them all (`store.DataRoots`).

- Event files are append-only JSONL, one month per file, written one line at a time with `O_APPEND`.
- Cards, proposals and `state.json` are written to a temporary file and renamed into place, under an exclusive
  `flock` on `cards/.lock` (`store.CardsLockPath`).
- A pending is taken by renaming it away, so PostToolUse and Stop never settle the same pending twice.
- nod records the sha256 of every card and `config.yaml` it writes in `state.json`; `nod review` and `nod stats`
  warn about files whose content no longer matches (spec §10.2).

## Errors

- The hook never fails Claude Code: every error is logged to standard error and `errors.log`, and the call falls
  through.
- An invalid `config.yaml` means the defaults (`record` mode) and the built-in hard rules only.
- A backend that cannot run (no API key, no `claude` command) behaves like `record`, logged once a local day.
- Lines in event files that do not decode are skipped and counted, never fatal.

## Tests

- `internal/shell` and `internal/hard` have table-driven tests; judging safety is decided there.
- `internal/hookio/adversarial_test.go` gives every key a card that allows anything and checks the reason a corpus of
  commands written to slip past a permission check gets before the judge; a case that only the judge stops names
  the task expected to stop it earlier.
- The judge and learning prompts are fixed by golden files in `internal/judge/testdata` and
  `internal/learn/testdata`.
- `internal/backend` tests the API caller against a local HTTP server and the `claude` caller against a fake
  `claude` script; no test reaches a real model.
- `cmd/nod` runs whole commands, including `nod hook` with stdin JSON, against a temporary `HOME`, and checks
  stdout and the files written.

How to run them is in [CONTRIBUTING.md](../CONTRIBUTING.md).
